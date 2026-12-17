package alert

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/commands/resolveexplain"
	"github.com/qlustered/qctl/internal/datasets"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/output"
	pkgmanifest "github.com/qlustered/qctl/internal/pkg/manifest"
	"github.com/spf13/cobra"
)

// commentThreadIDFlag is the resolve flag that sends comment_thread_id.
const commentThreadIDFlag = "comment-thread-id"

// dropColumnsFlag and futureFilesPolicyFlag are the resolve flags that send
// columns and future_files_policy.
const (
	dropColumnsFlag       = "drop-columns"
	futureFilesPolicyFlag = "future-files-policy"
)

// resolveInput is the one place the flag matrix is decided, so every refusal
// is spelled once and every arm downstream can assume a coherent combination.
type resolveInput struct {
	file    string
	alertID int
	action  string
	dryRun  bool
	verb    string // the command's name: resolve or propose
	// fileID is --file-id, 0 when it was not given or the command has no such
	// flag.
	fileID int
	// keyColumns is --key-columns and noKeyColumns --no-key-columns.
	keyColumns   []string
	noKeyColumns bool
	// comment is --comment, nil when it was not given.
	comment *string
	// rowIDs is --row-id, de-duplicated in order; nil when it was not given.
	rowIDs []int
	// set is --set, nil when it was not given.
	set map[string]string
	// reason is --reason, nil when it was not given.
	reason *string
	// columns is --drop-columns, de-duplicated in order; nil when it was not
	// given.
	columns []string
	// futureFilesPolicy is --future-files-policy, nil when it was not given.
	futureFilesPolicy *string
	// rowFlags reports whether the command has the row flags.
	rowFlags bool
	// commentThreadID is --comment-thread-id, nil when it was not given or
	// the command has no such flag.
	commentThreadID *uuid.UUID
	// uploadFile is --upload-file, "" when it was not given or the command
	// has no such flag.
	uploadFile string
	// uploads reports whether the command has --upload-file.
	uploads bool
}

// valueFlag names the first of --row-id, --set, --reason, --drop-columns and
// --future-files-policy given, "" when none is.
func (in resolveInput) valueFlag() string {
	switch {
	case in.rowIDs != nil:
		return "--row-id"
	case in.set != nil:
		return "--set"
	case in.reason != nil:
		return "--reason"
	case in.columns != nil:
		return "--drop-columns"
	case in.futureFilesPolicy != nil:
		return "--future-files-policy"
	}
	return ""
}

// givenValueFlags lists the request field of each of --row-id, --set,
// --reason, --drop-columns and --future-files-policy given, in that order.
func (in resolveInput) givenValueFlags() []string {
	var fields []string
	if in.rowIDs != nil {
		fields = append(fields, "ids")
	}
	if in.set != nil {
		fields = append(fields, "field_name_to_value")
	}
	if in.reason != nil {
		fields = append(fields, "reason")
	}
	if in.columns != nil {
		fields = append(fields, "columns")
	}
	if in.futureFilesPolicy != nil {
		fields = append(fields, "future_files_policy")
	}
	return fields
}

// keyFlag names the key flag given, "" when neither is.
func (in resolveInput) keyFlag() string {
	switch {
	case len(in.keyColumns) > 0:
		return "--key-columns"
	case in.noKeyColumns:
		return "--no-key-columns"
	}
	return ""
}

// spec is the resolution the flags name.
func (in resolveInput) spec() alerts.AlertResolutionSpec {
	spec := alerts.AlertResolutionSpec{Action: in.action, KeyColumns: in.keyColumns}
	if in.fileID != 0 {
		spec.StoredItemID = &in.fileID
	}
	if in.noKeyColumns {
		spec.NoKeyColumns = &in.noKeyColumns
	}
	spec.Comment = in.comment
	spec.IDs = in.rowIDs
	spec.FieldNameToValue = in.set
	spec.Reason = in.reason
	spec.Columns = in.columns
	spec.FutureFilesPolicy = in.futureFilesPolicy
	spec.CommentThreadID = in.commentThreadID
	return spec
}

