package get

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/output"
	"github.com/qlustered/qctl/internal/pkg/tableui"
	"github.com/qlustered/qctl/internal/pkg/timeutil"
	"github.com/qlustered/qctl/internal/stored_items"
	"github.com/spf13/cobra"
)

const (
	droppedColumnColumns        = "position,header,field,rows,dropped_by,entry,added_by,reason,alert"
	droppedColumnVerboseColumns = "position,header,field,rows,dropped_by,entry,added_by,added,origin,reason,alert"

	// restrictedCell stands in for what the server leaves out for an external
	// user.
	restrictedCell = "(restricted)"
)

// NewDroppedColumnsCommand creates the get dropped-columns command.
func NewDroppedColumnsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "dropped-columns <file-id>",
		Short: "List a file's columns that held data but were not loaded, and what dropped them",
		Long: `List the columns of a file that held data but were not loaded, in the file's
column order: each column's 0-based position, header, clean name and the rows
holding a value, then what dropped it -- an ignore entry of the table, of a
cloud source or of the file, an ignore word of the table, a column id a cloud
source ignores, a column deleted from the table, or a blank header -- with who
added that entry, why, and its dropped_column_data alert.

  qctl get dropped-columns 311
  qctl get dropped-columns file/311 --page 2 --limit 100
  qctl get dropped-columns 311 -o yaml

A column dropped by several entries appears once per entry. DROPPED-BY is
"table name", "table word", "cloud-source/<id> name",
"cloud-source/<id> position", "file name", "deleted column" or "blank header";
ENTRY is the listed name, word or column id, or a blank header's 1-based
position. ADDED-BY and REASON are "-" when the server does not know who added
the entry. For an external user the server leaves out what dropped each column
and its alerts; those cells read (restricted).

A file whose columns were never counted is not the same as a file that dropped
nothing: the first prints a "never scanned" note instead of a table, and
-o json|yaml carry "scanned" next to the items.

--page and --limit select one page (default: page 1, limit 50); --limit is at
most 100. -v adds the ADDED and ORIGIN columns.`,
		Annotations: cmdutil.WithFormats(catalog.For("file"), "table", "json", "yaml"),
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDroppedColumns(cmd, args[0])
		},
	}
	cmd.Flags().Int("page", 1, "Page number")
	cmd.Flags().Int("limit", 50, "Columns per page (1-100)")
	cmdutil.DeclareColumns(cmd, []droppedColumnRow(nil))
	return cmd
}

// droppedColumnList is the List -o json|yaml prints, with whether the file's
// columns were counted.
type droppedColumnList struct {
	output.List
	Scanned bool `json:"scanned"`
}

func runDroppedColumns(cmd *cobra.Command, fileArg string) error {
	fileID, err := parseFileLineID(fileArg)
	if err != nil {
		return err
	}
	page, limit, err := fileLinePaginationFlags(cmd)
	if err != nil {
		return err
	}
	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}
	client, err := stored_items.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	if err != nil {
		return err
	}
	list, err := client.ListDroppedColumns(ctx.Credential.AccessToken, fileID, page, limit)
	if err != nil {
		return err
	}
	return printDroppedColumns(cmd, ctx, fileID, list, page, limit)
}

// printDroppedColumns prints one page of the file's dropped columns, or the
// never-scanned note in table format when the server did not count them.
func printDroppedColumns(cmd *cobra.Command, ctx *cmdutil.CommandContext, fileID int, list *stored_items.DroppedColumnList, page, limit int) error {
	if !list.Scanned && isTableFormat(cmd) {
		if err := validateColumnsFlag(cmd, []droppedColumnRow{}); err != nil {
			return err
		}
		fmt.Fprintf(cmd.ErrOrStderr(),
			"File %d was never scanned for dropped columns, so this cannot say whether it dropped any:\n"+
				"its columns are counted when a load of it finishes.\n", fileID)
		return nil
	}

	lp := listPage{noun: "dropped columns", page: &page, limit: &limit, total: list.TotalRows, more: list.Next != nil, noFilters: true}
	if len(list.Results) == 0 {
		skip, err := printEmptyResult(cmd, ctx, "dropped columns", []droppedColumnRow{}, list.TotalRows)
		if err != nil || skip {
			return err
		}
	}
	printContextBanner(cmd, ctx)
	columns := droppedColumnColumns
	if ctx.Verbosity >= 1 {
		columns = droppedColumnVerboseColumns
	}
	err := printListPage(cmd, list.Results, lp, func(data any) error {
		if l, ok := data.(output.List); ok {
			format, _ := cmd.Flags().GetString("output")
			return output.WriteRaw(cmd.OutOrStdout(), format, droppedColumnList{List: l, Scanned: list.Scanned})
		}
		if cols, ok := data.([]stored_items.DroppedColumn); ok {
			data = droppedColumnRows(cols)
		}
		return tableui.PrintFromCmd(cmd, data, columns)
	})
	if err != nil {
		return err
	}
	if isTableFormat(cmd) && anyRestricted(list.Results) {
		fmt.Fprintln(cmd.ErrOrStderr(),
			"What dropped each column, and its alerts, are not shown: the server leaves them out for an external user.")
	}
	return nil
}

