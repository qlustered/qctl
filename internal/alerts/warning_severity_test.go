package alerts

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
)

// ruleWarningOffering is a rule_validation warning on table 42, id 55, whose
// rule reads country and writes region and segment, offering actions.
func ruleWarningOffering(actions ...api.AlertAction) *AlertFull {
	a := alertOffering(actions...)
	a.ID = 55
	a.DatasetID = 42
	a.Severity = api.IssueSeverityWarning
	a.IssueType = api.AlertTypeRuleValidation
	a.IsRowLevel = true
	outputs := []string{"region", "segment"}
	a.RuleOutputColumns = &outputs
	inputs := []string{"country"}
	a.RuleInputColumns = &inputs
	ruleID := uuid.MustParse("aaaa1111-0000-0000-0000-000000000001")
	a.DatasetRuleID = &ruleID
	return a
}

func wantBadUsage(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected a refusal")
	}
	if got := qerrors.GetExitCode(err); got != qerrors.ExitBadUsage {
		t.Errorf("exit code = %d, want %d (%v)", got, qerrors.ExitBadUsage, err)
	}
}

// AlertResolutionSpec.Validate runs before any issue is fetched and checks the
// blocker contract, so it must accept every field the warning contract lets a
// warning action send, and require nothing more.
func TestEveryWarningFieldContractIsWithinTheBlockerOne(t *testing.T) {
	if len(api.WarningActionCatalog.Actions) == 0 {
		t.Fatal("the warning catalog lists no actions, so this test checks nothing")
	}
	for action := range api.WarningActionCatalog.Actions {
		w, b := api.ActionFieldsFor(api.IssueSeverityWarning, action), api.ActionFieldsFor(api.IssueSeverityBlocker, action)
		if !slices.Equal(w.Required, b.Required) {
			t.Errorf("%s: warning requires %v, blocker %v", action, w.Required, b.Required)
		}
		if len(w.OneOf) != len(b.OneOf) {
			t.Errorf("%s: warning one-of %v, blocker %v", action, w.OneOf, b.OneOf)
		}
		for _, name := range w.Optional {
			if !b.Accepts(name) {
				t.Errorf("%s: the blocker contract refuses %s, which a warning may send", action, name)
			}
		}
	}
}

func TestFlagsDependOnSeverityAndVerb(t *testing.T) {
	for _, tc := range []struct {
		severity api.IssueSeverity
		verb     Verb
		field    string
		want     string
	}{
		{api.IssueSeverityBlocker, VerbResolve, "comment", "--comment"},
		{api.IssueSeverityBlocker, VerbPropose, "comment", "--comment"},
		{api.IssueSeverityBlocker, VerbResolve, "ids", "--row-id"},
		{api.IssueSeverityBlocker, VerbResolve, "field_name_to_value", "--set"},
		{api.IssueSeverityBlocker, VerbResolve, "reason", "--reason"},
		{api.IssueSeverityBlocker, VerbPropose, "ids", ""},
		{api.IssueSeverityBlocker, VerbPropose, "field_name_to_value", ""},
		{api.IssueSeverityBlocker, VerbPropose, "reason", ""},
		{api.IssueSeverityBlocker, VerbResolve, "columns", "--drop-columns"},
		{api.IssueSeverityBlocker, VerbResolve, "future_files_policy", "--future-files-policy"},
		{api.IssueSeverityBlocker, VerbPropose, "columns", ""},
		{api.IssueSeverityBlocker, VerbPropose, "future_files_policy", ""},
		{api.IssueSeverityWarning, VerbResolve, "ids", "--row-id"},
		{api.IssueSeverityWarning, VerbResolve, "field_name_to_value", "--set"},
		{api.IssueSeverityWarning, VerbResolve, "reason", "--reason"},
		{api.IssueSeverityWarning, VerbResolve, "comment", ""},
		{api.IssueSeverityWarning, VerbPropose, "ids", ""},
	} {
		if got := FlagFor(tc.severity, tc.verb, tc.field); got != tc.want {
			t.Errorf("FlagFor(%s, %s, %s) = %q, want %q", tc.severity, tc.verb, tc.field, got, tc.want)
		}
	}
	rowAction := string(api.AlertActionIgnoreRuleForRow)
	if NeedsManifest(api.IssueSeverityWarning, VerbResolve, rowAction) {
		t.Error("a warning's ignore_rule_for_row is flag-drivable on resolve")
	}
	if !NeedsManifest(api.IssueSeverityWarning, VerbPropose, rowAction) {
		t.Error("propose supplies no field by flag for a warning")
	}
	if NeedsManifest(api.IssueSeverityBlocker, VerbResolve, rowAction) {
		t.Error("a blocker's ignore_rule_for_row is flag-drivable on resolve")
	}
	if !NeedsManifest(api.IssueSeverityBlocker, VerbPropose, rowAction) {
		t.Error("proposing a blocker's ignore_rule_for_row needs a manifest")
	}
}

