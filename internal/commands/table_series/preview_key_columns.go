package table_series //nolint:revive // Package name mirrors the command.

import (
	"encoding/csv"
	"fmt"
	"strings"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/output"
	"github.com/qlustered/qctl/internal/pkg/tableui"
	"github.com/qlustered/qctl/internal/table_series"
	"github.com/spf13/cobra"
)

const keyColumnsFlag = "key-columns"

func newPreviewKeyColumnsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "preview-key-columns <name-or-id>",
		Short: "Compare candidate key columns for a reporting period (Qluster ops)",
		Long: `Count duplicate, identical and blank-key rows for candidate keys on one
period's loaded table and quarantine. The preview is read-only and requires
the Qluster ops permission ops:series-period:manage.

Pass --key-columns once per candidate key, up to five times. Use commas
between columns of a composite key and CSV quotes around a name containing
a comma. Column names are matched as supplied, including spaces and case.

Duplicate keys are grouped per data source. Identical rows are a subset of
duplicate rows. Blank rows count singletons with a blank key part. A partial
scan reports counts for the checked rows. Loaded values can differ from the
keys a reload produces.

JSON and YAML print the API response, including rows_checked and whole_table.

Examples:
  qctl table-series preview-key-columns "Monthly bordereau" --period 2026-09 --key-columns policy_id --key-columns policy_id,region
  qctl table-series preview-key-columns "Monthly bordereau" --period 2026-09 --key-columns '"Policy, ID",region' -o json`,
		Annotations: cmdutil.WithFormats(catalog.For("table-series"), "table", "json", "yaml"),
		Args:        cobra.ExactArgs(1),
		RunE:        runPreviewKeyColumns,
	}
	cmd.Flags().String("period", "", "Exact reporting period key (required)")
	cmd.Flags().StringArray(keyColumnsFlag, nil, "CSV column names for one candidate key (repeatable, up to five sets)")
	_ = cmd.MarkFlagRequired("period")
	_ = cmd.MarkFlagRequired(keyColumnsFlag)
	return cmd
}

func parseKeyColumnSets(values []string) ([][]string, error) {
	const maxSets = 5
	if len(values) == 0 || len(values) > maxSets {
		return nil, qerrors.NewBadUsagef("provide one to %d --key-columns sets", maxSets)
	}
	sets := make([][]string, 0, len(values))
	for i, value := range values {
		reader := csv.NewReader(strings.NewReader(value))
		columns, err := reader.Read()
		if err != nil || reader.InputOffset() != int64(len(value)) {
			return nil, qerrors.NewBadUsagef("--key-columns set %d must be one CSV record of column names", i+1)
		}
		seen := make(map[string]bool, len(columns))
		for _, column := range columns {
			if strings.TrimSpace(column) == "" || seen[column] {
				return nil, qerrors.NewBadUsagef("--key-columns set %d must contain distinct, nonblank column names", i+1)
			}
			seen[column] = true
		}
		sets = append(sets, columns)
	}
	return sets, nil
}

func runPreviewKeyColumns(cmd *cobra.Command, args []string) error {
	if err := table_series.ValidateReference(args[0]); err != nil {
		return err
	}
	period, _ := cmd.Flags().GetString("period")
	if err := table_series.ValidatePeriodKey(period); err != nil {
		return err
	}
	values, _ := cmd.Flags().GetStringArray(keyColumnsFlag)
	sets, err := parseKeyColumnSets(values)
	if err != nil {
		return err
	}
	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}
	client := table_series.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	token := ctx.Credential.AccessToken
	id, err := client.ResolveID(token, args[0])
	if err != nil {
		return err
	}
	result, body, err := client.PreviewPeriodKeyColumns(cmd.Context(), token, id, period, sets)
	if err != nil {
		return err
	}
	w := cmd.OutOrStdout()
	switch format, _ := cmd.Flags().GetString("output"); output.Format(format) {
	case output.FormatJSON:
		return output.WriteIndentedJSON(w, body)
	case output.FormatYAML:
		return output.WriteJSONAsYAML(w, body)
	default:
		return printKeyColumnsPreview(cmd, result)
	}
}

type keyColumnsPreviewRow struct {
	Columns       string `json:"columns"`
	DuplicateRows int    `json:"duplicate_rows"`
	IdenticalRows int    `json:"identical_rows"`
	BlankRows     int    `json:"blank_rows"`
}

func printKeyColumnsPreview(cmd *cobra.Command, result *api.SeriesPeriodKeyColumnsPreviewResponseSchema) error {
	rows := make([]keyColumnsPreviewRow, 0, len(result.KeyColumnSets))
	for _, counts := range result.KeyColumnSets {
		rows = append(rows, keyColumnsPreviewRow{
			Columns: fmt.Sprintf("%q", counts.Columns), DuplicateRows: counts.DuplicateRows,
			IdenticalRows: counts.IdenticalRows, BlankRows: counts.BlankRows,
		})
	}
	if err := tableui.PrintFromCmd(cmd, rows, "columns,duplicate_rows,identical_rows,blank_rows"); err != nil {
		return err
	}
	coverage := "whole table"
	if !result.WholeTable {
		coverage = "partial scan, counts for checked rows only"
	}
	_, err := fmt.Fprintf(cmd.OutOrStdout(), "Rows checked: %d (%s)\n", result.RowsChecked, coverage)
	return err
}
