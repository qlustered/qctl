package cloud_sources

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	qerrors "github.com/qlustered/qctl/internal/errors"
	pkgmanifest "github.com/qlustered/qctl/internal/pkg/manifest"
	"gopkg.in/yaml.v3"
)

// hcLive is httpLive carrying two header cells.
func hcLive() map[string]any {
	live := httpLive()
	live["header_cells"] = []any{
		map[string]any{"column": "Währung", "label": "Währung:"},
		map[string]any{"column": "Report Date", "label": "Report  date"},
	}
	return live
}

func hcCells(pairs ...string) *[]HeaderCell {
	cells := []HeaderCell{}
	for i := 0; i+1 < len(pairs); i += 2 {
		cells = append(cells, HeaderCell{Label: pairs[i], Column: pairs[i+1]})
	}
	return &cells
}

func TestValidateHeaderCells(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cells *[]HeaderCell
		field string // "" when the list is valid
	}{
		{"empty list", hcCells(), ""},
		{"distinct", hcCells("Currency:", "currency", "Report date", "Report Date (header)"), ""},
		{"a second trailing colon is kept", hcCells("Total:", "a", "Total::", "b"), ""},
		{"a colon inside is kept", hcCells("a:b", "a", "ab", "b"), ""},
		{"blank label", hcCells(" \t", "currency"), "spec.header_cells[0].label"},
		{"empty column", hcCells("Currency", ""), "spec.header_cells[0].column"},
		{"label repeated after normalization", hcCells("Report date", "a", "  REPORT \t DATE : ", "b"), "spec.header_cells[1].label"},
		{"label repeated with its colon dropped", hcCells("Currency", "a", "currency:", "b"), "spec.header_cells[1].label"},
		{"label repeated under full case folding", hcCells("Straße", "a", "STRASSE", "b"), "spec.header_cells[1].label"},
		{"column repeated after trim and case folding", hcCells("a", "Währung", "b", " WÄHRUNG "), "spec.header_cells[1].column"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := validCloudSourceManifest(DataSourceTypeQlusterUI)
			m.Spec.HeaderCells = tc.cells
			errs := m.Validate()
			if tc.field == "" {
				if len(errs) != 0 {
					t.Fatalf("Validate() = %v, want none", errs)
				}
				return
			}
			if len(errs) != 1 || errs[0].Field != tc.field {
				t.Fatalf("Validate() = %v, want one error on %s", errs, tc.field)
			}
		})
	}
}

// A manifest's header cell carries label and column only, in YAML and JSON.
func TestHeaderCellsRefuseAnUnknownKey(t *testing.T) {
	yamlDoc := "apiVersion: qluster.ai/v1\nkind: CloudSource\nmetadata:\n  name: orders\nspec:\n  dataset_id: 42\n  data_source_type: s3\n" +
		"  header_cells:\n    - label: Currency\n      column: currency\n      row: 3\n"
	jsonDoc := `{"apiVersion":"qluster.ai/v1","kind":"CloudSource","metadata":{"name":"orders"},` +
		`"spec":{"dataset_id":42,"data_source_type":"s3","header_cells":[{"label":"Currency","column":"currency","row":3}]}}`
	for name, doc := range map[string]string{"yaml": yamlDoc, "json": jsonDoc} {
		t.Run(name, func(t *testing.T) {
			var m CloudSourceManifest
			err := pkgmanifest.StrictUnmarshal([]byte(doc), &m)
			if err == nil || !strings.Contains(err.Error(), "row") {
				t.Fatalf("StrictUnmarshal = %v, want it to refuse row", err)
			}
		})
	}
}

