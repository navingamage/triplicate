// Package simulate fills in a form with a pen and photographs it with a phone,
// neither of which exists. The demo and the tests use it.
package simulate

import (
	"image"
	"math"
	"math/rand/v2"
	"strings"

	"github.com/navingamage/triplicate/internal/geom"
	"github.com/navingamage/triplicate/internal/sheet"
)

const scale = 3 // pixels to the point on the flat page

// Paper is a flat page before it is photographed.
type Paper struct {
	page *sheet.Page
	img  *image.Gray
	rnd  *rand.Rand
}

// Print draws one page of a form.
func Print(s *sheet.Spec, page, number int, seed uint64) (*Paper, error) {
	pages, err := s.Layout()
	if err != nil {
		return nil, err
	}
	p := pages[page-1]
	out := &Paper{page: p, img: image.NewGray(image.Rect(0, 0, int(p.W*scale), int(p.H*scale))), rnd: rand.New(rand.NewPCG(seed, 7))}
	for i := range out.img.Pix {
		out.img.Pix[i] = 246
	}
	for _, f := range p.Finders {
		m := f.W / 7
		out.rect(f, 25)
		out.rect(sheet.Rect{X: f.X + m, Y: f.Y + m, W: f.W - 2*m, H: f.H - 2*m}, 246)
		out.rect(sheet.Rect{X: f.X + 2*m, Y: f.Y + 2*m, W: f.W - 4*m, H: f.H - 4*m}, 25)
	}
	for _, side := range p.Ticks {
		for _, t := range side {
			out.rect(t, 25)
		}
	}
	for i, on := range (sheet.Code{Form: s.Hash(), Page: page, Sheet: number}).Bits() {
		if on {
			out.rect(p.Bits[i], 25)
		}
	}
	for _, f := range p.Fields {
		for _, m := range f.Marks {
			cx, cy := m.Centre()
			for i := range 200 {
				t := float64(i) / 200 * 2 * math.Pi
				x, y := math.Cos(t), math.Sin(t)
				if !m.Round {
					k := max(math.Abs(x), math.Abs(y))
					x, y = x/k, y/k
				}
				out.dot(cx+x*m.W/2, cy+y*m.W/2, 0.4, 25)
			}
		}
	}
	for _, r := range p.Rules {
		out.line(r.X, r.Y, r.X+r.W, r.Y+r.H, 0.25, 120)
	}
	for _, l := range p.Labels {
		out.text(l.X, l.Y-l.Size*0.7, l.Size*0.7/7, 0.35, 30, strings.ToUpper(l.Text), 0)
	}
	return out, nil
}

func (p *Paper) set(x, y int, v uint8) {
	if image.Pt(x, y).In(p.img.Rect) && p.img.Pix[y*p.img.Stride+x] > v {
		p.img.Pix[y*p.img.Stride+x] = v
	}
}

func (p *Paper) rect(r sheet.Rect, v uint8) {
	for y := int(r.Y * scale); y < int((r.Y+r.H)*scale); y++ {
		for x := int(r.X * scale); x < int((r.X+r.W)*scale); x++ {
			p.img.Pix[y*p.img.Stride+x] = v
		}
	}
}

func (p *Paper) dot(x, y, r float64, v uint8) {
	for j := int((y - r) * scale); j <= int((y+r)*scale); j++ {
		for i := int((x - r) * scale); i <= int((x+r)*scale); i++ {
			dx, dy := (float64(i)+0.5)/scale-x, (float64(j)+0.5)/scale-y
			if dx*dx+dy*dy <= r*r+0.02 {
				p.set(i, j, v)
			}
		}
	}
}

func (p *Paper) line(x0, y0, x1, y1, r float64, v uint8) {
	n := int(math.Hypot(x1-x0, y1-y0)*scale) + 1
	for i := range n + 1 {
		t := float64(i) / float64(n)
		p.dot(x0+(x1-x0)*t, y0+(y1-y0)*t, r, v)
	}
}

