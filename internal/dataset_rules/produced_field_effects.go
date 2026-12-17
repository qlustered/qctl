package dataset_rules //nolint:revive // Public package name matches the established resource domain.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/datasets"
	"github.com/qlustered/qctl/internal/row_filters"
	"github.com/qlustered/qctl/internal/rule_versions"
	"github.com/qlustered/qctl/internal/terminal"
)

// AppliedColumns maps each column of a table's applied schema to whether the
// schema marks it deleted.
type AppliedColumns map[string]bool

// AppliedColumnsOf reads AppliedColumns from a table's migration details: the
// fields its current migration holds.
func AppliedColumnsOf(schema *datasets.TableSchemaDetail) AppliedColumns {
	out := AppliedColumns{}
	for name, field := range schema.Fields {
		if field.Current != nil {
			out[name] = field.Current.IsDeleted != nil && *field.Current.IsDeleted
		}
	}
	return out
}

// AppliedColumnsLoader returns a function that reads table datasetID's
// AppliedColumns through client.
func AppliedColumnsLoader(client *datasets.Client, token string, datasetID int) func() (AppliedColumns, error) {
	return func() (AppliedColumns, error) {
		schema, err := client.GetSchemaDetails(token, datasetID)
		if err != nil {
			return nil, fmt.Errorf("failed to read table %d's schema: %w", datasetID, err)
		}
		return AppliedColumnsOf(schema), nil
	}
}

// ProducedFieldEffects is what a patch's spec.produced_fields does to the
// declarations the rule already carries. Every list is sorted.
type ProducedFieldEffects struct {
	// DatasetID is the rule's table.
	DatasetID int
	// Paused is true for a rule in state disabled.
	Paused bool
	// SoftDeleted are the applied columns the rule declares and the patch
	// declares for no output field.
	SoftDeleted []string
	// Removed are the columns outside the applied schema that the rule
	// declares and the patch declares for no output field.
	Removed []string
	// Retyped are the columns the patch declares with another field_schema
	// than the rule's declaration of the same column.
	Retyped []string
	// Disabling are the dropped output fields of a non-paused rule that the
	// governing revision enriches and neither reads, validates nor corrects,
	// and that the candidate's mapping still binds to their soft-deleted
	// column.
	Disabling []string
	// Refusing are the fields of a non-paused rule that the candidate's
	// mapping binds to a column hidden once SoftDeleted are, other than those
	// in Disabling or exempted with them.
	Refusing []string
	// RowFilterRefusing is true when the candidate's row filter of a
	// non-paused rule reads a column hidden once SoftDeleted are.
	RowFilterRefusing bool
	// LiveReadsHidden is true for an enabled, non-paused rule whose live
	// mapping or row filter reads a column hidden once SoftDeleted are.
	LiveReadsHidden bool
}

// refused reports whether the candidate's promotion is refused.
func (e *ProducedFieldEffects) refused() bool {
	return len(e.Refusing) > 0 || e.RowFilterRefusing
}

// ReconcileProducedFieldsWithLive compares a patch manifest's resolved
// spec.produced_fields with the live rule's declarations. It removes an exact
// restatement from the manifest and leaves any other value to be sent.
//
// It returns the effects of a value that drops or retypes a live declaration,
// judged against rev, the patch's governing revision, and the table's applied
// columns, and nil for any other value. applied is called only when the value
// stops declaring a live column, and rev is read only when such a column is in
// the applied schema and the rule is not paused.
func ReconcileProducedFieldsWithLive(manifest *TableRuleApplyManifest, detail *DatasetRuleDetail, rev *rule_versions.RuleRevisionFull, applied func() (AppliedColumns, error), source string) (*ProducedFieldEffects, error) {
	if manifest.Spec.ProducedFields == nil {
		return nil, nil
	}
	live := producedFieldShapes(ProducedFieldsFromResponse(detail.ProducedFields))
	diff := diffProducedFields(producedFieldShapes(*manifest.Spec.ProducedFields), live)
	if diff.restates {
		manifest.Spec.ProducedFields = nil
		return nil, nil
	}
	if len(diff.undeclaredColumns) == 0 && len(diff.retyped) == 0 {
		return nil, nil
	}
	effects := &ProducedFieldEffects{
		DatasetID: detail.DatasetID,
		Paused:    detail.State == api.DatasetRuleStateDisabled,
		Retyped:   diff.retyped,
	}
	if len(diff.undeclaredColumns) == 0 {
		return effects, nil
	}
	if applied == nil {
		return nil, fmt.Errorf("internal error: spec.produced_fields in %s stops declaring a live column and was reconciled without the table's schema", source)
	}
	columns, err := applied()
	if err != nil {
		return nil, err
	}
	hidden := map[string]bool{}
	for name, deleted := range columns {
		if deleted {
			hidden[name] = true
		}
	}
	for _, column := range diff.undeclaredColumns {
		if _, ok := columns[column]; ok {
			effects.SoftDeleted = append(effects.SoftDeleted, column)
			hidden[column] = true
		} else {
			effects.Removed = append(effects.Removed, column)
		}
	}
	if effects.Paused || len(effects.SoftDeleted) == 0 {
		return effects, nil
	}
	if rev == nil {
		return nil, fmt.Errorf("internal error: spec.produced_fields in %s soft-deletes a column and was reconciled without a rule revision", source)
	}
	judgePromotion(effects, manifest, detail, rev, live, diff.dropped, hidden)
	return effects, nil
}

