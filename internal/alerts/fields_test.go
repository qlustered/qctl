package alerts

import (
	"slices"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
)

// fieldlessAlert is an open rule blocker on a multi-column rule that names
// no column, offering overwrite_value and delete_row and no keyword action.
func fieldlessAlert(severity api.IssueSeverity) *AlertFull {
	a := alertOffering(api.AlertActionOverwriteValue, api.AlertActionDeleteRow)
	a.ID = 9
	a.IssueType = api.AlertTypeUnknownBrand
	a.Severity = severity
	a.FieldName = nil
	a.FieldValue = nil
	return a
}

// namedAlert is fieldlessAlert naming the column brand, and another_field
// when another is not "".
func namedAlert(severity api.IssueSeverity, another string) *AlertFull {
	a := fieldlessAlert(severity)
	a.FieldName = strPtrForTest("brand")
	if another != "" {
		a.AnotherFieldName = &another
	}
	return a
}

var bothSeverities = []api.IssueSeverity{api.IssueSeverityBlocker, api.IssueSeverityWarning}

func TestValidateForAcceptsAColumnMapWithoutNewValue(t *testing.T) {
	for _, severity := range bothSeverities {
		for name, a := range map[string]*AlertFull{
			"no column":     fieldlessAlert(severity),
			"one column":    namedAlert(severity, ""),
			"two columns":   namedAlert(severity, "model"),
			"empty strings": namedEmpty(severity),
		} {
			for selector, spec := range map[string]AlertResolutionSpec{
				"ids":                {IDs: []int{7}},
				"initial_signatures": {InitialSignatures: []string{"ab12"}},
			} {
				spec.Action = "overwrite_value"
				spec.FieldNameToValue = map[string]string{"brand": "FIXED"}
				if err := spec.ValidateFor(a); err != nil {
					t.Errorf("%s, %s, %s: %v", severity, name, selector, err)
				}
				if err := spec.Validate(); err != nil {
					t.Errorf("%s, %s, %s: Validate: %v", severity, name, selector, err)
				}
			}
		}
	}
}

// namedEmpty names the columns as empty strings, which name no column.
func namedEmpty(severity api.IssueSeverity) *AlertFull {
	a := fieldlessAlert(severity)
	a.FieldName = strPtrForTest("")
	a.AnotherFieldName = strPtrForTest("")
	return a
}

func TestValidateForKeepsNewValueOnANamedColumn(t *testing.T) {
	for _, severity := range bothSeverities {
		a := namedAlert(severity, "")
		for _, value := range []string{"FIXED", ""} {
			spec := AlertResolutionSpec{Action: "overwrite_value", IDs: []int{7}, NewValue: strPtrForTest(value)}
			if err := spec.ValidateFor(a); err != nil {
				t.Errorf("%s: new_value %q: %v", severity, value, err)
			}
			if got := spec.ToRequest().NewValue; got == nil || *got != value {
				t.Errorf("%s: new_value %q reaches the wire as %v", severity, value, got)
			}
		}
		spec := AlertResolutionSpec{Action: "overwrite_value", IDs: []int{7}, AnotherFieldNewValue: strPtrForTest("x")}
		if err := spec.ValidateFor(a); qerrors.GetExitCode(err) != qerrors.ExitBadUsage {
			t.Errorf("%s: another_field_new_value alone on a one-column alert: got %v, want exit 2", severity, err)
		}
		if err := spec.ValidateFor(namedAlert(severity, "model")); err != nil {
			t.Errorf("%s: another_field_new_value alone on a two-column alert: %v", severity, err)
		}
	}
}

func TestValidateForRefusesAValuelessOverwrite(t *testing.T) {
	for _, severity := range bothSeverities {
		for name, tc := range map[string]struct {
			a    *AlertFull
			spec AlertResolutionSpec
			want string
		}{
			"named, nothing":      {namedAlert(severity, ""), AlertResolutionSpec{IDs: []int{7}}, "new_value|field_name_to_value"},
			"named, an empty map": {namedAlert(severity, ""), AlertResolutionSpec{IDs: []int{7}, FieldNameToValue: map[string]string{}}, "new_value|field_name_to_value"},
			"no column, new_value": {fieldlessAlert(severity), AlertResolutionSpec{IDs: []int{7}, NewValue: strPtrForTest("x")},
				"spec.field_name_to_value is required"},
			"no column, an empty map": {fieldlessAlert(severity), AlertResolutionSpec{IDs: []int{7}, FieldNameToValue: map[string]string{}},
				"spec.field_name_to_value is required"},
			"a map, no rows": {fieldlessAlert(severity), AlertResolutionSpec{FieldNameToValue: map[string]string{"brand": "x"}},
				"ids|initial_signatures"},
		} {
			tc.spec.Action = "overwrite_value"
			err := tc.spec.ValidateFor(tc.a)
			if code := qerrors.GetExitCode(err); err == nil || code != qerrors.ExitBadUsage {
				t.Errorf("%s, %s: got %v (exit %d), want exit 2", severity, name, err, code)
				continue
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s, %s: error must mention %q, got %v", severity, name, tc.want, err)
			}
		}
	}
}

