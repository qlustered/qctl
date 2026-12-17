package get

import (
	"fmt"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/datasets"
	"github.com/qlustered/qctl/internal/output"
	"github.com/qlustered/qctl/internal/pkg/tableui"
	"github.com/spf13/cobra"
)

const (
	ignoreEntryColumns        = "scope,cloud_source,kind,entry,hidden_column,added_by,reason"
	ignoreEntryVerboseColumns = "scope,cloud_source,kind,entry,hidden_column,added_by,added,origin,reason"
)

// NewIgnoreEntriesCommand creates the get ignore-entries command.
func NewIgnoreEntriesCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ignore-entries [table-id-or-name]",
		Short: "List a table's ignored column names and words, and its cloud sources' ignored names and column ids, with who added each and why",
		Long: `List the ignore entries a file's columns are dropped by: the table's ignored
column names, then its ignore words, then each cloud source's ignored column
names and then its ignored column ids, by cloud source. Each entry shows who
added it, why, and whether it names a column deleted from the table.

  qctl get ignore-entries orders
  qctl get ignore-entries --table-id 42 -o yaml
  qctl get ignore-entries orders -v

SCOPE is "table" or "cloud-source/<id>", with the cloud source's name under
CLOUD-SOURCE. KIND is "name" (a column name), "word" (a word that drops any
column whose name holds it) or "position" (a cloud source's column id, such as
C or 3, that drops the column at that place in the file). HIDDEN-COLUMN is true
for a table name entry that names a column deleted from the table. ADDED-BY and
REASON are "-" when the server does not know who added the entry. A file's own
ignored names are not listed here.

Every entry comes back at once; there is no paging. -v adds the ADDED and
ORIGIN columns.`,
		Annotations: cmdutil.WithFormats(cmdutil.WithArgKinds(catalog.For("table-config"), "table"), "table", "json", "yaml"),
		Args:        cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			positional := ""
			if len(args) == 1 {
				positional = args[0]
			}
			return runIgnoreEntries(cmd, positional)
		},
	}
	cmdutil.AddTableFlags(cmd, "Table (dataset)")
	cmdutil.DeclareColumns(cmd, []ignoreEntryRow(nil))
	return cmd
}

func runIgnoreEntries(cmd *cobra.Command, tableArg string) error {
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
	client := datasets.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	entries, err := client.ListIgnoreEntries(ctx.Credential.AccessToken, tableID)
	if err != nil {
		return err
	}

	if len(entries) == 0 {
		skip, err := printEmptyResult(cmd, ctx, "ignore entries", []ignoreEntryRow{}, nil)
		if err != nil || skip {
			return err
		}
	}
	printContextBanner(cmd, ctx)
	columns := ignoreEntryColumns
	if ctx.Verbosity >= 1 {
		columns = ignoreEntryVerboseColumns
	}
	return printListPage(cmd, entries, listPage{noun: "ignore entries"}, func(data any) error {
		if l, ok := data.(output.List); ok {
			format, _ := cmd.Flags().GetString("output")
			return output.WriteRaw(cmd.OutOrStdout(), format, l)
		}
		if es, ok := data.([]datasets.IgnoreEntry); ok {
			data = ignoreEntryRows(es)
		}
		return tableui.PrintFromCmd(cmd, data, columns)
	})
}

// ignoreEntryRow is one ignore entry as the table view shows it.
type ignoreEntryRow struct {
	Scope        string `json:"scope"`
	CloudSource  string `json:"cloud_source"`
	Kind         string `json:"kind"`
	Entry        string `json:"entry"`
	HiddenColumn bool   `json:"hidden_column"`
	AddedBy      string `json:"added_by"`
	Added        string `json:"added"`
	Origin       string `json:"origin"`
	Reason       string `json:"reason"`
}

func ignoreEntryRows(entries []datasets.IgnoreEntry) []ignoreEntryRow {
	out := make([]ignoreEntryRow, len(entries))
	for i := range entries {
		e := &entries[i]
		row := ignoreEntryRow{
			Scope:        string(e.Scope),
			CloudSource:  "-",
			Kind:         string(e.Kind),
			Entry:        oneLine(e.Entry),
			HiddenColumn: e.HiddenColumn,
		}
		if e.Scope == api.TableIgnoreEntrySchemaScopeIntake {
			row.Scope = fmt.Sprintf("cloud-source/%d", e.OwnerID)
			if e.IntakeName != nil && *e.IntakeName != "" {
				row.CloudSource = oneLine(*e.IntakeName)
			}
		}
		row.AddedBy, row.Added, row.Origin, row.Reason = provenanceCells(e.Provenance)
		out[i] = row
	}
	return out
}