// A YAML null item is refused rather than dropped, and a JSON one is a blank
// cell.
func TestHeaderCellsRefuseANullItem(t *testing.T) {
	const head = "apiVersion: qluster.ai/v1\nkind: CloudSource\nmetadata:\n  name: orders\nspec:\n  dataset_id: 42\n  data_source_type: gs\n  gs_bucket: b\n"
	var m CloudSourceManifest
	if err := pkgmanifest.StrictUnmarshal([]byte(head+"  header_cells: [~]\n"), &m); err == nil {
		t.Errorf("YAML [~] decoded as %v, want a refusal", m.Spec.HeaderCells)
	}
	jsonDoc := `{"apiVersion":"qluster.ai/v1","kind":"CloudSource","metadata":{"name":"orders"},` +
		`"spec":{"dataset_id":42,"data_source_type":"gs","gs_bucket":"b","header_cells":[null]}}`
	m = CloudSourceManifest{}
	if err := pkgmanifest.StrictUnmarshal([]byte(jsonDoc), &m); err != nil {
		t.Fatal(err)
	}
	if errs := m.Validate(); len(errs) == 0 || errs[0].Field != "spec.header_cells[0].label" {
		t.Errorf("Validate() = %v, want a blank label", errs)
	}
}

// apply and diff refuse an invalid list with exit 2 before any write.
func TestApplyHTTPRefusesInvalidHeaderCellsBeforeAnyWrite(t *testing.T) {
	for name, cells := range map[string]*[]HeaderCell{
		"blank":     hcCells("Currency", " "),
		"duplicate": hcCells("Currency", "a", "currency:", "b"),
	} {
		t.Run(name, func(t *testing.T) {
			c, mock, writes := httpServer(t, hcLive(), http.StatusOK, `{}`)
			m := httpManifest()
			m.Spec.HeaderCells = cells
			_, err := c.PrepareApply("tok", m)
			if qerrors.GetExitCode(err) != qerrors.ExitBadUsage {
				t.Fatalf("exit = %d, want 2: %v", qerrors.GetExitCode(err), err)
			}
			if !strings.Contains(err.Error(), "spec.header_cells[") {
				t.Errorf("err = %v, want it to name the item", err)
			}
			if len(mock.Requests()) != 0 || len(*writes) != 0 {
				t.Errorf("requests = %v, want none", mock.Requests())
			}
		})
	}
}

// An update leaves header_cells alone when the manifest leaves it out or
// writes null, sends [] for an empty list, and sends a reordered list in the
// manifest's order.
func TestApplyHTTPHeaderCellsUpdate(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cells *[]HeaderCell
		want  string // the PATCH's header_cells; "" for no request
	}{
		{name: "omitted keeps the stored list"},
		{name: "unchanged sends nothing", cells: hcCells("Währung:", "Währung", "Report  date", "Report Date")},
		{name: "empty list clears", cells: hcCells(), want: `[]`},
		{
			name:  "reordered list is sent in order",
			cells: hcCells("Report  date", "Report Date", "Währung:", "Währung"),
			want:  `[{"label":"Report  date","column":"Report Date"},{"label":"Währung:","column":"Währung"}]`,
		},
		{
			name:  "an added cell is sent with the others",
			cells: hcCells("Währung:", "Währung", "Report  date", "Report Date", "Region", "region"),
			want:  `[{"label":"Währung:","column":"Währung"},{"label":"Report  date","column":"Report Date"},{"label":"Region","column":"region"}]`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, mock, writes := httpServer(t, hcLive(), http.StatusOK, `{"id":7,"name":"orders-s3"}`)
			m := httpManifest()
			m.Spec.HeaderCells = tc.cells
			plan := httpPrepare(t, c, mock, m)
			if _, err := c.ApplyPrepared("tok", plan); err != nil {
				t.Fatalf("ApplyPrepared: %v", err)
			}
			if tc.want == "" {
				if len(*writes) != 0 {
					t.Fatalf("sent %s, want nothing", (*writes)[0])
				}
				return
			}
			if len(*writes) != 1 {
				t.Fatalf("sent %d writes, want 1", len(*writes))
			}
			httpRequireBody(t, "PATCH", (*writes)[0], map[string]string{"id": "7", "version_id": "17", "header_cells": tc.want})
			got := bodyMembers(t, "PATCH", (*writes)[0])["header_cells"]
			if !hcSameOrder(t, got, tc.want) {
				t.Errorf("PATCH header_cells = %s, want %s in that order", got, tc.want)
			}
		})
	}
}

