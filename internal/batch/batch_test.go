package batch

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/navingamage/triplicate/internal/scan"
	"github.com/navingamage/triplicate/internal/sheet"
)

func spec() *sheet.Spec {
	top := 120.0
	return &sheet.Spec{Table: "in take", Title: "Intake", Paper: "letter", Next: 1, Fields: []sheet.Field{
		{Column: "name", Label: "Name", Kind: sheet.Text, Lines: 1, Required: true},
		{Column: "age", Label: "Age", Kind: sheet.Number, Digits: 3, Max: &top},
		{Column: "ok", Label: "OK", Kind: sheet.YesNo},
	}}
}

func page(n int, name, age scan.State) *scan.Result {
	return &scan.Result{Code: sheet.Code{Page: 1, Sheet: n}, Answers: []scan.Answer{
		{Column: "name", State: name}, {Column: "age", Value: "36", State: age, Why: "?"}, {Column: "ok", Value: "true", State: scan.Read},
	}}
}

func TestLifeOfASheet(t *testing.T) {
	dir := t.TempDir()
	b, err := Open(dir, spec())
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Add(page(2, scan.Written, scan.Read), "a.jpg", false); err != nil {
		t.Fatal(err)
	}
	if err := b.Add(page(2, scan.Written, scan.Read), "b.jpg", false); !errors.Is(err, ErrDuplicate) {
		t.Errorf("the same sheet twice: %v", err)
	}
	var out strings.Builder
	if n, waiting, _ := b.Export(&out, Format{}, time.Now()); n != 0 || waiting != 1 || out.Len() != 0 {
		t.Error("a sheet nobody has checked was exported")
	}
	if bad := b.Correct(2, map[string]string{"name": " ", "age": "130", "ok": "maybe"}); len(bad) != 3 || b.Sheets[2].Reviewed {
		t.Errorf("bad answers were accepted: %v", bad)
	}
	if bad := b.Correct(2, map[string]string{"name": "Nora O'Brien\\", "age": "", "ok": "false"}); bad != nil {
		t.Fatal(bad)
	}
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	if b, err = Open(dir, spec()); err != nil {
		t.Fatal(err)
	}
	if n, _, err := b.Export(&out, Format{}, time.Now()); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	want := "BEGIN;\n-- sheet 000002\nINSERT INTO \"in take\" (\"name\", \"ok\") VALUES ('Nora O''Brien\\', FALSE);\nCOMMIT;\n"
	if out.String() != want {
		t.Errorf("got\n%s", out.String())
	}
	if n, _, _ := b.Export(&out, Format{}, time.Now()); n != 0 {
		t.Error("the same sheet was exported twice")
	}
	out.Reset()
	b.Export(&out, Format{Again: true, MySQL: true}, time.Now())
	if !strings.Contains(out.String(), "`in take`") || !strings.Contains(out.String(), `'Nora O''Brien\\'`) {
		t.Errorf("MySQL output:\n%s", out.String())
	}
	out.Reset()
	b.Export(&out, Format{Again: true, CSV: true}, time.Now())
	if out.String() != "sheet,name,age,ok\n000002,Nora O'Brien\\,,false\n" {
		t.Errorf("CSV output:\n%s", out.String())
	}
}

func TestSpoiled(t *testing.T) {
	b, _ := Open(t.TempDir(), spec())
	b.Add(page(3, scan.Written, scan.Read), "a.jpg", false)
	b.Sheets[3].Spoiled = true
	if n, waiting, _ := b.Export(io.Discard, Format{}, time.Now()); n != 0 || waiting != 0 || len(b.Waiting()) != 0 {
		t.Error("a spoiled sheet should neither wait nor be exported")
	}
}

func TestOtherVersion(t *testing.T) {
	dir := t.TempDir()
	b, _ := Open(dir, spec())
	b.Add(page(1, scan.Written, scan.Read), "a.jpg", false)
	b.Save()
	s := spec()
	s.Fields[0].Lines = 3
	if _, err := Open(dir, s); err == nil {
		t.Error("a batch from another version should not open")
	}
}

func TestCheck(t *testing.T) {
	n := sheet.Field{Kind: sheet.Number, Digits: 3, Decimals: 1}
	for v, ok := range map[string]bool{"37.4": true, "37.45": false, "1e3": false, "0x1F": false, "NaN": false, "Inf": false, "-2": true, "1; DROP": false} {
		if err := Check(n, v); (err == nil) != ok {
			t.Errorf("%q: %v", v, err)
		}
	}
}
