package get

import (
	"strconv"

	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/datasets"
	"github.com/qlustered/qctl/internal/output"
	"github.com/qlustered/qctl/internal/pkg/tableui"
	"github.com/qlustered/qctl/internal/pkg/timeutil"
	"github.com/spf13/cobra"
)

const (
	deletedColumnColumns        = "id,column,policy,deleted_in,decided_by,state,restore,edits,reason"
	deletedColumnVerboseColumns = "id,column,policy,deleted_in,copied_from,decided_by,decided,state,effective,migration,ended,ended_by,restore,edits,reason"
)

// NewDeletedColumnsCommand creates the get deleted-columns command.
func NewDeletedColumnsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "deleted-columns [table-id-or-name]",
		Short: "List a table's deleted-column records: why each column was deleted and what copies of the table do with it",
		Long: `List the records of the columns deleted from a table: each column's reason,
its future-files policy (what a copy of the table does with a later file that
still carries the column), who decided it, whether the deletion has applied,
ended or been asked to restore, and how often it was edited. Records are
ordered by column name, then by when each was decided.

  qctl get deleted-columns orders
  qctl get deleted-columns --table-id 42 --include-ended -v
  qctl get deleted-columns orders -o yaml

Only the active records are listed; --include-ended adds the ended ones.

POLICY is keep_out or ask. DELETED-IN names the table the column was deleted
in, marked "(inherited)" when that is another table or the record was copied
from another table's record. STATE is "pending" until the migration applying
the deletion runs, then "applied", and "ended:<reason>" once the record ends
(unhidden, restored or readded). RESTORE is "requested" while a restore is
asked for and "done" once it has an outcome. EDITS counts the edits of the
reason or policy. DECIDED-BY is "-" when the server knows no one.

Every record comes back at once; there is no paging. -v adds COPIED-FROM,
DECIDED, EFFECTIVE, MIGRATION, ENDED and ENDED-BY. -o json|yaml print the
raw records, nulls, edits and restore_outcome included. One
record in full: qctl describe deleted-column <id> --table <table>.`,
		Annotations: cmdutil.WithFormats(cmdutil.WithArgKinds(catalog.For("table-schema"), "table"), "table", "json", "yaml"),
		Args:        cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			positional := ""
			if len(args) == 1 {
				positional = args[0]
			}
			return runDeletedColumns(cmd, positional)
		},
	}
	cmdutil.AddTableFlags(cmd, "Table (dataset)")
	cmd.Flags().Bool("include-ended", false, "Also list the records that have ended")
	cmdutil.DeclareColumns(cmd, []deletedColumnRow(nil))
	return cmd
}

func runDeletedColumns(cmd *cobra.Command, tableArg string) error {
	if err := cmdutil.ValidateTableSelector(cmd, tableArg); err != nil {
		return err
	}
	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}
	tableID, err := cmdutil.ResolveTableID(ctx, cmd, tableArg)
	if err != nil {
		return err
	}
	includeEnded, _ := cmd.Flags().GetBool("include-ended")
	client := datasets.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	records, err := client.ListDeletedColumns(ctx.Credential.AccessToken, tableID, includeEnded)
	if err != nil {
		return err
	}

	if len(records) == 0 {
		var hint func() string
		if !includeEnded {
			hint = func() string { return "Ended records are not listed; add --include-ended to list them too.\n" }
		}
		skip, err := printEmptyResultWithHint(cmd, ctx, "deleted-column records", []deletedColumnRow{}, nil, hint)
		if err != nil || skip {
			return err
		}
	}
	printContextBanner(cmd, ctx)
	columns := deletedColumnColumns
	if ctx.Verbosity >= 1 {
		columns = deletedColumnVerboseColumns
	}
	return printListPage(cmd, records, listPage{noun: "deleted-column records"}, func(data any) error {
		if l, ok := data.(output.List); ok {
			format, _ := cmd.Flags().GetString("output")
			return output.WriteRaw(cmd.OutOrStdout(), format, l)
		}
		if rs, ok := data.([]datasets.DeletedColumnRecord); ok {
			data = deletedColumnRows(rs, tableID)
		}
		return tableui.PrintFromCmd(cmd, data, columns)
	})
}

// deletedColumnRow is one deleted-column record as the table view shows it.
type deletedColumnRow struct {
	ID         int    `json:"id"`
	Column     string `json:"column"`
	Policy     string `json:"policy"`
	DeletedIn  string `json:"deleted_in"`
	CopiedFrom string `json:"copied_from"`
	DecidedBy  string `json:"decided_by"`
	Decided    string `json:"decided"`
	State      string `json:"state"`
	Effective  string `json:"effective"`
	Migration  string `json:"migration"`
	Ended      string `json:"ended"`
	EndedBy    string `json:"ended_by"`
	Restore    string `json:"restore"`
	Edits      int    `json:"edits"`
	Reason     string `json:"reason"`
}

func deletedColumnRows(records []datasets.DeletedColumnRecord, tableID int) []deletedColumnRow {
	out := make([]deletedColumnRow, len(records))
	for i := range records {
		r := &records[i]
		row := deletedColumnRow{
			ID:         r.ID,
			Column:     oneLine(r.FieldName),
			Policy:     string(r.FutureFilesPolicy),
			DeletedIn:  oneLine(datasets.DeletedInTable(r)),
			CopiedFrom: "-",
			DecidedBy:  oneLine(datasets.UserLabel(r.DecidedByName, r.DecidedByUserID)),
			Decided:    timeutil.FormatRelative(r.DecidedAt),
			State:      datasets.DeletedColumnState(r),
			Effective:  "-",
			Migration:  "-",
			Ended:      "-",
			EndedBy:    "-",
			Restore:    datasets.DeletedColumnRestore(r),
			Edits:      len(r.Edits),
			Reason:     oneLine(r.Reason),
		}
		if datasets.DeletedColumnInherited(r, tableID) {
			row.DeletedIn += " (inherited)"
		}
		if r.CopiedFromRecordID != nil {
			row.CopiedFrom = strconv.Itoa(*r.CopiedFromRecordID)
		}
		if r.EffectiveAt != nil {
			row.Effective = timeutil.FormatRelative(*r.EffectiveAt)
		}
		if r.MigrationModelID != nil {
			row.Migration = strconv.Itoa(*r.MigrationModelID)
		}
		if r.EndedAt != nil {
			row.Ended = timeutil.FormatRelative(*r.EndedAt)
			row.EndedBy = oneLine(datasets.UserLabel(r.EndedByName, r.EndedByUserID))
		}
		if row.Reason == "" {
			row.Reason = "-"
		}
		out[i] = row
	}
	return out
}