// judgePromotion fills effects' Disabling, Refusing, RowFilterRefusing and
// LiveReadsHidden for a candidate built from manifest, given the columns
// hidden once the draft migration is applied.
//
// It mirrors promote_revalidation_candidate (atlas rule_revalidation.py): a
// dropped output the revision neither reads, validates nor corrects, still
// bound to its own hidden column, is exempt from hidden_rule_binding_refusal
// and disables the rule when the revision enriches it; any other binding or
// row-filter column that is hidden refuses the promotion.
func judgePromotion(effects *ProducedFieldEffects, manifest *TableRuleApplyManifest, detail *DatasetRuleDetail, rev *rule_versions.RuleRevisionFull, live map[string]producedFieldShape, dropped []string, hidden map[string]bool) {
	reads := stringSet(rev.InputColumns, rev.ValidatesColumns, rev.CorrectsColumns)
	enriches := stringSet(rev.EnrichesColumns)
	droppedSet := stringSet(dropped)
	mapping := candidateMapping(manifest, detail, rev, droppedSet)
	fields := make([]string, 0, len(mapping))
	for field := range mapping {
		fields = append(fields, field)
	}
	sort.Strings(fields)
	for _, field := range fields {
		column := mapping[field]
		if !hidden[column] {
			continue
		}
		if droppedSet[field] && !reads[field] && live[field].datasetFieldName == column {
			if enriches[field] {
				effects.Disabling = append(effects.Disabling, field)
			}
			continue
		}
		effects.Refusing = append(effects.Refusing, field)
	}
	liveFilter := row_filters.FromAPI(detail.RowFilter)
	candidateFilter := liveFilter
	if manifest.RowFilterSet || manifest.Spec.RowFilter != nil {
		candidateFilter = manifest.Spec.RowFilter
	}
	effects.RowFilterRefusing = readsAny(candidateFilter.Columns(), hidden)
	if detail.State == api.DatasetRuleStateEnabled {
		liveColumns := liveFilter.Columns()
		for _, column := range detail.ColumnMappingDict {
			liveColumns = append(liveColumns, column)
		}
		effects.LiveReadsHidden = readsAny(liveColumns, hidden)
	}
}

// candidateMapping is the column mapping a revalidation candidate built from
// manifest carries: the manifest's spec.column_mapping when it sends that key,
// else the live rule's mapping without each dropped output rev does not name,
// and in both cases each declared produced field's binding.
func candidateMapping(manifest *TableRuleApplyManifest, detail *DatasetRuleDetail, rev *rule_versions.RuleRevisionFull, dropped map[string]bool) map[string]string {
	mapping := map[string]string{}
	if len(manifest.Spec.ColumnMapping) > 0 {
		for field, column := range manifest.Spec.ColumnMapping {
			mapping[field] = column
		}
	} else {
		named := stringSet(rev.InputColumns, rev.ValidatesColumns, rev.CorrectsColumns, rev.EnrichesColumns)
		for field, column := range detail.ColumnMappingDict {
			if dropped[field] && !named[field] {
				continue
			}
			mapping[field] = column
		}
	}
	for _, entry := range *manifest.Spec.ProducedFields {
		mapping[entry.RuleFieldName] = entry.DatasetFieldName
	}
	return mapping
}

// readsAny reports whether any of columns is in set.
func readsAny(columns []string, set map[string]bool) bool {
	for _, column := range columns {
		if set[column] {
			return true
		}
	}
	return false
}

