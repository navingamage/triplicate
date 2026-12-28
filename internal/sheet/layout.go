package sheet

import (
	"errors"
	"fmt"
	"strings"
)

// Measurements are in points, 72 to the inch, from the top left of the page.
const (
	finder  = 28.0 // the target printed in each corner
	inset   = 26.0 // from the paper's edge to a target
	bitW    = 6.0
	bitH    = 9.0
	tick    = 8.0 // the squares down each side
	tickGap = 48.0
	boxSize = 12.0 // a tick box
	bubble  = 11.0 // a digit's circle
	pitch   = 15.0 // from one digit's circle to the next
	left    = 72.0
	topY    = 128.0
	gutter  = 22.0
	lineH   = 24.0
)

// Rect is an area of the page.
type Rect struct{ X, Y, W, H float64 }

// Centre is the middle of the area.
func (r Rect) Centre() (x, y float64) { return r.X + r.W/2, r.Y + r.H/2 }

// Mark is a place where ink means something.
type Mark struct {
	Rect
	Row, Col int // option number, or digit value and column
	Round    bool
	Minus    bool // the box beside a number that makes it negative
}

// Placed is a question and where it sits on the page.
type Placed struct {
	Field
	Marks []Mark
	Write Rect // the area to crop for a person to read
}

// Label is a piece of printed text.
type Label struct {
	X, Y float64 // the start of the baseline
	Size float64
	Bold bool
	Grey bool
	Text string
}

// Page is one side of paper.
type Page struct {
	W, H    float64
	Number  int
	Of      int
	Fields  []Placed
	Labels  []Label
	Rules   []Rect // thin lines to write on
	Finders [4]Rect
	Ticks   [2][]Rect // left and right, top to bottom
	Bits    [CodeBits]Rect
}

var papers = map[string][2]float64{"letter": {612, 792}, "a4": {595.28, 841.89}}

type block struct {
	f     Field
	w, h  float64
	place func(p *Page, x, y float64) Placed
}

// Layout sets out the form over as many pages as it needs.
func (s *Spec) Layout() ([]*Page, error) {
	size, ok := papers[s.Paper]
	if !ok {
		return nil, fmt.Errorf("unknown paper %q", s.Paper)
	}
	W, H := size[0], size[1]
	width := W - 2*left
	bottom := H - inset - finder - 12

	var pages []*Page
	var p *Page
	add := func() {
		p = newPage(W, H, len(pages)+1)
		pages = append(pages, p)
	}
	add()
	y := topY
	for i := 0; i < len(s.Fields); {
		// Fill a row with as many blocks as fit side by side.
		var row []block
		used, tall := 0.0, 0.0
		for i < len(s.Fields) {
			b := s.block(s.Fields[i], width)
			if len(row) > 0 && used+gutter+b.w > width {
				break
			}
			if len(row) > 0 {
				used += gutter
			}
			used += b.w
			tall = max(tall, b.h)
			row = append(row, b)
			i++
		}
		if y+tall > bottom {
			if y == topY {
				return nil, fmt.Errorf("question %q does not fit on one page", row[0].f.Column)
			}
			add()
			y = topY
			if y+tall > bottom {
				return nil, fmt.Errorf("question %q does not fit on one page", row[0].f.Column)
			}
		}
		x := left
		for _, b := range row {
			p.Fields = append(p.Fields, b.place(p, x, y))
			x += b.w + gutter
		}
		y += tall + 16
	}
	if len(pages) > 15 {
		return nil, errors.New("the form needs more than 15 pages, so remove some questions")
	}
	words := s.Say()
	for _, p := range pages {
		p.Of = len(pages)
		p.Labels = append(p.Labels,
			Label{X: left, Y: 82, Size: 17, Bold: true, Text: s.Title},
			Label{X: left, Y: 98, Size: 8.5, Grey: true, Text: words.Boxes},
			Label{X: left, Y: 109, Size: 8.5, Grey: true, Text: words.Numbers},
		)
	}
	return pages, nil
}

func newPage(W, H float64, n int) *Page {
	p := &Page{W: W, H: H, Number: n}
	r, b := W-inset-finder, H-inset-finder
	p.Finders = [4]Rect{{inset, inset, finder, finder}, {r, inset, finder, finder}, {r, b, finder, finder}, {inset, b, finder, finder}}
	mid := finder / 2
	x0 := W/2 - CodeBits*bitW/2
	for i := range p.Bits {
		p.Bits[i] = Rect{x0 + float64(i)*bitW, inset + mid - bitH/2, bitW, bitH}
	}
	for y := inset + finder + tickGap/2; y < b-tickGap/3; y += tickGap {
		p.Ticks[0] = append(p.Ticks[0], Rect{inset + mid - tick/2, y - tick/2, tick, tick})
		p.Ticks[1] = append(p.Ticks[1], Rect{r + mid - tick/2, y - tick/2, tick, tick})
	}
	return p
}

func title(f Field) string {
	if f.Required {
		return f.Label + " *"
	}
	return f.Label
}

