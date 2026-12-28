// Command triplicate turns a database table into paper forms, and photographs
// of the filled-in paper back into rows.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/navingamage/triplicate/internal/batch"
	"github.com/navingamage/triplicate/internal/pdf"
	"github.com/navingamage/triplicate/internal/review"
	"github.com/navingamage/triplicate/internal/scan"
	"github.com/navingamage/triplicate/internal/schema"
	"github.com/navingamage/triplicate/internal/sheet"
)

// Version is set at build time. A copy from `go install` knows its own.
var Version = "dev"

const usage = `triplicate keeps the front desk working when the computers are down.

Before:
  triplicate form <schema.sql>      make a form from a CREATE TABLE statement
      --table <name>                which table, when there are several
      --paper letter|a4             (default letter)
      --ask <column,column>         include columns the database usually fills in
      -o <file>                     (default <table>.form.json)
  triplicate print <form.json>      write numbered copies as a PDF
      --copies <n>                  (default 20)
      --sample                      one page to check, that uses up no number
      --font <file.ttf>             for labels the built-in font cannot write
      -o <file>                     (default <table>-<first number>.pdf)

After:
  triplicate read <form.json> <photo>...       pictures, scanned PDFs or folders
      --replace                     read a sheet again, over the last time
  triplicate review <form.json>     check doubtful answers and type handwriting
      --open                        open the page in the browser
  triplicate status <form.json>     what is ready and what is not
      --json                        for another program
  triplicate spoil <form.json> <sheet>...
      --undo                        set spoiled sheets aside, or bring them back
  triplicate export <form.json>     write finished sheets as SQL
      --csv, --json, --mysql        other ways of writing them
      --again                       include sheets already exported
      -o <file>                     (default standard output)

  triplicate demo [folder]          the whole round trip with made-up photographs
  triplicate version

Exit status: 0 done, 1 some sheets still need attention, 2 it could not run.
`

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, out, errw io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(errw, usage)
		return 2
	}
	commands := map[string]func([]string, io.Writer, io.Writer) (int, error){
		"form": makeForm, "print": printForm, "read": readPhotos, "review": reviewSheets,
		"status": status, "spoil": spoil, "export": export, "demo": demo,
	}
	switch args[0] {
	case "version", "--version":
		fmt.Fprintln(out, version())
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
		return 0
	}
	f, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(errw, "triplicate: unknown command %q, try: triplicate help\n", args[0])
		return 2
	}
	code, err := f(args[1:], out, errw)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(out, usage)
		return 0
	}
	if err != nil {
		fmt.Fprintln(errw, "triplicate:", err)
		return 2
	}
	return code
}

