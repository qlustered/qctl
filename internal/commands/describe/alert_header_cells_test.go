package describe

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/output"
	"gopkg.in/yaml.v3"
)

// headerCellDescribeAlert is an open header_cell_not_found alert whose live
// action list offers only try_again, with one failing label per reason.
func headerCellDescribeAlert(t *testing.T) alerts.AlertFull {
	t.Helper()
	a := sampleAlertFull()
	a.IssueType = api.AlertTypeHeaderCellNotFound
	list := []api.AlertAction{api.AlertActionTryAgain}
	a.AlertActionsList = &list
	var body api.AlertBodySchema
	if err := json.Unmarshal([]byte(`{"header_cell_failures": [
		{"label": "Region:", "reason": "no_value"},
		{"label": "Currency:", "reason": "not_found"},
		{"label": "Reporting period", "reason": "repeated"}
	], "detected_header_line_no": 4}`), &body); err != nil {
		t.Fatal(err)
	}
	a.Body = &body
	return a
}

const headerCellsSection = "HEADER CELLS\n" +
	"  \"Region:\" no value: no cell right of the label holds a value\n" +
	"  \"Currency:\" not found: no cell above the data table holds the label\n" +
	"  \"Reporting period\" repeated: the label has a value in more than one place\n"

type headerCellDoc struct {
	Spec struct {
		Body struct {
			HeaderCellFailures []struct {
				Label  string `yaml:"label" json:"label"`
				Reason string `yaml:"reason" json:"reason"`
			} `yaml:"header_cell_failures" json:"header_cell_failures"`
		} `yaml:"body" json:"body"`
	} `yaml:"spec" json:"spec"`
}

// assertHeaderCellFailures checks doc lists the three failures in the
// server's order.
func assertHeaderCellFailures(t *testing.T, doc headerCellDoc, out string) {
	t.Helper()
	var got []string
	for _, f := range doc.Spec.Body.HeaderCellFailures {
		got = append(got, f.Label+"="+f.Reason)
	}
	want := "Region:=no_value,Currency:=not_found,Reporting period=repeated"
	if strings.Join(got, ",") != want {
		t.Errorf("spec.body.header_cell_failures = %v, want %s\n%s", got, want, out)
	}
}

// The YAML views carry the list in the document and explain it in a
// commented HEADER CELLS section, at the default tier and with -v.
func TestDescribeAlertExplainsHeaderCellFailuresInYAML(t *testing.T) {
	for _, args := range [][]string{{"describe", "alert", "1"}, {"describe", "alert", "1", "-v"}} {
		out := runDescribeAlert(t, headerCellDescribeAlert(t), args...)
		var doc headerCellDoc
		if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatalf("%v: not YAML: %v\n%s", args, err, out)
		}
		assertHeaderCellFailures(t, doc, out)
		if want := output.YAMLComment(headerCellsSection); !strings.Contains(out, want) {
			t.Errorf("%v: output lacks\n%s\n%s", args, want, out)
		}
		assertOnlyTryAgainIsOffered(t, out)
	}
}

// -o json carries the list and no section; -o table prints the section as
// plain lines.
func TestDescribeAlertHeaderCellFailuresInJSONAndTable(t *testing.T) {
	a := headerCellDescribeAlert(t)
	out := runDescribeAlert(t, a, "describe", "alert", "1", "-o", "json")
	var doc headerCellDoc
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	assertHeaderCellFailures(t, doc, out)
	if strings.Contains(out, "HEADER CELLS") {
		t.Errorf("-o json carries the section:\n%s", out)
	}

	out = runDescribeAlert(t, a, "describe", "alert", "1", "-o", "table", "--max-column-width", "2000")
	if !strings.Contains(out, "\n"+headerCellsSection) || strings.Contains(out, "# HEADER CELLS") {
		t.Errorf("-o table lacks the plain section:\n%s", out)
	}
	assertOnlyTryAgainIsOffered(t, out)
}

// assertOnlyTryAgainIsOffered checks out offers try_again, the one action
// the fixture's live list names, and not trash_file, which the issue type
// also declares.
func assertOnlyTryAgainIsOffered(t *testing.T, out string) {
	t.Helper()
	if !strings.Contains(out, "qctl alert resolve 1 --action try_again") {
		t.Errorf("footer lacks try_again:\n%s", out)
	}
	if strings.Contains(out, "trash_file") {
		t.Errorf("footer offers trash_file, which the alert does not list:\n%s", out)
	}
	if !strings.Contains(out, "the labels are the cloud source's spec.header_cells: qctl get cloud-source 5 -o yaml") {
		t.Errorf("footer lacks the header_cells route:\n%s", out)
	}
}

// Another alert type prints no section.
func TestDescribeAlertPrintsNoHeaderCellsSectionWithoutFailures(t *testing.T) {
	out := runDescribeAlert(t, sampleAlertFullWithActions(), "describe", "alert", "1")
	if strings.Contains(out, "HEADER CELLS") || strings.Contains(out, "header_cell") {
		t.Errorf("output mentions header cells:\n%s", out)
	}
}
