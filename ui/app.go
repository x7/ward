package ui

import (
	"context"
	"encoding/json"
	"image"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/app"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/x7/ward/remote"
	"github.com/x7/ward/vault"
)

type Prefs struct {
	Theme     string `json:"theme"`
	AutoLock  int    `json:"autoLockMinutes"`
	ClipClear int    `json:"clipboardSeconds"`
	Icons     bool   `json:"websiteIcons"`
	Sort      string `json:"sort"`
}

func defaultPrefs() Prefs {
	return Prefs{Theme: "dark", AutoLock: 10, ClipClear: 30, Icons: true, Sort: "name"}
}

type clipState struct {
	value string
	check bool
}

type syncStatus struct {
	running bool
	again   bool
	err     error
	fails   int
	queued  *time.Timer
	next    *time.Timer
}

type UI struct {
	w     *app.Window
	ops   op.Ops
	th    *Theme
	sh    *text.Shaper
	icons *iconCache
	mth   *material.Theme

	home  string
	prefs Prefs

	v         *vault.Vault
	live      atomic.Pointer[vault.Vault]
	showIcons atomic.Bool
	bridge    net.Listener
	items     []*vault.Item
	report    vault.Report
	breached  map[string]int
	favicons  *faviconStore

	lock     *lockScreen
	main     *mainScreen
	settings *settingsModal
	confirm  *confirmDialog
	toasts   []*toast

	mu      sync.Mutex
	pending []func()

	now      time.Time
	idle     idleClock
	activity int
	clip     clipState
	sync     syncStatus
}

func Run(home string) error {
	return newUI(home).run()
}

func (u *UI) run() error {
	for {
		switch e := u.w.Event().(type) {
		case app.DestroyEvent:
			u.quit()

			return e.Err
		default:
			u.handle(e)
		}
	}
}

// quit runs once the window is gone. Nothing is drawn after that, and the timer
// of a copied password won't get to run.
func (u *UI) quit() {
	u.lockVault()
	u.stopBridge()
	if u.clip.value != "" {
		clearClipboard(u.clip.value)
	}
}

func (u *UI) handle(e event.Event) {
	u.checkAutoLock()

	if e, ok := e.(app.FrameEvent); ok {
		gtx := app.NewContext(&u.ops, e)
		u.runPending()
		u.frame(gtx)
		e.Frame(gtx.Ops)
	}
}

func newUI(home string) *UI {
	u := &UI{
		w:        new(app.Window),
		sh:       newShaper(),
		icons:    newIconCache(),
		home:     home,
		prefs:    loadPrefs(home),
		breached: map[string]int{},
	}

	u.showIcons.Store(u.prefs.Icons)
	u.idle.limit.Store(int64(u.prefs.AutoLock))
	u.applyTheme()
	u.lock = newLockScreen(u)
	u.main = newMainScreen(u)
	u.favicons = newFaviconStore(u)
	u.startBridge()
	u.w.Option(
		app.Title("Ward"),
		app.Size(unit.Dp(1180), unit.Dp(760)),
		app.MinSize(unit.Dp(860), unit.Dp(560)),
	)

	return u
}

func (u *UI) applyTheme() {
	u.th = pick(u.prefs.Theme == "light", &lightTheme, &darkTheme)
	u.mth = material.NewTheme()
	u.mth.Shaper = u.sh
	u.mth.Fg = u.th.Text3
	u.mth.ContrastBg = u.th.Accent
}

func (u *UI) vaultPath() string {
	return filepath.Join(u.home, "vault.ward")
}

func loadPrefs(home string) Prefs {
	p := defaultPrefs()
	raw, err := os.ReadFile(filepath.Join(home, "prefs.json"))
	if err == nil {
		json.Unmarshal(raw, &p)
	}

	return p
}

func (u *UI) savePrefs() {
	u.showIcons.Store(u.prefs.Icons)
	u.idle.limit.Store(int64(u.prefs.AutoLock))
	raw, _ := json.MarshalIndent(u.prefs, "", "  ")
	os.MkdirAll(u.home, 0o700)
	os.WriteFile(filepath.Join(u.home, "prefs.json"), raw, 0o600)
}

func (u *UI) post(f func()) {
	u.mu.Lock()
	u.pending = append(u.pending, f)
	u.mu.Unlock()
	u.w.Invalidate()
}

func (u *UI) runPending() {
	u.mu.Lock()
	jobs := u.pending
	u.pending = nil
	u.mu.Unlock()

	for _, f := range jobs {
		f()
	}
}

