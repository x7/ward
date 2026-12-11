package ui

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

type (
	C = layout.Context
	D = layout.Dimensions
	W = layout.Widget
)

func fillRect(gtx C, r image.Rectangle, col color.NRGBA) {
	paint.FillShape(gtx.Ops, col, clip.Rect(r).Op())
}

func fillRound(gtx C, r image.Rectangle, rad int, col color.NRGBA) {
	paint.FillShape(gtx.Ops, col, clip.UniformRRect(r, rad).Op(gtx.Ops))
}

func strokeRound(gtx C, r image.Rectangle, rad, width int, col color.NRGBA) {
	half := width / 2
	inner := image.Rect(r.Min.X+half, r.Min.Y+half, r.Max.X-width+half, r.Max.Y-width+half)
	path := clip.UniformRRect(inner, max(rad-half, 0)).Path(gtx.Ops)
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: path, Width: float32(width)}.Op())
}

func gap(dp unit.Dp) W {
	return layout.Spacer{Width: dp, Height: dp}.Layout
}

func vgap(dp unit.Dp) layout.FlexChild {
	return layout.Rigid(layout.Spacer{Height: dp}.Layout)
}

func hgap(dp unit.Dp) layout.FlexChild {
	return layout.Rigid(layout.Spacer{Width: dp}.Layout)
}

func handCursor(gtx C, size image.Point) {
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	pointer.CursorPointer.Add(gtx.Ops)
}

func textMat(gtx C, col color.NRGBA) op.CallOp {
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: col}.Add(gtx.Ops)

	return m.Stop()
}

type txt struct {
	str   string
	font  font.Font
	size  unit.Sp
	col   color.NRGBA
	lines int
	align text.Alignment
}

func (u *UI) text(gtx C, t txt) D {
	if t.lines == 0 {
		t.lines = 1
	}

	if t.lines < 0 {
		t.lines = 0
	}

	gtx.Constraints.Min.Y = 0
	l := widget.Label{MaxLines: t.lines, Alignment: t.align, Truncator: "…"}

	return l.Layout(gtx, u.sh, t.font, t.size, t.str, textMat(gtx, t.col))
}

func (u *UI) label(gtx C, s string, f font.Font, size unit.Sp, col color.NRGBA) D {
	return u.text(gtx, txt{str: s, font: f, size: size, col: col})
}

func (u *UI) para(gtx C, s string, size unit.Sp, col color.NRGBA) D {
	return u.text(gtx, txt{str: s, font: fRegular, size: size, col: col, lines: -1})
}

func panel(gtx C, rad unit.Dp, bg, border color.NRGBA, w W) D {
	m := op.Record(gtx.Ops)
	dims := w(gtx)
	call := m.Stop()

	r := image.Rectangle{Max: dims.Size}
	rp := gtx.Dp(rad)
	fillRound(gtx, r, rp, bg)
	if border.A > 0 {
		strokeRound(gtx, r, rp, max(gtx.Dp(1), 1), border)
	}

	call.Add(gtx.Ops)

	return dims
}

func pad(t, r, b, l unit.Dp, w W) W {
	return func(gtx C) D {
		return layout.Inset{Top: t, Right: r, Bottom: b, Left: l}.Layout(gtx, w)
	}
}

func fullWidth(gtx C) C {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X

	return gtx
}

type btnStyle int

const (
	btnSecondary btnStyle = iota
	btnPrimary
	btnGhost
	btnDanger
)

type btnColors struct {
	bg, fg, border color.NRGBA
}

func (u *UI) btnColors(style btnStyle, hovered, pressed bool) btnColors {
	th := u.th
	switch style {
	case btnPrimary:
		return btnColors{bg: pick(pressed || hovered, th.AccentDown, th.Accent), fg: th.OnAccent}
	case btnGhost:
		return btnColors{bg: pick(pressed, th.Press, pick(hovered, th.Hover, color.NRGBA{})), fg: th.Text2}
	case btnDanger:
		return btnColors{bg: pick(pressed || hovered, th.DangerSoft, th.Surface), fg: th.Danger, border: th.Strong}
	}

	return btnColors{bg: pick(pressed, th.Press, pick(hovered, th.Hover, th.Surface)), fg: th.Text, border: th.Strong}
}

func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}

	return b
}

type btn struct {
	style   btnStyle
	icon    string
	label   string
	enabled bool
	small   bool
	wide    bool
	minW    unit.Dp
}