// resolveInputs enforces the matrix. Every failure is exit 2 and names the fix.
//
// It runs BEFORE cmdutil.Bootstrap on purpose: a wrong combination of flags
// must cost nothing, not a token lookup.
func resolveInputs(cmd *cobra.Command, args []string) (resolveInput, error) {
	in := resolveInput{verb: cmd.Name()}
	in.file, _ = cmd.Flags().GetString("filename")
	in.action, _ = cmd.Flags().GetString("action")
	in.dryRun, _ = cmd.Flags().GetBool("dry-run")
	failFast, _ := cmd.Flags().GetBool("fail-fast")
	if err := in.readValueFlags(cmd); err != nil {
		return in, err
	}
	if err := in.checkSuggestionFlag(cmd); err != nil {
		return in, err
	}

	switch {
	case in.file != "" && len(args) == 1:
		return in, qerrors.NewBadUsage(
			"cannot use -f together with an alert id: with -f the id comes from each document's metadata.id")
	case in.file == "" && len(args) == 0:
		return in, qerrors.NewBadUsage(
			"give an alert id or a manifest:\n" +
				"  qctl alert " + in.verb + " <alert-id> --action <action>\n" +
				"  qctl alert " + in.verb + " -f <file.yaml>")
	}

	if in.file != "" {
		return in, in.checkFileFlags()
	}
	if err := in.checkDryRunFlags(); err != nil {
		return in, err
	}

	if failFast {
		return in, qerrors.NewBadUsage("--fail-fast applies only to -f, which names the documents it would stop at")
	}
	if format, _ := cmd.Flags().GetString("output"); in.dryRun && (format == string(output.FormatJSON) || format == string(output.FormatName)) {
		return in, qerrors.NewBadUsagef(
			"--dry-run writes a YAML manifest; it cannot be combined with -o %s (use -o yaml or drop -o)", format)
	}
	return in.withAlertID(args[0])
}

// readValueFlags reads --file-id, the key flags, --comment,
// --comment-thread-id, --upload-file and the row flags into in.
func (in *resolveInput) readValueFlags(cmd *cobra.Command) error {
	if cmd.Flags().Lookup("file-id") != nil {
		id, _, err := cmdutil.PositiveIDFlag(cmd, "file-id")
		if err != nil {
			return err
		}
		in.fileID = id
	}
	if err := in.readKeyFlags(cmd); err != nil {
		return err
	}
	if cmd.Flags().Changed("comment") {
		comment, _ := cmd.Flags().GetString("comment")
		if err := cmdutil.ValidateCommentText("--comment", comment); err != nil {
			return err
		}
		in.comment = &comment
	}
	if cmd.Flags().Changed(commentThreadIDFlag) {
		value, _ := cmd.Flags().GetString(commentThreadIDFlag)
		id, err := cmdutil.ParseUUIDArg(value, "--"+commentThreadIDFlag)
		if err != nil {
			return err
		}
		in.commentThreadID = &id
	}
	if cmd.Flags().Lookup(uploadFileFlag) != nil {
		in.uploads = true
		in.uploadFile, _ = cmd.Flags().GetString(uploadFileFlag)
		if cmd.Flags().Changed(uploadFileFlag) && in.uploadFile == "" {
			return qerrors.NewBadUsage("--upload-file names no file: give the path of the file to upload")
		}
	}
	return in.readRowFlags(cmd)
}

// readRowFlags reads --row-id, --set, --reason, --drop-columns and
// --future-files-policy into in. A command that does not register them reads
// none.
func (in *resolveInput) readRowFlags(cmd *cobra.Command) error {
	if cmd.Flags().Lookup("row-id") == nil {
		return nil
	}
	in.rowFlags = true
	if cmd.Flags().Changed("row-id") {
		ids, _ := cmd.Flags().GetIntSlice("row-id")
		seen := make(map[int]bool, len(ids))
		in.rowIDs = make([]int, 0, len(ids))
		for _, id := range ids {
			if id <= 0 {
				return qerrors.NewBadUsagef("invalid --row-id %d: expected a positive row id", id)
			}
			if !seen[id] {
				seen[id] = true
				in.rowIDs = append(in.rowIDs, id)
			}
		}
	}
	if cmd.Flags().Changed("set") {
		pairs, _ := cmd.Flags().GetStringArray("set")
		set, err := parseSetPairs(pairs)
		if err != nil {
			return err
		}
		in.set = set
	}
	if cmd.Flags().Changed("reason") {
		reason, _ := cmd.Flags().GetString("reason")
		if reason == "" && slices.Contains(api.AlertActionFields[in.action].Required, "reason") {
			return qerrors.NewBadUsagef("--reason cannot be empty: action %q requires a reason", in.action)
		}
		if reason == "" {
			return qerrors.NewBadUsage("--reason cannot be empty: omit it to record no reason")
		}
		in.reason = &reason
	}
	return in.readDropColumnsFlags(cmd)
}

