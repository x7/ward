package ui

import (
	"strings"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/x7/ward/vault"
)

type urlRow struct {
	in *input
	rm widget.Clickable
}

type customRow struct {
	name   *input
	value  *input
	hidden widget.Bool
	rm     widget.Clickable
}

type editView struct {
	u     *UI
	it    *vault.Item
	was   *vault.Item
	isNew bool
	list  widget.List

	title    *input
	fields   map[string]*input
	urls     []*urlRow
	notes    *input
	tags     *input
	custom   []*customRow
	addURL   widget.Clickable
	addField widget.Clickable
	saveBtn  widget.Clickable
	cancel   widget.Clickable

	genBtn widget.Clickable
	genPop popover
	gen    *genPanel
	useGen widget.Clickable

	focused bool
	err     string
}

var fieldHints = map[string]string{
	"username": "Username or email",
	"totp":     "Setup key or otpauth:// link",
	"number":   "1234 5678 9012 3456",
	"expiry":   "MM/YY",
	"address":  "Street, city, postcode",
	"birthday": "YYYY-MM-DD",
}

func newEditView(u *UI, it *vault.Item, isNew bool) *editView {
	e := &editView{
		u:      u,
		it:     it,
		isNew:  isNew,
		title:  newInput("Title"),
		fields: map[string]*input{},
		notes:  newMultiline("Anything else worth keeping"),
		tags:   newInput("Comma separated, like work, email"),
		gen:    newGenPanel(u),
	}

	e.list.Axis = layout.Vertical
	e.title.big = true
	e.title.SetText(it.Title)
	e.notes.SetText(it.Notes)
	e.tags.SetText(strings.Join(it.Tags, ", "))
	for _, f := range it.Kind.Fields() {
		e.fields[f.Key] = e.fieldInput(f, it.Get(f.Key))
	}

	for _, raw := range it.URLs {
		e.addURLRow(raw)
	}

	if it.Kind == vault.KindLogin && len(e.urls) == 0 {
		e.addURLRow("")
	}

	for _, c := range it.Custom {
		e.addCustomRow(c)
	}

	e.was = e.read()

	return e
}

func (e *editView) fieldInput(f vault.FieldSpec, value string) *input {
	hint := firstNonEmpty(fieldHints[f.Key], f.Label)
	in := pick(f.Type == vault.FieldSecret, newSecret(hint), newInput(hint))
	if f.Type == vault.FieldMultiline {
		in = newMultiline(hint)
	}

	in.mono = in.mono || f.Mono || f.Type == vault.FieldOTP
	in.SetText(value)

	return in
}

func (e *editView) addURLRow(raw string) {
	r := &urlRow{in: newInput("https://example.com")}
	r.in.SetText(raw)
	e.urls = append(e.urls, r)
}

func (e *editView) addCustomRow(c vault.Custom) {
	r := &customRow{name: newInput("Label"), value: newInput("Value")}
	r.name.SetText(c.Name)
	r.value.SetText(c.Value)
	r.hidden.Value = c.Hidden
	e.custom = append(e.custom, r)
}

func (e *editView) read() *vault.Item {
	it := e.it.Clone()
	it.Title = strings.TrimSpace(e.title.Text())
	it.Notes = strings.TrimRight(e.notes.Text(), " \n")
	it.Tags = splitTags(e.tags.Text())
	for _, f := range it.Kind.Fields() {
		v := e.fields[f.Key].Text()
		if f.Type != vault.FieldSecret {
			v = strings.TrimSpace(v)
		}

		it.Set(f.Key, v)
	}

	it.URLs = nil
	for _, r := range e.urls {
		if v := strings.TrimSpace(r.in.Text()); v != "" {
			it.URLs = append(it.URLs, v)
		}
	}

	it.Custom = nil
	for _, r := range e.custom {
		c := vault.Custom{Name: strings.TrimSpace(r.name.Text()), Value: r.value.Text(), Hidden: r.hidden.Value}
		if c.Name != "" || c.Value != "" {
			it.Custom = append(it.Custom, c)
		}
	}

	return it
}

func (e *editView) collect() (*vault.Item, string) {
	it := e.read()
	if totp := it.Get("totp"); totp != "" {
		if _, err := vault.ParseTOTP(totp); err != nil {
			return nil, "The one-time code secret isn't valid. Paste the setup key or otpauth:// link from the site."
		}
	}

	if it.Title == "" {
		it.Title = firstNonEmpty(it.Domain(), firstNonEmpty(it.Get("username"), ""))
	}

	return it, ""
}

