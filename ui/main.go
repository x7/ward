package ui

import (
	"image"
	"sort"
	"strconv"

	"gioui.org/layout"
	"gioui.org/widget"
	"github.com/x7/ward/vault"
)

type navKey struct {
	kind string
	tag  string
}

var (
	navAll       = navKey{kind: "all"}
	navFavorites = navKey{kind: "favorites"}
	navTrash     = navKey{kind: "trash"}
	navGenerator = navKey{kind: "generator"}
	navHealth    = navKey{kind: "health"}
)

func navKind(k vault.Kind) navKey {
	return navKey{kind: string(k)}
}

type navEntry struct {
	key   navKey
	icon  string
	label string
	count int
	warn  bool
}

type mainScreen struct {
	u   *UI
	nav navKey

	navBtns  map[navKey]*widget.Clickable
	navList  widget.List
	syncBtn  widget.Clickable
	setBtn   widget.Clickable
	lockBtn  widget.Clickable
	search   *input
	newBtn   widget.Clickable
	newMenu  menu
	sortBtn  widget.Clickable
	emptyBtn widget.Clickable

	list    widget.List
	rows    map[string]*widget.Clickable
	visible []*vault.Item
	sel     string

	detail *detailView
	edit   *editView
	gen    *genPage
	health *healthPage
	home   *homeView
}

func newMainScreen(u *UI) *mainScreen {
	m := &mainScreen{
		u:       u,
		nav:     navAll,
		navBtns: map[navKey]*widget.Clickable{},
		rows:    map[string]*widget.Clickable{},
		search:  newInput("Search"),
	}

	m.search.icon = "search"
	m.list.Axis = layout.Vertical
	m.navList.Axis = layout.Vertical
	m.detail = newDetailView(u)
	m.gen = newGenPage(u)
	m.health = newHealthPage(u)
	m.home = newHomeView(u)
	m.newMenu.title = "New item"
	m.newMenu.width = 200
	for _, k := range vault.Kinds {
		m.newMenu.items = append(m.newMenu.items, item(kindIcon(k), k.Name(), func() {
			m.newItem(k)
		}))
	}

	return m
}

func kindIcon(k vault.Kind) string {
	icons := map[vault.Kind]string{
		vault.KindLogin:    "key-round",
		vault.KindCard:     "credit-card",
		vault.KindIdentity: "id-card",
		vault.KindNote:     "sticky-note",
	}

	return icons[k]
}

func (m *mainScreen) reset() {
	m.nav = navAll
	m.sel = ""
	m.edit = nil
	m.search.Clear()
	m.detail.reset()
	m.gen.reset()
	m.visible = nil
}

func (m *mainScreen) refresh() {
	m.visible = m.filter()
	if m.sel != "" && m.u.v.Get(m.sel) == nil {
		m.sel = ""
	}
}

func (m *mainScreen) filter() []*vault.Item {
	q := m.search.Text()
	var ret []*vault.Item
	for _, it := range m.u.items {
		if m.inNav(it) && it.Matches(q) {
			ret = append(ret, it)
		}
	}

	if m.u.prefs.Sort == "recent" {
		sort.SliceStable(ret, func(i, j int) bool {
			return max(ret[i].Used, ret[i].Updated) > max(ret[j].Used, ret[j].Updated)
		})
	}

	return ret
}

func (m *mainScreen) inNav(it *vault.Item) bool {
	if m.nav == navTrash {
		return it.Trashed != 0
	}

	if it.Trashed != 0 {
		return false
	}

	switch m.nav.kind {
	case "all":
		return true
	case "favorites":
		return it.Favorite
	case "tag":
		return hasTag(it, m.nav.tag)
	}

	return string(it.Kind) == m.nav.kind
}

func hasTag(it *vault.Item, tag string) bool {
	for _, t := range it.Tags {
		if t == tag {
			return true
		}
	}

	return false
}

func (m *mainScreen) select_(id string) {
	if m.edit != nil {
		return
	}

	m.sel = id
	m.detail.reset()
}

func (m *mainScreen) setNav(k navKey) {
	if m.edit != nil {
		return
	}

	m.nav = k
	m.refresh()
	if len(m.visible) > 0 && !m.isVisible(m.sel) {
		m.sel = ""
	}
}

func (m *mainScreen) isVisible(id string) bool {
	for _, it := range m.visible {
		if it.ID == id {
			return true
		}
	}

	return false
}

func (m *mainScreen) newItem(k vault.Kind) {
	if m.edit != nil {
		return
	}

	if m.nav == navTrash || m.nav == navGenerator || m.nav == navHealth {
		m.nav = navAll
	}

	m.edit = newEditView(m.u, vault.NewItem(k), true)
}

func (m *mainScreen) editItem(id string) {
	it := m.u.v.Get(id)
	if it == nil {
		return
	}

	m.edit = newEditView(m.u, it, false)
}

func (m *mainScreen) saveEdit() {
	if m.edit != nil {
		m.edit.save()
	}
}

