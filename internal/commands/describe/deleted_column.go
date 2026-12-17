package describe

import (
	"fmt"

	"github.com/qlustered/qctl/internal/apierror"
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/datasets"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/output"
	"github.com/spf13/cobra"
)

// NewDeletedColumnCommand creates the describe deleted-column command.
func NewDeletedColumnCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "deleted-column <record-id>",
		Short: "Show one deleted-column record of a table: its decision, origin, application, end, restore and edits",
		Long: `Show one record of a column deleted from a table: the reason, the future-files
policy and what it makes a copy of the table do with a later file that still
carries the column, who decided it and when, the table the column was deleted
in (and the record it was copied from when the table inherited it), the
migration that applied it, whether a restore snapshot was kept, how it ended, the restore asked for and what the restore brought
back, and every edit of the reason or policy, oldest first. Each edit shows the
values it replaced.

Record ids come from 'qctl get deleted-columns <table>'; an ended record is
found too. -o json|yaml print the raw record.

Examples:
  qctl describe deleted-column 17 --table orders
  qctl describe deleted-column 17 --table-id 42 -o yaml`,
		Annotations: cmdutil.WithFormats(catalog.For("table-schema"), outputFormatTable, outputFormatJSON, outputFormatYAML),
		Args:        cobra.ExactArgs(1),
		RunE:        runDescribeDeletedColumn,
	}
	cmdutil.AddTableFlags(cmd, "Table (dataset)")
	return cmd
}

func runDescribeDeletedColumn(cmd *cobra.Command, args []string) error {
	ids, err := cmdutil.ParseIntArgs(args, "record id")
	if err != nil {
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
	records, err := client.ListDeletedColumns(ctx.Credential.AccessToken, tableID, true)
	if err != nil {
		return err
	}
	var record *datasets.DeletedColumnRecord
	for i := range records {
		if records[i].ID == ids[0] {
			record = &records[i]
			break
		}
	}
	if record == nil {
		return qerrors.NewNotFound(apierror.WithScopeNote(fmt.Sprintf(
			"deleted-column record %d not found in table %d; list them with: qctl get deleted-columns --table-id %d --include-ended",
			ids[0], tableID, tableID)))
	}

	if format, _ := cmd.Flags().GetString("output"); format == outputFormatJSON || format == outputFormatYAML {
		return output.WriteRaw(cmd.OutOrStdout(), format, record)
	}
	return datasets.RenderDeletedColumnRecord(cmd.OutOrStdout(), record, tableID)
}