// readDropColumnsFlags reads --drop-columns, de-duplicated in order, and
// --future-files-policy into in.
func (in *resolveInput) readDropColumnsFlags(cmd *cobra.Command) error {
	if cmd.Flags().Changed(dropColumnsFlag) {
		columns, _ := cmd.Flags().GetStringSlice(dropColumnsFlag)
		if len(columns) == 0 {
			return qerrors.NewBadUsage("--drop-columns names no column: give one or more")
		}
		in.columns = make([]string, 0, len(columns))
		for _, column := range columns {
			if !slices.Contains(in.columns, column) {
				in.columns = append(in.columns, column)
			}
		}
	}
	if cmd.Flags().Changed(futureFilesPolicyFlag) {
		policy, _ := cmd.Flags().GetString(futureFilesPolicyFlag)
		if err := datasets.CheckFutureFilesPolicy("--"+futureFilesPolicyFlag, policy); err != nil {
			return err
		}
		in.futureFilesPolicy = &policy
	}
	return nil
}

// parseSetPairs reads --set's column=value pairs. The value may be empty and
// may contain '='; the column may not be empty or repeated.
func parseSetPairs(pairs []string) (map[string]string, error) {
	set := make(map[string]string, len(pairs))
	for _, pair := range pairs {
		column, value, ok := strings.Cut(pair, "=")
		if !ok || column == "" {
			return nil, qerrors.NewBadUsagef("invalid --set %q: expected <column>=<value>", pair)
		}
		if _, dup := set[column]; dup {
			return nil, qerrors.NewBadUsagef("--set names column %q twice: give each column once", column)
		}
		set[column] = value
	}
	return set, nil
}

// valueFlagField is the request field a value flag sets.
func valueFlagField(flag string) string {
	switch flag {
	case "--row-id":
		return "ids"
	case "--set":
		return "field_name_to_value"
	case "--drop-columns":
		return "columns"
	case "--future-files-policy":
		return "future_files_policy"
	}
	return "reason"
}

// checkFileFlags refuses the flags -f takes from each document instead.
func (in resolveInput) checkFileFlags() error {
	switch {
	case in.action != "":
		return qerrors.NewBadUsage(
			"--action cannot be combined with -f: the action is spec.action in each document")
	case in.dryRun:
		return qerrors.NewBadUsage(
			"--dry-run generates a manifest from an alert id; it cannot be combined with -f")
	case in.fileID != 0:
		return qerrors.NewBadUsage(
			"--file-id cannot be combined with -f: the file is spec.stored_item_id in each document")
	case in.keyFlag() != "":
		return qerrors.NewBadUsagef(
			"%s cannot be combined with -f: the key choice is spec.key_columns or spec.no_key_columns in each document",
			in.keyFlag())
	case in.comment != nil:
		return qerrors.NewBadUsage(
			"--comment cannot be combined with -f: the comment is spec.comment in each document")
	case in.valueFlag() != "":
		return qerrors.NewBadUsagef(
			"%s cannot be combined with -f: set spec.%s in each document", in.valueFlag(), valueFlagField(in.valueFlag()))
	case in.commentThreadID != nil:
		return qerrors.NewBadUsage(
			"--comment-thread-id cannot be combined with -f: set spec.comment_thread_id in each document")
	case in.uploadFile != "":
		return qerrors.NewBadUsage(
			"--upload-file cannot be combined with -f: a manifest cannot carry a file to upload; " +
				"use qctl alert resolve <alert-id> --action upload_file_again --upload-file <path>")
	}
	return nil
}

