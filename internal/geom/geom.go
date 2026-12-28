// Package geom maps between a flat page and a photograph of it.
package geom

import "errors"

// Point is a position on the page or in an image.
type Point struct{ X, Y float64 }

// Homography is a projective map, the one a camera applies to a flat surface.
type Homography [9]float64

// Apply maps a point.
func (h Homography) Apply(p Point) Point {
	w := h[6]*p.X + h[7]*p.Y + h[8]
	return Point{(h[0]*p.X + h[1]*p.Y + h[2]) / w, (h[3]*p.X + h[4]*p.Y + h[5]) / w}
}

// FromCorners finds the map that takes four points to four others.
func FromCorners(from, to [4]Point) (Homography, error) {
	var a [8][9]float64
	for i := range 4 {
		x, y, u, v := from[i].X, from[i].Y, to[i].X, to[i].Y
		a[2*i] = [9]float64{x, y, 1, 0, 0, 0, -u * x, -u * y, u}
		a[2*i+1] = [9]float64{0, 0, 0, x, y, 1, -v * x, -v * y, v}
	}
	for c := range 8 {
		best := c
		for r := c; r < 8; r++ {
			if abs(a[r][c]) > abs(a[best][c]) {
				best = r
			}
		}
		if abs(a[best][c]) < 1e-9 {
			return Homography{}, errors.New("those corners do not make a page")
		}
		a[c], a[best] = a[best], a[c]
		for r := range 8 {
			if r == c {
				continue
			}
			f := a[r][c] / a[c][c]
			for k := c; k < 9; k++ {
				a[r][k] -= f * a[c][k]
			}
		}
	}
	var h Homography
	for i := range 8 {
		h[i] = a[i][8] / a[i][i]
	}
	h[8] = 1
	return h, nil
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
