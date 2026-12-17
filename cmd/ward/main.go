package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"gioui.org/app"
	"github.com/x7/ward/cli"
	"github.com/x7/ward/ui"
)

func homeDir() string {
	if h := os.Getenv("WARD_HOME"); h != "" {
		return h
	}

	if runtime.GOOS == "linux" {
		if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
			return filepath.Join(xdg, "ward")
		}

		home, _ := os.UserHomeDir()

		return filepath.Join(home, ".local", "share", "ward")
	}

	dir, _ := os.UserConfigDir()

	return filepath.Join(dir, "Ward")
}

func main() {
	home := homeDir()
	if len(os.Args) > 1 {
		os.Exit(cli.Run(home, os.Args[1:]))
	}

	dropOwnConsole()

	go func() {
		if err := ui.Run(home); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		os.Exit(0)
	}()
	app.Main()
}
