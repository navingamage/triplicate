package main

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/navingamage/triplicate/internal/sheet"
	"github.com/navingamage/triplicate/internal/simulate"
)

func cli(t *testing.T, want int, args ...string) (string, string) {
	t.Helper()
	var out, errw bytes.Buffer
	if code := run(args, &out, &errw); code != want {
		t.Fatalf("triplicate %s: exit %d, want %d\n%s%s", strings.Join(args, " "), code, want, &out, &errw)
	}
	return out.String(), errw.String()
}

// The whole way round: table, paper, photographs, a person, and back to rows.
func TestRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "d")
	out, _ := cli(t, 0, "demo", dir)
	for _, want := range []string{"sheet 000003 page 1", "more than one box is marked", "0 ready, 3 waiting"} {
		if !strings.Contains(out, want) {
			t.Errorf("the demo did not say %q:\n%s", want, out)
		}
	}
	form := filepath.Join(dir, "intake.form.json")
	photo := filepath.Join(dir, "photo-1.jpg")
	if out, _ := cli(t, 1, "read", form, photo); !strings.Contains(out, "already in the batch") {
		t.Errorf("the same photograph twice: %s", out)
	}
	if out, _ := cli(t, 1, "spoil", form, "3"); !strings.Contains(out, "2 waiting, 0 already exported, 1 spoiled") {
		t.Errorf("spoil: %s", out)
	}
	if sql, _ := cli(t, 1, "export", form); sql != "" {
		t.Errorf("sheets nobody checked were exported:\n%s", sql)
	}

	// Review, over HTTP as a browser would.
	r, w := io.Pipe()
	done := make(chan int)
	go func() { done <- run([]string{"review", form}, w, io.Discard); w.Close() }()
	var said strings.Builder
	link := regexp.MustCompile(`http://\S+`)
	buf := make([]byte, 4096)
	for link.FindString(said.String()) == "" {
		n, err := r.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		said.Write(buf[:n])
	}
	go io.Copy(io.Discard, r)
	page := link.FindString(said.String())
	for _, v := range []url.Values{
		{"full_name": {"Rosa Marsh"}, "phone": {"202 555 0143"}, "date_of_birth": {"1988-06-14"}, "adults": {"1"}, "children": {"2"}, "bed": {"Family"}, "has_medication": {"false"}},
		{"full_name": {"Suharti"}, "date_of_birth": {"1951-02-03"}, "adults": {"2"}, "bed": {"None needed"}, "has_medication": {"true"}, "notes": {"Can't manage stairs"}},
	} {
		res, err := http.PostForm(page, v)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("review exited %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("review did not finish")
	}

	sql, _ := cli(t, 0, "export", form)
	if n := strings.Count(sql, "INSERT INTO"); n != 2 {
		t.Fatalf("%d rows:\n%s", n, sql)
	}
	if again, _ := cli(t, 0, "export", form); again != "" {
		t.Error("the rows were exported twice")
	}
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 is not here to load the rows into")
	}
	cmd := exec.Command("sqlite3", ":memory:")
	cmd.Stdin = strings.NewReader(demoSchema + sql + "SELECT full_name, date_of_birth, children, has_medication, notes FROM intake;\n")
	rows, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, rows)
	}
	if want := "Rosa Marsh|1988-06-14|2|0|\nSuharti|1951-02-03||1|Can't manage stairs\n"; string(rows) != want {
		t.Errorf("the database holds:\n%s", rows)
	}
}

func TestTwoPages(t *testing.T) {
	dir := t.TempDir()
	sql, form := filepath.Join(dir, "s.sql"), filepath.Join(dir, "f.json")
	table := "CREATE TABLE x.big (id serial PRIMARY KEY"
	for _, c := range "abcdefghijklmnop" {
		table += ", " + string(c) + "1 numeric(8,2)"
	}
	os.WriteFile(sql, []byte(table+", z boolean);"), 0o600)
	if out, _ := cli(t, 0, "form", sql, "-o", form); !strings.Contains(out, "on 2 pages") {
		t.Fatal(out)
	}
	cli(t, 0, "print", form, "--copies", "2")
	s, err := sheet.Load(form)
	if err != nil {
		t.Fatal(err)
	}
	var photos []string
	for page := 1; page <= 2; page++ {
		p, err := simulate.Print(s, page, 2, 1)
		if err != nil {
			t.Fatal(err)
		}
		p.Answer("a1", "1234.50", simulate.Ink)
		p.Answer("z", "true", simulate.Ink)
		name := filepath.Join(dir, string(rune('0'+page))+".jpg")
		f, _ := os.Create(name)
		jpeg.Encode(f, p.Shoot(simulate.Camera{W: 1800, H: 2400, Zoom: .9, Turn: 2, Noise: 4, Blur: 1}, 1), nil)
		f.Close()
		photos = append(photos, name)
	}
	if out, _ := cli(t, 1, "read", form, photos[1]); !strings.Contains(out, "page 1 has not been photographed") {
		t.Error(out)
	}
	cli(t, 0, "read", form, photos[0])
	if out, _ := cli(t, 0, "export", form); !strings.Contains(out, `INSERT INTO "x"."big" ("a1", "z") VALUES (1234.50, TRUE);`) {
		t.Error(out)
	}
}

