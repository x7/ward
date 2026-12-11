package ui

import (
	"context"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/widget"
	"github.com/x7/ward/remote"
	"github.com/x7/ward/vault"
)

type settingsModal struct {
	u    *UI
	tab  string
	tabs map[string]*widget.Clickable
	cls  widget.Clickable
	list widget.List

	theme    widget.Enum
	autoLock widget.Enum
	clip     widget.Enum
	icons    widget.Bool

	oldPw    *input
	newPw    *input
	newPw2   *input
	change   widget.Clickable
	changing bool
	pwMsg    string
	pwErr    bool

	server   *input
	email    *input
	syncPw   *input
	signUp   widget.Clickable
	signIn   widget.Clickable
	syncNow  widget.Clickable
	signOut  widget.Clickable
	syncBusy bool
	syncErr  string

	path      *input
	browse    widget.Clickable
	importBtn widget.Clickable
	exportBtn widget.Clickable
	dataMsg   string
	dataErr   bool
}

var settingsTabs = []segment{{"general", "General"}, {"security", "Security"}, {"sync", "Sync"}, {"data", "Import & export"}}

func (u *UI) openSettings(tab string) {
	s := &settingsModal{
		u:      u,
		tab:    tab,
		tabs:   map[string]*widget.Clickable{},
		oldPw:  newSecret("Current master password"),
		newPw:  newSecret("New master password"),
		newPw2: newSecret("Type the new password again"),
		server: newInput("https://ward.example.com"),
		email:  newInput("you@example.com"),
		syncPw: newSecret("Master password"),
		path:   newInput("Path to a .json or .csv export"),
	}

	s.list.Axis = layout.Vertical
	s.theme.Value = u.prefs.Theme
	s.autoLock.Value = strconv.Itoa(u.prefs.AutoLock)
	s.clip.Value = strconv.Itoa(u.prefs.ClipClear)
	s.icons.Value = u.prefs.Icons
	for _, t := range settingsTabs {
		s.tabs[t.key] = new(widget.Clickable)
	}

	u.settings = s
}

func (s *settingsModal) update(gtx C) {
	u := s.u
	if s.cls.Clicked(gtx) {
		u.settings = nil
	}

	for key, cl := range s.tabs {
		if cl.Clicked(gtx) {
			s.tab = key
		}
	}

	s.updatePrefs(gtx)
	s.updateSecurity(gtx)
	s.updateSync(gtx)
	s.updateData(gtx)
}

func (s *settingsModal) updatePrefs(gtx C) {
	u := s.u
	a, b := s.theme.Update(gtx), s.autoLock.Update(gtx)
	c, d := s.clip.Update(gtx), s.icons.Update(gtx)
	if !(a || b || c || d) {
		return
	}

	u.prefs.Theme = s.theme.Value
	u.prefs.AutoLock, _ = strconv.Atoi(s.autoLock.Value)
	u.prefs.ClipClear, _ = strconv.Atoi(s.clip.Value)
	u.prefs.Icons = s.icons.Value
	u.savePrefs()
	u.applyTheme()
}

func (s *settingsModal) updateSecurity(gtx C) {
	submitted := false
	for _, in := range []*input{s.oldPw, s.newPw, s.newPw2} {
		sub, _ := in.poll(gtx)
		submitted = submitted || sub
	}

	if !(s.change.Clicked(gtx) || submitted) || s.changing {
		return
	}

	if msg := checkNewPassword(s.newPw.Text(), s.newPw2.Text()); msg != "" {
		s.pwMsg, s.pwErr = msg, true
		return
	}

	u := s.u
	v := u.v
	oldPw, newPw := s.oldPw.Text(), s.newPw.Text()
	s.changing, s.pwMsg = true, ""
	u.async(func() error {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()

		return remote.ChangePassword(ctx, v, oldPw, newPw)
	}, func(err error) {
		s.changing = false
		if err != nil {
			s.pwMsg, s.pwErr = err.Error(), true
			return
		}

		s.oldPw.Clear()
		s.newPw.Clear()
		s.newPw2.Clear()
		s.pwMsg, s.pwErr = "Master password changed. Use the new one next time you unlock.", false
	})
}

