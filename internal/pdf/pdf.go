// Package pdf writes the forms as PDF, using only the fonts every reader has.
package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"strings"

	"github.com/navingamage/triplicate/internal/sheet"
)

// Write prints copies of a form, numbered from first.
func Write(w io.Writer, s *sheet.Spec, first, copies int) error {
	pages, err := s.Layout()
	if err != nil {
		return err
	}
	if first+copies-1 > sheet.MaxSheet {
		return fmt.Errorf("sheet numbers stop at %d", sheet.MaxSheet)
	}
	d := &doc{}
	catalog, tree := d.reserve(), d.reserve()
	regular := d.object("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	bold := d.object("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	var kids []string
	for n := first; n < first+copies; n++ {
		for _, p := range pages {
			content := d.stream(draw(p, s.Hash(), n))
			id := d.object(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %.2f %.2f] /Contents %d 0 R /Resources << /Font << /F1 %d 0 R /F2 %d 0 R >> >> >>",
				tree, p.W, p.H, content, regular, bold))
			kids = append(kids, fmt.Sprintf("%d 0 R", id))
		}
	}
	d.fill(tree, fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(kids), strings.Join(kids, " ")))
	d.fill(catalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R /ViewerPreferences << /PrintScaling /None >> >>", tree))
	return d.write(w, catalog)
}

func draw(p *sheet.Page, hash uint32, n int) []byte {
	var b bytes.Buffer
	// PDF measures up from the bottom, and the layout measures down.
	rect := func(r sheet.Rect, op string) {
		fmt.Fprintf(&b, "%.2f %.2f %.2f %.2f re %s\n", r.X, p.H-r.Y-r.H, r.W, r.H, op)
	}
	inner := func(r sheet.Rect, d float64) sheet.Rect {
		return sheet.Rect{X: r.X + d, Y: r.Y + d, W: r.W - 2*d, H: r.H - 2*d}
	}
	for _, f := range p.Finders {
		m := f.W / 7
		rect(f, "f")
		b.WriteString("1 g\n")
		rect(inner(f, m), "f")
		b.WriteString("0 g\n")
		rect(inner(f, 2*m), "f")
	}
	for _, side := range p.Ticks {
		for _, t := range side {
			rect(t, "f")
		}
	}
	bits := sheet.Code{Form: hash, Page: p.Number, Sheet: n}.Bits()
	for i, on := range bits {
		if on {
			rect(p.Bits[i], "f")
		}
	}
	b.WriteString("0.7 w\n")
	for _, f := range p.Fields {
		for _, m := range f.Marks {
			if m.Round {
				circle(&b, m.X+m.W/2, p.H-m.Y-m.H/2, m.W/2)
			} else {
				rect(m.Rect, "S")
			}
		}
	}
	b.WriteString("0.4 w 0.45 G\n")
	for _, r := range p.Rules {
		fmt.Fprintf(&b, "%.2f %.2f m %.2f %.2f l S\n", r.X, p.H-r.Y, r.X+r.W, p.H-r.Y-r.H)
	}
	labels := append(p.Labels[:len(p.Labels):len(p.Labels)], Footer(p, n))
	for _, l := range labels {
		font, grey := "F1", "0"
		if l.Bold {
			font = "F2"
		}
		if l.Grey {
			grey = "0.35"
		}
		fmt.Fprintf(&b, "%s g BT /%s %.1f Tf %.2f %.2f Td (%s) Tj ET\n", grey, font, l.Size, l.X, p.H-l.Y, escape(l.Text))
	}
	return b.Bytes()
}

// Footer names the copy and page for people. The strip at the top says the same
// thing for the reader.
func Footer(p *sheet.Page, n int) sheet.Label {
	return sheet.Label{X: 72, Y: p.H - 36, Size: 9, Text: fmt.Sprintf("Sheet %06d   Page %d of %d", n, p.Number, p.Of)}
}

func circle(b *bytes.Buffer, x, y, r float64) {
	const k = 0.5523 // how far a Bezier handle sits to pass for a quarter circle
	fmt.Fprintf(b, "%.2f %.2f m %.2f %.2f %.2f %.2f %.2f %.2f c %.2f %.2f %.2f %.2f %.2f %.2f c %.2f %.2f %.2f %.2f %.2f %.2f c %.2f %.2f %.2f %.2f %.2f %.2f c S\n",
		x+r, y, x+r, y+k*r, x+k*r, y+r, x, y+r, x-k*r, y+r, x-r, y+k*r, x-r, y, x-r, y-k*r, x-k*r, y-r, x, y-r, x+k*r, y-r, x+r, y-k*r, x+r, y)
}

func escape(s string) string {
	var b strings.Builder
	for _, r := range sheet.Printable(s) {
		switch {
		case r == '(' || r == ')' || r == '\\':
			b.WriteByte('\\')
			b.WriteByte(byte(r))
		case r > 126:
			fmt.Fprintf(&b, "\\%03o", r) // Latin-1 and WinAnsi agree from 160 up
		default:
			b.WriteByte(byte(r))
		}
	}
	return b.String()
}

type doc struct{ objects [][]byte }

func (d *doc) reserve() int { d.objects = append(d.objects, nil); return len(d.objects) }

func (d *doc) fill(id int, s string) { d.objects[id-1] = []byte(s) }

func (d *doc) object(s string) int { id := d.reserve(); d.fill(id, s); return id }

func (d *doc) stream(data []byte) int {
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	w.Write(data)
	w.Close()
	return d.object(fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream", z.Len(), z.Bytes()))
}

func (d *doc) write(w io.Writer, root int) error {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	at := make([]int, len(d.objects))
	for i, o := range d.objects {
		at[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(d.objects)+1)
	for _, o := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(d.objects)+1, root, xref)
	_, err := w.Write(b.Bytes())
	return err
}
