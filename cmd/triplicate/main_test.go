package main

import (
	"bytes"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
		{"no such file", []string{"print", filepath.Join(dir, "none")}},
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