// droppedColumnRow is one source of one dropped column as the table view
// shows it.
type droppedColumnRow struct {
	Position  int    `json:"position"`
	Header    string `json:"header"`
	Field     string `json:"field"`
	Rows      int    `json:"rows"`
	DroppedBy string `json:"dropped_by"`
	Entry     string `json:"entry"`
	AddedBy   string `json:"added_by"`
	Added     string `json:"added"`
	Origin    string `json:"origin"`
	Reason    string `json:"reason"`
	Alert     string `json:"alert"`
}

// withSourceCells returns r with every cell describing a source set to cell.
func (r droppedColumnRow) withSourceCells(cell string) droppedColumnRow {
	r.DroppedBy, r.Entry, r.AddedBy, r.Added, r.Origin, r.Reason, r.Alert = cell, cell, cell, cell, cell, cell, cell
	return r
}

// droppedColumnRows renders one row per source of each column, one row with
// restrictedCell cells for a column without its sources, and one row with
// "-" cells for a column with none.
func droppedColumnRows(cols []stored_items.DroppedColumn) []droppedColumnRow {
	out := make([]droppedColumnRow, 0, len(cols))
	for i := range cols {
		c := &cols[i]
		base := droppedColumnRow{
			Position: c.Position,
			Header:   oneLine(c.Header),
			Field:    "-",
			Rows:     c.Rows,
		}
		if c.FieldName != nil && *c.FieldName != "" {
			base.Field = *c.FieldName
		}
		if c.Sources == nil {
			out = append(out, base.withSourceCells(restrictedCell))
			continue
		}
		if len(*c.Sources) == 0 {
			out = append(out, base.withSourceCells("-"))
			continue
		}
		for j, s := range *c.Sources {
			row := base
			row.DroppedBy = droppedBy(s)
			row.Entry = oneLine(s.Entry)
			row.AddedBy, row.Added, row.Origin, row.Reason = provenanceCells(s.Provenance)
			row.Alert = "-"
			if c.AlertIds != nil && j < len(*c.AlertIds) {
				row.Alert = strconv.Itoa((*c.AlertIds)[j])
			}
			out = append(out, row)
		}
	}
	return out
}

// droppedBy names what a source is: the list holding its entry and the
// entry's kind, a deleted column or a blank header.
func droppedBy(s stored_items.DroppedColumnSource) string {
	switch s.Kind {
	case api.DropKindHiddenColumn:
		return "deleted column"
	case api.DropKindBlankHeader:
		return "blank header"
	}
	scope := "-"
	if s.Scope != nil {
		switch *s.Scope {
		case api.DropScopeIntake:
			scope = fmt.Sprintf("cloud-source/%d", s.OwnerID)
		default:
			scope = string(*s.Scope)
		}
	}
	return scope + " " + string(s.Kind)
}

// provenanceCells renders who added an ignore entry, when, by what and why,
// each "-" when unknown.
func provenanceCells(p *api.IgnoreEntryProvenanceReadSchema) (addedBy, added, origin, reason string) {
	if p == nil {
		return "-", "-", "-", "-"
	}
	addedBy = "-"
	switch {
	case p.AddedByName != nil && *p.AddedByName != "":
		addedBy = *p.AddedByName
	case p.AddedByUserID != nil:
		addedBy = p.AddedByUserID.String()
	}
	reason = "-"
	if p.Reason != nil && strings.TrimSpace(*p.Reason) != "" {
		reason = oneLine(*p.Reason)
	}
	return addedBy, timeutil.FormatRelative(p.AddedAt), string(p.Origin), reason
}

func anyRestricted(cols []stored_items.DroppedColumn) bool {
	for i := range cols {
		if cols[i].Sources == nil {
			return true
		}
	}
	return false
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
