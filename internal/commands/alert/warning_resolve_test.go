package alert

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
	pkgmanifest "github.com/qlustered/qctl/internal/pkg/manifest"
	"github.com/qlustered/qctl/internal/testutil"
)

// ruleWarning is an open rule_validation warning on table 42 whose rule
// writes region, offering the two row actions and map_value.
func ruleWarning() alerts.AlertFull {
	resolved := false
	actions := []api.AlertAction{
		api.AlertActionIgnoreRuleForRow, api.AlertActionOverwriteRuleOutputs, api.AlertActionMapValue,
		api.AlertActionIgnoreIssueForValue,
	}
	outputs := []string{"region"}
	source := 7
	rule := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	return alerts.AlertFull{
		ID:                9,
		DatasetID:         42,
		DatasetName:       "orders",
		IssueType:         api.AlertTypeRuleValidation,
		Severity:          api.IssueSeverityWarning,
		Resolved:          &resolved,
		AlertActionsList:  &actions,
		RuleOutputColumns: &outputs,
		DataSourceModelID: &source,
		DatasetRuleID:     &rule,
	}
}

// ruleBlocker is ruleWarning as a blocker, which offers ignore_rule_for_row
// and map_value but not overwrite_rule_outputs.
func ruleBlocker() alerts.AlertFull {
	a := ruleWarning()
	a.Severity = api.IssueSeverityBlocker
	actions := []api.AlertAction{api.AlertActionIgnoreRuleForRow, api.AlertActionMapValue}
	a.AlertActionsList = &actions
	return a
}

// captureResolve registers alert 9 (resolved on its re-read) and a resolve
// route that records each body it is sent.
func captureResolve(t *testing.T, alert alerts.AlertFull) (*[]map[string]any, *int) {
	t.Helper()
	mock := newAlertTestEnv(t)
	gets := 0
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/alerts/9", func(w http.ResponseWriter, _ *http.Request) {
		gets++
		body := alert
		if gets > 1 {
			done := true
			body.Resolved = &done
		}
		testutil.RespondJSON(w, http.StatusOK, body)
	})
	var bodies []map[string]any
	mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/alerts/resolve/9", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode resolve body: %v", err)
		}
		bodies = append(bodies, body)
		testutil.RespondJSON(w, http.StatusOK, api.AlertResolveResponseSchema{})
	})
	return &bodies, &gets
}

func TestWarningResolveSendsTheRowFlags(t *testing.T) {
	bodies, _ := captureResolve(t, ruleWarning())
	out, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "overwrite_rule_outputs",
		"--row-id", "1042", "--row-id", "8", "--row-id", "1042", "--set", "region=EMEA", "--reason", "known account")
	if err != nil {
		t.Fatalf("resolve: %v\n%s", err, out)
	}
	if len(*bodies) != 1 {
		t.Fatalf("resolve requests = %d, want 1", len(*bodies))
	}
	want := map[string]any{
		"action":              "overwrite_rule_outputs",
		"ids":                 []any{float64(1042), float64(8)},
		"field_name_to_value": map[string]any{"region": "EMEA"},
		"reason":              "known account",
	}
	for key, value := range want {
		if got := (*bodies)[0][key]; !reflect.DeepEqual(got, value) {
			t.Errorf("body[%s] = %#v, want %#v", key, got, value)
		}
	}
	for _, line := range []string{
		"qctl get data 42 --is-bad-data --alert-item-id 9",
		"qctl get rule-ignores 42 --cloud-source-id 7 --rule 11111111-1111-1111-1111-111111111111",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("output must point at %q\n%s", line, out)
		}
	}
}

