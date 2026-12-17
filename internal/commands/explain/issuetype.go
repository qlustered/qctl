package explain

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
)

// fieldDecoration is the offline text that `qctl explain` adds to an alert
// field. The zero value adds nothing.
type fieldDecoration struct {
	// blocker and warning are the two severities' sides of an issue_type
	// value; both zero for any other field.
	blocker, warning severitySide
	// actions and warningActions map an action to its blocker and its
	// warning catalog entry, printed as an ACTIONS section.
	actions, warningActions map[string]api.ActionCatalogEntry
	// columnFindings marks each value alerts.IsColumnFinding reports.
	columnFindings bool
}

// severitySide is one severity's half of the issue_type decoration.
type severitySide struct {
	// valueActions maps an issue_type value to the actions it offers.
	valueActions map[string][]string
	// issueTypes maps an issue_type value to its catalog entry, for its
	// business label and fix owner.
	issueTypes map[string]api.IssueTypeCatalog
}

// sideFor is the issue_type decoration of issues of severity.
func sideFor(severity api.IssueSeverity) severitySide {
	return severitySide{
		valueActions: api.IssueTypeActionsFor(severity),
		issueTypes:   api.ActionCatalogFor(severity).IssueTypes,
	}
}

// has reports whether issue type v has an entry on this side.
func (s severitySide) has(v string) bool {
	if _, ok := s.valueActions[v]; ok {
		return true
	}
	_, ok := s.issueTypes[v]
	return ok
}

// decorationFor returns the decoration for field of resource: alert's
// issue_type gets each value's actions, business label and fix owner per
// severity, or its column finding mark, and alert_actions_list gets both
// severities' action catalogs.
func decorationFor(resource, field string) fieldDecoration {
	if resource != "alert" {
		return fieldDecoration{}
	}
	switch field {
	case "issue_type":
		return fieldDecoration{
			blocker:        sideFor(api.IssueSeverityBlocker),
			warning:        sideFor(api.IssueSeverityWarning),
			columnFindings: true,
		}
	case "alert_actions_list":
		return fieldDecoration{
			actions:        api.ActionCatalogFor(api.IssueSeverityBlocker).Actions,
			warningActions: api.ActionCatalogFor(api.IssueSeverityWarning).Actions,
		}
	}
	return fieldDecoration{}
}

// printAllowedValue prints one ALLOWED VALUES line for v, then its business
// label and fix owner when d has them. A value with a warning side prints
// each side that exists on a line of its own, named by its severity, with
// "(no actions)" for a side that offers none. When d marks column findings,
// a column finding prints one line saying so.
func (d fieldDecoration) printAllowedValue(w io.Writer, prefix, v string) {
	if d.columnFindings && alerts.IsColumnFinding(api.AlertType(v)) {
		fmt.Fprintf(w, "%s  - %s (column finding: get alerts never lists it, and the backend refuses every action on it)\n", prefix, v)
		return
	}
	if !d.warning.has(v) {
		printValueActions(w, prefix+"  - "+v, d.blocker.valueActions[v])
		printIssueTypeLabel(w, prefix+"      ", d.blocker.issueTypes[v])
		return
	}
	fmt.Fprintf(w, "%s  - %s\n", prefix, v)
	for _, side := range []struct {
		severity api.IssueSeverity
		side     severitySide
	}{{api.IssueSeverityBlocker, d.blocker}, {api.IssueSeverityWarning, d.warning}} {
		if !side.side.has(v) {
			continue
		}
		head := prefix + "      " + string(side.severity)
		if len(side.side.valueActions[v]) == 0 {
			head += " (no actions)"
		}
		printValueActions(w, head, side.side.valueActions[v])
		printIssueTypeLabel(w, prefix+"        ", side.side.issueTypes[v])
	}
}

// printValueActions prints head, followed by " → " and names when there are
// any.
func printValueActions(w io.Writer, head string, names []string) {
	if len(names) > 0 {
		fmt.Fprintf(w, "%s → %s\n", head, strings.Join(names, ", "))
		return
	}
	fmt.Fprintln(w, head)
}

// printIssueTypeLabel prints the business label and fix owner of the issue
// type entry after indent, and nothing when the entry has neither.
func printIssueTypeLabel(w io.Writer, indent string, it api.IssueTypeCatalog) {
	if it.BusinessLabel == "" && it.FixOwner == "" {
		return
	}
	var parts []string
	if it.BusinessLabel != "" {
		parts = append(parts, it.BusinessLabel)
	}
	if it.FixOwner != "" {
		parts = append(parts, "fix owner: "+it.FixOwner)
	}
	fmt.Fprintf(w, "%s%s\n", indent, strings.Join(parts, "; "))
}

// printActions prints d's action catalogs as an ACTIONS section, one action
// per entry in name order, its warning entry under "<name> (warning)" after
// its blocker one, after a blank line when separate is set; nothing when d
// has no catalog.
func (d fieldDecoration) printActions(w io.Writer, separate bool) {
	if len(d.actions) == 0 && len(d.warningActions) == 0 {
		return
	}
	seen := make(map[string]bool, len(d.actions)+len(d.warningActions))
	var names []string
	for _, catalog := range []map[string]api.ActionCatalogEntry{d.actions, d.warningActions} {
		for name := range catalog {
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	sort.Strings(names)
	if separate {
		fmt.Fprintln(w)
	}
	fmt.Fprintln(w, "ACTIONS:")
	for _, name := range names {
		if entry, ok := d.actions[name]; ok {
			fmt.Fprintf(w, "  %s\n", name)
			fmt.Fprint(w, alerts.CatalogNote(entry))
		}
		if entry, ok := d.warningActions[name]; ok {
			fmt.Fprintf(w, "  %s (warning)\n", name)
			fmt.Fprint(w, alerts.CatalogNote(entry))
		}
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "An issue type can change what an action does; 'qctl describe alert' prints")
	fmt.Fprintln(w, "the entry for the issue at hand.")
}
