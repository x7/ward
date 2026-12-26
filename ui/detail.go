package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/x7/ward/vault"
)

type valueRow struct {
	copy   widget.Clickable
	reveal widget.Clickable
}

type fieldView struct {
	key    string
	label  string
	value  string
	secret bool
	mono   bool
	otp    bool
	multi  bool
	strong bool
}

type detailView struct {
	u    *UI
	id   string
	list widget.List
	edit widget.Clickable
	fav  widget.Clickable
	dots widget.Clickable
	more menu

	restore widget.Clickable
	purge   widget.Clickable
	hist    widget.Clickable
	histOn  bool
	rows    map[string]*valueRow
	shown   map[string]bool
	urls    []widget.Clickable
	notes   widget.Selectable
}

func newDetailView(u *UI) *detailView {
	d := &detailView{u: u, rows: map[string]*valueRow{}, shown: map[string]bool{}}
	d.list.Axis = layout.Vertical
	d.more.set(
		item("pencil", "Edit", func() { u.main.editItem(d.id) }),
		item("copy", "Duplicate", d.duplicate),
		dangerItem("trash", "Move to trash", func() { d.setTrashed(true) }),
	)

	return d
}

func (d *detailView) reset() {
	d.shown = map[string]bool{}
	d.histOn = false
	d.more.open = false
	d.list.Position = layout.Position{}
}

func (d *detailView) row(key string) *valueRow {
	r := d.rows[key]
	if r == nil {
		r = new(valueRow)
		d.rows[key] = r
	}

	return r
}

func (d *detailView) duplicate() {
	it := d.u.v.Get(d.id)
	if it == nil {
		return
	}

	cp := it.Clone()
	fresh := vault.NewItem(it.Kind)
	cp.ID, cp.Created, cp.Updated, cp.Used = fresh.ID, fresh.Created, fresh.Updated, 0
	cp.Title = strings.TrimSpace(cp.Title + " copy")
	cp.History = nil
	if d.u.save(cp) {
		d.u.main.select_(cp.ID)
	}
}

func (d *detailView) setTrashed(on bool) {
	if err := d.u.v.Trash(d.id, on); err != nil {
		d.u.notify(toastErr, "Couldn't update item", err.Error())
		return
	}

	d.u.changed()
	if on {
		d.u.main.sel = ""
		d.u.notify(toastInfo, "Moved to trash", "Restore it from Trash in the sidebar")
	}
}

func (u *UI) save(it *vault.Item) bool {
	return u.saved(u.v.Put(it))
}

func (u *UI) saved(err error) bool {
	if err != nil {
		u.notify(toastErr, "Couldn't save", err.Error())
		return false
	}

	u.changed()

	return true
}

func (d *detailView) update(gtx C, it *vault.Item) {
	if d.id != it.ID {
		d.reset()
		d.id = it.ID
	}

	if d.edit.Clicked(gtx) {
		d.u.main.editItem(it.ID)
	}

	if d.fav.Clicked(gtx) {
		it.Favorite = !it.Favorite
		d.u.save(it)
	}

	if d.dots.Clicked(gtx) {
		d.more.open = !d.more.open
	}

	if d.restore.Clicked(gtx) {
		d.setTrashed(false)
	}

	if d.purge.Clicked(gtx) {
		d.u.confirmPurge(it)
	}

	if d.hist.Clicked(gtx) {
		d.histOn = !d.histOn
	}

	for i := range d.urls {
		if d.urls[i].Clicked(gtx) && i < len(it.URLs) {
			openURL(it.URLs[i])
		}
	}
}

func (d *detailView) fields(it *vault.Item) []fieldView {
	var ret []fieldView
	for _, f := range it.Kind.Fields() {
		v := it.Get(f.Key)
		if v == "" {
			continue
		}

		ret = append(ret, fieldView{
			key: f.Key, label: f.Label, value: v,
			secret: f.Type == vault.FieldSecret, mono: f.Mono,
			otp: f.Type == vault.FieldOTP, multi: f.Type == vault.FieldMultiline,
			strong: f.Key == "password",
		})
	}

	for i, c := range it.Custom {
		ret = append(ret, fieldView{key: fmt.Sprintf("custom%d", i), label: firstNonEmpty(c.Name, "Field"), value: c.Value, secret: c.Hidden, mono: c.Hidden})
	}

	return ret
}

func firstNonEmpty(a, b string) string {
	return pick(a != "", a, b)
}

