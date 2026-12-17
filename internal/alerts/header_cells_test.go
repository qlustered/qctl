package alerts

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/api"
	"gopkg.in/yaml.v3"
)

// headerCellAlert is an open header_cell_not_found alert on cloud source 5
// offering actions, whose body names one label per failure reason, out of
// lexical order, as atlas locate_header_cells writes it.
func headerCellAlert(actions ...api.AlertAction) *AlertFull {
	a := alertOffering(actions...)
	a.ID = 9
	a.IssueType = api.AlertTypeHeaderCellNotFound
	a.Body = &api.AlertBodySchema{HeaderCellFailures: &[]api.HeaderCellFailureSchema{
		{Label: "Region:", Reason: api.HeaderCellFailureSchemaReasonNoValue},
		{Label: "Currency:", Reason: api.HeaderCellFailureSchemaReasonNotFound},
		{Label: "Reporting period", Reason: api.HeaderCellFailureSchemaReasonRepeated},
	}}
	return a
}

var wantHeaderCellFailures = []HeaderCellFailureInfo{
	{Label: "Region:", Reason: "no_value"},
	{Label: "Currency:", Reason: "not_found"},
	{Label: "Reporting period", Reason: "repeated"},
}

// The failures say why the file was not read, so describe shows them at the
// default tier, and -v keeps them, in the server's order.
func TestHeaderCellFailuresAreShownAtEveryVerbosityInOrder(t *testing.T) {
	a := headerCellAlert(api.AlertActionTryAgain)
	for _, verbosity := range []int{0, 1} {
		body := APIResponseToManifest(a, nil, verbosity).Spec.Body
		if body == nil || !slices.Equal(body.HeaderCellFailures, wantHeaderCellFailures) {
			t.Errorf("verbosity %d: body = %#v, want header_cell_failures %v", verbosity, body, wantHeaderCellFailures)
		}
	}
}

// Both encoders write the list under its wire key with each item's label and
// reason, in order.
func TestHeaderCellFailuresEncodeUnderTheWireKey(t *testing.T) {
	manifest := APIResponseToManifest(headerCellAlert(api.AlertActionTryAgain), nil, 0)
	type doc struct {
		Spec struct {
			Body struct {
				HeaderCellFailures []map[string]string `yaml:"header_cell_failures" json:"header_cell_failures"`
			} `yaml:"body" json:"body"`
		} `yaml:"spec" json:"spec"`
	}
	want := []map[string]string{
		{"label": "Region:", "reason": "no_value"},
		{"label": "Currency:", "reason": "not_found"},
		{"label": "Reporting period", "reason": "repeated"},
	}
	for name, codec := range map[string]struct {
		marshal   func(any) ([]byte, error)
		unmarshal func([]byte, any) error
	}{
		"json": {json.Marshal, json.Unmarshal},
		"yaml": {yaml.Marshal, yaml.Unmarshal},
	} {
		raw, err := codec.marshal(manifest)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var got doc
		if err := codec.unmarshal(raw, &got); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, raw)
		}
		if !slices.EqualFunc(got.Spec.Body.HeaderCellFailures, want, func(a, b map[string]string) bool {
			return a["label"] == b["label"] && a["reason"] == b["reason"] && len(a) == len(b)
		}) {
			t.Errorf("%s: header_cell_failures = %v, want %v\n%s", name, got.Spec.Body.HeaderCellFailures, want, raw)
		}
	}
}

