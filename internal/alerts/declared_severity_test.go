package alerts

import (
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/output"
)

// issueWithDeclaredSeverity is an issue of severity whose body carries
// declared as the rule's own severity.
func issueWithDeclaredSeverity(severity, declared api.IssueSeverity) *AlertFull {
	a := sampleAlertFull()
	a.Severity = severity
	a.Body = &api.AlertBodySchema{DeclaredSeverity: &declared}
	return &a
}

// The field is absent on almost every issue -- the backend writes it only when
// the policy changed something -- so silence is the common path and has to be
// exact, not merely short.
func TestDeclaredSeverityNoteIsSilentWhenTheFieldIsAbsent(t *testing.T) {
	empty := api.IssueSeverity("")
	fileName := "data.csv"
	cases := map[string]*api.AlertBodySchema{
		"no body at all":         nil,
		"body with no severity":  {},
		"severity set to empty":  {DeclaredSeverity: &empty},
		"body with other fields": {FileName: &fileName},
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			a := sampleAlertFull()
			a.Severity = api.IssueSeverityBlocker
			a.Body = body
			if got := RenderDeclaredSeverityPlain(&a); got != "" {
				t.Errorf("expected no note, got:\n%s", got)
			}
			if got := RenderDeclaredSeverity(&a); got != "" {
				t.Errorf("expected no commented note, got:\n%s", got)
			}
		})
	}
	if got := RenderDeclaredSeverityPlain(nil); got != "" {
		t.Errorf("a nil issue renders nothing, got:\n%s", got)
	}
}

// Both directions, because `is_promoted` is `severity != declared_severity`
// (atlas common/common/exceptions.py) and fires on a demotion too: a blocker
// can only carry a declared `warning`, and a warning a declared `blocker`.
func TestDeclaredSeverityNoteNamesTheRulesValueAndTheIssuesSeverity(t *testing.T) {
	cases := []struct {
		name     string
		severity api.IssueSeverity
		declared api.IssueSeverity
	}{
		{"policy raised a warning into a blocker", api.IssueSeverityBlocker, api.IssueSeverityWarning},
		{"policy lowered a blocker into a warning", api.IssueSeverityWarning, api.IssueSeverityBlocker},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RenderDeclaredSeverityPlain(issueWithDeclaredSeverity(tc.severity, tc.declared))
			for _, want := range []string{
				"DECLARED SEVERITY",
				"the rule marked this issue " + string(tc.declared),
				"its severity (" + string(tc.severity) + ")",
				"spec.severity",
			} {
				if !strings.Contains(got, want) {
					t.Errorf("note should contain %q, got:\n%s", want, got)
				}
			}
		})
	}
}

// The note must not read as the issue's OWN severity: pin the clause that
// attributes the value to the rule.
func TestDeclaredSeverityNoteAttributesTheValueToTheRule(t *testing.T) {
	got := RenderDeclaredSeverityPlain(issueWithDeclaredSeverity(api.IssueSeverityBlocker, api.IssueSeverityWarning))
	if !strings.Contains(got, "not what the rule asked for") {
		t.Errorf("note must say the severity is the policy's answer, not the rule's, got:\n%s", got)
	}
	if strings.Contains(got, "its severity (warning)") {
		t.Errorf("note must never state the declared value as the issue's own severity, got:\n%s", got)
	}
}

// One builder, two prefixes -- the same contract RenderNextActions keeps.
func TestDeclaredSeverityCommentedFormIsThePlainOneCommented(t *testing.T) {
	for _, severity := range []api.IssueSeverity{api.IssueSeverityBlocker, api.IssueSeverityWarning} {
		a := issueWithDeclaredSeverity(severity, api.IssueSeverityBlocker)
		plain := RenderDeclaredSeverityPlain(a)
		if got, want := RenderDeclaredSeverity(a), output.YAMLComment(plain); got != want {
			t.Errorf("severity %s: commented form diverged\n got: %q\nwant: %q", severity, got, want)
		}
	}
}

// Every line of the commented form has to be a comment or empty, or the note
// injects a phantom key into a document callers parse as YAML.
func TestDeclaredSeverityCommentedFormIsAllComments(t *testing.T) {
	out := RenderDeclaredSeverity(issueWithDeclaredSeverity(api.IssueSeverityBlocker, api.IssueSeverityWarning))
	for _, line := range strings.Split(out, "\n") {
		if line != "" && !strings.HasPrefix(line, "# ") {
			t.Errorf("line %q is not a YAML comment, in:\n%s", line, out)
		}
	}
}