func TestMistakes(t *testing.T) {
	dir := t.TempDir()
	sql := filepath.Join(dir, "s.sql")
	os.WriteFile(sql, []byte("CREATE TABLE a (n text); CREATE TABLE b (n text);"), 0o600)
	for _, c := range []struct {
		say  string
		args []string
	}{
		{"unknown command", []string{"frm"}},
		{"choose one with --table: a, b", []string{"form", sql}},
		{"paper", []string{"form", sql, "--table", "a", "--paper", "a5", "-o", filepath.Join(dir, "x")}},
		{"none", []string{"print", filepath.Join(dir, "none")}},
		{"at least one photograph", []string{"read", "x"}},
	} {
		if _, errw := cli(t, 2, c.args...); !strings.Contains(errw, c.say) {
			t.Errorf("%v said %q", c.args, errw)
		}
	}
	form := filepath.Join(dir, "a.json")
	cli(t, 0, "form", sql, "--table", "b", "-o", form)
	if _, errw := cli(t, 2, "form", sql, "--table", "b", "-o", form); !strings.Contains(errw, "already there") {
		t.Error("a form was written over")
	}
	if out, _ := cli(t, 1, "read", form, sql); !strings.Contains(out, "not a JPEG or PNG") {
		t.Error(out)
	}
}

// A flat scan inside a PDF, the way an office scanner sends it.
func scannedPDF(img *image.Gray, filter string) []byte {
	var data bytes.Buffer
	if filter == "DCTDecode" {
		jpeg.Encode(&data, img, &jpeg.Options{Quality: 80})
	} else {
		z := zlib.NewWriter(&data)
		z.Write(img.Pix)
		z.Close()
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "%%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n2 0 obj\n<< /Type /XObject /Subtype /Image /Width 40 /Height 40 /BitsPerComponent 8 /Length 1 >>\nstream\nx\nendstream\nendobj\n"+
		"3 0 obj\n<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8 /Filter [/%s] /Length %d >>\nstream\n",
		img.Rect.Dx(), img.Rect.Dy(), filter, data.Len())
	b.Write(data.Bytes())
	b.WriteString("\nendstream\nendobj\n%%EOF\n")
	return b.Bytes()
}

// Folders, patterns and scanned PDFs, a sample page, and the answers as JSON.
func TestScansAndJSON(t *testing.T) {
	dir := t.TempDir()
	sql, form, in := filepath.Join(dir, "s.sql"), filepath.Join(dir, "f.json"), filepath.Join(dir, "in")
	os.WriteFile(sql, []byte("CREATE TABLE t (id serial, n int CHECK (n >= -9 AND n <= 9), ok boolean, arrived timestamp DEFAULT now());"), 0o600)
	if out, _ := cli(t, 0, "form", sql, "-o", form); !strings.Contains(out, "--ask arrived") {
		t.Errorf("no warning that the time would be wrong:\n%s", out)
	}
	cli(t, 2, "form", sql, "-o", filepath.Join(dir, "g.json"), "--ask", "arived")
	os.Remove(form)
	cli(t, 0, "form", sql, "-o", form, "--ask", "arrived")
	cli(t, 0, "print", form, "--sample")
	s, err := sheet.Load(form)
	if err != nil || s.Next != 1 {
		t.Fatalf("a sample used up a number: %v", err)
	}
	os.Mkdir(in, 0o700)
	os.WriteFile(filepath.Join(in, "notes.txt"), nil, 0o600)
	for n, filter := range []string{"DCTDecode", "DCTDecode", "FlateDecode"} {
		p, err := simulate.Print(s, 1, n, 1)
		if err != nil {
			t.Fatal(err)
		}
		p.Answer("n", "-4", simulate.Ink)
		p.Answer("ok", "false", simulate.Ink)
		p.Answer("arrived", "2026-12-28 21:07", simulate.Ink)
		img := p.Shoot(simulate.Camera{W: 1700, H: 2200, Zoom: 0.98}, 1)
		os.WriteFile(filepath.Join(in, fmt.Sprintf("%d.pdf", n)), scannedPDF(img, filter), 0o600)
	}
	out, _ := cli(t, 1, "read", form, in)
	if !strings.Contains(out, "✗ 0.pdf picture 1  sheet 000000 page 1: this is the sample page") || !strings.Contains(out, "2 ready") {
		t.Error(out)
	}
	if out, _ := cli(t, 1, "read", form, filepath.Join(in, "[12].pdf")); strings.Count(out, "already in the batch") != 2 {
		t.Error(out)
	}
	cli(t, 2, "read", form, filepath.Join(in, "*.jpg"))
	if out, _ := cli(t, 0, "status", form, "--json"); strings.Count(out, `"state": "ready"`) != 2 {
		t.Error(out)
	}
	rows, _ := cli(t, 0, "export", form, "--json")
	var got []map[string]any
	if err := json.Unmarshal([]byte(rows), &got); err != nil || len(got) != 2 || got[0]["n"] != -4.0 || got[0]["ok"] != false || got[0]["arrived"] != "2026-12-28 21:07" {
		t.Errorf("%v %s", err, rows)
	}
}

