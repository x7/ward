package cli

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/x7/ward/bridge"
)

const (
	hostName    = "dev.ward.host"
	chromeID    = "bllefonlbdhlkobibgdlkabeblocibgj"
	firefoxID   = "ward@x7.dev"
	maxFromHost = 1 << 20
)

func isNativeHostCall(args []string) bool {
	if strings.HasPrefix(args[0], "chrome-extension://") {
		return true
	}

	return len(args) >= 2 && strings.HasSuffix(args[0], ".json") && args[1] == firefoxID
}

func nativeHost(home string) error {
	sock := bridge.SocketPath(home)
	for {
		err := relayOne(sock)
		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return err
		}
	}
}

func relayOne(sock string) error {
	var req bridge.Request
	if err := readMessage(os.Stdin, &req); err != nil {
		return err
	}

	rep, err := bridge.Ask(sock, req)
	if err != nil {
		rep = bridge.Reply{Error: "not-running", Message: err.Error()}
	}

	return writeMessage(os.Stdout, rep)
}

func readMessage(r io.Reader, v any) error {
	var n uint32
	if err := binary.Read(r, binary.NativeEndian, &n); err != nil {
		return err
	}

	if n > 64<<20 {
		return errors.New("message too large")
	}

	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return err
	}

	return json.Unmarshal(buf, v)
}

func writeMessage(w io.Writer, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}

	if len(raw) > maxFromHost {
		raw, _ = json.Marshal(bridge.Reply{Error: "reply too large"})
	}

	if err := binary.Write(w, binary.NativeEndian, uint32(len(raw))); err != nil {
		return err
	}

	_, err = w.Write(raw)

	return err
}

type hostManifest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Path        string   `json:"path"`
	Type        string   `json:"type"`
	Origins     []string `json:"allowed_origins,omitempty"`
	Extensions  []string `json:"allowed_extensions,omitempty"`
}

type browserDir struct {
	name    string
	profile string
	hosts   string
	firefox bool
}

func browserDirs(home string) []browserDir {
	if runtime.GOOS == "darwin" {
		sup := filepath.Join(home, "Library", "Application Support")
		return []browserDir{
			{"Chrome", filepath.Join(sup, "Google", "Chrome"), "NativeMessagingHosts", false},
			{"Chromium", filepath.Join(sup, "Chromium"), "NativeMessagingHosts", false},
			{"Brave", filepath.Join(sup, "BraveSoftware", "Brave-Browser"), "NativeMessagingHosts", false},
			{"Edge", filepath.Join(sup, "Microsoft Edge"), "NativeMessagingHosts", false},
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

func cmdBrowserSetup(_ string, _ []string) error {
	if runtime.GOOS == "windows" {
		return errors.New("browser setup on Windows isn't supported yet")
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}

	exe, _ = filepath.EvalSymlinks(exe)
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	done := 0
	for _, b := range browserDirs(home) {
		if _, err := os.Stat(b.profile); err != nil {
			continue
		}

		if err := writeHostManifest(b, exe); err != nil {
			return fmt.Errorf("%s: %w", b.name, err)
		}

		fmt.Printf("Set up %s\n", b.name)
		done++
	}

	if done == 0 {
		return errors.New("didn't find Chrome, Chromium, Brave, Edge, Vivaldi or Firefox")
	}

	fmt.Println("Now load the extension from the extension/ folder (see README).")

	return nil
}

func writeHostManifest(b browserDir, exe string) error {
	m := hostManifest{Name: hostName, Description: "Ward password manager", Path: exe, Type: "stdio"}
	if b.firefox {
		m.Extensions = []string{firefoxID}
	}

	if !b.firefox {
		m.Origins = []string{"chrome-extension://" + chromeID + "/"}
	}

	dir := filepath.Join(b.profile, b.hosts)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	raw, _ := json.MarshalIndent(m, "", "  ")

	return os.WriteFile(filepath.Join(dir, hostName+".json"), raw, 0o644)
}
