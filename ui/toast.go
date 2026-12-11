package ui

import (
	"fmt"
	"image"
	"image/color"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
)

type toastKind int

const (
	toastOK toastKind = iota
	toastInfo
	toastWarn
	toastErr
)

type toast struct {
	kind  toastKind
	title string
	msg   string
	until time.Time
}

func (u *UI) notify(kind toastKind, title, msg string) {
	if len(u.toasts) >= 3 {
		u.toasts = u.toasts[1:]
	}

	d := pick(kind == toastErr, 6*time.Second, 3500*time.Millisecond)
	u.toasts = append(u.toasts, &toast{kind: kind, title: title, msg: msg, until: time.Now().Add(d)})
	u.w.Invalidate()
}

func (u *UI) toastStyle(k toastKind) (string, color.NRGBA) {
	switch k {
	case toastWarn:
		return "shield-x", u.th.Warn
	case toastErr:
		return "x", u.th.Danger
	case toastInfo:
		return "info", u.th.Text2
	}

	return "circle-check", u.th.OK
}

func (u *UI) layoutToasts(gtx C) {
	live := u.toasts[:0]
	for _, t := range u.toasts {
		if u.now.Before(t.until) {
			live = append(live, t)
		}
	}

	u.toasts = live
	if len(live) == 0 {
		return
	}

	y := gtx.Constraints.Max.Y - gtx.Dp(20)
	for i := len(live) - 1; i >= 0; i-- {
		gtx.Execute(op.InvalidateCmd{At: live[i].until})
		y -= u.drawToast(gtx, live[i], y) + gtx.Dp(8)
	}
}

func (u *UI) drawToast(gtx C, t *toast, bottom int) int {
	icon, col := u.toastStyle(t.kind)
	w := min(gtx.Dp(380), gtx.Constraints.Max.X-gtx.Dp(32))
	cg := gtx
	cg.Constraints = layout.Exact(image.Pt(w, 10000))
	cg.Constraints.Min.Y = 0

	m := op.Record(gtx.Ops)
	dims := u.toastBody(cg, t, icon, col)
	call := m.Stop()

	x := (gtx.Constraints.Max.X - w) / 2
	st := op.Offset(image.Pt(x, bottom-dims.Size.Y)).Push(gtx.Ops)
	r := image.Rectangle{Max: dims.Size}
	bg := pick(u.th.Dark, hex(0x2a2c31), hex(0x24262a))
	fillRound(gtx, r, gtx.Dp(8), bg)
	fillRound(gtx, image.Rect(0, 0, gtx.Dp(4), dims.Size.Y), gtx.Dp(2), col)
	call.Add(gtx.Ops)
	st.Pop()

	return dims.Size.Y
}

func (u *UI) toastBody(gtx C, t *toast, icon string, col color.NRGBA) D {
	fg := hex(0xf1f1ef)
	return layout.Inset{Top: 12, Bottom: 12, Left: 16, Right: 16}.Layout(gtx, func(gtx C) D {
		return layout.Flex{}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return pad(1, 0, 0, 0, func(gtx C) D {
					return u.icon(gtx, icon, 16, col)
				})(gtx)
			}),
			hgap(10),
			layout.Flexed(1, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						return u.label(gtx, t.title, fSemi, 14, fg)
					}),
					layout.Rigid(func(gtx C) D {
						if t.msg == "" {
							return D{}
						}

						return pad(2, 0, 0, 0, func(gtx C) D {
							return u.para(gtx, t.msg, 13, hex(0xb4b6bb))
						})(gtx)
					}),
				)
			}),
		)
	})
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}

	return fmt.Sprintf("%d %ss", n, word)
}

func ago(ms int64, now time.Time) string {
	if ms == 0 {
		return "never"
	}

	d := now.Sub(time.UnixMilli(ms))
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return plural(int(d.Minutes()), "minute") + " ago"
	case d < 24*time.Hour:
		return plural(int(d.Hours()), "hour") + " ago"
	case d < 30*24*time.Hour:
		return plural(int(d.Hours()/24), "day") + " ago"
	}

	return dateString(ms)
}

func dateString(ms int64) string {
	return time.UnixMilli(ms).Format("Jan 2, 2006")
}

func dateTimeString(ms int64) string {
	return time.UnixMilli(ms).Format("Jan 2, 2006 at 3:04 PM")
}