func splitTags(s string) []string {
	var ret []string
	seen := map[string]bool{}
	for _, t := range strings.Split(s, ",") {
		t = strings.TrimSpace(t)
		if t != "" && !seen[t] {
			seen[t] = true
			ret = append(ret, t)
		}
	}

	return ret
}

func (e *editView) save() {
	it, msg := e.collect()
	if msg != "" {
		e.err = msg
		return
	}

	if !e.u.saved(e.u.v.PutEdit(e.was, it)) {
		return
	}

	m := e.u.main
	m.edit = nil
	m.sel = it.ID
	m.detail.reset()
	e.u.notify(toastOK, pick(e.isNew, "Item added", "Changes saved"), "")
}

func (e *editView) update(gtx C) {
	all := []*input{e.title, e.tags}
	for _, in := range e.fields {
		all = append(all, in)
	}

	for _, r := range e.urls {
		all = append(all, r.in)
	}

	for _, in := range all {
		if s, _ := in.poll(gtx); s {
			e.save()
		}
	}

	if e.saveBtn.Clicked(gtx) {
		e.save()
	}

	if e.cancel.Clicked(gtx) {
		e.u.main.edit = nil
	}

	if e.addURL.Clicked(gtx) {
		e.addURLRow("")
	}

	if e.addField.Clicked(gtx) {
		e.addCustomRow(vault.Custom{})
	}

	if e.genBtn.Clicked(gtx) {
		e.genPop.open = !e.genPop.open
		e.gen.value = vault.Generate(e.gen.opts)
	}

	if e.useGen.Clicked(gtx) {
		e.fields["password"].SetText(e.gen.value)
		e.genPop.open = false
	}

	e.removeRows(gtx)
	if !e.focused {
		e.focused = true
		e.u.focus(gtx, e.title)
	}
}

func (e *editView) removeRows(gtx C) {
	urls := e.urls[:0]
	for _, r := range e.urls {
		if !r.rm.Clicked(gtx) {
			urls = append(urls, r)
		}
	}

	e.urls = urls
	custom := e.custom[:0]
	for _, r := range e.custom {
		if !r.rm.Clicked(gtx) {
			custom = append(custom, r)
		}
	}

	e.custom = custom
}

func (e *editView) layout(gtx C) D {
	e.update(gtx)
	u := e.u

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(e.topBar),
		layout.Rigid(func(gtx C) D { return u.divider(gtx, u.th.Border) }),
		layout.Flexed(1, func(gtx C) D {
			secs := e.sections()

			return u.scroll(gtx, &e.list, len(secs), func(gtx C, i int) D {
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(720))
				top := pick(i == 0, 24, 0)

				return pad(unitDp(top), 32, 18, 32, secs[i])(gtx)
			})
		}),
	)
}

func (e *editView) topBar(gtx C) D {
	u := e.u
	verb := pick(e.isNew, "New ", "Edit ")
	title := verb + strings.ToLower(e.it.Kind.Name())

	return layout.Inset{Top: 12, Bottom: 12, Left: 32, Right: 20}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D {
				return u.label(gtx, title, fSemi, 15, u.th.Text2)
			}),
			layout.Rigid(func(gtx C) D {
				return u.button(gtx, &e.cancel, btn{label: "Cancel", enabled: true, small: true})
			}),
			hgap(8),
			layout.Rigid(func(gtx C) D {
				return u.button(gtx, &e.saveBtn, btn{style: btnPrimary, label: "Save", enabled: true, small: true})
			}),
		)
	})
}

func (e *editView) sections() []W {
	u := e.u
	secs := []W{func(gtx C) D { return u.inputField(gtx, e.title) }}
	if e.err != "" {
		secs = append(secs, func(gtx C) D { return u.banner(gtx, u.th.Danger, "x", e.err, nil) })
	}

	if specs := e.it.Kind.Fields(); len(specs) > 0 {
		secs = append(secs, func(gtx C) D { return e.fieldsBox(gtx, specs) })
	}

	if e.it.Kind == vault.KindLogin || len(e.urls) > 0 {
		secs = append(secs, e.urlSection)
	}

	secs = append(secs,
		e.labeled("Notes", func(gtx C) D { return u.inputField(gtx, e.notes) }),
		e.labeled("Tags", func(gtx C) D { return u.inputField(gtx, e.tags) }),
		e.customSection,
	)

	return secs
}

