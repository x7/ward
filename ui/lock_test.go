package ui

import (
	"image"
	"testing"
	"time"
	"unsafe"

	"gioui.org/app"
	gioinput "gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"github.com/x7/ward/bridge"
	"github.com/x7/ward/vault"
)

func TestLockButton(t *testing.T) {
	u := newUI(t.TempDir())
	defer u.stopBridge()

	v, err := vault.Create(u.vaultPath(), "correct horse")
	if err != nil {
		t.Fatal(err)
	}

	it := vault.NewItem(vault.KindLogin)
	it.Title = "Router"
	if err := v.Put(it); err != nil {
		t.Fatal(err)
	}

	var ops op.Ops
	var router gioinput.Router
	frame := func() {
		ops.Reset()
		u.frame(layout.Context{
			Ops:         &ops,
			Now:         time.Now(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1180, 760)),
			Source:      router.Source(),
		})
		router.Frame(&ops)
	}

	u.now = time.Now()
	u.unlocked(v)
	u.main.select_(it.ID)
	frame()
	if u.v == nil {
		t.Fatal("the vault locked before the button was clicked")
	}

	u.main.lockBtn.Click()
	u.lock.wantFocus = false
	frame()

	if u.v != nil || u.items != nil {
		t.Fatal("the vault is still open after clicking the lock button")
	}

	if u.lock.wantFocus {
		t.Fatal("the lock screen was not drawn in the frame that locked the vault")
	}

	frame()
}

// asleep moves only the wall clock reading of t back, which is how a time from
// before a sleep looks afterwards: the monotonic clock stood still.
func asleep(t *testing.T, at time.Time, d time.Duration) time.Time {
	t.Helper()
	now := at
	wall := (*uint64)(unsafe.Pointer(&at))
	*wall -= uint64(d/time.Second) << 30
	if now.Sub(at) != 0 || now.Round(0).Sub(at.Round(0)) != d {
		t.Fatal("time.Time isn't laid out as this test expects")
	}

	return at
}

func TestAutoLockWithoutDrawing(t *testing.T) {
	cases := map[string]struct {
		last func(now time.Time) time.Time
		open bool
	}{
		"in use":           {func(now time.Time) time.Time { return now.Add(-time.Minute) }, true},
		"minimized":        {func(now time.Time) time.Time { return now.Add(-11 * time.Minute) }, false},
		"woken from sleep": {func(now time.Time) time.Time { return asleep(t, now, 8*time.Hour) }, false},
		"clock set back":   {func(now time.Time) time.Time { return asleep(t, now.Add(-11*time.Minute), -time.Hour) }, false},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			u := newUI(t.TempDir())
			defer u.stopBridge()

			v, err := vault.Create(u.vaultPath(), "correct horse")
			if err != nil {
				t.Fatal(err)
			}

			it := vault.NewItem(vault.KindLogin)
			it.URLs = []string{"https://router.example"}
			it.Set("password", "hunter2")
			if err := v.Put(it); err != nil {
				t.Fatal(err)
			}

			u.unlocked(v)
			defer u.lockVault()
			u.idle.touch(c.last(time.Now()))

			rep := u.handleBridge(bridge.Request{Op: "fill", ID: it.ID, URL: "https://router.example"})
			if got := rep.Password != ""; got != c.open {
				t.Errorf("the browser got a password: %v, want %v", got, c.open)
			}

			// What the window sends when it's woken up but not drawn.
			u.handle(app.ConfigEvent{})
			if got := u.v != nil; got != c.open {
				t.Errorf("the vault is open: %v, want %v", got, c.open)
			}
		})
	}
}
