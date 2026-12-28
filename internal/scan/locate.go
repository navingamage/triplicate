package scan

import (
	"errors"
	"math"
	"sort"

	"github.com/navingamage/triplicate/internal/geom"
	"github.com/navingamage/triplicate/internal/sheet"
)

// target is a corner marker found in the picture.
type target struct {
	geom.Point
	module float64
	hits   int
}

// findTargets looks for the corner markers. A line through the middle of one
// crosses dark, light, dark, light, dark in the proportions 1:1:3:1:1 whatever
// the angle, and very little else does.
func findTargets(dark []bool, w, h int) []target {
	at := func(x, y int) bool { return x >= 0 && y >= 0 && x < w && y < h && dark[y*w+x] }

	// cross measures the pattern through a point along one axis.
	cross := func(x, y, dx, dy int) (centre, module float64, ok bool) {
		if !at(x, y) {
			return 0, 0, false
		}
		limit := max(w, h) / 6
		walk := func(sign int) (runs [3]int) {
			i := 1
			for k, want := range []bool{true, false, true} {
				for runs[k] < limit && at(x+sign*i*dx, y+sign*i*dy) == want {
					// The edge of the picture is light, so stop there.
					if px, py := x+sign*i*dx, y+sign*i*dy; px < 0 || py < 0 || px >= w || py >= h {
						break
					}
					runs[k]++
					i++
				}
			}
			return runs
		}
		a, b := walk(-1), walk(1)
		runs := [5]int{a[2], a[1], a[0] + b[0] + 1, b[1], b[2]}
		m, ok := ratio(runs)
		return float64(b[0]-a[0]) / 2, m, ok
	}

	var found []target
	for y := 0; y < h; y += 2 {
		var runs [5]int
		x := 0
		state := false
		run := 0
		for x <= w {
			d := x < w && dark[y*w+x]
			if d == state && x < w {
				run++
				x++
				continue
			}
			copy(runs[:], runs[1:])
			runs[4] = run
			if state {
				if _, ok := ratio(runs); ok {
					cx := x - runs[4] - runs[3] - runs[2]/2 - 1
					if off, mv, ok := cross(cx, y, 0, 1); ok {
						cy := float64(y) + off
						if off2, mh, ok := cross(cx, int(cy), 1, 0); ok && mv < 2*mh && mh < 2*mv {
							found = merge(found, target{geom.Point{X: float64(cx) + off2 + 0.5, Y: cy + 0.5}, (mh + mv) / 2, 1})
						}
					}
				}
			}
			state = d
			run = 1
			x++
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].hits > found[j].hits })
	if len(found) > 9 {
		found = found[:9]
	}
	return found
}

func ratio(r [5]int) (module float64, ok bool) {
	total := 0
	for _, n := range r {
		if n == 0 {
			return 0, false
		}
		total += n
	}
	m := float64(total) / 7
	if m < 1.5 {
		return 0, false
	}
	for i, n := range r {
		want := m
		if i == 2 {
			want = 3 * m
		}
		if math.Abs(float64(n)-want) > 0.6*m+0.8 {
			return 0, false
		}
	}
	return m, true
}

func merge(list []target, t target) []target {
	for i := range list {
		o := &list[i]
		if math.Hypot(o.X-t.X, o.Y-t.Y) < 3*o.module {
			n := float64(o.hits)
			o.X, o.Y = (o.X*n+t.X)/(n+1), (o.Y*n+t.Y)/(n+1)
			o.module = (o.module*n + t.module) / (n + 1)
			o.hits++
			return list
		}
	}
	return append(list, t)
}

var errNoPage = errors.New("no form was found: all four corner squares have to be in the picture, in focus and not covered")

