package scan

import (
	"fmt"
	"image"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/navingamage/triplicate/internal/geom"
	"github.com/navingamage/triplicate/internal/sheet"
)

// State says how far an answer can be trusted.
type State string

const (
	Read    State = "read"    // clear marks
	Blank   State = "blank"   // nothing there
	Unsure  State = "unsure"  // a person has to look
	Written State = "written" // handwriting, for a person to type
)

// Answer is what one question's area of the page says.
type Answer struct {
	Column string
	Value  string
	State  State
	Why    string // what made it unsure
	Crop   *image.Gray
}

// Result is one page.
type Result struct {
	Code    sheet.Code
	Answers []Answer
}

// Page reads one photograph of the given form.
func Page(img image.Image, s *sheet.Spec) (*Result, error) {
	pages, err := s.Layout()
	if err != nil {
		return nil, err
	}
	g := toGrey(img)
	dark := g.threshold()
	h, code, _, err := locate(g, dark, pages[:1])
	if err != nil {
		return nil, err
	}
	if code.Form != s.Hash() {
		return nil, fmt.Errorf("sheet %06d was printed from a different version of this form", code.Sheet)
	}
	if code.Page > len(pages) {
		return nil, fmt.Errorf("sheet %06d says it is page %d, and the form has %d", code.Sheet, code.Page, len(pages))
	}
	p := pages[code.Page-1]
	w := newWarp(h, dark, g, p)
	r := &Result{Code: code}
	for _, f := range p.Fields {
		r.Answers = append(r.Answers, read(g, w, f))
	}
	return r, nil
}

func read(g *grey, w *warp, f sheet.Placed) Answer {
	a := Answer{Column: f.Column}
	off := align(g, w, f.Marks)
	at := func(x, y float64) geom.Point { return w.at(geom.Point{X: x + off.X, Y: y + off.Y}) }
	// A little more than the question, so that no letter is cut in half.
	a.Crop = crop(g, at, sheet.Rect{X: f.Write.X - 5, Y: f.Write.Y - 2, W: f.Write.W + 10, H: f.Write.H + 4})

	fills := make([]float64, len(f.Marks))
	shades := make([]float64, len(f.Marks))
	for i, m := range f.Marks {
		fills[i], shades[i] = fill(g, settle(g, at, m), m)
	}
	smudged(fills, shades)
	switch f.Kind {
	case sheet.Choice, sheet.YesNo:
		opts := f.Options
		if f.Kind == sheet.YesNo {
			opts = []string{"true", "false"}
		}
		choice(&a, fills, opts)
	case sheet.Number:
		marks, minus := f.Marks, 0.0
		if f.Signed {
			last := len(marks) - 1
			marks, minus, fills = marks[:last], fills[last], fills[:last]
		}
		number(&a, f, columns(marks, fills), minus)
	case sheet.Date:
		date(&a, columns(f.Marks, fills))
	case sheet.Moment:
		moment(&a, columns(f.Marks, fills))
	case sheet.Clock:
		clock(&a, columns(f.Marks, fills))
	default:
		if inked(g, at, f) {
			a.State = Written
		} else {
			a.State = Blank
		}
	}
	return a
}

// How much of a box is covered. A thin tick covers about a sixth of it, and a
// speck or a line that strays in from next door covers a few hundredths.
const (
	empty = 0.05
	sure  = 0.12
	solid = 0.88
)

// smudged catches marks that a poor photograph has blurred away to a haze. No
// single point in the box is dark enough to be ink, but the box as a whole is
// darker than the empty ones beside it. That is a reason to ask, not an answer.
func smudged(fills, shades []float64) {
	if len(shades) < 2 {
		return
	}
	s := append([]float64(nil), shades...)
	sort.Float64s(s)
	usual := s[(len(s)-1)/2]
	for i := range fills {
		if fills[i] < empty && shades[i] > usual+0.035 {
			fills[i] = empty
		}
	}
}

