package deleted_column //nolint:revive // Package name mirrors the command.

import (
	"fmt"
	"strings"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/apierror"
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/datasets"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/output"
	"github.com/qlustered/qctl/internal/terminal"
	"github.com/spf13/cobra"
)

const (
	reasonFlag = "reason"
	policyFlag = "future-files-policy"
)

func newEditCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "edit <record-id>",
		Short: "Change the reason or future-files policy of a table's deleted-column record; the column stays deleted",
		Long: `Change the reason, the future-files policy, or both, of an active
deleted-column record of a table. This edits the decision recorded for the
deletion. It does NOT restore the column, which stays deleted.

Give --reason, --future-files-policy or both; with neither, the command exits
2 before anything is sent. qctl reads the table's records first: a record ID
the table does not have exits 3, and an ended record exits 2, since only an
active record can be edited. Only a value that differs from the record's is
sent, a reason compared with its surrounding whitespace removed, as the server
stores it. When nothing differs, qctl says the record is unchanged and sends
nothing; it also says unchanged when the server answers with the values the
record had. The server keeps the values each edit replaces in the record's edits,
which 'qctl describe deleted-column' lists.

--future-files-policy is what a later copy of the table (a new period, a
recreate, a user copy) does with a file that still carries the column:
keep_out loads the file without it; ask holds a file with data in it for a
decision. Copies already made keep the record they were copied with. On this
table, a policy change adds or removes the column's ignore_column_names entry
only once the deletion has applied and neither the schema nor its draft holds
the column, as on a copy whose schema lacks it. Where the schema still holds
the column, marked deleted, as on the table it was deleted in, the ignore list
is left alone.

The edit needs permission to run schema changes on the table, and the table's
change review policy can refuse it (403, exit 4).

-o json|yaml print the record the server returns, or the record as read when
nothing changed, and move the text to stderr.

Examples:
  qctl deleted-column edit 17 --table orders --reason "Replaced by memo_v2"
  qctl deleted-column edit 17 --table-id 42 --future-files-policy ask
  qctl deleted-column edit 17 --table orders --reason "Retired" --future-files-policy keep_out -o yaml`,
		Annotations: cmdutil.WithFormats(catalog.For("table-schema"), "table", "json", "yaml"),
		Args:        cobra.ExactArgs(1),
		RunE:        runEdit,
	}
	cmdutil.AddTableFlags(cmd, "Table (dataset)")
	cmd.Flags().String(reasonFlag, "", fmt.Sprintf(
		"Why the column was deleted: the record's new reason, at most %d characters", datasets.ColumnDeletionReasonMaxLength))
	cmd.Flags().String(policyFlag, "", "What a later copy of the table does with a file that still carries the column, one of: "+
		strings.Join(api.EnumValues[api.FutureFilesPolicy](), ", "))
	return cmd
}

func runEdit(cmd *cobra.Command, args []string) error {
	ids, err := cmdutil.ParseIntArgs(args, "record id")
	if err != nil {
		return err
	}
	recordID := ids[0]
	if err := validateEditFlags(cmd); err != nil {
		return err
	}
	if err := cmdutil.ValidateTableSelectorFromFlags(cmd); err != nil {
		return err
	}

	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}
	tableID, err := cmdutil.ResolveTableIDFromFlags(ctx, cmd)
	if err != nil {
		return err
	}
	client := datasets.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	before, err := readRecord(client, ctx.Credential.AccessToken, tableID, recordID)
	if err != nil {
		return err
	}

	patch := planPatch(cmd, before)
	out := cmdutil.NewResultWriter(cmd)
	label := fmt.Sprintf("deleted-column record %d (%s) of table/%d", recordID, terminal.Sanitize(before.FieldName), tableID)
	after := before
	if patch.Reason == nil && patch.FutureFilesPolicy == nil {
		fmt.Fprintf(out.Human, "%s unchanged: it already has the values given, so nothing was sent\n", label)
	} else {
		after, err = client.PatchDeletedColumn(ctx.Credential.AccessToken, tableID, recordID, patch)
		if err != nil {
			return err
		}
		if after.Reason == before.Reason && after.FutureFilesPolicy == before.FutureFilesPolicy {
			fmt.Fprintf(out.Human, "%s unchanged: the server kept the values it had\n", label)
		} else {
			fmt.Fprintf(out.Human, "%s edited; the column stays deleted\n", label)
			if err := datasets.RenderDeletedColumnEdit(out.Human, before, after); err != nil {
				return err
			}
		}
	}
	if out.Machine() {
		format, _ := cmd.Flags().GetString("output")
		return output.WriteRaw(cmd.OutOrStdout(), format, after)
	}
	return nil
}

// validateEditFlags refuses, with exit 2, neither edit flag given, and a
// reason or policy the server would refuse.
func validateEditFlags(cmd *cobra.Command) error {
	if err := cmdutil.RequireOneOfFlags(cmd, []string{reasonFlag, policyFlag}); err != nil {
		return err
	}
	if cmd.Flags().Changed(reasonFlag) {
		reason, _ := cmd.Flags().GetString(reasonFlag)
		if err := datasets.CheckColumnDeletionReason("--"+reasonFlag, reason); err != nil {
			return err
		}
	}
	if cmd.Flags().Changed(policyFlag) {
		policy, _ := cmd.Flags().GetString(policyFlag)
		if err := datasets.CheckFutureFilesPolicy("--"+policyFlag, policy); err != nil {
			return err
		}
	}
	return nil
}

// planPatch holds each edit flag given whose value differs from record's,
// the reason trimmed as the server stores it.
func planPatch(cmd *cobra.Command, record *datasets.DeletedColumnRecord) datasets.DeletedColumnPatch {
	var patch datasets.DeletedColumnPatch
	if cmd.Flags().Changed(reasonFlag) {
		reason, _ := cmd.Flags().GetString(reasonFlag)
		if trimmed := strings.TrimSpace(reason); trimmed != record.Reason {
			patch.Reason = &trimmed
		}
	}
	if cmd.Flags().Changed(policyFlag) {
		policy, _ := cmd.Flags().GetString(policyFlag)
		if p := api.FutureFilesPolicy(policy); p != record.FutureFilesPolicy {
			patch.FutureFilesPolicy = &p
		}
	}
	return patch
}

// readRecord returns record recordID of table tableID, refusing an ID the
// table does not have (exit 3) and an ended record (exit 2).
func readRecord(client *datasets.Client, token string, tableID, recordID int) (*datasets.DeletedColumnRecord, error) {
	records, err := client.ListDeletedColumns(token, tableID, true)
	if err != nil {
		return nil, fmt.Errorf("failed to read the record before editing it: %w", err)
	}
	for i := range records {
		r := &records[i]
		if r.ID != recordID {
			continue
		}
		if r.EndedAt != nil {
			return nil, qerrors.NewBadUsagef(
				"deleted-column record %d of table %d has ended (%s), and an ended record cannot be edited; "+
					"the column's active record, if it has one, is listed by: qctl get deleted-columns --table-id %d",
				recordID, tableID, datasets.DeletedColumnState(r), tableID)
		}
		return r, nil
	}
	return nil, qerrors.NewNotFound(apierror.WithScopeNote(fmt.Sprintf(
		"deleted-column record %d not found in table %d; list them with: qctl get deleted-columns --table-id %d --include-ended",
		recordID, tableID, tableID)))
}
