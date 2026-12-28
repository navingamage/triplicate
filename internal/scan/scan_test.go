package scan

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"

	"github.com/navingamage/triplicate/internal/schema"
	"github.com/navingamage/triplicate/internal/sheet"
	"github.com/navingamage/triplicate/internal/simulate"
)

func intake(t testing.TB, paper string) *sheet.Spec {
	t.Helper()
	ts, err := schema.Parse(`CREATE TABLE intake (id serial PRIMARY KEY, full_name text NOT NULL, phone varchar(20), dob date,
 age int CHECK (age <= 120), bed text NOT NULL CHECK (bed IN ('Single','Family','Mother and baby','None needed')),
 has_children boolean NOT NULL, children_count smallint, temperature numeric(3,1), medical_notes text);`)
	if err != nil {
		t.Fatal(err)
	}
	return sheet.FromTable(ts[0], paper)
}

// clinic has the kinds of question that intake does not.
func clinic(t testing.TB) *sheet.Spec {
	t.Helper()
	ts, err := schema.Parse(`CREATE TABLE visit (seen_at timestamp with time zone NOT NULL, wakes time, change int CHECK (change BETWEEN -20 AND 20), ward text CHECK (ward IN ('1','2','3')));`)
	if err != nil {
		t.Fatal(err)
	}
	s := sheet.FromTable(ts[0], "letter")
	s.Fields[3].Labels = map[string]string{"1": "North", "2": "South", "3": "The long ward at the back"}
	return s
}

func TestClinic(t *testing.T) {
	s := clinic(t)
	for _, c := range []struct {
		seen, wakes, change string
		extra               func(*simulate.Paper)
		want                map[string]string
		unsure              string
	}{
		{"2026-12-28 09:05", "23:59", "-7", nil, map[string]string{"seen_at": "2026-12-28 09:05", "wakes": "23:59", "change": "-7"}, ""},
		{"2026-12-28 24:00", "", "7", nil, map[string]string{"wakes": "", "change": "7"}, "seen_at"},
		{"2026-12-28     ", "07:00", "0", nil, map[string]string{"wakes": "07:00", "change": "0"}, "seen_at"},
		{"2026-01-02 00:00", "", "", func(p *simulate.Paper) { p.Cross("change", 20, simulate.Ink) }, map[string]string{"seen_at": "2026-01-02 00:00"}, "change"},
		{"2026-01-02 00:00", "", "5", func(p *simulate.Paper) { p.Blot("change", 20, simulate.Ink) }, nil, "change"},
	} {
		p, err := simulate.Print(s, 1, 1, 3)
		if err != nil {
			t.Fatal(err)
		}
		p.Answer("seen_at", c.seen, simulate.Ink)
		p.Answer("wakes", c.wakes, simulate.Ink)
		p.Answer("change", c.change, simulate.Ink)
		p.Cross("ward", 2, simulate.Ink)
		if c.extra != nil {
			c.extra(p)
		}
		r, err := Page(p.Shoot(simulate.Camera{W: 1700, H: 2250, Zoom: 0.9, Turn: 2, Noise: 4, Blur: 1}, 1), s)
		if err != nil {
			t.Fatal(err)
		}
		got := answers(r)
		for k, v := range c.want {
			if got[k].Value != v || got[k].State == Unsure {
				t.Errorf("%v: %s = %q (%s %s)", c, k, got[k].Value, got[k].State, got[k].Why)
			}
		}
		if got["ward"].Value != "3" {
			t.Errorf("ward = %q, and a coded option should give its code", got["ward"].Value)
		}
		if c.unsure != "" && got[c.unsure].State != Unsure {
			t.Errorf("%v: %s = %q (%s)", c, c.unsure, got[c.unsure].Value, got[c.unsure].State)
		}
	}
}

var filled = map[string]string{
	"full_name": "Rosa Marsh", "dob": "1988-06-14", "age": "36", "bed": "Mother and baby",
	"has_children": "true", "children_count": "2", "temperature": "37.4",
}