func (d *detailView) layout(gtx C, it *vault.Item) D {
	d.update(gtx, it)
	u := d.u
	var secs []W
	secs = append(secs, func(gtx C) D { return d.header(gtx, it) })
	if it.Trashed != 0 {
		secs = append(secs, func(gtx C) D { return d.trashBanner(gtx, it) })
	}

	if issues := u.report.Has(it); len(issues) > 0 && it.Trashed == 0 {
		secs = append(secs, func(gtx C) D { return d.issueBanner(gtx, it, issues) })
	}

	if fields := d.fields(it); len(fields) > 0 {
		secs = append(secs, func(gtx C) D { return d.fieldBox(gtx, fields) })
	}

	if len(it.URLs) > 0 {
		secs = append(secs, func(gtx C) D { return d.urlBox(gtx, it) })
	}

	if it.Notes != "" {
		secs = append(secs, func(gtx C) D { return d.notesBox(gtx, it) })
	}

	if len(it.History) > 0 {
		secs = append(secs, func(gtx C) D { return d.historyBox(gtx, it) })
	}

	secs = append(secs, func(gtx C) D { return d.footer(gtx, it) })

	return u.scroll(gtx, &d.list, len(secs), func(gtx C, i int) D {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(760))
		top := pick[unit.Dp](i == 0, 26, 0)

		return layout.Inset{Top: top, Left: 32, Right: 32, Bottom: 16}.Layout(gtx, secs[i])
	})
}

func (d *detailView) header(gtx C, it *vault.Item) D {
	u := d.u
	sub := it.Kind.Name()
	if dom := it.Domain(); dom != "" {
		sub += " · " + dom
	}

	if num := it.Get("number"); it.Kind == vault.KindCard && num != "" {
		sub += " · " + vault.CardBrand(num)
	}

	if tags := strings.Join(it.Tags, ", "); tags != "" {
		sub += " · " + tags
	}

	return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return u.tile(gtx, it, 52)
			}),
			hgap(16),
			layout.Flexed(1, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						return u.text(gtx, txt{str: titleOr(it), font: fBold, size: 22, col: u.th.Text, lines: 2})
					}),
					vgap(3),
					layout.Rigid(func(gtx C) D {
						return u.label(gtx, sub, fRegular, 13.5, u.th.Text3)
					}),
				)
			}),
			hgap(12),
			layout.Rigid(func(gtx C) D {
				if it.Trashed != 0 {
					return D{}
				}

				return d.actions(gtx, it)
			}),
		)
	})
}

func (d *detailView) actions(gtx C, it *vault.Item) D {
	u := d.u

	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return u.iconButton(gtx, &d.fav, "star", pick(it.Favorite, u.th.Warn, u.th.Text3), 32)
		}),
		hgap(6),
		layout.Rigid(func(gtx C) D {
			return u.button(gtx, &d.edit, btn{icon: "pencil", label: "Edit", enabled: true, small: true})
		}),
		hgap(6),
		layout.Rigid(func(gtx C) D {
			dims := u.iconButton(gtx, &d.dots, "ellipsis", u.th.Text3, 32)
			u.menuAt(gtx, &d.more, dims, true)

			return dims
		}),
	)
}

func (d *detailView) trashBanner(gtx C, it *vault.Item) D {
	u := d.u
	msg := "In the trash since " + dateString(it.Trashed) + "."

	return u.banner(gtx, u.th.Text3, "trash", msg, func(gtx C) D {
		return layout.Flex{}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return u.button(gtx, &d.restore, btn{icon: "rotate-ccw", label: "Restore", small: true, enabled: true})
			}),
			hgap(6),
			layout.Rigid(func(gtx C) D {
				return u.button(gtx, &d.purge, btn{style: btnDanger, label: "Delete forever", small: true, enabled: true})
			}),
		)
	})
}

func (d *detailView) issueBanner(gtx C, it *vault.Item, issues []vault.Issue) D {
	u := d.u
	var parts []string
	for _, is := range issues {
		parts = append(parts, d.issueText(it, is))
	}

	return u.banner(gtx, u.th.Warn, "shield-x", strings.Join(parts, " "), nil)
}

func (d *detailView) issueText(it *vault.Item, is vault.Issue) string {
	switch is {
	case vault.IssueWeak:
		return "This password is weak."
	case vault.IssueReused:
		n := d.u.reuseCount(it) - 1
		return fmt.Sprintf("It's also used by %s.", plural(n, "other login"))
	case vault.IssueOld:
		return "It hasn't been changed in over a year."
	}

	return fmt.Sprintf("It appeared in %s.", plural(d.u.report.Breached[it.ID], "data breach"))
}