func (u *UI) async(work func() error, done func(error)) {
	go func() {
		err := work()
		u.post(func() {
			done(err)
		})
	}()
}

func (u *UI) frame(gtx C) {
	u.now = gtx.Now
	u.handleKeys(gtx)
	fillRect(gtx, image.Rectangle{Max: gtx.Constraints.Max}, u.th.Bg)

	if u.v != nil {
		u.main.layout(gtx)
	}

	if u.v == nil {
		u.lock.layout(gtx)
	}

	u.layoutModals(gtx)
	u.layoutToasts(gtx)
	u.trackActivity(gtx)
	u.handleClipboard(gtx)
}

func (u *UI) layoutModals(gtx C) {
	if u.settings != nil {
		u.settings.layout(gtx)
	}

	if u.confirm != nil {
		u.confirm.layout(gtx)
	}
}

func (u *UI) handleKeys(gtx C) {
	for {
		ev, ok := gtx.Event(
			key.Filter{Name: key.NameEscape},
			key.Filter{Name: "L", Required: key.ModShortcut},
			key.Filter{Name: "F", Required: key.ModShortcut},
			key.Filter{Name: "N", Required: key.ModShortcut},
			key.Filter{Name: "S", Required: key.ModShortcut},
			key.Filter{Name: ",", Required: key.ModShortcut},
		)
		if !ok {
			return
		}

		e, ok := ev.(key.Event)
		if ok && e.State == key.Press {
			u.onKey(gtx, e)
		}
	}
}

func (u *UI) onKey(gtx C, e key.Event) {
	if e.Name == key.NameEscape {
		u.escape()
		return
	}

	if u.v == nil {
		return
	}

	switch e.Name {
	case "L":
		u.lockVault()
	case "F":
		u.main.focusSearch(gtx)
	case "N":
		u.main.newItem(vault.KindLogin)
	case "S":
		u.main.saveEdit()
	case ",":
		u.openSettings("general")
	}
}

func (u *UI) escape() {
	if u.confirm != nil {
		u.confirm = nil
		return
	}

	if u.settings != nil {
		u.settings = nil
		return
	}

	if u.v != nil {
		u.main.escape()
	}
}

func (u *UI) trackActivity(gtx C) {
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &u.activity)

	for {
		_, ok := gtx.Event(pointer.Filter{Target: &u.activity, Kinds: pointer.Move | pointer.Press}, key.Filter{Optional: key.ModShift})
		if !ok {
			return
		}

		u.idle.touch(u.now)
	}
}

// idleClock knows how long ago someone last touched Ward. The browser asks it
// too, from outside the window's goroutine.
type idleClock struct {
	touched atomic.Pointer[time.Time]
	limit   atomic.Int64
}

func (c *idleClock) touch(now time.Time) {
	c.touched.Store(&now)
}

func (c *idleClock) expired(now time.Time) bool {
	last, limit := c.touched.Load(), c.limit.Load()
	if last == nil || limit <= 0 {
		return false
	}

	// The monotonic clock stops while a Linux or Mac computer sleeps, and the
	// wall clock can be set back, so the longer of the two counts.
	idle := max(now.Sub(*last), now.Round(0).Sub(last.Round(0)))

	return idle >= time.Duration(limit)*time.Minute
}

// checkAutoLock runs before an event is handled, so that the first touch after
// a long break can't keep the vault open.
func (u *UI) checkAutoLock() {
	if u.v == nil || !u.idle.expired(time.Now()) {
		return
	}

	u.lockVault()
	u.notify(toastInfo, "Vault locked", "Locked after being idle")
}

// idleCheckEvery is how often an unlocked vault looks at the idle clock.
const idleCheckEvery = time.Second

// watchIdle wakes the window up once v has been idle for too long. A minimized
// window isn't drawn, so it can't rely on frames for that.
func (u *UI) watchIdle(v *vault.Vault) {
	time.AfterFunc(idleCheckEvery, func() {
		if u.live.Load() != v {
			return
		}

		if u.idle.expired(time.Now()) {
			u.w.Invalidate()
		}

		u.watchIdle(v)
	})
}

func (u *UI) copyText(gtx C, title, value string, secret bool) {
	gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(value))})
	if !secret || u.prefs.ClipClear <= 0 {
		u.notify(toastOK, title, "")
		return
	}

	u.clip.value = value
	secs := u.prefs.ClipClear
	time.AfterFunc(time.Duration(secs)*time.Second, func() {
		clearClipboard(value)
		u.post(func() {
			u.clip.check = true
		})
	})
	u.notify(toastOK, title, "Clears from the clipboard in "+plural(secs, "second"))
}

