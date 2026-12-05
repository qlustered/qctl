package get

import (
	"fmt"
	"strings"

	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/output"
	"github.com/qlustered/qctl/internal/pkg/tableui"
	"github.com/qlustered/qctl/internal/sender_notes"
	"github.com/spf13/cobra"
)

// NewSenderNotesCommand creates the get sender-notes command.
func NewSenderNotesCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sender-notes",
		Short: "List the senders' notes awaiting your review",
		Long: `List the notes senders left on open issues of their files that wait for you
to keep the value as it is or fix it, across the organization, oldest first.

A note is listed once, from the newest of the counted files showing it, and
only while its issue is open on the row and you are offered keep or fix on
it. Files you have no access to are left out. External users get exit 4.

Columns: alert_id, row_id, severity, table, table_id, file, file_id,
cloud_source, cloud_source_id, period, period_key, sender, note, reason,
fields, keep, fix, thread, noted_at, age. keep and fix say how you may give
that answer: resolve, propose (your table's review policy makes it a change
proposal), or blank when it is not offered. The default columns are
` + sender_notes.DefaultColumns + `.

The table view ends with Next: lines on stderr for the oldest note: the
command that reads its comment thread, and the command that gives each answer
you are offered on the sender's direction, naming the note's thread so every
history item the change writes records it.

-o json|yaml prints the response as the API returns it, each note with its
walkthrough card; -o name prints comment-thread/<uuid> for each note.

Examples:
  qctl get sender-notes
  qctl get sender-notes --columns alert_id,row_id,table,fields,note,keep,fix
  qctl get sender-notes -o yaml`,
		Annotations: output.WithNameKind(catalog.For("sender-note"), "comment-thread"),
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, err := cmdutil.Bootstrap(cmd)
			if err != nil {
				return err
			}
			list, err := sender_notes.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity).AwaitingReview(ctx.Credential.AccessToken)
			if err != nil {
				return err
			}
			return printSenderNotes(cmd, ctx, list)
		},
	}
	cmd.Flags().String("columns", "", "Comma-separated table columns ("+strings.Join(cmdutil.DeclareColumns(cmd, []sender_notes.Row(nil)), ",")+")")
	return cmd
}

func printSenderNotes(cmd *cobra.Command, ctx *cmdutil.CommandContext, list *sender_notes.List) error {
	format, _ := cmd.Flags().GetString("output")
	switch format {
	case "json", "yaml": //nolint:goconst // Keep output format handling local to this command.
		return output.WriteRaw(cmd.OutOrStdout(), format, list)
	case "name": //nolint:goconst // Keep output format handling local to this command.
		for _, row := range sender_notes.Rows(list.Items) {
			if row.Thread == "" {
				continue
			}
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "comment-thread/%s\n", row.Thread); err != nil {
				return err
			}
		}
		return nil
	}
	rows := sender_notes.Rows(list.Items)
	if len(rows) == 0 {
		skip, err := printEmptyResult(cmd, ctx, "sender notes awaiting your review", rows, nil)
		if err != nil || skip {
			return err
		}
	}
	printContextBanner(cmd, ctx)
	if err := tableui.PrintFromCmd(cmd, rows, sender_notes.DefaultColumns); err != nil {
		return err
	}
	if len(list.Items) > 0 {
		for _, line := range sender_notes.NextLines(list.Items[0]) {
			fmt.Fprintln(cmd.ErrOrStderr(), "Next: "+line)
		}
	}
	return nil
}