// locate finds the page and reads its code strip. The strip carries a check, so
// it also settles which way up the page is and which markers belong to it.
func locate(g *grey, dark []bool, papers []*sheet.Page) (geom.Homography, sheet.Code, *sheet.Page, error) {
	ts := findTargets(dark, g.w, g.h)
	if len(ts) < 4 {
		return geom.Homography{}, sheet.Code{}, nil, errNoPage
	}
	unread := false
	for a := 0; a < len(ts); a++ {
		for b := a + 1; b < len(ts); b++ {
			for c := b + 1; c < len(ts); c++ {
				for d := c + 1; d < len(ts); d++ {
					quad, ok := clockwise([4]target{ts[a], ts[b], ts[c], ts[d]})
					if !ok {
						continue
					}
					unread = true
					for _, paper := range papers {
						for turn := range 4 {
							var from, to [4]geom.Point
							for i := range 4 {
								from[i].X, from[i].Y = paper.Finders[i].Centre()
								to[i] = quad[(i+turn)%4].Point
							}
							h, err := geom.FromCorners(from, to)
							if err != nil {
								continue
							}
							if code, err := readStrip(g, h, paper); err == nil {
								return h, code, paper, nil
							}
						}
					}
				}
			}
		}
	}
	if unread {
		return geom.Homography{}, sheet.Code{}, nil, errors.New("a page was found but the strip of squares along its top could not be read: try again closer, in better light")
	}
	return geom.Homography{}, sheet.Code{}, nil, errNoPage
}

// clockwise orders four markers around their middle, and turns down sets that
// could not be the corners of one page.
func clockwise(q [4]target) ([4]target, bool) {
	var cx, cy, lo, hi float64
	lo = math.Inf(1)
	for _, t := range q {
		cx += t.X / 4
		cy += t.Y / 4
		lo, hi = min(lo, t.module), max(hi, t.module)
	}
	if hi > 3*lo {
		return q, false
	}
	s := q[:]
	sort.Slice(s, func(i, j int) bool {
		return math.Atan2(s[i].Y-cy, s[i].X-cx) < math.Atan2(s[j].Y-cy, s[j].X-cx)
	})
	for i := range 4 {
		a, b, c := q[i], q[(i+1)%4], q[(i+2)%4]
		if (b.X-a.X)*(c.Y-b.Y)-(b.Y-a.Y)*(c.X-b.X) <= 0 {
			return q, false // not convex
		}
		if math.Hypot(b.X-a.X, b.Y-a.Y) < 25*lo {
			return q, false
		}
	}
	return q, true
}

func readStrip(g *grey, h geom.Homography, p *sheet.Page) (sheet.Code, error) {
	// The page may be curled along its top edge, so try a few heights.
	for _, dy := range []float64{0, -2.5, 2.5, -5, 5, -8, 8} {
		var v [sheet.CodeBits]float64
		lo, hi := 255.0, 0.0
		for i, r := range p.Bits {
			x, y := r.Centre()
			for _, o := range []float64{-1.2, 0, 1.2} {
				v[i] += g.at(h.Apply(geom.Point{X: x + o, Y: y + dy})) / 3
			}
			lo, hi = min(lo, v[i]), max(hi, v[i])
		}
		if hi-lo < 40 {
			continue
		}
		var bits [sheet.CodeBits]bool
		for i := range v {
			// Compare with nearby cells, so a shadow half way along is harmless.
			nlo, nhi := 255.0, 0.0
			for j := max(0, i-14); j < min(len(v), i+15); j++ {
				nlo, nhi = min(nlo, v[j]), max(nhi, v[j])
			}
			if nhi-nlo < (hi-lo)/3 {
				nlo, nhi = lo, hi
			}
			bits[i] = v[i] < (nlo+nhi)/2
		}
		if c, err := sheet.Decode(bits); err == nil {
			return c, nil
		}
	}
	return sheet.Code{}, errors.New("unreadable")
}

// warp is the map from page to picture. The camera accounts for most of it, and
// the squares down each side account for paper that does not lie flat.
type warp struct {
	h      geom.Homography
	ys     []float64
	shift  [2][]geom.Point
	xl, xr float64
}

