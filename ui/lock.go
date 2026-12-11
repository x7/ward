package ui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/widget"
	"github.com/x7/ward/remote"
	"github.com/x7/ward/vault"
)

type lockMode int

const (
	modeUnlock lockMode = iota
	modeCreate
	modeSignIn
)

type lockScreen struct {
	u    *UI
	mode lockMode

	pw     *input
	pw2    *input
	server *input
	email  *input

	submit    widget.Clickable
	toSignIn  widget.Clickable
	toCreate  widget.Clickable
	wantFocus bool
	busy      bool
	err       string
}

func newLockScreen(u *UI) *lockScreen {
	l := &lockScreen{
		u:      u,
		pw:     newSecret("Master password"),
		pw2:    newSecret("Type it again"),
		server: newInput("https://ward.example.com"),
		email:  newInput("you@example.com"),
	}

	l.reset()

	return l
}

func (l *lockScreen) reset() {
	l.mode = pick(vault.Exists(l.u.vaultPath()), modeUnlock, modeCreate)
	l.pw.Clear()
	l.pw2.Clear()
	l.err = ""
	l.busy = false
	l.wantFocus = true
}

func (l *lockScreen) setMode(m lockMode) {
	l.mode = m
	l.err = ""
	l.wantFocus = true
}

func (l *lockScreen) update(gtx C) {
	submitted := false
	for _, in := range []*input{l.pw, l.pw2, l.server, l.email} {
		s, _ := in.poll(gtx)
		submitted = submitted || s
	}

	if l.submit.Clicked(gtx) || submitted {
		l.submitForm()
	}

	if l.toSignIn.Clicked(gtx) {
		l.setMode(modeSignIn)
	}

	if l.toCreate.Clicked(gtx) {
		l.setMode(modeCreate)
	}

	if l.wantFocus {
		l.wantFocus = false
		l.u.focus(gtx, pick(l.mode == modeSignIn, l.server, l.pw))
	}
}

func (l *lockScreen) submitForm() {
	if l.busy {
		return
	}

	switch l.mode {
	case modeUnlock:
		l.unlock()
	case modeCreate:
		l.create()
	case modeSignIn:
		l.signIn()
	}
}

func (l *lockScreen) run(work func() (*vault.Vault, error)) {
	l.busy = true
	l.err = ""
	var v *vault.Vault
	l.u.async(func() error {
		var err error
		v, err = work()

		return err
	}, func(err error) {
		l.busy = false
		if err != nil {
			l.err = err.Error()
			l.wantFocus = true

			return
		}

		l.pw.Clear()
		l.pw2.Clear()
		l.u.unlocked(v)
	})
}

func (l *lockScreen) unlock() {
	pw := l.pw.Text()
	if pw == "" {
		return
	}

	path := l.u.vaultPath()
	l.run(func() (*vault.Vault, error) {
		return vault.Unlock(path, pw)
	})
}

func (l *lockScreen) create() {
	pw := l.pw.Text()
	if msg := checkNewPassword(pw, l.pw2.Text()); msg != "" {
		l.err = msg
		return
	}

	path := l.u.vaultPath()
	l.run(func() (*vault.Vault, error) {
		if err := os.MkdirAll(l.u.home, 0o700); err != nil {
			return nil, err
		}

		return vault.Create(path, pw)
	})
}

func checkNewPassword(pw, again string) string {
	if len([]rune(pw)) < 8 {
		return "Use at least 8 characters for your master password."
	}

	if pw != again {
		return "The two passwords don't match."
	}

	return ""
}

func (l *lockScreen) signIn() {
	server, email, pw := l.server.Text(), strings.TrimSpace(l.email.Text()), l.pw.Text()
	if server == "" || email == "" || pw == "" {
		l.err = "Fill in the server, your email and your master password."
		return
	}

	path := l.u.vaultPath()
	l.run(func() (*vault.Vault, error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		os.MkdirAll(l.u.home, 0o700)

		return remote.SignInNew(ctx, path, server, email, pw)
	})
}

func (l *lockScreen) layout(gtx C) D {
	l.update(gtx)
	u := l.u

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D {
			return layout.Center.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(360))
				gtx.Constraints.Min.X = gtx.Constraints.Max.X

				return l.form(gtx)
			})
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Bottom: 18}.Layout(gtx, func(gtx C) D {
				gtx = fullWidth(gtx)
				msg := "Ward encrypts everything on this device before it's saved or synced"

				return u.text(gtx, txt{str: msg, font: fRegular, size: 12.5, col: u.th.Text3, align: text.Middle})
			})
		}),
	)
}