// hcSameOrder reports whether the header cell lists got and want hold the
// same cells in the same order.
func hcSameOrder(t *testing.T, got json.RawMessage, want string) bool {
	t.Helper()
	var a, b []HeaderCell
	if err := json.Unmarshal(got, &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatal(err)
	}
	return slices.Equal(a, b)
}

// A create sends the manifest's header cells in order, and no header_cells
// when the manifest leaves it out.
func TestApplyHTTPCreateSendsHeaderCells(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cells *[]HeaderCell
		want  string
	}{
		{name: "omitted"},
		{name: "empty", cells: hcCells(), want: `[]`},
		{name: "ordered", cells: hcCells("Zone", "zone", "Amount", "amount"), want: `[{"label":"Zone","column":"zone"},{"label":"Amount","column":"amount"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, mock, writes := httpServer(t, nil, http.StatusOK, `{"id":8,"name":"orders-s3"}`)
			m := httpManifest()
			m.Spec.HeaderCells = tc.cells
			plan := httpPrepare(t, c, mock, m)
			if _, err := c.ApplyPrepared("tok", plan); err != nil {
				t.Fatalf("ApplyPrepared: %v", err)
			}
			got, ok := bodyMembers(t, "POST", (*writes)[0])["header_cells"]
			if tc.want == "" {
				if ok {
					t.Errorf("POST carries header_cells = %s", got)
				}
				return
			}
			if !ok || !hcSameOrder(t, got, tc.want) {
				t.Errorf("POST header_cells = %s, want %s", got, tc.want)
			}
		})
	}
}

// get cloud-source -o yaml and -o json print the same nested objects, keyed
// label and column, in the read's order, and each parses back to them.
func TestHeaderCellsExportJSONYAMLParity(t *testing.T) {
	c, _ := rtServe(t, rtEncodeBody(t, rtLiveBody(DataSourceTypeS3)))
	m := rtExport(t, c)
	want := []map[string]string{
		{"label": "Währung:", "column": "Währung"},
		{"label": "Report  date", "column": "Report Date"},
	}
	for _, format := range []string{"yaml", "json"} {
		t.Run(format, func(t *testing.T) {
			text := rtEncode(t, format, m)
			var doc struct {
				Spec struct {
					HeaderCells []map[string]string `yaml:"header_cells" json:"header_cells"`
				} `yaml:"spec" json:"spec"`
			}
			var err error
			if format == "json" {
				err = json.Unmarshal(text, &doc)
			} else {
				err = yaml.Unmarshal(text, &doc)
			}
			if err != nil {
				t.Fatalf("decode: %v\n%s", err, text)
			}
			if !reflect.DeepEqual(doc.Spec.HeaderCells, want) {
				t.Errorf("spec.header_cells = %v, want %v\n%s", doc.Spec.HeaderCells, want, text)
			}
			parsed := rtParse(t, text)
			if !reflect.DeepEqual(parsed.Spec.HeaderCells, m.Spec.HeaderCells) {
				t.Errorf("parsed header_cells = %v, want %v", parsed.Spec.HeaderCells, m.Spec.HeaderCells)
			}
		})
	}
}

// A source with no header cells exports header_cells: [], which re-applies
// with no change.
func TestEmptyHeaderCellsExportAndReapply(t *testing.T) {
	body := rtLiveBody(DataSourceTypeS3)
	body["header_cells"] = []any{}
	c, _ := rtServe(t, rtEncodeBody(t, body))
	m := rtExport(t, c)
	if m.Spec.HeaderCells == nil || len(*m.Spec.HeaderCells) != 0 {
		t.Fatalf("exported header_cells = %v, want an empty list", m.Spec.HeaderCells)
	}
	plan, err := c.PrepareApply("tok", rtParse(t, rtEncode(t, "yaml", m)))
	if err != nil {
		t.Fatal(err)
	}
	if changes := plan.Changes(); len(changes) != 0 {
		t.Errorf("changes = %s", FormatChanges(changes, "  "))
	}
}

func TestParseCopyFieldsHeaderCells(t *testing.T) {
	const want = `[{"label":"Zone","column":"zone"},{"label":"Amount:","column":"amount"}]`
	for name, value := range map[string]string{
		"yaml flow": `header_cells=[{label: Zone, column: zone}, {label: "Amount:", column: amount}]`,
		"json":      `header-cells=` + want,
		"block":     "header_cells=- label: Zone\n  column: zone\n- label: 'Amount:'\n  column: amount",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ParseCopyFields([]string{value})
			if err != nil {
				t.Fatal(err)
			}
			if string(got["header_cells"]) != want {
				t.Errorf("header_cells = %s, want %s", got["header_cells"], want)
			}
		})
	}
	got, err := ParseCopyFields([]string{"header_cells=[]"})
	if err != nil || string(got["header_cells"]) != `[]` {
		t.Errorf("header_cells=[] = %s, %v; want []", got["header_cells"], err)
	}
}

func TestParseCopyFieldsRefusesInvalidHeaderCells(t *testing.T) {
	for _, tc := range []struct{ name, value, want string }{
		{"blank label", `header_cells=[{label: " ", column: zone}]`, "header_cells[0].label"},
		{"missing column", `header_cells=[{label: Zone}]`, "header_cells[0].column"},
		{"duplicate label", `header_cells=[{label: Zone, column: a}, {label: "zone :", column: b}]`, "header_cells[1].label"},
		{"duplicate column", `header_cells=[{label: A, column: zone}, {label: B, column: " ZONE"}]`, "header_cells[1].column"},
		{"unknown key", `header_cells=[{label: Zone, column: zone, row: 1}]`, "row"},
		{"null element", `header_cells=[null]`, "list of objects"},
		{"JSON null element", `header_cells=[{"label":"Zone","column":"zone"},null]`, "list of objects"},
		{"null", `header_cells=null`, "must not be null"},
		{"not a list", `header_cells={label: Zone, column: zone}`, "cannot unmarshal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseCopyFields([]string{tc.value})
			if qerrors.GetExitCode(err) != qerrors.ExitBadUsage {
				t.Fatalf("exit = %d, want 2: %v", qerrors.GetExitCode(err), err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

// A copy carries the template's header cells unless --set replaces them.
func TestBuildCopyBodyHeaderCells(t *testing.T) {
	var template map[string]any
	if err := json.Unmarshal([]byte(copyBodyTemplate), &template); err != nil {
		t.Fatal(err)
	}
	const stored = `[{"label":"Zone","column":"zone"},{"label":"Amount","column":"amount"}]`
	template["header_cells"] = json.RawMessage(stored)
	raw, err := json.Marshal(template)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		fields map[string]json.RawMessage
		want   string
	}{
		{"template", nil, stored},
		{"replaced", map[string]json.RawMessage{"header_cells": json.RawMessage(`[{"label":"Region","column":"region"}]`)}, `[{"label":"Region","column":"region"}]`},
		{"cleared", map[string]json.RawMessage{"header_cells": json.RawMessage(`[]`)}, `[]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := BuildCopyBody(raw, CopyOverrides{State: "disabled", Fields: tc.fields})
			if err != nil {
				t.Fatal(err)
			}
			got := bodyMembers(t, "POST", body)["header_cells"]
			if !hcSameOrder(t, got, tc.want) {
				t.Errorf("header_cells = %s, want %s", got, tc.want)
			}
		})
	}
}
