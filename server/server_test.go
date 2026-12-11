package server

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func newTestServer(t *testing.T, proxy bool) *Server {
	srv, err := New(Options{DB: filepath.Join(t.TempDir(), "srv.db"), TrustProxy: proxy})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { srv.Close() })

	return srv
}

func loginFrom(srv *Server, remote, forwarded string) int {
	r := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"email":"nobody@example.com","auth":"AAAA"}`))
	r.RemoteAddr = remote
	if forwarded != "" {
		r.Header.Set("X-Forwarded-For", forwarded)
	}

	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, r)

	return w.Code
}

func TestProxyLockoutIsPerClient(t *testing.T) {
	srv := newTestServer(t, true)
	for range maxFailures {
		loginFrom(srv, "10.0.0.1:5000", "203.0.113.7")
	}

	if code := loginFrom(srv, "10.0.0.1:5000", "203.0.113.7"); code != 429 {
		t.Fatalf("attacker should be blocked, got %d", code)
	}

	if code := loginFrom(srv, "10.0.0.1:5000", "198.51.100.2"); code != 401 {
		t.Fatalf("other clients behind the proxy should still get through, got %d", code)
	}
}

func TestForwardedIgnoredWithoutProxy(t *testing.T) {
	srv := newTestServer(t, false)
	for i := range maxFailures {
		loginFrom(srv, "203.0.113.7:5000", "198.51.100."+string(rune('0'+i)))
	}

	if code := loginFrom(srv, "203.0.113.7:5000", "198.51.100.99"); code != 429 {
		t.Fatalf("spoofed X-Forwarded-For shouldn't dodge the limit, got %d", code)
	}
}

func TestSignupsOffByDefault(t *testing.T) {
	srv := newTestServer(t, false)
	r := httptest.NewRequest("POST", "/api/register", strings.NewReader(`{}`))
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, r)

	if w.Code != 403 {
		t.Fatalf("register should be refused, got %d", w.Code)
	}
}
