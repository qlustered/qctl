package datasets

import (
	"fmt"
	"slices"
	"strings"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/terminal"
)

// MappedColumnRule is a table rule mapping columns an edit deletes.
type MappedColumnRule struct {
	RuleID             string
	InstanceName       string
	State              api.DatasetRuleState
	Columns            []string
	Detail             *api.DatasetRuleDetailSchema
	OptionalColumns    *[]string
	FilterReadsDeleted bool
}

// MappedColumnReaders finds non-deleted rules mapping columns in deleted.
func MappedColumnReaders(rules []api.DatasetRuleTinySchema, deleted []string) []MappedColumnRule {
	var readers []MappedColumnRule
	for _, r := range rules {
		if r.State == api.DatasetRuleStateDeleted || r.DatasetColumns == nil {
			continue
		}
		var columns []string
		for _, column := range *r.DatasetColumns {
			if slices.Contains(deleted, column) && !slices.Contains(columns, column) {
				columns = append(columns, column)
			}
		}
		if len(columns) > 0 {
			readers = append(readers, MappedColumnRule{
				RuleID: r.ID.String(), InstanceName: r.InstanceName, State: r.State, Columns: columns,
			})
		}
	}
	return readers
}

// FormatMappedColumnWarning renders rules, ending with a blank line, or "".
func FormatMappedColumnWarning(rules []MappedColumnRule, datasetID int) string {
	if len(rules) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Warning: this migration deletes column(s) a table rule maps:\n")
	for _, r := range rules {
		name := r.RuleID
		if r.InstanceName != "" {
			name = r.InstanceName + " (" + r.RuleID + ")"
		}
		kind := ""
		if r.State == api.DatasetRuleStateEnabled && r.Detail != nil {
			kind = " custom"
			if r.Detail.IsBuiltin {
				kind = " builtin"
				if r.Detail.IsCaf {
					kind += " CAF"
				}
			}
		}
		fmt.Fprintf(&b, "  %s: %s%s rule; maps %s\n", name, r.State, kind, strings.Join(r.Columns, ", "))
		b.WriteString(mappedColumnFate(r))
	}
	b.WriteString("  This happens when the migration applies (after its review, if one opens), not when\n" +
		"  this command returns. A staged change that would leave a rule enabled and mapping a\n" +
		"  deleted column is not applied; one that rebinds the rule can keep it enabled.\n" +
		"  Produced-field activation moves a pending_validation rule that produces fields and\n" +
		"  maps a deleted column to validation_failed instead of enabling it.\n")
	fmt.Fprintf(&b, "  `qctl describe table-rule <rule-id> --table-id %d` shows a rule's column mapping.\n\n", datasetID)
	return terminal.Sanitize(b.String())
}

func mappedColumnFate(r MappedColumnRule) string {
	const retired = "    Applying this migration retires (deletes) the rule. No patch restores a deleted rule (409).\n"
	switch {
	case r.State != api.DatasetRuleStateEnabled:
		return "    The rule is not enabled, so the migration does not retire, unbind or disable it.\n"
	case r.Detail == nil:
		return "    The rule detail could not be read. An enabled builtin rule is retired (deleted),\n" +
			"    except that optional CAF mappings are unbound if no required mapping or row filter\n" +
			"    reads a stale column. No patch restores a deleted rule (409).\n" +
			"    Any other enabled rule is disabled, keeping its column mapping.\n"
	case !r.Detail.IsBuiltin:
		return "    Applying the migration disables this custom rule; its column mapping is kept. Enabling\n" +
			"    it is refused (409) until it maps no deleted column or the column is restored.\n"
	case r.FilterReadsDeleted:
		return "    Its row filter also reads a deleted column, so optional CAF mappings cannot preserve it.\n" + retired
	case !r.Detail.IsCaf:
		return retired
	case r.OptionalColumns == nil:
		return "    The CAF revision's optional columns could not be read. Required mappings retire\n" +
			"    (delete) the rule; optional mappings are unbound if no required mapping or row filter\n" +
			"    reads a stale column. No patch restores a deleted rule (409).\n"
	}
	matched := false
	for generic, column := range r.Detail.ColumnMappingDict {
		if !slices.Contains(r.Columns, column) {
			continue
		}
		matched = true
		if !slices.Contains(*r.OptionalColumns, generic) {
			return retired
		}
	}
	if !matched {
		return "    The rule detail no longer maps these columns; re-read its column mapping before applying.\n"
	}
	return "    Applying this migration unbinds these optional CAF mappings; the rule stays enabled\n" +
		"    unless another mapping or its row filter reads a stale column.\n"
}
