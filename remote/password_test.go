package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/x7/ward/server"
	"github.com/x7/ward/vault"
)

const oldPw, newPw = "old password", "new password"

// cutServer is a real sync server whose answers can be interrupted.
type cutServer struct {
	*httptest.Server
	mu sync.Mutex
	cuts
}

type cuts struct {
	before func()
	after  func()
	down   bool
}

func (s *cutServer) set(c cuts) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.cuts = c
}

func (s *cutServer) get() cuts {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.cuts
}

func (s *cutServer) vanish() {
	s.set(cuts{down: true})
	drop()
}

func drop() {
	panic(http.ErrAbortHandler)
}

func startCut(t *testing.T) (*cutServer, *vault.Vault) {
	t.Helper()
	dir := t.TempDir()
	srv, err := server.New(server.Options{DB: filepath.Join(dir, "srv.db"), Signups: true})
	if err != nil {
		t.Fatal(err)
	}

	s := &cutServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := s.get()
		if c.down {
			drop()
		}

		change := r.URL.Path == "/api/password"
		if change && c.before != nil {
			c.before()
		}

		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, r)
		if change && c.after != nil {
			c.after()
		}

		w.WriteHeader(rec.Code)
		w.Write(rec.Body.Bytes())
	}))
	t.Cleanup(func() {
		s.Close()
		srv.Close()
	})

	v, err := vault.Create(filepath.Join(dir, "vault.ward"), oldPw)
	if err != nil {
		t.Fatal(err)
	}

	it := vault.NewItem(vault.KindLogin)
	it.Title = "GitHub"
	if err := v.Put(it); err != nil {
		t.Fatal(err)
	}

	if err := SignUp(context.Background(), v, s.URL, "me@example.com", oldPw); err != nil {
		t.Fatal(err)
	}

	return s, v
}

func opens(t *testing.T, v *vault.Vault, pw string) bool {
	t.Helper()
	got, err := vault.Unlock(v.Path(), pw)
	if err != nil && err != vault.ErrBadPassword {
		t.Fatalf("the vault is damaged: %v", err)
	}

	if err == nil && len(got.Items()) != 1 {
		t.Fatal("the vault lost its item")
	}

	return err == nil
}

func accountTakes(t *testing.T, s *cutServer, pw string) bool {
	t.Helper()
	_, err := SignInNew(context.Background(), filepath.Join(t.TempDir(), "other.ward"), s.URL, "me@example.com", pw)

	return err == nil
}

// checkSame syncs after unlocking with pw and expects the device and the
// account to agree on want.
func checkSame(t *testing.T, s *cutServer, v *vault.Vault, pw, want string) {
	t.Helper()
	again, err := vault.Unlock(v.Path(), pw)
	if err != nil {
		t.Fatalf("unlock with %q: %v", pw, err)
	}

	if err := Sync(context.Background(), again); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{oldPw, newPw} {
		if got := accountTakes(t, s, p); got != (p == want) {
			t.Errorf("account takes %q: %v", p, got)
		}

		if got := opens(t, v, p); got != (p == want) {
			t.Errorf("device takes %q: %v", p, got)
		}
	}
}

func setSettleAfter(t *testing.T, d time.Duration) {
	was := settleAfter
	settleAfter = d
	t.Cleanup(func() { settleAfter = was })
}

func TestLockDuringPasswordChange(t *testing.T) {
	for name, pw := range map[string]string{"unlock with the new one": newPw, "unlock with the old one": oldPw} {
		t.Run(name, func(t *testing.T) {
			s, v := startCut(t)
			s.set(cuts{before: v.Lock})
			if err := ChangePassword(context.Background(), v, oldPw, newPw); err != nil {
				t.Errorf("change: %v", err)
			}

			checkSame(t, s, v, pw, newPw)
		})
	}
}

func TestPasswordChangeAnswerLost(t *testing.T) {
	s, v := startCut(t)
	s.set(cuts{after: drop})
	if err := ChangePassword(context.Background(), v, oldPw, newPw); err != nil {
		t.Errorf("the server took the change, but got: %v", err)
	}

	checkSame(t, s, v, newPw, newPw)
}

func TestPasswordChangeServerGone(t *testing.T) {
	for name, reached := range map[string]bool{"after it took the change": true, "before it took the change": false} {
		t.Run(name, func(t *testing.T) {
			setSettleAfter(t, time.Hour)
			s, v := startCut(t)
			want, c := oldPw, cuts{before: s.vanish}
			if reached {
				want, c = newPw, cuts{after: s.vanish}
			}

			s.set(c)

			if err := ChangePassword(context.Background(), v, oldPw, newPw); err == nil {
				t.Error("an unconfirmed change was reported as done")
			}

			if !opens(t, v, oldPw) || !opens(t, v, newPw) {
				t.Error("both passwords should open the vault until the server answers")
			}

			s.set(cuts{})
			settleAfter = 0
			checkSame(t, s, v, want, want)
		})
	}
}

func TestUnconfirmedPasswordStaysWhenUsed(t *testing.T) {
	setSettleAfter(t, 0)
	s, v := startCut(t)
	s.set(cuts{before: s.vanish})
	ChangePassword(context.Background(), v, oldPw, newPw)
	s.set(cuts{})

	again, err := vault.Unlock(v.Path(), newPw)
	if err != nil {
		t.Fatal(err)
	}

	if err := Sync(context.Background(), again); err != nil {
		t.Fatal(err)
	}

	if !opens(t, v, newPw) || !opens(t, v, oldPw) {
		t.Fatal("syncing locked out a password that opened the vault")
	}
}

func TestPasswordChangeRefused(t *testing.T) {
	s, v := startCut(t)
	s.CloseClientConnections()
	s.Listener.Close()
	if err := ChangePassword(context.Background(), v, oldPw, newPw); err == nil {
		t.Fatal("changed the password without a server")
	}

	if opens(t, v, newPw) || !opens(t, v, oldPw) {
		t.Fatal("a change that never left this device should keep the old password")
	}
}