// parse reads flags wherever they appear among the plain arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var plain []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return plain, nil
		}
		plain = append(plain, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func version() string {
	if Version == "dev" {
		if b, ok := debug.ReadBuildInfo(); ok && b.Main.Version != "" && b.Main.Version != "(devel)" {
			return b.Main.Version
		}
	}
	return Version
}

func makeForm(args []string, out, errw io.Writer) (int, error) {
	fs := flag.NewFlagSet("form", flag.ContinueOnError)
	table := fs.String("table", "", "")
	paper := fs.String("paper", "letter", "")
	ask := fs.String("ask", "", "")
	path := fs.String("o", "", "")
	files, err := parse(fs, args)
	if err != nil {
		return 0, err
	}
	if len(files) != 1 {
		return 0, errors.New("give one file of CREATE TABLE statements, or - to read standard input")
	}
	var sql []byte
	if files[0] == "-" {
		sql, err = io.ReadAll(os.Stdin)
	} else {
		sql, err = os.ReadFile(files[0])
	}
	if err != nil {
		return 0, err
	}
	tables, err := schema.Parse(string(sql))
	if err != nil {
		return 0, err
	}
	var names []string
	var chosen *schema.Table
	for _, t := range tables {
		full := t.Name
		if t.Schema != "" {
			full = t.Schema + "." + t.Name
		}
		names = append(names, full)
		if strings.EqualFold(full, *table) || strings.EqualFold(t.Name, *table) || *table == "" && len(tables) == 1 {
			chosen = t
		}
	}
	if chosen == nil {
		return 0, fmt.Errorf("choose one with --table: %s", strings.Join(names, ", "))
	}
	var wanted []string
	if *ask != "" {
		wanted = strings.Split(strings.ReplaceAll(*ask, " ", ""), ",")
	}
	for _, w := range wanted {
		if !slices.ContainsFunc(chosen.Columns, func(c schema.Column) bool { return strings.EqualFold(c.Name, w) }) {
			return 0, fmt.Errorf("%s has no column called %q", chosen.Name, w)
		}
	}
	s := sheet.FromTable(chosen, strings.ToLower(*paper), wanted...)
	if err := s.Validate(); err != nil {
		return 0, err
	}
	pages, err := s.Layout()
	if err != nil {
		return 0, err
	}
	if *path == "" {
		*path = strings.ReplaceAll(chosen.Name, string(filepath.Separator), "_") + ".form.json"
	}
	if _, err := os.Stat(*path); err == nil {
		// It may have been edited by hand, and photographs need the original.
		return 0, fmt.Errorf("%s is already there: move it first, or choose another name with -o", *path)
	}
	if err := s.Save(*path); err != nil {
		return 0, err
	}
	fmt.Fprintf(out, "%s: %d questions on %d page%s\n", *path, len(s.Fields), len(pages), plural(len(pages)))
	if len(s.Skipped) > 0 {
		fmt.Fprintf(out, "left out, as nobody writes these by hand: %s\n", strings.Join(s.Skipped, ", "))
		for _, c := range chosen.Columns {
			if t := c.Type; slices.Contains(s.Skipped, c.Name) && (strings.Contains(t, "time") || t == "date") {
				fmt.Fprintf(out, "  %s will hold the day the rows are entered, not the day of the visit. To ask for it: --ask %s\n", c.Name, c.Name)
			}
		}
	}
	for c := range s.Fill {
		fmt.Fprintf(out, "%s gets a new id for every sheet\n", c)
	}
	for _, f := range s.Fields {
		if n := strings.ToLower(f.Column); f.Kind == sheet.Text && f.Required && strings.HasSuffix(n, "_id") {
			fmt.Fprintf(out, "%s looks like a reference to another table. If every sheet has the same one, take the question out and add: \"fill\": {%q: \"...\"}\n", f.Column, f.Column)
		}
	}
	fmt.Fprintf(out, "edit the labels and the order if you like, then: triplicate print %s\n", *path)
	return 0, nil
}

func printForm(args []string, out, errw io.Writer) (int, error) {
	fs := flag.NewFlagSet("print", flag.ContinueOnError)
	copies := fs.Int("copies", 20, "")
	sample := fs.Bool("sample", false, "")
	font := fs.String("font", "", "")
	path := fs.String("o", "", "")
	files, err := parse(fs, args)
	if err != nil {
		return 0, err
	}
	if len(files) != 1 || *copies < 1 {
		return 0, errors.New("give one form, and at least one copy")
	}
	s, err := sheet.Load(files[0])
	if err != nil {
		return 0, err
	}
	var f *pdf.Font
	if *font != "" {
		b, err := os.ReadFile(*font)
		if err != nil {
			return 0, err
		}
		if f, err = pdf.ParseFont(b); err != nil {
			return 0, fmt.Errorf("%s: %w", *font, err)
		}
	}
	first := s.Next
	if *sample {
		first, *copies = 0, 1
		if *path == "" {
			*path = filepath.Join(filepath.Dir(files[0]), s.Table+"-sample.pdf")
		}
	}
	if *path == "" {
		*path = filepath.Join(filepath.Dir(files[0]), fmt.Sprintf("%s-%06d.pdf", s.Table, first))
	}
	var b bytes.Buffer
	if err := pdf.Write(&b, s, first, *copies, f); err != nil {
		return 0, err
	}
	if err := os.WriteFile(*path, b.Bytes(), 0o644); err != nil {
		return 0, err
	}
	if *sample {
		fmt.Fprintf(out, "%s: a sample to look at and try your printer with\n", *path)
		return 0, nil
	}
	// The count moves on so that no two sheets ever share a number, which is
	// how a sheet photographed twice is recognised.
	s.Next = first + *copies
	if err := s.Save(files[0]); err != nil {
		return 0, err
	}
	if *copies == 1 {
		fmt.Fprintf(out, "%s: sheet %06d\n", *path, first)
	} else {
		fmt.Fprintf(out, "%s: sheets %06d to %06d\n", *path, first, s.Next-1)
	}
	fmt.Fprintf(out, "print at actual size, and keep %s: the photographs cannot be read without it\n", files[0])
	return 0, nil
}

func batchDir(form string) string {
	return strings.TrimSuffix(strings.TrimSuffix(form, ".json"), ".form") + ".batch"
}

func load(form string) (*sheet.Spec, *batch.Batch, error) {
	s, err := sheet.Load(form)
	if err != nil {
		return nil, nil, err
	}
	b, err := batch.Open(batchDir(form), s)
	return s, b, err
}

func readPhotos(args []string, out, errw io.Writer) (int, error) {
	fs := flag.NewFlagSet("read", flag.ContinueOnError)
	replace := fs.Bool("replace", false, "")
	files, err := parse(fs, args)
	if err != nil {
		return 0, err
	}
	if len(files) < 2 {
		return 0, errors.New("give a form and at least one photograph")
	}
	s, b, err := load(files[0])
	if err != nil {
		return 0, err
	}
	photos, err := gather(files[1:])
	if err != nil {
		return 0, err
	}
	results := make([]*scan.Result, len(photos))
	errs := make([]error, len(photos))
	slots := make(chan struct{}, max(1, runtime.NumCPU()/2))
	var wg sync.WaitGroup
	for i, p := range photos {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			img, err := p.open()
			if err == nil {
				results[i], err = scan.Page(img, s)
			}
			if err == nil && results[i].Code.Sheet == 0 {
				err = errors.New("this is the sample page, which is not a record")
			}
			errs[i] = err
		})
	}
	wg.Wait()
	failed := 0
	for i, p := range photos {
		err := errs[i]
		if err == nil {
			err = b.Add(results[i], p.name, *replace)
		}
		if err != nil {
			failed++
			where := ""
			if results[i] != nil {
				where = fmt.Sprintf("sheet %06d page %d: ", results[i].Code.Sheet, results[i].Code.Page)
			}
			fmt.Fprintf(out, "✗ %s  %s%v\n", p.name, where, err)
			continue
		}
		fmt.Fprintf(out, "✓ %s  sheet %06d page %d\n", p.name, results[i].Code.Sheet, results[i].Code.Page)
	}
	if err := b.Save(); err != nil {
		return 0, err
	}
	code := summary(out, files[0], b)
	if failed > 0 {
		code = 1
	}
	return code, nil
}

