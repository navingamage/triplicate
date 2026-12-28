// Package sheet decides what a paper form looks like. The same layout is used
// to print the page and to read a photograph of it, so the two cannot drift.
package sheet

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/navingamage/triplicate/internal/schema"
)

// Kind is how a question is answered on paper.
type Kind string

const (
	Choice Kind = "choice" // one box from a list, read by machine
	YesNo  Kind = "yesno"
	Number Kind = "number" // a grid of digits
	Date   Kind = "date"
	Moment Kind = "datetime" // a date and the time of day
	Clock  Kind = "time"
	Text   Kind = "text" // handwriting, cropped for a person to type
)

// Field is one question.
type Field struct {
	Column   string   `json:"column"`
	Label    string   `json:"label"`
	Kind     Kind     `json:"kind"`
	Options  []string `json:"options,omitempty"`
	Digits   int      `json:"digits,omitempty"`   // before the decimal point
	Decimals int      `json:"decimals,omitempty"` // after it
	Signed   bool     `json:"signed,omitempty"`   // adds a box for a minus
	Lines    int      `json:"lines,omitempty"`
	Min      *float64 `json:"min,omitempty"`
	Max      *float64 `json:"max,omitempty"`
	Required bool     `json:"required,omitempty"`

	// Labels are the words to print for options that are codes, such as
	// {"3": "North ward"}.
	Labels map[string]string `json:"labels,omitempty"`
}

// Shown is what the paper says for an option.
func (f Field) Shown(option string) string {
	if l := f.Labels[option]; l != "" {
		return l
	}
	return option
}

// Words are the parts of the form that do not come from the table, for printing
// it in another language. Anything left empty is in English.
type Words struct {
	Yes     string `json:"yes,omitempty"`
	No      string `json:"no,omitempty"`
	Minus   string `json:"minus,omitempty"`
	Date    string `json:"date,omitempty"` // one letter a digit: DDMMYYYY
	Time    string `json:"time,omitempty"` // HHMM
	Boxes   string `json:"boxes,omitempty"`
	Numbers string `json:"numbers,omitempty"`
	Sheet   string `json:"sheet,omitempty"`
	Page    string `json:"page,omitempty"`
}

var english = Words{
	Yes: "Yes", No: "No", Minus: "minus", Date: "DDMMYYYY", Time: "HHMM", Sheet: "Sheet", Page: "Page",
	Boxes:   "Mark boxes with an X. If you mark the wrong box, black it out completely and mark the right one.",
	Numbers: "Write numbers in the squares and fill one circle below each digit. A star means the answer is needed.",
}

// Say returns the words with the gaps filled in.
func (s *Spec) Say() Words {
	if s.Words == nil {
		return english
	}
	w := *s.Words
	for _, p := range []struct {
		to   *string
		from string
	}{{&w.Yes, english.Yes}, {&w.No, english.No}, {&w.Minus, english.Minus}, {&w.Date, english.Date}, {&w.Time, english.Time},
		{&w.Boxes, english.Boxes}, {&w.Numbers, english.Numbers}, {&w.Sheet, english.Sheet}, {&w.Page, english.Page}} {
		if *p.to == "" {
			*p.to = p.from
		}
	}
	return w
}

// Spec is a form. It is saved as JSON beside the PDF, meant to be edited before
// printing and needed again for reading.
type Spec struct {
	Schema  string   `json:"schema,omitempty"`
	Table   string   `json:"table"`
	Title   string   `json:"title"`
	Paper   string   `json:"paper"` // letter or a4
	Next    int      `json:"next_sheet"`
	Fields  []Field  `json:"fields"`
	Skipped []string `json:"skipped,omitempty"` // columns nobody writes by hand
	Words   *Words   `json:"words,omitempty"`

	// Fill is for columns that every row needs and nobody writes by hand. The
	// value may hold {uuid}, {sheet} or {now}.
	Fill map[string]string `json:"fill,omitempty"`
}

