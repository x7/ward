package ui

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"gioui.org/f32"
	"gioui.org/op/paint"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	xdraw "golang.org/x/image/draw"
)

const (
	iconPx = 64

	iconRefresh = 30 * 24 * time.Hour
	iconRetry   = 24 * time.Hour
	iconSave    = 2 * time.Second

	iconReplyMax = 500 << 10
)

type iconFile struct {
	Icons map[string][]byte `json:"icons"`
	Due   map[string]int64  `json:"due"`
}

type faviconStore struct {
	u    *UI
	mu   sync.Mutex
	ops  map[string]paint.ImageOp
	full map[string]bool
	raw  map[string][]byte
	due  map[string]int64
	busy map[string]bool
	sem  chan struct{}
	gen  int

	saving bool
	find   func(ctx context.Context, domain string) (image.Image, error)
	now    func() time.Time
}

func newFaviconStore(u *UI) *faviconStore {
	f := &faviconStore{u: u, sem: make(chan struct{}, 4), find: fetchIcon, now: time.Now}
	f.reset()

	return f
}

func (f *faviconStore) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.ops = map[string]paint.ImageOp{}
	f.full = map[string]bool{}
	f.raw = map[string][]byte{}
	f.due = map[string]int64{}
	f.busy = map[string]bool{}
	f.gen++
}

func (f *faviconStore) path() string {
	return filepath.Join(f.u.home, "icons.bin")
}

func (f *faviconStore) load() {
	sealed, err := os.ReadFile(f.path())
	if err != nil || f.u.v == nil {
		return
	}

	plain, err := f.u.v.OpenBlob(sealed, "icons")
	if err != nil {
		return
	}

	stored := f.decode(plain)
	for domain, raw := range stored.Icons {
		f.store(domain, raw, stored.Due[domain])
	}
}

func (f *faviconStore) decode(plain []byte) iconFile {
	var stored iconFile
	json.Unmarshal(plain, &stored)
	if stored.Icons != nil {
		return stored
	}

	json.Unmarshal(plain, &stored.Icons)
	stored.Due = map[string]int64{}
	for domain, raw := range stored.Icons {
		if len(raw) > 0 {
			stored.Due[domain] = f.now().Add(iconRefresh).UnixMilli()
		}
	}

	return stored
}

func (f *faviconStore) save() {
	if f.u.v == nil {
		return
	}

	f.mu.Lock()
	plain, _ := json.Marshal(iconFile{Icons: f.raw, Due: f.due})
	f.mu.Unlock()

	sealed, err := f.u.v.SealBlob(plain, "icons")
	if err != nil {
		return
	}

	tmp := f.path() + ".tmp"
	if err := os.WriteFile(tmp, sealed, 0o600); err != nil {
		return
	}

	os.Rename(tmp, f.path())
}

func (f *faviconStore) store(domain string, raw []byte, due int64) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.raw[domain] = raw
	f.due[domain] = due
	if len(raw) == 0 {
		return
	}

	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return
	}

	f.ops[domain] = paint.NewImageOp(img)
	f.full[domain] = opaqueCorners(img)
}

func (f *faviconStore) get(domain string) (paint.ImageOp, bool, bool) {
	if domain == "" || !strings.Contains(domain, ".") {
		return paint.ImageOp{}, false, false
	}

	f.mu.Lock()
	op, ok := f.ops[domain]
	full := f.full[domain]
	start := f.now().UnixMilli() >= f.due[domain] && !f.busy[domain] && f.u.prefs.Icons
	if start {
		f.busy[domain] = true
	}

	gen := f.gen
	f.mu.Unlock()

	if start {
		go f.fetch(domain, gen)
	}

	return op, full, ok
}

func (f *faviconStore) saved(domains []string) map[string][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()

	size := 0
	ret := map[string][]byte{}
	for _, domain := range domains {
		raw := f.raw[domain]
		if len(raw) == 0 || size+len(raw) > iconReplyMax {
			continue
		}

		size += len(raw)
		ret[domain] = raw
	}

	return ret
}

func (f *faviconStore) fetch(domain string, gen int) {
	f.sem <- struct{}{}
	defer func() { <-f.sem }()

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	var raw []byte
	img, err := f.find(ctx, domain)
	if err == nil {
		var buf bytes.Buffer
		png.Encode(&buf, img)
		raw = buf.Bytes()
	}

	f.u.post(func() {
		if f.gen != gen {
			return
		}

		f.fetched(domain, raw)
		f.queueSave()
	})
}

func (f *faviconStore) fetched(domain string, raw []byte) {
	f.mu.Lock()
	old := f.raw[domain]
	delete(f.busy, domain)
	f.mu.Unlock()

	if len(raw) == 0 {
		f.store(domain, old, f.now().Add(iconRetry).UnixMilli())
		return
	}

	f.store(domain, raw, f.now().Add(iconRefresh).UnixMilli())
}

func (f *faviconStore) queueSave() {
	if f.saving {
		return
	}

	f.saving = true
	time.AfterFunc(iconSave, func() {
		f.u.post(func() {
			f.saving = false
			f.save()
		})
	})
}

var (
	client = &http.Client{Timeout: 8 * time.Second}
	linkRe = regexp.MustCompile(`(?is)<link\s[^>]*>`)
	attrRe = regexp.MustCompile(`(?is)([a-z-]+)\s*=\s*["']([^"']*)["']`)
)