// checkDryRunFlags refuses the flags --dry-run takes from the manifest it
// writes instead.
func (in resolveInput) checkDryRunFlags() error {
	switch {
	case !in.dryRun:
		return nil
	case in.fileID != 0:
		return qerrors.NewBadUsage(
			"--file-id cannot be combined with --dry-run: set spec.stored_item_id in the manifest it writes")
	case in.keyFlag() != "":
		return qerrors.NewBadUsagef(
			"%s cannot be combined with --dry-run: set spec.key_columns or spec.no_key_columns in the manifest it writes",
			in.keyFlag())
	case in.comment != nil:
		return qerrors.NewBadUsage(
			"--comment cannot be combined with --dry-run: set spec.comment in the manifest it writes")
	case in.valueFlag() != "":
		return qerrors.NewBadUsagef(
			"%s cannot be combined with --dry-run: set spec.%s in the manifest it writes",
			in.valueFlag(), valueFlagField(in.valueFlag()))
	case in.commentThreadID != nil:
		return qerrors.NewBadUsage(
			"--comment-thread-id cannot be combined with --dry-run: set spec.comment_thread_id in the manifest it writes")
	case in.uploadFile != "":
		return qerrors.NewBadUsage(
			"--upload-file cannot be combined with --dry-run: upload_file_again takes no manifest")
	}
	return nil
}

// readKeyFlags reads --key-columns and --no-key-columns, refusing both
// together and an empty --key-columns.
func (in *resolveInput) readKeyFlags(cmd *cobra.Command) error {
	if err := cmdutil.ValidateConflictingFlags(cmd, []string{"key-columns", "no-key-columns"}); err != nil {
		return err
	}
	in.keyColumns, _ = cmd.Flags().GetStringSlice("key-columns")
	in.noKeyColumns, _ = cmd.Flags().GetBool("no-key-columns")
	if cmd.Flags().Changed("key-columns") && len(in.keyColumns) == 0 {
		return qerrors.NewBadUsage("--key-columns names no column: give one or more, or --no-key-columns for a table with none")
	}
	return nil
}

func (in resolveInput) withAlertID(value string) (resolveInput, error) {
	id, err := strconv.Atoi(value)
	if err != nil || id <= 0 {
		return in, qerrors.NewBadUsagef("invalid alert ID: %s", value)
	}
	in.alertID = id
	if in.action == "" && !in.dryRun {
		return in, qerrors.NewBadUsagef(
			"--action is required: qctl alert %s %d --action <action>\n"+
				"list the actions this alert offers with: qctl describe alert %d", in.verb, id, id)
	}
	if in.fileID != 0 && !api.AlertActionFields[in.action].Accepts("stored_item_id") {
		return in, qerrors.NewBadUsagef(
			"--file-id names one file of the alert, and action %q takes no file (it does not read stored_item_id)",
			in.action)
	}
	if err := in.checkCommentFlags(); err != nil {
		return in, err
	}
	if err := in.checkUploadFlag(); err != nil {
		return in, err
	}
	if flag := in.keyFlag(); flag != "" && !api.AlertActionFields[in.action].Accepts("key_columns") {
		return in, qerrors.NewBadUsagef(
			"%s chooses a table's key columns on apply_migration, and action %q takes no key choice", flag, in.action)
	}
	if err := in.checkValueFlagsRead(); err != nil {
		return in, err
	}
	if err := in.checkDeleteRowFlags(); err != nil {
		return in, err
	}
	return in, in.checkDropColumnsFlags()
}

// checkDeleteRowFlags refuses, with exit 2, delete_row without --row-id on a
// command with the row flags. --dry-run passes.
func (in resolveInput) checkDeleteRowFlags() error {
	if in.action != string(api.AlertActionDeleteRow) || in.dryRun || !in.rowFlags || len(in.rowIDs) > 0 {
		return nil
	}
	return qerrors.NewBadUsagef("action %q needs --row-id, a quarantine row of the alert to delete:\n"+
		"  qctl alert %s %d --action %s --row-id <id>\n"+
		"or spec.ids in a manifest, which --dry-run writes:\n"+
		"  qctl alert %s %d --action %s --dry-run > delete.yaml",
		in.action, in.verb, in.alertID, in.action, in.verb, in.alertID, in.action)
}