func (m *mainScreen) escape() {
	if m.newMenu.open {
		m.newMenu.open = false
		return
	}

	if m.edit != nil {
		m.edit = nil
		return
	}

	m.detail.more.open = false
}

func (m *mainScreen) focusSearch(gtx C) {
	if m.nav == navGenerator || m.nav == navHealth {
		m.setNav(navAll)
	}

	m.u.focus(gtx, m.search)
}

func (m *mainScreen) update(gtx C) {
	if _, changed := m.search.poll(gtx); changed {
		m.refresh()
	}

	if m.syncBtn.Clicked(gtx) {
		m.u.openSettings("sync")
	}

	if m.setBtn.Clicked(gtx) {
		m.u.openSettings("general")
	}

	if m.lockBtn.Clicked(gtx) {
		m.u.lockVault()
	}

	if m.newBtn.Clicked(gtx) {
		m.newMenu.open = !m.newMenu.open
	}

	if m.sortBtn.Clicked(gtx) {
		m.u.prefs.Sort = pick(m.u.prefs.Sort == "recent", "name", "recent")
		m.u.savePrefs()
		m.refresh()
	}

	if m.emptyBtn.Clicked(gtx) {
		m.u.confirmEmptyTrash()
	}

	for k, cl := range m.navBtns {
		if cl.Clicked(gtx) {
			m.setNav(k)
		}
	}

	for id, cl := range m.rows {
		if cl.Clicked(gtx) {
			m.select_(id)
		}
	}
}

func (m *mainScreen) layout(gtx C) D {
	m.update(gtx)
	if m.u.v == nil {
		return D{}
	}

	return layout.Flex{}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(228), gtx.Constraints.Max.Y))
			fillRect(gtx, image.Rectangle{Max: gtx.Constraints.Max}, m.u.th.Side)

			return m.sidebar(gtx)
		}),
		layout.Rigid(m.u.vline),
		layout.Flexed(1, m.content),
	)
}

func (m *mainScreen) content(gtx C) D {
	switch m.nav {
	case navGenerator:
		return m.gen.layout(gtx)
	case navHealth:
		return m.health.layout(gtx)
	}

	return layout.Flex{}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			w := min(gtx.Dp(340), gtx.Constraints.Max.X*2/5)
			gtx.Constraints = layout.Exact(image.Pt(w, gtx.Constraints.Max.Y))

			return m.listColumn(gtx)
		}),
		layout.Rigid(m.u.vline),
		layout.Flexed(1, m.rightPane),
	)
}

func (m *mainScreen) rightPane(gtx C) D {
	gtx.Constraints.Min = gtx.Constraints.Max
	if m.edit != nil {
		return m.edit.layout(gtx)
	}

	it := m.u.v.Get(m.sel)
	if it == nil {
		return m.home.layout(gtx)
	}

	return m.detail.layout(gtx, it)
}

func (m *mainScreen) navEntries() ([]navEntry, []navEntry, []navEntry) {
	counts := map[string]int{}
	tags := map[string]int{}
	trash, favs, live := 0, 0, 0
	for _, it := range m.u.items {
		if it.Trashed != 0 {
			trash++
			continue
		}

		live++
		counts[string(it.Kind)]++
		favs += pick(it.Favorite, 1, 0)
		for _, t := range it.Tags {
			tags[t]++
		}
	}

	top := []navEntry{
		{key: navAll, icon: "layout-grid", label: "All items", count: live},
		{key: navFavorites, icon: "star", label: "Favorites", count: favs},
	}

	for _, k := range vault.Kinds {
		top = append(top, navEntry{key: navKind(k), icon: kindIcon(k), label: k.Plural(), count: counts[string(k)]})
	}

	tagList := sortedTags(tags)
	issues := m.u.report.Count()
	tools := []navEntry{
		{key: navGenerator, icon: "dices", label: "Generator", count: -1},
		{key: navHealth, icon: "shield-check", label: "Password health", count: issues, warn: issues > 0},
		{key: navTrash, icon: "trash", label: "Trash", count: trash},
	}

	return top, tagList, tools
}

func sortedTags(tags map[string]int) []navEntry {
	var ret []navEntry
	for t, n := range tags {
		ret = append(ret, navEntry{key: navKey{kind: "tag", tag: t}, icon: "link", label: t, count: n})
	}

	sort.Slice(ret, func(i, j int) bool {
		return ret[i].label < ret[j].label
	})

	return ret
}

func (m *mainScreen) navBtn(k navKey) *widget.Clickable {
	cl := m.navBtns[k]
	if cl == nil {
		cl = new(widget.Clickable)
		m.navBtns[k] = cl
	}

	return cl
}

