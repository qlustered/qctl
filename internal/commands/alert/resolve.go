package alert

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/commands/resolveexplain"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/rule_suggestions"
	"github.com/spf13/cobra"
)

func newResolveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "resolve <alert-id>",
		Short: "Resolve an alert with an action or column mappings",
		Long: `Resolve an alert, of either severity, with one of the actions it offers or with
column mappings.

The action name comes from spec.actions on the alert itself:

  qctl describe alert 9        # spec.actions: [apply_migration, ...]
  qctl alert resolve 9 --action apply_migration

qctl validates --action against the fetched alert, so an action that alert
does not offer fails before anything is sent.

Every action an alert offers is reachable, on one of three paths:

  --action <name>   an action the backend accepts with nothing but the name,
                    or with --comment for the two trash actions
  --action <name> --row-id/--set/--reason
                    ignore_rule_for_row and overwrite_rule_outputs, whose
                    fields these flags supply
  -f <file>         an action that needs request fields alongside the name —
                    proceed_with_sheet_name (an Excel sheet name),
                    overwrite_value (a value plus a row selector),
                    allow_multi_formats_n_define_date_format (a datetime
                    format), and others

--dry-run writes the manifest for one of those instead of resolving it, so the
loop is: generate, edit, send.

An alert's severity (blocker or warning) picks the field contract qctl checks
its action against. On a warning, --action refuses an action that needs a
field no flag supplies, naming the fields; on a blocker it sends the action
and leaves that refusal to the backend.

On a rule alert, accepting the values the rule generated for a row is
ignore_rule_for_row, and replacing them (a warning only) is
overwrite_rule_outputs — not 'qctl rows set-cell' on a source column:

  qctl alert resolve 55 --action ignore_rule_for_row --row-id 1042 --reason "checked by hand"
  qctl alert resolve 55 --action overwrite_rule_outputs --row-id 1042 --set region=EMEA --reason "known account"

--row-id is repeatable and sends ids. --set takes <column>=<value>, repeatable,
and each column must be one of the alert's rule_output_columns ('qctl describe
alert <id>' shows them); qctl refuses any other with exit 2. --reason is
recorded on each new rule ignore. Each of the three is refused with exit 2 on
an action whose field contract, for the alert's severity, does not read its
field. Both actions act on the named rows only: the alert stays open while
another of its rows still needs one.

A keep or a fix made on a sender's note names the note's comment thread with
--comment-thread-id (spec.comment_thread_id with -f), and every history item
the resolve writes carries it. The thread must name this alert, or the server
answers 422; 'qctl get sender-notes' lists the notes awaiting you with their
threads.

  qctl alert resolve 55 --action ignore_rule_for_row --row-id 1042 --comment-thread-id 0190bbbb-1111-2222-3333-444444444444

trash_file trashes every file of the alert and resolves it. --file-id sends
stored_item_id and discards only that file; the alert stays open while it
links another file that is not trashed. 'qctl describe alert <id>' lists the
alert's files. trash_file and trash_alert_associated_files need --comment
(spec.comment with -f): why the files are trashed, recorded with who trashed
each one and when. It must not be blank and holds at most 10000 characters.

  qctl alert resolve 9 --action trash_file --file-id 123 --comment "duplicate upload"

upload_file_again, on a remote_key_not_found alert, needs --upload-file: the
local file to put in place of the missing one. qctl sends the action, uploads
the file to the URL the response returns, and publishes it for ingestion,
which resolves the alert when the file's ingestion job was blocked on the
missing file. The bytes are stored under the alert's file name whatever the
local file is called; qctl warns when the two names differ. If the upload or
the publish fails, the alert stays open; run the same command again.

  qctl alert resolve 16 --action upload_file_again --upload-file ./claims.csv

For cell_override_conflict, discard_cell_override takes the upstream value;
reapply_cell_override keeps the fix. Both need a manifest with a non-empty ids
list of row IDs. With reapply_cell_override, omit new_value to keep the current
fix, or supply it to edit the fix. On a composite table, reapply requires an
active override on every selected row (otherwise 404); discard skips rows with
no active override. The generated manifest carries the backend's full note.

  qctl alert resolve 9 --action overwrite_value --dry-run > fix.yaml
  $EDITOR fix.yaml
  qctl alert resolve -f fix.yaml

For initial_fields and unexpected_field_name alerts, column mapping takes no
action. Generate a template without --action, fill in spec.field_names_resolution,
and send it through the same file path:

  qctl alert resolve 9 --dry-run > columns.yaml
  $EDITOR columns.yaml
  qctl alert resolve -f columns.yaml

Each mapping supplies incoming_field_name, field_name, operation (new|map|delete),
scope (dataset|data_source_model|stored_item), and optionally expand. An empty
field_name is valid; an omitted field_name is not. Do not set spec.action or
other action fields alongside field_names_resolution.

The file holds kind: AlertResolution documents; several separated by --- are
applied in file order, and --fail-fast stops at the first failure instead of
attempting the rest. Each document names its own alert in metadata.id, so -f
takes no alert id and no --action of its own. For an action, qctl checks spec
against the backend's published field contract before sending anything: a missing required
field, an unsatisfied one-of group, and a field the action does not read are
each refused with exit 2 naming what is wrong. 'qctl describe alert <id>'
marks every action that needs input in its NEXT ACTIONS footer and names the
fields it wants.

apply_migration accepts pending create suggestions staged against its draft
migration, while pending update/delete suggestions on that draft block the
request until you accept or dismiss them, or name them in an -f manifest's
spec.accept_suggestion_ids or spec.dismiss_suggestion_ids, which the request
decides first. A validated revalidation candidate
does not block; the migration job later attempts to promote it. That
job also attempts to apply other pending user and profiling suggestions on
the table. qctl previews these outcomes before asking you to confirm.
It also warns on stderr about rules whose row filters or mappings read
columns deleted from the alert's draft schema, including under --yes.

On a mirror or append table's first migration, apply_migration also chooses
the table's key columns: --key-columns a,b sets them and --no-key-columns
records that the table has none (spec.key_columns and spec.no_key_columns: true
in a manifest). qctl reads the table's key step first and refuses with exit 2
an apply that leaves out a required choice or sends one the step does not
take; if that read fails it warns and leaves the check to the server.
'qctl describe table-schema <table>' shows the key step and key candidates.
Applying locks the key columns.

  qctl alert resolve 9 --action apply_migration --key-columns order_id

Only apply_migration asks for confirmation. If the preview finds pending rule
suggestions, --yes requires --suggestions accept or --suggestions dismiss,
or at least one explicit suggestion ID in the manifest.
accept keeps the default request and job behavior described above.
dismiss sends the draft's previewed dismissals with the resolve and
separately dismisses the job's other previewed suggestions before resolving.
Those separate dismissals can persist if the resolve fails. With -f the flag
applies to each migration document and cannot be combined with its ID lists.

Cross-source actions resolve without a prompt;
'describe alert <id>' marks their reach in NEXT ACTIONS. This includes
value-mapping, datetime-format, and accepted-prefix actions, whose effect
can span the table's data sources.

Declining a prompt inside a file of several documents skips THAT document:
the run continues, the skip is not a failure, and a file whose documents were
all skipped still exits 0. Declining on --action, or in a file holding exactly
one document, exits 1 instead — nothing was done, and that is the one thing
you asked for.

The migration itself runs asynchronously — watch it with
'qctl describe table-schema <table>'.

Resolving a warning republishes its quarantined rows for reprocess, so rows
can leave quarantine as a result. Nothing in the response says which did —
check the table with 'qctl get data <table> --is-bad-data'.

A keyword action (validation_add_a_new_keyword) can stage its rule change as
a rule suggestion instead of applying it: behind the table's draft migration,
or as a revalidation candidate while the rule is revalidated. The alert then
stays open, and qctl prints the suggestion and what decides it. Applying the
suggestion also resolves the alert when the keyword is the alert's own value
and the applied rule still allows it; once the keyword is live, re-read the
alert and, if it is still open, resolve it again. The compound keyword
actions (validation_add_a_new_keyword__map_value and the rest) are refused
with a 409 instead of staging, and qctl names the two steps to send in their
place.

-o json|yaml prints {id, action, resolved, dataset_id} for each submitted
resolution, with action empty for column mappings, plus
dataset_rule_suggestion_id when the resolve staged a keyword change, and
stored_item_id and ingestion_job_id when --upload-file published a file. resolved
is the re-read alert's state and null when the re-read failed; a file of
several documents prints one List of them. -o name prints alert/<id>. The prose, prompts included, moves to stderr. --dry-run writes its
YAML manifest under the table and yaml formats only.`,
		Annotations: cmdutil.WithFormats(catalog.For("alert"), "table", "json", "yaml", "name"),
		Args:        cobra.MaximumNArgs(1),
		RunE:        runResolve,
	}
	cmd.Flags().String("action", "", "Action to resolve the alert with (see spec.actions; omit for a column-mapping --dry-run)")
	cmd.Flags().Bool("yes", false, "Skip the apply_migration confirmation prompt")
	cmd.Flags().String(suggestionsFlag, "", "With apply_migration, choose how to handle pending rule suggestions: accept or dismiss")
	cmd.Flags().StringP("filename", "f", "", "Path to a YAML AlertResolution manifest (may hold several --- documents)")
	cmd.Flags().Bool("fail-fast", false, "With -f, stop at the first document that fails instead of attempting the rest")
	cmd.Flags().Bool("dry-run", false, "Print a resolution manifest; omit --action for column mappings, then edit and re-run with -f")
	cmdutil.RefInt(cmd.Flags(), "file-id", "file", "With --action trash_file, discard only this file of the alert (sends stored_item_id)")
	cmd.Flags().String("comment", "", "With --action trash_file or trash_alert_associated_files: why the files are trashed (required for them)")
	cmd.Flags().IntSlice("row-id", nil, "With ignore_rule_for_row or overwrite_rule_outputs: a row to act on (repeatable; sends ids)")
	cmd.Flags().StringArray("set", nil, "With overwrite_rule_outputs: <column>=<value> to write, one of the rule's output columns (repeatable; sends field_name_to_value)")
	cmd.Flags().String("reason", "", "With ignore_rule_for_row or overwrite_rule_outputs: why, recorded on each new rule ignore")
	cmd.Flags().String(uploadFileFlag, "", "With upload_file_again: the local file to upload to the returned URL and publish for ingestion")
	cmdutil.RefString(cmd.Flags(), commentThreadIDFlag, "comment-thread", "With ignore_rule_for_row or overwrite_value: the note the change follows, a comment thread naming this alert (sends comment_thread_id)")
	addKeyFlags(cmd)
	return cmd
}