func (u *UI) button(gtx C, cl *widget.Clickable, b btn) D {
	if !b.enabled {
		gtx = gtx.Disabled()
	}

	return cl.Layout(gtx, func(gtx C) D {
		cols := u.btnColors(b.style, cl.Hovered() && b.enabled, cl.Pressed() && b.enabled)
		if !b.enabled {
			cols.fg = alpha(cols.fg, 0x70)
			cols.bg = pick(b.style == btnPrimary, alpha(u.th.Accent, 0x60), cols.bg)
		}

		h := unit.Dp(34)
		size := unit.Sp(14)
		if b.small {
			h, size = 28, 13
		}

		gtx.Constraints.Min.Y = gtx.Dp(h)
		gtx.Constraints.Min.X = pick(b.wide, gtx.Constraints.Max.X, gtx.Dp(b.minW))

		dims := panel(gtx, 6, cols.bg, cols.border, func(gtx C) D {
			return u.btnContent(gtx, b, cols.fg, size)
		})

		if b.enabled {
			handCursor(gtx, dims.Size)
		}

		return dims
	})
}

func (u *UI) btnContent(gtx C, b btn, fg color.NRGBA, size unit.Sp) D {
	hp := unit.Dp(14)
	if b.small {
		hp = 10
	}

	if b.label == "" {
		hp = 8
	}

	return layout.Inset{Left: hp, Right: hp}.Layout(gtx, func(gtx C) D {
		return layout.Center.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					if b.icon == "" {
						return D{}
					}

					return u.icon(gtx, b.icon, unit.Dp(size)+2, fg)
				}),
				layout.Rigid(func(gtx C) D {
					if b.icon == "" || b.label == "" {
						return D{}
					}

					return gap(7)(gtx)
				}),
				layout.Rigid(func(gtx C) D {
					return u.label(gtx, b.label, fMedium, size, fg)
				}),
			)
		})
	})
}

func (u *UI) iconButton(gtx C, cl *widget.Clickable, name string, col color.NRGBA, size unit.Dp) D {
	return cl.Layout(gtx, func(gtx C) D {
		s := gtx.Dp(size)
		r := image.Rectangle{Max: image.Pt(s, s)}
		if cl.Pressed() {
			fillRound(gtx, r, gtx.Dp(6), u.th.Press)
		}

		if cl.Hovered() && !cl.Pressed() {
			fillRound(gtx, r, gtx.Dp(6), u.th.Hover)
		}

		handCursor(gtx, r.Max)
		isz := gtx.Dp(16)
		if size < 28 {
			isz = gtx.Dp(14)
		}

		off := (s - isz) / 2
		st := op.Offset(image.Pt(off, off)).Push(gtx.Ops)
		u.iconPx(gtx, name, isz, pick(cl.Hovered(), u.th.Text, col))
		st.Pop()

		return D{Size: r.Max}
	})
}

func (u *UI) divider(gtx C, col color.NRGBA) D {
	h := max(gtx.Dp(1), 1)
	size := image.Pt(gtx.Constraints.Max.X, h)
	fillRect(gtx, image.Rectangle{Max: size}, col)

	return D{Size: size}
}

func (u *UI) vline(gtx C) D {
	w := max(gtx.Dp(1), 1)
	size := image.Pt(w, gtx.Constraints.Max.Y)
	fillRect(gtx, image.Rectangle{Max: size}, u.th.Border)

	return D{Size: size}
}

func (u *UI) toggle(gtx C, b *widget.Bool, label, hint string) D {
	return b.Layout(gtx, func(gtx C) D {
		gtx = fullWidth(gtx)
		dims := layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D {
				return u.labelWithHint(gtx, label, hint)
			}),
			hgap(16),
			layout.Rigid(func(gtx C) D {
				return u.switchKnob(gtx, b.Value, b.Hovered())
			}),
		)
		handCursor(gtx, dims.Size)

		return dims
	})
}

func (u *UI) labelWithHint(gtx C, label, hint string) D {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return u.label(gtx, label, fMedium, 14, u.th.Text)
		}),
		layout.Rigid(func(gtx C) D {
			if hint == "" {
				return D{}
			}

			return pad(2, 0, 0, 0, func(gtx C) D {
				return u.para(gtx, hint, 12.5, u.th.Text3)
			})(gtx)
		}),
	)
}

func (u *UI) switchKnob(gtx C, on, hovered bool) D {
	w, h := gtx.Dp(34), gtx.Dp(20)
	track := pick(on, u.th.Accent, pick(hovered, u.th.Press, u.th.Strong))
	fillRound(gtx, image.Rect(0, 0, w, h), h/2, track)
	inset := gtx.Dp(3)
	d := h - inset*2
	x := pick(on, w-inset-d, inset)
	fillRound(gtx, image.Rect(x, inset, x+d, inset+d), d/2, hex(0xffffff))

	return D{Size: image.Pt(w, h)}
}

