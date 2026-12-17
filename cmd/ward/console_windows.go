package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func dropOwnConsole() {
	kernel32 := windows.NewLazySystemDLL("kernel32.dll")
	pids := make([]uint32, 2)
	n, _, _ := kernel32.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	if n == 1 {
		kernel32.NewProc("FreeConsole").Call()
	}
}
