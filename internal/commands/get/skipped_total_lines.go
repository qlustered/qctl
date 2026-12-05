package get

import (
	"strings"

	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/output"
	"github.com/qlustered/qctl/internal/pkg/tableui"
	"github.com/qlustered/qctl/internal/stored_items"
	"github.com/spf13/cobra"
)

const skippedTotalLineColumns = "line,words,values"

// NewSkippedTotalLinesCommand creates the get skipped-total-lines command.
func NewSkippedTotalLinesCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skipped-total-lines <file-id>",
		Short: "List a file's lines skipped because they matched configured total words",
		Long: `List the lines skipped because they matched the configured total words.
Each record includes the line number in the file as sent (including the
header row), the matched words, and the line's cell values. The server masks
values in PII columns.

  qctl get skipped-total-lines 311
  qctl get skipped-total-lines file/311 --page 2 --limit 100 -o yaml

--page and --limit select one page (default: page 1, limit 50).
--limit is at most 100. JSON/YAML preserve the server's records.`,
		Annotations: cmdutil.WithFormats(catalog.For("file"), "table", "json", "yaml"),
		Args:        cobra.ExactArgs(1),
		RunE:        runSkippedTotalLines,
	}
	cmd.Flags().Int("page", 1, "Page number")
	cmd.Flags().Int("limit", 50, "Lines per page (1-100)")
	cmdutil.DeclareColumns(cmd, []skippedTotalLineRow(nil))
	return cmd
}

func runSkippedTotalLines(cmd *cobra.Command, args []string) error {
	const noun = "skipped total lines"
	fileID, err := parseFileLineID(args[0])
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
	list, err := client.ListSkippedTotalLines(cmd.Context(), ctx.Credential.AccessToken, fileID, page, limit)
	if err != nil {
		return err
	}
	if len(list.Results) == 0 {
		skip, err := printEmptyResult(cmd, ctx, noun, []skippedTotalLineRow{}, list.TotalRows)
		if err != nil || skip {
			return err
		}
	}
	printContextBanner(cmd, ctx)
	lp := listPage{noun: noun, page: &page, limit: &limit, total: list.TotalRows, more: list.Next != nil, noFilters: true}
	return printListPage(cmd, list.Results, lp, func(data any) error {
		if l, ok := data.(output.List); ok {
			format, _ := cmd.Flags().GetString("output")
			return output.WriteRaw(cmd.OutOrStdout(), format, l)
		}
		return tableui.PrintFromCmd(cmd, skippedTotalLineRows(list.Results), skippedTotalLineColumns)
	})
}

type skippedTotalLineRow struct {
	Line   int    `json:"line"`
	Words  string `json:"words"`
	Values string `json:"values"`
}

func skippedTotalLineRows(lines []stored_items.SkippedTotalLine) []skippedTotalLineRow {
	rows := make([]skippedTotalLineRow, len(lines))
	for i, line := range lines {
		cells := make([]string, len(line.Values))
		for j, cell := range line.Values {
			cells[j] = fileLineCell(cell.FieldName, cell.Value)
		}
		values := "-"
		if len(cells) > 0 {
			values = strings.Join(cells, ", ")
		}
		rows[i] = skippedTotalLineRow{Line: line.RowNumber, Words: strings.Join(line.Words, ", "), Values: values}
	}
	return rows
}