func (m *mainScreen) sidebar(gtx C) D {
	u := m.u
	top, tags, tools := m.navEntries()
	var rows []W
	for _, e := range top {
		rows = append(rows, m.navRowW(e))
	}

	if len(tags) > 0 {
		rows = append(rows, m.navHeader("Tags"))
		for _, e := range tags {
			rows = append(rows, m.navRowW(e))
		}
	}

	rows = append(rows, m.navHeader("Tools"))
	for _, e := range tools {
		rows = append(rows, m.navRowW(e))
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(m.accountHeader),
		layout.Flexed(1, func(gtx C) D {
			return u.scroll(gtx, &m.navList, len(rows), func(gtx C, i int) D {
				return layout.Inset{Left: 10, Right: 10}.Layout(gtx, rows[i])
			})
		}),
		layout.Rigid(func(gtx C) D {
			return u.divider(gtx, u.th.Border)
		}),
		layout.Rigid(m.sidebarFooter),
	)
}

func (m *mainScreen) accountHeader(gtx C) D {
	u := m.u
	sub := "Local vault, not syncing"
	if s := u.v.Meta().Sync; s != nil {
		sub = s.Email
	}

	return layout.Inset{Top: 18, Left: 20, Right: 16, Bottom: 14}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return u.label(gtx, "Ward", fBold, 17, u.th.Text)
			}),
			vgap(2),
			layout.Rigid(func(gtx C) D {
				return u.label(gtx, sub, fRegular, 12.5, u.th.Text3)
			}),
		)
	})
}

func (m *mainScreen) navHeader(title string) W {
	return func(gtx C) D {
		return layout.Inset{Top: 18, Bottom: 6, Left: 10}.Layout(gtx, func(gtx C) D {
			return m.u.label(gtx, title, fSemi, 12, m.u.th.Text3)
		})
	}
}

func (m *mainScreen) navRowW(e navEntry) W {
	return func(gtx C) D {
		return m.navRow(gtx, e)
	}
}

func (m *mainScreen) navRow(gtx C, e navEntry) D {
	u := m.u
	cl := m.navBtn(e.key)
	active := m.nav == e.key

	return cl.Layout(gtx, func(gtx C) D {
		gtx = fullWidth(gtx)
		size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(32))
		gtx.Constraints.Min.Y = size.Y
		bg := pick(active, u.th.Selected, pick(cl.Hovered(), u.th.Hover, u.th.Side))
		fillRound(gtx, image.Rectangle{Max: size}, gtx.Dp(6), bg)
		handCursor(gtx, size)
		iconCol := pick(active, u.th.AccentText, u.th.Text3)
		textCol := pick(active, u.th.Text, u.th.Text2)

		return layout.Inset{Left: 10, Right: 10}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return u.icon(gtx, e.icon, 16, iconCol)
				}),
				hgap(10),
				layout.Flexed(1, func(gtx C) D {
					return u.label(gtx, e.label, pick(active, fMedium, fRegular), 14, textCol)
				}),
				layout.Rigid(func(gtx C) D {
					return m.navCount(gtx, e)
				}),
			)
		})
	})
}

func (m *mainScreen) navCount(gtx C, e navEntry) D {
	u := m.u
	if e.count < 0 || (e.count == 0 && e.key != navAll) {
		return D{}
	}

	return u.label(gtx, strconv.Itoa(e.count), pick(e.warn, fSemi, fRegular), 12.5, pick(e.warn, u.th.Warn, u.th.Text3))
}

func (m *mainScreen) sidebarFooter(gtx C) D {
	u := m.u

	return layout.Inset{Top: 8, Bottom: 8, Left: 10, Right: 10}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, m.syncStatus),
			layout.Rigid(func(gtx C) D {
				return u.iconButton(gtx, &m.setBtn, "settings", u.th.Text3, 30)
			}),
			layout.Rigid(func(gtx C) D {
				return u.iconButton(gtx, &m.lockBtn, "lock", u.th.Text3, 30)
			}),
		)
	})
}

func (m *mainScreen) syncStatus(gtx C) D {
	u := m.u
	icon, text, col := "cloud-off", "Sync off", u.th.Text3
	if s := u.v.Meta().Sync; s != nil {
		icon, text, col = "cloud", "Synced "+ago(s.LastSync, u.now), u.th.Text3
	}

	if u.sync.running {
		icon, text = "refresh-cw", "Syncing…"
	}

	if u.sync.err != nil && !u.sync.running {
		icon, text, col = "cloud-off", "Sync failed", u.th.Warn
	}

	return m.syncBtn.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.Y = gtx.Dp(30)
		hover := m.syncBtn.Hovered()
		size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(30))
		if hover {
			fillRound(gtx, image.Rectangle{Max: size}, gtx.Dp(6), u.th.Hover)
		}

		handCursor(gtx, size)

		return layout.Inset{Left: 8, Right: 6}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return u.icon(gtx, icon, 15, col)
				}),
				hgap(8),
				layout.Flexed(1, func(gtx C) D {
					return u.label(gtx, text, fRegular, 12.5, pick(hover, u.th.Text, col))
				}),
			)
		})
	})
}