func (s *settingsModal) updateSync(gtx C) {
	u := s.u
	for _, in := range []*input{s.server, s.email, s.syncPw} {
		in.poll(gtx)
	}

	if s.syncNow.Clicked(gtx) {
		u.syncNow()
	}

	if s.signOut.Clicked(gtx) {
		s.runSync(func(ctx context.Context) error { return remote.SignOut(ctx, u.v) })
	}

	server, email, pw := s.server.Text(), strings.TrimSpace(s.email.Text()), s.syncPw.Text()
	up, in := s.signUp.Clicked(gtx), s.signIn.Clicked(gtx)
	if !up && !in {
		return
	}

	if server == "" || email == "" || pw == "" {
		s.syncErr = "Fill in the server, your email and your master password."
		return
	}

	flow := pick(up, remote.SignUp, remote.SignIn)
	s.runSync(func(ctx context.Context) error { return flow(ctx, u.v, server, email, pw) })
}

func (s *settingsModal) runSync(work func(ctx context.Context) error) {
	u := s.u
	s.syncBusy, s.syncErr = true, ""
	u.async(func() error {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()

		return work(ctx)
	}, func(err error) {
		s.syncBusy = false
		if err != nil {
			s.syncErr = err.Error()
			return
		}

		s.syncPw.Clear()
		u.sync.err = nil
		u.reload()
	})
}

func (s *settingsModal) updateData(gtx C) {
	s.path.poll(gtx)
	if s.browse.Clicked(gtx) {
		s.pickFile()
	}

	if s.importBtn.Clicked(gtx) {
		s.importFile(strings.TrimSpace(s.path.Text()))
	}

	if s.exportBtn.Clicked(gtx) {
		s.u.askPassword("Export your vault?", "The export file is not encrypted. Anyone who gets it can read every password, so delete it once you're done.", "Export", s.export)
	}
}

func (s *settingsModal) pickFile() {
	tools := [][]string{
		{"zenity", "--file-selection", "--title=Choose an export file", "--file-filter=*.json *.csv"},
		{"kdialog", "--getopenfilename", ".", "*.json *.csv"},
	}

	for _, t := range tools {
		if _, err := exec.LookPath(t[0]); err == nil {
			s.runPicker(t)
			return
		}
	}

	s.dataMsg, s.dataErr = "No file picker found, type the path instead.", true
}

func (s *settingsModal) runPicker(cmd []string) {
	u := s.u
	var path string
	u.async(func() error {
		out, err := exec.Command(cmd[0], cmd[1:]...).Output()
		path = strings.TrimSpace(string(out))

		return err
	}, func(err error) {
		if err == nil && path != "" {
			s.path.SetText(path)
		}
	})
}

func (s *settingsModal) importFile(path string) {
	u := s.u
	if path == "" {
		s.dataMsg, s.dataErr = "Choose a file to import first.", true
		return
	}

	data, err := os.ReadFile(expandHome(path))
	if err != nil {
		s.dataMsg, s.dataErr = err.Error(), true
		return
	}

	items, source, err := vault.Import(data)
	if err == nil {
		err = u.v.AddMany(items)
	}

	if err != nil {
		s.dataMsg, s.dataErr = "Import failed: "+err.Error(), true
		return
	}

	u.changed()
	s.path.SetText("")
	s.dataMsg, s.dataErr = fmt.Sprintf("Imported %s from %s.", plural(len(items), "item"), source), false
}

func (s *settingsModal) export(string) error {
	raw, err := vault.Export(s.u.items)
	if err != nil {
		return err
	}

	dir := filepath.Join(expandHome("~"), "Downloads")
	if _, err := os.Stat(dir); err != nil {
		dir = expandHome("~")
	}

	path := filepath.Join(dir, "ward-export-"+time.Now().Format("2006-01-02")+".json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return err
	}

	s.dataMsg, s.dataErr = "Exported to "+path, false

	return nil
}

func expandHome(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || !strings.HasPrefix(p, "~") {
		return p
	}

	return filepath.Join(home, strings.TrimPrefix(p, "~"))
}

func (s *settingsModal) layout(gtx C) {
	s.update(gtx)
	u := s.u
	u.modalFrame(gtx, s, 640, 580, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(s.header),
			layout.Rigid(func(gtx C) D { return u.divider(gtx, u.th.Border) }),
			layout.Flexed(1, func(gtx C) D {
				return u.scroll(gtx, &s.list, 1, func(gtx C, _ int) D {
					return layout.Inset{Top: 22, Left: 24, Right: 24, Bottom: 24}.Layout(gtx, s.body)
				})
			}),
		)
	})
}