func jpg(t testing.TB, img image.Image, quality int) image.Image {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	out, err := jpeg.Decode(&b)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func answers(r *Result) map[string]Answer {
	out := map[string]Answer{}
	for _, a := range r.Answers {
		out[a.Column] = a
	}
	return out
}

func TestPhotographs(t *testing.T) {
	base := simulate.Camera{W: 1800, H: 2400, Zoom: 0.93, Noise: 3, Blur: 1}
	with := func(f func(*simulate.Camera)) simulate.Camera { c := base; f(&c); return c }
	for name, c := range map[string]simulate.Camera{
		"straight":    base,
		"upside down": with(func(c *simulate.Camera) { c.Turn = 180 }),
		"sideways":    with(func(c *simulate.Camera) { c.Turn = 90; c.W, c.H = 2400, 1800 }),
		"crooked":     with(func(c *simulate.Camera) { c.Turn = -13; c.Zoom = 0.78 }),
		"tilted":      with(func(c *simulate.Camera) { c.Tilt = 0.22; c.Turn = 4 }),
		"curled":      with(func(c *simulate.Camera) { c.Curl = 9 }),
		"in shadow":   with(func(c *simulate.Camera) { c.Shadow = 0.55 }),
		"noisy":       with(func(c *simulate.Camera) { c.Noise = 14; c.Blur = 2 }),
		"from afar":   with(func(c *simulate.Camera) { c.Zoom = 0.66 }),
		"all at once": with(func(c *simulate.Camera) {
			c.Turn = 187
			c.Tilt = 0.14
			c.Curl = 6
			c.Shadow = 0.4
			c.Noise = 8
			c.Zoom = 0.85
		}),
	} {
		for _, paper := range []string{"letter", "a4"} {
			if testing.Short() && name != "all at once" {
				continue
			}
			t.Run(name+" "+paper, func(t *testing.T) {
				t.Parallel()
				s := intake(t, paper)
				p, err := simulate.Print(s, 1, 4711, 1)
				if err != nil {
					t.Fatal(err)
				}
				for k, v := range filled {
					p.Answer(k, v, simulate.Ink)
				}
				r, err := Page(jpg(t, p.Shoot(c, 5), 70), s)
				if err != nil {
					t.Fatal(err)
				}
				if r.Code.Sheet != 4711 || r.Code.Page != 1 {
					t.Errorf("code = %+v", r.Code)
				}
				for k, a := range answers(r) {
					want, state := filled[k], Read
					switch {
					case k == "full_name":
						want, state = "", Written
					case want == "":
						state = Blank
					}
					if a.Value != want || a.State != state {
						t.Errorf("%s = %q %s (%s), want %q %s", k, a.Value, a.State, a.Why, want, state)
					}
				}
			})
		}
	}
}

func TestDifficultMarks(t *testing.T) {
	pencil := simulate.Pen{Width: 0.55, Shade: 125}
	for name, c := range map[string]struct {
		mark  func(*simulate.Paper)
		value string
		state State
	}{
		"tick":            {func(p *simulate.Paper) { p.Tick("bed", 1, simulate.Ink) }, "Family", Read},
		"pencil":          {func(p *simulate.Paper) { p.Cross("bed", 0, pencil) }, "Single", Read},
		"filled in":       {func(p *simulate.Paper) { p.Blot("bed", 3, simulate.Ink) }, "None needed", Read},
		"corrected":       {func(p *simulate.Paper) { p.Blot("bed", 0, simulate.Ink); p.Cross("bed", 1, simulate.Ink) }, "Family", Read},
		"two marks":       {func(p *simulate.Paper) { p.Cross("bed", 0, simulate.Ink); p.Cross("bed", 1, simulate.Ink) }, "", Unsure},
		"speck":           {func(p *simulate.Paper) { p.Speck("bed", 2, 0.5) }, "", Blank},
		"mark and a blot": {func(p *simulate.Paper) { p.Cross("bed", 0, simulate.Ink); p.Speck("bed", 2, 1.35) }, "Single", Unsure},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := intake(t, "letter")
			p, err := simulate.Print(s, 1, 9, 3)
			if err != nil {
				t.Fatal(err)
			}
			c.mark(p)
			r, err := Page(jpg(t, p.Shoot(simulate.Camera{W: 1800, H: 2400, Zoom: 0.9, Noise: 4, Blur: 1, Turn: 3}, 2), 75), s)
			if err != nil {
				t.Fatal(err)
			}
			if a := answers(r)["bed"]; a.Value != c.value || a.State != c.state {
				t.Errorf("got %q %s (%s), want %q %s", a.Value, a.State, a.Why, c.value, c.state)
			}
		})
	}
}

func TestDigits(t *testing.T) {
	col := func(s string) []digit {
		var out []digit
		for _, c := range s {
			if c == ' ' {
				out = append(out, digit{value: -1})
			} else {
				out = append(out, digit{value: int(c - '0')})
			}
		}
		return out
	}
	top := 120.0
	f := sheet.Placed{Field: sheet.Field{Kind: sheet.Number, Digits: 3, Decimals: 1, Max: &top}}
	for in, want := range map[string]Answer{
		"    ": {State: Blank}, "42  ": {State: Read, Value: "42"}, " 42 ": {State: Read, Value: "42"},
		"0075": {State: Read, Value: "7.5"}, "4 2 ": {State: Unsure, Value: "42"}, "130 ": {State: Unsure, Value: "130"}, "0000": {State: Read, Value: "0.0"},
	} {
		var a Answer
		number(&a, f, col(in), 0)
		if a.State != want.State || a.Value != want.Value {
			t.Errorf("%q = %q %s (%s)", in, a.Value, a.State, a.Why)
		}
	}
	for in, want := range map[string]Answer{
		"14061988": {State: Read, Value: "1988-06-14"}, " 3 31990": {State: Read, Value: "1990-03-03"},
		"30022024": {State: Unsure, Value: "2024-02-30"}, "1406    ": {State: Unsure}, "        ": {State: Blank},
	} {
		var a Answer
		date(&a, col(in))
		if a.State != want.State || a.Value != want.Value {
			t.Errorf("%q = %q %s (%s)", in, a.Value, a.State, a.Why)
		}
	}
}

func TestNotAForm(t *testing.T) {
	s := intake(t, "letter")
	blank := image.NewGray(image.Rect(0, 0, 800, 1000))
	if _, err := Page(blank, s); err == nil {
		t.Error("an empty picture should be an error")
	}
	p, _ := simulate.Print(s, 1, 1, 1)
	cam := simulate.Camera{W: 1500, H: 2000, Zoom: 0.9}
	other := intake(t, "letter")
	other.Fields[0].Label = "Name"
	if _, err := Page(p.Shoot(cam, 1), other); err == nil {
		t.Error("a sheet from another version of the form should be refused")
	}
	cam.Zoom = 1.12 // the corners are out of the frame
	if _, err := Page(p.Shoot(cam, 1), s); err == nil {
		t.Error("a cropped page should be an error")
	}
}
