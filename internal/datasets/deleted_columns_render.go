package datasets

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/pkg/timeutil"
	"github.com/qlustered/qctl/internal/terminal"
)

// DeletedColumnState is a record's state: "ended:<end_reason>" once it has
// ended, else "applied" once it has an effective_at, else "pending".
func DeletedColumnState(r *DeletedColumnRecord) string {
	switch {
	case r.EndedAt != nil:
		if r.EndReason == nil {
			return "ended"
		}
		return "ended:" + string(*r.EndReason)
	case r.EffectiveAt != nil:
		return "applied"
	default:
		return "pending"
	}
}

// DeletedColumnRestore is a record's restore: "done" with a restore outcome,
// "requested" with a restore request and no outcome, else "-".
func DeletedColumnRestore(r *DeletedColumnRecord) string {
	switch {
	case r.RestoreOutcome != nil:
		return "done"
	case r.RestoreRequestedAt != nil:
		return "requested"
	default:
		return "-"
	}
}

// DeletedColumnInherited reports whether r reached table tableID as a copy of
// another table's record.
func DeletedColumnInherited(r *DeletedColumnRecord, tableID int) bool {
	return r.DeletedInDatasetID != tableID || r.CopiedFromRecordID != nil
}

// DeletedInTable names the table r's column was deleted in: its name then,
// else table/<id>.
func DeletedInTable(r *DeletedColumnRecord) string {
	if r.DeletedInDatasetName != nil && *r.DeletedInDatasetName != "" {
		return *r.DeletedInDatasetName
	}
	return fmt.Sprintf("table/%d", r.DeletedInDatasetID)
}

// UserLabel is a display name, else the user id, else "-".
func UserLabel(name *string, id *openapi_types.UUID) string {
	switch {
	case name != nil && *name != "":
		return *name
	case id != nil:
		return id.String()
	default:
		return "-"
	}
}

// futureFilesPolicyEffect says what r's policy makes a copy of the table do
// with a later file that still carries the column: once the deletion has
// applied when r is pending, and that copies no longer take r when it has
// ended.
func futureFilesPolicyEffect(r *DeletedColumnRecord) string {
	var effect string
	switch r.FutureFilesPolicy {
	case api.FutureFilesPolicyKeepOut:
		effect = "a copy of the table that carries its schema (a new period, a recreate, a user copy) ignores the column, " +
			"so a later file still carrying it loads without it; a file with data in the column raises a " +
			"dropped_column_data alert, which blocks nothing."
	case api.FutureFilesPolicyAsk:
		effect = "a copy of the table that carries its schema (a new period, a recreate, a user copy) does not ignore " +
			"the column, so a later file with data in it is held on an unexpected_field_name alert that shows " +
			"this record, for a decision."
	default:
		return ""
	}
	switch {
	case r.EndedAt != nil:
		return "The record has ended, so a copy of the table no longer takes it."
	case r.EffectiveAt == nil:
		return "Once the deletion has applied, " + effect
	default:
		return strings.ToUpper(effect[:1]) + effect[1:]
	}
}

// RenderDeletedColumnRecord writes record r of table tableID as text: the
// decision, where the column was deleted, the application, end and restore,
// and the edits oldest first.
func RenderDeletedColumnRecord(w io.Writer, r *DeletedColumnRecord, tableID int) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%-20s%s\n", "Deleted column:", terminal.Sanitize(r.FieldName))
	fmt.Fprintf(&b, "%-20s%d (table/%d)\n", "Record:", r.ID, tableID)
	fmt.Fprintf(&b, "%-20s%s\n", "State:", DeletedColumnState(r))
	writeDeletedColumnDecision(&b, r)
	writeDeletedColumnOrigin(&b, r, tableID)
	writeDeletedColumnApplication(&b, r)
	writeDeletedColumnEnd(&b, r)
	writeDeletedColumnRestore(&b, r)
	writeDeletedColumnEdits(&b, r.Edits)
	_, err := io.WriteString(w, b.String())
	return err
}

func writeDeletedColumnDecision(b *strings.Builder, r *DeletedColumnRecord) {
	b.WriteString("\nDecision\n")
	writeIndented(b, "  ", "Reason:", r.Reason)
	fmt.Fprintf(b, "  Future files:     %s\n", futureFilesPolicyText(r.FutureFilesPolicy))
	for _, line := range wrapWords(futureFilesPolicyEffect(r), 58) {
		fmt.Fprintf(b, "                    %s\n", line)
	}
	fmt.Fprintf(b, "  Decided by:       %s\n", terminal.Sanitize(UserLabel(r.DecidedByName, r.DecidedByUserID)))
	fmt.Fprintf(b, "  Decided at:       %s\n", timeLabel(r.DecidedAt))
}