func runResolve(cmd *cobra.Command, args []string) error {
	in, err := resolveInputs(cmd, args)
	if err != nil {
		return err
	}
	if in.file != "" {
		return runResolveFile(cmd, in.file)
	}
	alertID := in.alertID
	action := in.action
	w := cmdutil.NewResultWriter(cmd)
	if err := checkUploadFile(in.uploadFile); err != nil {
		return err
	}

	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}
	client := alerts.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	token := ctx.Credential.AccessToken

	alert, err := client.GetAlert(token, alertID)
	if err != nil {
		return fmt.Errorf("failed to get alert %d: %w", alertID, err)
	}
	if err := (alerts.AlertResolutionSpec{Action: action}).ValidateAlert(alert); err != nil {
		return err
	}
	// After the action check and before every gate below it: --dry-run sends
	// nothing, so nothing downstream applies to it, but it must not be able to
	// generate a manifest for an action this alert does not offer. A dependent
	// alert blocks the resolve, not the authoring of the document.
	if in.dryRun {
		if action == "" {
			fmt.Fprint(cmd.OutOrStdout(), alerts.FieldNamesSkeleton(alert))
			return nil
		}
		fmt.Fprint(cmd.OutOrStdout(), alerts.Skeleton(alert, action, dryRunMigration(cmd, ctx, alert, action)))
		return nil
	}
	if err := in.checkRowFlags(alert); err != nil {
		return err
	}
	spec := in.spec()
	if err := alerts.CheckFlagAction(alert, alerts.VerbResolve, spec); err != nil {
		return err
	}
	if err := checkDependentAlert(alert); err != nil {
		return err
	}
	warnUnlikeName(cmd.ErrOrStderr(), alert, in.uploadFile)

	// The same gate the -f path runs, so an action prompts identically however
	// it was named.
	if err := confirmResolution(cmd, ctx, alert, &spec, alerts.KeyChoiceFlags); err != nil {
		return err
	}

	result, err := client.Resolve(token, alertID, spec.ToRequest())
	if err != nil {
		// resolveexplain.Alert here as well as on the -f path: a 4xx on a
		// parameterless action that carries a backend note is exactly the case
		// the note explains, and the same failure on the same action must read
		// the same however the action was named.
		return resolveexplain.Alert(ctx, err, alert, action)
	}
	upload, err := uploadAgain(w.Human, ctx, alertID, result, in.uploadFile)
	if err != nil {
		return err
	}
	// The web UI ignores dataset_rule_suggestion_id and reports success;
	// qctl reports the staged change and what finishes the alert instead.
	staged := resolveexplain.Staged(ctx, alert.DatasetID, result.DatasetRuleSuggestionID)
	rerun := fmt.Sprintf("qctl alert resolve %d --action %s", alertID, action)
	doc := reportResolved(w.Human, client, token, alert, action, in.fileID, staged, rerun)
	upload.report(w.Human, &doc)
	return w.Write(doc, alertName(alertID))
}