// Another alert type's body carries the field null or not at all, and an
// empty list says nothing either; none adds a key, a body or a section.
func TestHeaderCellFailuresAbsentPrintNothing(t *testing.T) {
	for name, wire := range map[string]string{
		"no body":    "",
		"absent":     `{"period_key":"2026-06"}`,
		"null":       `{"period_key":"2026-06","header_cell_failures":null}`,
		"empty list": `{"header_cell_failures":[]}`,
	} {
		a := alertOffering(api.AlertActionTryAgain)
		a.Body = nil
		if wire != "" {
			a.Body = &api.AlertBodySchema{}
			if err := json.Unmarshal([]byte(wire), a.Body); err != nil {
				t.Fatal(err)
			}
		}
		for _, verbosity := range []int{0, 1} {
			raw, err := json.Marshal(APIResponseToManifest(a, nil, verbosity))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), "header_cell_failures") {
				t.Errorf("%s, verbosity %d: JSON carries the key:\n%s", name, verbosity, raw)
			}
		}
		if name == "empty list" {
			if body := APIResponseToManifest(a, nil, 0).Spec.Body; body != nil {
				t.Errorf("%s: default-tier body = %#v, want none", name, body)
			}
		}
		if got := RenderHeaderCellsPlain(a); got != "" {
			t.Errorf("%s: HEADER CELLS section = %q, want none", name, got)
		}
		if out := RenderNextActionsPlain(a, noTerminal); strings.Contains(out, "header_cells") {
			t.Errorf("%s: NEXT ACTIONS names header_cells:\n%s", name, out)
		}
	}
}

// The section names every failing label with its reason in plain English, in
// the server's order, plainly and as YAML comments.
func TestHeaderCellsSectionExplainsEachReasonInOrder(t *testing.T) {
	a := headerCellAlert(api.AlertActionTryAgain)
	want := "\nHEADER CELLS\n" +
		"  \"Region:\" no value: no cell right of the label holds a value\n" +
		"  \"Currency:\" not found: no cell above the data table holds the label\n" +
		"  \"Reporting period\" repeated: the label has a value in more than one place\n"
	if got := RenderHeaderCellsPlain(a); got != want {
		t.Errorf("RenderHeaderCellsPlain =\n%s\nwant\n%s", got, want)
	}
	commented := RenderHeaderCells(a)
	for _, line := range strings.Split(strings.TrimSpace(commented), "\n") {
		if line != "" && !strings.HasPrefix(line, "#") {
			t.Errorf("RenderHeaderCells line %q is not a comment:\n%s", line, commented)
		}
	}

	// A reason the client does not know yet is printed as sent.
	a.Body.HeaderCellFailures = &[]api.HeaderCellFailureSchema{{Label: "Plant", Reason: "ambiguous"}}
	if got := RenderHeaderCellsPlain(a); !strings.Contains(got, "  \"Plant\" ambiguous\n") {
		t.Errorf("unknown reason rendered as:\n%s", got)
	}
}

// NEXT ACTIONS offers only what the alert's own list names: atlas declares
// trash_file and try_again for the type, and the live list can carry either
// alone. The route to the cloud source's header_cells is there either way.
func TestHeaderCellNextActionsFollowTheLiveActionList(t *testing.T) {
	route := "the labels are the cloud source's spec.header_cells: qctl get cloud-source 5 -o yaml > cloud-source.yaml\n" +
		"  correct them there and run qctl apply -f cloud-source.yaml, or have the file corrected\n"
	for _, tc := range []struct {
		name    string
		offered api.AlertAction
		absent  string
	}{
		{"try_again only", api.AlertActionTryAgain, "trash_file"},
		{"trash_file only", api.AlertActionTrashFile, "try_again"},
	} {
		out := RenderNextActionsPlain(headerCellAlert(tc.offered), noTerminal)
		if !strings.Contains(out, "  qctl alert resolve 9 --action "+string(tc.offered)) {
			t.Errorf("%s: footer lacks the offered action:\n%s", tc.name, out)
		}
		if strings.Contains(out, tc.absent) {
			t.Errorf("%s: footer offers %s, which the alert does not list:\n%s", tc.name, tc.absent, out)
		}
		if !strings.Contains(out, route) {
			t.Errorf("%s: footer lacks the header_cells route:\n%s", tc.name, out)
		}
	}

	// With nothing offered, the route is still printed.
	a := headerCellAlert()
	a.DataSourceModelID = nil
	out := RenderNextActionsPlain(a, noTerminal)
	if !strings.Contains(out, "qctl get cloud-source <cloud-source-id> -o yaml") || strings.Contains(out, "--action") {
		t.Errorf("actionless footer =\n%s", out)
	}
}
