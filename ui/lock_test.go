package ui

import (
	"image"
	"testing"
	"time"

	gioinput "gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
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