func (s *Spec) block(f Field, width float64) block {
	const head = 15.0 // room for the question itself
	name := title(f)
	b := block{f: f}
	switch f.Kind {
	case Choice, YesNo:
		opts := []string{s.Say().Yes, s.Say().No}
		if f.Kind == Choice {
			opts = nil
			for _, o := range f.Options {
				opts = append(opts, f.Shown(o))
			}
		}
		const rowH = 19.0
		type spot struct{ x, y float64 }
		at := make([]spot, len(opts))
		x, y := 0.0, head
		for i, o := range opts {
			w := boxSize + 5 + TextWidth(Printable(o), 10, false) + 16
			if x > 0 && x+w-16 > width {
				x, y = 0, y+rowH
			}
			at[i] = spot{x, y}
			x += w
			b.w = max(b.w, x-16)
		}
		b.h = y + boxSize
		b.place = func(p *Page, X, Y float64) Placed {
			out := Placed{Field: f, Write: Rect{X - 4, Y, b.w + 8, b.h + 4}}
			for i, o := range opts {
				m := Mark{Rect: Rect{X + at[i].x, Y + at[i].y, boxSize, boxSize}, Row: i}
				out.Marks = append(out.Marks, m)
				p.Labels = append(p.Labels, Label{X: m.X + boxSize + 5, Y: m.Y + 9.7, Size: 10, Text: o})
			}
			p.Labels = append(p.Labels, Label{X: X, Y: Y + 9, Size: 10, Bold: true, Text: name})
			return out
		}
	case Number, Date, Moment, Clock:
		cols, point := f.Digits+f.Decimals, f.Digits
		var heads []rune
		var breaks []int // columns with a gap before them
		switch f.Kind {
		case Date:
			heads, breaks = []rune(s.Say().Date), []int{2, 4}
		case Moment:
			heads, breaks = []rune(s.Say().Date+s.Say().Time), []int{2, 4, 8, 8, 10}
		case Clock:
			heads, breaks = []rune(s.Say().Time), []int{2}
		default:
			breaks = []int{point}
		}
		if heads != nil {
			cols = len(heads)
		}
		margin := 14.0
		if f.Signed {
			margin += 26 // room for the minus
		}
		const gap = 7.0
		colX := func(c int) float64 {
			x := margin + float64(c)*pitch
			for _, b := range breaks {
				if c >= b {
					x += gap
				}
			}
			return x
		}
		const cell = 17.0
		b.w = colX(cols-1) + pitch
		b.h = head + cell + 4 + 10*pitch
		if heads != nil {
			b.h += 9
		}
		b.place = func(p *Page, X, Y float64) Placed {
			out := Placed{Field: f, Write: Rect{X, Y, b.w + 6, b.h + 4}}
			y := Y + head
			if heads != nil {
				for c := range cols {
					p.Labels = append(p.Labels, Label{X: X + colX(c) + 3, Y: y + 6, Size: 7, Grey: true, Text: string(heads[c])})
				}
				y += 9
			}
			for c := range cols {
				// Boxes to write the number in, so a person can check the marks.
				p.Rules = append(p.Rules, Rect{X + colX(c) - 2, y, pitch, 0}, Rect{X + colX(c) - 2, y + cell, pitch, 0},
					Rect{X + colX(c) - 2, y, 0, cell}, Rect{X + colX(c) - 2 + pitch, y, 0, cell})
			}
			if f.Decimals > 0 {
				p.Labels = append(p.Labels, Label{X: X + colX(point) - 7, Y: y + cell - 3, Size: 13, Bold: true, Text: "."})
			}
			if f.Signed {
				p.Labels = append(p.Labels, Label{X: X, Y: y + boxSize + 12, Size: 7, Grey: true, Text: s.Say().Minus})
			}
			sign := Mark{Rect: Rect{X + 3, y + 2.5, boxSize, boxSize}, Minus: true}
			y += cell + 4
			for d := range 10 {
				p.Labels = append(p.Labels, Label{X: X + margin - 13, Y: y + float64(d)*pitch + 8.6, Size: 8.5, Text: fmt.Sprint(d)})
				for c := range cols {
					out.Marks = append(out.Marks, Mark{Rect: Rect{X + colX(c), y + float64(d)*pitch, bubble, bubble}, Row: d, Col: c, Round: true})
				}
			}
			if f.Signed {
				out.Marks = append(out.Marks, sign)
			}
			p.Labels = append(p.Labels, Label{X: X, Y: Y + 9, Size: 10, Bold: true, Text: name})
			return out
		}
		b.w = max(b.w, TextWidth(Printable(name), 10, true))
	default:
		b.w = width
		if f.Lines == 1 {
			b.w = width/2 - gutter/2
		}
		b.w = max(b.w, min(width, TextWidth(Printable(name), 10, true)))
		b.h = head + float64(f.Lines)*lineH
		b.place = func(p *Page, X, Y float64) Placed {
			for i := range f.Lines {
				p.Rules = append(p.Rules, Rect{X, Y + head + float64(i+1)*lineH, b.w, 0})
			}
			p.Labels = append(p.Labels, Label{X: X, Y: Y + 9, Size: 10, Bold: true, Text: name})
			// Leave the question out of the crop, and keep the tails of letters.
			return Placed{Field: f, Write: Rect{X, Y + head - 3, b.w, float64(f.Lines)*lineH + 9}}
		}
	}
	return b
}

// Printable swaps characters that would print badly for ones that will not.
func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '’' || r == '‘' || r == 'ʻ':
			return '\''
		case r == '“' || r == '”':
			return '"'
		case r == '–' || r == '—':
			return '-'
		case r < 32 || r > 126 && r < 160:
			return '?'
		}
		return r
	}, s)
}

// TextWidth measures a string in Helvetica.
func TextWidth(s string, size float64, bold bool) float64 {
	w := 0
	for _, r := range s {
		if r >= 32 && r < 127 {
			w += int(helvetica[r-32])
		} else if r < 256 {
			w += 556
		} else {
			w += 1000 // drawn with a font this cannot see, so leave plenty
		}
	}
	out := float64(w) * size / 1000
	if bold {
		out *= 1.07 // the bold widths differ letter by letter, and never by more
	}
	return out
}

var helvetica = [95]uint16{
	278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 278, 278, 584, 584, 584, 556,
	1015, 667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778,
	667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 278, 278, 278, 469, 556,
	333, 556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556,
	556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500, 334, 260, 334, 584,
}
