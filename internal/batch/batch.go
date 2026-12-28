// Package batch collects the sheets read from photographs, keeps track of which
// still need a person, and turns the finished ones into rows.
package batch

import (
	"crypto/rand"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/navingamage/triplicate/internal/scan"
	"github.com/navingamage/triplicate/internal/sheet"
)

// Answer is one question on one sheet, as it stands now.
type Answer struct {
	Value string     `json:"value"`
	State scan.State `json:"state"`
	Why   string     `json:"why,omitempty"`
	Crop  string     `json:"crop,omitempty"`
}

// Sheet is one filled-in copy of the form, and one row.
type Sheet struct {
	Number   int                `json:"number"`
	Photos   map[int]string     `json:"photos"` // by page
	Answers  map[string]*Answer `json:"answers"`
	Reviewed bool               `json:"reviewed"`
	Spoiled  bool               `json:"spoiled,omitempty"` // set aside, never exported
	Exported string             `json:"exported,omitempty"`

	// UUID stands for this row in the columns the form fills in by itself. It
	// is kept, so that exporting again gives the same one.
	UUID string `json:"uuid,omitempty"`
}

// Batch is a folder of sheets.
type Batch struct {
	Dir    string         `json:"-"`
	Form   uint32         `json:"form"`
	Pages  int            `json:"pages"`
	Sheets map[int]*Sheet `json:"sheets"`
	spec   *sheet.Spec
	now    string
}

// Open loads the batch for a form, or starts one.
func Open(dir string, s *sheet.Spec) (*Batch, error) {
	pages, err := s.Layout()
	if err != nil {
		return nil, err
	}
	b := &Batch{Dir: dir, Form: s.Hash(), Pages: len(pages), Sheets: map[int]*Sheet{}, spec: s}
	raw, err := os.ReadFile(filepath.Join(dir, "batch.json"))
	if errors.Is(err, os.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return nil, err
	}
	form := b.Form
	if err := json.Unmarshal(raw, b); err != nil {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}
	if b.Form != form {
		return nil, fmt.Errorf("%s holds sheets from a different version of this form", dir)
	}
	return b, nil
}

