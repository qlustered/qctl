package alerts

import (
	"slices"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/datasets"
	qerrors "github.com/qlustered/qctl/internal/errors"
)

// droppingHeldAlert is open preload_check_held alert 12 offering
// drop_columns_no_longer_sent, whose missing_required_columns findings name
// fax and pager; a missing_rule_columns finding names region.
func droppingHeldAlert() *AlertFull {
	resolved := false
	actions := []api.AlertAction{api.AlertActionDropColumnsNoLongerSent, api.AlertActionReleaseHeldFile}
	findings := []api.PreloadCheckFinding{
		{Reason: api.MissingRequiredColumns, MissingColumns: &[]string{"pager", "fax"}},
		{Reason: api.MissingRuleColumns, MissingColumns: &[]string{"region"}},
		{Reason: api.MissingRequiredColumns, MissingColumns: &[]string{"fax"}},
	}
	return &AlertFull{
		ID: 12, DatasetID: 42, IssueType: api.AlertTypePreloadCheckHeld, Severity: api.IssueSeverityBlocker,
		Resolved: &resolved, AlertActionsList: &actions, Body: &api.AlertBodySchema{Findings: &findings},
	}
}

const dropSpec = "spec: {action: drop_columns_no_longer_sent, columns: [fax], reason: sender stopped, future_files_policy: keep_out}"

func TestDropColumnsCarriesItsThreeFields(t *testing.T) {
	res, err := ParseResolution([]byte(dropSpec))
	if err != nil {
		t.Fatalf("ParseResolution: %v", err)
	}
	if err := res.Spec.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if err := res.Spec.ValidateFor(droppingHeldAlert()); err != nil {
		t.Fatalf("ValidateFor: %v", err)
	}
	req := res.Spec.ToRequest()
	if req.Columns == nil || !slices.Equal(*req.Columns, []string{"fax"}) {
		t.Errorf("columns = %v, want [fax]", req.Columns)
	}
	if req.FutureFilesPolicy == nil || *req.FutureFilesPolicy != api.FutureFilesPolicyKeepOut {
		t.Errorf("future_files_policy = %v, want keep_out", req.FutureFilesPolicy)
	}
	if req.Reason == nil || *req.Reason != "sender stopped" {
		t.Errorf("reason = %v, want sender stopped", req.Reason)
	}
}

func TestDropColumnsIsRefusedBeforeSendingAtExitTwo(t *testing.T) {
	for name, doc := range map[string]string{
		"no columns":                "spec: {action: drop_columns_no_longer_sent, reason: r, future_files_policy: ask}",
		"empty columns":             "spec: {action: drop_columns_no_longer_sent, columns: [], reason: r, future_files_policy: ask}",
		"no reason":                 "spec: {action: drop_columns_no_longer_sent, columns: [fax], future_files_policy: ask}",
		"blank reason":              "spec: {action: drop_columns_no_longer_sent, columns: [fax], reason: \"  \", future_files_policy: ask}",
		"empty reason":              "spec: {action: drop_columns_no_longer_sent, columns: [fax], reason: \"\", future_files_policy: ask}",
		"no policy":                 "spec: {action: drop_columns_no_longer_sent, columns: [fax], reason: r}",
		"repeated column":           "spec: {action: drop_columns_no_longer_sent, columns: [fax, pager, fax], reason: r, future_files_policy: ask}",
		"invalid policy":            "spec: {action: drop_columns_no_longer_sent, columns: [fax], reason: r, future_files_policy: drop}",
		"columns on another action": "spec: {action: release_held_file, columns: [fax]}",
		"policy on another action":  "spec: {action: release_held_file, future_files_policy: ask}",
	} {
		res, err := ParseResolution([]byte(doc))
		if err == nil {
			err = res.Spec.Validate()
		}
		if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
			t.Errorf("%s: exit = %d (%v), want 2", name, code, err)
		}
	}
}

func TestDropReasonLengthIsCountedInCharacters(t *testing.T) {
	limit := datasets.ColumnDeletionReasonMaxLength
	if err := CheckDropReason("--reason", strings.Repeat("é", limit)); err != nil {
		t.Errorf("a reason of %d characters was refused: %v", limit, err)
	}
	err := CheckDropReason("--reason", strings.Repeat("é", limit+1))
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Errorf("a reason of %d characters: exit = %d (%v), want 2", limit+1, code, err)
	}
}