// oneFileStillOpen is why an alert stays unresolved after an action sent for
// one of its files.
const oneFileStillOpen = "the alert stays open while it links another file that is not trashed"

// resolvedAlert is one submitted alert resolution's result.
type resolvedAlert struct {
	ID        int    `json:"id"`
	Action    string `json:"action"`
	Resolved  *bool  `json:"resolved"`
	DatasetID int    `json:"dataset_id"`
	// DatasetRuleSuggestionID is the rule suggestion the resolve staged its
	// keyword change as, "" when it staged none.
	DatasetRuleSuggestionID string `json:"dataset_rule_suggestion_id,omitempty"`
	// StoredItemID is the file --upload-file uploaded and published, 0 when
	// it uploaded none.
	StoredItemID int `json:"stored_item_id,omitempty"`
	// IngestionJobID is the ingestion job that publish named, nil when it
	// named none.
	IngestionJobID *int `json:"ingestion_job_id,omitempty"`
}

// newResolvedAlert builds the document for action sent to before, from the
// re-read after it, that read's error and the change the resolve staged, nil
// when it staged none.
func newResolvedAlert(before *alerts.AlertFull, action string, after *alerts.AlertFull, readErr error,
	staged *resolveexplain.StagedKeyword,
) resolvedAlert {
	doc := resolvedAlert{ID: before.ID, Action: action, DatasetID: before.DatasetID}
	if staged != nil {
		doc.DatasetRuleSuggestionID = staged.SuggestionID
	}
	if readErr == nil {
		resolved := isResolved(after)
		doc.Resolved = &resolved
	}
	return doc
}

