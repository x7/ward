package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/x7/ward/remote"
	"github.com/x7/ward/server"
	"github.com/x7/ward/vault"
)

func TestSyncAgainAfterChangeDuringSync(t *testing.T) {
	cases := map[string]func(t *testing.T, u *UI, it *vault.Item){
		"edit": func(t *testing.T, u *UI, it *vault.Item) {
			if err := u.v.Put(it); err != nil {
				t.Fatal(err)
			}

			u.syncNow()
		},
		"edit, lock and unlock": func(t *testing.T, u *UI, it *vault.Item) {
			if err := u.v.Put(it); err != nil {
				t.Fatal(err)
			}

			u.lockVault()
			v, err := vault.Unlock(u.vaultPath(), "correct horse")
			if err != nil {
				t.Fatal(err)
			}

			u.unlocked(v)
		},
	}

	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			srv, err := server.New(server.Options{DB: filepath.Join(dir, "srv.db"), Signups: true})
			if err != nil {
				t.Fatal(err)
			}

			defer srv.Close()

			var armed atomic.Bool
			pushed, release := make(chan struct{}), make(chan struct{})
			finish := sync.OnceFunc(func() { close(release) })
			api := srv.Handler()
			hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				api.ServeHTTP(w, r)
				if r.Method == "POST" && r.URL.Path == "/api/sync" && armed.CompareAndSwap(true, false) {
					close(pushed)
					<-release
				}
			}))
			defer hs.Close()
			defer finish()

			u := newUI(filepath.Join(dir, "home"))
			defer u.stopBridge()

			ctx := context.Background()
			v, err := vault.Create(u.vaultPath(), "correct horse")
			if err != nil {
				t.Fatal(err)
			}

			if err := remote.SignUp(ctx, v, hs.URL, "me@example.com", "correct horse"); err != nil {
				t.Fatal(err)
			}

			it := vault.NewItem(vault.KindLogin)
			it.Title = "Router"
			it.Set("password", "old")
			if err := v.Put(it); err != nil {
				t.Fatal(err)
			}

			armed.Store(true)
			u.now = time.Now()
			u.unlocked(v)
			<-pushed

			it.Set("password", "new")
			change(t, u, it)
			finish()

			for end := time.Now().Add(20 * time.Second); u.sync.running && time.Now().Before(end); {
				time.Sleep(5 * time.Millisecond)
				u.runPending()
			}

			if u.sync.err != nil {
				t.Fatal(u.sync.err)
			}

			other, err := remote.SignInNew(ctx, filepath.Join(dir, "other.ward"), hs.URL, "me@example.com", "correct horse")
			if err != nil {
				t.Fatal(err)
			}

			if got := other.Get(it.ID).Get("password"); got != "new" {
				t.Fatalf("the other device has password %q, want the one saved during the sync", got)
			}
		})
	}
}
