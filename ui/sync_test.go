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

func TestFailedSyncIsRetried(t *testing.T) {
	defer func(d time.Duration) { syncRetry = d }(syncRetry)
	syncRetry = 20 * time.Millisecond

	cases := map[string]func(t *testing.T, u *UI, url string){
		"edit": func(t *testing.T, u *UI, url string) {
			u.syncNow()
		},
		"unlock": func(t *testing.T, u *UI, url string) {
			u.lockVault()
			v, err := vault.Unlock(u.vaultPath(), "correct horse")
			if err != nil {
				t.Fatal(err)
			}

			u.unlocked(v)
		},
		"create account": func(t *testing.T, u *UI, url string) {
			if err := remote.SignOut(context.Background(), u.v); err != nil {
				t.Fatal(err)
			}

			v := u.v
			u.openSettings("sync")
			u.settings.runSync(func(ctx context.Context) error {
				return remote.SignUp(ctx, v, url, "new@example.com", "correct horse")
			})
		},
	}

	for name, start := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			srv, err := server.New(server.Options{DB: filepath.Join(dir, "srv.db"), Signups: true})
			if err != nil {
				t.Fatal(err)
			}

			defer srv.Close()

			var down atomic.Bool
			var failed atomic.Int32
			api := srv.Handler()
			hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/sync" && down.Load() {
					failed.Add(1)
					w.WriteHeader(http.StatusServiceUnavailable)

					return
				}

				api.ServeHTTP(w, r)
			}))
			defer hs.Close()

			u := newUI(filepath.Join(dir, "home"))
			defer u.stopBridge()

			v, err := vault.Create(u.vaultPath(), "correct horse")
			if err != nil {
				t.Fatal(err)
			}

			if err := remote.SignUp(context.Background(), v, hs.URL, "me@example.com", "correct horse"); err != nil {
				t.Fatal(err)
			}

			wait := func(done func() bool) bool {
				for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
					u.runPending()
					if done() {
						return true
					}

					time.Sleep(5 * time.Millisecond)
				}

				return false
			}

			u.now = time.Now()
			u.unlocked(v)
			if !wait(func() bool { return !u.sync.running }) {
				t.Fatal("the first sync never finished")
			}

			it := vault.NewItem(vault.KindLogin)
			it.Title = "Router"
			if err := v.Put(it); err != nil {
				t.Fatal(err)
			}

			down.Store(true)
			start(t, u, hs.URL)
			wait(func() bool { return failed.Load() >= 3 })
			down.Store(false)
			if !wait(func() bool { return !u.sync.running && u.sync.err == nil && len(u.v.Dirty()) == 0 }) {
				t.Fatalf("the change is still only on this device after the server came back (last error: %v)", u.sync.err)
			}
		})
	}
}

func TestChangesFromOtherDevicesArrive(t *testing.T) {
	defer func(d time.Duration) { syncEvery = d }(syncEvery)
	syncEvery = 20 * time.Millisecond

	ctx := context.Background()
	cases := map[string]func(t *testing.T, u *UI, v *vault.Vault, url string){
		"after unlocking": func(t *testing.T, u *UI, v *vault.Vault, url string) {
			if err := remote.SignUp(ctx, v, url, "me@example.com", "correct horse"); err != nil {
				t.Fatal(err)
			}

			u.unlocked(v)
		},
		"after creating an account": func(t *testing.T, u *UI, v *vault.Vault, url string) {
			u.unlocked(v)
			u.openSettings("sync")
			u.settings.runSync(func(ctx context.Context) error {
				return remote.SignUp(ctx, v, url, "me@example.com", "correct horse")
			})
		},
	}

	for name, start := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			srv, err := server.New(server.Options{DB: filepath.Join(dir, "srv.db"), Signups: true})
			if err != nil {
				t.Fatal(err)
			}

			defer srv.Close()

			hs := httptest.NewServer(srv.Handler())
			defer hs.Close()

			u := newUI(filepath.Join(dir, "home"))
			defer u.stopBridge()

			v, err := vault.Create(u.vaultPath(), "correct horse")
			if err != nil {
				t.Fatal(err)
			}

			it := vault.NewItem(vault.KindLogin)
			it.Title = "Router"
			it.Set("password", "old")
			if err := v.Put(it); err != nil {
				t.Fatal(err)
			}

			wait := func(done func() bool) bool {
				for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
					u.runPending()
					if done() {
						return true
					}

					time.Sleep(5 * time.Millisecond)
				}

				return false
			}

			u.now = time.Now()
			start(t, u, v, hs.URL)
			if !wait(func() bool {
				s := v.Meta().Sync
				return s != nil && s.LastSync != 0 && !u.sync.running && (u.settings == nil || !u.settings.syncBusy)
			}) {
				t.Fatal("the first sync never finished")
			}

			other, err := remote.SignInNew(ctx, filepath.Join(dir, "other.ward"), hs.URL, "me@example.com", "correct horse")
			if err != nil {
				t.Fatal(err)
			}

			for _, pw := range []string{"new", "newer"} {
				it = other.Get(it.ID)
				it.Set("password", pw)
				if err := other.Put(it); err != nil {
					t.Fatal(err)
				}

				if err := remote.Sync(ctx, other); err != nil {
					t.Fatal(err)
				}

				if !wait(func() bool { return u.items[0].Get("password") == pw }) {
					t.Fatalf("this device still has password %q, want %q from the other device", u.items[0].Get("password"), pw)
				}
			}
		})
	}
}