func (p *Paper) text(x, y, unit, r float64, v uint8, s string, wobble float64) {
	for _, c := range s {
		if c == ' ' {
			x += 4 * unit
			continue
		}
		g, ok := glyphs[c]
		if !ok {
			g = glyphs['O']
		}
		dy := (p.rnd.Float64() - 0.5) * wobble
		for row, bits := range g {
			for col := range 5 {
				if bits>>(4-col)&1 == 1 {
					p.dot(x+float64(col)*unit, y+dy+float64(row)*unit, max(r, unit*0.5), v)
				}
			}
		}
		x += 6 * unit
	}
}

// Pen is how marks are made.
type Pen struct {
	Width float64
	Shade uint8 // 40 for ink, about 120 for pencil
}

// Ink is an ordinary ballpoint.
var Ink = Pen{Width: 0.6, Shade: 55}

// Answer fills in a question. Values are written the way the database holds
// them: an option, true or false, 2024-03-09, or a number.
func (p *Paper) Answer(column, value string, pen Pen) {
	for _, f := range p.page.Fields {
		if f.Column != column || value == "" {
			continue
		}
		switch f.Kind {
		case sheet.Choice:
			for i, o := range f.Options {
				if o == value {
					p.Cross(column, i, pen)
				}
			}
		case sheet.YesNo:
			p.Cross(column, map[string]int{"true": 0, "false": 1}[value], pen)
		case sheet.Date:
			d := strings.ReplaceAll(value, "-", "")
			p.digits(f, d[6:]+d[4:6]+d[:4], pen)
		case sheet.Moment:
			d := strings.NewReplacer("-", "", " ", "", ":", "").Replace(value)
			p.digits(f, d[6:8]+d[4:6]+d[:4]+d[8:], pen)
		case sheet.Clock:
			p.digits(f, strings.ReplaceAll(value, ":", ""), pen)
		case sheet.Number:
			if v, ok := strings.CutPrefix(value, "-"); ok {
				value = v
				p.Cross(column, len(f.Marks)-1, pen)
			}
			whole, part, _ := strings.Cut(value, ".")
			p.digits(f, strings.Repeat(" ", f.Digits-len(whole))+whole+part, pen)
		default:
			unit := 1.9
			perLine := int(f.Write.W / (6 * unit))
			for l := 0; l < f.Lines && value != ""; l++ {
				n := min(perLine, len(value))
				p.text(f.Write.X+3, f.Write.Y+8+float64(l)*24, unit, pen.Width, pen.Shade, strings.ToUpper(value[:n]), 1.5)
				value = value[n:]
			}
		}
	}
}

func (p *Paper) digits(f sheet.Placed, s string, pen Pen) {
	for _, m := range f.Marks {
		if m.Round && m.Col < len(s) && s[m.Col] == byte('0'+m.Row) {
			x, y := m.Centre()
			for i := range 60 { // scribbled in, not quite to the edge
				t := float64(i) / 60
				a := t * 9 * math.Pi
				p.dot(x+math.Cos(a)*t*m.W*0.4, y+math.Sin(a)*t*m.W*0.4, pen.Width*1.3, pen.Shade)
			}
		}
	}
}

func (p *Paper) mark(column string, i int) sheet.Mark {
	for _, f := range p.page.Fields {
		if f.Column == column {
			return f.Marks[i]
		}
	}
	panic("no question " + column)
}

// Cross puts an X in a box.
func (p *Paper) Cross(column string, i int, pen Pen) {
	m := p.mark(column, i)
	j := func() float64 { return (p.rnd.Float64() - 0.5) * 2 }
	p.line(m.X+1+j(), m.Y+1+j(), m.X+m.W-1+j(), m.Y+m.H-1+j(), pen.Width, pen.Shade)
	p.line(m.X+m.W-1+j(), m.Y+1+j(), m.X+1+j(), m.Y+m.H-1+j(), pen.Width, pen.Shade)
}

// Tick puts a tick in a box, which covers much less of it than an X.
func (p *Paper) Tick(column string, i int, pen Pen) {
	m := p.mark(column, i)
	p.line(m.X+2, m.Y+m.H*0.5, m.X+m.W*0.4, m.Y+m.H-2.5, pen.Width, pen.Shade)
	p.line(m.X+m.W*0.4, m.Y+m.H-2.5, m.X+m.W+1, m.Y-1, pen.Width, pen.Shade)
}

// Blot blacks a box out.
func (p *Paper) Blot(column string, i int, pen Pen) {
	m := p.mark(column, i)
	p.rect(m.Rect, pen.Shade)
}