func (u *UI) checkbox(gtx C, b *widget.Bool, label string) D {
	return b.Layout(gtx, func(gtx C) D {
		dims := layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				s := gtx.Dp(16)
				r := image.Rect(0, 0, s, s)
				if b.Value {
					fillRound(gtx, r, gtx.Dp(4), u.th.Accent)
					st := op.Offset(image.Pt(gtx.Dp(2), gtx.Dp(2))).Push(gtx.Ops)
					u.icon(gtx, "check", 12, u.th.OnAccent)
					st.Pop()

					return D{Size: r.Max}
				}

				fillRound(gtx, r, gtx.Dp(4), u.th.Input)
				strokeRound(gtx, r, gtx.Dp(4), max(gtx.Dp(1), 1), pick(b.Hovered(), u.th.Text3, u.th.Strong))

				return D{Size: r.Max}
			}),
			hgap(8),
			layout.Rigid(func(gtx C) D {
				return u.label(gtx, label, fRegular, 14, u.th.Text)
			}),
		)
		handCursor(gtx, dims.Size)

		return dims
	})
}

type segment struct {
	key   string
	label string
}

func (u *UI) segmented(gtx C, e *widget.Enum, opts []segment) D {
	gtx.Constraints.Min.X = 0
	return panel(gtx, 7, u.th.Input, u.th.Border, func(gtx C) D {
		return layout.UniformInset(3).Layout(gtx, func(gtx C) D {
			children := make([]layout.FlexChild, len(opts))
			for i, o := range opts {
				children[i] = layout.Rigid(func(gtx C) D {
					return u.segmentButton(gtx, e, o)
				})
			}

			return layout.Flex{}.Layout(gtx, children...)
		})
	})
}

func (u *UI) segmentButton(gtx C, e *widget.Enum, o segment) D {
	return e.Layout(gtx, o.key, func(gtx C) D {
		active := e.Value == o.key
		hovered, _ := e.Hovered()
		hov := hovered == o.key
		m := op.Record(gtx.Ops)
		dims := layout.Inset{Top: 5, Bottom: 5, Left: 12, Right: 12}.Layout(gtx, func(gtx C) D {
			return u.label(gtx, o.label, fMedium, 13, pick(active || hov, u.th.Text, u.th.Text2))
		})
		call := m.Stop()

		if active {
			bg := pick(u.th.Dark, u.th.Press, hex(0xffffff))
			fillRound(gtx, image.Rectangle{Max: dims.Size}, gtx.Dp(5), bg)
			if !u.th.Dark {
				strokeRound(gtx, image.Rectangle{Max: dims.Size}, gtx.Dp(5), 1, u.th.Border)
			}
		}

		call.Add(gtx.Ops)
		handCursor(gtx, dims.Size)

		return dims
	})
}

func (u *UI) slider(gtx C, f *widget.Float) D {
	f.Update(gtx)
	h := gtx.Dp(20)
	gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, h)
	w := gtx.Constraints.Max.X
	track := gtx.Dp(4)
	y := (h - track) / 2
	fillRound(gtx, image.Rect(0, y, w, y+track), track/2, u.th.Strong)
	pos := int(f.Value * float32(w))
	fillRound(gtx, image.Rect(0, y, pos, y+track), track/2, u.th.Accent)

	knob := gtx.Dp(16)
	kx := min(max(pos-knob/2, 0), w-knob)
	ky := (h - knob) / 2
	fillRound(gtx, image.Rect(kx, ky, kx+knob, ky+knob), knob/2, pick(f.Dragging(), u.th.AccentDown, u.th.Accent))
	inner := gtx.Dp(6)
	ix, iy := kx+(knob-inner)/2, ky+(knob-inner)/2
	fillRound(gtx, image.Rect(ix, iy, ix+inner, iy+inner), inner/2, hex(0xffffff))

	dims := f.Layout(gtx, layout.Horizontal, unit.Dp(8))
	handCursor(gtx, dims.Size)

	return dims
}

func (u *UI) strengthMeter(gtx C, level int, width unit.Dp) D {
	cols := []color.NRGBA{u.th.Danger, u.th.Danger, u.th.Warn, u.th.OK, u.th.OK}
	segW := gtx.Dp(width)
	h := gtx.Dp(4)
	sp := gtx.Dp(3)
	for i := range 4 {
		x := i * (segW + sp)
		col := pick(i < level, cols[level], u.th.Strong)
		fillRound(gtx, image.Rect(x, 0, x+segW, h), h/2, col)
	}

	return D{Size: image.Pt(4*segW+3*sp, h)}
}

func unitDp(v int) unit.Dp {
	return unit.Dp(v)
}

func (u *UI) scroll(gtx C, l *widget.List, n int, el layout.ListElement) D {
	ls := material.List(u.mth, l)
	ls.Indicator.Color = alpha(u.th.Text3, 0x90)
	ls.Indicator.HoverColor = u.th.Text2
	ls.Indicator.MinorWidth = 6
	ls.Indicator.CornerRadius = 3

	return ls.Layout(gtx, n, el)
}