func choice(a *Answer, fills []float64, opts []string) {
	var marked, open, faint []int
	for i, v := range fills {
		switch {
		case v >= sure:
			marked = append(marked, i)
			if v < solid {
				open = append(open, i)
			}
		case v >= empty:
			faint = append(faint, i)
		}
	}
	// Blacking out a box cancels it, but only when another is marked. Some
	// people fill boxes in and mean it.
	if len(marked) > 1 && len(open) == 1 {
		marked = open
	}
	switch {
	case len(marked) == 1 && len(faint) == 0:
		a.State, a.Value = Read, opts[marked[0]]
	case len(marked) == 1:
		a.State, a.Value, a.Why = Unsure, opts[marked[0]], "there is a faint mark in another box"
	case len(marked) > 1:
		a.State, a.Why = Unsure, "more than one box is marked"
	case len(faint) > 0:
		a.State, a.Why = Unsure, "the mark is very faint"
		if len(faint) == 1 {
			a.Value = opts[faint[0]]
		}
	default:
		a.State = Blank
	}
}

type digit struct {
	value int // -1 when the column is empty
	why   string
}

func columns(marks []sheet.Mark, fills []float64) []digit {
	n := 0
	for _, m := range marks {
		n = max(n, m.Col+1)
	}
	type hit struct {
		row  int
		fill float64
	}
	cols := make([][]hit, n)
	for i, m := range marks {
		cols[m.Col] = append(cols[m.Col], hit{m.Row, fills[i]})
	}
	out := make([]digit, n)
	for c, hs := range cols {
		sort.Slice(hs, func(i, j int) bool { return hs[i].fill > hs[j].fill })
		switch first, second := hs[0], hs[1]; {
		case first.fill < empty:
			out[c].value = -1
		case second.fill >= sure:
			out[c] = digit{first.row, "two circles are filled under one digit"}
		case first.fill < sure:
			out[c] = digit{first.row, "a circle is only faintly filled"}
		case second.fill >= empty && second.fill > first.fill/3:
			out[c] = digit{first.row, "there is a faint mark beside a filled circle"}
		default:
			out[c].value = first.row
		}
	}
	return out
}

func trouble(ds []digit) string {
	for _, d := range ds {
		if d.why != "" {
			return d.why
		}
	}
	return ""
}

func text(ds []digit) string {
	var b strings.Builder
	for _, d := range ds {
		if d.value < 0 {
			b.WriteByte(' ')
		} else {
			fmt.Fprint(&b, d.value)
		}
	}
	return b.String()
}

func number(a *Answer, f sheet.Placed, ds []digit, minus float64) {
	whole, part := text(ds[:f.Digits]), text(ds[f.Digits:])
	if strings.TrimSpace(whole+part) == "" {
		a.State = Blank
		if minus >= empty {
			a.State, a.Why = Unsure, "the minus is marked, with no number"
		}
		return
	}
	a.Why = trouble(ds)
	if minus >= empty && (minus < sure || minus >= solid) {
		// A box that is blacked out was cancelled, or was filled in on purpose.
		a.Why = "it is not clear whether the minus is marked"
	}
	// Some people start at the left and some line up on the right. Both are
	// plain enough as long as there is no gap in the middle.
	whole = strings.TrimSpace(whole)
	part = strings.TrimRight(part, " ")
	if strings.Contains(whole, " ") || strings.Contains(part, " ") {
		a.State, a.Why = Unsure, "a digit is missing from the middle"
		a.Value = strings.ReplaceAll(whole, " ", "")
		return
	}
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	a.Value = whole
	if part != "" {
		a.Value += "." + part
	}
	if minus >= sure && strings.Trim(a.Value, "0.") != "" {
		a.Value = "-" + a.Value
	}
	var v float64
	fmt.Sscan(a.Value, &v)
	switch {
	case a.Why != "":
	case f.Max != nil && v > *f.Max:
		a.Why = fmt.Sprintf("the most allowed is %g", *f.Max)
	case f.Min != nil && v < *f.Min:
		a.Why = fmt.Sprintf("the least allowed is %g", *f.Min)
	}
	a.State = Read
	if a.Why != "" {
		a.State = Unsure
	}
}

