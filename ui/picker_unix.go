//go:build !windows

package ui

import (
	"errors"
	"os/exec"
	"runtime"
	"strings"
)

func chooseFile() (string, error) {
	tools := [][]string{
		{"zenity", "--file-selection", "--title=Choose an export file", "--file-filter=*.json *.csv"},
		{"kdialog", "--getopenfilename", ".", "*.json *.csv"},
	}

	if runtime.GOOS == "darwin" {
		tools = [][]string{{"osascript", "-e", `POSIX path of (choose file with prompt "Choose an export file" of type {"json", "csv"})`}}
	}

	for _, t := range tools {
		if _, err := exec.LookPath(t[0]); err == nil {
			return runPicker(t), nil
		}
	}

	return "", errors.New("No file picker found, type the path instead.")
}

func runPicker(cmd []string) string {
	out, err := exec.Command(cmd[0], cmd[1:]...).Output()
	if err != nil {
		return ""
	}

	return strings.TrimSpace(string(out))
}
