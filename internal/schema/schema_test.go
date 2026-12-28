package schema

import (
	"reflect"
	"testing"
)

func only(t *testing.T, sql string) map[string]Column {
	t.Helper()
	ts, err := Parse(sql)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Column{}
	for _, c := range ts[len(ts)-1].Columns {
		out[c.Name] = c
	}
	return out
}

func TestSQLite(t *testing.T) {
	c := only(t, `CREATE TABLE sqlite_sequence(name,seq);
CREATE TABLE IF NOT EXISTS "intake" (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL, -- the name, as they give it
  age INTEGER CHECK (age BETWEEN 0 AND 120),
  bed_type TEXT NOT NULL CHECK (bed_type IN ('single', 'family', 'mother''s room')),
  [case number] VARCHAR(12),
  fee NUMERIC(6,2) DEFAULT 0,
  created TEXT DEFAULT (datetime('now')),
  UNIQUE (name, age)
);`)
	if len(c) != 7 {
		t.Fatalf("columns: %+v", c)
	}
	if !c["id"].Auto || !c["created"].Auto || c["fee"].Auto || c["name"].Auto {
		t.Error("the wrong columns are filled in by the database")
	}
	if *c["age"].Max != 120 || !c["name"].Required || c["age"].Required {
		t.Error("age or name is wrong")
	}
	if want := []string{"single", "family", "mother's room"}; !reflect.DeepEqual(c["bed_type"].Options, want) {
		t.Errorf("options = %q", c["bed_type"].Options)
	}
	if !reflect.DeepEqual(c["fee"].Args, []int{6, 2}) || c["case number"].Args[0] != 12 {
		t.Error("sizes are wrong")
	}
}

func TestPgDump(t *testing.T) {
	c := only(t, `SET statement_timeout = 0;
CREATE TYPE public.triage AS ENUM (
    'red',
    'amber',
    'green'
);
CREATE TABLE public.visits (
    id integer NOT NULL,
    ref uuid DEFAULT gen_random_uuid() NOT NULL,
    category public.triage NOT NULL,
    status text DEFAULT 'waiting'::text,
    weight numeric(5,1),
    seen_on date NOT NULL,
    pregnant boolean,
    phone character varying(20),
    arrived timestamp without time zone DEFAULT now(),
    CONSTRAINT visits_status_check CHECK ((status = ANY (ARRAY['waiting'::text, 'seen'::text]))),
    CONSTRAINT visits_weight_check CHECK (((weight > (0)::numeric) AND (weight < (400)::numeric)))
);
CREATE SEQUENCE public.visits_id_seq START WITH 1;
ALTER TABLE ONLY public.visits ALTER COLUMN id SET DEFAULT nextval('public.visits_id_seq'::regclass);
ALTER TABLE ONLY public.visits ADD CONSTRAINT visits_pkey PRIMARY KEY (id);`)
	for name, auto := range map[string]bool{"id": true, "ref": true, "arrived": true, "category": false, "status": false, "seen_on": false} {
		if c[name].Auto != auto {
			t.Errorf("%s: auto = %v", name, c[name].Auto)
		}
	}
	if !reflect.DeepEqual(c["category"].Options, []string{"red", "amber", "green"}) || !reflect.DeepEqual(c["status"].Options, []string{"waiting", "seen"}) {
		t.Errorf("options %q %q", c["category"].Options, c["status"].Options)
	}
	if c["phone"].Type != "character varying" || c["phone"].Args[0] != 20 || c["pregnant"].Type != "boolean" {
		t.Errorf("types: %+v", c)
	}
	if c["weight"].Max == nil || *c["weight"].Max != 399.9 || *c["weight"].Min != 0.1 {
		t.Errorf("weight from %v to %v", *c["weight"].Min, *c["weight"].Max)
	}
}

func TestMySQL(t *testing.T) {
	c := only(t, "CREATE TABLE `parcels` (\n  `id` int unsigned NOT NULL AUTO_INCREMENT,\n  `size` enum('small','large') DEFAULT NULL,\n  `count` tinyint(1) NOT NULL,\n  PRIMARY KEY (`id`),\n  KEY `k` (`size`)\n) ENGINE=InnoDB;")
	if len(c) != 3 || !c["id"].Auto || !reflect.DeepEqual(c["size"].Options, []string{"small", "large"}) || c["count"].Args[0] != 1 {
		t.Errorf("%+v", c)
	}
}

func TestCase(t *testing.T) {
	c := only(t, `CREATE TABLE Visits (fullName text, "Ward" text)`)
	if c["fullname"].Shown != "fullName" || c["Ward"].Name != "Ward" {
		t.Errorf("%+v", c)
	}
}

func TestSchemas(t *testing.T) {
	ts, err := Parse(`CREATE TABLE a.visits (id int); CREATE TABLE b.visits (id int); ALTER TABLE ONLY b.visits ALTER COLUMN id SET DEFAULT nextval('b.s');`)
	if err != nil {
		t.Fatal(err)
	}
	if ts[1].Schema != "b" || ts[1].Name != "visits" || ts[0].Columns[0].Auto || !ts[1].Columns[0].Auto {
		t.Errorf("%+v %+v", ts[0], ts[1])
	}
}

func TestNoTable(t *testing.T) {
	if _, err := Parse("SELECT 1;"); err == nil {
		t.Error("expected an error")
	}
}