func (w *warp) at(p geom.Point) geom.Point {
	q := w.h.Apply(p)
	i := 0
	for i < len(w.ys)-2 && w.ys[i+1] < p.Y {
		i++
	}
	t := min(max((p.Y-w.ys[i])/(w.ys[i+1]-w.ys[i]), 0), 1)
	s := (p.X - w.xl) / (w.xr - w.xl)
	mix := func(a, b, t float64) float64 { return a + (b-a)*t }
	l0, l1, r0, r1 := w.shift[0][i], w.shift[0][i+1], w.shift[1][i], w.shift[1][i+1]
	q.X += mix(mix(l0.X, l1.X, t), mix(r0.X, r1.X, t), s)
	q.Y += mix(mix(l0.Y, l1.Y, t), mix(r0.Y, r1.Y, t), s)
	return q
}

func newWarp(h geom.Homography, dark []bool, g *grey, p *sheet.Page) *warp {
	w := &warp{h: h}
	w.xl, _ = p.Finders[0].Centre()
	w.xr, _ = p.Finders[1].Centre()
	_, top := p.Finders[0].Centre()
	_, bottom := p.Finders[3].Centre()
	w.ys = append(w.ys, top)
	for _, t := range p.Ticks[0] {
		_, y := t.Centre()
		w.ys = append(w.ys, y)
	}
	w.ys = append(w.ys, bottom)
	for side := range 2 {
		s := make([]geom.Point, len(w.ys))
		known := make([]bool, len(w.ys))
		known[0], known[len(known)-1] = true, true
		for i, t := range p.Ticks[side] {
			x, y := t.Centre()
			want := h.Apply(geom.Point{X: x, Y: y})
			edge := h.Apply(geom.Point{X: x + t.W, Y: y})
			size := math.Hypot(edge.X-want.X, edge.Y-want.Y)
			if got, ok := blob(dark, g.w, g.h, want, size); ok {
				s[i+1] = geom.Point{X: got.X - want.X, Y: got.Y - want.Y}
				known[i+1] = true
			}
		}
		// A square under a thumb takes its neighbours' word for it.
		for i := range s {
			if known[i] {
				continue
			}
			a, b := i, i
			for !known[a] {
				a--
			}
			for !known[b] {
				b++
			}
			t := float64(i-a) / float64(b-a)
			s[i] = geom.Point{X: s[a].X + (s[b].X-s[a].X)*t, Y: s[a].Y + (s[b].Y-s[a].Y)*t}
		}
		w.shift[side] = s
	}
	return w
}

// blob finds the solid square nearest to a point and returns its middle.
func blob(dark []bool, w, h int, near geom.Point, size float64) (geom.Point, bool) {
	reach := int(2.2 * size)
	x0, y0 := int(near.X), int(near.Y)
	seen := map[int]bool{}
	var best geom.Point
	bestD := math.Inf(1)
	for y := y0 - reach; y <= y0+reach; y++ {
		for x := x0 - reach; x <= x0+reach; x++ {
			if x < 0 || y < 0 || x >= w || y >= h || !dark[y*w+x] || seen[y*w+x] {
				continue
			}
			stack := []int{y*w + x}
			seen[y*w+x] = true
			n, sx, sy := 0, 0, 0
			for len(stack) > 0 && n < int(6*size*size) {
				k := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				cx, cy := k%w, k/w
				n, sx, sy = n+1, sx+cx, sy+cy
				for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					nx, ny := cx+d[0], cy+d[1]
					if nx >= 0 && ny >= 0 && nx < w && ny < h && dark[ny*w+nx] && !seen[ny*w+nx] {
						seen[ny*w+nx] = true
						stack = append(stack, ny*w+nx)
					}
				}
			}
			if f := float64(n) / (size * size); f < 0.45 || f > 1.9 {
				continue
			}
			c := geom.Point{X: float64(sx)/float64(n) + 0.5, Y: float64(sy)/float64(n) + 0.5}
			if d := math.Hypot(c.X-near.X, c.Y-near.Y); d < bestD {
				best, bestD = c, d
			}
		}
	}
	return best, bestD <= float64(reach)
}