func (u *UI) reuseCount(it *vault.Item) int {
	for _, g := range u.report.Reused {
		if vault.ContainsItem(g, it.ID) {
			return len(g)
		}
	}

	return 1
}

func (u *UI) banner(gtx C, col color.NRGBA, icon, msg string, trail W) D {
	bg := pick(col == u.th.Warn, u.th.WarnSoft, u.th.Surface)
	gtx = fullWidth(gtx)

	return panel(gtx, 8, bg, pick(col == u.th.Warn, color.NRGBA{}, u.th.Border), func(gtx C) D {
		return layout.Inset{Top: 12, Bottom: 12, Left: 14, Right: 12}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return u.icon(gtx, icon, 16, col)
				}),
				hgap(10),
				layout.Flexed(1, func(gtx C) D {
					return u.para(gtx, msg, 13.5, pick(col == u.th.Warn, u.th.Text, u.th.Text2))
				}),
				layout.Rigid(func(gtx C) D {
					if trail == nil {
						return D{}
					}

					return pad(0, 0, 0, 12, trail)(gtx)
				}),
			)
		})
	})
}

func (u *UI) group(gtx C, rows []W) D {
	gtx = fullWidth(gtx)

	return panel(gtx, 8, u.th.Surface, u.th.Border, func(gtx C) D {
		var kids []layout.FlexChild
		for i, r := range rows {
			if i > 0 {
				kids = append(kids, layout.Rigid(func(gtx C) D {
					return pad(0, 0, 0, 14, func(gtx C) D { return u.divider(gtx, u.th.Border) })(gtx)
				}))
			}

			kids = append(kids, layout.Rigid(r))
		}

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
	})
}

func (d *detailView) fieldBox(gtx C, fields []fieldView) D {
	rows := make([]W, len(fields))
	for i, f := range fields {
		rows[i] = func(gtx C) D { return d.fieldRow(gtx, f) }
	}

	return d.u.group(gtx, rows)
}

func (d *detailView) fieldRow(gtx C, f fieldView) D {
	u := d.u
	r := d.row(f.key)
	shown := d.shown[f.key]
	revealed := r.reveal.Clicked(gtx)
	if revealed {
		d.shown[f.key] = !shown
		shown = !shown
	}

	value := f.value
	if f.otp {
		value = d.otpCode(gtx, f.value)
	}

	if r.copy.Clicked(gtx) && !revealed && value != "" {
		u.copyText(gtx, f.label+" copied", value, f.secret || f.otp)
		u.v.Touch(d.id)
	}

	return r.copy.Layout(gtx, func(gtx C) D {
		gtx = fullWidth(gtx)
		hover := r.copy.Hovered() || r.reveal.Hovered()
		m := op.Record(gtx.Ops)
		dims := layout.Inset{Top: 10, Bottom: 10, Left: 14, Right: 10}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					return d.fieldValue(gtx, f, value, shown)
				}),
				layout.Rigid(func(gtx C) D {
					return d.rowActions(gtx, f, r, shown, hover)
				}),
			)
		})
		call := m.Stop()

		if hover {
			fillRound(gtx, image.Rectangle{Max: dims.Size}, gtx.Dp(7), u.th.Hover)
		}

		call.Add(gtx.Ops)
		handCursor(gtx, dims.Size)

		return dims
	})
}

func (d *detailView) fieldValue(gtx C, f fieldView, value string, shown bool) D {
	u := d.u

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return u.label(gtx, f.label, fRegular, 12.5, u.th.Text3)
		}),
		vgap(3),
		layout.Rigid(func(gtx C) D {
			return d.valueText(gtx, f, value, shown)
		}),
		layout.Rigid(func(gtx C) D {
			if !f.strong {
				return D{}
			}

			return pad(8, 0, 2, 0, func(gtx C) D {
				return u.strengthRow(gtx, value)
			})(gtx)
		}),
	)
}

func (d *detailView) valueText(gtx C, f fieldView, value string, shown bool) D {
	u := d.u
	switch {
	case f.otp:
		return u.label(gtx, vault.FormatCode(value), fMonoMed, 18, u.th.Text)
	case f.secret && !shown:
		return u.label(gtx, strings.Repeat("•", 12), fMono, 15, u.th.Text)
	case f.secret && f.strong:
		return u.colorPassword(gtx, value, 15)
	case f.multi:
		return u.text(gtx, txt{str: value, font: fRegular, size: 14.5, col: u.th.Text, lines: -1})
	}

	return u.text(gtx, txt{str: value, font: pick(f.mono, fMono, fRegular), size: 14.5, col: u.th.Text, lines: 3})
}

