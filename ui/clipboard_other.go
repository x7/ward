//go:build !windows

package ui

// clearClipboard leaves the clipboard to the next frame.
func clearClipboard(string) {}
