package alerts

import (
	"fmt"
	"strings"

	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
)

// AllowedActions returns the actions the fetched issue, of either severity,
// offers this caller.
//
// This list — not any compiled-in table — is authoritative. The backend
// filters it by the caller's role and by per-issue runtime checks, and the
// static x-issue-type-alert-actions map in the spec is an upper bound by
// the backend's own description.
func AllowedActions(a *AlertFull) []string {
	if a == nil || a.AlertActionsList == nil {
		return nil
	}
	out := make([]string, 0, len(*a.AlertActionsList))
	for _, action := range *a.AlertActionsList {
		out = append(out, string(action))
	}
	return out
}

// IsWarning reports whether a is an issue of severity warning.
func IsWarning(a *AlertFull) bool {
	return a != nil && a.Severity == api.IssueSeverityWarning
}

// isParked reports whether the alert is waiting on a schema migration rather
// than on the caller.
//
// The backend deliberately withholds the action list in exactly this state:
// alert_enricher.py AlertEnricher._enrich skips populating alert_actions_list
// when `resolve_after_migration and not resolved`, and the wire schema says
// why — "This alert will be resolved after the migration. So don't provide
// any action items for the user." A resolved alert is NOT parked: the
// migration landed and the backend already closed it.
func isParked(a *AlertFull) bool {
	if a == nil || a.ResolveAfterMigration == nil || !*a.ResolveAfterMigration {
		return false
	}
	return a.Resolved == nil || !*a.Resolved
}

// ActionPrompts reports whether `qctl alert resolve` asks for confirmation
// before it sends action.
func ActionPrompts(action string) bool {
	return action == string(api.AlertActionApplyMigration)
}

// YesFlag is the suffix a suggested `qctl alert resolve --action <action>`
// line needs: " --yes" when ActionPrompts(action) and canPrompt is false, so
// the line runs where no prompt can be answered, and "" otherwise.
func YesFlag(action string, canPrompt bool) string {
	if ActionPrompts(action) && !canPrompt {
		return " --yes"
	}
	return ""
}

// Verb is the command an --action line runs.
type Verb string

// The two verbs that take --action.
const (
	VerbResolve Verb = "resolve"
	VerbPropose Verb = "propose"
)

// blockerFlagFields maps a request field to the `qctl alert resolve` /
// `qctl alert propose` flag that supplies it for a blocker.
var blockerFlagFields = map[string]string{
	"comment": "--comment",
}

// warningResolveFlagFields maps a request field to the `qctl alert resolve`
// flag that supplies it for a warning.
var warningResolveFlagFields = map[string]string{
	"ids":                 "--row-id",
	"field_name_to_value": "--set",
	"reason":              "--reason",
}

// flagFields is the field-to-flag map of verb's --action path for an issue
// of severity. `qctl alert propose` supplies no field by flag for a warning.
func flagFields(severity api.IssueSeverity, verb Verb) map[string]string {
	if severity != api.IssueSeverityWarning {
		return blockerFlagFields
	}
	if verb == VerbPropose {
		return nil
	}
	return warningResolveFlagFields
}

// FlagFor returns the flag of verb's --action path that supplies field for an
// issue of severity, and "" when no flag does.
func FlagFor(severity api.IssueSeverity, verb Verb, field string) string {
	return flagFields(severity, verb)[field]
}

// flagPlaceholder is field's flag followed by a placeholder for its value.
func flagPlaceholder(field, flag string) string {
	switch field {
	case "ids":
		return flag + " <id>"
	case "field_name_to_value":
		return flag + " <column>=<value>"
	case "reason":
		return flag + ` "<text>"`
	}
	return flag + " <text>"
}

// NeedsManifest reports whether action, on an issue of severity, needs a
// request field that no flag of verb's --action path supplies, so only an -f
// manifest can send it.
func NeedsManifest(severity api.IssueSeverity, verb Verb, action string) bool {
	return len(ManifestInputNames(severity, verb, action)) > 0
}