func (d *detailView) rowActions(gtx C, f fieldView, r *valueRow, shown, hover bool) D {
	u := d.u

	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			if !f.otp {
				return D{}
			}

			return d.otpRing(gtx, f.value)
		}),
		layout.Rigid(func(gtx C) D {
			if !f.secret {
				return D{}
			}

			return u.iconButton(gtx, &r.reveal, pick(shown, "eye-off", "eye"), u.th.Text3, 30)
		}),
		layout.Rigid(func(gtx C) D {
			s := gtx.Dp(30)
			if !hover {
				return D{Size: image.Pt(s, s)}
			}

			off := (s - gtx.Dp(16)) / 2
			st := op.Offset(image.Pt(off, off)).Push(gtx.Ops)
			u.icon(gtx, "copy", 16, u.th.Text2)
			st.Pop()

			return D{Size: image.Pt(s, s)}
		}),
	)
}

func (d *detailView) otpCode(gtx C, secret string) string {
	t, err := vault.ParseTOTP(secret)
	if err != nil {
		return ""
	}

	next := d.u.now.Truncate(time.Second).Add(time.Second)
	gtx.Execute(op.InvalidateCmd{At: next})

	return t.At(d.u.now)
}

func (d *detailView) otpRing(gtx C, secret string) D {
	u := d.u
	t, err := vault.ParseTOTP(secret)
	if err != nil {
		return u.label(gtx, "Invalid secret", fRegular, 12.5, u.th.Danger)
	}

	left := t.Remaining(u.now)
	frac := float32(left.Seconds() / float64(t.Period))
	col := pick(left < 6*time.Second, u.th.Danger, u.th.AccentText)

	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return u.label(gtx, fmt.Sprintf("%ds", int(math.Ceil(left.Seconds()))), fMono, 12.5, u.th.Text3)
		}),
		hgap(8),
		layout.Rigid(func(gtx C) D {
			return ring(gtx, gtx.Dp(18), frac, u.th.Strong, col)
		}),
		hgap(6),
	)
}

func ring(gtx C, size int, frac float32, track, col color.NRGBA) D {
	w := float32(gtx.Dp(2.5))
	rad := (float32(size) - w) / 2
	c := f32.Pt(float32(size)/2, float32(size)/2)
	paint.FillShape(gtx.Ops, track, clip.Stroke{Path: circlePath(gtx, c, rad, 1), Width: w}.Op())
	if frac > 0.001 {
		paint.FillShape(gtx.Ops, col, clip.Stroke{Path: circlePath(gtx, c, rad, frac), Width: w}.Op())
	}

	return D{Size: image.Pt(size, size)}
}

func circlePath(gtx C, c f32.Point, rad, frac float32) clip.PathSpec {
	var p clip.Path
	p.Begin(gtx.Ops)
	start := f32.Pt(c.X, c.Y-rad)
	p.MoveTo(start)
	steps := max(int(64*frac), 2)
	for i := 1; i <= steps; i++ {
		a := float64(frac) * 2 * math.Pi * float64(i) / float64(steps)
		p.LineTo(f32.Pt(c.X+rad*float32(math.Sin(a)), c.Y-rad*float32(math.Cos(a))))
	}

	return p.End()
}

func (u *UI) colorPassword(gtx C, pw string, size unit.Sp) D {
	runes := []rune(pw)
	if len(runes) > 48 {
		return u.text(gtx, txt{str: pw, font: fMono, size: size, col: u.th.Text, lines: -1})
	}

	var kids []layout.FlexChild
	for _, run := range charRuns(runes) {
		col := u.charColor(run[0])
		s := string(run)
		kids = append(kids, layout.Rigid(func(gtx C) D {
			return u.label(gtx, s, fMono, size, col)
		}))
	}

	return layout.Flex{}.Layout(gtx, kids...)
}

func charClass(r rune) int {
	switch {
	case r >= '0' && r <= '9':
		return 1
	case r < 128 && !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z'):
		return 2
	}

	return 0
}

func charRuns(rs []rune) [][]rune {
	var ret [][]rune
	start := 0
	for i := 1; i <= len(rs); i++ {
		if i == len(rs) || charClass(rs[i]) != charClass(rs[start]) {
			ret = append(ret, rs[start:i])
			start = i
		}
	}

	return ret
}

func (u *UI) charColor(r rune) color.NRGBA {
	cols := []color.NRGBA{u.th.Text, u.th.Digit, u.th.Symbol}

	return cols[charClass(r)]
}

