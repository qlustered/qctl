package describe

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	"gopkg.in/yaml.v3"
)

// droppedColumnBodyJSON is a dropped_column_data body as atlas
// merge_dropped_column_body writes it: two files, newest first, and the
// table's ignore entry "fax" with its provenance.
const droppedColumnBodyJSON = `{
  "source": {"kind": "name", "scope": "table", "owner_id": 100, "entry": "fax"},
  "provenance": {"origin": "unexpected_field_drop", "added_at": "2026-12-01T09:30:00+00:00",
                 "added_by_user_id": "11111111-2222-3333-4444-555555555555", "reason": "the sender's fax column"},
  "dropped_columns": {"fax": {"field_name": "fax", "header": "Fax", "rows": 1500, "files": 2}},
  "files": [
    {"stored_item_id": 77, "at": "2026-12-14T08:00:00+00:00", "columns": {"fax": 1000}},
    {"stored_item_id": 70, "at": "2026-12-10T08:00:00+00:00", "columns": {"fax": 500}}
  ],
  "file_count": 2,
  "acknowledged": null,
  "stopped_ignoring": null
}`

// droppedColumnAlert is a dropped_column_data alert carrying body, a JSON
// object merged over droppedColumnBodyJSON.
func droppedColumnAlert(t *testing.T, body string) alerts.AlertFull {
	t.Helper()
	a := sampleAlertFull()
	a.IssueType = api.AlertTypeDroppedColumnData
	a.DataSourceModelID, a.DataSourceModelName = nil, nil
	merged := map[string]any{}
	for _, raw := range []string{droppedColumnBodyJSON, body} {
		if err := json.Unmarshal([]byte(raw), &merged); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := json.Marshal(merged)
	if err != nil {
		t.Fatal(err)
	}
	var schema api.AlertBodySchema
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	a.Body = &schema
	return a
}

type droppedColumnDoc struct {
	Spec struct {
		Body struct {
			Source *struct {
				Kind             string   `yaml:"kind"`
				Scope            string   `yaml:"scope"`
				OwnerID          int      `yaml:"owner_id"`
				Entry            string   `yaml:"entry"`
				DuplicateEntries []string `yaml:"duplicate_entries"`
			} `yaml:"source"`
			Provenance     map[string]any `yaml:"provenance"`
			DroppedColumns map[string]struct {
				FieldName string `yaml:"field_name"`
				Header    string `yaml:"header"`
				Rows      int    `yaml:"rows"`
				Files     int    `yaml:"files"`
			} `yaml:"dropped_columns"`
			Files []struct {
				StoredItemID int            `yaml:"stored_item_id"`
				At           string         `yaml:"at"`
				Columns      map[string]int `yaml:"columns"`
			} `yaml:"files"`
			FileCount        *int              `yaml:"file_count"`
			Acknowledged     map[string]string `yaml:"acknowledged"`
			StoppedIgnoring  map[string]string `yaml:"stopped_ignoring"`
			RestoreRequested map[string]string `yaml:"restore_requested"`
			Unhidden         map[string]string `yaml:"unhidden"`
		} `yaml:"body"`
	} `yaml:"spec"`
}

// describeDroppedColumn describes a in YAML or JSON at the default verbosity
// and at -v, decoding each into a droppedColumnDoc.
func describeDroppedColumn(t *testing.T, a alerts.AlertFull, check func(t *testing.T, doc droppedColumnDoc, out string)) {
	t.Helper()
	for _, args := range [][]string{
		{"describe", "alert", "1"},
		{"describe", "alert", "1", "-v"},
		{"describe", "alert", "1", "-o", "json"},
		{"describe", "alert", "1", "-o", "json", "-v"},
	} {
		t.Run(strings.Join(args[3:], " "), func(t *testing.T) {
			out := runDescribeAlert(t, a, args...)
			var doc droppedColumnDoc
			if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			check(t, doc, out)
		})
	}
}

func TestDescribeAlertShowsTheDroppedColumnBody(t *testing.T) {
	describeDroppedColumn(t, droppedColumnAlert(t, `{}`), func(t *testing.T, doc droppedColumnDoc, out string) {
		b := doc.Spec.Body
		if b.Source == nil || b.Source.Kind != "name" || b.Source.Scope != "table" || b.Source.OwnerID != 100 || b.Source.Entry != "fax" {
			t.Errorf("spec.body.source = %+v\n%s", b.Source, out)
		}
		if b.Provenance["origin"] != "unexpected_field_drop" || b.Provenance["added_at"] != "2026-12-01T09:30:00Z" ||
			b.Provenance["added_by_user_id"] != "11111111-2222-3333-4444-555555555555" ||
			b.Provenance["reason"] != "the sender's fax column" {
			t.Errorf("spec.body.provenance = %v\n%s", b.Provenance, out)
		}
		fax := b.DroppedColumns["fax"]
		if len(b.DroppedColumns) != 1 || fax.FieldName != "fax" || fax.Header != "Fax" || fax.Rows != 1500 || fax.Files != 2 {
			t.Errorf("spec.body.dropped_columns = %+v\n%s", b.DroppedColumns, out)
		}
		if len(b.Files) != 2 || b.Files[0].StoredItemID != 77 || b.Files[0].At != "2026-12-14T08:00:00Z" ||
			b.Files[0].Columns["fax"] != 1000 || b.Files[1].StoredItemID != 70 {
			t.Errorf("spec.body.files = %+v, want newest first\n%s", b.Files, out)
		}
		if b.FileCount == nil || *b.FileCount != 2 {
			t.Errorf("spec.body.file_count = %v\n%s", b.FileCount, out)
		}
		for _, undecided := range []string{"acknowledged", "stopped_ignoring", "restore_requested", "unhidden"} {
			if strings.Contains(out, undecided) {
				t.Errorf("an undecided alert shows %s:\n%s", undecided, out)
			}
		}
	})
}

// An intake's column id names its other ids for the same column in
// duplicate_entries, which stop_ignoring_column removes too; a blank header
// of a file that came through no intake has no scope and no duplicates.
func TestDescribeAlertShowsTheDroppedColumnSourceKinds(t *testing.T) {
	for name, tc := range map[string]struct {
		source, kind, scope, entry string
		duplicates                 []string
	}{
		"position": {
			source: `{"kind": "position", "scope": "intake", "owner_id": 51, "entry": "C", "duplicate_entries": ["3", "c"]}`,
			kind:   "position", scope: "intake", entry: "C", duplicates: []string{"3", "c"},
		},
		"blank header": {
			source: `{"kind": "blank_header", "scope": null, "owner_id": 100, "entry": "4"}`,
			kind:   "blank_header", entry: "4",
		},
		"no duplicates": {
			source: `{"kind": "name", "scope": "table", "owner_id": 100, "entry": "fax", "duplicate_entries": []}`,
			kind:   "name", scope: "table", entry: "fax",
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := droppedColumnAlert(t, `{"provenance": null, "source": `+tc.source+`}`)
			describeDroppedColumn(t, a, func(t *testing.T, doc droppedColumnDoc, out string) {
				s := doc.Spec.Body.Source
				if s == nil || s.Kind != tc.kind || s.Scope != tc.scope || s.Entry != tc.entry ||
					strings.Join(s.DuplicateEntries, ",") != strings.Join(tc.duplicates, ",") {
					t.Errorf("spec.body.source = %+v\n%s", s, out)
				}
				if tc.duplicates == nil && strings.Contains(out, "duplicate_entries") {
					t.Errorf("output shows duplicate_entries with none listed:\n%s", out)
				}
			})
		})
	}
}

