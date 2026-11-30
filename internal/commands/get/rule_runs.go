package get

import (
	"fmt"
	"strings"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/output"
	"github.com/qlustered/qctl/internal/pkg/tableui"
	"github.com/qlustered/qctl/internal/pkg/timeutil"
	"github.com/qlustered/qctl/internal/rule_runs"
	"github.com/spf13/cobra"
)

const (
	ruleRunColumns        = "id,kind,state,job,evaluated,clean,bad,skip_reason,started,finished"
	ruleRunVerboseColumns = "id,kind,state,job,evaluated,not_evaluated,clean,bad,guest_failures,skip_reason,cloud_source_id,manifest_id,started,finished"
)

// validRuleRunOrderBy is the route's order_by vocabulary.
var validRuleRunOrderBy = []string{
	string(api.RuleRunOrderByID),
	string(api.RuleRunOrderByStartedAt),
	string(api.RuleRunOrderByFinishedAt),
	string(api.RuleRunOrderByRunKind),
	string(api.RuleRunOrderByState),
}

// validRuleRunKinds is the run_kind vocabulary.
var validRuleRunKinds = []string{
	string(api.RuleRunKindIngestion),
	string(api.RuleRunKindPartitionSlice),
	string(api.RuleRunKindQuarantineReprocess),
	string(api.RuleRunKindCompositeRecompute),
	string(api.RuleRunKindDryRun),
	string(api.RuleRunKindMissingRecord),
}

// NewRuleRunsCommand creates the get rule-runs command.
func NewRuleRunsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "rule-runs [table-id-or-name]",
		Aliases: []string{"rule-run"},
		Short:   "List a table's rule runs: each execution of its rules and what it found",
		Long: `List the rule runs recorded for a table, newest first: which pipeline
execution ran the rules, the job it belonged to, how many rows it evaluated and
how many it found clean or bad, and -- for a run that evaluated nothing on
purpose -- why.

  qctl get rule-runs orders
  qctl get rule-runs orders --run-kind missing_record --since 24h
  qctl get rule-runs --table-id 42 --ingestion-job-id 311 -o yaml
  qctl get rule-runs orders -o name | head -1 | xargs qctl describe rule-run

KIND is the pipeline execution: ingestion, partition_slice,
quarantine_reprocess, composite_recompute, dry_run or missing_record. JOB is
the dry-run, composite-run or ingestion job the run belonged to, as a
kind/<id> reference 'qctl describe' takes. SKIP-REASON is set only on a
missing-record pass of a file released past a pre-load key-drop
(key_drop_released) or no-data-rows (no_data_rows_released) hold; such a run
finishes having evaluated no rows.

--run-kind is repeatable. --since and --until bound the run's start time,
both inclusive. --order-by is one of id, started_at, finished_at, run_kind or
state (default id); the order is descending, and --reverse makes it ascending.
--page and --limit select one page (default: page 1, limit 20). -v adds the
NOT-EVALUATED, GUEST-FAILURES, CLOUD-SOURCE-ID and MANIFEST-ID columns.

-o name prints rule-run/<id>, which 'qctl describe rule-run' and
'qctl run rule-run-replay' take.`,
		Annotations: cmdutil.WithArgKinds(catalog.For("rule-run"), "table"),
		Args:        cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			positional := ""
			if len(args) == 1 {
				positional = args[0]
			}
			return runRuleRuns(cmd, positional)
		},
	}
	cmdutil.AddTableFlags(cmd, "Table (dataset)")
	cmd.Flags().StringArray("run-kind", nil, "Only runs of this kind ("+strings.Join(validRuleRunKinds, ", ")+"); repeatable")
	cmdutil.RefInt(cmd.Flags(), "ingestion-job-id", "ingestion-job", "Only runs of this ingestion job")
	cmdutil.RefInt(cmd.Flags(), "composite-run-job-id", "composite-run-job", "Only runs of this composite run job")
	cmd.Flags().String("since", "", "Only runs started at or after this time: 2026-08-30T14:00:00Z, 2026-08-30 (midnight UTC), or 24h")
	cmd.Flags().String("until", "", "Only runs started at or before this time: 2026-08-30T14:00:00Z or 2026-08-30 (midnight UTC)")
	cmd.Flags().String("order-by", string(api.RuleRunOrderByID), "Order by field ("+strings.Join(validRuleRunOrderBy, ", ")+")")
	cmd.Flags().Bool("reverse", false, "Oldest first instead of newest first")
	cmd.Flags().Int("page", 1, "Page number")
	cmd.Flags().Int("limit", 20, "Runs per page")
	cmdutil.DeclareColumns(cmd, []ruleRunRow(nil))
	return cmd
}

