package schema

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Column is one column of a table.
type Column struct {
	Name     string
	Shown    string // the name as it was written, for making a label
	Type     string // lower case, without its arguments
	Args     []int  // varchar(40), numeric(8,2)
	Required bool
	Auto     bool     // the database fills this in itself
	Key      bool     // the primary key, when that is one column
	Options  []string // from an enum or a CHECK (x IN (...))
	Min, Max *float64 // from a CHECK on its range
}

// tidy takes out what binary arithmetic adds to a decimal.
func tidy(v float64) float64 { return math.Round(v*1e6) / 1e6 }

// step is the smallest difference the column can hold, so that "less than 10"
// becomes 9 for a whole number and 9.9 for one decimal place.
func (c *Column) step() float64 {
	switch {
	case strings.Contains(c.Type, "int"):
		return 1
	case strings.Contains(c.Type, "numeric"), strings.Contains(c.Type, "decimal"):
		if len(c.Args) < 2 {
			if len(c.Args) == 1 {
				return 1
			}
			return 0
		}
		return math.Pow10(-c.Args[1])
	}
	return 0
}

// Table is one CREATE TABLE.
type Table struct {
	Schema  string // empty when the statement did not give one
	Name    string
	Columns []Column
}

func (t *Table) column(name string) *Column {
	for i := range t.Columns {
		if strings.EqualFold(t.Columns[i].Name, name) {
			return &t.Columns[i]
		}
	}
	return nil
}

// Parse returns every table described in sql. Statements it has no use for are
// passed over.
func Parse(sql string) ([]*Table, error) {
	enums := map[string][]string{}
	var tables []*Table
	find := func(schema, name string) *Table {
		for _, t := range tables {
			if strings.EqualFold(t.Name, name) && strings.EqualFold(t.Schema, schema) {
				return t
			}
		}
		return nil
	}
	for _, st := range statements(lex(sql)) {
		p := &parser{t: st}
		switch {
		case p.accept("create", "type"):
			_, name := p.name()
			if p.accept("as", "enum") {
				enums[strings.ToLower(name)] = strs(p.t[p.i:])
			}
		case p.accept("create"):
			for p.accept("temporary") || p.accept("temp") || p.accept("unlogged") {
			}
			if !p.accept("table") {
				continue
			}
			p.accept("if", "not", "exists")
			t := &Table{}
			t.Schema, t.Name = p.name()
			if !p.accept("(") {
				continue // CREATE TABLE ... AS SELECT
			}
			p.body(t)
			tables = append(tables, t)
		case p.accept("alter", "table"):
			// pg_dump sets identities, defaults and primary keys afterwards.
			p.accept("only")
			t := find(p.name())
			if t == nil {
				continue
			}
			rest := p.t[p.i:]
			for i := range rest {
				if rest[i].is("column") && i+1 < len(rest) {
					if c := t.column(rest[i+1].raw); c != nil && generated(rest[i+2:]) {
						c.Auto = true
					}
				}
			}
			checks(t, rest)
			key(t, rest)
		}
	}
	for _, t := range tables {
		for i := range t.Columns {
			c := &t.Columns[i]
			if o, ok := enums[c.Type]; ok {
				c.Options = o
			}
		}
	}
	if len(tables) == 0 {
		return nil, fmt.Errorf("no CREATE TABLE was found")
	}
	return tables, nil
}

func statements(ts []token) [][]token {
	var out [][]token
	start := 0
	for i, t := range ts {
		if t.is(";") {
			out = append(out, ts[start:i])
			start = i + 1
		}
	}
	return append(out, ts[start:])
}

func strs(ts []token) []string {
	var out []string
	for _, t := range ts {
		if t.kind == str {
			out = append(out, t.text)
		}
	}
	return out
}

type parser struct {
	t []token
	i int
}

func (p *parser) accept(words ...string) bool {
	if p.i+len(words) > len(p.t) {
		return false
	}
	for j, w := range words {
		if !p.t[p.i+j].is(w) {
			return false
		}
	}
	p.i += len(words)
	return true
}

// name reads a possibly qualified name and returns the last two parts.
func (p *parser) name() (schema, n string) {
	for p.i < len(p.t) {
		if k := p.t[p.i].kind; k == word || k == quoted {
			n = p.t[p.i].text // databases ignore the case of unquoted names
			p.i++
		}
		if !p.accept(".") {
			break
		}
		schema = n
	}
	return schema, n
}

// body reads everything between the outer parentheses.
func (p *parser) body(t *Table) {
	depth := 1
	start := p.i
	var parts [][]token
	for ; p.i < len(p.t) && depth > 0; p.i++ {
		switch tk := p.t[p.i]; {
		case tk.is("("):
			depth++
		case tk.is(")"):
			depth--
			if depth == 0 {
				parts = append(parts, p.t[start:p.i])
			}
		case tk.is(",") && depth == 1:
			parts = append(parts, p.t[start:p.i])
			start = p.i + 1
		}
	}
	var table [][]token
	for _, part := range parts {
		if len(part) < 1 {
			continue
		}
		if part[0].kind == word {
			switch part[0].text {
			case "constraint", "primary", "foreign", "unique", "check", "key", "index", "exclude", "fulltext":
				table = append(table, part)
				continue
			}
		}
		t.Columns = append(t.Columns, column(part))
		checks(t, part)
	}
	for _, part := range table {
		checks(t, part)
		key(t, part)
		// PRIMARY KEY (id) on a lone integer means SQLite and MySQL number the
		// rows, but only when the column says so there, so nothing to do here.
	}
}

