package ui

import (
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const cfUnicodeText = 13

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	openClipboard    = user32.NewProc("OpenClipboard")
	closeClipboard   = user32.NewProc("CloseClipboard")
	emptyClipboard   = user32.NewProc("EmptyClipboard")
	getClipboardData = user32.NewProc("GetClipboardData")
	globalLock       = kernel32.NewProc("GlobalLock")
	globalUnlock     = kernel32.NewProc("GlobalUnlock")
	globalSize       = kernel32.NewProc("GlobalSize")
	moveMemory       = kernel32.NewProc("RtlMoveMemory")
)

// clearClipboard empties the clipboard if it still holds value. Gio only
// touches the clipboard after drawing, which a minimized window never does.
func clearClipboard(value string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if !waitForClipboard() {
		return
	}

	defer closeClipboard.Call()

	if clipboardText() == value {
		emptyClipboard.Call()
	}
}

// waitForClipboard opens the clipboard, which only one program can do at a time.
func waitForClipboard() bool {
	for range 40 {
		if ok, _, _ := openClipboard.Call(0); ok != 0 {
			return true
		}

		time.Sleep(50 * time.Millisecond)
	}

	return false
}

func clipboardText() string {
	mem, _, _ := getClipboardData.Call(cfUnicodeText)
	if mem == 0 {
		return ""
	}

	ptr, _, _ := globalLock.Call(mem)
	if ptr == 0 {
		return ""
	}

	defer globalUnlock.Call(mem)

	size, _, _ := globalSize.Call(mem)
	text := make([]uint16, size/2+1)
	moveMemory.Call(uintptr(unsafe.Pointer(&text[0])), ptr, size/2*2)

	return windows.UTF16ToString(text)
}