func (l *lockScreen) form(gtx C) D {
	l.pw.big = l.mode == modeUnlock
	switch l.mode {
	case modeCreate:
		return l.createForm(gtx)
	case modeSignIn:
		return l.signInForm(gtx)
	}

	return l.unlockForm(gtx)
}

func (l *lockScreen) heading(title, sub string) []layout.FlexChild {
	u := l.u

	return []layout.FlexChild{
		layout.Rigid(func(gtx C) D {
			return u.label(gtx, title, fBold, 26, u.th.Text)
		}),
		vgap(6),
		layout.Rigid(func(gtx C) D {
			return u.para(gtx, sub, 14, u.th.Text2)
		}),
		vgap(24),
	}
}

func (l *lockScreen) errorLine() layout.FlexChild {
	return layout.Rigid(func(gtx C) D {
		if l.err == "" {
			return D{}
		}

		return pad(10, 0, 0, 0, func(gtx C) D {
			return l.u.para(gtx, l.err, 13, l.u.th.Danger)
		})(gtx)
	})
}

func (l *lockScreen) primary(label, busyLabel string) layout.FlexChild {
	return layout.Rigid(func(gtx C) D {
		return pad(16, 0, 0, 0, func(gtx C) D {
			lbl := pick(l.busy, busyLabel, label)

			return l.u.button(gtx, &l.submit, btn{style: btnPrimary, label: lbl, enabled: !l.busy, wide: true})
		})(gtx)
	})
}

func (l *lockScreen) field(label string, in *input) []layout.FlexChild {
	u := l.u

	return []layout.FlexChild{
		layout.Rigid(func(gtx C) D {
			return u.label(gtx, label, fMedium, 13, u.th.Text2)
		}),
		vgap(6),
		layout.Rigid(func(gtx C) D {
			return u.inputField(gtx, in)
		}),
		vgap(14),
	}
}

func (l *lockScreen) link(cl *widget.Clickable, label string) layout.FlexChild {
	u := l.u

	return layout.Rigid(func(gtx C) D {
		return pad(18, 0, 0, 0, func(gtx C) D {
			return layout.Center.Layout(gtx, func(gtx C) D {
				return cl.Layout(gtx, func(gtx C) D {
					dims := u.label(gtx, label, fMedium, 13.5, pick(cl.Hovered(), u.th.Text, u.th.AccentText))
					handCursor(gtx, dims.Size)

					return dims
				})
			})
		})(gtx)
	})
}

func (l *lockScreen) unlockForm(gtx C) D {
	path := l.u.vaultPath()
	if home, err := os.UserHomeDir(); err == nil {
		path = strings.Replace(path, home, "~", 1)
	}

	kids := l.heading("Unlock Ward", path)
	kids = append(kids,
		layout.Rigid(func(gtx C) D {
			return l.u.inputField(gtx, l.pw)
		}),
		l.errorLine(),
		l.primary("Unlock", "Unlocking…"),
	)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
}

func (l *lockScreen) createForm(gtx C) D {
	kids := l.heading("Set up Ward", "Pick a master password. It encrypts your whole vault and can't be recovered if you forget it.")
	kids = append(kids, l.field("Master password", l.pw)...)
	kids = append(kids, layout.Rigid(func(gtx C) D {
		return l.u.strengthRow(gtx, l.pw.Text())
	}), vgap(18))
	kids = append(kids, l.field("Confirm master password", l.pw2)...)
	kids = append(kids,
		l.errorLine(),
		l.primary("Create vault", "Creating…"),
		l.link(&l.toSignIn, "Already use Ward? Sign in to your sync server"),
	)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
}

func (l *lockScreen) signInForm(gtx C) D {
	kids := l.heading("Sign in to sync", "Use the email and master password of your account on a Ward server.")
	kids = append(kids, l.field("Server", l.server)...)
	kids = append(kids, l.field("Email", l.email)...)
	kids = append(kids, l.field("Master password", l.pw)...)
	kids = append(kids,
		l.errorLine(),
		l.primary("Sign in", "Signing in…"),
		l.link(&l.toCreate, "Create a new vault instead"),
	)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
}

func (u *UI) strengthRow(gtx C, pw string) D {
	if pw == "" {
		return D{}
	}

	bits := vault.EstimateBits(pw)
	s := vault.StrengthOfBits(bits)

	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return u.strengthMeter(gtx, int(s), 28)
		}),
		hgap(10),
		layout.Rigid(func(gtx C) D {
			return u.label(gtx, fmt.Sprintf("%s · about %d bits", s, int(bits)), fRegular, 12.5, u.th.Text2)
		}),
	)
}
