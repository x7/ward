package ui

import (
	"path/filepath"
	"testing"

	"github.com/x7/ward/bridge"
	"github.com/x7/ward/vault"
)

func TestCheckLoginWithoutUsername(t *testing.T) {
	v, err := vault.Create(filepath.Join(t.TempDir(), "vault.ward"), "correct horse")
	if err != nil {
		t.Fatal(err)
	}

	it := vault.NewItem(vault.KindLogin)
	it.Set("username", "me@example.com")
	it.Set("password", "hunter2")
	it.URLs = []string{"https://accounts.example.com"}
	if err := v.Put(it); err != nil {
		t.Fatal(err)
	}

	page := "https://login.example.com/password"
	cases := []struct {
		user, pw, want string
	}{
		{"", "hunter2", "saved"},
		{"", "other", "new"},
		{"me@example.com", "hunter2", "saved"},
		{"me@example.com", "other", "changed"},
		{"someone@example.com", "hunter2", "new"},
	}

	for _, c := range cases {
		if got := checkLogin(v, bridge.Request{URL: page, Username: c.user, Password: c.pw}); got != c.want {
			t.Errorf("checkLogin(%q, %q) = %q, want %q", c.user, c.pw, got, c.want)
		}
	}

	if got := existingLogin(v, bridge.Request{URL: page, Password: "hunter2"}); got == nil || got.ID != it.ID {
		t.Errorf("existingLogin without a username = %v, want the saved login", got)
	}
}

func TestCheckLoginOnPasswordChange(t *testing.T) {
	v, err := vault.Create(filepath.Join(t.TempDir(), "vault.ward"), "correct horse")
	if err != nil {
		t.Fatal(err)
	}

	it := vault.NewItem(vault.KindLogin)
	it.Set("username", "me@example.com")
	it.Set("password", "hunter2")
	it.URLs = []string{"https://example.com"}
	if err := v.Put(it); err != nil {
		t.Fatal(err)
	}

	req := bridge.Request{URL: "https://example.com/settings/password", Password: "n3w-secret", OldPassword: "hunter2"}
	if got := checkLogin(v, req); got != "changed" {
		t.Errorf("checkLogin after a password change = %q, want %q", got, "changed")
	}

	if got := existingLogin(v, req); got == nil || got.ID != it.ID {
		t.Fatalf("existingLogin after a password change = %v, want the saved login", got)
	}

	req.OldPassword = "something else"
	if got := checkLogin(v, req); got != "new" {
		t.Errorf("checkLogin with an unknown old password = %q, want %q", got, "new")
	}
}

func TestLoginsForLimit(t *testing.T) {
	v, err := vault.Create(filepath.Join(t.TempDir(), "vault.ward"), "correct horse")
	if err != nil {
		t.Fatal(err)
	}

	for range 60 {
		it := vault.NewItem(vault.KindLogin)
		it.URLs = []string{"https://example.com"}
		if err := v.Put(it); err != nil {
			t.Fatal(err)
		}
	}

	u := &UI{}
	u.live.Store(v)
	if got := len(u.handleBridge(bridge.Request{Op: "logins", URL: "https://example.com"}).Items); got != 60 {
		t.Errorf("got %d logins for the site, want all 60", got)
	}

	if got := len(u.handleBridge(bridge.Request{Op: "search"}).Items); got != 40 {
		t.Errorf("got %d search results, want 40", got)
	}
}