func fetchIcon(ctx context.Context, domain string) (image.Image, error) {
	base := &url.URL{Scheme: "https", Host: domain, Path: "/"}
	cands := pageIcons(ctx, base)
	cands = append(cands, base.ResolveReference(&url.URL{Path: "/apple-touch-icon.png"}).String(), base.ResolveReference(&url.URL{Path: "/favicon.ico"}).String())

	for _, c := range cands {
		img, err := download(ctx, c)
		if err == nil && img.Bounds().Dx() >= 16 {
			return scaleIcon(img), nil
		}
	}

	return nil, errors.New("no icon")
}

func get(ctx context.Context, raw string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) Ward")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(resp.Status)
	}

	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

func pageIcons(ctx context.Context, base *url.URL) []string {
	page, err := get(ctx, base.String(), 512<<10)
	if err != nil {
		return nil
	}

	var best, other []string
	for _, tag := range linkRe.FindAllString(string(page), 40) {
		attrs := map[string]string{}
		for _, m := range attrRe.FindAllStringSubmatch(tag, -1) {
			attrs[strings.ToLower(m[1])] = m[2]
		}

		rel := strings.ToLower(attrs["rel"])
		ref, err := url.Parse(attrs["href"])
		if !strings.Contains(rel, "icon") || err != nil || attrs["href"] == "" {
			continue
		}

		abs := base.ResolveReference(ref).String()
		if strings.Contains(rel, "apple-touch") || strings.Contains(attrs["sizes"], "192") {
			best = append(best, abs)
			continue
		}

		other = append(other, abs)
	}

	return append(best, other...)
}

func download(ctx context.Context, raw string) (image.Image, error) {
	data, err := get(ctx, raw, 1<<20)
	if err != nil {
		return nil, err
	}

	if img, err := decodeICO(data); err == nil {
		return img, nil
	}

	if img, _, err := image.Decode(bytes.NewReader(data)); err == nil {
		return img, nil
	}

	return decodeSVG(data)
}

func decodeSVG(data []byte) (image.Image, error) {
	if !bytes.Contains(data[:min(len(data), 512)], []byte("<svg")) {
		return nil, errors.New("unknown image format")
	}

	ic, err := oksvg.ReadIconStream(bytes.NewReader(data), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, err
	}

	ic.SetTarget(0, 0, iconPx, iconPx)
	rgba := image.NewRGBA(image.Rect(0, 0, iconPx, iconPx))
	ic.Draw(rasterx.NewDasher(iconPx, iconPx, rasterx.NewScannerGV(iconPx, iconPx, rgba, rgba.Bounds())), 1)

	return rgba, nil
}

func decodeICO(data []byte) (image.Image, error) {
	if len(data) < 6 || binary.LittleEndian.Uint16(data[0:]) != 0 || binary.LittleEndian.Uint16(data[2:]) != 1 {
		return nil, errors.New("not an ico")
	}

	count := int(binary.LittleEndian.Uint16(data[4:]))
	bestSize, bestOff, bestLen := -1, 0, 0
	for i := range count {
		e := 6 + i*16
		if e+16 > len(data) {
			break
		}

		size := int(data[e])
		if size == 0 {
			size = 256
		}

		if size > bestSize {
			bestSize = size
			bestLen = int(binary.LittleEndian.Uint32(data[e+8:]))
			bestOff = int(binary.LittleEndian.Uint32(data[e+12:]))
		}
	}

	if bestSize < 0 || bestOff+bestLen > len(data) {
		return nil, errors.New("bad ico")
	}

	entry := data[bestOff : bestOff+bestLen]
	if bytes.HasPrefix(entry, []byte("\x89PNG")) {
		return png.Decode(bytes.NewReader(entry))
	}

	return decodeDIB(entry, bestSize)
}

func decodeDIB(b []byte, size int) (image.Image, error) {
	if len(b) < 40 || binary.LittleEndian.Uint16(b[14:]) != 32 {
		return nil, errors.New("only 32-bit ico images are supported")
	}

	hdr := int(binary.LittleEndian.Uint32(b[0:]))
	w := int(int32(binary.LittleEndian.Uint32(b[4:])))
	h := int(int32(binary.LittleEndian.Uint32(b[8:]))) / 2
	if w <= 0 || h <= 0 || hdr+w*h*4 > len(b) {
		return nil, errors.New("bad ico bitmap")
	}

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	px := b[hdr:]
	for y := range h {
		row := px[(h-1-y)*w*4:]
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{B: row[x*4], G: row[x*4+1], R: row[x*4+2], A: row[x*4+3]})
		}
	}

	return img, nil
}

func scaleIcon(src image.Image) image.Image {
	dst := image.NewNRGBA(image.Rect(0, 0, iconPx, iconPx))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)

	return dst
}

func opaqueCorners(img image.Image) bool {
	b := img.Bounds()
	pts := []image.Point{{b.Min.X + 2, b.Min.Y + 2}, {b.Max.X - 3, b.Min.Y + 2}, {b.Min.X + 2, b.Max.Y - 3}, {b.Max.X - 3, b.Max.Y - 3}}
	n := 0
	for _, p := range pts {
		_, _, _, a := img.At(p.X, p.Y).RGBA()
		if a > 0xe000 {
			n++
		}
	}

	return n >= 3
}

func scaleTo(r image.Rectangle, sz image.Point) f32.Affine2D {
	sx := float32(r.Dx()) / float32(sz.X)
	sy := float32(r.Dy()) / float32(sz.Y)

	return f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(sx, sy)).Offset(f32.Pt(float32(r.Min.X), float32(r.Min.Y)))
}
