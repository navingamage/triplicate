// Package scan reads a filled-in form from a photograph.
package scan

import (
	"image"
	"image/color"

	"github.com/navingamage/triplicate/internal/geom"
)

// grey is a brightness image, 0 black to 255 white.
type grey struct {
	w, h int
	p    []uint8
}

// longest is the size photographs are reduced to. A letter page filling most of
// the frame then has about three pixels to the point, which is enough to tell a
// tick from a speck and small enough to be quick.
const longest = 2600

func toGrey(img image.Image) *grey {
	b := img.Bounds()
	src := &grey{w: b.Dx(), h: b.Dy()}
	src.p = make([]uint8, src.w*src.h)
	switch m := img.(type) {
	case *image.YCbCr:
		for y := range src.h {
			copy(src.p[y*src.w:(y+1)*src.w], m.Y[(y)*m.YStride:])
		}
	case *image.Gray:
		for y := range src.h {
			copy(src.p[y*src.w:(y+1)*src.w], m.Pix[y*m.Stride:])
		}
	default:
		for y := range src.h {
			for x := range src.w {
				src.p[y*src.w+x] = color.GrayModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.Gray).Y
			}
		}
	}
	return src.shrink(longest)
}

func (g *grey) shrink(limit int) *grey {
	big := max(g.w, g.h)
	if big <= limit {
		return g
	}
	k := float64(limit) / float64(big)
	out := &grey{w: int(float64(g.w) * k), h: int(float64(g.h) * k)}
	out.p = make([]uint8, out.w*out.h)
	for y := range out.h {
		y0, y1 := y*g.h/out.h, max((y+1)*g.h/out.h, y*g.h/out.h+1)
		for x := range out.w {
			x0, x1 := x*g.w/out.w, max((x+1)*g.w/out.w, x*g.w/out.w+1)
			sum := 0
			for j := y0; j < y1; j++ {
				for i := x0; i < x1; i++ {
					sum += int(g.p[j*g.w+i])
				}
			}
			out.p[y*out.w+x] = uint8(sum / ((y1 - y0) * (x1 - x0)))
		}
	}
	return out
}

// at samples between pixels. Outside the picture counts as white.
func (g *grey) at(p geom.Point) float64 {
	x, y := p.X-0.5, p.Y-0.5
	xi, yi := int(x), int(y)
	if x < 0 || y < 0 || xi+1 >= g.w || yi+1 >= g.h {
		return 255
	}
	fx, fy := x-float64(xi), y-float64(yi)
	row := g.p[yi*g.w+xi:]
	below := g.p[(yi+1)*g.w+xi:]
	top := float64(row[0])*(1-fx) + float64(row[1])*fx
	bottom := float64(below[0])*(1-fx) + float64(below[1])*fx
	return top*(1-fy) + bottom*fy
}

// threshold marks pixels that are darker than their surroundings, so a shadow
// across the page does not read as ink.
func (g *grey) threshold() []bool {
	sum := make([]int, (g.w+1)*(g.h+1))
	for y := range g.h {
		row := 0
		for x := range g.w {
			row += int(g.p[y*g.w+x])
			sum[(y+1)*(g.w+1)+x+1] = sum[y*(g.w+1)+x+1] + row
		}
	}
	r := max(g.w, g.h) / 24
	dark := make([]bool, len(g.p))
	for y := range g.h {
		y0, y1 := max(0, y-r), min(g.h, y+r+1)
		for x := range g.w {
			x0, x1 := max(0, x-r), min(g.w, x+r+1)
			total := sum[y1*(g.w+1)+x1] - sum[y0*(g.w+1)+x1] - sum[y1*(g.w+1)+x0] + sum[y0*(g.w+1)+x0]
			dark[y*g.w+x] = int(g.p[y*g.w+x])*(y1-y0)*(x1-x0)*100 < total*80
		}
	}
	return dark
}