func TestFlagFormNamesRequiredFlagsBareAndOptionalOnesBracketed(t *testing.T) {
	a := ruleWarningOffering()
	for action, want := range map[string]string{
		string(api.AlertActionIgnoreRuleForRow): `qctl alert resolve 55 --action ignore_rule_for_row --row-id <id> [--reason "<text>"]`,
		string(api.AlertActionOverwriteRuleOutputs): `qctl alert resolve 55 --action overwrite_rule_outputs --row-id <id> ` +
			`--set <column>=<value> [--reason "<text>"]`,
	} {
		if got := FlagForm(a, action); got != want {
			t.Errorf("FlagForm(%s) = %q, want %q", action, got, want)
		}
	}
}

// The footer lists the two rule review actions of a warning in their flag
// form, names the columns --set takes, and does not send them to the generator.
func TestWarningFooterListsTheRuleReviewActionsInFlagForm(t *testing.T) {
	out := RenderNextActionsPlain(ruleWarningOffering(api.AlertActionIgnoreRuleForRow, api.AlertActionOverwriteRuleOutputs), atTerminal)
	for _, want := range []string{
		"  " + FlagForm(ruleWarningOffering(), string(api.AlertActionIgnoreRuleForRow)) + "\n",
		"  " + FlagForm(ruleWarningOffering(), string(api.AlertActionOverwriteRuleOutputs)) + "\n",
		"--set takes the rule's output columns: region, segment",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("footer lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "--dry-run") {
		t.Errorf("a flag-drivable action was sent to the generator:\n%s", out)
	}
	entry, ok := api.WarningActionCatalog.Entry(string(api.AlertTypeRuleValidation), string(api.AlertActionOverwriteRuleOutputs))
	if !ok {
		t.Fatal("the warning catalog no longer describes rule_validation's overwrite_rule_outputs")
	}
	if !strings.Contains(out, CatalogNote(entry)) {
		t.Errorf("footer lacks the warning catalog's note:\n%s", out)
	}
}

// propose has no value flags for a warning, so a proposing caller gets the
// generator.
func TestWarningFooterKeepsTheGeneratorForAProposal(t *testing.T) {
	a := ruleWarningOffering(api.AlertActionIgnoreRuleForRow)
	a.ActionModes = &map[string]api.ActionMode{string(api.AlertActionIgnoreRuleForRow): api.ActionModePropose}
	out := RenderNextActionsPlain(a, atTerminal)
	if !strings.Contains(out, "qctl alert propose 55 --action ignore_rule_for_row --dry-run\n") {
		t.Errorf("a proposal lost its generator line:\n%s", out)
	}
}

// A warning holds no row, so its footer names the quarantined rows resolving
// republishes instead of the rows a blocker holds.
func TestWarningFooterNamesTheRowsResolvingRepublishes(t *testing.T) {
	out := RenderNextActionsPlain(ruleWarningOffering(api.AlertActionIgnoreRuleForRow), atTerminal)
	if !strings.Contains(out, "resolving republishes this warning's quarantined rows: qctl get data 42 --is-bad-data --alert-item-id 55\n") {
		t.Errorf("footer lacks the republish line:\n%s", out)
	}
	if strings.Contains(out, "rows this alert holds") {
		t.Errorf("a warning's footer claims it holds rows:\n%s", out)
	}

	blocker := ruleWarningOffering(api.AlertActionIgnoreRuleForRow)
	blocker.Severity = api.IssueSeverityBlocker
	out = RenderNextActionsPlain(blocker, atTerminal)
	if !strings.Contains(out, `qctl alert resolve 55 --action ignore_rule_for_row --row-id <id> [--reason "<text>"]`+"\n") {
		t.Errorf("a blocker's ignore_rule_for_row lacks its flag form:\n%s", out)
	}
	if strings.Contains(out, "republishes this warning") || !strings.Contains(out, "rows this alert holds") {
		t.Errorf("a row-level blocker's footer names the rows it holds:\n%s", out)
	}
}

func TestWarningFooterIsEmptyWhenItOffersNothing(t *testing.T) {
	a := ruleWarningOffering()
	if out := RenderNextActionsPlain(a, atTerminal); out != "" {
		t.Errorf("an actionless warning prints a footer:\n%s", out)
	}
	a.IssueType = api.AlertTypeRepeatedKey
	if out := RenderNextActionsPlain(a, atTerminal); out != "" {
		t.Errorf("an actionless duplicate-group warning prints a footer:\n%s", out)
	}
}

// A blocker keeps the backend's own 422 for a parameterised --action; a
// warning refuses it client-side, naming the generator, unless its flags
// supply every input.
func TestCheckFlagActionRefusesAWarningsUnflaggableInput(t *testing.T) {
	mapValue := AlertResolutionSpec{Action: string(api.AlertActionMapValue)}
	blocker := ruleWarningOffering(api.AlertActionMapValue)
	blocker.Severity = api.IssueSeverityBlocker
	if err := CheckFlagAction(blocker, VerbResolve, mapValue); err != nil {
		t.Errorf("a blocker passes unchecked: %v", err)
	}
	wantBadUsage(t, CheckFlagAction(ruleWarningOffering(api.AlertActionMapValue), VerbResolve, mapValue))

	rows := AlertResolutionSpec{Action: string(api.AlertActionIgnoreRuleForRow), IDs: []int{1042}}
	if err := CheckFlagAction(ruleWarningOffering(api.AlertActionIgnoreRuleForRow), VerbResolve, rows); err != nil {
		t.Errorf("flags supply ignore_rule_for_row's ids: %v", err)
	}
	wantBadUsage(t, CheckFlagAction(ruleWarningOffering(api.AlertActionIgnoreRuleForRow), VerbPropose, rows))
	wantBadUsage(t, CheckFlagAction(ruleWarningOffering(api.AlertActionIgnoreRuleForRow), VerbResolve,
		AlertResolutionSpec{Action: string(api.AlertActionIgnoreRuleForRow)}))
}

// map_value_once is in the blocker contract and not in the warning one, so a
// spec carrying it passes Validate and is refused once the warning is fetched.
func TestValidateForAppliesTheFetchedIssuesContract(t *testing.T) {
	value, once := "x", true
	spec := AlertResolutionSpec{Action: string(api.AlertActionMapValue), NewValue: &value, MapValueOnce: &once}
	if err := spec.Validate(); err != nil {
		t.Fatalf("the blocker contract accepts map_value_once: %v", err)
	}
	blocker := ruleWarningOffering(api.AlertActionMapValue)
	blocker.Severity = api.IssueSeverityBlocker
	if err := spec.ValidateFor(blocker); err != nil {
		t.Errorf("a blocker accepts map_value_once: %v", err)
	}
	wantBadUsage(t, spec.ValidateFor(ruleWarningOffering(api.AlertActionMapValue)))
	spec.MapValueOnce = nil
	if err := spec.ValidateFor(ruleWarningOffering(api.AlertActionMapValue)); err != nil {
		t.Errorf("a warning map_value without map_value_once passes: %v", err)
	}
	wantBadUsage(t, AlertResolutionSpec{Action: "map_value"}.ValidateFor(nil))
}

func TestCheckRuleOutputs(t *testing.T) {
	action := string(api.AlertActionOverwriteRuleOutputs)
	a := ruleWarningOffering()
	if err := CheckRuleOutputs(a, action, map[string]string{"region": "EMEA"}); err != nil {
		t.Errorf("an output column passes: %v", err)
	}
	wantBadUsage(t, CheckRuleOutputs(a, action, map[string]string{"region": "EMEA", "country": "DE"}))
	if err := CheckRuleOutputs(a, string(api.AlertActionOverwriteValue), map[string]string{"country": "DE"}); err != nil {
		t.Errorf("another action is not judged: %v", err)
	}
	a.RuleOutputColumns = nil
	if err := CheckRuleOutputs(a, action, map[string]string{"country": "DE"}); err != nil {
		t.Errorf("null rule_output_columns cannot be judged: %v", err)
	}
	a.RuleOutputColumns = &[]string{}
	wantBadUsage(t, CheckRuleOutputs(a, action, map[string]string{"region": "EMEA"}))

	spec := AlertResolutionSpec{Action: action, IDs: []int{1}, FieldNameToValue: map[string]string{"country": "DE"}}
	wantBadUsage(t, spec.ValidateFor(ruleWarningOffering()))
}

func TestWarningSkeletonFollowsTheWarningContract(t *testing.T) {
	a := ruleWarningOffering()
	if out := Skeleton(a, string(api.AlertActionOverwriteRuleOutputs), nil); !strings.Contains(out, "# rule_output_columns: region, segment\n") {
		t.Errorf("skeleton lacks the rule's output columns:\n%s", out)
	}
	if out := Skeleton(a, string(api.AlertActionIgnoreRuleForRow), nil); strings.Contains(out, "rule_output_columns") {
		t.Errorf("ignore_rule_for_row's skeleton names output columns it does not take:\n%s", out)
	}
	if out := Skeleton(a, string(api.AlertActionMapValue), nil); strings.Contains(out, "map_value_once") {
		t.Errorf("a warning's map_value skeleton offers map_value_once:\n%s", out)
	}
	a.Severity = api.IssueSeverityBlocker
	if out := Skeleton(a, string(api.AlertActionMapValue), nil); !strings.Contains(out, "# map_value_once:") {
		t.Errorf("a blocker's map_value skeleton lost map_value_once:\n%s", out)
	}
}

// An actionless warning about a duplicate group routes to the group; with no
// group id in the body, to the search by the warned row.
func TestValidateActionRoutesADuplicateGroupWarningToItsGroup(t *testing.T) {
	a := ruleWarningOffering()
	a.IssueType = api.AlertTypeRepeatedKey
	err := ValidateAction(a, "map_value")
	wantBadUsage(t, err)
	if !strings.Contains(err.Error(), "qctl get duplicate-groups --table-id 42") {
		t.Errorf("refusal does not route to the group: %v", err)
	}
	group := uuid.MustParse("bbbb2222-0000-0000-0000-000000000002")
	a.Body = &api.AlertBodySchema{GroupID: &group}
	err = ValidateAction(a, "map_value")
	wantBadUsage(t, err)
	if !strings.Contains(err.Error(), "qctl describe duplicate-group "+group.String()) {
		t.Errorf("refusal does not name the body's group: %v", err)
	}
}

func TestManifestCarriesSeverityAndRuleColumns(t *testing.T) {
	m := APIResponseToManifest(ruleWarningOffering(), nil, 0)
	if m.Spec.Severity != "warning" {
		t.Errorf("spec.severity = %q, want warning", m.Spec.Severity)
	}
	if !slices.Equal(m.Spec.RuleOutputColumns, []string{"region", "segment"}) || !slices.Equal(m.Spec.RuleInputColumns, []string{"country"}) {
		t.Errorf("rule columns = %v / %v", m.Spec.RuleInputColumns, m.Spec.RuleOutputColumns)
	}
}