// ruleRunsFlags is every refusal decided from the flags, all of them before
// Bootstrap and all exit 2.
func ruleRunsFlags(cmd *cobra.Command) (rule_runs.ListFilter, error) {
	var f rule_runs.ListFilter
	var err error
	if f.Page, f.Limit, err = paginationFlags(cmd); err != nil {
		return f, err
	}
	kinds, _ := cmd.Flags().GetStringArray("run-kind")
	for _, k := range kinds {
		kind := api.RuleRunKind(k)
		if !kind.Valid() {
			return f, qerrors.NewBadUsagef("invalid --run-kind %q (valid: %s)", k, strings.Join(validRuleRunKinds, ", "))
		}
		f.RunKinds = append(f.RunKinds, kind)
	}
	if f.IngestionJobID, _, err = cmdutil.PositiveIDFlag(cmd, "ingestion-job-id"); err != nil {
		return f, err
	}
	if f.CompositeRunJobID, _, err = cmdutil.PositiveIDFlag(cmd, "composite-run-job-id"); err != nil {
		return f, err
	}
	if f.StartedAfter, err = parseHistoryTimeFlag(cmd, "since", true); err != nil {
		return f, err
	}
	if f.StartedBefore, err = parseHistoryTimeFlag(cmd, "until", false); err != nil {
		return f, err
	}
	f.OrderBy, _ = cmd.Flags().GetString("order-by")
	if err := validateSortField(f.OrderBy, validRuleRunOrderBy); err != nil {
		return f, err
	}
	f.Reverse, _ = cmd.Flags().GetBool("reverse")
	return f, nil
}

func runRuleRuns(cmd *cobra.Command, tableArg string) error {
	filter, err := ruleRunsFlags(cmd)
	if err != nil {
		return err
	}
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

	client, err := rule_runs.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}
	list, err := client.List(ctx.Credential.AccessToken, tableID, filter)
	if err != nil {
		return err
	}

	page, limit := filter.Page, filter.Limit
	lp := listPage{noun: "rule runs", page: &page, limit: &limit, total: list.TotalRows, more: list.Next != nil}
	if len(list.Results) == 0 {
		skip, err := printEmptyResult(cmd, ctx, "rule runs", []ruleRunRow{}, list.TotalRows)
		if err != nil || skip {
			return err
		}
	}
	printContextBanner(cmd, ctx)
	columns := ruleRunColumns
	if ctx.Verbosity >= 1 {
		columns = ruleRunVerboseColumns
	}
	return printListPage(cmd, list.Results, lp, func(data any) error {
		format, _ := cmd.Flags().GetString("output")
		if l, ok := data.(output.List); ok {
			return output.WriteRaw(cmd.OutOrStdout(), format, l)
		}
		if format == string(output.FormatName) {
			for _, r := range list.Results {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s/%d\n", rule_runs.RefKind, r.ID); err != nil {
					return err
				}
			}
			return nil
		}
		return tableui.PrintFromCmd(cmd, ruleRunRows(list.Results), columns)
	})
}

// ruleRunRow is one rule run as the table view shows it.
type ruleRunRow struct {
	ID            int    `json:"id"`
	Kind          string `json:"kind"`
	State         string `json:"state"`
	Job           string `json:"job"`
	Evaluated     int    `json:"evaluated"`
	NotEvaluated  int    `json:"not_evaluated"`
	Clean         int    `json:"clean"`
	Bad           int    `json:"bad"`
	GuestFailures int    `json:"guest_failures"`
	SkipReason    string `json:"skip_reason"`
	CloudSourceID int    `json:"cloud_source_id"`
	ManifestID    string `json:"manifest_id"`
	Started       string `json:"started"`
	Finished      string `json:"finished"`
}

func ruleRunRows(runs []rule_runs.Run) []ruleRunRow {
	rows := make([]ruleRunRow, len(runs))
	for i := range runs {
		r := &runs[i]
		skip := rule_runs.SkipReason(r.SkipReason)
		if skip == "" {
			skip = "-"
		}
		finished := "-"
		if r.FinishedAt != nil {
			finished = timeutil.FormatRelativePtr(r.FinishedAt)
		}
		rows[i] = ruleRunRow{
			ID:            r.ID,
			Kind:          string(r.RunKind),
			State:         string(r.State),
			Job:           rule_runs.JobColumn(r),
			Evaluated:     r.RowsEvaluated,
			NotEvaluated:  r.RowsNotEvaluated,
			Clean:         r.RowsClean,
			Bad:           r.RowsBad,
			GuestFailures: r.GuestFailureCount,
			SkipReason:    skip,
			CloudSourceID: r.DataSourceModelID,
			ManifestID:    r.ManifestID.String(),
			Started:       timeutil.FormatRelative(r.StartedAt),
			Finished:      finished,
		}
	}
	return rows
}