// ManifestInputNames lists the inputs of action that make NeedsManifest true:
// each required field no flag supplies, and each one-of group as "a|b".
func ManifestInputNames(severity api.IssueSeverity, verb Verb, action string) []string {
	fields := api.ActionFieldsFor(severity, action)
	flags := flagFields(severity, verb)
	var names []string
	for _, name := range fields.Required {
		if _, ok := flags[name]; !ok {
			names = append(names, name)
		}
	}
	for _, group := range fields.OneOf {
		names = append(names, strings.Join(group, "|"))
	}
	return names
}

// RequiredFlagArgs is the suffix a suggested `--action <action>` line of verb
// needs for the required fields a flag supplies, each as ` <flag>
// <placeholder>`, and "" when it needs none.
func RequiredFlagArgs(severity api.IssueSeverity, verb Verb, action string) string {
	flags := flagFields(severity, verb)
	var b strings.Builder
	for _, name := range api.ActionFieldsFor(severity, action).Required {
		if flag, ok := flags[name]; ok {
			b.WriteString(" " + flagPlaceholder(name, flag))
		}
	}
	return b.String()
}

// OptionalFlagArgs is the suffix naming, each in brackets, the optional fields
// of action a flag of verb's --action path supplies, and "" when there are
// none.
func OptionalFlagArgs(severity api.IssueSeverity, verb Verb, action string) string {
	flags := flagFields(severity, verb)
	var b strings.Builder
	for _, name := range api.ActionFieldsFor(severity, action).Optional {
		if flag, ok := flags[name]; ok {
			b.WriteString(" [" + flagPlaceholder(name, flag) + "]")
		}
	}
	return b.String()
}

// FlagForm is the `qctl alert resolve` line that runs action on a with
// flags: its required flags with placeholders, then its optional ones in
// brackets.
func FlagForm(a *AlertFull, action string) string {
	return fmt.Sprintf("qctl alert resolve %d --action %s%s%s", a.ID, action,
		RequiredFlagArgs(a.Severity, VerbResolve, action), OptionalFlagArgs(a.Severity, VerbResolve, action))
}

// FansOutAcrossSources reports actions whose cross-source reach the NEXT ACTIONS footer describes.
func FansOutAcrossSources(action string) bool {
	switch action {
	case string(api.AlertActionMapValue),
		string(api.AlertActionMapValueForField),
		string(api.AlertActionValidationAddANewKeywordMapValue),
		string(api.AlertActionValidationAddANewKeywordMapValueForField),
		string(api.AlertActionDefineDatetimeFormat),
		string(api.AlertActionDefineDatetimeFormatForField),
		string(api.AlertActionDefineDateFormat),
		string(api.AlertActionDefineDateFormatForField),
		string(api.AlertActionAllowMultiFormatsNDefineDatetimeFormat),
		string(api.AlertActionAllowMultiFormatsNDefineDatetimeFormatForField),
		string(api.AlertActionAllowMultiFormatsNDefineDateFormat),
		string(api.AlertActionAllowMultiFormatsNDefineDateFormatForField),
		string(api.AlertActionAcceptGtinPrefix),
		string(api.AlertActionSetValueToTrue),
		string(api.AlertActionSetValueToTrueForField),
		string(api.AlertActionSetValueToFalse),
		string(api.AlertActionSetValueToFalseForField),
		string(api.AlertActionInferDatetimeFormat),
		string(api.AlertActionInferDatetimeFormatForField),
		string(api.AlertActionAcceptVinManufacturerCode):
		return true
	}
	return false
}

// AcceptedPrefix names what the action accepts for the table when it is one of
// the two prefix-accepting actions, and returns "" for every other action.
//
// Both accept a prefix of the issue's value and resolve every open issue of
// the type whose value carries it (_handle_accept_prefix and
// _resolve_prefix_siblings, atlas capi/capi/controllers/alert_controller.py).
// "Manufacturer code" rather than "prefix" for the VIN one: its key is the
// VIN's first three characters, followed by characters 12 to 14 when the third
// is 9 (VinField.prefix_candidates, common/common/reference_validators/vin/field.py).
func AcceptedPrefix(action string) string {
	switch action {
	case string(api.AlertActionAcceptGtinPrefix):
		return "GTIN prefix"
	case string(api.AlertActionAcceptVinManufacturerCode):
		return "manufacturer code"
	}
	return ""
}