// key marks the column in PRIMARY KEY (id). A key over several columns is made
// of answers, so those stay as they are.
func key(t *Table, ts []token) {
	for i := 0; i+4 < len(ts); i++ {
		if ts[i].is("primary") && ts[i+1].is("key") && ts[i+2].is("(") && ts[i+4].is(")") {
			if c := t.column(ts[i+3].raw); c != nil {
				c.Key = true
			}
		}
	}
}

func column(ts []token) Column {
	c := Column{Name: ts[0].text, Shown: ts[0].raw}
	i := 1
	for ; i < len(ts); i++ {
		tk := ts[i]
		if tk.kind == quoted {
			c.Type = strings.ToLower(tk.raw) // a quoted enum name
			continue
		}
		if tk.is(".") {
			c.Type = "" // a schema name came first
			continue
		}
		if tk.kind != word || endsType(tk.text) {
			break
		}
		c.Type = strings.TrimSpace(c.Type + " " + tk.text)
	}
	if i < len(ts) && ts[i].is("(") {
		for i++; i < len(ts) && !ts[i].is(")"); i++ {
			switch ts[i].kind {
			case number:
				n, _ := strconv.Atoi(ts[i].text)
				c.Args = append(c.Args, n)
			case str:
				c.Options = append(c.Options, ts[i].text) // MySQL's enum('a','b')
			}
		}
	}
	rest := ts[min(i, len(ts)):]
	for j := range rest {
		switch {
		case rest[j].is("not") && j+1 < len(rest) && rest[j+1].is("null"):
			c.Required = true
		case rest[j].is("primary") && j+1 < len(rest) && rest[j+1].is("key"):
			c.Required, c.Key = true, true
			c.Auto = c.Auto || c.Type == "integer" // SQLite numbers these itself
		}
	}
	c.Auto = c.Auto || strings.Contains(c.Type, "serial") || generated(rest)
	return c
}

func endsType(w string) bool {
	switch w {
	case "not", "null", "default", "primary", "unique", "check", "references", "constraint", "collate",
		"generated", "auto_increment", "autoincrement", "comment", "character", "on", "unsigned", "zerofill":
		return w != "character"
	}
	return false
}

// generated reports whether the database works the value out for itself: a
// counter, the time of the insert, or a random identifier.
func generated(ts []token) bool {
	for i, t := range ts {
		if t.kind != word {
			continue
		}
		switch t.text {
		case "auto_increment", "autoincrement", "generated", "identity":
			return true
		case "default":
			for _, d := range ts[i+1:] {
				switch d.text {
				case "nextval", "now", "current_timestamp", "current_date", "current_time", "gen_random_uuid",
					"uuid_generate_v4", "uuid", "datetime", "date", "strftime", "randomblob":
					if d.kind == word {
						return true
					}
				}
			}
		}
	}
	return false
}

// checks looks through constraints for the two kinds a paper form can use: a
// list of allowed words, and a range of numbers.
func checks(t *Table, ts []token) {
	for i := 0; i < len(ts); i++ {
		if ts[i].kind != word && ts[i].kind != quoted {
			continue
		}
		c := t.column(ts[i].raw)
		if c == nil {
			continue
		}
		// Step over the casts and closing brackets pg_dump adds.
		j := i + 1
		for j < len(ts) && (ts[j].is(")") || ts[j].is("::") || j > 0 && ts[j-1].is("::")) {
			j++
		}
		if j >= len(ts) {
			continue
		}
		num := func(k int) *float64 {
			for k < len(ts) && ts[k].is("(") {
				k++
			}
			sign := 1.0
			if k < len(ts) && ts[k].is("-") {
				sign = -1
				k++
			}
			if k >= len(ts) || ts[k].kind != number {
				return nil
			}
			v, err := strconv.ParseFloat(ts[k].text, 64)
			if err != nil {
				return nil
			}
			v *= sign
			return &v
		}
		set := func(dst **float64, v *float64) {
			if v != nil {
				*dst = v
			}
		}
		switch {
		case ts[j].is("in") || ts[j].is("=") && j+1 < len(ts) && ts[j+1].is("any"):
			depth := 0
			var opts, codes []string
			for k := j; k < len(ts); k++ {
				if ts[k].is("(") {
					depth++
				}
				if ts[k].is(")") {
					if depth--; depth == 0 {
						break
					}
				}
				if ts[k].kind == str {
					opts = append(opts, ts[k].text)
				} else if ts[k].kind == number && depth > 0 && strings.Contains(c.Type, "int") {
					codes = append(codes, ts[k].text)
				}
			}
			if len(opts) == 0 {
				opts = codes // IN (1, 2, 3)
			}
			if len(opts) > 0 {
				c.Options = opts
			}
		case ts[j].is("between"):
			set(&c.Min, num(j+1))
			for k := j; k < len(ts); k++ {
				if ts[k].is("and") {
					set(&c.Max, num(k+1))
					break
				}
			}
		case ts[j].is("<="):
			set(&c.Max, num(j+1))
		case ts[j].is("<"):
			if v := num(j + 1); v != nil {
				w := tidy(*v - c.step())
				c.Max = &w
			}
		case ts[j].is(">="):
			set(&c.Min, num(j+1))
		case ts[j].is(">"):
			if v := num(j + 1); v != nil {
				w := tidy(*v + c.step())
				c.Min = &w
			}
		}
	}
}