// FromTable makes a first draft of a form for a table. Columns the database
// fills in are left out, unless they are named in ask.
func FromTable(t *schema.Table, paper string, ask ...string) *Spec {
	s := &Spec{Schema: t.Schema, Table: t.Name, Title: Humanise(t.Name), Paper: paper, Next: 1}
	for _, c := range t.Columns {
		wanted := slices.ContainsFunc(ask, func(a string) bool { return strings.EqualFold(a, c.Name) })
		if !wanted && (c.Auto || !c.Required && unwritable(c.Type)) {
			s.Skipped = append(s.Skipped, c.Name)
			continue
		}
		if !wanted && c.Key && holdsUUID(c) {
			if s.Fill == nil {
				s.Fill = map[string]string{}
			}
			s.Fill[c.Name] = "{uuid}"
			continue
		}
		s.Fields = append(s.Fields, fromColumn(c))
	}
	return s
}

// holdsUUID reports whether a key is one that programs make up for themselves.
func holdsUUID(c schema.Column) bool {
	if len(c.Options) > 0 {
		return false
	}
	if strings.Contains(c.Type, "uuid") {
		return true
	}
	return (strings.Contains(c.Type, "char") || strings.Contains(c.Type, "text")) && (len(c.Args) == 0 || c.Args[0] >= 36) &&
		idName.MatchString(c.Name)
}

// SQLite has no types for dates or for yes and no, so the name has to say.
var (
	idName    = regexp.MustCompile(`(?i)^(id|uuid|guid)$|_(id|uuid|guid)$|[a-z]I[dD]$`)
	dayName   = regexp.MustCompile(`(?i)^(dob|date|birthday|birthdate)$|^date_|_(date|dob)$|_on$`)
	timeName  = regexp.MustCompile(`(?i)[a-z]_at$|_datetime$|^timestamp$`)
	yesNoName = regexp.MustCompile(`(?i)^(is|has|can|needs|wants)_`)
)

// unwritable types hold things no one could put on paper. One that is required
// stays on the form, where leaving it out would only fail later.
func unwritable(kind string) bool {
	for _, t := range []string{"json", "bytea", "blob", "binary", "uuid", "tsvector", "geometry", "geography"} {
		if strings.Contains(kind, t) {
			return true
		}
	}
	return false
}

func fromColumn(c schema.Column) Field {
	f := Field{Column: c.Name, Label: Humanise(c.Shown), Required: c.Required, Min: c.Min, Max: c.Max, Kind: Text, Lines: 1}
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(c.Type, p) {
				return true
			}
		}
		return false
	}
	arg := func(i, otherwise int) int {
		if i < len(c.Args) {
			return c.Args[i]
		}
		return otherwise
	}
	switch {
	case has("int") && len(c.Options) == 2 && slices.Contains(c.Options, "0") && slices.Contains(c.Options, "1"),
		has("int") && len(c.Options) == 0 && c.Max == nil && yesNoName.MatchString(c.Name):
		// The column holds 1 and 0, and not every database takes TRUE for them.
		f.Kind, f.Options, f.Labels = Choice, []string{"1", "0"}, map[string]string{"1": "Yes", "0": "No"}
	case len(c.Options) > 0:
		f.Kind, f.Options = Choice, c.Options
	case has("text", "char") && arg(0, 99) >= 10 && dayName.MatchString(c.Name):
		f.Kind = Date
	case has("text", "char") && arg(0, 99) >= 16 && timeName.MatchString(c.Name):
		f.Kind = Moment
	case has("bool"), c.Type == "tinyint" && arg(0, 0) == 1:
		f.Kind = YesNo
	case c.Type == "date":
		f.Kind = Date
	case has("timestamp", "datetime"):
		f.Kind = Moment
	case strings.HasPrefix(c.Type, "time"):
		f.Kind = Clock
	case has("numeric", "decimal"):
		f.Kind, f.Decimals = Number, arg(1, 0)
		f.Digits = arg(0, 6) - f.Decimals
	case has("money"):
		f.Kind, f.Digits, f.Decimals = Number, 6, 2
	case has("real", "double", "float"):
		f.Kind, f.Digits, f.Decimals = Number, 4, 2
	case has("int") && !has("interval", "point"):
		f.Kind, f.Digits = Number, 5
		if has("small") {
			f.Digits = 4
		} else if has("tiny") {
			f.Digits = 3
		}
	}
	if f.Kind == Number {
		if f.Max != nil && *f.Max >= 1 {
			f.Digits = len(fmt.Sprint(int64(*f.Max)))
		}
		if f.Min != nil && *f.Min < 0 {
			f.Signed = true
			f.Digits = max(f.Digits, len(fmt.Sprint(int64(-*f.Min))))
		}
		f.Digits = min(max(f.Digits, 1), 9)
		f.Decimals = min(f.Decimals, 3)
		f.Lines = 0
	}
	if f.Kind == Text {
		n := arg(0, 0)
		switch {
		case n > 0 && n <= 60, has("char") && n == 1:
		case has("char", "text", "clob") && longName(c.Name):
			f.Lines = 4
		}
	} else {
		f.Lines = 0
	}
	return f
}