// producedFieldDiff is how declared produced fields differ from the live
// ones. Every list is sorted.
type producedFieldDiff struct {
	// restates is true when the two are equal.
	restates bool
	// dropped are the live output fields declared has no entry for.
	dropped []string
	// undeclaredColumns are the live columns no declared entry writes.
	undeclaredColumns []string
	// retyped are the declared columns whose live declaration has another
	// field_schema.
	retyped []string
}

// diffProducedFields compares declared with live, both keyed by
// rule_field_name.
func diffProducedFields(declared, live map[string]producedFieldShape) producedFieldDiff {
	diff := producedFieldDiff{restates: len(declared) == len(live)}
	liveByColumn := make(map[string]producedFieldShape, len(live))
	for name, shape := range live {
		liveByColumn[shape.datasetFieldName] = shape
		if _, ok := declared[name]; !ok {
			diff.dropped = append(diff.dropped, name)
		}
	}
	declaredColumns := make(map[string]bool, len(declared))
	for name, shape := range declared {
		declaredColumns[shape.datasetFieldName] = true
		if liveShape, ok := live[name]; !ok || liveShape != shape {
			diff.restates = false
		}
		if liveShape, ok := liveByColumn[shape.datasetFieldName]; ok && liveShape.fieldSchema != shape.fieldSchema {
			diff.retyped = append(diff.retyped, shape.datasetFieldName)
		}
	}
	for column := range liveByColumn {
		if !declaredColumns[column] {
			diff.undeclaredColumns = append(diff.undeclaredColumns, column)
		}
	}
	sort.Strings(diff.dropped)
	sort.Strings(diff.undeclaredColumns)
	sort.Strings(diff.retyped)
	return diff
}

// stringSet is the union of lists as a set.
func stringSet(lists ...[]string) map[string]bool {
	out := make(map[string]bool)
	for _, list := range lists {
		for _, s := range list {
			out[s] = true
		}
	}
	return out
}

// FormatProducedFieldEffects renders effects as a "Produced columns:" block,
// or "" when effects is nil.
func FormatProducedFieldEffects(effects *ProducedFieldEffects) string {
	if effects == nil {
		return ""
	}
	var b strings.Builder
	line := func(key, value string) { fmt.Fprintf(&b, "  %-12s : %s\n", key, value) }
	b.WriteString("Produced columns:\n")
	if len(effects.SoftDeleted) > 0 {
		line("soft-deleted", strings.Join(effects.SoftDeleted, ", ")+" when the table's draft migration is applied; the values stay in the table")
	}
	if len(effects.Removed) > 0 {
		line("removed", strings.Join(effects.Removed, ", ")+" from the table's draft migration, which has not added it to the table")
	}
	if len(effects.Retyped) > 0 {
		line("retyped", strings.Join(effects.Retyped, ", ")+" when the table's draft migration is applied")
	}
	if rule := ruleEffect(effects); rule != "" {
		line("rule", rule)
	}
	if len(effects.SoftDeleted) > 0 {
		line("other rules", "every enabled rule whose mapping or row filter names a soft-deleted column is disabled when the migration is applied")
	}
	if !effects.Paused || len(effects.SoftDeleted)+len(effects.Retyped) > 0 {
		next := "apply the table's draft migration from its review alert"
		if !effects.Paused {
			next = "once the candidate's validation passes, " + next
		}
		line("next", fmt.Sprintf("%s: 'qctl get alerts --table-id %d --issue-type needs_review_migration' finds it", next, effects.DatasetID))
	}
	return terminal.Sanitize(b.String())
}

// ruleEffect is the "rule" line of FormatProducedFieldEffects, or "" for none.
func ruleEffect(effects *ProducedFieldEffects) string {
	switch {
	case effects.Paused:
		return "stays paused; its declarations change now"
	case effects.refused():
		var reasons []string
		if len(effects.Refusing) > 0 {
			reasons = append(reasons, "binds "+strings.Join(effects.Refusing, ", ")+" to a soft-deleted column")
		}
		if effects.RowFilterRefusing {
			reasons = append(reasons, "keeps a row filter that reads one")
		}
		refused := fmt.Sprintf("promotion refused once the migration is applied: the candidate still %s. "+
			"The candidate is marked failed and the rule keeps its configuration while the column stays soft-deleted",
			strings.Join(reasons, " and "))
		if effects.LiveReadsHidden {
			refused += ", and the rule is disabled for reading a hidden column"
		}
		return refused
	case len(effects.Disabling) > 0:
		return fmt.Sprintf("disabled once the migration is applied: its mapping still binds enrichment output %s to the soft-deleted column",
			strings.Join(effects.Disabling, ", "))
	}
	return ""
}
