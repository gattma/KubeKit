package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/remotecommand"
)

func terminalServer(t *testing.T) (*App, *Auth, *http.Cookie, *httptest.Server, string) {
	t.Helper()
	a, auth := debugTestApp(t)
	auth.secure = false
	cookie := debugSession(t, auth, "local", "alice")
	j, _ := seedDebug(t, a, "local", "alice", "terminal", "team-a", true)
	a.Debug.checkInterval = 10 * time.Millisecond
	a.Debug.exec = func(ctx context.Context, _, _ string, _ []string, o remotecommand.StreamOptions) error {
		_, err := io.Copy(o.Stdout, o.Stdin)
		return err
	}
	srv := httptest.NewServer(auth.Wrap(a.Handler("")))
	t.Cleanup(srv.Close)
	return a, auth, cookie, srv, "/api/debug-pods/team-a/" + j.Name + "/terminal"
}
func dialDebug(t *testing.T, cookie *http.Cookie, srv *httptest.Server, path string) *websocket.Conn {
	t.Helper()
	headers := http.Header{"Origin": []string{srv.URL}, "Cookie": []string{cookie.String()}}
	c, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+path, headers)
	if err != nil {
		if response != nil {
			t.Fatalf("dial %d: %v", response.StatusCode, err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}
func TestDebugTerminalInputOutputResize(t *testing.T) {
	a, _, cookie, srv, path := terminalServer(t)
	sizes := make(chan remotecommand.TerminalSize, 1)
	a.Debug.exec = func(ctx context.Context, ns, pod string, shell []string, o remotecommand.StreamOptions) error {
		if ns != "team-a" || pod != "pod-terminal" || len(shell) != 1 || shell[0] != "/bin/sh" || !o.Tty {
			t.Error("unexpected exec target")
		}
		for {
			size := o.TerminalSizeQueue.Next()
			if size == nil {
				return ctx.Err()
			}
			if size.Width == 123 {
				sizes <- *size
				break
			}
		}
		_, err := io.Copy(o.Stdout, o.Stdin)
		return err
	}
	c := dialDebug(t, cookie, srv, path)
	if err := c.WriteJSON(terminalFrame{Type: "resize", Cols: 123, Rows: 37}); err != nil {
		t.Fatal(err)
	}
	select {
	case s := <-sizes:
		if s.Height != 37 {
			t.Fatal(s)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("resize not forwarded")
	}
	input := "curl https://example.org\r\x03Grüße\r"
	if err := c.WriteJSON(terminalFrame{Type: "input", Data: input}); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var frame terminalFrame
	if err := c.ReadJSON(&frame); err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(frame.Data)
	if err != nil || string(decoded) != input || frame.Type != "output" {
		t.Fatal(frame, err)
	}
}
func TestDebugTerminalHandshakeSecurity(t *testing.T) {
	a, _, cookie, srv, path := terminalServer(t)
	var calls atomic.Int32
	a.Debug.exec = func(context.Context, string, string, []string, remotecommand.StreamOptions) error {
		calls.Add(1)
		return nil
	}
	for _, tc := range []struct {
		origin, cookie, path string
		status               int
	}{
		{"", cookie.String(), path, 403}, {"https://evil.example", cookie.String(), path, 403}, {srv.URL, "", path, 401}, {srv.URL, cookie.String(), path + "?token=forbidden", 400},
		{srv.URL, cookie.String(), "/api/debug-pods/team-b/kk-debug-unknown/terminal", 404},
	} {
		_, r, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+tc.path, http.Header{"Origin": []string{tc.origin}, "Cookie": []string{tc.cookie}})
		if err == nil || r == nil || r.StatusCode != tc.status {
			t.Fatalf("handshake: %v %v", r, err)
		}
		r.Body.Close()
	}
	if calls.Load() != 0 {
		t.Fatal("unauthorized exec")
	}
	// A Pod with forged labels but a different controller UID is not an exec target.
	p, _ := a.Client.CoreV1().Pods("team-a").Get(context.Background(), "pod-terminal", metav1.GetOptions{})
	p.OwnerReferences[0].UID = "foreign-job"
	_, _ = a.Client.CoreV1().Pods("team-a").Update(context.Background(), p, metav1.UpdateOptions{})
	_, r, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+path, http.Header{"Origin": []string{srv.URL}, "Cookie": []string{cookie.String()}})
	if err == nil || r == nil || r.StatusCode != 409 || calls.Load() != 0 {
		t.Fatalf("substituted Pod: %v %v", r, err)
	}
	r.Body.Close()
}
func TestDebugTerminalRevocationAndCleanup(t *testing.T) {
	for _, reason := range []string{"logout", "expiry", "delete", "disconnect", "invalid-frame", "oversized", "bad-resize", "namespace-loss", "verification-outage", "pod-replaced"} {
		t.Run(reason, func(t *testing.T) {
			a, auth, cookie, srv, path := terminalServer(t)
			started := make(chan struct{})
			done := make(chan struct{})
			if reason == "namespace-loss" || reason == "verification-outage" {
				key := sha256.Sum256([]byte(cookie.Value))
				auth.mu.Lock()
				s := auth.sessions[key]
				s.Provider = "openshift"
				s.refresh = &sessionRefresh{}
				s.verifiedAt = time.Now()
				s.projects = []string{"team-a"}
				auth.sessions[key] = s
				auth.mu.Unlock()
				j, _ := a.Client.BatchV1().Jobs("team-a").Get(context.Background(), "kk-debug-terminal", metav1.GetOptions{})
				req := httptest.NewRequest("GET", "/", nil).WithContext(context.WithValue(context.Background(), accessContextKey{}, s))
				j.Annotations[debugOwner] = ownerFingerprint(req)
				_, _ = a.Client.BatchV1().Jobs("team-a").Update(context.Background(), j, metav1.UpdateOptions{})
				p, _ := a.Client.CoreV1().Pods("team-a").Get(context.Background(), "pod-terminal", metav1.GetOptions{})
				p.Annotations[debugOwner] = j.Annotations[debugOwner]
				_, _ = a.Client.CoreV1().Pods("team-a").Update(context.Background(), p, metav1.UpdateOptions{})
				auth.openshift = mockOpenShift{identity: func(context.Context, string) (openShiftIdentity, error) {
					if reason == "verification-outage" {
						return openShiftIdentity{}, errVerification
					}
					return openShiftIdentity{ID: "alice", Projects: []string{}}, nil
				}}
			}
			a.Debug.exec = func(ctx context.Context, _, _ string, _ []string, _ remotecommand.StreamOptions) error {
				close(started)
				defer close(done)
				<-ctx.Done()
				return ctx.Err()
			}
			c := dialDebug(t, cookie, srv, path)
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("exec not started")
			}
			switch reason {
			case "logout":
				req, _ := http.NewRequest("POST", srv.URL+"/api/auth/logout", nil)
				req.AddCookie(cookie)
				req.Header.Set("Origin", srv.URL)
				res, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				res.Body.Close()
			case "expiry", "namespace-loss", "verification-outage":
				key := sha256.Sum256([]byte(cookie.Value))
				auth.mu.Lock()
				s := auth.sessions[key]
				if reason == "expiry" {
					s.ExpiresAt = time.Now().Add(-time.Second)
				} else {
					s.verifiedAt = time.Now().Add(-2 * time.Minute)
				}
				auth.sessions[key] = s
				auth.mu.Unlock()
			case "delete":
				req, _ := http.NewRequest("DELETE", srv.URL+strings.TrimSuffix(path, "/terminal"), nil)
				req.AddCookie(cookie)
				req.Header.Set("Origin", srv.URL)
				res, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				res.Body.Close()
			case "disconnect":
				c.Close()
			case "invalid-frame":
				_ = c.WriteMessage(websocket.TextMessage, []byte(`{"type":"command","data":"bad"}`))
			case "oversized":
				_ = c.WriteMessage(websocket.TextMessage, []byte(strings.Repeat("x", 70000)))
			case "bad-resize":
				_ = c.WriteJSON(terminalFrame{Type: "resize", Cols: 2000, Rows: 25})
			case "pod-replaced":
				p, _ := a.Client.CoreV1().Pods("team-a").Get(context.Background(), "pod-terminal", metav1.GetOptions{})
				p.UID = "replacement"
				_, _ = a.Client.CoreV1().Pods("team-a").Update(context.Background(), p, metav1.UpdateOptions{})
			}
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("exec not cancelled: " + reason)
			}
		})
	}
}
