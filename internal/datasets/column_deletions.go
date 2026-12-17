package datasets

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/terminal"
)

// ColumnDeletionReasonMaxLength is the most characters a column deletion's
// reason may hold.
const ColumnDeletionReasonMaxLength = 4000

// CheckFutureFilesPolicy refuses, with exit 2, a policy that is not one of
// api.FutureFilesPolicy's values. name is the field or flag that carried it.
func CheckFutureFilesPolicy(name, policy string) error {
	values := api.EnumValues[api.FutureFilesPolicy]()
	if slices.Contains(values, policy) {
		return nil
	}
	return qerrors.NewBadUsagef("invalid %s %q: expected one of %s", name, policy, strings.Join(values, ", "))
}

// CheckColumnDeletionReason refuses, with exit 2, a reason that is empty or
// only whitespace, or longer than ColumnDeletionReasonMaxLength characters.
// name is the field or flag that carried it.
func CheckColumnDeletionReason(name, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return qerrors.NewBadUsagef("%s is blank: it records why the column is deleted, so give the reason", name)
	}
	if n := utf8.RuneCountInString(reason); n > ColumnDeletionReasonMaxLength {
		return qerrors.NewBadUsagef("%s holds %d characters, more than the %d the server accepts",
			name, n, ColumnDeletionReasonMaxLength)
	}
	return nil
}

// ColumnDeletionDecision is one spec.column_deletions entry of a TableSchema
// manifest: why a column is deleted, and what copies of the table do with a
// later file that still carries it.
type ColumnDeletionDecision struct {
	Reason            *string `yaml:"reason,omitempty" json:"reason,omitempty"`
	FutureFilesPolicy *string `yaml:"future_files_policy,omitempty" json:"future_files_policy,omitempty"`
}

// validateColumnDeletions refuses, with exit 2, a spec.column_deletions entry
// that is null, lacks or has an invalid reason or future_files_policy, or
// names a column whose spec.fields block does not state `is_deleted: true`.
// Entries are checked in name order.
func validateColumnDeletions(spec TableSchemaSpec, source string) error {
	for _, name := range sortedKeys(spec.ColumnDeletions) {
		d := spec.ColumnDeletions[name]
		path := "spec.column_deletions." + terminal.Sanitize(name)
		if d == nil {
			return qerrors.NewBadUsagef("%s is null in %s: give its reason and future_files_policy, or remove the entry", path, source)
		}
		if f := spec.Fields[name]; f == nil || f.IsDeleted == nil || !*f.IsDeleted {
			return qerrors.NewBadUsagef(
				"%s (%s) names a column this manifest does not delete: only a column whose spec.fields block states `is_deleted: true` takes an entry. Remove the entry.",
				path, source)
		}
		if d.Reason == nil {
			return qerrors.NewBadUsagef("%s.reason is required in %s: why the column is deleted", path, source)
		}
		if err := CheckColumnDeletionReason(path+".reason", *d.Reason); err != nil {
			return err
		}
		if d.FutureFilesPolicy == nil {
			return qerrors.NewBadUsagef("%s.future_files_policy is required in %s: one of %s", path, source,
				strings.Join(api.EnumValues[api.FutureFilesPolicy](), ", "))
		}
		if err := CheckFutureFilesPolicy(path+".future_files_policy", *d.FutureFilesPolicy); err != nil {
			return err
		}
	}
	return nil
}

// StoredDeletedColumns names the columns ds's stored schema overrides set
// is_deleted true on.
func StoredDeletedColumns(ds *DatasetFull) map[string]bool {
	deleted := map[string]bool{}
	if ds == nil || ds.SettingsModel.SchemaOverrides == nil {
		return deleted
	}
	for name, override := range *ds.SettingsModel.SchemaOverrides {
		if override.IsDeleted != nil && *override.IsDeleted {
			deleted[name] = true
		}
	}
	return deleted
}

