package ui

import (
	"testing"
	"time"
	"unsafe"

	gioinput "gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"golang.org/x/sys/windows"
)

func readClipboard(t *testing.T) string {
	t.Helper()
	if !waitForClipboard() {
		t.Fatal("the clipboard is busy")
	}

	defer closeClipboard.Call()

	return clipboardText()
}

func writeClipboard(t *testing.T, s string) {
	t.Helper()
	if !waitForClipboard() {
		t.Fatal("the clipboard is busy")
	}

	defer closeClipboard.Call()
	emptyClipboard.Call()

	text, err := windows.UTF16FromString(s)
	if err != nil {
		t.Fatal(err)
	}

	size := uintptr(len(text) * 2)
	mem, _, _ := kernel32.NewProc("GlobalAlloc").Call(2, size)
	ptr, _, _ := globalLock.Call(mem)
	moveMemory.Call(ptr, uintptr(unsafe.Pointer(&text[0])), size)
	globalUnlock.Call(mem)
	if ok, _, err := user32.NewProc("SetClipboardData").Call(cfUnicodeText, mem); ok == 0 {
		t.Fatal(err)
	}
}

func TestCopiedPasswordClearsWithoutDrawing(t *testing.T) {
	before := readClipboard(t)
	defer writeClipboard(t, before)

	cases := map[string]struct{ held, want string }{
		"still the password":   {"pässwörd 🔑", ""},
		"something else since": {"shopping list", "shopping list"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			u := newUI(t.TempDir())
			defer u.stopBridge()
			u.prefs.ClipClear = 1

			var ops op.Ops
			var router gioinput.Router
			u.copyText(layout.Context{Ops: &ops, Source: router.Source()}, "Password copied", "pässwörd 🔑", true)
			writeClipboard(t, c.held)
			if got := readClipboard(t); got != c.held {
				t.Fatalf("the clipboard holds %q before the test starts, want %q", got, c.held)
			}

			time.Sleep(2 * time.Second)
			if got := readClipboard(t); got != c.want {
				t.Errorf("the clipboard holds %q, want %q", got, c.want)
			}
		})
	}
}

func TestQuittingClearsCopiedPassword(t *testing.T) {
	before := readClipboard(t)
	defer writeClipboard(t, before)

	cases := map[string]struct {
		copied    string
		clipClear int
		held      string
		want      string
	}{
		"still the password":   {"pässwörd 🔑", 30, "pässwörd 🔑", ""},
		"something else since": {"pässwörd 🔑", 30, "shopping list", "shopping list"},
		"never clear":          {"pässwörd 🔑", 0, "pässwörd 🔑", "pässwörd 🔑"},
		"nothing copied":       {"", 30, "shopping list", "shopping list"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			u := newUI(t.TempDir())
			u.prefs.ClipClear = c.clipClear
			if c.copied != "" {
				var ops op.Ops
				var router gioinput.Router
				u.copyText(layout.Context{Ops: &ops, Source: router.Source()}, "Password copied", c.copied, true)
			}

			writeClipboard(t, c.held)
			u.quit()
			if got := readClipboard(t); got != c.want {
				t.Errorf("the clipboard holds %q, want %q", got, c.want)
			}
		})
	}
}