func longName(name string) bool {
	name = strings.ToLower(name)
	for _, w := range []string{"note", "comment", "description", "details", "reason", "history", "summary", "remarks", "complaint", "needs"} {
		if strings.Contains(name, w) {
			return true
		}
	}
	return false
}

// Humanise turns a column name into something to print beside a box.
func Humanise(name string) string {
	var b strings.Builder
	prevLower := false
	for _, r := range name {
		upper := r >= 'A' && r <= 'Z'
		switch {
		case r == '_' || r == '-' || r == '.':
			b.WriteByte(' ')
			prevLower = false
			continue
		case upper && prevLower:
			b.WriteByte(' ')
		}
		b.WriteRune(r)
		prevLower = r >= 'a' && r <= 'z'
	}
	words := strings.Fields(strings.ToLower(b.String()))
	for i, w := range words {
		switch w {
		case "id", "dob", "gp", "uuid", "url", "sms", "nhs", "ohip", "zip":
			words[i] = strings.ToUpper(w)
		case "dt":
			words[i] = "date"
		case "num", "no":
			words[i] = "number"
		case "addr":
			words[i] = "address"
		}
	}
	s := strings.Join(words, " ")
	if s == "" {
		return name
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// Validate catches mistakes made while editing the file by hand.
func (s *Spec) Validate() error {
	if len(s.Fields) == 0 {
		return errors.New("the form has no questions")
	}
	if s.Paper != "letter" && s.Paper != "a4" {
		return fmt.Errorf("paper is %q and should be letter or a4", s.Paper)
	}
	if s.Next < 1 {
		return errors.New("next_sheet should be 1 or more")
	}
	if w := s.Say(); len([]rune(w.Date)) != 8 || len([]rune(w.Time)) != 4 {
		return errors.New("the words for a date need 8 letters, such as DDMMYYYY, and for a time 4, such as HHMM")
	}
	for c, v := range s.Fill {
		if left := strings.NewReplacer("{uuid}", "", "{sheet}", "", "{now}", "").Replace(v); strings.ContainsAny(left, "{}") {
			return fmt.Errorf("fill: %s can hold {uuid}, {sheet} and {now}, and not %q", c, v)
		}
		if slices.ContainsFunc(s.Fields, func(f Field) bool { return strings.EqualFold(f.Column, c) }) {
			return fmt.Errorf("fill: %s is a question on the form as well", c)
		}
	}
	seen := map[string]bool{}
	for _, f := range s.Fields {
		where := fmt.Sprintf("question %q", f.Column)
		if f.Column == "" || seen[f.Column] {
			return fmt.Errorf("%s is missing its column or appears twice", where)
		}
		seen[f.Column] = true
		switch f.Kind {
		case Choice:
			if len(f.Options) < 2 {
				return fmt.Errorf("%s needs at least two options", where)
			}
		case Number:
			if f.Digits < 1 || f.Digits > 12 || f.Decimals < 0 || f.Decimals > 4 {
				return fmt.Errorf("%s should have 1 to 12 digits and up to 4 decimals", where)
			}
		case Text:
			if f.Lines < 1 || f.Lines > 20 {
				return fmt.Errorf("%s should have 1 to 20 lines", where)
			}
		case YesNo, Date, Moment, Clock:
		default:
			return fmt.Errorf("%s has an unknown kind %q", where, f.Kind)
		}
	}
	return nil
}

// Hash identifies a layout. It is printed on every page, so a photograph can be
// matched to the version of the form it was taken of.
func (s *Spec) Hash() uint32 {
	c := *s
	c.Next = 0
	c.Skipped = nil
	c.Fill = nil // changes the rows, and nothing on the paper
	b, err := json.Marshal(c)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)
	return uint32(sum[0])<<16 | uint32(sum[1])<<8 | uint32(sum[2])
}

// Load reads a form and checks it.
func Load(path string) (*Spec, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s Spec
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := s.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &s, nil
}

// Save writes the form for a person to edit.
func (s *Spec) Save(path string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}
