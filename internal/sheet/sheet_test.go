package sheet

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/navingamage/triplicate/internal/schema"
)

const intake = `CREATE TYPE bed AS ENUM ('single','family','none');
CREATE TABLE intake (
 id serial PRIMARY KEY, full_name text NOT NULL, dob date, age int CHECK (age <= 120), bed bed NOT NULL,
 has_children boolean, children_count smallint, temperature numeric(3,1), medical_notes text, phone varchar(20),
 arrived_at timestamptz DEFAULT now());`

func spec(t *testing.T, paper string) *Spec {
	t.Helper()
	ts, err := schema.Parse(intake)
	if err != nil {
		t.Fatal(err)
	}
	return FromTable(ts[0], paper)
}

func TestFromTable(t *testing.T) {
	s := spec(t, "letter")
	want := map[string]Field{
		"full_name": {Label: "Full name", Kind: Text, Lines: 1}, "dob": {Label: "DOB", Kind: Date},
		"age": {Label: "Age", Kind: Number, Digits: 3}, "bed": {Label: "Bed", Kind: Choice},
		"has_children": {Label: "Has children", Kind: YesNo}, "children_count": {Label: "Children count", Kind: Number, Digits: 4},
		"temperature": {Label: "Temperature", Kind: Number, Digits: 2, Decimals: 1}, "medical_notes": {Label: "Medical notes", Kind: Text, Lines: 4},
		"phone": {Label: "Phone", Kind: Text, Lines: 1},
	}
	if len(s.Fields) != len(want) || len(s.Skipped) != 2 {
		t.Fatalf("fields %d, skipped %v", len(s.Fields), s.Skipped)
	}
	for _, f := range s.Fields {
		w := want[f.Column]
		if f.Label != w.Label || f.Kind != w.Kind || f.Digits != w.Digits || f.Decimals != w.Decimals || f.Lines != w.Lines {
			t.Errorf("%s = %+v", f.Column, f)
		}
	}
}

// Nothing a person marks may touch anything else, or fall off the page.
func TestLayoutHasNoOverlaps(t *testing.T) {
	for _, paper := range []string{"letter", "a4"} {
		pages, err := spec(t, paper).Layout()
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, p := range pages {
			var all []Rect
			for _, f := range p.Finders {
				all = append(all, f)
			}
			for _, side := range p.Ticks {
				all = append(all, side...)
			}
			for _, b := range p.Bits {
				b.W -= 0.01
				all = append(all, b)
			}
			for _, f := range p.Fields {
				n++
				for _, m := range f.Marks {
					all = append(all, m.Rect)
				}
				if f.Kind == Text {
					all = append(all, Rect{f.Write.X, f.Write.Y + 3, f.Write.W, f.Write.H - 9})
				}
			}
			for i, a := range all {
				if a.X < 0 || a.Y < 0 || a.X+a.W > p.W || a.Y+a.H > p.H {
					t.Errorf("%s: %+v is off the page", paper, a)
				}
				for _, b := range all[i+1:] {
					if a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H {
						t.Errorf("%s: %+v overlaps %+v", paper, a, b)
					}
				}
			}
		}
		if n != 9 {
			t.Errorf("%s: placed %d of 9 questions", paper, n)
		}
	}
}

func TestCode(t *testing.T) {
	c := Code{Form: 0xabc123, Page: 3, Sheet: 70412}
	bits := c.Bits()
	if got, err := Decode(bits); err != nil || got != c {
		t.Fatalf("got %+v, %v", got, err)
	}
	for i := range bits {
		b := bits
		b[i] = !b[i]
		if _, err := Decode(b); err == nil {
			t.Errorf("a wrong bit at %d went unnoticed", i)
		}
	}
	var white, black [CodeBits]bool
	for i := range black {
		black[i] = true
	}
	if _, err := Decode(white); err == nil {
		t.Error("a blank strip decoded")
	}
	if _, err := Decode(black); err == nil {
		t.Error("a black strip decoded")
	}
}

func TestHashAndSave(t *testing.T) {
	s := spec(t, "a4")
	h := s.Hash()
	path := filepath.Join(t.TempDir(), "f.json")
	s.Next = 40
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	back, err := Load(path)
	if err != nil || back.Hash() != h || back.Next != 40 {
		t.Fatalf("the hash should survive saving and ignore the counter: %v", err)
	}
	back.Fields[0].Lines = 2
	if back.Hash() == h {
		t.Error("a changed layout should change the hash")
	}
	back.Fields[0].Kind = "essay"
	if back.Validate() == nil {
		t.Error("an unknown kind should be refused")
	}
}

func TestLeftOut(t *testing.T) {
	ts, err := schema.Parse(`CREATE TABLE t (a int, extra jsonb, ref uuid NOT NULL, scan bytea, paid money, at timestamptz)`)
	if err != nil {
		t.Fatal(err)
	}
	s := FromTable(ts[0], "letter")
	if got := strings.Join(s.Skipped, " "); got != "extra scan" {
		t.Errorf("left out %q", got)
	}
	if k := s.Fields[2].Kind; k != Number {
		t.Errorf("money is %s", k)
	}
}
