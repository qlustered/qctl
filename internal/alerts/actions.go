package alerts

import (
	"fmt"
	"slices"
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

var resolveRowFlags = map[string]string{
	"ids":                 "--row-id",
	"field_name_to_value": "--set",
	"reason":              "--reason",
	"columns":             "--drop-columns",
	"future_files_policy": "--future-files-policy",
}

// FlagFor returns the flag of verb's --action path that supplies field for an
// issue of severity, and "" when no flag does.
func FlagFor(severity api.IssueSeverity, verb Verb, field string) string {
	if severity != api.IssueSeverityWarning && field == "comment" {
		return "--comment"
	}
	if verb == VerbResolve {
		return resolveRowFlags[field]
	}
	return ""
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
	case "columns":
		return flag + " <column>"
	case "future_files_policy":
		return flag + " <" + strings.Join(api.EnumValues[api.FutureFilesPolicy](), "|") + ">"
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
// each required field no flag supplies, and as "a|b" each one-of group none of
// whose members a flag supplies.
func ManifestInputNames(severity api.IssueSeverity, verb Verb, action string) []string {
	fields := api.ActionFieldsFor(severity, action)
	var names []string
	for _, name := range fields.Required {
		if FlagFor(severity, verb, name) == "" {
			names = append(names, name)
		}
	}
	for _, group := range fields.OneOf {
		if GroupFlagField(severity, verb, group) == "" {
			names = append(names, strings.Join(group, "|"))
		}
	}
	return names
}

// GroupFlagField returns the first member of group a flag of verb's --action
// path supplies for an issue of severity, and "" when no flag supplies one.
func GroupFlagField(severity api.IssueSeverity, verb Verb, group []string) string {
	for _, name := range group {
		if FlagFor(severity, verb, name) != "" {
			return name
		}
	}
	return ""
}

// RequiredFlagArgs is the suffix a suggested `--action <action>` line of verb
// needs, each as ` <flag> <placeholder>`: one for each required field a flag
// supplies, then one for each one-of group, naming its GroupFlagField. It is
// "" when the line needs none.
func RequiredFlagArgs(severity api.IssueSeverity, verb Verb, action string) string {
	fields := api.ActionFieldsFor(severity, action)
	var b strings.Builder
	for _, name := range fields.Required {
		if flag := FlagFor(severity, verb, name); flag != "" {
			b.WriteString(" " + flagPlaceholder(name, flag))
		}
	}
	for _, group := range fields.OneOf {
		if name := GroupFlagField(severity, verb, group); name != "" {
			b.WriteString(" " + flagPlaceholder(name, FlagFor(severity, verb, name)))
		}
	}
	return b.String()
}

// OptionalFlagArgs is the suffix naming, each in brackets, the optional fields
// of action a flag of verb's --action path supplies, and "" when there are
// none.
func OptionalFlagArgs(severity api.IssueSeverity, verb Verb, action string) string {
	var b strings.Builder
	for _, name := range api.ActionFieldsFor(severity, action).Optional {
		if flag := FlagFor(severity, verb, name); flag != "" {
			b.WriteString(" [" + flagPlaceholder(name, flag) + "]")
		}
	}
	return b.String()
}

// FlagForm is the `qctl alert resolve` line that runs action on a with
// flags: its required flags with placeholders, then its optional ones in
// brackets. upload_file_again's line ends with --upload-file <path>.
func FlagForm(a *AlertFull, action string) string {
	upload := ""
	if action == string(api.AlertActionUploadFileAgain) {
		upload = " --upload-file <path>"
	}
	return fmt.Sprintf("qctl alert resolve %d --action %s%s%s%s", a.ID, action,
		RequiredFlagArgs(a.Severity, VerbResolve, action), OptionalFlagArgs(a.Severity, VerbResolve, action), upload)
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
// stricter check the --action path runs after it.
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
// against a once ValidateAction has passed. A blocker gets only
// CheckDroppedColumns. For a warning it refuses, with exit 2, an action
// needing a field no flag of verb supplies, naming the --dry-run generator,
// then applies AlertResolutionSpec.ValidateFor.
func CheckFlagAction(a *AlertFull, verb Verb, spec AlertResolutionSpec) error {
	if !IsWarning(a) {
		return CheckDroppedColumns(a, spec.Action, spec.Columns)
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

// CheckProposable refuses, with exit 2, a proposal of action on a when the
// action catalog entry of its alert_resolve key is not proposable: the
// blocker entry when the issue type offers action as a blocker, else the
// warning one. It passes an action the catalog has no entry for.
func CheckProposable(a *AlertFull, action string) error {
	if a == nil || action == "" {
		return nil
	}
	entry, ok := resolveKeyEntry(a.IssueType, action)
	if !ok || entry.Proposable == "" || entry.Proposable == proposable {
		return nil
	}
	msg := fmt.Sprintf("action %q on a %s alert cannot be proposed: the backend's action catalog marks it %s, "+
		"so it is never stored as a change proposal", action, a.IssueType, entry.Proposable)
	if entry.Proposable == "direct_only" {
		msg += fmt.Sprintf(".\nRun it directly with: qctl alert resolve %d --action %s\n"+
			"or, when the table's change review policy does not let your role resolve it, ask someone it does", a.ID, action)
	}
	return qerrors.NewBadUsage(msg)
}

// proposable is the ActionCatalogEntry.Proposable of an action a change
// proposal can carry.
const proposable = "proposable"

// resolveKeyEntry is the catalog entry for resolving an issue of issueType
// with action: the blocker one when issueType offers action as a blocker,
// else the warning one.
func resolveKeyEntry(issueType api.AlertType, action string) (api.ActionCatalogEntry, bool) {
	for _, severity := range []api.IssueSeverity{api.IssueSeverityBlocker, api.IssueSeverityWarning} {
		if slices.Contains(api.IssueTypeActionsFor(severity)[string(issueType)], action) {
			return api.ActionCatalogFor(severity).Entry(string(issueType), action)
		}
	}
	return api.ActionCatalogEntry{}, false
}