// checkDropColumnsFlags refuses, with exit 2, drop_columns_no_longer_sent on
// a command with the row flags when a flag for one of its required fields is
// missing, or --reason is blank or longer than
// datasets.ColumnDeletionReasonMaxLength characters. --dry-run passes.
func (in resolveInput) checkDropColumnsFlags() error {
	if in.action != string(api.AlertActionDropColumnsNoLongerSent) || in.dryRun || !in.rowFlags {
		return nil
	}
	given := in.givenValueFlags()
	for _, name := range api.AlertActionFields[in.action].Required {
		if flag := alerts.FlagFor(api.IssueSeverityBlocker, alerts.VerbResolve, name); flag != "" && !slices.Contains(given, name) {
			return qerrors.NewBadUsagef("action %q needs %s:\n  qctl alert %s %d --action %s%s",
				in.action, flag, in.verb, in.alertID, in.action,
				alerts.RequiredFlagArgs(api.IssueSeverityBlocker, alerts.VerbResolve, in.action))
		}
	}
	if in.reason != nil {
		return alerts.CheckDropReason("--reason", *in.reason)
	}
	return nil
}

// checkCommentFlags refuses, with exit 2, a --comment the action does not
// read, a missing --comment the action requires, and a --comment-thread-id
// neither severity's contract for the action reads.
func (in resolveInput) checkCommentFlags() error {
	fields := api.AlertActionFields[in.action]
	switch {
	case in.comment != nil && !fields.Accepts("comment"):
		return qerrors.NewBadUsagef(
			"--comment says why files are trashed, and action %q takes no comment", in.action)
	case in.comment == nil && slices.Contains(fields.Required, "comment"):
		return qerrors.NewBadUsagef(
			"action %q needs --comment: why the files are trashed, recorded with each one\n"+
				"  qctl alert %s %d --action %s --comment <text>", in.action, in.verb, in.alertID, in.action)
	case in.commentThreadID != nil && !fields.Accepts("comment_thread_id") &&
		!api.WarningActionFields[in.action].Accepts("comment_thread_id"):
		return qerrors.NewBadUsagef(
			"--comment-thread-id names the note a keep or a fix follows, and action %q does not read comment_thread_id", in.action)
	}
	return nil
}

// checkUploadFlag refuses, with exit 2, a --upload-file with an action other
// than upload_file_again, and, on a command that has the flag,
// upload_file_again with --dry-run or without --upload-file.
func (in resolveInput) checkUploadFlag() error {
	switch {
	case in.uploadFile != "" && in.action != uploadFileAgain:
		return qerrors.NewBadUsagef(
			"--upload-file sends a file for action %s, and action %q uploads none", uploadFileAgain, in.action)
	case in.dryRun && in.action == uploadFileAgain && in.uploads:
		return qerrors.NewBadUsagef(
			"action %s takes no manifest, so --dry-run has nothing to write; run it with the file:\n"+
				"  qctl alert resolve %d --action %s --upload-file <path>", uploadFileAgain, in.alertID, uploadFileAgain)
	case in.uploadFile == "" && in.action == uploadFileAgain && in.uploads:
		return qerrors.NewBadUsagef(
			"action %s uploads the alert's file again: give the file with --upload-file\n"+
				"  qctl alert resolve %d --action %s --upload-file <path>", uploadFileAgain, in.alertID, uploadFileAgain)
	}
	return nil
}

// checkValueFlagsRead refuses, with exit 2, a --row-id, --set or --reason
// whose field neither severity's contract for the action reads.
func (in resolveInput) checkValueFlagsRead() error {
	for _, field := range in.givenValueFlags() {
		if !api.AlertActionFields[in.action].Accepts(field) && !api.WarningActionFields[in.action].Accepts(field) {
			return qerrors.NewBadUsagef("%s sets %s, and action %q does not read it",
				rowFlagFor(field), field, in.action)
		}
	}
	return nil
}

// rowFlagFor is the flag that sets field, one of the request fields
// givenValueFlags lists.
func rowFlagFor(field string) string {
	return alerts.FlagFor(api.IssueSeverityWarning, alerts.VerbResolve, field)
}

