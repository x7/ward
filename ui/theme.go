package ui

import (
	"embed"
	"image/color"

	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/text"
)

//go:embed assets/fonts/*.ttf
var fontFiles embed.FS

type Theme struct {
	Dark bool

	Bg       color.NRGBA
	Side     color.NRGBA
	Surface  color.NRGBA
	Input    color.NRGBA
	Hover    color.NRGBA
	Press    color.NRGBA
	Selected color.NRGBA
	Border   color.NRGBA
	Strong   color.NRGBA

	Text  color.NRGBA
	Text2 color.NRGBA
	Text3 color.NRGBA

	Accent     color.NRGBA
	AccentDown color.NRGBA
	AccentText color.NRGBA
	AccentSoft color.NRGBA
	OnAccent   color.NRGBA

	Danger     color.NRGBA
	DangerSoft color.NRGBA
	Warn       color.NRGBA
	WarnSoft   color.NRGBA
	OK         color.NRGBA

	Digit  color.NRGBA
	Symbol color.NRGBA
	Scrim  color.NRGBA
}

func hex(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}

func alpha(c color.NRGBA, a uint8) color.NRGBA {
	c.A = a

	return c
}

var darkTheme = Theme{
	Dark:     true,
	Bg:       hex(0x1a1b1e),
	Side:     hex(0x141517),
	Surface:  hex(0x202125),
	Input:    hex(0x16171a),
	Hover:    hex(0x26282c),
	Press:    hex(0x2e3035),
	Selected: hex(0x2a2c31),
	Border:   hex(0x2c2e33),
	Strong:   hex(0x3a3d43),

	Text:  hex(0xe9e9e7),
	Text2: hex(0xa4a7ad),
	Text3: hex(0x71757c),

	Accent:     hex(0x23916c),
	AccentDown: hex(0x1c7a5a),
	AccentText: hex(0x5cc9a2),
	AccentSoft: hex(0x1d3b31),
	OnAccent:   hex(0xffffff),

	Danger:     hex(0xec6a5e),
	DangerSoft: hex(0x3d2423),
	Warn:       hex(0xe0a23a),
	WarnSoft:   hex(0x3a2f1c),
	OK:         hex(0x5cc9a2),

	Digit:  hex(0x7fb2ff),
	Symbol: hex(0xe59a6a),
	Scrim:  color.NRGBA{A: 0x99},
}

var lightTheme = Theme{
	Bg:       hex(0xffffff),
	Side:     hex(0xf6f6f4),
	Surface:  hex(0xfbfbfa),
	Input:    hex(0xffffff),
	Hover:    hex(0xefefed),
	Press:    hex(0xe6e6e3),
	Selected: hex(0xe9ebe9),
	Border:   hex(0xe3e3e0),
	Strong:   hex(0xcfcfcb),

	Text:  hex(0x1d1e20),
	Text2: hex(0x5d6168),
	Text3: hex(0x8c9096),

	Accent:     hex(0x1d8061),
	AccentDown: hex(0x176b51),
	AccentText: hex(0x177556),
	AccentSoft: hex(0xe1f1ea),
	OnAccent:   hex(0xffffff),

	Danger:     hex(0xc9372c),
	DangerSoft: hex(0xfbeae8),
	Warn:       hex(0xa86a00),
	WarnSoft:   hex(0xfbf1de),
	OK:         hex(0x177556),

	Digit:  hex(0x2563c9),
	Symbol: hex(0xb4541f),
	Scrim:  color.NRGBA{A: 0x55},
}

var (
	fRegular = font.Font{Typeface: "Atkinson"}
	fMedium  = font.Font{Typeface: "Atkinson", Weight: font.Medium}
	fSemi    = font.Font{Typeface: "Atkinson", Weight: font.SemiBold}
	fBold    = font.Font{Typeface: "Atkinson", Weight: font.Bold}
	fMono    = font.Font{Typeface: "AtkinsonMono"}
	fMonoMed = font.Font{Typeface: "AtkinsonMono", Weight: font.Medium}
)

func loadFonts() []font.FontFace {
	files := []struct {
		name string
		font font.Font
	}{
		{"AtkinsonHyperlegibleNext-Regular.ttf", fRegular},
		{"AtkinsonHyperlegibleNext-Medium.ttf", fMedium},
		{"AtkinsonHyperlegibleNext-SemiBold.ttf", fSemi},
		{"AtkinsonHyperlegibleNext-Bold.ttf", fBold},
		{"AtkinsonHyperlegibleMono-Regular.ttf", fMono},
		{"AtkinsonHyperlegibleMono-Medium.ttf", fMonoMed},
	}

	var faces []font.FontFace
	for _, f := range files {
		raw, err := fontFiles.ReadFile("assets/fonts/" + f.name)
		if err != nil {
			panic(err)
		}

		face, err := opentype.Parse(raw)
		if err != nil {
			panic(err)
		}

		faces = append(faces, font.FontFace{Font: f.font, Face: face})
	}

	return faces
}

func newShaper() *text.Shaper {
	return text.NewShaper(text.NoSystemFonts(), text.WithCollection(loadFonts()))
}
