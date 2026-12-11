package ui

import (
	"fmt"
	"math"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/x7/ward/vault"
)

const (
	minLen   = 8
	maxLen   = 64
	minWords = 3
	maxWords = 10
)

type genPanel struct {
	u     *UI
	opts  vault.GenOptions
	value string

	mode      widget.Enum
	length    widget.Float
	words     widget.Float
	upper     widget.Bool
	digits    widget.Bool
	symbols   widget.Bool
	ambiguous widget.Bool
	capital   widget.Bool
	wordDigit widget.Bool
	regen     widget.Clickable
	copy      widget.Clickable
}

func newGenPanel(u *UI) *genPanel {
	g := &genPanel{u: u, opts: vault.DefaultGen()}
	g.load()
	g.value = vault.Generate(g.opts)

	return g
}

func (g *genPanel) load() {
	o := g.opts
	g.mode.Value = pick(o.Words, "words", "chars")
	g.length.Value = float32(o.Length-minLen) / (maxLen - minLen)
	g.words.Value = float32(o.WordCount-minWords) / (maxWords - minWords)
	g.upper.Value, g.digits.Value, g.symbols.Value = o.Upper, o.Digits, o.Symbols
	g.ambiguous.Value, g.capital.Value, g.wordDigit.Value = o.Ambiguous, o.Capital, o.WordDigit
}

func (g *genPanel) read() vault.GenOptions {
	o := g.opts
	o.Words = g.mode.Value == "words"
	o.Length = minLen + int(math.Round(float64(g.length.Value)*(maxLen-minLen)))
	o.WordCount = minWords + int(math.Round(float64(g.words.Value)*(maxWords-minWords)))
	o.Upper, o.Digits, o.Symbols = g.upper.Value, g.digits.Value, g.symbols.Value
	o.Ambiguous, o.Capital, o.WordDigit = g.ambiguous.Value, g.capital.Value, g.wordDigit.Value

	return o
}

func (g *genPanel) update(gtx C) {
	if g.copy.Clicked(gtx) {
		g.u.copyText(gtx, "Password copied", g.value, true)
	}

	g.mode.Update(gtx)
	g.length.Update(gtx)
	g.words.Update(gtx)
	for _, b := range []*widget.Bool{&g.upper, &g.digits, &g.symbols, &g.ambiguous, &g.capital, &g.wordDigit} {
		b.Update(gtx)
	}

	o := g.read()
	if o != g.opts || g.regen.Clicked(gtx) {
		g.opts = o
		g.value = vault.Generate(o)
	}
}

func (g *genPanel) options(gtx C) D {
	u := g.u
	words := g.opts.Words
	kids := []layout.FlexChild{
		layout.Rigid(func(gtx C) D {
			return u.segmented(gtx, &g.mode, []segment{{"chars", "Random characters"}, {"words", "Words"}})
		}),
		vgap(18),
	}

	if words {
		kids = append(kids,
			g.sliderRow(&g.words, "Words", fmt.Sprint(g.opts.WordCount)),
			vgap(16),
			layout.Rigid(func(gtx C) D { return u.checkbox(gtx, &g.capital, "Capitalize a word") }),
			vgap(10),
			layout.Rigid(func(gtx C) D { return u.checkbox(gtx, &g.wordDigit, "Add a number") }),
		)

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
	}

	kids = append(kids,
		g.sliderRow(&g.length, "Length", fmt.Sprint(g.opts.Length)),
		vgap(16),
		layout.Rigid(func(gtx C) D { return u.checkbox(gtx, &g.upper, "Uppercase letters") }),
		vgap(10),
		layout.Rigid(func(gtx C) D { return u.checkbox(gtx, &g.digits, "Numbers") }),
		vgap(10),
		layout.Rigid(func(gtx C) D { return u.checkbox(gtx, &g.symbols, "Symbols") }),
		vgap(10),
		layout.Rigid(func(gtx C) D { return u.checkbox(gtx, &g.ambiguous, "Allow look-alikes (l, 1, O, 0)") }),
	)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
}

func (g *genPanel) sliderRow(f *widget.Float, label, value string) layout.FlexChild {
	u := g.u

	return layout.Rigid(func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return layout.Flex{}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D { return u.label(gtx, label, fMedium, 13.5, u.th.Text2) }),
					layout.Rigid(func(gtx C) D { return u.label(gtx, value, fMonoMed, 13.5, u.th.Text) }),
				)
			}),
			vgap(8),
			layout.Rigid(func(gtx C) D { return u.slider(gtx, f) }),
		)
	})
}

func (g *genPanel) strength(gtx C) D {
	u := g.u
	bits := g.opts.Bits()
	s := vault.StrengthOfBits(bits)

	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.strengthMeter(gtx, int(s), 26) }),
		hgap(10),
		layout.Rigid(func(gtx C) D {
			return u.label(gtx, fmt.Sprintf("%s · %d bits of entropy", s, int(bits)), fRegular, 12.5, u.th.Text2)
		}),
	)
}

type genPage struct {
	u     *UI
	panel *genPanel
	list  widget.List
}

func newGenPage(u *UI) *genPage {
	p := &genPage{u: u, panel: newGenPanel(u)}
	p.list.Axis = layout.Vertical

	return p
}

func (p *genPage) reset() {
	p.panel.value = vault.Generate(p.panel.opts)
}

func (p *genPage) layout(gtx C) D {
	u := p.u
	g := p.panel
	g.update(gtx)

	return u.scroll(gtx, &p.list, 1, func(gtx C, _ int) D {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(720))

		return layout.Inset{Top: 28, Left: 36, Right: 36, Bottom: 28}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return u.label(gtx, "Password generator", fBold, 22, u.th.Text) }),
				vgap(4),
				layout.Rigid(func(gtx C) D {
					return u.para(gtx, "Passwords are made on this device with your system's secure random source.", 13.5, u.th.Text3)
				}),
				vgap(22),
				layout.Rigid(p.previewBox),
				vgap(26),
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(440))
					return g.options(gtx)
				}),
			)
		})
	})
}

func (p *genPage) previewBox(gtx C) D {
	u := p.u
	g := p.panel

	return u.group(gtx, []W{
		pad(22, 20, 20, 20, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min.Y = gtx.Dp(36)
					return u.colorPassword(gtx, g.value, pick[unit.Sp](g.opts.Length > 36 && !g.opts.Words, 17, 22))
				}),
				vgap(16),
				layout.Rigid(func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, g.strength),
						layout.Rigid(func(gtx C) D {
							return u.button(gtx, &g.regen, btn{icon: "refresh-cw", label: "Regenerate", small: true, enabled: true})
						}),
						hgap(8),
						layout.Rigid(func(gtx C) D {
							return u.button(gtx, &g.copy, btn{style: btnPrimary, icon: "copy", label: "Copy", small: true, enabled: true})
						}),
					)
				}),
			)
		}),
	})
}