func (d *detailView) urlBox(gtx C, it *vault.Item) D {
	u := d.u
	for len(d.urls) < len(it.URLs) {
		d.urls = append(d.urls, widget.Clickable{})
	}

	rows := make([]W, len(it.URLs))
	for i, raw := range it.URLs {
		cl := &d.urls[i]
		rows[i] = func(gtx C) D {
			return cl.Layout(gtx, func(gtx C) D {
				return d.urlRow(gtx, cl, raw, i == 0)
			})
		}
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.sectionLabel(gtx, pick(len(rows) == 1, "Website", "Websites")) }),
		layout.Rigid(func(gtx C) D { return u.group(gtx, rows) }),
	)
}

func (d *detailView) urlRow(gtx C, cl *widget.Clickable, raw string, first bool) D {
	u := d.u
	gtx = fullWidth(gtx)
	m := op.Record(gtx.Ops)
	dims := layout.Inset{Top: 11, Bottom: 11, Left: 14, Right: 14}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return u.icon(gtx, "globe", 15, u.th.Text3) }),
			hgap(10),
			layout.Flexed(1, func(gtx C) D {
				return u.label(gtx, raw, fRegular, 14, pick(cl.Hovered(), u.th.Text, u.th.AccentText))
			}),
			layout.Rigid(func(gtx C) D {
				return u.icon(gtx, "external-link", 15, pick(cl.Hovered(), u.th.Text2, u.th.Text3))
			}),
		)
	})
	call := m.Stop()

	if cl.Hovered() {
		fillRound(gtx, image.Rectangle{Max: dims.Size}, gtx.Dp(7), u.th.Hover)
	}

	call.Add(gtx.Ops)
	handCursor(gtx, dims.Size)

	return dims
}

func (u *UI) sectionLabel(gtx C, s string) D {
	return layout.Inset{Bottom: 8, Left: 2}.Layout(gtx, func(gtx C) D {
		return u.label(gtx, s, fSemi, 12.5, u.th.Text3)
	})
}

func (d *detailView) notesBox(gtx C, it *vault.Item) D {
	u := d.u

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.sectionLabel(gtx, "Notes") }),
		layout.Rigid(func(gtx C) D {
			return u.group(gtx, []W{pad(12, 14, 12, 14, func(gtx C) D {
				gtx = fullWidth(gtx)
				d.notes.SetText(it.Notes)
				d.notes.LineHeightScale = 1.35

				return d.notes.Layout(gtx, u.sh, fRegular, 14.5, textMat(gtx, u.th.Text), textMat(gtx, alpha(u.th.Accent, 0x66)))
			})})
		}),
	)
}

func (d *detailView) historyBox(gtx C, it *vault.Item) D {
	u := d.u
	title := fmt.Sprintf("Password history (%d)", len(it.History))
	kids := []layout.FlexChild{
		layout.Rigid(func(gtx C) D {
			return d.hist.Layout(gtx, func(gtx C) D {
				dims := layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return u.sectionLabel(gtx, title) }),
					layout.Rigid(func(gtx C) D {
						return pad(0, 0, 8, 4, func(gtx C) D {
							return u.icon(gtx, pick(d.histOn, "chevron-down", "chevron-right"), 14, u.th.Text3)
						})(gtx)
					}),
				)
				handCursor(gtx, dims.Size)

				return dims
			})
		}),
	}

	if d.histOn {
		kids = append(kids, layout.Rigid(func(gtx C) D { return d.historyRows(gtx, it) }))
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
}

func (d *detailView) historyRows(gtx C, it *vault.Item) D {
	rows := make([]W, len(it.History))
	for i, h := range it.History {
		f := fieldView{key: fmt.Sprintf("hist%d", i), label: "Used until " + dateString(h.Until), value: h.Password, secret: true, mono: true}
		rows[i] = func(gtx C) D { return d.fieldRow(gtx, f) }
	}

	return d.u.group(gtx, rows)
}

func (d *detailView) footer(gtx C, it *vault.Item) D {
	u := d.u
	s := "Edited " + dateTimeString(it.Updated) + "  ·  Created " + dateString(it.Created)
	if it.Kind == vault.KindLogin && it.Get("password") != "" {
		s += "  ·  Password set " + ago(vault.PasswordSince(it), u.now)
	}

	return layout.Inset{Top: 4, Left: 2}.Layout(gtx, func(gtx C) D {
		return u.para(gtx, s, 12.5, u.th.Text3)
	})
}
