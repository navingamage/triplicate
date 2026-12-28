package pdf

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"regexp"
	"strconv"
)

// Picture is a page picture inside a PDF, not yet decoded.
type Picture struct {
	filters []string
	w, h    int
	bits    int
	predict int
	data    []byte
}

var (
	imageObject = regexp.MustCompile(`/Subtype\s*/Image\b`)
	maskRef     = regexp.MustCompile(`/S?Mask\s+(\d+)\s+\d+\s+R`)
	objStart    = regexp.MustCompile(`(\d+)\s+\d+\s+obj\b`)
	filterList  = regexp.MustCompile(`/Filter\s*(\[[^\]]*\]|/\w+)`)
	nameToken   = regexp.MustCompile(`/(\w+)`)
	streamStart = regexp.MustCompile(`>>\s*stream\r?\n`)
)

func entry(dict []byte, key string) int {
	m := regexp.MustCompile(`/` + key + `\s+(\d+)`).FindSubmatch(dict)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n
}

// Pictures finds the scanned pages in a PDF made by an office scanner. It is
// not a general reader: it looks for pictures big enough to be a page.
func Pictures(b []byte) ([]Picture, error) {
	if !bytes.HasPrefix(b, []byte("%PDF-")) {
		return nil, errors.New("this is not a PDF")
	}
	masks := map[string]bool{}
	for _, m := range maskRef.FindAllSubmatch(b, -1) {
		masks[string(m[1])] = true
	}
	var out []Picture
	for at := 0; ; {
		o := objStart.FindSubmatchIndex(b[at:])
		if o == nil {
			break
		}
		id, from := string(b[at+o[2]:at+o[3]]), at+o[1]
		at = from
		s := streamStart.FindIndex(b[from:])
		end := bytes.Index(b[from:], []byte("endobj"))
		if s == nil || end >= 0 && end < s[0] {
			continue
		}
		dict, data := b[from:from+s[0]], b[from+s[1]:]
		stop := bytes.Index(data, []byte("endstream"))
		if stop < 0 {
			break
		}
		at = from + s[1] + stop
		if !imageObject.Match(dict) || masks[id] {
			continue
		}
		p := Picture{w: entry(dict, "Width"), h: entry(dict, "Height"), bits: entry(dict, "BitsPerComponent"), predict: entry(dict, "Predictor"), data: data[:stop]}
		if min(p.w, p.h) < 600 {
			continue // a logo, or a stamp
		}
		if m := filterList.FindSubmatch(dict); m != nil {
			for _, n := range nameToken.FindAllSubmatch(m[1], -1) {
				p.filters = append(p.filters, string(n[1]))
			}
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, errors.New("there is no scanned page in this PDF")
	}
	return out, nil
}

// Decode unpacks the picture.
func (p Picture) Decode() (image.Image, error) {
	data := p.data
	for _, f := range p.filters {
		switch f {
		case "DCTDecode":
			return jpeg.Decode(bytes.NewReader(data))
		case "FlateDecode":
			z, err := zlib.NewReader(bytes.NewReader(data))
			if err != nil {
				return nil, err
			}
			// Nothing honest is bigger than this, and a trap would be.
			data, err = io.ReadAll(io.LimitReader(z, 400<<20))
			if err != nil && len(data) == 0 {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("the page is stored as %s, which this cannot read: set the scanner to colour or grey, or to save JPEG", f)
		}
	}
	return p.raw(data)
}

func (p Picture) raw(data []byte) (image.Image, error) {
	extra := 0
	if p.predict >= 10 {
		extra = 1
	}
	if p.h == 0 || p.w == 0 || p.predict == 2 {
		return nil, errors.New("the page is stored in a way this cannot read: set the scanner to save JPEG")
	}
	row := len(data) / p.h
	colours := 1
	if p.bits == 8 {
		colours = (row - extra) / p.w
	}
	want := (p.w*colours*p.bits+7)/8 + extra
	if p.bits != 8 && p.bits != 1 || colours != 1 && colours != 3 && colours != 4 || want > row {
		return nil, errors.New("the page is stored in a way this cannot read: set the scanner to save JPEG")
	}
	if extra == 1 {
		data = unpredict(data, want, max(1, colours*p.bits/8))
		want--
	}
	img := image.NewGray(image.Rect(0, 0, p.w, p.h))
	for y := range p.h {
		line := data[y*want : (y+1)*want]
		for x := range p.w {
			v := uint8(0)
			switch {
			case p.bits == 1:
				if line[x/8]>>(7-x%8)&1 == 1 {
					v = 255
				}
			case colours == 3:
				v = color.GrayModel.Convert(color.RGBA{line[3*x], line[3*x+1], line[3*x+2], 255}).(color.Gray).Y
			case colours == 4:
				c := line[4*x:]
				r, g, b := color.CMYKToRGB(c[0], c[1], c[2], c[3])
				v = color.GrayModel.Convert(color.RGBA{r, g, b, 255}).(color.Gray).Y
			default:
				v = line[x]
			}
			img.Pix[y*img.Stride+x] = v
		}
	}
	return img, nil
}

// unpredict undoes the row filters that PDF borrows from PNG.
func unpredict(data []byte, row, step int) []byte {
	var out []byte
	above := make([]byte, row-1)
	for ; len(data) >= row; data = data[row:] {
		line := bytes.Clone(data[1:row])
		for i := range line {
			var left, corner byte
			if i >= step {
				left, corner = line[i-step], above[i-step]
			}
			switch data[0] {
			case 1:
				line[i] += left
			case 2:
				line[i] += above[i]
			case 3:
				line[i] += byte((int(left) + int(above[i])) / 2)
			case 4:
				line[i] += paeth(left, above[i], corner)
			}
		}
		out = append(out, line...)
		above = line
	}
	return out
}

func paeth(a, b, c byte) byte {
	abs := func(n int) int { return max(n, -n) }
	p := int(a) + int(b) - int(c)
	pa, pb, pc := abs(p-int(a)), abs(p-int(b)), abs(p-int(c))
	switch {
	case pa <= pb && pa <= pc:
		return a
	case pb <= pc:
		return b
	}
	return c
}
