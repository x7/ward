package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/x7/ward/server"
	"github.com/x7/ward/vault"
)

func TestTwoDevices(t *testing.T) {
	dir := t.TempDir()
	srv, err := server.New(server.Options{DB: filepath.Join(dir, "srv.db"), Signups: true})
	if err != nil {
		t.Fatal(err)
	}

	defer srv.Close()

	hs := httptest.NewServer(srv.Handler())
	defer hs.Close()

	ctx := context.Background()
	a, err := vault.Create(filepath.Join(dir, "a.ward"), "master one")
	if err != nil {
		t.Fatal(err)
	}

	it := vault.NewItem(vault.KindLogin)
	it.Title = "GitHub"
	it.Set("password", "s3cret")
	a.Put(it)

	if err := SignUp(ctx, a, hs.URL, "me@example.com", "master one"); err != nil {
		t.Fatal(err)
	}

	if _, err := SignInNew(ctx, filepath.Join(dir, "x.ward"), hs.URL, "me@example.com", "wrong"); err == nil {
		t.Fatal("signed in with the wrong password")
	}

	b, err := SignInNew(ctx, filepath.Join(dir, "b.ward"), hs.URL, "me@example.com", "master one")
	if err != nil {
		t.Fatal(err)
	}

	got := b.Get(it.ID)
	if got == nil || got.Get("password") != "s3cret" {
		t.Fatalf("device b didn't get the item: %+v", got)
	}

	got.Set("password", "changed")
	b.Put(got)
	extra := vault.NewItem(vault.KindNote)
	extra.Title = "Wifi"
	b.Put(extra)
	if err := Sync(ctx, b); err != nil {
		t.Fatal(err)
	}

	if err := Sync(ctx, a); err != nil {
		t.Fatal(err)
	}

	if a.Get(it.ID).Get("password") != "changed" || a.Get(extra.ID) == nil {
		t.Fatal("device a didn't receive b's changes")
	}

	a.Purge(extra.ID)
	Sync(ctx, a)
	Sync(ctx, b)
	if b.Get(extra.ID) != nil {
		t.Fatal("delete didn't propagate")
	}

	if err := ChangePassword(ctx, a, "master one", "master two"); err != nil {
		t.Fatal(err)
	}

	if _, err := vault.Unlock(a.Path(), "master two"); err != nil {
		t.Fatal(err)
	}

	if err := Sync(ctx, b); err != ErrSignedOut {
		t.Fatalf("old session on b should be revoked, got %v", err)
	}

	c, err := SignInNew(ctx, filepath.Join(dir, "c.ward"), hs.URL, "me@example.com", "master two")
	if err != nil || c.Get(it.ID) == nil {
		t.Fatalf("sign in with new password: %v", err)
	}
}

func TestSignInMergesLocalItems(t *testing.T) {
	dir := t.TempDir()
	srv, _ := server.New(server.Options{DB: filepath.Join(dir, "srv.db"), Signups: true})
	defer srv.Close()

	hs := httptest.NewServer(srv.Handler())
	defer hs.Close()

	ctx := context.Background()
	a, _ := vault.Create(filepath.Join(dir, "a.ward"), "pw a")
	SignUp(ctx, a, hs.URL, "me@example.com", "pw a")

	b, _ := vault.Create(filepath.Join(dir, "b.ward"), "pw b")
	local := vault.NewItem(vault.KindNote)
	local.Title = "Local only"
	b.Put(local)
	if err := SignIn(ctx, b, hs.URL, "me@example.com", "pw a"); err != nil {
		t.Fatal(err)
	}

	Sync(ctx, a)
	if a.Get(local.ID) == nil {
		t.Fatal("local item wasn't uploaded after sign in")
	}

	if _, err := vault.Unlock(b.Path(), "pw a"); err != nil {
		t.Fatal("device b should now use the account password")
	}
}

func TestLockDuringSignInKeepsVault(t *testing.T) {
	dir := t.TempDir()
	srv, err := server.New(server.Options{DB: filepath.Join(dir, "srv.db"), Signups: true})
	if err != nil {
		t.Fatal(err)
	}

	defer srv.Close()

	b, err := vault.Create(filepath.Join(dir, "b.ward"), "pw b")
	if err != nil {
		t.Fatal(err)
	}

	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/login" {
			b.Lock()
		}

		srv.Handler().ServeHTTP(w, r)
	}))
	defer hs.Close()

	ctx := context.Background()
	a, err := vault.Create(filepath.Join(dir, "a.ward"), "pw a")
	if err != nil {
		t.Fatal(err)
	}

	if err := SignUp(ctx, a, hs.URL, "me@example.com", "pw a"); err != nil {
		t.Fatal(err)
	}

	local := vault.NewItem(vault.KindNote)
	if err := b.Put(local); err != nil {
		t.Fatal(err)
	}

	if err := SignIn(ctx, b, hs.URL, "me@example.com", "pw a"); err != vault.ErrLocked {
		t.Errorf("want ErrLocked, got %v", err)
	}

	again, err := vault.Unlock(b.Path(), "pw b")
	if err != nil {
		_, accountErr := vault.Unlock(b.Path(), "pw a")
		t.Fatalf("vault no longer opens: %v with its own password, %v with the account's", err, accountErr)
	}

	if again.Get(local.ID) == nil {
		t.Fatal("local item was lost")
	}
}