func (s *settingsModal) header(gtx C) D {
	u := s.u

	return layout.Inset{Top: 16, Left: 24, Right: 14}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D { return u.label(gtx, "Settings", fBold, 18, u.th.Text) }),
					layout.Rigid(func(gtx C) D { return u.iconButton(gtx, &s.cls, "x", u.th.Text3, 30) }),
				)
			}),
			vgap(10),
			layout.Rigid(s.tabBar),
		)
	})
}

func (s *settingsModal) tabBar(gtx C) D {
	u := s.u
	var kids []layout.FlexChild
	for _, t := range settingsTabs {
		cl := s.tabs[t.key]
		active := s.tab == t.key
		kids = append(kids, layout.Rigid(func(gtx C) D {
			return cl.Layout(gtx, func(gtx C) D {
				dims := layout.Inset{Top: 6, Bottom: 10, Right: 20}.Layout(gtx, func(gtx C) D {
					return u.label(gtx, t.label, pick(active, fSemi, fMedium), 14, pick(active || cl.Hovered(), u.th.Text, u.th.Text2))
				})
				if active {
					tw := dims.Size.X - gtx.Dp(20)
					fillRound(gtx, image.Rect(0, dims.Size.Y-gtx.Dp(2), tw, dims.Size.Y), gtx.Dp(1), u.th.Accent)
				}

				handCursor(gtx, dims.Size)

				return dims
			})
		}))
	}

	return layout.Flex{}.Layout(gtx, kids...)
}

func (s *settingsModal) body(gtx C) D {
	switch s.tab {
	case "security":
		return s.securityTab(gtx)
	case "sync":
		return s.syncTab(gtx)
	case "data":
		return s.dataTab(gtx)
	}

	return s.generalTab(gtx)
}

func (s *settingsModal) option(title, hint string, w W) layout.FlexChild {
	u := s.u

	return layout.Rigid(func(gtx C) D {
		return layout.Inset{Bottom: 22}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return u.labelWithHint(gtx, title, hint) }),
				vgap(10),
				layout.Rigid(w),
			)
		})
	})
}

func (s *settingsModal) generalTab(gtx C) D {
	u := s.u

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		s.option("Theme", "", func(gtx C) D {
			return u.segmented(gtx, &s.theme, []segment{{"dark", "Dark"}, {"light", "Light"}})
		}),
		s.option("Lock after", "Ward locks itself when you haven't touched it for this long.", func(gtx C) D {
			return u.segmented(gtx, &s.autoLock, []segment{{"1", "1 min"}, {"5", "5 min"}, {"10", "10 min"}, {"30", "30 min"}, {"60", "1 hour"}, {"0", "Never"}})
		}),
		s.option("Clear copied passwords after", "Only clears the clipboard if it still holds what Ward copied.", func(gtx C) D {
			return u.segmented(gtx, &s.clip, []segment{{"15", "15 sec"}, {"30", "30 sec"}, {"60", "1 min"}, {"0", "Never"}})
		}),
		layout.Rigid(func(gtx C) D {
			return u.toggle(gtx, &s.icons, "Show website icons", "Downloads each site's icon straight from the site. Icons are cached inside your encrypted vault.")
		}),
	)
}

func (s *settingsModal) message(msg string, isErr bool) layout.FlexChild {
	u := s.u

	return layout.Rigid(func(gtx C) D {
		if msg == "" {
			return D{}
		}

		return pad(12, 0, 0, 0, func(gtx C) D {
			return u.para(gtx, msg, 13, pick(isErr, u.th.Danger, u.th.OK))
		})(gtx)
	})
}

func (s *settingsModal) field(label string, in *input) layout.FlexChild {
	u := s.u

	return layout.Rigid(func(gtx C) D {
		return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return u.label(gtx, label, fMedium, 13, u.th.Text2) }),
				vgap(6),
				layout.Rigid(func(gtx C) D { return u.inputField(gtx, in) }),
			)
		})
	})
}

func (s *settingsModal) securityTab(gtx C) D {
	u := s.u
	sub := "Your master password encrypts the vault on this device."
	if u.v.Meta().Sync != nil {
		sub = "Changing it here also updates your sync account. Other devices will need to sign in again."
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.labelWithHint(gtx, "Change master password", sub) }),
		vgap(16),
		s.field("Current password", s.oldPw),
		s.field("New password", s.newPw),
		layout.Rigid(func(gtx C) D {
			return pad(0, 0, 14, 0, func(gtx C) D { return u.strengthRow(gtx, s.newPw.Text()) })(gtx)
		}),
		s.field("Confirm new password", s.newPw2),
		layout.Rigid(func(gtx C) D {
			label := pick(s.changing, "Changing…", "Change password")
			return pad(4, 0, 0, 0, func(gtx C) D {
				return u.button(gtx, &s.change, btn{style: btnPrimary, label: label, enabled: !s.changing})
			})(gtx)
		}),
		s.message(s.pwMsg, s.pwErr),
	)
}