func date(a *Answer, ds []digit) {
	t := text(ds)
	if strings.TrimSpace(t) == "" {
		a.State = Blank
		return
	}
	a.State, a.Why = Unsure, trouble(ds)
	if strings.Contains(t, " ") {
		// 3 March may be marked as " 3 3", which is still clear.
		dd, mm := strings.TrimSpace(t[:2]), strings.TrimSpace(t[2:4])
		if len(dd) == 0 || len(mm) == 0 || strings.Contains(t[4:], " ") {
			a.Why = "part of the date is missing"
			return
		}
		t = fmt.Sprintf("%02s%02s%s", dd, mm, t[4:])
	}
	iso := t[4:] + "-" + t[2:4] + "-" + t[:2]
	a.Value = iso
	if _, err := time.Parse("2006-01-02", iso); err != nil {
		a.Why = "there is no such date"
		return
	}
	if a.Why == "" {
		a.State = Read
	}
}

func clock(a *Answer, ds []digit) {
	t := text(ds)
	if strings.TrimSpace(t) == "" {
		a.State = Blank
		return
	}
	a.State, a.Why = Unsure, trouble(ds)
	hh := strings.TrimSpace(t[:2])
	if hh == "" || strings.Contains(t[2:], " ") {
		a.Why = "part of the time is missing"
		return
	}
	a.Value = fmt.Sprintf("%02s:%s", hh, t[2:])
	if _, err := time.Parse("15:04", a.Value); err != nil {
		a.Why = "there is no such time"
		return
	}
	if a.Why == "" {
		a.State = Read
	}
}

// moment is a date and a time. One without the other needs a person.
func moment(a *Answer, ds []digit) {
	var d, c Answer
	date(&d, ds[:8])
	clock(&c, ds[8:])
	a.State = Unsure
	switch {
	case d.State == Blank && c.State == Blank:
		a.State = Blank
		return
	case d.State == Blank:
		a.Why = "there is a time and no date"
	case c.State == Blank:
		a.Why = "there is a date and no time"
	case d.State == Read && c.State == Read:
		a.State = Read
	case d.Why != "":
		a.Why = d.Why
	default:
		a.Why = c.Why
	}
	if d.Value != "" && c.Value != "" {
		a.Value = d.Value + " " + c.Value
	}
}

// fill measures how much of the inside of a box is ink, against the paper just
// around it. shade is the average darkness, which a blurred mark still has.
func fill(g *grey, at func(x, y float64) geom.Point, m sheet.Mark) (covered, shade float64) {
	cx, cy := m.Centre()
	var around []float64
	for i := range 24 {
		t := float64(i) / 24 * 2 * math.Pi
		around = append(around, g.at(at(cx+math.Cos(t)*(m.W/2+2.2), cy+math.Sin(t)*(m.W/2+2.2))))
	}
	sort.Float64s(around)
	white := around[len(around)*3/4]

	const n = 13
	in := m.W/2 - 2
	ink, total := 0, 0
	for j := range n {
		for i := range n {
			dx := (float64(i)/(n-1)*2 - 1) * in
			dy := (float64(j)/(n-1)*2 - 1) * in
			if m.Round && dx*dx+dy*dy > in*in {
				continue
			}
			total++
			v := g.at(at(cx+dx, cy+dy)) / max(white, 1)
			shade += 1 - v
			if v < 0.76 {
				ink++
			}
		}
	}
	return float64(ink) / float64(total), shade / float64(total)
}

// align nudges a whole question into place by laying the outlines of its boxes
// over the printed ones. It takes up what is left after the edges are matched.
func align(g *grey, w *warp, marks []sheet.Mark) geom.Point {
	var best geom.Point
	if len(marks) == 0 {
		return best
	}
	score := func(p geom.Point) float64 {
		s := 0.0
		for _, m := range marks {
			s += outline(g, w.at, m, p)
		}
		return s
	}
	top := score(best)
	for _, step := range []float64{1.5, 0.5} {
		best, top = climb(best, top, 3, step, score)
	}
	return best
}

