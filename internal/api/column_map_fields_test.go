package api

import (
	"slices"
	"testing"
)

// TestGeneratedOverwriteValueStillRequiresNewValue is the tripwire for
// ColumnMapFields. Atlas's _validate_request_for_map_or_overwrite
// (capi/capi/controllers/alert_controller.py) returns early for plain
// overwrite_value when field_name_to_value is nonempty, yet the published
// x-alert-action-fields and x-warning-action-fields entries still list
// new_value as required. When this fails the backend has changed that entry:
// if it now publishes the map as an alternative to new_value, delete
// ColumnMapFields and ValueGroup and let the generated contract stand.
func TestGeneratedOverwriteValueStillRequiresNewValue(t *testing.T) {
	for name, fields := range map[string]ActionFields{
		"AlertActionFields":   AlertActionFields["overwrite_value"],
		"WarningActionFields": WarningActionFields["overwrite_value"],
	} {
		if !slices.Contains(fields.Required, "new_value") || !slices.Contains(fields.Optional, "field_name_to_value") {
			t.Errorf("%s[overwrite_value] = %+v: the generated contract changed; see this test's comment", name, fields)
		}
	}
}

func TestColumnMapFieldsAcceptsAMapInPlaceOfNewValue(t *testing.T) {
	for _, severity := range []IssueSeverity{IssueSeverityBlocker, IssueSeverityWarning} {
		f := ActionFieldsFor(severity, "overwrite_value")
		if slices.Contains(f.Required, "new_value") {
			t.Errorf("%s: Required = %v, want new_value moved into a one-of group", severity, f.Required)
		}
		if slices.Contains(f.Optional, "field_name_to_value") {
			t.Errorf("%s: Optional = %v, want field_name_to_value moved into a one-of group", severity, f.Optional)
		}
		if !slices.ContainsFunc(f.OneOf, func(g []string) bool { return slices.Equal(g, ValueGroup) }) {
			t.Errorf("%s: OneOf = %v, want %v", severity, f.OneOf, ValueGroup)
		}
		if !slices.ContainsFunc(f.OneOf, func(g []string) bool {
			return slices.Equal(g, []string{"ids", "initial_signatures"})
		}) {
			t.Errorf("%s: OneOf = %v lost the row selector group", severity, f.OneOf)
		}
		for _, present := range []map[string]bool{
			{"ids": true, "field_name_to_value": true},
			{"initial_signatures": true, "field_name_to_value": true},
			{"ids": true, "new_value": true},
		} {
			if got := f.MissingRequired(present); len(got) != 0 {
				t.Errorf("%s: MissingRequired(%v) = %v", severity, present, got)
			}
			if got := f.UnsatisfiedOneOf(present); len(got) != 0 {
				t.Errorf("%s: UnsatisfiedOneOf(%v) = %v", severity, present, got)
			}
		}
		if got := f.UnsatisfiedOneOf(map[string]bool{"ids": true}); len(got) != 1 || !slices.Equal(got[0], ValueGroup) {
			t.Errorf("%s: a row selector alone leaves %v unsatisfied, want [%v]", severity, got, ValueGroup)
		}
	}
}

// The compound keyword action shares overwrite_value's generated entry but
// not the map exemption, which keys on plain overwrite_value.
func TestColumnMapFieldsLeavesOtherActionsAlone(t *testing.T) {
	for _, action := range []string{"validation_add_a_new_keyword__overwrite_value", "map_value", "overwrite_rule_outputs"} {
		got := ActionFieldsFor(IssueSeverityBlocker, action)
		want := AlertActionFields[action]
		if !slices.Equal(got.Required, want.Required) || !slices.Equal(got.Optional, want.Optional) || len(got.OneOf) != len(want.OneOf) {
			t.Errorf("ActionFieldsFor(blocker, %s) = %+v, want the generated %+v", action, got, want)
		}
	}
}

func TestColumnMapFieldsDoesNotWriteThroughToTheGeneratedMaps(t *testing.T) {
	before := AlertActionFields["overwrite_value"]
	required, optional, groups := slices.Clone(before.Required), slices.Clone(before.Optional), len(before.OneOf)
	for range 2 {
		_ = ActionFieldsFor(IssueSeverityBlocker, "overwrite_value")
	}
	after := AlertActionFields["overwrite_value"]
	if !slices.Equal(after.Required, required) || !slices.Equal(after.Optional, optional) || len(after.OneOf) != groups {
		t.Errorf("AlertActionFields[overwrite_value] changed to %+v", after)
	}
}
