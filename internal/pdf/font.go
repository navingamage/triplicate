package pdf

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// Font is a TrueType font to embed, for labels the built-in one cannot write.
type Font struct {
	tables map[string][]byte
	units  float64
	glyph  map[rune]uint16
	wide   []uint16 // advance widths, by glyph
	loca   []uint32
	used   map[uint16]rune
}

// ParseFont reads a .ttf file.
func ParseFont(b []byte) (f *Font, err error) {
	// The file's own numbers say where things are, and a damaged one lies.
	defer func() {
		if recover() != nil {
			f, err = nil, errors.New("the font file is damaged")
		}
	}()
	b = b[:len(b):len(b)] // so that reading past the end fails
	be := binary.BigEndian
	switch v := be.Uint32(b); {
	case v == 0x4F54544F:
		return nil, errors.New("this is an OpenType font with PostScript outlines, and only TrueType ones (.ttf) can be embedded")
	case v == 0x74746366:
		return nil, errors.New("this is a collection of several fonts (.ttc), and a single .ttf is needed")
	case v != 0x00010000 && v != 0x74727565:
		return nil, errors.New("this is not a TrueType font")
	}
	f = &Font{tables: map[string][]byte{}, glyph: map[rune]uint16{}, used: map[uint16]rune{0: 0}}
	for i := range int(be.Uint16(b[4:])) {
		e := b[12+16*i:]
		off, n := be.Uint32(e[8:]), be.Uint32(e[12:])
		f.tables[string(e[:4])] = b[off : off+n]
	}
	for _, name := range []string{"head", "hhea", "hmtx", "maxp", "cmap", "loca", "glyf"} {
		if f.tables[name] == nil {
			return nil, fmt.Errorf("the font has no %s table", name)
		}
	}
	head := f.tables["head"]
	f.units = float64(be.Uint16(head[18:]))
	count := int(be.Uint16(f.tables["maxp"][4:]))
	metrics := int(be.Uint16(f.tables["hhea"][34:]))
	for g := range count {
		f.wide = append(f.wide, be.Uint16(f.tables["hmtx"][4*min(g, metrics-1):]))
	}
	for g := range count + 1 {
		if be.Uint16(head[50:]) == 0 {
			f.loca = append(f.loca, 2*uint32(be.Uint16(f.tables["loca"][2*g:])))
		} else {
			f.loca = append(f.loca, be.Uint32(f.tables["loca"][4*g:]))
		}
	}
	f.cmap(f.tables["cmap"])
	if len(f.glyph) == 0 {
		return nil, errors.New("the font does not say which characters it has")
	}
	return f, nil
}

func (f *Font) cmap(t []byte) {
	be := binary.BigEndian
	for i := range int(be.Uint16(t[2:])) {
		e := t[4+8*i:]
		platform, sub := be.Uint16(e), t[be.Uint32(e[4:]):]
		if platform != 0 && platform != 3 || platform == 3 && be.Uint16(e[2:]) == 0 {
			continue
		}
		switch be.Uint16(sub) {
		case 4:
			n := int(be.Uint16(sub[6:])) / 2
			ends, starts := sub[14:], sub[16+2*n:]
			deltas, offsets := sub[16+4*n:], sub[16+6*n:]
			for s := range n {
				end, start := int(be.Uint16(ends[2*s:])), int(be.Uint16(starts[2*s:]))
				delta, off := be.Uint16(deltas[2*s:]), int(be.Uint16(offsets[2*s:]))
				for c := start; c <= end && c < 0xFFFF; c++ {
					g := uint16(c) + delta
					if off != 0 {
						if g = be.Uint16(offsets[2*s+off+2*(c-start):]); g != 0 {
							g += delta
						}
					}
					f.add(rune(c), g)
				}
			}
		case 12:
			for k := range int(be.Uint32(sub[12:])) {
				g := sub[16+12*k:]
				first, last := be.Uint32(g), min(be.Uint32(g[4:]), unicode.MaxRune)
				for c := first; c <= last; c++ {
					f.add(rune(c), uint16(be.Uint32(g[8:])+c-first))
				}
			}
		}
	}
}

