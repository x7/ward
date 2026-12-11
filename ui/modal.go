package ui

import (
	"image"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/x7/ward/vault"
)

func (u *UI) modalFrame(gtx C, tag event.Tag, width, height unit.Dp, body W) {
	full := image.Rectangle{Max: gtx.Constraints.Max}
	fillRect(gtx, full, u.th.Scrim)
	area := clip.Rect(full).Push(gtx.Ops)
	event.Op(gtx.Ops, tag)
	area.Pop()
	for {
		if _, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press}); !ok {
			break
		}
	}

	w := min(gtx.Dp(width), full.Dx()-gtx.Dp(48))
	mg := gtx
	mg.Constraints.Min = image.Pt(w, 0)
	mg.Constraints.Max = image.Pt(w, full.Dy()-gtx.Dp(48))
	if height > 0 {
		h := min(gtx.Dp(height), mg.Constraints.Max.Y)
		mg.Constraints = layout.Exact(image.Pt(w, h))
	}

	rec := op.Record(gtx.Ops)
	dims := body(mg)
	call := rec.Stop()

	off := image.Pt((full.Dx()-dims.Size.X)/2, max((full.Dy()-dims.Size.Y)/2-gtx.Dp(20), gtx.Dp(24)))
	st := op.Offset(off).Push(gtx.Ops)
	r := image.Rectangle{Max: dims.Size}
	fillRound(gtx, r, gtx.Dp(10), pick(u.th.Dark, hex(0x1f2023), hex(0xffffff)))
	strokeRound(gtx, r, gtx.Dp(10), max(gtx.Dp(1), 1), u.th.Strong)
	call.Add(gtx.Ops)
	st.Pop()
}

type confirmDialog struct {
	u       *UI
	title   string
	msg     string
	action  string
	danger  bool
	pw      *input
	ok      widget.Clickable
	cancel  widget.Clickable
	err     string
	busy    bool
	focused bool
	run     func(password string) error
}

func (u *UI) ask(title, msg, action string, danger bool, run func() error) {
	u.confirm = &confirmDialog{u: u, title: title, msg: msg, action: action, danger: danger, run: func(string) error {
		return run()
	}}
}

func (u *UI) askPassword(title, msg, action string, run func(string) error) {
	u.confirm = &confirmDialog{u: u, title: title, msg: msg, action: action, pw: newSecret("Master password"), run: run}
}

func (c *confirmDialog) layout(gtx C) {
	u := c.u
	submitted := false
	if c.pw != nil {
		submitted, _ = c.pw.poll(gtx)
	}

	if c.cancel.Clicked(gtx) {
		u.confirm = nil
		return
	}

	if (c.ok.Clicked(gtx) || submitted) && !c.busy {
		c.submit(u)
	}

	if c.pw != nil && !c.focused {
		c.focused = true
		u.focus(gtx, c.pw)
	}

	u.modalFrame(gtx, c, 440, 0, func(gtx C) D {
		return layout.UniformInset(22).Layout(gtx, func(gtx C) D {
			return c.body(gtx, u)
		})
	})
}

func (c *confirmDialog) submit(u *UI) {
	pw := ""
	if c.pw != nil {
		pw = c.pw.Text()
		if !u.v.CheckPassword(pw) {
			c.err = vault.ErrBadPassword.Error()
			return
		}
	}

	if err := c.run(pw); err != nil {
		c.err = err.Error()
		return
	}

	if u.confirm == c {
		u.confirm = nil
	}
}

func (c *confirmDialog) body(gtx C, u *UI) D {
	kids := []layout.FlexChild{
		layout.Rigid(func(gtx C) D { return u.label(gtx, c.title, fBold, 17, u.th.Text) }),
		vgap(8),
		layout.Rigid(func(gtx C) D { return u.para(gtx, c.msg, 14, u.th.Text2) }),
	}

	if c.pw != nil {
		kids = append(kids, vgap(16), layout.Rigid(func(gtx C) D { return u.inputField(gtx, c.pw) }))
	}

	if c.err != "" {
		kids = append(kids, vgap(10), layout.Rigid(func(gtx C) D { return u.para(gtx, c.err, 13, u.th.Danger) }))
	}

	kids = append(kids, vgap(22), layout.Rigid(func(gtx C) D {
		return layout.Flex{}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D { return D{} }),
			layout.Rigid(func(gtx C) D {
				return u.button(gtx, &c.cancel, btn{label: "Cancel", enabled: true})
			}),
			hgap(8),
			layout.Rigid(func(gtx C) D {
				style := pick(c.danger, btnDanger, btnPrimary)
				return u.button(gtx, &c.ok, btn{style: style, label: c.action, enabled: !c.busy})
			}),
		)
	}))

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
}

func (u *UI) confirmPurge(it *vault.Item) {
	u.ask("Delete forever?", "“"+titleOr(it)+"” will be removed from this vault and every synced device. This can't be undone.", "Delete forever", true, func() error {
		if err := u.v.Purge(it.ID); err != nil {
			return err
		}

		u.main.sel = ""
		u.changed()

		return nil
	})
}

func (u *UI) confirmEmptyTrash() {
	var ids []string
	for _, it := range u.items {
		if it.Trashed != 0 {
			ids = append(ids, it.ID)
		}
	}

	msg := plural(len(ids), "item") + " will be deleted from this vault and every synced device. This can't be undone."
	u.ask("Empty the trash?", msg, "Empty trash", true, func() error {
		for _, id := range ids {
			if err := u.v.Purge(id); err != nil {
				return err
			}
		}

		u.main.sel = ""
		u.changed()

		return nil
	})
}
