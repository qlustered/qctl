package alerts

import (
	"fmt"
	"strings"

	"github.com/qlustered/qctl/internal/output"
)

// RenderDeclaredSeverityPlain explains a's `body.declared_severity` — the
// severity the RULE gave the issue — next to a's own `severity`, the one the
// table rule's spec.severity policy resolved it to.
//
// The backend writes `declared_severity` only when the two differ
// (cettings/cettings/controllers/rule_controller/rule_checker.py
// `get_issue_exception_from_issue_context`, under `if issue_context.is_promoted:`;
// `is_promoted` is `severity != declared_severity`, common/common/exceptions.py),
// in either direction, so its presence is the statement that the policy
// changed something.
//
// Returns "" when a is nil or the field is absent.
func RenderDeclaredSeverityPlain(a *AlertFull) string {
	if a == nil || a.Body == nil || a.Body.DeclaredSeverity == nil || *a.Body.DeclaredSeverity == "" {
		return ""
	}
	severity := string(a.Severity)
	if severity == "" {
		severity = "unknown"
	}

	var b strings.Builder
	b.WriteString("\nDECLARED SEVERITY\n")
	fmt.Fprintf(&b, "  the rule marked this issue %s, and the table rule's spec.severity\n",
		string(*a.Body.DeclaredSeverity))
	fmt.Fprintf(&b, "  policy overrode that: its severity (%s) is what the policy resolved\n", severity)
	b.WriteString("  it to, not what the rule asked for. The backend records the rule's own\n")
	b.WriteString("  value only when the two differ, so this field's presence IS the override.\n")
	b.WriteString("  The policy is spec.severity on the table rule, not a property of this\n")
	b.WriteString("  item; change it there (qctl explain table-rule).\n")
	return b.String()
}

// RenderDeclaredSeverity is RenderDeclaredSeverityPlain as a YAML comment
// block, for the views that print a parseable document.
func RenderDeclaredSeverity(a *AlertFull) string {
	return output.YAMLComment(RenderDeclaredSeverityPlain(a))
}
