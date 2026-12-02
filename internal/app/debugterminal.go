package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	core "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/remotecommand"
)

type debugStream struct{ cancel context.CancelFunc }

func (d *DebugService) addStream(uid types.UID, s *debugStream) func() {
	d.mu.Lock()
	if d.streams[uid] == nil {
		d.streams[uid] = map[*debugStream]struct{}{}
	}
	d.streams[uid][s] = struct{}{}
	d.mu.Unlock()
	return func() {
		d.mu.Lock()
		delete(d.streams[uid], s)
		if len(d.streams[uid]) == 0 {
			delete(d.streams, uid)
		}
		d.mu.Unlock()
	}
}
func (d *DebugService) cancelStreams(uid types.UID) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for s := range d.streams[uid] {
		s.cancel()
	}
}

type terminalFrame struct {
	Type string `json:"type"`
	Data string `json:"data,omitempty"`
	Cols uint16 `json:"cols,omitempty"`
	Rows uint16 `json:"rows,omitempty"`
}
type terminalSizeQueue struct {
	ctx   context.Context
	sizes chan remotecommand.TerminalSize
}

func (q *terminalSizeQueue) Next() *remotecommand.TerminalSize {
	select {
	case <-q.ctx.Done():
		return nil
	case s := <-q.sizes:
		return &s
	}
}

type terminalOutput struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (o *terminalOutput) send(frame terminalFrame) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	_ = o.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return o.conn.WriteJSON(frame)
}
func (o *terminalOutput) Write(p []byte) (int, error) {
	// Base64 preserves split UTF-8 sequences and arbitrary terminal bytes across frames.
	total := 0
	for len(p) > 0 {
		n := len(p)
		if n > 8192 {
			n = 8192
		}
		if err := o.send(terminalFrame{Type: "output", Data: base64.StdEncoding.EncodeToString(p[:n])}); err != nil {
			return total, err
		}
		total += n
		p = p[n:]
	}
	return total, nil
}

func (d *DebugService) terminal(w http.ResponseWriter, r *http.Request) {
	if d.auth == nil || !d.auth.sameOrigin(r) {
		fail(w, 403, "same-origin access required")
		return
	}
	if r.URL.RawQuery != "" {
		fail(w, 400, "terminal query parameters are not supported")
		return
	}
	if d.exec == nil {
		fail(w, 503, "terminal transport is unavailable")
		return
	}
	lookupCtx, lookupCancel := context.WithTimeout(r.Context(), 10*time.Second)
	j, err := d.lookup(r.WithContext(lookupCtx), permExecPods)
	if err != nil {
		lookupCancel()
		debugLookupError(w, err)
		return
	}
	pod, err := d.runningPod(r.WithContext(lookupCtx), j)
	lookupCancel()
	if err != nil {
		fail(w, 409, "debug container is not running or its status is unavailable")
		return
	}
	var shell []string
	if json.Unmarshal([]byte(j.Annotations[debugShell]), &shell) != nil || len(shell) == 0 || strings.TrimSpace(shell[0]) == "" {
		fail(w, 409, "workload shell configuration is unavailable")
		return
	}
	// Upgraded sockets must not inherit the HTTP server's short request deadlines.
	// Gorilla also clears deadlines after hijacking; retain normal HTTP limits elsewhere.
	upgrader := websocket.Upgrader{ReadBufferSize: 4096, WriteBufferSize: 4096, CheckOrigin: d.auth.sameOrigin, HandshakeTimeout: 10 * time.Second}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if d.app.ctx != nil {
		stop := context.AfterFunc(d.app.ctx, cancel)
		defer stop()
	}
	s := &debugStream{cancel: cancel}
	remove := d.addStream(j.UID, s)
	defer remove()
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	// Close the pipe's writer first so client-go's stdin copy observes EOF on
	// normal cancellation instead of reporting a spurious closed-pipe error.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close(); _ = writer.Close() })
	defer stop()
	out := &terminalOutput{conn: conn}
	sizes := &terminalSizeQueue{ctx: ctx, sizes: make(chan remotecommand.TerminalSize, 1)}
	sizes.sizes <- remotecommand.TerminalSize{Width: 80, Height: 24}
	conn.SetReadLimit(65536)
	_ = conn.SetReadDeadline(time.Now().Add(70 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(70 * time.Second)) })
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer cancel()
		for {
			typ, bytes, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var f terminalFrame
			dec := json.NewDecoder(strings.NewReader(string(bytes)))
			dec.DisallowUnknownFields()
			if typ != websocket.TextMessage || dec.Decode(&f) != nil || dec.Decode(&struct{}{}) != io.EOF {
				return
			}
			switch f.Type {
			case "input":
				if len(f.Data) > 16384 || f.Cols != 0 || f.Rows != 0 {
					return
				}
				if _, err := io.WriteString(writer, f.Data); err != nil {
					return
				}
			case "resize":
				if f.Cols < 1 || f.Cols > 1000 || f.Rows < 1 || f.Rows > 500 || f.Data != "" {
					return
				}
				v := remotecommand.TerminalSize{Width: f.Cols, Height: f.Rows}
				select {
				case <-sizes.sizes:
				default:
				}
				select {
				case sizes.sizes <- v:
				default:
				}
			default:
				return
			}
		}
	}()
	// Check immediately after registration as well, closing deletion/logout races
	// between the initial HTTP check and starting exec.
	check := func() bool {
		checkCtx, c := context.WithTimeout(ctx, 25*time.Second)
		defer c()
		req := r.Clone(checkCtx)
		session, status := d.auth.authorizedSession(req)
		if status != 200 {
			return false
		}
		req = req.WithContext(context.WithValue(checkCtx, accessContextKey{}, session))
		current, err := d.lookup(req, permExecPods)
		if err != nil || current.UID != j.UID {
			return false
		}
		p, err := d.app.Client.CoreV1().Pods(j.Namespace).Get(checkCtx, pod.Name, metav1.GetOptions{})
		if err != nil || p.UID != pod.UID || p.DeletionTimestamp != nil || !debugPodBelongs(current, p) {
			return false
		}
		return debugView(current, []core.Pod{*p}).Terminal
	}
	if !check() {
		_ = out.send(terminalFrame{Type: "error", Data: "Terminalzugriff ist nicht mehr verfügbar."})
		return
	}
	initial, _ := r.Context().Value(accessContextKey{}).(loginSession)
	wg.Add(1)
	go func() {
		defer wg.Done()
		select {
		case <-ctx.Done():
		case <-initial.revoked:
			cancel()
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer cancel()
		checks := time.NewTicker(d.checkInterval)
		defer checks.Stop()
		pings := time.NewTicker(20 * time.Second)
		defer pings.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-checks.C:
				if !check() {
					return
				}
			case <-pings.C:
				if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(10*time.Second)) != nil {
					return
				}
			}
		}
	}()
	err = d.exec(ctx, j.Namespace, pod.Name, shell, remotecommand.StreamOptions{Stdin: reader, Stdout: out, Tty: true, TerminalSizeQueue: sizes})
	if ctx.Err() == nil {
		if err != nil {
			_ = out.send(terminalFrame{Type: "error", Data: "Die Shell wurde beendet oder die Verbindung ist fehlgeschlagen."})
		}
		_ = out.send(terminalFrame{Type: "exit"})
	}
}