func (f *Font) add(c rune, g uint16) {
	if g != 0 && int(g) < len(f.wide) {
		f.glyph[c] = g
	}
}

// encode turns text into glyph numbers, and remembers which are needed.
func (f *Font) encode(s string) string {
	var b strings.Builder
	for _, r := range s {
		g := f.glyph[r]
		f.used[g] = r
		fmt.Fprintf(&b, "%04X", g)
	}
	return b.String()
}

// subset keeps only the outlines that were used. Glyphs keep their numbers, so
// nothing else in the font has to change.
func (f *Font) subset() []byte {
	be := binary.BigEndian
	keep := map[uint16]bool{}
	var want func(uint16)
	outline := func(g uint16) []byte { return f.tables["glyf"][f.loca[g]:f.loca[g+1]] }
	want = func(g uint16) {
		if keep[g] || int(g) >= len(f.wide) {
			return
		}
		keep[g] = true
		o := outline(g)
		if len(o) < 10 || int16(be.Uint16(o)) >= 0 {
			return
		}
		// Accented letters are often built out of other glyphs.
		for at := 10; ; {
			flags := be.Uint16(o[at:])
			want(be.Uint16(o[at+2:]))
			at += 6
			if flags&1 != 0 {
				at += 2
			}
			switch {
			case flags&8 != 0:
				at += 2
			case flags&0x40 != 0:
				at += 4
			case flags&0x80 != 0:
				at += 8
			}
			if flags&0x20 == 0 {
				return
			}
		}
	}
	for g := range f.used {
		want(g)
	}
	var glyf []byte
	loca := make([]byte, 0, 4*len(f.loca))
	for g := range f.wide {
		loca = be.AppendUint32(loca, uint32(len(glyf)))
		if keep[uint16(g)] {
			glyf = append(glyf, outline(uint16(g))...)
			for len(glyf)%4 != 0 {
				glyf = append(glyf, 0)
			}
		}
	}
	loca = be.AppendUint32(loca, uint32(len(glyf)))
	head := bytes.Clone(f.tables["head"])
	be.PutUint16(head[50:], 1) // long offsets
	be.PutUint32(head[8:], 0)
	tables := map[string][]byte{"glyf": glyf, "loca": loca, "head": head}
	for _, name := range []string{"hhea", "hmtx", "maxp", "cvt ", "fpgm", "prep"} {
		if t := f.tables[name]; t != nil {
			tables[name] = t
		}
	}
	names := make([]string, 0, len(tables))
	for n := range tables {
		names = append(names, n)
	}
	sort.Strings(names)
	power := 1
	for power*2 <= len(names) {
		power *= 2
	}
	log := 0
	for 1<<(log+1) <= power {
		log++
	}
	out := be.AppendUint32(nil, 0x00010000)
	for _, v := range []int{len(names), power * 16, log, (len(names) - power) * 16} {
		out = be.AppendUint16(out, uint16(v))
	}
	at := 12 + 16*len(names)
	var body []byte
	for _, n := range names {
		t := tables[n]
		padded := append(bytes.Clone(t), make([]byte, (4-len(t)%4)%4)...)
		sum := uint32(0)
		for i := 0; i < len(padded); i += 4 {
			sum += be.Uint32(padded[i:])
		}
		out = append(out, n...)
		out = be.AppendUint32(out, sum)
		out = be.AppendUint32(out, uint32(at+len(body)))
		out = be.AppendUint32(out, uint32(len(t)))
		body = append(body, padded...)
	}
	return append(out, body...)
}

