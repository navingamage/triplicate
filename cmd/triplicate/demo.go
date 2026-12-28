package main

import (
	"fmt"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"

	"github.com/navingamage/triplicate/internal/sheet"
	"github.com/navingamage/triplicate/internal/simulate"
)

const demoSchema = `CREATE TABLE intake (
  id             INTEGER PRIMARY KEY,
  full_name      TEXT NOT NULL,
  phone          VARCHAR(20),
  date_of_birth  DATE,
  adults         SMALLINT CHECK (adults BETWEEN 1 AND 9),
  children       SMALLINT CHECK (children BETWEEN 0 AND 9),
  bed            TEXT NOT NULL CHECK (bed IN ('Single', 'Family', 'Mother and baby', 'None needed')),
  has_medication BOOLEAN NOT NULL,
  notes          TEXT,
  arrived        TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);
`

type visitor struct {
	answers map[string]string
	extra   func(*simulate.Paper)
	pen     simulate.Pen
	camera  simulate.Camera
}

var visitors = []visitor{
	{
		answers: map[string]string{"full_name": "Rosa Marsh", "phone": "202 555 0143", "date_of_birth": "1988-06-14", "adults": "1", "children": "2",
			"bed": "Family", "has_medication": "false"},
		pen:    simulate.Ink,
		camera: simulate.Camera{W: 1900, H: 2500, Turn: 3, Tilt: 0.1, Zoom: 0.86, Curl: 5, Shadow: 0.35, Noise: 5, Blur: 1},
	},
	{
		answers: map[string]string{"full_name": "Suharti", "date_of_birth": "1951-02-03", "adults": "2", "has_medication": "true",
			"notes": "Insulin twice a day, needs a fridge"},
		// Marked the wrong bed, blacked it out, and marked another.
		extra:  func(p *simulate.Paper) { p.Blot("bed", 0, simulate.Ink); p.Cross("bed", 3, simulate.Ink) },
		pen:    simulate.Pen{Width: 0.6, Shade: 110},
		camera: simulate.Camera{W: 1900, H: 2500, Turn: 181, Tilt: 0.05, Zoom: 0.9, Shadow: 0.5, Noise: 7, Blur: 1},
	},
	{
		answers: map[string]string{"full_name": "Lucas van der Meer", "date_of_birth": "2001-11-30", "adults": "1", "children": "0", "has_medication": "false"},
		// Two beds marked, so nobody can say which was meant.
		extra:  func(p *simulate.Paper) { p.Cross("bed", 0, simulate.Ink); p.Cross("bed", 1, simulate.Ink) },
		pen:    simulate.Ink,
		camera: simulate.Camera{W: 2500, H: 1900, Turn: 94, Tilt: 0.12, Zoom: 0.85, Curl: 7, Noise: 6, Blur: 1},
	},
}

func demo(args []string, out, errw io.Writer) (int, error) {
	dir := "triplicate-demo"
	if len(args) > 0 {
		dir = args[0]
	}
	if _, err := os.Stat(dir); err == nil {
		return 0, fmt.Errorf("%s is already there: remove it or name another folder", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	sql, form := filepath.Join(dir, "schema.sql"), filepath.Join(dir, "intake.form.json")
	if err := os.WriteFile(sql, []byte(demoSchema), 0o644); err != nil {
		return 0, err
	}
	step := func(name string, f func([]string, io.Writer, io.Writer) (int, error), args ...string) error {
		fmt.Fprintf(out, "\n$ triplicate %s", name)
		for _, a := range args {
			fmt.Fprint(out, " ", a)
		}
		fmt.Fprintln(out)
		_, err := f(args, out, errw)
		return err
	}
	if err := step("form", makeForm, sql, "-o", form); err != nil {
		return 0, err
	}
	if err := step("print", printForm, form, "--copies", "3"); err != nil {
		return 0, err
	}
	fmt.Fprint(out, "\n  (the power goes out, three people arrive, and somebody takes pictures of the paper)\n")
	photos, err := shoot(dir, form)
	if err != nil {
		return 0, err
	}
	if err := step("read", readPhotos, append([]string{form}, photos...)...); err != nil {
		return 0, err
	}
	fmt.Fprintf(out, "\nThe folder %s holds the form, the PDF and the pictures. Carry on from here:\n\n  triplicate review %s\n  triplicate export %s\n", dir, form, form)
	return 0, nil
}

func shoot(dir, form string) ([]string, error) {
	s, err := sheet.Load(form)
	if err != nil {
		return nil, err
	}
	var names []string
	for i, v := range visitors {
		p, err := simulate.Print(s, 1, i+1, uint64(i))
		if err != nil {
			return nil, err
		}
		for c, a := range v.answers {
			p.Answer(c, a, v.pen)
		}
		if v.extra != nil {
			v.extra(p)
		}
		name := filepath.Join(dir, fmt.Sprintf("photo-%d.jpg", i+1))
		f, err := os.Create(name)
		if err != nil {
			return nil, err
		}
		err = jpeg.Encode(f, p.Shoot(v.camera, uint64(i)), &jpeg.Options{Quality: 80})
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, nil
}