func (u *UI) handleClipboard(gtx C) {
	area := clip.Rect{}.Push(gtx.Ops)
	event.Op(gtx.Ops, &u.clip)
	area.Pop()
	if u.clip.check {
		u.clip.check = false
		gtx.Execute(clipboard.ReadCmd{Tag: &u.clip})
	}

	for {
		ev, ok := gtx.Event(transfer.TargetFilter{Target: &u.clip, Type: "application/text"})
		if !ok {
			return
		}

		if de, ok := ev.(transfer.DataEvent); ok {
			u.clearClipIfOurs(gtx, de)
		}
	}
}

func (u *UI) clearClipIfOurs(gtx C, de transfer.DataEvent) {
	r := de.Open()
	data, _ := io.ReadAll(r)
	r.Close()

	if u.clip.value != "" && string(data) == u.clip.value {
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(""))})
	}

	u.clip.value = ""
}

func (u *UI) unlocked(v *vault.Vault) {
	u.v = v
	u.idle.touch(time.Now())
	u.live.Store(v)
	u.watchIdle(v)
	u.main.reset()
	u.reload()
	u.favicons.load()
	u.sync.fails = 0
	u.syncNow()
}

func (u *UI) lockVault() {
	if u.v == nil {
		return
	}

	if u.clip.value != "" {
		u.clip.check = true
	}

	u.favicons.save()
	u.live.Store(nil)
	u.v.Lock()
	u.v = nil
	u.items = nil
	u.breached = map[string]int{}
	u.settings = nil
	u.confirm = nil
	u.main.reset()
	u.lock.reset()
	u.favicons.reset()
	u.w.Invalidate()
}

func (u *UI) reload() {
	if u.v == nil {
		return
	}

	u.items = u.v.Items()
	u.report = vault.Analyze(u.items)
	u.report.Breached = u.breached
	u.main.refresh()
}

func (u *UI) changed() {
	u.reload()
	u.queueSync()
}

func (u *UI) queueSync() {
	if u.v == nil || u.v.Meta().Sync == nil {
		return
	}

	if u.sync.queued != nil {
		u.sync.queued.Stop()
	}

	u.sync.queued = time.AfterFunc(2*time.Second, func() {
		u.post(u.syncNow)
	})
}

// syncEvery is how often an unlocked vault asks the server for changes made on
// other devices.
var syncEvery = time.Minute

// syncRetry is the wait after a first failed sync. It doubles with every
// failure after that, up to 32 times as long.
var syncRetry = 10 * time.Second

func (u *UI) retrySync() {
	if u.v == nil || u.v.Meta().Sync == nil {
		return
	}

	u.syncIn(syncRetry << min(u.sync.fails, 5))
	u.sync.fails++
}

func (u *UI) syncIn(d time.Duration) {
	if u.sync.next != nil {
		u.sync.next.Stop()
	}

	u.sync.next = time.AfterFunc(d, func() {
		u.post(u.syncNow)
	})
}

func (u *UI) syncNow() {
	if u.v == nil || u.v.Meta().Sync == nil {
		return
	}

	if u.sync.running {
		u.sync.again = true
		return
	}

	if u.sync.next != nil {
		u.sync.next.Stop()
	}

	v := u.v
	u.sync.running = true
	u.sync.again = false
	u.async(func() error {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()

		return remote.Sync(ctx, v)
	}, func(err error) {
		u.sync.running = false
		u.sync.err = err
		if u.v == v {
			u.reload()
		}

		if err == nil {
			u.sync.fails = 0
		}

		if u.sync.again {
			u.syncNow()
			if u.sync.running {
				return
			}
		}

		if err == remote.ErrSignedOut {
			u.notify(toastWarn, "Signed out of sync", "Sign in again from Settings to keep your devices in sync")
			return
		}

		if err != nil {
			u.retrySync()
			return
		}

		u.syncIn(syncEvery)
	})
}

func openURL(raw string) {
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}

	low := strings.ToLower(raw)
	if !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "http://") {
		return
	}

	cmds := map[string][]string{
		"darwin":  {"open", raw},
		"windows": {"rundll32", "url.dll,FileProtocolHandler", raw},
	}

	args := cmds[runtime.GOOS]
	if args == nil {
		args = []string{"xdg-open", raw}
	}

	exec.Command(args[0], args[1:]...).Start()
}
