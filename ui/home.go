package ui

import (
	"fmt"
	"sort"

	"gioui.org/layout"
	"gioui.org/widget"
	"github.com/x7/ward/vault"
)

type homeView struct {
	u      *UI
	list   widget.List
	health widget.Clickable
}

func newHomeView(u *UI) *homeView {
	h := &homeView{u: u}
	h.list.Axis = layout.Vertical

	return h
}

func (h *homeView) recent() []*vault.Item {
	var ret []*vault.Item
	for _, it := range h.u.items {
		if it.Trashed == 0 {
			ret = append(ret, it)
		}
	}

	sort.SliceStable(ret, func(i, j int) bool {
		return max(ret[i].Used, ret[i].Updated) > max(ret[j].Used, ret[j].Updated)
	})

	return ret[:min(len(ret), 6)]
}

func (h *homeView) layout(gtx C) D {
	u := h.u
	m := u.main
	if h.health.Clicked(gtx) {
		m.setNav(navHealth)
	}

	recent := h.recent()
	live := len(recent)
	for _, it := range u.items {
		live += pick(it.Trashed == 0, 1, 0)
	}

	live -= len(recent)
	secs := []W{func(gtx C) D { return h.summary(gtx, live) }}
	if len(recent) > 0 {
		secs = append(secs, func(gtx C) D { return h.recentBox(gtx, recent) })
	}

	secs = append(secs, h.shortcuts)

	return u.scroll(gtx, &h.list, len(secs), func(gtx C, i int) D {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(620))
		top := pick(i == 0, 30, 0)

		return layout.Inset{Top: unitDp(top), Left: 36, Right: 36, Bottom: 24}.Layout(gtx, secs[i])
	})
}

func (h *homeView) summary(gtx C, live int) D {
	u := h.u
	issues := u.report.Count()
	sub := "Pick an item on the left to see its details."
	if issues > 0 {
		sub = fmt.Sprintf("%s could use a stronger or unique password.", plural(issues, "login"))
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.label(gtx, plural(live, "item"), fBold, 22, u.th.Text) }),
		vgap(4),
		layout.Rigid(func(gtx C) D { return u.para(gtx, sub, 14, u.th.Text2) }),
		layout.Rigid(func(gtx C) D {
			if issues == 0 {
				return D{}
			}

			return pad(12, 0, 0, 0, func(gtx C) D {
				return u.button(gtx, &h.health, btn{icon: "shield-check", label: "Review password health", small: true, enabled: true})
			})(gtx)
		}),
	)
}

func (h *homeView) recentBox(gtx C, items []*vault.Item) D {
	u := h.u
	m := u.main
	rows := make([]W, len(items))
	for i, it := range items {
		rows[i] = func(gtx C) D {
			return pad(4, 4, 4, 4, func(gtx C) D { return m.row(gtx, it) })(gtx)
		}
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.sectionLabel(gtx, "Recently used") }),
		layout.Rigid(func(gtx C) D { return u.group(gtx, rows) }),
	)
}

func (h *homeView) shortcuts(gtx C) D {
	u := h.u
	keys := [][2]string{
		{"Ctrl F", "Search"}, {"Ctrl N", "New login"}, {"Ctrl S", "Save while editing"},
		{"Ctrl L", "Lock now"}, {"Ctrl ,", "Settings"}, {"Esc", "Cancel or close"},
	}

	rows := make([]W, len(keys))
	for i, k := range keys {
		rows[i] = func(gtx C) D {
			return layout.Inset{Top: 8, Bottom: 8, Left: 14, Right: 14}.Layout(gtx, func(gtx C) D {
				return layout.Flex{}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						gtx.Constraints.Min.X = gtx.Dp(90)
						return u.label(gtx, k[0], fMono, 13, u.th.Text)
					}),
					layout.Flexed(1, func(gtx C) D { return u.label(gtx, k[1], fRegular, 13.5, u.th.Text2) }),
				)
			})
		}
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.sectionLabel(gtx, "Keyboard") }),
		layout.Rigid(func(gtx C) D { return u.group(gtx, rows) }),
	)
}
