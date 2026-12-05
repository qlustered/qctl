package alert

import (
	"fmt"
	"io"
	"strings"

	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/cmdutil"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/rule_suggestions"
	"github.com/spf13/cobra"
)

const (
	suggestionsFlag    = "suggestions"
	suggestionsDismiss = "dismiss"
)

func (in resolveInput) checkSuggestionFlag(cmd *cobra.Command) error {
	if !cmd.Flags().Changed(suggestionsFlag) {
		return nil
	}
	choice, _ := cmd.Flags().GetString(suggestionsFlag)
	if choice != "accept" && choice != suggestionsDismiss {
		return qerrors.NewBadUsagef("invalid --suggestions %q: choose accept or dismiss", choice)
	}
	if in.dryRun {
		return qerrors.NewBadUsage("--suggestions cannot be combined with --dry-run: pass it when you resolve the alert")
	}
	if in.file == "" && !alerts.ActionPrompts(in.action) {
		return qerrors.NewBadUsage("--suggestions requires --action apply_migration or an AlertResolution manifest")
	}
	return nil
}

func hasSuggestionIDs(spec *alerts.AlertResolutionSpec) bool {
	return len(spec.AcceptSuggestionIDs) > 0 || len(spec.DismissSuggestionIDs) > 0
}

// dismissMigrationJobSuggestions dismisses the previewed IDs outside the draft.
func dismissMigrationJobSuggestions(out io.Writer, ctx *cmdutil.CommandContext, alert *alerts.AlertFull, entries []alerts.GateEntry) error {
	if len(entries) == 0 {
		return nil
	}
	if !alerts.Resolves(alerts.ModeOf(alert.ActionModes, string(api.AlertActionApplyMigration))) {
		return qerrors.NewBadUsagef("direct apply_migration is unavailable for alert %d; see its available actions with qctl describe alert %d",
			alert.ID, alert.ID)
	}
	client, err := rule_suggestions.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.ID)
	}
	result, err := client.BulkDismiss(ctx.Credential.AccessToken, alert.DatasetID, rule_suggestions.BulkSelector{IDs: ids}, false)
	if err != nil {
		return fmt.Errorf("migration resolve was not sent; check the table's suggestions before retrying: %w", err)
	}
	if result.Processed != len(ids) || result.Skipped != 0 || len(result.Errors) != 0 {
		details := ""
		if len(result.Errors) > 0 {
			details = "\n" + strings.Join(result.Errors, "\n")
		}
		return fmt.Errorf("migration resolve was not sent: dismissed %d of %d rule suggestions on table %d; review the remaining suggestions before retrying%s",
			result.Processed, len(ids), alert.DatasetID, details)
	}
	fmt.Fprintf(out, "Dismissed %d rule suggestion(s) separately before resolving the migration.\n", result.Processed)
	return nil
}