// alertName is the -o name form of an alert id.
func alertName(id int) string {
	return fmt.Sprintf("alert/%d", id)
}

// reportResolved re-reads the alert, prints what actually changed and returns
// the result document. staged is the keyword change the resolve staged, nil
// when it staged none, and rerun the command that sends the resolve again.
//
// A 200 is not a resolution. Several handlers short-circuit before
// resolve_one_alert() (AlertController.__call__, alert_controller.py) —
// rerun_training among them — and return a redirect or an upload URL with the
// alert still open. The headline therefore comes from the re-read, never from
// the call succeeding.
func reportResolved(out io.Writer, client *alerts.Client, token string, before *alerts.AlertFull, action string, fileID int,
	staged *resolveexplain.StagedKeyword, rerun string,
) resolvedAlert {
	after, err := client.GetAlert(token, before.ID)
	switch {
	case staged != nil:
		fmt.Fprint(out, staged.Report("alert", before.ID, err == nil && isResolved(after), err, rerun))
	case err != nil:
		fmt.Fprintf(out, "alert %d — action %s sent\n", before.ID, action)
		fmt.Fprintf(out, "  (could not re-read the alert to confirm the outcome: %v)\n", err)
	case after.Resolved != nil && *after.Resolved:
		fmt.Fprintf(out, "alert %d resolved — action %s\n", before.ID, action)
	case fileID != 0:
		fmt.Fprintf(out, "alert %d — action %s accepted for file %d; %s\n", before.ID, action, fileID, oneFileStillOpen)
		fmt.Fprintf(out, "  Re-read it with: qctl describe alert %d\n", before.ID)
	case isRowAction(action):
		fmt.Fprintf(out, "alert %d — action %s applied to the named rows; the alert stays open while another of its rows still needs it\n",
			before.ID, action)
	default:
		fmt.Fprintf(out, "alert %d — action %s accepted, but the alert is still unresolved\n", before.ID, action)
		fmt.Fprintf(out, "  Some actions only queue background work, and some finish in the web UI.\n")
		fmt.Fprintf(out, "  Re-read it with: qctl describe alert %d\n", before.ID)
	}

	// Only apply_migration launches the migration. The other actions a
	// needs_review_migration alert offers carry the same MigrationModelID
	// without launching it — discard_migration throws the draft away, and
	// rerun_training/define_file_header queue something else entirely.
	if action == string(api.AlertActionApplyMigration) && before.MigrationModelID != nil {
		fmt.Fprintf(out, "\nThe migration runs asynchronously. Watch the schema with:\n")
		fmt.Fprintf(out, "  qctl describe table-schema %d\n", before.DatasetID)
	}
	if staged == nil && alerts.IsWarning(before) {
		fmt.Fprint(out, warningNote(before, action, err == nil && isResolved(after)))
	}
	return newResolvedAlert(before, action, after, err, staged)
}