// Speck leaves a stray dot in a box.
func (p *Paper) Speck(column string, i int, r float64) {
	x, y := p.mark(column, i).Centre()
	p.dot(x+1, y-1, r, 60)
}

// Camera is how the picture was taken.
type Camera struct {
	W, H   int
	Turn   float64 // degrees
	Tilt   float64 // how much smaller the far edge looks, 0 to about 0.3
	Zoom   float64 // how much of the frame the page fills
	Curl   float64 // how far the page bows, in points
	Shadow float64 // how much darker one side is, 0 to 0.6
	Noise  float64
	Blur   int
}

// Shoot takes the picture.
func (p *Paper) Shoot(c Camera, seed uint64) *image.Gray {
	rnd := rand.New(rand.NewPCG(seed, 11))
	W, H := p.page.W, p.page.H
	k := c.Zoom * min(float64(c.W)/W, float64(c.H)/H)
	sin, cos := math.Sincos(c.Turn * math.Pi / 180)
	if math.Abs(sin) > 0.5 {
		k = c.Zoom * min(float64(c.W)/H, float64(c.H)/W)
	}
	corner := func(x, y float64) geom.Point {
		squeeze := 1 - c.Tilt*(1-y/H)
		x, y = (x-W/2)*k*squeeze, (y-H/2)*k*(1-c.Tilt/3)
		return geom.Point{X: float64(c.W)/2 + x*cos - y*sin, Y: float64(c.H)/2 + x*sin + y*cos}
	}
	from := [4]geom.Point{corner(0, 0), corner(W, 0), corner(W, H), corner(0, H)}
	inverse, err := geom.FromCorners(from, [4]geom.Point{{X: 0, Y: 0}, {X: W, Y: 0}, {X: W, Y: H}, {X: 0, Y: H}})
	if err != nil {
		panic(err)
	}
	out := image.NewGray(image.Rect(0, 0, c.W, c.H))
	for y := range c.H {
		for x := range c.W {
			q := inverse.Apply(geom.Point{X: float64(x) + 0.5, Y: float64(y) + 0.5})
			v := 95 + 12*math.Sin(float64(x)/37+math.Sin(float64(y)/90)*3) // a wooden desk
			if q.X >= 0 && q.Y >= 0 && q.X < W && q.Y < H {
				sy := q.Y + c.Curl*math.Sin(q.Y/H*math.Pi)*(0.4+0.6*math.Sin(q.X/W*math.Pi))
				v = p.sample(q.X, sy)
			}
			v *= 1 - c.Shadow*smooth((float64(x)/float64(c.W)+float64(y)/float64(c.H)-0.7)*3)
			v += rnd.NormFloat64() * c.Noise
			out.Pix[y*out.Stride+x] = uint8(min(max(v, 0), 255))
		}
	}
	for range c.Blur {
		out = blur(out)
	}
	return out
}

func smooth(t float64) float64 {
	t = min(max(t, 0), 1)
	return t * t * (3 - 2*t)
}

func (p *Paper) sample(x, y float64) float64 {
	fx, fy := x*scale-0.5, y*scale-0.5
	xi, yi := int(math.Floor(fx)), int(math.Floor(fy))
	get := func(x, y int) float64 {
		x, y = min(max(x, 0), p.img.Rect.Dx()-1), min(max(y, 0), p.img.Rect.Dy()-1)
		return float64(p.img.Pix[y*p.img.Stride+x])
	}
	dx, dy := fx-float64(xi), fy-float64(yi)
	return (get(xi, yi)*(1-dx)+get(xi+1, yi)*dx)*(1-dy) + (get(xi, yi+1)*(1-dx)+get(xi+1, yi+1)*dx)*dy
}

func blur(in *image.Gray) *image.Gray {
	out := image.NewGray(in.Rect)
	w, h := in.Rect.Dx(), in.Rect.Dy()
	for y := range h {
		for x := range w {
			sum, n := 0, 0
			for j := max(0, y-1); j <= min(h-1, y+1); j++ {
				for i := max(0, x-1); i <= min(w-1, x+1); i++ {
					sum += int(in.Pix[j*in.Stride+i])
					n++
				}
			}
			out.Pix[y*out.Stride+x] = uint8(sum / n)
		}
	}
	return out
}
