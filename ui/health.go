package ui

import (
	"context"
	"fmt"
	"image"
	"sort"
	"strings"
	"sync"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"github.com/x7/ward/vault"
)

type healthPage struct {
	u        *UI
	list     widget.List
	rows     map[string]*widget.Clickable
	check    widget.Clickable
	checking bool
	checked  bool
	done     int
	total    int
	err      string
}

func newHealthPage(u *UI) *healthPage {
	h := &healthPage{u: u, rows: map[string]*widget.Clickable{}}
	h.list.Axis = layout.Vertical

	return h
}

func (h *healthPage) rowBtn(key string) *widget.Clickable {
	cl := h.rows[key]
	if cl == nil {
		cl = new(widget.Clickable)
		h.rows[key] = cl
	}

	return cl
}

func (h *healthPage) update(gtx C) {
	if h.check.Clicked(gtx) && !h.checking {
		h.runBreachCheck()
	}

	for key, cl := range h.rows {
		if cl.Clicked(gtx) {
			id, _, _ := strings.Cut(key, "/")
			h.u.main.nav = navAll
			h.u.main.refresh()
			h.u.main.select_(id)
		}
	}
}

func (h *healthPage) runBreachCheck() {
	byPw := map[string][]string{}
	for _, it := range h.u.items {
		pw := it.Get("password")
		if it.Kind == vault.KindLogin && it.Trashed == 0 && pw != "" {
			byPw[pw] = append(byPw[pw], it.ID)
		}
	}

	h.checking, h.err, h.done, h.total = true, "", 0, len(byPw)
	u := h.u
	results := map[string]int{}
	var mu sync.Mutex
	u.async(func() error {
		return checkAll(byPw, func(ids []string, n int) {
			mu.Lock()
			for _, id := range ids {
				results[id] = n
			}

			mu.Unlock()
			u.post(func() { h.done++ })
		})
	}, func(err error) {
		h.checking = false
		h.checked = err == nil
		if err != nil {
			h.err = err.Error()
			return
		}

		u.breached = results
		u.reload()
	})
}

func checkAll(byPw map[string][]string, report func([]string, int)) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	var firstErr error
	var once sync.Once
	for pw, ids := range byPw {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			n, err := vault.Breaches(ctx, pw)
			if err != nil {
				once.Do(func() { firstErr = err })
				return
			}

			report(ids, n)
		}()
	}

	wg.Wait()

	return firstErr
}

type healthRow struct {
	it   *vault.Item
	note string
	key  string
}

func (h *healthPage) sections() []W {
	u := h.u
	rep := u.report
	var secs []W

	if len(rep.Reused) > 0 {
		secs = append(secs, h.section("Reused passwords", "Change these so one leak can't unlock several accounts.", reusedRows(rep.Reused)))
	}

	if len(rep.Weak) > 0 {
		secs = append(secs, h.section("Weak passwords", "Short or predictable, these are easy to guess.", h.rowsFor(rep.Weak, "weak", func(it *vault.Item) string {
			return vault.PasswordStrength(it.Get("password")).String()
		})))
	}

	breached := h.breachedItems()
	if len(breached) > 0 {
		secs = append(secs, h.section("Exposed in breaches", "These passwords appear in public breach lists. Change them first.", h.rowsFor(breached, "breach", func(it *vault.Item) string {
			return "Seen " + plural(rep.Breached[it.ID], "time")
		})))
	}

	if len(rep.Old) > 0 {
		secs = append(secs, h.section("Not changed in a year", "Old passwords are more likely to have leaked somewhere.", h.rowsFor(rep.Old, "old", func(it *vault.Item) string {
			return "Set " + ago(vault.PasswordSince(it), u.now)
		})))
	}

	return secs
}

func reusedRows(groups [][]*vault.Item) []healthRow {
	var rows []healthRow
	for _, g := range groups {
		note := fmt.Sprintf("Same password as %s", plural(len(g)-1, "other"))
		for _, it := range g {
			rows = append(rows, healthRow{it: it, note: note, key: it.ID + "/reused"})
		}
	}

	return rows
}

func (h *healthPage) breachedItems() []*vault.Item {
	var ret []*vault.Item
	for _, it := range h.u.items {
		if h.u.report.Breached[it.ID] > 0 && it.Trashed == 0 {
			ret = append(ret, it)
		}
	}

	sort.Slice(ret, func(i, j int) bool {
		return h.u.report.Breached[ret[i].ID] > h.u.report.Breached[ret[j].ID]
	})

	return ret
}

func (h *healthPage) rowsFor(items []*vault.Item, tag string, note func(*vault.Item) string) []healthRow {
	rows := make([]healthRow, len(items))
	for i, it := range items {
		rows[i] = healthRow{it: it, note: note(it), key: it.ID + "/" + tag}
	}

	return rows
}

