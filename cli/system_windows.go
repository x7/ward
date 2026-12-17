package cli

import (
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	ttyIn  = "CONIN$"
	ttyOut = "CONOUT$"

	cfUnicodeText = 13
	gmemMoveable  = 2
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	openClipboard    = user32.NewProc("OpenClipboard")
	closeClipboard   = user32.NewProc("CloseClipboard")
	emptyClipboard   = user32.NewProc("EmptyClipboard")
	setClipboardData = user32.NewProc("SetClipboardData")
	globalAlloc      = kernel32.NewProc("GlobalAlloc")
	globalFree       = kernel32.NewProc("GlobalFree")
	globalLock       = kernel32.NewProc("GlobalLock")
	globalUnlock     = kernel32.NewProc("GlobalUnlock")
	moveMemory       = kernel32.NewProc("RtlMoveMemory")
)

func copyToClipboard(s string) error {
	text, err := windows.UTF16FromString(s)
	if err != nil {
		return err
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if ok, _, err := openClipboard.Call(0); ok == 0 {
		return err
	}

	defer closeClipboard.Call()
	emptyClipboard.Call()

	return setClipboardText(text)
}

func setClipboardText(text []uint16) error {
	size := uintptr(len(text) * 2)
	mem, _, err := globalAlloc.Call(gmemMoveable, size)
	if mem == 0 {
		return err
	}

	ptr, _, err := globalLock.Call(mem)
	if ptr == 0 {
		globalFree.Call(mem)
		return err
	}

	moveMemory.Call(ptr, uintptr(unsafe.Pointer(&text[0])), size)
	globalUnlock.Call(mem)

	if ok, _, err := setClipboardData.Call(cfUnicodeText, mem); ok == 0 {
		globalFree.Call(mem)
		return err
	}

	return nil
}

func browserDirs(home string) []browserDir {
	local := filepath.Join(home, "AppData", "Local")
	chrome := `Software\Google\Chrome\NativeMessagingHosts`

	return []browserDir{
		{"Chrome", filepath.Join(local, "Google", "Chrome"), chrome, false},
		{"Chromium", filepath.Join(local, "Chromium"), `Software\Chromium\NativeMessagingHosts`, false},
		{"Brave", filepath.Join(local, "BraveSoftware", "Brave-Browser"), chrome, false},
		{"Edge", filepath.Join(local, "Microsoft", "Edge"), `Software\Microsoft\Edge\NativeMessagingHosts`, false},
		{"Vivaldi", filepath.Join(local, "Vivaldi"), chrome, false},
		{"Firefox", filepath.Join(home, "AppData", "Roaming", "Mozilla"), `Software\Mozilla\NativeMessagingHosts`, true},
	}
}

func registerHost(b browserDir, wardHome, exe string) error {
	kind := "chromium"
	if b.firefox {
		kind = "firefox"
	}

	dir := filepath.Join(wardHome, "browser", kind)
	if err := writeHostManifest(b, dir, exe); err != nil {
		return err
	}

	key, _, err := registry.CreateKey(registry.CURRENT_USER, b.hosts+`\`+hostName, registry.SET_VALUE)
	if err != nil {
		return err
	}

	defer key.Close()

	return key.SetStringValue("", filepath.Join(dir, hostName+".json"))
}
