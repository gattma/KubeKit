package app

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestFrontendStyleNonce(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html><html><head></head><body></body></html>"), 0600); err != nil {
		t.Fatal(err)
	}
	handler := frontendHandler(dir)
	var previous string
	for _, path := range []string{"/", "/index.html"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
		match := regexp.MustCompile(`<meta name="csp-nonce" content="([a-f0-9]{32})">`).FindStringSubmatch(response.Body.String())
		if len(match) != 2 {
			t.Fatalf("missing style nonce: %s", response.Body.String())
		}
		if match[1] == previous {
			t.Fatal("nonce reused across documents")
		}
		previous = match[1]
		policy := response.Header().Get("Content-Security-Policy")
		if !strings.Contains(policy, "style-src 'self' 'nonce-"+match[1]+"'") || strings.Contains(policy, "unsafe-inline") {
			t.Fatalf("unexpected policy: %s", policy)
		}
		if response.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("nonce document must not be cached")
		}
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("HEAD", "/", nil))
	if response.Body.Len() != 0 {
		t.Fatal("HEAD must not return a body")
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/missing.js", nil))
	if response.Code != 404 {
		t.Fatal("unknown assets must remain 404")
	}
}