func (h *healthPage) section(title, sub string, rows []healthRow) W {
	u := h.u

	return func(gtx C) D {
		ws := make([]W, len(rows))
		for i, r := range rows {
			ws[i] = func(gtx C) D { return h.row(gtx, r) }
		}

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return u.label(gtx, title, fSemi, 15, u.th.Text) }),
					hgap(8),
					layout.Rigid(func(gtx C) D { return u.label(gtx, fmt.Sprint(len(rows)), fRegular, 13.5, u.th.Text3) }),
				)
			}),
			vgap(2),
			layout.Rigid(func(gtx C) D { return u.para(gtx, sub, 13, u.th.Text3) }),
			vgap(10),
			layout.Rigid(func(gtx C) D { return u.group(gtx, ws) }),
		)
	}
}

func (h *healthPage) row(gtx C, r healthRow) D {
	u := h.u
	cl := h.rowBtn(r.key)

	return cl.Layout(gtx, func(gtx C) D {
		gtx = fullWidth(gtx)
		m := op.Record(gtx.Ops)
		dims := layout.Inset{Top: 9, Bottom: 9, Left: 12, Right: 14}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return u.tile(gtx, r.it, 30) }),
				hgap(12),
				layout.Flexed(1, func(gtx C) D {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx C) D { return u.label(gtx, titleOr(r.it), fMedium, 14, u.th.Text) }),
						layout.Rigid(func(gtx C) D { return u.label(gtx, r.it.Subtitle(), fRegular, 12.5, u.th.Text3) }),
					)
				}),
				hgap(12),
				layout.Rigid(func(gtx C) D { return u.label(gtx, r.note, fRegular, 13, u.th.Text2) }),
				hgap(8),
				layout.Rigid(func(gtx C) D { return u.icon(gtx, "chevron-right", 15, u.th.Text3) }),
			)
		})
		call := m.Stop()

		if cl.Hovered() {
			fillRound(gtx, image.Rectangle{Max: dims.Size}, gtx.Dp(7), u.th.Hover)
		}

		call.Add(gtx.Ops)
		handCursor(gtx, dims.Size)

		return dims
	})
}

func (h *healthPage) summary() string {
	rep := h.u.report
	logins := 0
	for _, it := range h.u.items {
		if it.Kind == vault.KindLogin && it.Trashed == 0 && it.Get("password") != "" {
			logins++
		}
	}

	if rep.Count() == 0 {
		return fmt.Sprintf("All %s look good: strong, unique and recently changed.", plural(logins, "login"))
	}

	return fmt.Sprintf("%d of your %s could be safer.", rep.Count(), plural(logins, "login"))
}

func (h *healthPage) layout(gtx C) D {
	h.update(gtx)
	u := h.u
	secs := []W{h.intro, h.breachBox}
	secs = append(secs, h.sections()...)

	return u.scroll(gtx, &h.list, len(secs), func(gtx C, i int) D {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(760))
		top := pick(i == 0, 28, 0)

		return layout.Inset{Top: unitDp(top), Left: 36, Right: 36, Bottom: 22}.Layout(gtx, secs[i])
	})
}

func (h *healthPage) intro(gtx C) D {
	u := h.u

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.label(gtx, "Password health", fBold, 22, u.th.Text) }),
		vgap(4),
		layout.Rigid(func(gtx C) D { return u.para(gtx, h.summary(), 14, u.th.Text2) }),
	)
}

func (h *healthPage) breachBox(gtx C) D {
	u := h.u
	msg := "Checks your passwords against Have I Been Pwned. Only the first 5 characters of each password's SHA-1 hash are sent, never the password."
	status := ""
	switch {
	case h.checking:
		status = fmt.Sprintf("Checking %d of %d…", min(h.done+1, h.total), h.total)
	case h.err != "":
		status = "Check failed: " + h.err
	case h.checked:
		status = fmt.Sprintf("Checked just now, %s found in breaches.", plural(len(h.breachedItems()), "login"))
	}

	return u.group(gtx, []W{pad(14, 14, 14, 16, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return u.label(gtx, "Breach check", fSemi, 14, u.th.Text) }),
					vgap(3),
					layout.Rigid(func(gtx C) D { return u.para(gtx, msg, 13, u.th.Text3) }),
					layout.Rigid(func(gtx C) D {
						if status == "" {
							return D{}
						}

						return pad(8, 0, 0, 0, func(gtx C) D {
							return u.para(gtx, status, 13, pick(h.err != "", u.th.Danger, u.th.Text2))
						})(gtx)
					}),
				)
			}),
			hgap(20),
			layout.Rigid(func(gtx C) D {
				label := pick(h.checked, "Check again", "Check now")
				return u.button(gtx, &h.check, btn{label: label, small: true, enabled: !h.checking})
			}),
		)
	})})
}