// isRowAction reports whether action acts on the rows a request names rather
// than resolving the alert itself.
func isRowAction(action string) bool {
	return action == string(api.AlertActionIgnoreRuleForRow) || action == string(api.AlertActionOverwriteRuleOutputs)
}

// warningNote is what a resolve of warning w with action did to its rows:
// rowActionNote for a row action, the reprocess of its quarantined rows when
// resolved, and "" otherwise.
func warningNote(w *alerts.AlertFull, action string, resolved bool) string {
	switch {
	case isRowAction(action):
		return rowActionNote(w, action)
	case resolved:
		return fmt.Sprintf("\nThe warning's quarantined rows are republished for reprocess; some may go clean.\n"+
			"  qctl get data %d --is-bad-data\n", w.DatasetID)
	}
	return ""
}

// rowActionNote says what a row action on warning w did to the rows it
// named, and how to see the rule ignores it recorded.
func rowActionNote(w *alerts.AlertFull, action string) string {
	var b strings.Builder
	if action == string(api.AlertActionOverwriteRuleOutputs) {
		b.WriteString("\nThe values were written into the named rows and the warning's rule is ignored for them.\n")
		b.WriteString("A clean row moved to quarantine first, a held row stays held, and the rows are queued for re-validation.\n")
	} else {
		b.WriteString("\nThe warning's rule is ignored for the named rows, which no longer carry this warning.\n")
		b.WriteString("Their cells are unchanged; a quarantined one is queued for re-validation.\n")
	}
	fmt.Fprintf(&b, "Quarantined rows still carrying the warning: qctl get data %d --is-bad-data --alert-item-id %d\n",
		w.DatasetID, w.ID)
	if w.DataSourceModelID != nil && w.DatasetRuleID != nil {
		fmt.Fprintf(&b, "The rule ignores: qctl get rule-ignores %d --cloud-source-id %d --rule %s\n",
			w.DatasetID, *w.DataSourceModelID, w.DatasetRuleID.String())
	}
	return b.String()
}

// isResolved reports whether a re-read alert is resolved.
func isResolved(a *alerts.AlertFull) bool {
	return a.Resolved != nil && *a.Resolved
}

// loadSuggestionGate previews the request gate and migration job over pending
// suggestions, including carried rules from a recreated period.
func loadSuggestionGate(out io.Writer, ctx *cmdutil.CommandContext, alert *alerts.AlertFull, migration *alerts.MigrationRead,
	readProfilingDetails bool,
) (alerts.SuggestionGate, error) {
	client, err := rule_suggestions.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	if err != nil {
		return alerts.SuggestionGate{}, fmt.Errorf("failed to create rule-suggestions client: %w", err)
	}
	token := ctx.Credential.AccessToken
	rows, err := listPendingMigrationSuggestions(client, token, alert.DatasetID)
	if err != nil {
		return alerts.SuggestionGate{}, err
	}

	userCount := pendingUserCount(rows)
	if userCount > 0 {
		fmt.Fprintf(out, "Checking %d pending user rule suggestion(s) before applying the migration...\n", userCount)
	}

	details := make([]api.DatasetRuleSuggestionSchema, 0, len(rows))
	for _, row := range rows {
		if row.State != api.SuggestionStatePending {
			continue
		}
		if row.Source == api.SuggestionSourceProfiling && !readProfilingDetails {
			details = append(details, api.DatasetRuleSuggestionSchema{
				ID: row.ID, Action: row.Action, State: row.State, Source: row.Source,
				InstanceName: row.InstanceName, IsRevalidationCandidate: row.IsRevalidationCandidate,
			})
			continue
		}
		switch row.Source {
		case api.SuggestionSourceUser, api.SuggestionSourceRecreatedPeriod, api.SuggestionSourceProfiling:
		default:
			continue
		}
		detail, err := client.Get(token, alert.DatasetID, row.ID.String())
		if err != nil {
			// Decided in another session between the list and this read, so
			// it is no longer pending and no longer part of the gate.
			var apiErr *rule_suggestions.APIError
			if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
				continue
			}
			return alerts.SuggestionGate{}, fmt.Errorf(
				"failed to read pending rule suggestion %s on table %d: %w", row.ID, alert.DatasetID, err)
		}
		details = append(details, *detail)
	}
	return withCarriedFits(alerts.BuildSuggestionGate(details, alert.MigrationModelID), alert, migration), nil
}