// checkRowFlags refuses, with exit 2, a --row-id, --set or --reason whose
// field alerts.FieldsFor(alert, action) does not read, then on a warning a
// required field or one-of group of the action that one of them supplies and
// none was given for.
func (in resolveInput) checkRowFlags(alert *alerts.AlertFull) error {
	fields := alerts.FieldsFor(alert, in.action)
	given := in.givenValueFlags()
	for _, field := range given {
		if !fields.Accepts(field) {
			return qerrors.NewBadUsagef("%s sets %s, and action %q does not read it on alert %d",
				rowFlagFor(field), field, in.action, alert.ID)
		}
	}
	if !alerts.IsWarning(alert) || alerts.NeedsManifest(alert.Severity, alerts.VerbResolve, in.action) {
		return nil
	}
	for _, name := range fields.Required {
		flag := alerts.FlagFor(alert.Severity, alerts.VerbResolve, name)
		if flag != "" && !slices.Contains(given, name) {
			return qerrors.NewBadUsagef("action %q needs %s:\n  %s", in.action, flag, alerts.FlagForm(alert, in.action))
		}
	}
	for _, group := range fields.OneOf {
		name := alerts.GroupFlagField(alert.Severity, alerts.VerbResolve, group)
		if name != "" && !slices.ContainsFunc(group, func(member string) bool { return slices.Contains(given, member) }) {
			return qerrors.NewBadUsagef("action %q needs %s:\n  %s", in.action,
				alerts.FlagFor(alert.Severity, alerts.VerbResolve, name), alerts.FlagForm(alert, in.action))
		}
	}
	return nil
}

// runResolveFile applies every document of path in file order.
func runResolveFile(cmd *cobra.Command, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		// Exit 1, not 2: an unreadable path is an I/O failure, not a manifest
		// qctl parsed and rejected. Same call as apply's readManifestDocuments.
		return fmt.Errorf("failed to read file %s: %w", path, err)
	}
	docs, err := pkgmanifest.SplitDocuments(data)
	if err != nil {
		return qerrors.Wrap(qerrors.ExitBadUsage, err, "failed to parse manifest")
	}
	if len(docs) == 0 {
		return qerrors.NewBadUsagef("no YAML documents found in %s", path)
	}

	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}
	client := alerts.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)

	failFast, _ := cmd.Flags().GetBool("fail-fast")

	w := cmdutil.NewResultWriter(cmd)
	var resolved []any
	var names []string
	runErr := pkgmanifest.Run(w.Human, docs, failFast, func(_ int, doc []byte) (string, error) {
		line, result, err := applyResolutionDocument(cmd, ctx, client, doc)
		if err == nil {
			resolved = append(resolved, result)
			names = append(names, alertName(result.ID))
		}
		return line, err
	})
	writeErr := w.WriteRun(len(docs), resolved, names...)
	if runErr != nil {
		return runErr
	}
	return writeErr
}

