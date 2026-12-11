package bridge

import (
	"path/filepath"
	"testing"
)

func TestSameSite(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"https://github.com/login", "github.com", true},
		{"https://accounts.google.com", "https://mail.google.com/", true},
		{"https://evil-github.com", "github.com", false},
		{"https://github.com.evil.io", "github.com", false},
		{"https://foo.co.uk", "https://bar.co.uk", false},
		{"", "github.com", false},
	}

	for _, c := range cases {
		if got := SameSite(c.a, c.b); got != c.want {
			t.Errorf("SameSite(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.sock")
	ln, err := Serve(path, func(r Request) Reply {
		return Reply{Unlocked: true, Message: r.Op + r.URL}
	})
	if err != nil {
		t.Fatal(err)
	}

	defer ln.Close()

	rep, err := Ask(path, Request{Op: "logins", URL: "x"})
	if err != nil || rep.Message != "loginsx" {
		t.Fatalf("%v %+v", err, rep)
	}
}