// embed writes the font into a document as object id, once it is known which
// characters were used.
func (f *Font) embed(d *doc, id int) {
	be := binary.BigEndian
	k := 1000 / f.units
	head, hhea := f.tables["head"], f.tables["hhea"]
	short := func(b []byte) int { return int(float64(int16(be.Uint16(b))) * k) }
	file := d.stream(f.subset())
	desc := d.object(fmt.Sprintf("<< /Type /FontDescriptor /FontName /AAAAAA+Labels /Flags 4 /FontBBox [%d %d %d %d] /ItalicAngle 0 /Ascent %d /Descent %d /CapHeight %d /StemV 80 /FontFile2 %d 0 R >>",
		short(head[36:]), short(head[38:]), short(head[40:]), short(head[42:]), short(hhea[4:]), short(hhea[6:]), short(hhea[4:]), file))
	glyphs := make([]int, 0, len(f.used))
	for g := range f.used {
		glyphs = append(glyphs, int(g))
	}
	sort.Ints(glyphs)
	var widths, back strings.Builder
	for _, g := range glyphs {
		fmt.Fprintf(&widths, "%d [%d] ", g, int(float64(f.wide[g])*k))
	}
	// The way back from glyphs to text, so that the page can be searched. Each
	// block may hold at most a hundred.
	for start := 0; start < len(glyphs); start += 100 {
		part := glyphs[start:min(start+100, len(glyphs))]
		fmt.Fprintf(&back, "%d beginbfchar\n", len(part))
		for _, g := range part {
			fmt.Fprintf(&back, "<%04X> <", g)
			for _, u := range utf16(f.used[uint16(g)]) {
				fmt.Fprintf(&back, "%04X", u)
			}
			back.WriteString(">\n")
		}
		back.WriteString("endbfchar\n")
	}
	unicode := d.stream([]byte("/CIDInit /ProcSet findresource begin 12 dict begin begincmap /CMapName /Labels def /CMapType 2 def\n" +
		"1 begincodespacerange <0000> <FFFF> endcodespacerange\n" + back.String() + "endcmap CMapName currentdict /CMap defineresource pop end end"))
	cid := d.object(fmt.Sprintf("<< /Type /Font /Subtype /CIDFontType2 /BaseFont /AAAAAA+Labels /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor %d 0 R /DW 1000 /W [%s] /CIDToGIDMap /Identity >>", desc, widths.String()))
	d.fill(id, fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /AAAAAA+Labels /Encoding /Identity-H /DescendantFonts [%d 0 R] /ToUnicode %d 0 R >>", cid, unicode))
}

func utf16(r rune) []uint16 {
	if r < 0x10000 {
		return []uint16{uint16(r)}
	}
	r -= 0x10000
	return []uint16{uint16(0xD800 + r>>10), uint16(0xDC00 + r&0x3FF)}
}

// joined scripts change the shape or order of letters as they are written, and
// drawing them one at a time would print nonsense.
var joined = []*unicode.RangeTable{unicode.Arabic, unicode.Hebrew, unicode.Syriac, unicode.Thaana, unicode.Nko,
	unicode.Devanagari, unicode.Bengali, unicode.Gurmukhi, unicode.Gujarati, unicode.Oriya, unicode.Tamil, unicode.Telugu,
	unicode.Kannada, unicode.Malayalam, unicode.Sinhala, unicode.Thai, unicode.Lao, unicode.Tibetan, unicode.Myanmar, unicode.Khmer, unicode.Mongolian}

// check makes sure every label can be drawn, before any paper is wasted.
func check(labels []string, f *Font) error {
	var odd []rune
	for _, l := range labels {
		for _, r := range l {
			if unicode.In(r, joined...) {
				return fmt.Errorf("%q is in a script whose letters join or run the other way, which this cannot print yet", l)
			}
			if !builtIn(r) && (f == nil || f.glyph[r] == 0) && !strings.ContainsRune(string(odd), r) {
				odd = append(odd, r)
			}
		}
	}
	if len(odd) == 0 {
		return nil
	}
	if len(odd) > 12 {
		odd = append(odd[:12], '…')
	}
	if f == nil {
		return fmt.Errorf("the built-in font has no %s: give a .ttf file that does with --font", string(odd))
	}
	return fmt.Errorf("that font has no %s", string(odd))
}

// builtIn reports whether the fonts every PDF reader has can draw this.
func builtIn(r rune) bool { return r < 256 }