func TestWarningResolveRefusesRowFlagsItCannotSend(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		gets bool // whether the refusal needs the fetched alert
	}{
		{"set on an action without it", []string{"--action", "ignore_rule_for_row", "--row-id", "1", "--set", "region=EMEA"}, false},
		{"a column the rule does not write", []string{"--action", "overwrite_rule_outputs", "--row-id", "1", "--set", "country=FR"}, true},
		{"a missing --row-id", []string{"--action", "ignore_rule_for_row", "--reason", "checked"}, true},
		{"an action needing a manifest", []string{"--action", "map_value"}, true},
		{"an empty --reason", []string{"--action", "ignore_rule_for_row", "--row-id", "1", "--reason", ""}, false},
		{"a bad --set pair", []string{"--action", "overwrite_rule_outputs", "--row-id", "1", "--set", "region"}, false},
		{"with --dry-run", []string{"--action", "ignore_rule_for_row", "--row-id", "1", "--dry-run"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bodies, gets := captureResolve(t, ruleWarning())
			_, err := runAlertCommand(t, append([]string{"alert", "resolve", "9"}, tc.args...)...)
			if code := qerrors.GetExitCode(err); err == nil || code != qerrors.ExitBadUsage {
				t.Fatalf("want exit %d, got %v (exit %d)", qerrors.ExitBadUsage, err, code)
			}
			if len(*bodies) != 0 {
				t.Errorf("resolve requests = %d, want none", len(*bodies))
			}
			if (*gets > 0) != tc.gets {
				t.Errorf("alert reads = %d; a refusal that needs no alert must cost no request", *gets)
			}
		})
	}
}

func TestWarningResolveNamesTheMissingFlag(t *testing.T) {
	captureResolve(t, ruleWarning())
	_, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "overwrite_rule_outputs", "--set", "region=EMEA")
	if code := qerrors.GetExitCode(err); err == nil || code != qerrors.ExitBadUsage {
		t.Fatalf("want exit %d, got %v (exit %d)", qerrors.ExitBadUsage, err, code)
	}
	if !strings.Contains(err.Error(), "--row-id") || !strings.Contains(err.Error(), "qctl alert resolve 9 --action overwrite_rule_outputs") {
		t.Errorf("message must name --row-id and the flag form, got %q", err)
	}
}

// --row-id, --set and --reason are a warning's row-action flags. On a blocker
// they pass only where the blocker's own field contract reads their field.
func TestBlockerResolveTakesRowFlagsOnlyWhereItsContractReadsThem(t *testing.T) {
	t.Run("refused", func(t *testing.T) {
		bodies, _ := captureResolve(t, ruleBlocker())
		_, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "map_value", "--row-id", "1")
		if code := qerrors.GetExitCode(err); err == nil || code != qerrors.ExitBadUsage {
			t.Fatalf("want exit %d, got %v (exit %d)", qerrors.ExitBadUsage, err, code)
		}
		if len(*bodies) != 0 {
			t.Errorf("resolve requests = %d, want none", len(*bodies))
		}
	})
	t.Run("sent", func(t *testing.T) {
		bodies, _ := captureResolve(t, ruleBlocker())
		out, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "ignore_rule_for_row", "--row-id", "1", "--reason", "checked")
		if err != nil {
			t.Fatalf("resolve: %v\n%s", err, out)
		}
		if len(*bodies) != 1 || !reflect.DeepEqual((*bodies)[0]["ids"], []any{float64(1)}) || (*bodies)[0]["reason"] != "checked" {
			t.Errorf("resolve bodies = %#v, want one with ids [1] and the reason", *bodies)
		}
		if strings.Contains(out, "rule-ignores") {
			t.Errorf("the warning row note must not print for a blocker\n%s", out)
		}
	})
}

func TestWarningResolveSaysItsRowsAreReprocessed(t *testing.T) {
	bodies, _ := captureResolve(t, ruleWarning())
	out, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "ignore_issue_for_value")
	if err != nil {
		t.Fatalf("resolve: %v\n%s", err, out)
	}
	if len(*bodies) != 1 {
		t.Fatalf("resolve requests = %d, want 1", len(*bodies))
	}
	if !strings.Contains(out, "alert 9 resolved") || !strings.Contains(out, "qctl get data 42 --is-bad-data") {
		t.Errorf("a resolved warning must say its quarantined rows are reprocessed\n%s", out)
	}
}

