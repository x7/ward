package ui

import (
	"image"
	"strconv"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/x7/ward/vault"
)

func (m *mainScreen) navTitle() string {
	switch m.nav.kind {
	case "all":
		return "All items"
	case "favorites":
		return "Favorites"
	case "trash":
		return "Trash"
	case "tag":
		return m.nav.tag
	}

	return vault.Kind(m.nav.kind).Plural()
}

func (m *mainScreen) listColumn(gtx C) D {
	u := m.u

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Top: 14, Left: 14, Right: 14, Bottom: 4}.Layout(gtx, m.searchBar)
		}),
		layout.Rigid(m.listHeader),
		layout.Flexed(1, func(gtx C) D {
			if len(m.visible) == 0 {
				return m.emptyList(gtx)
			}

			return u.scroll(gtx, &m.list, len(m.visible), func(gtx C, i int) D {
				return layout.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx C) D {
					return m.row(gtx, m.visible[i])
				})
			})
		}),
	)
}

func (m *mainScreen) searchBar(gtx C) D {
	u := m.u

	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D {
			return u.inputField(gtx, m.search)
		}),
		hgap(8),
		layout.Rigid(func(gtx C) D {
			dims := u.button(gtx, &m.newBtn, btn{style: btnPrimary, icon: "plus", enabled: m.edit == nil, minW: 36})
			u.menuAt(gtx, &m.newMenu, dims, true)

			return dims
		}),
	)
}

func (m *mainScreen) listHeader(gtx C) D {
	u := m.u
	sortLabel := pick(u.prefs.Sort == "recent", "Recent", "A–Z")

	return layout.Inset{Top: 8, Bottom: 6, Left: 18, Right: 12}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return u.label(gtx, m.navTitle(), fSemi, 14, u.th.Text)
			}),
			hgap(8),
			layout.Flexed(1, func(gtx C) D {
				return u.label(gtx, strconv.Itoa(len(m.visible)), fRegular, 13, u.th.Text3)
			}),
			layout.Rigid(func(gtx C) D {
				if m.nav == navTrash {
					return u.button(gtx, &m.emptyBtn, btn{style: btnGhost, label: "Empty trash", small: true, enabled: len(m.visible) > 0})
				}

				return u.button(gtx, &m.sortBtn, btn{style: btnGhost, icon: "chevron-down", label: sortLabel, small: true, enabled: true})
			}),
		)
	})
}

func (m *mainScreen) emptyList(gtx C) D {
	u := m.u
	msg := "Nothing here yet."
	switch {
	case m.search.Text() != "":
		msg = "No items match “" + m.search.Text() + "”."
	case m.nav == navTrash:
		msg = "Trash is empty. Deleted items stay here until you empty it."
	case m.nav == navFavorites:
		msg = "Star an item to pin it here."
	case len(u.items) == 0:
		msg = "Your vault is empty. Add a login with the + button, or import from another password manager in Settings."
	}

	return layout.Inset{Top: 24, Left: 22, Right: 22}.Layout(gtx, func(gtx C) D {
		return u.para(gtx, msg, 13.5, u.th.Text3)
	})
}

func (m *mainScreen) rowBtn(id string) *widget.Clickable {
	cl := m.rows[id]
	if cl == nil {
		cl = new(widget.Clickable)
		m.rows[id] = cl
	}

	return cl
}

func (m *mainScreen) row(gtx C, it *vault.Item) D {
	u := m.u
	cl := m.rowBtn(it.ID)
	active := m.sel == it.ID

	return cl.Layout(gtx, func(gtx C) D {
		gtx = fullWidth(gtx)
		size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(54))
		gtx.Constraints.Min.Y = size.Y
		if active || cl.Hovered() {
			fillRound(gtx, image.Rectangle{Max: size}, gtx.Dp(7), pick(active, u.th.Selected, u.th.Hover))
		}

		handCursor(gtx, size)

		return layout.Inset{Left: 10, Right: 12}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return u.tile(gtx, it, 34)
				}),
				hgap(12),
				layout.Flexed(1, func(gtx C) D {
					return m.rowText(gtx, it)
				}),
				layout.Rigid(func(gtx C) D {
					if !it.Favorite {
						return D{}
					}

					return u.icon(gtx, "star", 13, u.th.Warn)
				}),
			)
		})
	})
}

func (m *mainScreen) rowText(gtx C, it *vault.Item) D {
	u := m.u
	sub := it.Subtitle()
	gtx.Constraints.Min.Y = 0

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return u.label(gtx, titleOr(it), fMedium, 14, u.th.Text)
		}),
		layout.Rigid(func(gtx C) D {
			if sub == "" {
				return D{}
			}

			return pad(1, 0, 0, 0, func(gtx C) D {
				return u.label(gtx, sub, fRegular, 13, u.th.Text3)
			})(gtx)
		}),
	)
}

func titleOr(it *vault.Item) string {
	if it.Title != "" {
		return it.Title
	}

	return "Untitled " + it.Kind.Name()
}

func (u *UI) tile(gtx C, it *vault.Item, size unit.Dp) D {
	s := gtx.Dp(size)
	r := image.Rectangle{Max: image.Pt(s, s)}
	rad := gtx.Dp(size * 0.24)
	if icon, full, ok := u.favicons.get(it.Domain()); ok && u.prefs.Icons {
		return u.faviconTile(gtx, icon, full, r, rad)
	}

	fillRound(gtx, r, rad, pick(u.th.Dark, hex(0x2b2d32), hex(0xeeeeec)))
	isz := s * 9 / 17
	off := (s - isz) / 2
	st := op.Offset(image.Pt(off, off)).Push(gtx.Ops)
	u.iconPx(gtx, kindIcon(it.Kind), isz, u.th.Text2)
	st.Pop()

	return D{Size: r.Max}
}

func (u *UI) faviconTile(gtx C, img paint.ImageOp, full bool, r image.Rectangle, rad int) D {
	s := r.Dx()
	if full {
		defer clip.UniformRRect(r, rad).Push(gtx.Ops).Pop()
		drawImage(gtx, img, r)

		return D{Size: r.Max}
	}

	fillRound(gtx, r, rad, pick(u.th.Dark, hex(0xf2f2f0), hex(0xffffff)))
	if !u.th.Dark {
		strokeRound(gtx, r, rad, 1, u.th.Border)
	}

	isz := s * 10 / 17
	off := (s - isz) / 2
	drawImage(gtx, img, image.Rect(off, off, off+isz, off+isz))

	return D{Size: r.Max}
}

func drawImage(gtx C, img paint.ImageOp, r image.Rectangle) {
	sz := img.Size()
	if sz.X == 0 {
		return
	}

	defer op.Affine(scaleTo(r, sz)).Push(gtx.Ops).Pop()
	defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
	img.Filter = paint.FilterLinear
	img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}