func (e *editView) labeled(label string, w W) W {
	return func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return e.u.sectionLabel(gtx, label) }),
			layout.Rigid(w),
		)
	}
}

func (e *editView) fieldsBox(gtx C, specs []vault.FieldSpec) D {
	u := e.u
	var kids []layout.FlexChild
	for i, f := range specs {
		if i > 0 {
			kids = append(kids, vgap(14))
		}

		kids = append(kids, layout.Rigid(func(gtx C) D { return e.fieldEditor(gtx, f) }))
	}

	return u.group(gtx, []W{pad(16, 16, 16, 16, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
	})})
}

func (e *editView) fieldEditor(gtx C, f vault.FieldSpec) D {
	u := e.u
	in := e.fields[f.Key]
	var trail []W
	if f.Key == "password" {
		trail = append(trail, func(gtx C) D {
			dims := u.iconButton(gtx, &e.genBtn, "dices", u.th.Text3, 28)
			u.popoverAt(gtx, &e.genPop, dims, true, 340, e.genPopover)

			return dims
		})
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.label(gtx, f.Label, fMedium, 13, u.th.Text2) }),
		vgap(6),
		layout.Rigid(func(gtx C) D { return u.inputField(gtx, in, trail...) }),
		layout.Rigid(func(gtx C) D {
			if f.Key != "password" {
				return D{}
			}

			return pad(8, 0, 0, 0, func(gtx C) D { return u.strengthRow(gtx, in.Text()) })(gtx)
		}),
	)
}

func (e *editView) genPopover(gtx C) D {
	u := e.u
	g := e.gen
	g.update(gtx)

	return layout.UniformInset(16).Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return u.colorPassword(gtx, g.value, pick[unit.Sp](len(g.value) > 30, 13, 16))
			}),
			vgap(10),
			layout.Rigid(g.strength),
			vgap(16),
			layout.Rigid(g.options),
			vgap(18),
			layout.Rigid(func(gtx C) D {
				return layout.Flex{}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						return u.button(gtx, &g.regen, btn{icon: "refresh-cw", label: "New", small: true, enabled: true})
					}),
					layout.Flexed(1, func(gtx C) D { return D{} }),
					layout.Rigid(func(gtx C) D {
						return u.button(gtx, &e.useGen, btn{style: btnPrimary, label: "Use password", small: true, enabled: true})
					}),
				)
			}),
		)
	})
}

func (e *editView) urlSection(gtx C) D {
	u := e.u
	var kids []layout.FlexChild
	for _, r := range e.urls {
		kids = append(kids, layout.Rigid(func(gtx C) D {
			return pad(0, 0, 8, 0, func(gtx C) D {
				return u.inputField(gtx, r.in, func(gtx C) D {
					return u.iconButton(gtx, &r.rm, "x", u.th.Text3, 26)
				})
			})(gtx)
		}))
	}

	kids = append(kids, layout.Rigid(func(gtx C) D {
		return u.button(gtx, &e.addURL, btn{style: btnGhost, icon: "plus", label: "Add website", small: true, enabled: true})
	}))

	return e.labeled("Websites", func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
	})(gtx)
}

func (e *editView) customSection(gtx C) D {
	u := e.u
	var kids []layout.FlexChild
	for _, r := range e.custom {
		kids = append(kids, layout.Rigid(func(gtx C) D { return e.customRowLayout(gtx, r) }))
	}

	kids = append(kids, layout.Rigid(func(gtx C) D {
		return u.button(gtx, &e.addField, btn{style: btnGhost, icon: "plus", label: "Add field", small: true, enabled: true})
	}))

	return e.labeled("Custom fields", func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
	})(gtx)
}

func (e *editView) customRowLayout(gtx C, r *customRow) D {
	u := e.u
	r.value.secret = r.hidden.Value
	r.value.mono = r.hidden.Value
	if !r.value.shown {
		r.value.ed.Mask = pick[rune](r.hidden.Value, '•', 0)
	}

	return pad(0, 0, 8, 0, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(0.35, func(gtx C) D { return u.inputField(gtx, r.name) }),
			hgap(8),
			layout.Flexed(0.65, func(gtx C) D { return u.inputField(gtx, r.value) }),
			hgap(10),
			layout.Rigid(func(gtx C) D { return u.checkbox(gtx, &r.hidden, "Hidden") }),
			hgap(4),
			layout.Rigid(func(gtx C) D { return u.iconButton(gtx, &r.rm, "x", u.th.Text3, 28) }),
		)
	})(gtx)
}