func TestWarningResolveFileSendsAnAlertResolution(t *testing.T) {
	bodies, _ := captureResolve(t, ruleWarning())
	path := writeManifest(t, fmt.Sprintf("apiVersion: %s\nkind: %s\nmetadata:\n  id: 9\nspec:\n"+
		"  action: overwrite_rule_outputs\n  ids: [1042]\n  field_name_to_value:\n    region: EMEA\n  reason: known account\n",
		pkgmanifest.APIVersionV1, alerts.AlertResolutionKind))
	out, err := runAlertCommand(t, "alert", "resolve", "-f", path)
	if err != nil {
		t.Fatalf("resolve -f: %v\n%s", err, out)
	}
	if len(*bodies) != 1 {
		t.Fatalf("resolve requests = %d, want 1", len(*bodies))
	}
	body := (*bodies)[0]
	if body["action"] != "overwrite_rule_outputs" || !reflect.DeepEqual(body["ids"], []any{float64(1042)}) ||
		!reflect.DeepEqual(body["field_name_to_value"], map[string]any{"region": "EMEA"}) || body["reason"] != "known account" {
		t.Errorf("resolve body = %#v", body)
	}
}

// The -f path checks a warning's document against the warning contract once
// the alert is fetched: map_value_once is a blocker-only map_value field.
func TestWarningResolveFileAppliesTheWarningContract(t *testing.T) {
	for _, tc := range []struct{ name, spec string }{
		{"a blocker-only field", "  action: map_value\n  new_value: x\n  map_value_once: true\n"},
		{"a column the rule does not write", "  action: overwrite_rule_outputs\n  ids: [1]\n  field_name_to_value:\n    country: FR\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bodies, gets := captureResolve(t, ruleWarning())
			path := writeManifest(t, fmt.Sprintf("apiVersion: %s\nkind: %s\nmetadata:\n  id: 9\nspec:\n%s",
				pkgmanifest.APIVersionV1, alerts.AlertResolutionKind, tc.spec))
			_, err := runAlertCommand(t, "alert", "resolve", "-f", path)
			if code := qerrors.GetExitCode(err); err == nil || code != qerrors.ExitBadUsage {
				t.Fatalf("want exit %d, got %v (exit %d)", qerrors.ExitBadUsage, err, code)
			}
			if *gets != 1 || len(*bodies) != 0 {
				t.Errorf("alert reads = %d, resolve requests = %d; want the one read and no resolve", *gets, len(*bodies))
			}
		})
	}
}

func TestResolveRefusesRowFlagsWithAFile(t *testing.T) {
	path := writeManifest(t, "apiVersion: qluster.ai/v1\nkind: AlertResolution\nmetadata:\n  id: 9\nspec:\n  action: ignore_rule_for_row\n  ids: [1]\n")
	for _, flag := range [][]string{{"--row-id", "1"}, {"--set", "region=EMEA"}, {"--reason", "why"}} {
		_, err := runAlertCommand(t, append([]string{"alert", "resolve", "-f", path}, flag...)...)
		if code := qerrors.GetExitCode(err); err == nil || code != qerrors.ExitBadUsage {
			t.Errorf("%s with -f: want exit %d, got %v (exit %d)", flag[0], qerrors.ExitBadUsage, err, code)
		}
	}
}

func TestProposeTakesNoRowFlags(t *testing.T) {
	cmd := newProposeCommand()
	for _, flag := range []string{"row-id", "set", "reason"} {
		if cmd.Flags().Lookup(flag) != nil {
			t.Errorf("alert propose must not register --%s: a warning's propose supplies no field by flag", flag)
		}
	}
}

// A warning's propose takes no field flags, so a change review refusal of a
// row action points at the manifest form rather than an --action line.
func TestWarningResolveChangeReviewPointsAtTheManifest(t *testing.T) {
	mock := newAlertTestEnv(t)
	registerGetAlert(mock, ruleWarning())
	registerChangeReview403(mock, "CHANGE_PROPOSAL_REQUIRED",
		`{"operation":"alert_resolve","verb":"resolve","denied_keys":[["ignore_rule_for_row"]]}`)
	_, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "ignore_rule_for_row", "--row-id", "1")
	if err == nil {
		t.Fatal("want the 403")
	}
	if code := qerrors.GetExitCode(err); code != qerrors.ExitUnauthorized {
		t.Errorf("exit code = %d, want %d", code, qerrors.ExitUnauthorized)
	}
	if !strings.Contains(err.Error(), "`qctl alert propose 9 --action ignore_rule_for_row --dry-run` writes one") {
		t.Errorf("want the manifest form of the propose, got %v", err)
	}
	if strings.Contains(err.Error(), "`qctl alert propose 9 --action ignore_rule_for_row`;") {
		t.Errorf("a warning's propose cannot supply ids by flag, got %v", err)
	}
}
