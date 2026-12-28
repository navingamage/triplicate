package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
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
	if err := Write(&b, form(), 7, 3); err != nil {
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
		for _, want := range []string{fmt.Sprintf("(Sheet %06d   Page 1 of 1)", 7+i), `(D\355as \(n\272 1\) \\ test)`} {
			if !bytes.Contains(text, []byte(want)) {
				t.Errorf("page %d has no %s", i+1, want)
			}
		}
	}
}

func TestTooManySheets(t *testing.T) {
	if err := Write(io.Discard, form(), sheet.MaxSheet, 2); err == nil {
		t.Error("numbers that do not fit in the strip should be refused")
	}
}