func TestMissingRequiredColumnsIsTheUnionOfThoseFindings(t *testing.T) {
	got, ok := MissingRequiredColumns(droppingHeldAlert())
	if !ok || !slices.Equal(got, []string{"fax", "pager"}) {
		t.Errorf("MissingRequiredColumns = %v, %v; want [fax pager], true", got, ok)
	}
	if _, ok := MissingRequiredColumns(&AlertFull{}); ok {
		t.Error("an alert with no body reported findings")
	}
}

func TestCheckDroppedColumnsRefusesAColumnNoFindingNames(t *testing.T) {
	action := string(api.AlertActionDropColumnsNoLongerSent)
	a := droppingHeldAlert()
	for _, columns := range [][]string{{"fax"}, {"fax", "pager"}} {
		if err := CheckDroppedColumns(a, action, columns); err != nil {
			t.Errorf("%v: %v", columns, err)
		}
	}
	err := CheckDroppedColumns(a, action, []string{"fax", "region"})
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Fatalf("a missing_rule_columns column: exit = %d (%v), want 2", code, err)
	}
	if !strings.Contains(err.Error(), `"region"`) || !strings.Contains(err.Error(), "fax, pager") {
		t.Errorf("error must name the refused column and the eligible ones: %v", err)
	}

	none := droppingHeldAlert()
	none.Body.Findings = &[]api.PreloadCheckFinding{{Reason: api.MissingRequiredColumns}}
	if code := qerrors.GetExitCode(CheckDroppedColumns(none, action, []string{"fax"})); code != qerrors.ExitBadUsage {
		t.Errorf("no eligible column: exit = %d, want 2", code)
	}

	if err := CheckDroppedColumns(&AlertFull{ID: 12}, action, []string{"fax"}); err != nil {
		t.Errorf("an alert with no findings must be left to the server: %v", err)
	}
	if err := CheckDroppedColumns(a, string(api.AlertActionReleaseHeldFile), []string{"region"}); err != nil {
		t.Errorf("another action: %v", err)
	}
}

func TestValidateForRefusesAnIneligibleColumn(t *testing.T) {
	res, err := ParseResolution([]byte(strings.Replace(dropSpec, "[fax]", "[region]", 1)))
	if err != nil {
		t.Fatalf("ParseResolution: %v", err)
	}
	if code := qerrors.GetExitCode(res.Spec.ValidateFor(droppingHeldAlert())); code != qerrors.ExitBadUsage {
		t.Errorf("exit = %d, want 2", code)
	}
}

// The footer offers drop_columns_no_longer_sent in its flag form, names the
// columns --drop-columns takes, and carries the backend's note.
func TestFooterOffersDropColumnsByFlag(t *testing.T) {
	a := droppingHeldAlert()
	policies := strings.Join(api.EnumValues[api.FutureFilesPolicy](), "|")
	for mode, canPrompt := range terminalModes {
		out := RenderNextActionsPlain(a, canPrompt)
		for _, line := range []string{
			"  qctl alert resolve 12 --action drop_columns_no_longer_sent --drop-columns <column> --reason \"<text>\" " +
				"--future-files-policy <" + policies + ">\n",
			"    --drop-columns takes the columns a missing_required_columns finding names: fax, pager\n",
			"    " + api.AlertActionFields[string(api.AlertActionDropColumnsNoLongerSent)].Note + "\n",
		} {
			if !strings.Contains(out, line) {
				t.Errorf("%s: footer lacks %q:\n%s", mode, line, out)
			}
		}
		if strings.Contains(out, "drop_columns_no_longer_sent --dry-run") {
			t.Errorf("%s: footer sends drop_columns_no_longer_sent to the manifest generator:\n%s", mode, out)
		}
	}
	if NeedsManifest(api.IssueSeverityBlocker, VerbResolve, string(api.AlertActionDropColumnsNoLongerSent)) {
		t.Error("drop_columns_no_longer_sent is flag-drivable on resolve")
	}
}
