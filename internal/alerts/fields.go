package alerts

import (
	"slices"

	"github.com/qlustered/qctl/internal/api"
)

// FieldsFor returns the request fields action expects on a: api.ActionFieldsFor
// for a's severity, narrowed by the columns a names when that contract carries
// api.ValueGroup. On an alert that names no column, field_name_to_value is
// required and new_value and another_field_new_value are not read. On one that
// names another_field_name, another_field_new_value joins the group.
func FieldsFor(a *AlertFull, action string) api.ActionFields {
	var severity api.IssueSeverity
	if a != nil {
		severity = a.Severity
	}
	fields := api.ActionFieldsFor(severity, action)
	group := slices.IndexFunc(fields.OneOf, func(g []string) bool { return slices.Equal(g, api.ValueGroup) })
	if a == nil || group < 0 {
		return fields
	}
	switch {
	case isBlank(a.FieldName) && isBlank(a.AnotherFieldName):
		fields.OneOf = slices.Delete(slices.Clone(fields.OneOf), group, group+1)
		fields.Required = append(slices.Clone(fields.Required), "field_name_to_value")
		fields.Optional = slices.DeleteFunc(slices.Clone(fields.Optional), func(name string) bool {
			return name == "another_field_new_value"
		})
	case !isBlank(a.AnotherFieldName) && slices.Contains(fields.Optional, "another_field_new_value"):
		fields.OneOf = slices.Clone(fields.OneOf)
		fields.OneOf[group] = []string{"new_value", "another_field_new_value", "field_name_to_value"}
		fields.Optional = slices.DeleteFunc(slices.Clone(fields.Optional), func(name string) bool {
			return name == "another_field_new_value"
		})
	}
	return fields
}

// isBlank reports whether s is nil or empty.
func isBlank(s *string) bool {
	return s == nil || *s == ""
}