func summary(out io.Writer, form string, b *batch.Batch) int {
	ready, exported, spoiled := 0, 0, 0
	for _, n := range b.Numbers() {
		s := b.Sheets[n]
		switch ps := b.Problems(s); {
		case s.Spoiled:
			spoiled++
		case len(ps) > 0:
			fmt.Fprintf(out, "\n  sheet %06d\n", n)
			for _, p := range ps {
				fmt.Fprintf(out, "    %s\n", p)
			}
		case s.Exported != "":
			exported++
		default:
			ready++
		}
	}
	waiting := len(b.Sheets) - ready - exported - spoiled
	fmt.Fprintf(out, "\n%d ready, %d waiting, %d already exported", ready, waiting, exported)
	if spoiled > 0 {
		fmt.Fprintf(out, ", %d spoiled", spoiled)
	}
	fmt.Fprintln(out)
	switch {
	case len(b.Waiting()) > 0:
		fmt.Fprintf(out, "next: triplicate review %s\n", form)
	case ready > 0:
		fmt.Fprintf(out, "next: triplicate export %s\n", form)
	}
	if waiting > 0 {
		return 1
	}
	return 0
}

func status(args []string, out, errw io.Writer) (int, error) {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	files, err := parse(fs, args)
	if err != nil {
		return 0, err
	}
	if len(files) != 1 {
		return 0, errors.New("give one form")
	}
	_, b, err := load(files[0])
	if err != nil {
		return 0, err
	}
	if *asJSON {
		return statusJSON(out, b)
	}
	return summary(out, files[0], b), nil
}