// Save writes the batch. It goes to a new file first, so a full disk or a power
// cut cannot destroy what was there.
func (b *Batch) Save() error {
	// These are people's records, so only their keeper gets to read them.
	if err := os.MkdirAll(b.Dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(b.Dir, "batch.json")
	if err := os.WriteFile(path+".new", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// ErrDuplicate means this page of this sheet is already in the batch.
var ErrDuplicate = errors.New("already in the batch")

// Add files one page.
func (b *Batch) Add(r *scan.Result, photo string, replace bool) error {
	s := b.Sheets[r.Code.Sheet]
	if s == nil {
		s = &Sheet{Number: r.Code.Sheet, Photos: map[int]string{}, Answers: map[string]*Answer{}}
	}
	if old, ok := s.Photos[r.Code.Page]; ok && !replace {
		return fmt.Errorf("%w, from %s", ErrDuplicate, old)
	}
	if err := os.MkdirAll(b.Dir, 0o700); err != nil {
		return err
	}
	for _, a := range r.Answers {
		out := &Answer{Value: a.Value, State: a.State, Why: a.Why}
		if a.Crop != nil {
			out.Crop = fmt.Sprintf("%06d-%d-%d.png", r.Code.Sheet, r.Code.Page, b.index(a.Column))
			f, err := os.OpenFile(filepath.Join(b.Dir, out.Crop), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
			if err != nil {
				return err
			}
			if err := errors.Join(png.Encode(f, a.Crop), f.Close()); err != nil {
				return err
			}
		}
		s.Answers[a.Column] = out
	}
	s.Photos[r.Code.Page] = photo
	s.Reviewed = false
	b.Sheets[s.Number] = s
	return nil
}

func (b *Batch) index(column string) int {
	return slices.IndexFunc(b.spec.Fields, func(f sheet.Field) bool { return f.Column == column })
}

// Numbers lists the sheets in order.
func (b *Batch) Numbers() []int {
	var out []int
	for n := range b.Sheets {
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}

// Problems says why a sheet is not ready, or returns nothing if it is.
func (b *Batch) Problems(s *Sheet) []string {
	var out []string
	for p := 1; p <= b.Pages; p++ {
		if _, ok := s.Photos[p]; !ok {
			out = append(out, fmt.Sprintf("page %d has not been photographed", p))
		}
	}
	return append(out, b.doubts(s)...)
}

// doubts are the problems a person can settle by looking at the sheet.
func (b *Batch) doubts(s *Sheet) []string {
	if s.Reviewed {
		return nil
	}
	var out []string
	for _, f := range b.spec.Fields {
		a := s.Answers[f.Column]
		if a == nil {
			continue
		}
		switch {
		case a.State == scan.Unsure:
			out = append(out, f.Label+": "+a.Why)
		case a.State == scan.Written:
			out = append(out, f.Label+": handwriting to type")
		case a.State == scan.Blank && f.Required:
			out = append(out, f.Label+": blank, and an answer is needed")
		}
	}
	return out
}

// Waiting lists the sheets that a person can do something about.
func (b *Batch) Waiting() []int {
	var out []int
	for _, n := range b.Numbers() {
		if s := b.Sheets[n]; !s.Spoiled && len(b.doubts(s)) > 0 {
			out = append(out, n)
		}
	}
	return out
}

// Check tests a value typed by a person against its question.
func Check(f sheet.Field, v string) error {
	if v == "" {
		if f.Required {
			return errors.New("an answer is needed")
		}
		return nil
	}
	switch f.Kind {
	case sheet.Choice:
		if !slices.Contains(f.Options, v) {
			return errors.New("that is not one of the choices")
		}
	case sheet.YesNo:
		if v != "true" && v != "false" {
			return errors.New("choose yes or no")
		}
	case sheet.Date:
		if _, err := time.Parse("2006-01-02", v); err != nil {
			return errors.New("there is no such date")
		}
	case sheet.Moment:
		if _, err := time.Parse("2006-01-02 15:04", v); err != nil {
			return errors.New("there is no such date and time")
		}
	case sheet.Clock:
		if _, err := time.Parse("15:04", v); err != nil {
			return errors.New("there is no such time")
		}
	case sheet.Number:
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || strings.ContainsAny(v, "eExXnNiI_") {
			return errors.New("that is not a number")
		}
		if f.Max != nil && n > *f.Max {
			return fmt.Errorf("the most allowed is %g", *f.Max)
		}
		if f.Min != nil && n < *f.Min {
			return fmt.Errorf("the least allowed is %g", *f.Min)
		}
		if _, part, _ := strings.Cut(v, "."); len(part) > f.Decimals {
			return fmt.Errorf("no more than %d decimal places", f.Decimals)
		}
	}
	return nil
}

// Correct records what a person decided a sheet says. Nothing is kept unless
// every answer is acceptable.
func (b *Batch) Correct(n int, values map[string]string) map[string]error {
	s := b.Sheets[n]
	bad := map[string]error{}
	for _, f := range b.spec.Fields {
		if _, ok := s.Answers[f.Column]; !ok {
			continue
		}
		if err := Check(f, strings.TrimSpace(values[f.Column])); err != nil {
			bad[f.Column] = err
		}
	}
	if len(bad) > 0 {
		return bad
	}
	for c, a := range s.Answers {
		a.Value = strings.TrimSpace(values[c])
		a.Why = ""
		a.State = scan.Read
		if a.Value == "" {
			a.State = scan.Blank
		}
	}
	s.Reviewed = true
	return nil
}

// Format says how rows are written.
type Format struct {
	CSV   bool
	JSON  bool
	MySQL bool
	Again bool // include sheets that were exported before
}

// Export writes every finished sheet and marks it, so that running it twice
// cannot put the same person in the database twice. The caller saves the batch
// once the output is safely written.
func (b *Batch) Export(w io.Writer, f Format, now time.Time) (written, waiting int, err error) {
	var ready []*Sheet
	for _, n := range b.Numbers() {
		s := b.Sheets[n]
		switch {
		case s.Spoiled:
		case len(b.Problems(s)) > 0:
			waiting++
		case s.Exported == "" || f.Again:
			ready = append(ready, s)
		}
	}
	if len(ready) == 0 {
		return 0, waiting, nil
	}
	if len(b.spec.Fill) > 0 {
		for _, s := range ready {
			if s.UUID == "" {
				s.UUID = newUUID()
			}
		}
	}
	b.now = now.UTC().Format("2006-01-02 15:04:05")
	if f.CSV {
		err = b.csv(w, ready)
	} else if f.JSON {
		err = b.json(w, ready)
	} else {
		err = b.sql(w, ready, f.MySQL)
	}
	if err != nil {
		return 0, waiting, err
	}
	for _, s := range ready {
		s.Exported = now.UTC().Format(time.RFC3339)
	}
	return len(ready), waiting, nil
}

func (b *Batch) value(s *Sheet, f sheet.Field) string {
	if a := s.Answers[f.Column]; a != nil {
		return a.Value
	}
	return ""
}

// filled returns the columns that nobody was asked about, in order.
func (b *Batch) filled(s *Sheet) (cols, vals []string) {
	for c := range b.spec.Fill {
		cols = append(cols, c)
	}
	sort.Strings(cols)
	r := strings.NewReplacer("{uuid}", s.UUID, "{sheet}", fmt.Sprintf("%06d", s.Number), "{now}", b.now)
	for _, c := range cols {
		vals = append(vals, r.Replace(b.spec.Fill[c]))
	}
	return cols, vals
}

func newUUID() string {
	var u [16]byte
	rand.Read(u[:])
	u[6], u[8] = u[6]&0x0f|0x40, u[8]&0x3f|0x80 // version 4
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[:4], u[4:6], u[6:8], u[8:10], u[10:])
}

func (b *Batch) csv(w io.Writer, sheets []*Sheet) error {
	c := csv.NewWriter(w)
	head := []string{"sheet"}
	for _, f := range b.spec.Fields {
		head = append(head, f.Column)
	}
	extra, _ := b.filled(sheets[0])
	c.Write(append(head, extra...))
	for _, s := range sheets {
		row := []string{fmt.Sprintf("%06d", s.Number)}
		for _, f := range b.spec.Fields {
			row = append(row, b.value(s, f))
		}
		_, vals := b.filled(s)
		c.Write(append(row, vals...))
	}
	c.Flush()
	return c.Error()
}

// json writes a list of rows, with numbers and yes or no as themselves and
// null for what was left blank.
func (b *Batch) json(w io.Writer, sheets []*Sheet) error {
	rows := make([]map[string]any, 0, len(sheets))
	for _, s := range sheets {
		row := map[string]any{}
		cols, vals := b.filled(s)
		for i, c := range cols {
			row[c] = vals[i]
		}
		for _, f := range b.spec.Fields {
			v := b.value(s, f)
			switch {
			case v == "":
				row[f.Column] = nil
			case f.Kind == sheet.YesNo:
				row[f.Column] = v == "true"
			case f.Kind == sheet.Number:
				// A person may have typed 007 or .5, which JSON does not allow.
				n, err := strconv.ParseFloat(v, 64)
				if err != nil {
					return fmt.Errorf("sheet %06d: %w", s.Number, err)
				}
				row[f.Column] = json.Number(strconv.FormatFloat(n, 'f', -1, 64))
			default:
				row[f.Column] = v
			}
		}
		rows = append(rows, row)
	}
	e := json.NewEncoder(w)
	e.SetIndent("", "  ")
	e.SetEscapeHTML(false)
	return e.Encode(rows)
}

func (b *Batch) sql(w io.Writer, sheets []*Sheet, mysql bool) error {
	name := func(s string) string {
		if mysql {
			return "`" + strings.ReplaceAll(s, "`", "``") + "`"
		}
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	text := func(s string) string {
		s = strings.ReplaceAll(s, "'", "''")
		if mysql {
			s = strings.ReplaceAll(s, `\`, `\\`)
		}
		return "'" + strings.ReplaceAll(s, "\x00", "") + "'"
	}
	table := name(b.spec.Table)
	if b.spec.Schema != "" {
		table = name(b.spec.Schema) + "." + table
	}
	var out strings.Builder
	out.WriteString("BEGIN;\n")
	for _, s := range sheets {
		var cols, vals []string
		for _, f := range b.spec.Fields {
			v := b.value(s, f)
			if v == "" {
				continue // left out, so the column's own default applies
			}
			cols = append(cols, name(f.Column))
			switch f.Kind {
			case sheet.YesNo:
				vals = append(vals, strings.ToUpper(v))
			case sheet.Number:
				vals = append(vals, v)
			default:
				vals = append(vals, text(v))
			}
		}
		if len(cols) == 0 {
			fmt.Fprintf(&out, "-- sheet %06d is blank\n", s.Number)
			continue
		}
		extra, more := b.filled(s)
		for i, c := range extra {
			cols, vals = append(cols, name(c)), append(vals, text(more[i]))
		}
		fmt.Fprintf(&out, "-- sheet %06d\nINSERT INTO %s (%s) VALUES (%s);\n", s.Number, table, strings.Join(cols, ", "), strings.Join(vals, ", "))
	}
	out.WriteString("COMMIT;\n")
	_, err := io.WriteString(w, out.String())
	return err
}