func writeDeletedColumnOrigin(b *strings.Builder, r *DeletedColumnRecord, tableID int) {
	b.WriteString("\nOrigin\n")
	deletedIn := fmt.Sprintf("%s (table/%d)", terminal.Sanitize(DeletedInTable(r)), r.DeletedInDatasetID)
	if r.DeletedInDatasetID == tableID {
		deletedIn += ", this table"
	}
	fmt.Fprintf(b, "  Deleted in:       %s\n", deletedIn)
	switch {
	case r.CopiedFromRecordID != nil:
		fmt.Fprintf(b, "  Copied from:      record %d of the table this one was copied from\n", *r.CopiedFromRecordID)
	case r.DeletedInDatasetID != tableID:
		b.WriteString("  Copied from:      a record that no longer exists\n")
	}
}

func writeDeletedColumnApplication(b *strings.Builder, r *DeletedColumnRecord) {
	b.WriteString("\nApplication\n")
	if r.EffectiveAt == nil {
		b.WriteString("  Effective:        awaiting its migration\n")
	} else {
		fmt.Fprintf(b, "  Effective:        %s\n", timeLabel(*r.EffectiveAt))
	}
	if r.MigrationModelID != nil {
		fmt.Fprintf(b, "  Migration:        %d\n", *r.MigrationModelID)
	} else {
		b.WriteString("  Migration:        -\n")
	}
	if r.HasRestoreSnapshot {
		b.WriteString("  Restore snapshot: kept\n")
	} else {
		b.WriteString("  Restore snapshot: none\n")
	}
}

func writeDeletedColumnEnd(b *strings.Builder, r *DeletedColumnRecord) {
	if r.EndedAt == nil {
		return
	}
	b.WriteString("\nEnded\n")
	reason := "-"
	if r.EndReason != nil {
		reason = string(*r.EndReason)
	}
	fmt.Fprintf(b, "  End reason:       %s\n", reason)
	fmt.Fprintf(b, "  Ended at:         %s\n", timeLabel(*r.EndedAt))
	fmt.Fprintf(b, "  Ended by:         %s\n", terminal.Sanitize(UserLabel(r.EndedByName, r.EndedByUserID)))
}

func writeDeletedColumnRestore(b *strings.Builder, r *DeletedColumnRecord) {
	if r.RestoreRequestedAt == nil && r.RestoreOutcome == nil {
		return
	}
	b.WriteString("\nRestore\n")
	if r.RestoreRequestedAt != nil {
		fmt.Fprintf(b, "  Requested at:     %s\n", timeLabel(*r.RestoreRequestedAt))
		fmt.Fprintf(b, "  Requested by:     %s\n",
			terminal.Sanitize(UserLabel(r.RestoreRequestedByName, r.RestoreRequestedByUserID)))
	}
	if r.RestoreOutcome == nil {
		b.WriteString("  Outcome:          none yet\n")
	} else {
		writeRestoreOutcome(b, *r.RestoreOutcome)
	}
}

func writeDeletedColumnEdits(b *strings.Builder, edits []api.DeletedColumnRecordEditSchema) {
	b.WriteString("\nEdits (oldest first; each shows the values the edit replaced)\n")
	if len(edits) == 0 {
		b.WriteString("  none\n")
	}
	for i := range edits {
		e := &edits[i]
		fmt.Fprintf(b, "  %d. %s by %s\n", i+1, timeLabel(e.At), terminal.Sanitize(UserLabel(e.ByName, e.ByUserID)))
		writeIndented(b, "     ", "Reason was:", e.Reason)
		writeIndented(b, "     ", "Policy was:", string(e.FutureFilesPolicy))
	}
}