// ValidateAction checks action against the issue's own offered list. The
// backend rejects an unoffered action with a 422; catching it here saves a
// round trip and names the alternatives.
//
// The offered list is ALL it checks: --action can name a parameterised
// blocker action (map_value, define_datetime_format, ...), and qctl sends it
// and lets the backend answer with its own 422. CheckFlagAction is the
// stricter check the --action path runs on a warning.
//
// Every rejection is bad usage (exit 2).
func ValidateAction(a *AlertFull, action string) error {
	if a == nil {
		return qerrors.NewBadUsage("no alert to validate the action against")
	}
	allowed := AllowedActions(a)
	if len(allowed) == 0 {
		// Before the generic message, because for a parked alert both of its
		// guesses are wrong: it is not resolved, and no role produces actions.
		if isParked(a) {
			return qerrors.NewBadUsagef(
				"alert %d is parked behind a schema migration: the backend resolves it when the "+
					"migration lands, so it offers no actions in the meantime.\n"+
					"Watch the migration with: qctl describe table-schema %d",
				a.ID, a.DatasetID)
		}
		if IsDuplicateGroupHold(a.IssueType) && (a.Resolved == nil || !*a.Resolved) {
			if IsWarning(a) {
				return qerrors.NewBadUsagef(
					"alert %d is a warning about a duplicate group and offers no actions: "+
						"the group, not the warning, carries the decision.\n"+
						"See the group with: %s",
					a.ID, findWarningDuplicateGroupCommand(a))
			}
			return qerrors.NewBadUsagef(
				"alert %d holds rows for a duplicate group and offers no actions: "+
					"the group's decision is what settles them.\n"+
					"See the group with: %s",
				a.ID, FindDuplicateGroupCommand(a, holdRowKind(a.IssueType)))
		}
		return qerrors.NewBadUsagef(
			"alert %d offers no actions you can run "+
				"(it may already be resolved, or resolving it may need a different role)", a.ID)
	}
	for _, candidate := range allowed {
		if candidate == action {
			return nil
		}
	}
	return qerrors.NewBadUsagef("action %q is not offered by alert %d; allowed actions are: %s",
		action, a.ID, strings.Join(allowed, ", "))
}

// findWarningDuplicateGroupCommand is the command that shows the duplicate
// group of a warning on a row the group let load.
func findWarningDuplicateGroupCommand(a *AlertFull) string {
	if group := HoldGroupID(a); group != "" {
		return fmt.Sprintf("qctl describe duplicate-group %s --table-id %d", group, a.DatasetID)
	}
	return fmt.Sprintf("qctl get duplicate-groups --table-id %d --row-id <the warned row's id> "+
		"(add --include-ended once the group has ended)", a.DatasetID)
}

// CheckFlagAction checks spec, built from the flags of verb's --action path,
// against a once ValidateAction has passed. A blocker passes unchecked. For a
// warning it refuses, with exit 2, an action needing a field no flag of verb
// supplies, naming the --dry-run generator, then applies
// AlertResolutionSpec.ValidateFor.
func CheckFlagAction(a *AlertFull, verb Verb, spec AlertResolutionSpec) error {
	if !IsWarning(a) {
		return nil
	}
	if NeedsManifest(a.Severity, verb, spec.Action) {
		return qerrors.NewBadUsagef(
			"action %q needs request fields (%s) that --action cannot supply — pass them in a manifest:\n"+
				"  qctl alert %s %d --action %s --dry-run > fix.yaml   # edit it\n"+
				"  qctl alert %s -f fix.yaml",
			spec.Action, strings.Join(ManifestInputNames(a.Severity, verb, spec.Action), ", "),
			verb, a.ID, spec.Action, verb)
	}
	return spec.ValidateFor(a)
}
