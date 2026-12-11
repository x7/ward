package ui

import (
	"embed"
	"fmt"
	"image"
	"image/color"
	"strings"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

//go:embed assets/icons/*.svg
var iconFiles embed.FS

type iconKey struct {
	name string
	px   int
	col  color.NRGBA
}

type iconCache struct {
	ops map[iconKey]paint.ImageOp
}

func newIconCache() *iconCache {
	return &iconCache{ops: map[iconKey]paint.ImageOp{}}
}

func (c *iconCache) get(name string, px int, col color.NRGBA) paint.ImageOp {
	k := iconKey{name, px, col}
	if op, ok := c.ops[k]; ok {
		return op
	}

	op := paint.NewImageOp(rasterIcon(name, px, col))
	c.ops[k] = op

	return op
}

func rasterIcon(name string, px int, col color.NRGBA) image.Image {
	raw, err := iconFiles.ReadFile("assets/icons/" + name + ".svg")
	if err != nil {
		panic("missing icon " + name)
	}

	hexCol := fmt.Sprintf("#%02x%02x%02x", col.R, col.G, col.B)
	src := strings.ReplaceAll(string(raw), "currentColor", hexCol)
	if px <= 18 {
		src = strings.Replace(src, `stroke-width="2"`, `stroke-width="2.15"`, 1)
	}

	ic, err := oksvg.ReadIconStream(strings.NewReader(src), oksvg.IgnoreErrorMode)
	if err != nil {
		panic(err)
	}

	ss := 2
	big := px * ss
	ic.SetTarget(0, 0, float64(big), float64(big))
	rgba := image.NewRGBA(image.Rect(0, 0, big, big))
	scanner := rasterx.NewScannerGV(big, big, rgba, rgba.Bounds())
	ic.Draw(rasterx.NewDasher(big, big, scanner), float64(col.A)/255)

	return downsample(rgba, ss)
}

func downsample(src *image.RGBA, f int) *image.RGBA {
	w, h := src.Bounds().Dx()/f, src.Bounds().Dy()/f
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	n := uint32(f * f)
	for y := range h {
		for x := range w {
			dst.SetRGBA(x, y, averageBlock(src, x*f, y*f, f, n))
		}
	}

	return dst
}

func averageBlock(src *image.RGBA, x0, y0, f int, n uint32) color.RGBA {
	var r, g, b, a uint32
	for y := y0; y < y0+f; y++ {
		for x := x0; x < x0+f; x++ {
			c := src.RGBAAt(x, y)
			r, g, b, a = r+uint32(c.R), g+uint32(c.G), b+uint32(c.B), a+uint32(c.A)
		}
	}

	return color.RGBA{R: uint8(r / n), G: uint8(g / n), B: uint8(b / n), A: uint8(a / n)}
}

func (u *UI) icon(gtx C, name string, size unit.Dp, col color.NRGBA) D {
	return u.iconPx(gtx, name, gtx.Dp(size), col)
}

func (u *UI) iconPx(gtx C, name string, px int, col color.NRGBA) D {
	op := u.icons.get(name, px, col)
	defer clip.Rect{Max: image.Pt(px, px)}.Push(gtx.Ops).Pop()
	op.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)

	return layout.Dimensions{Size: image.Pt(px, px)}
}