// applyResolutionDocument runs one document end to end: parse, envelope check,
// contract check, the alert's own action list, the prompt, and the call. It
// returns the outcome and the result document.
func applyResolutionDocument(cmd *cobra.Command, ctx *cmdutil.CommandContext, client *alerts.Client, doc []byte) (string, resolvedAlert, error) {
	res, err := alerts.ParseResolution(doc)
	if err != nil {
		return "", resolvedAlert{}, err
	}
	// apiVersion before kind, and an absent one refused like a wrong one —
	// the check every `qctl apply` manifest path makes, spelled the same way
	// (internal/commands/apply/dataset.go, cloud_source.go, linked_table.go,
	// review_policies.go). The generator emits the field and the guide calls it
	// part of the envelope, so parsing it and never reading it advertised a
	// version qctl would ignore on the day it started to matter.
	if res.APIVersion != pkgmanifest.APIVersionV1 {
		return "", resolvedAlert{}, qerrors.NewBadUsagef(
			"expected apiVersion '%s', got '%s'", pkgmanifest.APIVersionV1, res.APIVersion)
	}
	if res.Kind != alerts.AlertResolutionKind {
		return "", resolvedAlert{}, qerrors.NewBadUsagef(
			"kind %q is not accepted here: 'qctl alert resolve -f' takes %s", res.Kind, alerts.AlertResolutionKind)
	}
	alertID, err := res.AlertID()
	if err != nil {
		return "", resolvedAlert{}, err
	}
	if err := validateDocumentSpec(cmd, alertID, &res.Spec); err != nil {
		return "", resolvedAlert{}, err
	}

	token := ctx.Credential.AccessToken
	alert, err := client.GetAlert(token, alertID)
	if err != nil {
		return "", resolvedAlert{}, fmt.Errorf("failed to get alert %d: %w", alertID, err)
	}
	if err := res.Spec.ValidateAlert(alert); err != nil {
		return "", resolvedAlert{}, err
	}
	if err := res.Spec.ValidateFor(alert); err != nil {
		return "", resolvedAlert{}, err
	}
	if err := res.Spec.ValidateScopes(alert); err != nil {
		return "", resolvedAlert{}, err
	}
	if err := checkDependentAlert(alert); err != nil {
		return "", resolvedAlert{}, err
	}
	if err := confirmResolution(cmd, ctx, alert, &res.Spec, alerts.KeyChoiceManifest); err != nil {
		return "", resolvedAlert{}, err
	}

	response, err := client.Resolve(token, alertID, res.Spec.ToRequest())
	if err != nil {
		return "", resolvedAlert{}, resolveexplain.Alert(ctx, res.Spec.LocateError(err), alert, res.Spec.Action)
	}
	staged := resolveexplain.Staged(ctx, alert.DatasetID, response.DatasetRuleSuggestionID)
	after, readErr := client.GetAlert(token, alertID)
	result := newResolvedAlert(alert, res.Spec.Action, after, readErr, staged)
	if staged != nil {
		rerun := "qctl alert resolve -f <file>   # the same document"
		report := staged.Report("alert", alertID, readErr == nil && isResolved(after), readErr, rerun)
		return strings.TrimRight(report, "\n"), result, nil
	}
	return documentOutcome(alertID, res.Spec, alert.DatasetID, isResolved(alert), after, readErr), result, nil
}

// documentOutcome is the outcome outcomeLine gives followed by
// droppedColumnsReport when the re-read succeeded.
func documentOutcome(alertID int, spec alerts.AlertResolutionSpec, datasetID int, wasResolved bool, after *alerts.AlertFull,
	readErr error,
) string {
	line := outcomeLine(alertID, spec, wasResolved, after, readErr)
	if readErr == nil {
		line += strings.TrimRight(droppedColumnsReport(after, spec.Action, datasetID), "\n")
	}
	return line
}

// validateDocumentSpec checks the spec of a document naming alert alertID
// before any request.
func validateDocumentSpec(cmd *cobra.Command, alertID int, spec *alerts.AlertResolutionSpec) error {
	if err := refuseUploadInManifest(alertID, spec.Action); err != nil {
		return err
	}
	if err := spec.Validate(); err != nil {
		return err
	}
	if alerts.ActionPrompts(spec.Action) && cmd.Flags().Changed(suggestionsFlag) && hasSuggestionIDs(spec) {
		return qerrors.NewBadUsage("--suggestions cannot be combined with spec.accept_suggestion_ids or spec.dismiss_suggestion_ids")
	}
	return nil
}

// outcomeLine is the outcome of spec sent to alert alertID, from whether the
// alert was resolved before it, the re-read after it and that read's error.
func outcomeLine(alertID int, spec alerts.AlertResolutionSpec, wasResolved bool, after *alerts.AlertFull, readErr error) string {
	description := resolutionDescription(spec.Action)
	switch {
	case readErr != nil:
		return fmt.Sprintf("alert %d — %s sent", alertID, description)
	case wasResolved && isResolved(after):
		return alreadyResolvedLine(alertID, description)
	case after.Resolved != nil && *after.Resolved:
		return fmt.Sprintf("alert %d resolved — %s", alertID, description)
	case spec.StoredItemID != nil:
		return fmt.Sprintf("alert %d — %s accepted for file %d; %s", alertID, description, *spec.StoredItemID, oneFileStillOpen)
	case spec.Action == string(api.AlertActionDeleteRow):
		return strings.TrimRight(deleteRowStillOpen(after), "\n")
	default:
		return fmt.Sprintf("alert %d — %s accepted, but the alert is still unresolved", alertID, description)
	}
}

func resolutionDescription(action string) string {
	if action == "" {
		return "field_names_resolution"
	}
	return "action " + action
}