// PlanColumnDeletions decides which decisions an apply sends. A column of
// DeletedColumns(changes) that storedDeleted does not name is a fresh
// deletion: it takes its decision from decisions, which is also set as its
// change's Deletion. A fresh deletion with no decision is refused with exit 2,
// naming every such column but those keyColumns names, which are sent
// without one. A decision for any other column is not sent, and returned as a
// note instead. decisions are a parsed manifest's spec.column_deletions;
// source is what a message calls the document.
func PlanColumnDeletions(changes []SchemaFieldChange, decisions map[string]*ColumnDeletionDecision,
	storedDeleted map[string]bool, keyColumns []string, source string) (map[string]api.ColumnDeletionDecision, []string, error) {
	send := map[string]api.ColumnDeletionDecision{}
	var missing []string
	for i := range changes {
		c := &changes[i]
		if !c.setsDeleted() || storedDeleted[c.Field] {
			continue
		}
		d := decisions[c.Field]
		if d == nil || d.Reason == nil || d.FutureFilesPolicy == nil {
			if !slices.Contains(keyColumns, c.Field) {
				missing = append(missing, c.Field)
			}
			continue
		}
		decision := api.ColumnDeletionDecision{
			Reason:            *d.Reason,
			FutureFilesPolicy: api.FutureFilesPolicy(*d.FutureFilesPolicy),
		}
		c.Deletion = &decision
		send[c.Field] = decision
	}
	if len(missing) > 0 {
		return nil, nil, missingDeletionDecisions(missing, source)
	}
	var notes []string
	for _, name := range sortedKeys(decisions) {
		if _, sent := send[name]; !sent {
			notes = append(notes, fmt.Sprintf(
				"Note: spec.column_deletions.%s is not sent: column %s is already deleted, so it takes no decision.",
				terminal.Sanitize(name), terminal.Sanitize(name)))
		}
	}
	return send, notes, nil
}

// missingDeletionDecisions is the refusal for fresh deletions with no
// spec.column_deletions entry, naming each of columns.
func missingDeletionDecisions(columns []string, source string) error {
	safe := make([]string, len(columns))
	for i, name := range columns {
		safe[i] = terminal.Sanitize(name)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "deleting column %s (%s) needs a reason and a future_files_policy for each column: add them to spec:\n",
		strings.Join(safe, ", "), source)
	b.WriteString("  column_deletions:\n")
	for _, name := range safe {
		fmt.Fprintf(&b, "    %s:\n      reason: <why the column is deleted>\n      future_files_policy: %s\n",
			name, strings.Join(api.EnumValues[api.FutureFilesPolicy](), " | "))
	}
	fmt.Fprintf(&b, "future_files_policy is what a copy of this table (a new period, a recreate, a user copy) does with a later file that still carries the column: "+
		"%s loads the file without it; %s holds a file with data in it for a decision.",
		api.FutureFilesPolicyKeepOut, api.FutureFilesPolicyAsk)
	return qerrors.NewBadUsage(b.String())
}

// futureFilesPolicyText renders a policy with what it does, for the change
// list.
func futureFilesPolicyText(policy api.FutureFilesPolicy) string {
	switch policy {
	case api.FutureFilesPolicyKeepOut:
		return string(policy) + " (copies load a later file without the column)"
	case api.FutureFilesPolicyAsk:
		return string(policy) + " (copies hold a later file with data in the column for a decision)"
	default:
		return string(policy)
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// PlanSchemaColumnDeletions is PlanColumnDeletions over table datasetID's
// stored schema overrides and key columns, which it reads with GetDataset
// only when changes delete a column.
func (c *Client) PlanSchemaColumnDeletions(accessToken string, datasetID int, changes []SchemaFieldChange,
	decisions map[string]*ColumnDeletionDecision, source string) (map[string]api.ColumnDeletionDecision, []string, error) {
	storedDeleted := map[string]bool{}
	var keyColumns []string
	if len(DeletedColumns(changes)) > 0 {
		ds, err := c.GetDataset(accessToken, datasetID)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to get the table's stored schema overrides: %w", err)
		}
		storedDeleted = StoredDeletedColumns(ds)
		if ds.SettingsModel.KeyColumns != nil {
			keyColumns = *ds.SettingsModel.KeyColumns
		}
	}
	return PlanColumnDeletions(changes, decisions, storedDeleted, keyColumns, source)
}