// settle does the same for one box. Paper that bows in the middle moves the
// boxes in a long row by different amounts.
func settle(g *grey, at func(x, y float64) geom.Point, m sheet.Mark) func(x, y float64) geom.Point {
	through := func(p geom.Point) geom.Point { return at(p.X, p.Y) }
	score := func(p geom.Point) float64 {
		// Moving further has to be worth it, or a scribble could drag the box.
		return outline(g, through, m, p) - 6*math.Hypot(p.X, p.Y)
	}
	best, top := geom.Point{}, score(geom.Point{})
	best, top = climb(best, top, 4, 1, score)
	best, _ = climb(best, top, 2, 0.4, score)
	return func(x, y float64) geom.Point { return at(x+best.X, y+best.Y) }
}

func climb(from geom.Point, top float64, n int, step float64, score func(geom.Point) float64) (geom.Point, float64) {
	best := from
	for j := -n; j <= n; j++ {
		for i := -n; i <= n; i++ {
			p := geom.Point{X: from.X + float64(i)*step, Y: from.Y + float64(j)*step}
			if v := score(p); v > top {
				best, top = p, v
			}
		}
	}
	return best, top
}

// outline is higher the darker the picture is along the edge of a box.
func outline(g *grey, at func(geom.Point) geom.Point, m sheet.Mark, off geom.Point) float64 {
	cx, cy := m.Centre()
	s := 0.0
	for i := range 16 {
		t := (float64(i) + 0.5) / 16 * 2 * math.Pi
		ux, uy := math.Cos(t), math.Sin(t)
		if !m.Round {
			k := max(math.Abs(ux), math.Abs(uy))
			ux, uy = ux/k, uy/k
		}
		s -= g.at(at(geom.Point{X: cx + off.X + ux*m.W/2, Y: cy + off.Y + uy*m.W/2}))
	}
	return s
}

const perPoint = 3 // pixels in a crop for each point on the page

func crop(g *grey, at func(x, y float64) geom.Point, r sheet.Rect) *image.Gray {
	out := image.NewGray(image.Rect(0, 0, int(r.W*perPoint), int(r.H*perPoint)))
	for y := range out.Rect.Dy() {
		for x := range out.Rect.Dx() {
			out.Pix[y*out.Stride+x] = uint8(g.at(at(r.X+(float64(x)+0.5)/perPoint, r.Y+(float64(y)+0.5)/perPoint)))
		}
	}
	return out
}

// inked reports whether anything was written on the lines.
func inked(g *grey, at func(x, y float64) geom.Point, f sheet.Placed) bool {
	const lineH = 24.0
	ink, total := 0, 0
	for l := range f.Lines {
		// Stop short of the printed line itself.
		y0 := f.Write.Y + 3 + float64(l)*lineH
		var row []float64
		for y := y0 + 4; y < y0+lineH-4; y += 0.7 {
			for x := f.Write.X + 2; x < f.Write.X+f.Write.W-2; x += 0.7 {
				row = append(row, g.at(at(x, y)))
			}
		}
		// Compare each stretch with its own paper, in case of a shadow.
		cols := int((f.Write.W-4)/0.7) + 1
		for c := 0; c < cols; c += 40 {
			var part []float64
			for i := range row {
				if i%cols >= c && i%cols < c+40 {
					part = append(part, row[i])
				}
			}
			if len(part) == 0 {
				continue
			}
			sorted := append([]float64(nil), part...)
			sort.Float64s(sorted)
			white := sorted[len(sorted)*3/4]
			for _, v := range part {
				if v < white*0.72 {
					ink++
				}
				total++
			}
		}
	}
	return total > 0 && float64(ink) > max(25, 0.0012*float64(total))
}
