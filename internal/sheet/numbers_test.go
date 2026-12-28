package sheet

import (
	"testing"

	"github.com/navingamage/triplicate/internal/schema"
)

func TestCodedNumbers(t *testing.T) {
	ts, err := schema.Parse(`CREATE TABLE t (paid INTEGER CHECK (paid IN (0, 1)), ward int CHECK (ward IN (1,2,3)), due_date text, Birthday varchar(20), on_leave text, format text, city text, "patientID" text);`)
	if err != nil {
		t.Fatal(err)
	}
	s := FromTable(ts[0], "a4")
	want := []Kind{Choice, Choice, Date, Date, Text, Text, Text, Text}
	for i, f := range s.Fields {
		if f.Kind != want[i] {
			t.Errorf("%s = %s, want %s", f.Column, f.Kind, want[i])
		}
	}
	if s.Fields[0].Shown("1") != "Yes" || len(s.Fields[1].Options) != 3 {
		t.Errorf("%+v", s.Fields[:2])
	}
}
