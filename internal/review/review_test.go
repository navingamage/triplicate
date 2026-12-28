package review

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/navingamage/triplicate/internal/batch"
	"github.com/navingamage/triplicate/internal/scan"
	"github.com/navingamage/triplicate/internal/sheet"
)

func TestReview(t *testing.T) {
	s := &sheet.Spec{Table: "t", Title: "Intake <b>", Paper: "letter", Next: 1, Fields: []sheet.Field{
		{Column: "name", Label: "Name", Kind: sheet.Text, Lines: 1, Required: true},
		{Column: "bed", Label: "Bed", Kind: sheet.Choice, Options: []string{"One", "Two"}},
	}}
	b, err := batch.Open(t.TempDir(), s)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{4, 9} {
		b.Add(&scan.Result{Code: sheet.Code{Sheet: n, Page: 1}, Answers: []scan.Answer{
			{Column: "name", State: scan.Written}, {Column: "bed", Value: "Two", State: scan.Read}}}, "x.jpg", false)
	}
	v := New(b, s)
	srv := httptest.NewServer(v)
	defer srv.Close()
	get := func(path string) (int, string) {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}
	if code, _ := get("/"); code != 404 {
		t.Error("the page answered without its secret")
	}
	if code, _ := get(v.Path() + "crop/..%2fbatch.json"); code != 404 {
		t.Error("a file outside the crops was served")
	}
	req, _ := http.NewRequest("GET", srv.URL+v.Path(), nil)
	req.Host = "evil.example"
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 404 {
		t.Error("another host name was answered")
	}
	_, body := get(v.Path())
	for _, want := range []string{"sheet 000004", "2 sheets need a person", "Type what is written.", "Intake &lt;b&gt;", `value="Two" checked`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	post := func(vals url.Values) string {
		res, err := http.PostForm(srv.URL+v.Path(), vals)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		return string(body)
	}
	if body := post(url.Values{"name": {""}, "bed": {"One"}}); !strings.Contains(body, "an answer is needed") || !strings.Contains(body, `value="One" checked`) {
		t.Error("a refused page should say why and keep what was typed")
	}
	if body := post(url.Values{"name": {"Rosa"}, "bed": {"One"}}); !strings.Contains(body, "sheet 000009") {
		t.Error("it should move to the next sheet")
	}
	if _, body := get(v.Path() + "?after=9"); !strings.Contains(body, "1 left for later") {
		t.Error("a skipped sheet should be mentioned")
	}
	post(url.Values{"name": {"Ana"}, "bed": {""}})
	select {
	case <-v.Done:
	default:
		t.Error("it should notice when everything is checked")
	}
	if a := b.Sheets[4].Answers; a["name"].Value != "Rosa" || a["bed"].Value != "One" {
		t.Errorf("saved %+v", a["name"])
	}
}