func listPendingMigrationSuggestions(client *rule_suggestions.Client, token string, datasetID int) ([]api.DatasetRuleSuggestionTinySchema, error) {
	opts := rule_suggestions.ListOptions{
		States: []string{"pending"},
		Limit:  1000,
	}
	var rows []api.DatasetRuleSuggestionTinySchema
	seen := make(map[uuid.UUID]bool)
	for page := 1; ; page++ {
		opts.Page = page
		list, err := client.List(token, datasetID, opts)
		if err != nil {
			return nil, fmt.Errorf("failed to list pending rule suggestions for table %d (page %d): %w", datasetID, page, err)
		}
		for _, row := range list.Results {
			if !seen[row.ID] {
				rows = append(rows, row)
				seen[row.ID] = true
			}
		}
		if list.Next == nil {
			return rows, nil
		}
	}
}

func withCarriedFits(gate alerts.SuggestionGate, alert *alerts.AlertFull, migration *alerts.MigrationRead) alerts.SuggestionGate {
	if migration == nil || migration.Err != nil || migration.Detail == nil || alert.MigrationModelID == nil {
		return gate
	}
	detail := migration.Detail
	if detail.DatasetID != alert.DatasetID || detail.MigrationID != *alert.MigrationModelID || detail.State != api.MigrationStateDraft ||
		(detail.MigrationState != api.DraftOnly && detail.MigrationState != api.DraftWithCurrent) || detail.RecreatedPeriodRules == nil {
		return gate
	}
	return gate.WithCarriedRules(*detail.RecreatedPeriodRules)
}

func pendingUserCount(rows []api.DatasetRuleSuggestionTinySchema) int {
	count := 0
	for _, row := range rows {
		if row.Source == api.SuggestionSourceUser && row.State == api.SuggestionStatePending {
			count++
		}
	}
	return count
}

// confirmMigration prints the pre-flight and asks for confirmation.
func confirmMigration(cmd *cobra.Command, gate alerts.SuggestionGate, alert *alerts.AlertFull, yes, needsChoice bool, keyOutcome string) error {
	out := cmdutil.NewResultWriter(cmd).Human
	if preflight := gate.RenderPreflight(alert.DatasetID); preflight != "" {
		fmt.Fprint(out, preflight)
		fmt.Fprintln(out)
	}

	if len(gate.Blockers) > 0 {
		// Bad usage (exit 2), matching the 409 the backend raises for the
		// identical condition — a script must not see a different exit code
		// depending on whether the pre-flight or the server noticed first.
		return qerrors.NewBadUsagef(
			"%d pending rule suggestion(s) block this migration — accept or dismiss each one first,\n"+
				"or name it in spec.accept_suggestion_ids or spec.dismiss_suggestion_ids of an AlertResolution manifest. "+
				"Use --suggestions dismiss to dismiss all previewed suggestions:\n%s",
			len(gate.Blockers), strings.TrimRight(gate.RenderBlockers(alert.DatasetID), "\n"))
	}

	fmt.Fprint(out, keyOutcome)
	if yes && needsChoice {
		return qerrors.NewBadUsagef("pending rule suggestions on table %d require a choice with --yes: "+
			"pass --suggestions accept or --suggestions dismiss, or name IDs in spec.accept_suggestion_ids or spec.dismiss_suggestion_ids",
			alert.DatasetID)
	}
	nonInteractive := fmt.Sprintf("confirmation required but stdin is not an interactive terminal — pass --yes to apply the migration on table %d",
		alert.DatasetID)
	if needsChoice {
		nonInteractive += " and choose --suggestions accept or --suggestions dismiss"
	}
	return cmdutil.Confirm(cmd.ErrOrStderr(), yes, nonInteractive,
		fmt.Sprintf("Apply the draft schema migration on table %d (%s)?", alert.DatasetID, alert.DatasetName))
}
