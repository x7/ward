package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/x7/ward/remote"
	"github.com/x7/ward/vault"
	"golang.org/x/term"
)

const usage = `Usage: ward [command]

Without a command Ward opens the desktop app.

Commands:
  ls [search]              list items
  get <search> [field]     print a field, password by default (-c copies it)
  otp <search>             print the current one-time code (-c copies it)
  gen [-l 24] [-w 5]       generate a password, or a passphrase with -w
  import <file>            import a Bitwarden, 1Password, browser or Ward export
  sync                     sync with your Ward server
  browser-setup            connect the browser extension to this install
  help                     show this help
`

type cmdFunc func(home string, args []string) error

func Run(home string, args []string) int {
	cmds := map[string]cmdFunc{
		"ls":     cmdList,
		"get":    cmdGet,
		"otp":    cmdOTP,
		"gen":    cmdGen,
		"import": cmdImport,
		"sync":   cmdSync,

		"browser-setup": cmdBrowserSetup,
	}

	if isNativeHostCall(args) {
		return exitCode(nativeHost(home))
	}

	name := args[0]
	if name == "help" || name == "-h" || name == "--help" {
		fmt.Print(usage)
		return 0
	}

	cmd := cmds[name]
	if cmd == nil {
		fmt.Fprintf(os.Stderr, "ward: unknown command %q\n\n%s", name, usage)
		return 2
	}

	return exitCode(cmd(home, args[1:]))
}

func exitCode(err error) int {
	if err != nil {
		fmt.Fprintln(os.Stderr, "ward:", err)
		return 1
	}

	return 0
}

func open(home string) (*vault.Vault, error) {
	path := filepath.Join(home, "vault.ward")
	if !vault.Exists(path) {
		return nil, errors.New("no vault yet, run ward without arguments to set one up")
	}

	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, errors.New("need a terminal to ask for the master password")
	}

	defer tty.Close()

	fmt.Fprint(tty, "Master password: ")
	pw, err := term.ReadPassword(int(tty.Fd()))
	fmt.Fprintln(tty)
	if err != nil {
		return nil, err
	}

	v, err := vault.Unlock(path, string(pw))
	vault.Wipe(pw)

	return v, err
}

func live(v *vault.Vault, q string) []*vault.Item {
	var ret []*vault.Item
	for _, it := range v.Items() {
		if it.Trashed == 0 && it.Matches(q) {
			ret = append(ret, it)
		}
	}

	return ret
}

func cmdList(home string, args []string) error {
	v, err := open(home)
	if err != nil {
		return err
	}

	defer v.Lock()

	tw := tabwriter.NewWriter(os.Stdout, 2, 4, 3, ' ', 0)
	for _, it := range live(v, strings.Join(args, " ")) {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", it.Title, it.Subtitle(), it.Kind.Name())
	}

	return tw.Flush()
}

func pickOne(v *vault.Vault, q string) (*vault.Item, error) {
	items := live(v, q)
	for _, it := range items {
		if strings.EqualFold(it.Title, q) {
			return it, nil
		}
	}

	if len(items) == 1 {
		return items[0], nil
	}

	if len(items) == 0 {
		return nil, fmt.Errorf("nothing matches %q", q)
	}

	names := make([]string, len(items))
	for i, it := range items {
		names[i] = "  " + it.Title + "  " + it.Subtitle()
	}

	return nil, fmt.Errorf("%q matches %d items, be more specific:\n%s", q, len(items), strings.Join(names, "\n"))
}

func splitFlags(args []string) ([]string, bool) {
	var rest []string
	copyIt := false
	for _, a := range args {
		if a == "-c" || a == "--copy" {
			copyIt = true
			continue
		}

		rest = append(rest, a)
	}

	return rest, copyIt
}

func cmdGet(home string, args []string) error {
	args, copyIt := splitFlags(args)
	if len(args) == 0 {
		return errors.New("usage: ward get <search> [field]")
	}

	field := "password"
	if len(args) > 1 {
		field = strings.ToLower(args[len(args)-1])
		args = args[:len(args)-1]
	}

	v, err := open(home)
	if err != nil {
		return err
	}

	defer v.Lock()

	it, err := pickOne(v, strings.Join(args, " "))
	if err != nil {
		return err
	}

	value := fieldValue(it, field)
	if value == "" {
		return fmt.Errorf("%s has no %s", it.Title, field)
	}

	v.Touch(it.ID)

	return output(value, copyIt)
}

func fieldValue(it *vault.Item, field string) string {
	switch field {
	case "url", "website":
		return strings.Join(it.URLs, "\n")
	case "notes", "note":
		return it.Notes
	case "title":
		return it.Title
	}

	if v := it.Get(field); v != "" {
		return v
	}

	for _, c := range it.Custom {
		if strings.EqualFold(c.Name, field) {
			return c.Value
		}
	}

	return ""
}

func cmdOTP(home string, args []string) error {
	args, copyIt := splitFlags(args)
	if len(args) == 0 {
		return errors.New("usage: ward otp <search>")
	}

	v, err := open(home)
	if err != nil {
		return err
	}

	defer v.Lock()

	it, err := pickOne(v, strings.Join(args, " "))
	if err != nil {
		return err
	}

	t, err := vault.ParseTOTP(it.Get("totp"))
	if err != nil {
		return fmt.Errorf("%s has no one-time code set up", it.Title)
	}

	now := time.Now()
	fmt.Fprintf(os.Stderr, "valid for %ds\n", int(t.Remaining(now).Seconds()))

	return output(t.At(now), copyIt)
}

func cmdGen(home string, args []string) error {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	o := vault.DefaultGen()
	fs.IntVar(&o.Length, "l", o.Length, "length")
	words := fs.Int("w", 0, "make a passphrase with this many words")
	noSym := fs.Bool("no-symbols", false, "letters and numbers only")
	copyIt := fs.Bool("c", false, "copy instead of printing")
	if err := fs.Parse(args); err != nil {
		return err
	}

	o.Symbols = !*noSym
	if *words > 0 {
		o.Words, o.WordCount = true, *words
	}

	return output(vault.Generate(o), *copyIt)
}

func cmdImport(home string, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: ward import <file>")
	}

	data, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}

	items, source, err := vault.Import(data)
	if err != nil {
		return err
	}

	v, err := open(home)
	if err != nil {
		return err
	}

	defer v.Lock()

	if err := v.AddMany(items); err != nil {
		return err
	}

	fmt.Printf("Imported %d items from %s.\n", len(items), source)

	return nil
}

func cmdSync(home string, args []string) error {
	v, err := open(home)
	if err != nil {
		return err
	}

	defer v.Lock()

	if v.Meta().Sync == nil {
		return errors.New("sync isn't set up, sign in from Settings > Sync in the app first")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	if err := remote.Sync(ctx, v); err != nil {
		return err
	}

	fmt.Println("Synced.")

	return nil
}

func output(value string, copyIt bool) error {
	if !copyIt {
		fmt.Println(value)
		return nil
	}

	if err := copyToClipboard(value); err != nil {
		return err
	}

	fmt.Fprintln(os.Stderr, "Copied to the clipboard.")

	return nil
}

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
