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
)

type menuItem struct {
	icon   string
	label  string
	danger bool
	action func()
	cl     widget.Clickable
}

type menu struct {
	popover
	title string
	items []*menuItem
	width unit.Dp
}

func (m *menu) set(items ...*menuItem) {
	m.items = items
}

func item(icon, label string, action func()) *menuItem {
	return &menuItem{icon: icon, label: label, action: action}
}

func dangerItem(icon, label string, action func()) *menuItem {
	return &menuItem{icon: icon, label: label, action: action, danger: true}
}

type popover struct {
	open    bool
	catcher int
}

func (p *popover) closedByOutsideClick(gtx C) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &p.catcher, Kinds: pointer.Press})
		if !ok {
			return
		}

		if _, ok := ev.(pointer.Event); ok {
			p.open = false
		}
	}
}

func (u *UI) popoverAt(gtx C, p *popover, anchor D, alignRight bool, width unit.Dp, body W) {
	p.closedByOutsideClick(gtx)
	if !p.open {
		return
	}

	rec := op.Record(gtx.Ops)
	u.popoverLayer(gtx, p, anchor, alignRight, width, body)
	op.Defer(gtx.Ops, rec.Stop())
}

func (u *UI) popoverLayer(gtx C, p *popover, anchor D, alignRight bool, width unit.Dp, body W) {
	big := gtx.Dp(6000)
	area := clip.Rect{Min: image.Pt(-big, -big), Max: image.Pt(big, big)}.Push(gtx.Ops)
	event.Op(gtx.Ops, &p.catcher)
	area.Pop()

	w := gtx.Dp(width)
	mg := gtx
	mg.Constraints = layout.Exact(image.Pt(w, 2000))
	mg.Constraints.Min.Y = 0

	rec := op.Record(gtx.Ops)
	dims := body(mg)
	call := rec.Stop()

	x := pick(alignRight, anchor.Size.X-w, 0)
	st := op.Offset(image.Pt(x, anchor.Size.Y+gtx.Dp(4))).Push(gtx.Ops)
	r := image.Rectangle{Max: dims.Size}
	shadow := r.Add(image.Pt(0, gtx.Dp(2)))
	fillRound(gtx, shadow, gtx.Dp(8), alpha(hex(0), pick[uint8](u.th.Dark, 0x60, 0x18)))
	fillRound(gtx, r, gtx.Dp(8), pick(u.th.Dark, hex(0x232428), hex(0xffffff)))
	strokeRound(gtx, r, gtx.Dp(8), max(gtx.Dp(1), 1), u.th.Strong)

	block := clip.Rect(r).Push(gtx.Ops)
	event.Op(gtx.Ops, p)
	block.Pop()
	call.Add(gtx.Ops)
	st.Pop()
}

func (u *UI) menuAt(gtx C, m *menu, anchor D, alignRight bool) {
	for _, it := range m.items {
		if it.cl.Clicked(gtx) {
			m.open = false
			it.action()
		}
	}

	width := pick[unit.Dp](m.width > 0, m.width, 220)
	u.popoverAt(gtx, &m.popover, anchor, alignRight, width, func(gtx C) D {
		return u.menuBody(gtx, m)
	})
}

func (u *UI) menuBody(gtx C, m *menu) D {
	kids := []layout.FlexChild{}
	if m.title != "" {
		kids = append(kids, layout.Rigid(func(gtx C) D {
			return pad(8, 12, 6, 12, func(gtx C) D {
				return u.label(gtx, m.title, fSemi, 12.5, u.th.Text3)
			})(gtx)
		}))
	}

	for _, it := range m.items {
		kids = append(kids, layout.Rigid(func(gtx C) D {
			return u.menuRow(gtx, it)
		}))
	}

	return layout.UniformInset(4).Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
	})
}

func (u *UI) menuRow(gtx C, it *menuItem) D {
	return it.cl.Layout(gtx, func(gtx C) D {
		gtx = fullWidth(gtx)
		gtx.Constraints.Min.Y = gtx.Dp(30)
		fg := pick(it.danger, u.th.Danger, u.th.Text)
		size := image.Pt(gtx.Constraints.Min.X, gtx.Constraints.Min.Y)
		if it.cl.Hovered() {
			fillRound(gtx, image.Rectangle{Max: size}, gtx.Dp(5), pick(it.danger, u.th.DangerSoft, u.th.Hover))
		}

		handCursor(gtx, size)

		return layout.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return u.icon(gtx, it.icon, 15, pick(it.danger, u.th.Danger, u.th.Text2))
				}),
				hgap(9),
				layout.Flexed(1, func(gtx C) D {
					return u.label(gtx, it.label, fRegular, 13.5, fg)
				}),
			)
		})
	})
}
