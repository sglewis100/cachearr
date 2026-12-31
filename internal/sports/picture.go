package sports

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"math"
	"sync"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/webp"
)

// most is how large a picture may be before it's opened, so a small file can't ask for a lot of memory.
const most = 40e6

// Readable reports whether these bytes are a picture Cachearr can use.
func Readable(b []byte) bool {
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	return err == nil && c.Width > 0 && c.Height > 0 && c.Width*c.Height <= most
}

func open(b []byte) (image.Image, error) {
	if !Readable(b) {
		return nil, errors.New("not a picture that can be used")
	}
	m, _, err := image.Decode(bytes.NewReader(b))
	return m, err
}

func pack(m image.Image) ([]byte, error) {
	var b bytes.Buffer
	err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 88})
	return b.Bytes(), err
}

// Fill makes a picture this size, cutting off what doesn't fit, but never much: a wide one is set on a dark ground instead.
func Fill(b []byte, w, h int, label string) ([]byte, error) {
	m, err := open(b)
	if err != nil {
		return nil, err
	}
	shape, want := float64(m.Bounds().Dx())/float64(m.Bounds().Dy()), float64(w)/float64(h)
	if r := shape / want; r > 1.25 || r < 0.8 {
		return set(m, w, h, 1, label)
	}
	out, from := image.NewRGBA(image.Rect(0, 0, w, h)), m.Bounds()
	if shape > want {
		cut := (from.Dx() - int(float64(from.Dy())*want)) / 2
		from.Min.X, from.Max.X = from.Min.X+cut, from.Max.X-cut
	} else {
		cut := (from.Dy() - int(float64(from.Dx())/want)) / 2
		from.Min.Y, from.Max.Y = from.Min.Y+cut, from.Max.Y-cut
	}
	xdraw.CatmullRom.Scale(out, out.Bounds(), m, from, draw.Src, nil)
	tag(out, label)
	return pack(out)
}

// Logo sets a logo on a dark ground, whole and in its own colors.
func Logo(b []byte, w, h int, label string) ([]byte, error) {
	m, err := open(b)
	if err != nil {
		return nil, err
	}
	return set(m, w, h, 0.7, label)
}

func set(m image.Image, w, h int, part float64, label string) ([]byte, error) {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), image.NewUniform(color.RGBA{24, 32, 38, 255}), image.Point{}, draw.Src)
	size := m.Bounds()
	k := min(float64(w)*part/float64(size.Dx()), float64(h)*part/float64(size.Dy()))
	x, y := int(float64(size.Dx())*k), int(float64(size.Dy())*k)
	at := image.Rect((w-x)/2, (h-y)/2, (w-x)/2+x, (h-y)/2+y)
	if part < 1 && dark(m) { // most of these logos are drawn for a light page
		pad := int(float64(min(w, h)) * 0.04)
		draw.Draw(out, at.Inset(-pad), image.NewUniform(color.RGBA{240, 243, 244, 255}), image.Point{}, draw.Src)
	}
	xdraw.CatmullRom.Scale(out, at, m, size, draw.Over, nil)
	tag(out, label)
	return pack(out)
}

// dark reports whether what can be seen of a logo would get lost on a dark ground.
func dark(m image.Image) bool {
	b := m.Bounds()
	var sum, n float64
	for y := b.Min.Y; y < b.Max.Y; y += max(b.Dy()/60, 1) {
		for x := b.Min.X; x < b.Max.X; x += max(b.Dx()/60, 1) {
			r, g, bl, a := m.At(x, y).RGBA()
			if a > 0x4000 {
				sum += (0.3*float64(r) + 0.59*float64(g) + 0.11*float64(bl)) / float64(a)
				n++
			}
		}
	}
	return n > 0 && sum/n < 0.35
}

// Shrink makes a picture for a page.
func Shrink(b []byte, w int) ([]byte, error) {
	m, err := open(b)
	if err != nil {
		return nil, err
	}
	s := m.Bounds()
	if s.Dx() <= w {
		return b, nil
	}
	out := image.NewRGBA(image.Rect(0, 0, w, s.Dy()*w/s.Dx()))
	xdraw.CatmullRom.Scale(out, out.Bounds(), m, s, draw.Src, nil)
	return pack(out)
}

var bold = sync.OnceValues(func() (*opentype.Font, error) { return opentype.Parse(gobold.TTF) })

// tag writes which part of a card it is into the top left corner.
func tag(m *image.RGBA, text string) {
	if text == "" {
		return
	}
	f, err := bold()
	if err != nil {
		return
	}
	k := float64(min(m.Bounds().Dx(), m.Bounds().Dy())) / 720
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 40 * k, DPI: 72})
	if err != nil {
		return
	}
	defer face.Close()
	ground, ink := color.RGBA{210, 10, 10, 255}, color.RGBA{255, 255, 255, 255}
	switch text {
	case EarlyPrelims:
		ground = color.RGBA{37, 99, 235, 255}
	case Prelims:
		ground, ink = color.RGBA{245, 166, 35, 255}, color.RGBA{20, 20, 20, 255}
	}
	d := font.Drawer{Dst: m, Src: image.NewUniform(ink), Face: face}
	wide, tall := d.MeasureString(text).Ceil(), int(40*k)
	at, pad := int(32*k), int(20*k)
	box := image.Rect(at, at, at+wide+2*pad, at+tall+int(22*k))
	pill(m, box.Add(image.Pt(0, int(3*k))), color.RGBA{0, 0, 0, 90})
	pill(m, box, ground)
	d.Dot = fixed.P(box.Min.X+pad, box.Min.Y+int(47*k))
	d.DrawString(text)
}

// pill fills a rounded box with smooth edges.
func pill(m *image.RGBA, r image.Rectangle, c color.RGBA) {
	round := math.Min(float64(r.Dy())/2, float64(r.Dy())*0.3)
	mask := image.NewAlpha(r)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			dx := math.Max(math.Max(float64(r.Min.X)+round-float64(x)-0.5, float64(x)+0.5-float64(r.Max.X)+round), 0)
			dy := math.Max(math.Max(float64(r.Min.Y)+round-float64(y)-0.5, float64(y)+0.5-float64(r.Max.Y)+round), 0)
			mask.SetAlpha(x, y, color.Alpha{uint8(255 * math.Max(0, math.Min(1, round-math.Hypot(dx, dy)+0.5)))})
		}
	}
	draw.DrawMask(m, r, image.NewUniform(color.NRGBA(c)), image.Point{}, mask, r.Min, draw.Over)
}
