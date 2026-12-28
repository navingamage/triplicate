package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/navingamage/triplicate/internal/sheet"
)

func form() *sheet.Spec {
	return &sheet.Spec{Table: "t", Title: "Días (nº 1) \\ test", Paper: "a4", Next: 1, Fields: []sheet.Field{
		{Column: "a", Label: "Name", Kind: sheet.Text, Lines: 2}, {Column: "b", Label: "Age", Kind: sheet.Number, Digits: 3},
		{Column: "c", Label: "Bed", Kind: sheet.Choice, Options: []string{"One", "Two"}},
	}}
}

// A reader finds everything through the table at the end, so every entry has to
// point at the object it names.
func TestStructure(t *testing.T) {
	var b bytes.Buffer
	if err := Write(&b, form(), 7, 3, nil); err != nil {
		t.Fatal(err)
	}
	pdf := b.String()
	start := regexp.MustCompile(`startxref\n(\d+)\n%%EOF\n$`).FindStringSubmatch(pdf)
	if start == nil {
		t.Fatal("no startxref")
	}
	at, _ := strconv.Atoi(start[1])
	entries := regexp.MustCompile(`(\d{10}) 00000 n `).FindAllStringSubmatch(pdf[at:], -1)
	for i, e := range entries {
		off, _ := strconv.Atoi(e[1])
		if want := fmt.Sprintf("%d 0 obj\n", i+1); !strings.HasPrefix(pdf[off:], want) {
			t.Errorf("entry %d points at %q", i+1, pdf[off:off+12])
		}
	}
	if !strings.Contains(pdf, "/Count 3 ") {
		t.Error("three copies of one page should make three pages")
	}
	streams := regexp.MustCompile(`(?s)/Length (\d+) /Filter /FlateDecode >>\nstream\n`).FindAllStringSubmatchIndex(pdf, -1)
	if len(streams) != 3 {
		t.Fatalf("%d streams", len(streams))
	}
	for i, m := range streams {
		n, _ := strconv.Atoi(pdf[m[2]:m[3]])
		z, err := zlib.NewReader(strings.NewReader(pdf[m[1] : m[1]+n]))
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(z)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{fmt.Sprintf("(Sheet %06d   Page 1/1)", 7+i), `(D\355as \(n\272 1\) \\ test)`} {
			if !bytes.Contains(text, []byte(want)) {
				t.Errorf("page %d has no %s", i+1, want)
			}
		}
	}
}

func TestTooManySheets(t *testing.T) {
	if err := Write(io.Discard, form(), sheet.MaxSheet, 2, nil); err == nil {
		t.Error("numbers that do not fit in the strip should be refused")
	}
}

// Any machine that runs this has one of these, or skips.
func systemFont(t *testing.T) []byte {
	for _, name := range []string{"/System/Library/Fonts/Supplemental/Arial Unicode.ttf", "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf", `C:\Windows\Fonts\arial.ttf`} {
		if b, err := os.ReadFile(name); err == nil {
			return b
		}
	}
	t.Skip("no TrueType font to try")
	return nil
}

func TestFont(t *testing.T) {
	raw := systemFont(t)
	s := form()
	s.Fields[0].Label, s.Fields[2].Labels = "Имя и фамилия", map[string]string{"One": "Ελλάδα"}
	if err := Write(io.Discard, s, 1, 1, nil); err == nil || !strings.Contains(err.Error(), "--font") {
		t.Errorf("letters that cannot be drawn: %v", err)
	}
	f, err := ParseFont(raw)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := Write(&b, s, 1, 1, f); err != nil {
		t.Fatal(err)
	}
	if b.Len() > 200_000 {
		t.Errorf("%d bytes: the font was not cut down to what is used", b.Len())
	}
	// What is embedded has to be a font in its own right.
	small, err := ParseFont(append(f.subset(), 0))
	if err == nil || !strings.Contains(err.Error(), "cmap") {
		t.Errorf("the cut down font should lack only its cmap: %v %v", small, err)
	}
	for name, bad := range map[string][]byte{"empty": nil, "cut short": raw[:len(raw)/50], "otf": append([]byte("OTTO"), raw[4:]...)} {
		if _, err := ParseFont(bad); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	s.Fields[0].Label = "الاسم"
	if err := Write(io.Discard, s, 1, 1, f); err == nil || !strings.Contains(err.Error(), "join") {
		t.Errorf("Arabic would print as separate letters: %v", err)
	}
}

func TestPredictors(t *testing.T) {
	want := []byte{10, 20, 30, 12, 25, 31, 90, 7, 200, 1, 2, 3, 250, 9, 60}
	for kind := byte(0); kind <= 4; kind++ {
		var packed []byte
		above := make([]byte, 3)
		for y := range 5 {
			row := want[y*3 : y*3+3]
			packed = append(packed, kind)
			for i, v := range row {
				var left, corner byte
				if i > 0 {
					left, corner = row[i-1], above[i-1]
				}
				packed = append(packed, v-[]byte{0, left, above[i], byte((int(left) + int(above[i])) / 2), paeth(left, above[i], corner)}[kind])
			}
			above = row
		}
		if got := unpredict(packed, 4, 1); !bytes.Equal(got, want) {
			t.Errorf("filter %d gave %v", kind, got)
		}
	}
}