// confirmResolution warns when the resolve obsoletes the alert's change
// proposal, then runs the protected-context gate for a destructive action,
// then the action's confirmation. An apply_migration first runs the key
// pre-flight (alerts.KeyChoicePreflight), naming the key fields as keyForm.
func confirmResolution(cmd *cobra.Command, ctx *cmdutil.CommandContext, alert *alerts.AlertFull, spec *alerts.AlertResolutionSpec,
	keyForm alerts.KeyChoiceForm,
) error {
	migration, err := alerts.KeyChoicePreflight(ctx, cmd.ErrOrStderr(), alert.DatasetID, *spec, keyForm)
	if err != nil {
		return err
	}
	action := spec.Action
	fmt.Fprint(cmd.ErrOrStderr(), alerts.HeldByResolveWarning(alerts.AlertHolders(alert), "alert", alert.ID))
	if cmdutil.IsDestructiveAction(action) {
		what := fmt.Sprintf("`%s` with action %s", cmd.CommandPath(), action)
		if err := cmdutil.RequireNamedContext(cmd, what); err != nil {
			return asDeclinedDocument(err)
		}
	}
	return asDeclinedDocument(promptForResolution(cmd, ctx, alert, spec, migration))
}

// declinedDocument is a decline at the prompt, carried so that
// pkgmanifest.Run recognises it (errors.Is against pkgmanifest.ErrDeclined)
// while the user still reads cmdutil.ErrDeclined's own message. Wrapping BOTH
// is the point: qctl has one word for a decline — "aborted", shared by all
// thirteen cmdutil.Confirm call sites — and this must not become the one
// command that says something else.
//
// Two sentinels exist because internal/pkg/manifest cannot import cmdutil:
// cmdutil already depends on that package, so the arrow only runs one way and
// the join has to happen here.
type declinedDocument struct{ err error }

func (d declinedDocument) Error() string   { return d.err.Error() }
func (d declinedDocument) Unwrap() []error { return []error{d.err, pkgmanifest.ErrDeclined} }

// asDeclinedDocument re-labels a decline and nothing else: a non-interactive
// stdin stays qerrors bad usage (exit 2) and a broken prompt stays its own
// failure, both propagating untouched.
func asDeclinedDocument(err error) error {
	if err != nil && errors.Is(err, cmdutil.ErrDeclined) {
		return declinedDocument{err: err}
	}
	return err
}

// promptForResolution raises the gate for one action, or none. migration is
// the alert's table read for the key pre-flight, nil when it made none.
func promptForResolution(cmd *cobra.Command, ctx *cmdutil.CommandContext, alert *alerts.AlertFull, spec *alerts.AlertResolutionSpec,
	migration *alerts.MigrationRead,
) error {
	action := spec.Action
	if !alerts.ActionPrompts(action) {
		return nil
	}
	yes, _ := cmd.Flags().GetBool("yes")
	if migration == nil {
		migration = alerts.ReadMigration(ctx, alert.DatasetID)
	}
	choice, _ := cmd.Flags().GetString(suggestionsFlag)
	out := cmdutil.NewResultWriter(cmd).Human
	gate, err := loadSuggestionGate(out, ctx, alert, migration, choice == suggestionsDismiss)
	if err != nil {
		return err
	}
	if err := gate.CheckAccepts(spec.AcceptSuggestionIDs); err != nil {
		return err
	}
	needsChoice := choice == "" && !hasSuggestionIDs(spec) && !gate.Empty()
	if choice == suggestionsDismiss {
		gate, spec.DismissSuggestionIDs = gate.DismissAll()
	} else {
		gate = gate.WithDecisions(spec.AcceptSuggestionIDs, spec.DismissSuggestionIDs)
	}
	fmt.Fprint(cmd.ErrOrStderr(), migrationRuleWarning(ctx, alert, migration))
	cmdutil.WarnRunningMigrationJobs(cmd, ctx, alert.DatasetID)
	if err := confirmMigration(cmd, gate, alert, yes, needsChoice, spec.KeyOutcome(migration.Detail)); err != nil {
		return err
	}
	return dismissMigrationJobSuggestions(out, ctx, alert, gate.JobDismiss)
}