// SQLite keeps ids and dates as text, and yes or no as a number.
func TestSQLiteTable(t *testing.T) {
	dir := t.TempDir()
	table := "CREATE TABLE visits (id TEXT PRIMARY KEY, site_id TEXT NOT NULL, seen_on TEXT, is_new INTEGER NOT NULL DEFAULT 0, source TEXT);"
	sql, form := filepath.Join(dir, "s.sql"), filepath.Join(dir, "f.json")
	os.WriteFile(sql, []byte(table), 0o600)
	if out, _ := cli(t, 0, "form", sql, "-o", form); !strings.Contains(out, "id gets a new id for every sheet") || !strings.Contains(out, "site_id looks like a reference") {
		t.Error(out)
	}
	s, err := sheet.Load(form)
	if err != nil {
		t.Fatal(err)
	}
	before := s.Hash()
	s.Fields = slices.DeleteFunc(s.Fields, func(f sheet.Field) bool { return f.Column == "site_id" || f.Column == "source" })
	hash := s.Hash()
	s.Fill["site_id"], s.Fill["source"] = "it's north", "sheet {sheet}"
	if s.Hash() != hash || hash == before {
		t.Error("filling in a column should not change which form the paper is")
	}
	if err := s.Save(form); err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 2; n++ {
		p, err := simulate.Print(s, 1, n, 1)
		if err != nil {
			t.Fatal(err)
		}
		p.Answer("seen_on", "2026-12-28", simulate.Ink)
		p.Answer("is_new", "1", simulate.Ink)
		f, _ := os.Create(filepath.Join(dir, fmt.Sprintf("%d.jpg", n)))
		jpeg.Encode(f, p.Shoot(simulate.Camera{W: 1700, H: 2200, Zoom: 0.95}, 1), nil)
		f.Close()
	}
	cli(t, 0, "read", form, filepath.Join(dir, "*.jpg"))
	rows, _ := cli(t, 0, "export", form)
	if again, _ := cli(t, 0, "export", form, "--again"); again != rows {
		t.Errorf("the ids changed the second time:\n%s%s", rows, again)
	}
	if ids := regexp.MustCompile(`'[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}'`).FindAllString(rows, -1); len(ids) != 2 || ids[0] == ids[1] {
		t.Errorf("ids: %v\n%s", ids, rows)
	}
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 is not here to load the rows into")
	}
	cmd := exec.Command("sqlite3", ":memory:")
	cmd.Stdin = strings.NewReader(table + rows + "SELECT site_id, seen_on, is_new + 1, source FROM visits;\n")
	if got, err := cmd.CombinedOutput(); err != nil || string(got) != "it's north|2026-12-28|2|sheet 000001\nit's north|2026-12-28|2|sheet 000002\n" {
		t.Errorf("%v\n%s", err, got)
	}
	os.WriteFile(form, []byte(strings.Replace(mustRead(t, form), "{sheet}", "{shet}", 1)), 0o600)
	if _, errw := cli(t, 2, "status", form); !strings.Contains(errw, "{shet}") {
		t.Error(errw)
	}
}

func mustRead(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