// The map exemption keys on plain overwrite_value: the compound keyword
// action still needs new_value, whatever columns the alert names.
func TestKeywordOverwriteStillRequiresNewValue(t *testing.T) {
	spec := AlertResolutionSpec{
		Action: string(api.AlertActionValidationAddANewKeywordOverwriteValue),
		IDs:    []int{7}, FieldNameToValue: map[string]string{"brand": "x"},
	}
	for _, a := range []*AlertFull{namedAlert(api.IssueSeverityBlocker, ""), fieldlessAlert(api.IssueSeverityBlocker)} {
		if err := spec.ValidateFor(a); err == nil || !strings.Contains(err.Error(), "spec.new_value is required") {
			t.Errorf("want new_value required, got %v", err)
		}
	}
}

func TestValidateRefusesAnEmptyColumnInTheMap(t *testing.T) {
	spec := AlertResolutionSpec{Action: "overwrite_value", IDs: []int{7}, FieldNameToValue: map[string]string{"": "x"}}
	if err := spec.Validate(); qerrors.GetExitCode(err) != qerrors.ExitBadUsage {
		t.Errorf("got %v, want exit 2", err)
	}
}

func TestFieldsForLeavesAnUnaffectedContractAlone(t *testing.T) {
	a := fieldlessAlert(api.IssueSeverityBlocker)
	for _, action := range []string{"map_value", "delete_row", string(api.AlertActionValidationAddANewKeywordOverwriteValue)} {
		got, want := FieldsFor(a, action), api.ActionFieldsFor(a.Severity, action)
		if !slices.Equal(got.Required, want.Required) || !slices.Equal(got.Optional, want.Optional) || len(got.OneOf) != len(want.OneOf) {
			t.Errorf("FieldsFor(%s) = %+v, want %+v", action, got, want)
		}
	}
	if got := FieldsFor(nil, "overwrite_value"); len(got.OneOf) != 2 {
		t.Errorf("FieldsFor(nil) = %+v, want the severity contract", got)
	}
}

func TestSkeletonOfAFieldlessOverwriteAsksForTheMap(t *testing.T) {
	out := Skeleton(fieldlessAlert(api.IssueSeverityBlocker), "overwrite_value", nil)
	if !strings.Contains(out, "\n  field_name_to_value:\n") {
		t.Errorf("field_name_to_value must be a bare required key:\n%s", out)
	}
	if strings.Contains(out, "  new_value:") || strings.Contains(out, "# new_value:") || strings.Contains(out, "another_field_new_value:") {
		t.Errorf("a fieldless alert's skeleton must not offer new_value or another_field_new_value:\n%s", out)
	}
	res, err := ParseResolution([]byte(out))
	if err != nil {
		t.Fatalf("the skeleton does not parse: %v\n%s", err, out)
	}
	if err := res.Spec.ValidateFor(fieldlessAlert(api.IssueSeverityBlocker)); err == nil {
		t.Error("an unedited skeleton must be refused")
	}
}

func TestSkeletonOfANamedOverwriteOffersTheValueGroup(t *testing.T) {
	out := Skeleton(namedAlert(api.IssueSeverityBlocker, ""), "overwrite_value", nil)
	for _, want := range []string{"# set exactly one of: new_value, field_name_to_value\n", "  # new_value:\n", "  # field_name_to_value:\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("skeleton must carry %q:\n%s", want, out)
		}
	}
}

func TestOverwriteValueRunsFromResolveFlags(t *testing.T) {
	for _, severity := range bothSeverities {
		if NeedsManifest(severity, VerbResolve, "overwrite_value") {
			t.Errorf("%s: overwrite_value needs a manifest, want --row-id and --set: %v",
				severity, ManifestInputNames(severity, VerbResolve, "overwrite_value"))
		}
		if !NeedsManifest(severity, VerbPropose, "overwrite_value") {
			t.Errorf("%s: alert propose has no row flags, so overwrite_value needs a manifest", severity)
		}
		got := ManifestInputNames(severity, VerbResolve, string(api.AlertActionValidationAddANewKeywordOverwriteValue))
		if !slices.Equal(got, []string{"new_value"}) {
			t.Errorf("%s: keyword overwrite manifest inputs = %v, want [new_value]", severity, got)
		}
	}
	a := fieldlessAlert(api.IssueSeverityBlocker)
	if got, want := FlagForm(a, "overwrite_value"), "qctl alert resolve 9 --action overwrite_value --row-id <id> --set <column>=<value>"; got != want {
		t.Errorf("FlagForm = %q, want %q", got, want)
	}
}

// NEXT ACTIONS lists what the alert offers: a fieldless alert offers no
// keyword action, so none is suggested, and overwrite_value runs from flags.
func TestNextActionsOfAFieldlessAlertFollowTheLiveList(t *testing.T) {
	for _, severity := range bothSeverities {
		out := RenderNextActionsPlain(fieldlessAlert(severity), noTerminal)
		if !strings.Contains(out, "qctl alert resolve 9 --action overwrite_value --row-id <id> --set <column>=<value>\n") {
			t.Errorf("%s: want the flag form of overwrite_value:\n%s", severity, out)
		}
		if strings.Contains(out, "validation_add_a_new_keyword") || strings.Contains(out, "map_value") {
			t.Errorf("%s: suggests an action the alert does not offer:\n%s", severity, out)
		}
	}
}
