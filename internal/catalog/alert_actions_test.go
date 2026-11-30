package catalog_test

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/api"
)

const (
	parameterlessClaim = "Verified parameterless today, including:"
	needsInputClaim    = "Verified to need input today, including:"
)

var backticked = regexp.MustCompile("`([a-z][a-z0-9_]*)`")

// TestAlertPageActionClaimsMatchSpec pins pages/alert.md's two lists of action
// names to the field contract of each severity that defines the action.
//
// It exists because the page got one wrong and nothing caught it: gotcha 4
// offered "an Excel sheet choice" as an example of an action --action cannot
// drive, but choose_excel_sheet takes no fields at all — it is a redirect to
// the dataset's multiple_sheets_found alert, where the sheet is chosen with
// proceed_with_sheet_name, which *is* parameterised. A [backend] gotcha can
// rot silently; this one now cannot.
func TestAlertPageActionClaimsMatchSpec(t *testing.T) {
	raw, err := os.ReadFile("../resources/pages/alert.md")
	if err != nil {
		t.Fatalf("read alert.md: %v", err)
	}

	checks := []struct {
		claim          string
		wantNeedsInput bool
	}{
		{parameterlessClaim, false},
		{needsInputClaim, true},
	}
	for _, c := range checks {
		names := claimedActions(t, string(raw), c.claim)
		if len(names) == 0 {
			t.Errorf("alert.md has no line containing %q with backticked action names after it", c.claim)
			continue
		}
		for _, name := range names {
			defined := false
			for _, severity := range []api.IssueSeverity{api.IssueSeverityBlocker, api.IssueSeverityWarning} {
				if _, ok := contractFor(severity)[name]; !ok {
					continue
				}
				defined = true
				fields := api.ActionFieldsFor(severity, name)
				if fields.NeedsInput() != c.wantNeedsInput {
					t.Errorf("alert.md lists %q after %q, but on a %s NeedsInput() = %v (required %v, one_of %v)",
						name, c.claim, severity, fields.NeedsInput(), fields.Required, fields.OneOf)
				}
			}
			if !defined {
				t.Errorf("alert.md names %q after %q, but the spec defines no such action", name, c.claim)
			}
		}
	}
}

// claimedActions returns the backticked identifiers that follow the claim on
// the line that carries it. Page gotchas are one bullet per line, so the line
// is the claim's whole scope.
func claimedActions(t *testing.T, page, claim string) []string {
	t.Helper()
	for _, line := range strings.Split(page, "\n") {
		i := strings.Index(line, claim)
		if i < 0 {
			continue
		}
		var names []string
		for _, m := range backticked.FindAllStringSubmatch(line[i+len(claim):], -1) {
			names = append(names, m[1])
		}
		return names
	}
	return nil
}

// contractFor is the generated field contract map of severity.
func contractFor(severity api.IssueSeverity) map[string]api.ActionFields {
	if severity == api.IssueSeverityWarning {
		return api.WarningActionFields
	}
	return api.AlertActionFields
}

// TestBlockerActionContractNeverRefusesAWarningManifest pins what lets
// AlertResolutionSpec.Validate run the blocker contract on an -f document
// before the issue, and so its severity, is known: for every warning action
// the blocker contract accepts every field the warning one does and requires
// nothing the warning one does not. ValidateFor applies the warning contract
// once the issue is fetched.
func TestBlockerActionContractNeverRefusesAWarningManifest(t *testing.T) {
	for action, warning := range api.WarningActionFields {
		blocker, ok := api.AlertActionFields[action]
		if !ok {
			t.Errorf("warning action %q has no blocker contract, so Validate refuses any field it reads", action)
			continue
		}
		read := slices.Concat(warning.Required, warning.Optional)
		for _, group := range warning.OneOf {
			read = append(read, group...)
		}
		for _, field := range read {
			if !blocker.Accepts(field) {
				t.Errorf("%s: the warning contract reads %s and the blocker one does not", action, field)
			}
		}
		for _, field := range blocker.Required {
			if !slices.Contains(warning.Required, field) {
				t.Errorf("%s: the blocker contract requires %s and the warning one does not", action, field)
			}
		}
		for _, group := range blocker.OneOf {
			if !slices.ContainsFunc(warning.OneOf, func(g []string) bool { return slices.Equal(g, group) }) {
				t.Errorf("%s: the blocker contract's one-of group %v is not the warning one's", action, group)
			}
		}
	}
}
