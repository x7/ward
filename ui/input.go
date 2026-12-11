package ui

import (
	"image"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
)

type input struct {
	ed     widget.Editor
	area   widget.Clickable
	reveal widget.Clickable
	shown  bool

	hint      string
	icon      string
	secret    bool
	mono      bool
	multiline bool
	big       bool
}

func newInput(hint string) *input {
	in := &input{hint: hint}
	in.ed.SingleLine = true
	in.ed.Submit = true

	return in
}

func newSecret(hint string) *input {
	in := newInput(hint)
	in.secret = true
	in.mono = true
	in.ed.Mask = '•'

	return in
}

func newMultiline(hint string) *input {
	in := &input{hint: hint, multiline: true}

	return in
}

func (in *input) Text() string {
	return in.ed.Text()
}

func (in *input) SetText(s string) {
	in.ed.SetText(s)
}

func (in *input) Clear() {
	in.ed.SetText("")
	in.shown = false
	if in.secret {
		in.ed.Mask = '•'
	}
}

func (in *input) poll(gtx C) (submit, change bool) {
	for {
		ev, ok := in.ed.Update(gtx)
		if !ok {
			return submit, change
		}

		_, isSubmit := ev.(widget.SubmitEvent)
		_, isChange := ev.(widget.ChangeEvent)
		submit = submit || isSubmit
		change = change || isChange
	}
}

func (u *UI) focus(gtx C, in *input) {
	gtx.Execute(key.FocusCmd{Tag: &in.ed})
}

func (u *UI) inputField(gtx C, in *input, trail ...W) D {
	if in.area.Clicked(gtx) {
		u.focus(gtx, in)
	}

	if in.secret && in.reveal.Clicked(gtx) {
		in.shown = !in.shown
		in.ed.Mask = pick[rune](in.shown, 0, '•')
	}

	if in.secret {
		trail = append([]W{func(gtx C) D {
			return u.iconButton(gtx, &in.reveal, pick(in.shown, "eye-off", "eye"), u.th.Text3, 26)
		}}, trail...)
	}

	focused := gtx.Focused(&in.ed)
	minH := gtx.Dp(pick[unit.Dp](in.big, 42, 36))
	if in.multiline {
		minH = gtx.Dp(96)
	}

	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	m := op.Record(gtx.Ops)
	dims := in.area.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.Y = minH
		return u.inputRow(gtx, in, trail)
	})
	call := m.Stop()

	r := image.Rectangle{Max: dims.Size}
	rad := gtx.Dp(6)
	fillRound(gtx, r, rad, u.th.Input)
	strokeRound(gtx, r, rad, max(gtx.Dp(1), 1), pick(focused, u.th.Accent, u.th.Strong))
	call.Add(gtx.Ops)

	return dims
}

func (u *UI) inputRow(gtx C, in *input, trail []W) D {
	children := []layout.FlexChild{hgap(10)}
	if in.icon != "" {
		children = append(children,
			layout.Rigid(func(gtx C) D {
				return u.icon(gtx, in.icon, 16, u.th.Text3)
			}),
			hgap(8),
		)
	}

	children = append(children, layout.Flexed(1, func(gtx C) D {
		gtx.Constraints.Min.Y = 0
		return layout.Inset{Top: 8, Bottom: 8}.Layout(gtx, func(gtx C) D {
			return u.editor(gtx, in)
		})
	}))

	for _, t := range trail {
		children = append(children, layout.Rigid(t))
	}

	children = append(children, hgap(pick[unit.Dp](len(trail) > 0, 5, 10)))
	align := pick(in.multiline, layout.Start, layout.Middle)

	return layout.Flex{Alignment: align}.Layout(gtx, children...)
}

func (u *UI) editor(gtx C, in *input) D {
	f := pick(in.mono, fMono, fRegular)
	size := unit.Sp(pick[float32](in.big, 16, 14))
	if in.mono && in.ed.Mask == 0 {
		size -= 0.5
	}

	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	if in.ed.Len() == 0 {
		l := widget.Label{MaxLines: 1, Truncator: "…"}
		l.Layout(gtx, u.sh, fRegular, size, in.hint, textMat(gtx, u.th.Text3))
	}

	in.ed.LineHeightScale = 1.25
	in.ed.WrapPolicy = text.WrapWords

	return in.ed.Layout(gtx, u.sh, f, size, textMat(gtx, u.th.Text), textMat(gtx, alpha(u.th.Accent, 0x66)))
}
