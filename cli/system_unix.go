//go:build !windows

package cli

import (
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"runtime"
)

const (
	ttyIn  = "/dev/tty"
	ttyOut = "/dev/tty"
)

func copyToClipboard(s string) error {
	tools := [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}}
	if runtime.GOOS == "darwin" {
		tools = [][]string{{"pbcopy"}}
	}

	for _, t := range tools {
		if _, err := exec.LookPath(t[0]); err == nil {
			return pipeTo(t, s)
		}
	}

	return errors.New("no clipboard tool found (install wl-clipboard or xclip)")
}

func pipeTo(cmd []string, s string) error {
	c := exec.Command(cmd[0], cmd[1:]...)
	in, err := c.StdinPipe()
	if err != nil {
		return err
	}

	if err := c.Start(); err != nil {
		return err
	}

	io.WriteString(in, s)
	in.Close()

	return c.Wait()
}

func browserDirs(home string) []browserDir {
	if runtime.GOOS == "darwin" {
		sup := filepath.Join(home, "Library", "Application Support")
		return []browserDir{
			{"Chrome", filepath.Join(sup, "Google", "Chrome"), "NativeMessagingHosts", false},
			{"Chromium", filepath.Join(sup, "Chromium"), "NativeMessagingHosts", false},
			{"Brave", filepath.Join(sup, "BraveSoftware", "Brave-Browser"), "NativeMessagingHosts", false},
			{"Edge", filepath.Join(sup, "Microsoft Edge"), "NativeMessagingHosts", false},
			{"Vivaldi", filepath.Join(sup, "Vivaldi"), "NativeMessagingHosts", false},
			{"Firefox", filepath.Join(sup, "Mozilla"), "NativeMessagingHosts", true},
		}
	}

	cfg := filepath.Join(home, ".config")

	return []browserDir{
		{"Chrome", filepath.Join(cfg, "google-chrome"), "NativeMessagingHosts", false},
		{"Chromium", filepath.Join(cfg, "chromium"), "NativeMessagingHosts", false},
		{"Brave", filepath.Join(cfg, "BraveSoftware", "Brave-Browser"), "NativeMessagingHosts", false},
		{"Edge", filepath.Join(cfg, "microsoft-edge"), "NativeMessagingHosts", false},
		{"Vivaldi", filepath.Join(cfg, "vivaldi"), "NativeMessagingHosts", false},
		{"Firefox", filepath.Join(home, ".mozilla"), "native-messaging-hosts", true},
	}
}

func registerHost(b browserDir, _, exe string) error {
	return writeHostManifest(b, filepath.Join(b.profile, b.hosts), exe)
}