// writeRestoreOutcome writes a restore_outcome: its standard field (concept)
// and each of its rules, then any key it holds beside those two.
func writeRestoreOutcome(b *strings.Builder, outcome map[string]any) {
	concept, _ := outcome["concept"].(map[string]any)
	switch {
	case concept == nil:
		b.WriteString("  Standard field:   none\n")
	case outcomeString(concept, "action") == "bound":
		fmt.Fprintf(b, "  Standard field:   bound (%s)\n", outcomeString(concept, "concept_id"))
	default:
		fmt.Fprintf(b, "  Standard field:   %s", outcomeString(concept, "action"))
		if note := outcomeString(concept, "note"); note != "" {
			fmt.Fprintf(b, ": %s", note)
		}
		b.WriteString("\n")
	}
	rules, _ := outcome["rules"].([]any)
	if len(rules) == 0 {
		b.WriteString("  Rules:            none\n")
	} else {
		b.WriteString("  Rules:\n")
	}
	for _, item := range rules {
		rule, _ := item.(map[string]any)
		name := outcomeString(rule, "name")
		if name == "" {
			name = "(unnamed)"
		}
		line := fmt.Sprintf("    %s %s", outcomeString(rule, "action"), name)
		if id := outcomeString(rule, "dataset_rule_id"); id != "" {
			line += " as table rule " + id
		}
		if src := outcomeString(rule, "source_dataset_rule_id"); src != "" {
			line += ", from table rule " + src
		}
		if note := outcomeString(rule, "note"); note != "" {
			line += ": " + note
		}
		b.WriteString(line + "\n")
	}
	var extra []string
	for key := range outcome {
		if key != "concept" && key != "rules" {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	for _, key := range extra {
		fmt.Fprintf(b, "  %s: %s\n", terminal.Sanitize(key), terminal.Sanitize(fmt.Sprint(outcome[key])))
	}
}

// outcomeString is m[key] as sanitized one-line text, "" when absent or null.
func outcomeString(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	return terminal.Sanitize(strings.Join(strings.Fields(fmt.Sprint(v)), " "))
}

// writeIndented writes label then text, each further line of text under the
// first.
func writeIndented(b *strings.Builder, indent, label, text string) {
	lines := strings.Split(terminal.Sanitize(text), "\n")
	fmt.Fprintf(b, "%s%-17s %s\n", indent, label, lines[0])
	for _, line := range lines[1:] {
		fmt.Fprintf(b, "%s%-17s %s\n", indent, "", line)
	}
}

// wrapWords splits text into lines of at most width characters, breaking
// between words; a longer word gets a line of its own.
func wrapWords(text string, width int) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		switch {
		case line == "":
			line = word
		case len(line)+1+len(word) <= width:
			line += " " + word
		default:
			lines = append(lines, line)
			line = word
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

// timeLabel is t in UTC with how long ago it was.
func timeLabel(t time.Time) string {
	return fmt.Sprintf("%s (%s)", t.UTC().Format(time.RFC3339), timeutil.FormatRelative(t))
}

// RenderDeletedColumnEdit writes as text the reason and the policy of record
// before and of record after where they differ, the policy with what it makes
// later copies of the table do and what it does to the table's ignore list.
func RenderDeletedColumnEdit(w io.Writer, before, after *DeletedColumnRecord) error {
	var b strings.Builder
	if before.Reason != after.Reason {
		b.WriteString("Reason\n")
		writeIndented(&b, "  ", "Was:", before.Reason)
		writeIndented(&b, "  ", "Now:", after.Reason)
	}
	if before.FutureFilesPolicy != after.FutureFilesPolicy {
		b.WriteString("Future files\n")
		writeIndented(&b, "  ", "Was:", futureFilesPolicyText(before.FutureFilesPolicy))
		writeIndented(&b, "  ", "Now:", futureFilesPolicyText(after.FutureFilesPolicy))
		writeWrapped(&b, "Later copies:", futureFilesPolicyEffect(after))
		writeWrapped(&b, "This table:", ignoreListEffect(after))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// writeWrapped writes label then text wrapped to the decision section's width.
func writeWrapped(b *strings.Builder, label, text string) {
	for i, line := range wrapWords(text, 58) {
		if i > 0 {
			label = ""
		}
		fmt.Fprintf(b, "  %-17s %s\n", label, line)
	}
}

// ignoreListEffect says what a change to r's policy does to the
// ignore_column_names of r's table.
func ignoreListEffect(r *DeletedColumnRecord) string {
	if r.EffectiveAt == nil {
		return "The deletion has not applied yet, so the table's ignore list is left alone."
	}
	if r.FutureFilesPolicy == api.FutureFilesPolicyKeepOut {
		return "The column joins the table's ignore_column_names only if neither its schema nor its draft holds " +
			"the column, as on a copy whose schema lacks it. A schema that still holds the column, marked " +
			"deleted, as on the table it was deleted in, gets no entry."
	}
	return "The column's ignore_column_names entry is removed only if keep_out added it and neither the table's " +
		"schema nor its draft holds the column, as on a copy whose schema lacks it; otherwise the ignore list " +
		"is left alone."
}