func statusJSON(out io.Writer, b *batch.Batch) (int, error) {
	type entry struct {
		Sheet    int      `json:"sheet"`
		State    string   `json:"state"` // ready, waiting, exported or spoiled
		Problems []string `json:"problems,omitempty"`
	}
	list, code := []entry{}, 0
	for _, n := range b.Numbers() {
		s := b.Sheets[n]
		e := entry{Sheet: n, State: "ready", Problems: b.Problems(s)}
		switch {
		case s.Spoiled:
			e.State, e.Problems = "spoiled", nil
		case len(e.Problems) > 0:
			e.State, code = "waiting", 1
		case s.Exported != "":
			e.State = "exported"
		}
		list = append(list, e)
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return code, enc.Encode(list)
}

func spoil(args []string, out, errw io.Writer) (int, error) {
	fs := flag.NewFlagSet("spoil", flag.ContinueOnError)
	undo := fs.Bool("undo", false, "")
	plain, err := parse(fs, args)
	if err != nil {
		return 0, err
	}
	if len(plain) < 2 {
		return 0, errors.New("give a form and at least one sheet number")
	}
	_, b, err := load(plain[0])
	if err != nil {
		return 0, err
	}
	for _, a := range plain[1:] {
		n, err := strconv.Atoi(a)
		if err != nil || b.Sheets[n] == nil {
			return 0, fmt.Errorf("sheet %s has not been read", a)
		}
		b.Sheets[n].Spoiled = !*undo
	}
	if err := b.Save(); err != nil {
		return 0, err
	}
	return summary(out, plain[0], b), nil
}

func reviewSheets(args []string, out, errw io.Writer) (int, error) {
	fs := flag.NewFlagSet("review", flag.ContinueOnError)
	open := fs.Bool("open", false, "")
	files, err := parse(fs, args)
	if err != nil {
		return 0, err
	}
	if len(files) != 1 {
		return 0, errors.New("give one form")
	}
	s, b, err := load(files[0])
	if err != nil {
		return 0, err
	}
	if len(b.Waiting()) == 0 {
		fmt.Fprintln(out, "nothing needs checking")
		return 0, nil
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	v := review.New(b, s)
	srv := &http.Server{Handler: v, ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(l)
	address := fmt.Sprintf("http://%s%s", l.Addr(), v.Path())
	fmt.Fprintf(out, "%d to check. Open this page, and press Ctrl-C to stop part way:\n\n  %s\n\n", len(b.Waiting()), address)
	if *open {
		if err := browse(address); err != nil {
			fmt.Fprintln(errw, "the browser did not open:", err)
		}
	}
	<-v.Done
	time.Sleep(500 * time.Millisecond) // let the last page arrive
	srv.Close()
	fmt.Fprintf(out, "every sheet has been checked\nnext: triplicate export %s\n", files[0])
	return 0, nil
}

func export(args []string, out, errw io.Writer) (int, error) {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	var f batch.Format
	fs.BoolVar(&f.CSV, "csv", false, "")
	fs.BoolVar(&f.JSON, "json", false, "")
	fs.BoolVar(&f.MySQL, "mysql", false, "")
	fs.BoolVar(&f.Again, "again", false, "")
	path := fs.String("o", "", "")
	files, err := parse(fs, args)
	if err != nil {
		return 0, err
	}
	if len(files) != 1 {
		return 0, errors.New("give one form")
	}
	_, b, err := load(files[0])
	if err != nil {
		return 0, err
	}
	var rows bytes.Buffer
	n, waiting, err := b.Export(&rows, f, time.Now())
	if err != nil {
		return 0, err
	}
	if n > 0 {
		if *path == "" {
			_, err = out.Write(rows.Bytes())
		} else {
			err = os.WriteFile(*path, rows.Bytes(), 0o600)
		}
		if err != nil {
			return 0, err
		}
		if err := b.Save(); err != nil {
			return 0, err
		}
	}
	// Standard output may be on its way into a database, so talk elsewhere.
	fmt.Fprintf(errw, "%d exported, %d still waiting\n", n, waiting)
	if waiting > 0 {
		return 1, nil
	}
	return 0, nil
}

func browse(address string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", address).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", address).Start()
	}
	return exec.Command("xdg-open", address).Start()
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
