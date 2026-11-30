package describe

import (
	"encoding/json"
	"fmt"

	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/pkg/jsonnum"
	"github.com/qlustered/qctl/internal/pkg/printer"
	"github.com/qlustered/qctl/internal/rule_runs"
	"github.com/spf13/cobra"
)

// NewRuleRunCommand creates the describe rule-run command.
func NewRuleRunCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "rule-run <id>",
		Aliases: []string{"rule-runs"},
		Short:   "Show one rule run: what it executed and what it found",
		Long: `Show one rule run: the pipeline execution and job it belonged to, the
rule set (manifest) it executed, and its outcome -- state, row counts, guest
failures, rule load errors and, for a run that evaluated nothing on purpose,
its skip reason.

'qctl get rule-runs <table>' lists the ids this command takes.

spec.manifest.rules lists each configured rule the run executed, by position.
-v adds each rule's code digest, params, column mapping and row filter, and
the manifest's environment.

status.skip_reason is set only on a missing-record pass of a file released
past a pre-load key-drop (key_drop_released) or no-data-rows
(no_data_rows_released) hold, and status.skip_note says which. Such a run
finishes with every row count at 0.

Examples:
  qctl describe rule-run 4711
  qctl describe rule-run 4711 -v
  qctl describe rule-run 4711 -o json`,
		Annotations: cmdutil.WithFormats(catalog.For("rule-run"), "table", "json", "yaml"),
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ids, err := cmdutil.ParseIntArgs(args, "rule run id")
			if err != nil {
				return err
			}

			ctx, err := cmdutil.Bootstrap(cmd)
			if err != nil {
				return err
			}

			client, err := rule_runs.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
			if err != nil {
				return fmt.Errorf("failed to create client: %w", err)
			}

			run, err := client.Get(ctx.Credential.AccessToken, ids[0])
			if err != nil {
				return err
			}

			view := rule_runs.ToView(run, ctx.Verbosity >= 1)

			outputFormat, _ := cmd.Flags().GetString("output")
			if !cmd.Flags().Changed("output") {
				outputFormat = outputFormatYAML
			}

			switch outputFormat {
			case outputFormatJSON:
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(view)
			case outputFormatTable:
				p, err := printer.NewPrinterFromCmd(cmd)
				if err != nil {
					return fmt.Errorf("failed to create output printer: %w", err)
				}
				return p.Print(view)
			default:
				encoder := jsonnum.NewYAMLEncoder(cmd.OutOrStdout())
				encoder.SetIndent(2)
				defer encoder.Close()
				return encoder.Encode(view)
			}
		},
	}

	return cmd
}
