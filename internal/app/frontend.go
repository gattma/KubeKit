package app

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Give CodeMirror's generated style sheets a per-document CSP nonce.
func frontendHandler(static string) http.Handler {
	files := http.FileServer(http.Dir(static))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			files.ServeHTTP(w, r)
			return
		}
		html, err := os.ReadFile(filepath.Join(static, "index.html"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		var bytes [16]byte
		if _, err := rand.Read(bytes[:]); err != nil {
			http.Error(w, "could not initialize editor styles", http.StatusInternalServerError)
			return
		}
		nonce := hex.EncodeToString(bytes[:])
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'nonce-"+nonce+"'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		document := strings.Replace(string(html), "<head>", `<head><meta name="csp-nonce" content="`+nonce+`">`, 1)
		if r.Method != http.MethodHead {
			_, _ = w.Write([]byte(document))
		}
	})
}
