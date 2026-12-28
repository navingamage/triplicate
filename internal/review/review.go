// Package review shows each doubtful sheet to a person, beside a picture of
// what was written.
package review

import (
	"crypto/rand"
	_ "embed"
	"html/template"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/navingamage/triplicate/internal/batch"
	"github.com/navingamage/triplicate/internal/scan"
	"github.com/navingamage/triplicate/internal/sheet"
)

//go:embed page.html
var page string

var tmpl = template.Must(template.New("page").Parse(page))

// Server is the review page for one batch.
type Server struct {
	mu    sync.Mutex
	b     *batch.Batch
	s     *sheet.Spec
	token string
	Done  chan struct{} // closed when nothing is left to check
	once  sync.Once
}

// New prepares a review.
func New(b *batch.Batch, s *sheet.Spec) *Server {
	return &Server{b: b, s: s, token: rand.Text(), Done: make(chan struct{})}
}

// Path is the only address that answers. It holds a secret, because other pages
// in the same browser can reach this machine too and the sheets are private.
func (v *Server) Path() string { return "/" + v.token + "/" }

type option struct{ Value, Text string }

type row struct {
	Field      sheet.Field
	Value, Why string
	Crop, Bad  string
	Ask, Focus bool
	Type       string // of input
	Options    []option
}

var inputs = map[sheet.Kind]string{sheet.Date: "date", sheet.Moment: "datetime-local", sheet.Clock: "time"}

var cropName = regexp.MustCompile(`^\d{6}-\d+-\d+\.png$`)

func (v *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	host := r.Host
	if i := strings.LastIndex(host, ":"); i >= 0 {
		host = host[:i]
	}
	rest, ok := strings.CutPrefix(r.URL.Path, v.Path())
	if !ok || host != "127.0.0.1" && host != "localhost" {
		http.NotFound(w, r)
		return
	}
	if name, ok := strings.CutPrefix(rest, "crop/"); ok && cropName.MatchString(name) {
		http.ServeFile(w, r, filepath.Join(v.b.Dir, name))
		return
	}
	if rest != "" {
		http.NotFound(w, r)
		return
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	after, _ := strconv.Atoi(r.URL.Query().Get("after"))
	waiting := v.b.Waiting()
	var now *batch.Sheet
	for _, n := range waiting {
		if n > after {
			now = v.b.Sheets[n]
			break
		}
	}
	var bad map[string]error
	if r.Method == http.MethodPost && now != nil {
		values := map[string]string{}
		for _, f := range v.s.Fields {
			values[f.Column] = strings.ReplaceAll(r.PostFormValue(f.Column), "\r\n", "\n")
			if f.Kind == sheet.Moment {
				values[f.Column] = strings.Replace(values[f.Column], "T", " ", 1)
			}
		}
		if bad = v.b.Correct(now.Number, values); bad == nil {
			if err := v.b.Save(); err != nil {
				http.Error(w, "This could not be saved: "+err.Error(), http.StatusInternalServerError)
				return
			}
			http.Redirect(w, r, r.URL.RequestURI(), http.StatusSeeOther)
			return
		}
		w.WriteHeader(http.StatusUnprocessableEntity)
		tmpl.Execute(w, v.view(now, len(waiting), bad, values))
		return
	}
	if len(waiting) == 0 {
		defer v.once.Do(func() { close(v.Done) })
	}
	tmpl.Execute(w, v.view(now, len(waiting), nil, nil))
}

type view struct {
	Title   string
	Sheet   *batch.Sheet
	Left    int
	Skipped int
	Rows    []row
}

func (v *Server) view(s *batch.Sheet, left int, bad map[string]error, typed map[string]string) view {
	out := view{Title: v.s.Title, Sheet: s, Left: left}
	if s == nil {
		out.Skipped = left
		return out
	}
	focused := false
	for _, f := range v.s.Fields {
		a := s.Answers[f.Column]
		if a == nil {
			continue
		}
		r := row{Field: f, Value: a.Value, Why: a.Why, Crop: a.Crop, Type: inputs[f.Kind]}
		switch {
		case a.State == scan.Unsure:
			r.Ask = true
		case a.State == scan.Written:
			r.Ask, r.Why = true, "Type what is written."
		case a.State == scan.Blank && f.Required:
			r.Ask, r.Why = true, "This was left blank, and an answer is needed."
		}
		if typed != nil {
			r.Value, r.Ask = typed[f.Column], bad[f.Column] != nil
			if r.Ask {
				r.Bad = bad[f.Column].Error()
			}
		}
		switch f.Kind {
		case sheet.YesNo:
			r.Options = []option{{"true", v.s.Say().Yes}, {"false", v.s.Say().No}}
		case sheet.Choice:
			for _, o := range f.Options {
				r.Options = append(r.Options, option{o, f.Shown(o)})
			}
		}
		if f.Kind == sheet.Moment {
			r.Value = strings.Replace(r.Value, " ", "T", 1) // the way browsers write it
		}
		r.Focus = r.Ask && !focused
		focused = focused || r.Focus
		out.Rows = append(out.Rows, r)
	}
	return out
}