// Provenance is null when atlas recorded none, and absent from the body of an
// alert raised before it was.
func TestDescribeAlertOmitsAnUnrecordedProvenance(t *testing.T) {
	for name, body := range map[string]string{
		"null":   `{"provenance": null}`,
		"hidden": `{"provenance": null, "source": {"kind": "hidden_column", "scope": null, "owner_id": 100, "entry": "fax"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			describeDroppedColumn(t, droppedColumnAlert(t, body), func(t *testing.T, doc droppedColumnDoc, out string) {
				if strings.Contains(out, "provenance") {
					t.Errorf("output shows an unrecorded provenance:\n%s", out)
				}
				if len(doc.Spec.Body.DroppedColumns) != 1 || doc.Spec.Body.Source == nil {
					t.Errorf("the rest of the body is gone:\n%s", out)
				}
				if name == "hidden" && (doc.Spec.Body.Source.Kind != "hidden_column" || doc.Spec.Body.Source.Scope != "") {
					t.Errorf("spec.body.source = %+v, want a hidden column with no scope\n%s", doc.Spec.Body.Source, out)
				}
			})
		})
	}
	// A provenance with no user and no reason keeps only what it records.
	a := droppedColumnAlert(t, `{"provenance": {"origin": "table_edit", "added_at": "2026-12-01T09:30:00Z", "added_by_user_id": null, "reason": null}}`)
	describeDroppedColumn(t, a, func(t *testing.T, doc droppedColumnDoc, out string) {
		p := doc.Spec.Body.Provenance
		if p["origin"] != "table_edit" || p["added_at"] != "2026-12-01T09:30:00Z" || len(p) != 2 {
			t.Errorf("spec.body.provenance = %v, want origin and added_at only\n%s", p, out)
		}
	})
}

func TestDescribeAlertShowsEachPastDroppedColumnDecision(t *testing.T) {
	const decision = `{"by": "99999999-8888-7777-6666-555555555555", "at": "2026-12-15T10:00:00+00:00"}`
	for _, key := range []string{"acknowledged", "stopped_ignoring", "restore_requested", "unhidden"} {
		t.Run(key, func(t *testing.T) {
			a := droppedColumnAlert(t, `{"`+key+`": `+decision+`}`)
			resolved := true
			a.Resolved = &resolved
			describeDroppedColumn(t, a, func(t *testing.T, doc droppedColumnDoc, out string) {
				got := map[string]map[string]string{
					"acknowledged":      doc.Spec.Body.Acknowledged,
					"stopped_ignoring":  doc.Spec.Body.StoppedIgnoring,
					"restore_requested": doc.Spec.Body.RestoreRequested,
					"unhidden":          doc.Spec.Body.Unhidden,
				}
				for name, d := range got {
					if name != key {
						if d != nil {
							t.Errorf("spec.body.%s = %v, want absent\n%s", name, d, out)
						}
						continue
					}
					if d["by"] != "99999999-8888-7777-6666-555555555555" || d["at"] != "2026-12-15T10:00:00Z" {
						t.Errorf("spec.body.%s = %v\n%s", name, d, out)
					}
				}
			})
		})
	}
}

// The table view carries the body as one JSON cell, like every other body.
func TestDescribeAlertTableShowsTheDroppedColumnBody(t *testing.T) {
	a := droppedColumnAlert(t, `{"acknowledged": {"by": "99999999-8888-7777-6666-555555555555", "at": "2026-12-15T10:00:00Z"}}`)
	for _, verbosity := range []string{"-v=0", "-v=1"} {
		out := runDescribeAlert(t, a, "describe", "alert", "1", verbosity, "-o", "table", "--max-column-width", "4000")
		for _, want := range []string{
			`"dropped_columns":{"fax":{"field_name":"fax","header":"Fax","rows":1500,"files":2}}`,
			`"file_count":2`,
			`"provenance":{"origin":"unexpected_field_drop","added_at":"2026-12-01T09:30:00Z"`,
			`"acknowledged":{"by":"99999999-8888-7777-6666-555555555555","at":"2026-12-15T10:00:00Z"}`,
			`"source":{"kind":"name","scope":"table","owner_id":100,"entry":"fax"}`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%s table lacks %s:\n%s", verbosity, want, out)
			}
		}
	}
}