func (s *settingsModal) syncTab(gtx C) D {
	if st := s.u.v.Meta().Sync; st != nil {
		return s.syncConnected(gtx, st)
	}

	u := s.u

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return u.labelWithHint(gtx, "Sync with a Ward server", "Run ward-server on a machine you control. Items are encrypted here before upload, the server only ever stores ciphertext.")
		}),
		vgap(18),
		s.field("Server", s.server),
		s.field("Email", s.email),
		s.field("Master password", s.syncPw),
		layout.Rigid(func(gtx C) D {
			return u.para(gtx, "Create account uses this vault's master password for the account. Signing in to an existing account switches this vault to that account's password and merges your items.", 12.5, u.th.Text3)
		}),
		vgap(16),
		layout.Rigid(func(gtx C) D {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return u.button(gtx, &s.signUp, btn{style: btnPrimary, label: "Create account", enabled: !s.syncBusy})
				}),
				hgap(8),
				layout.Rigid(func(gtx C) D {
					return u.button(gtx, &s.signIn, btn{label: "Sign in", enabled: !s.syncBusy})
				}),
			)
		}),
		s.message(pick(s.syncBusy, "Working…", s.syncErr), !s.syncBusy),
	)
}

func (s *settingsModal) syncConnected(gtx C, st *vault.SyncState) D {
	u := s.u
	status := "Last synced " + ago(st.LastSync, u.now)
	if u.sync.err != nil {
		status = "Last sync failed: " + u.sync.err.Error()
	}

	rows := []W{
		s.infoRow("Server", st.Server),
		s.infoRow("Account", st.Email),
		s.infoRow("Status", pick(u.sync.running, "Syncing…", status)),
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.group(gtx, rows) }),
		vgap(16),
		layout.Rigid(func(gtx C) D {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return u.button(gtx, &s.syncNow, btn{icon: "refresh-cw", label: "Sync now", enabled: !u.sync.running})
				}),
				hgap(8),
				layout.Rigid(func(gtx C) D {
					return u.button(gtx, &s.signOut, btn{style: btnDanger, icon: "log-out", label: "Sign out", enabled: !s.syncBusy})
				}),
			)
		}),
		s.message(s.syncErr, true),
		vgap(14),
		layout.Rigid(func(gtx C) D {
			return u.para(gtx, "Signing out keeps every item on this device. It just stops syncing.", 12.5, u.th.Text3)
		}),
	)
}

func (s *settingsModal) infoRow(label, value string) W {
	u := s.u

	return func(gtx C) D {
		return layout.Inset{Top: 11, Bottom: 11, Left: 14, Right: 14}.Layout(gtx, func(gtx C) D {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Dp(90)
					return u.label(gtx, label, fRegular, 13.5, u.th.Text3)
				}),
				layout.Flexed(1, func(gtx C) D { return u.para(gtx, value, 13.5, u.th.Text) }),
			)
		})
	}
}

func (s *settingsModal) dataTab(gtx C) D {
	u := s.u

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return u.labelWithHint(gtx, "Import", "Bitwarden JSON or CSV, 1Password CSV, Chrome, Firefox and Edge password exports, or a Ward export.")
		}),
		vgap(12),
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D { return u.inputField(gtx, s.path) }),
				hgap(8),
				layout.Rigid(func(gtx C) D { return u.button(gtx, &s.browse, btn{label: "Browse…", enabled: true}) }),
				hgap(8),
				layout.Rigid(func(gtx C) D {
					return u.button(gtx, &s.importBtn, btn{style: btnPrimary, label: "Import", enabled: true})
				}),
			)
		}),
		s.message(s.dataMsg, s.dataErr),
		vgap(28),
		layout.Rigid(func(gtx C) D {
			return u.labelWithHint(gtx, "Export", "Saves every item, trash excluded, to an unencrypted JSON file in your Downloads folder.")
		}),
		vgap(12),
		layout.Rigid(func(gtx C) D {
			return u.button(gtx, &s.exportBtn, btn{icon: "download", label: "Export vault…", enabled: true})
		}),
	)
}
