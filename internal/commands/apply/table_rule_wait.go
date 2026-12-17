package apply

import (
	"fmt"
	"io"

	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/commands/rulewait"
	"github.com/qlustered/qctl/internal/dataset_rules"
	"github.com/qlustered/qctl/internal/datasets"
	"github.com/qlustered/qctl/internal/rule_suggestions"
	"github.com/qlustered/qctl/internal/terminal"
	"github.com/spf13/cobra"
)

// tableRuleApplyOptions holds a TableRule document's apply options and clients.
type tableRuleApplyOptions struct {
	yes         bool
	suggestions *rule_suggestions.Client
	// schemas reads the table's applied schema for a patch's produced-field
	// effects.
	schemas *datasets.Client
	// wait is --wait; nil without it.
	wait *tableRuleWait
}

// tableRuleWait is --wait for a TableRule document: the shared validation
// wait, and what a passed rule's draft-migration follow-up reads.
type tableRuleWait struct {
	*rulewait.Waiter
	// canPrompt is cmdutil.CanPrompt(), which decides the --yes suffix of a
	// suggested apply_migration line.
	canPrompt bool
	alerts    *alerts.Client
}

// tableRuleOptions builds the apply options and clients.
func tableRuleOptions(cmd *cobra.Command, ctx *cmdutil.CommandContext) (tableRuleApplyOptions, error) {
	yes, _ := cmd.Flags().GetBool("yes")
	suggestions, err := rule_suggestions.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	if err != nil {
		return tableRuleApplyOptions{}, err
	}
	opts := tableRuleApplyOptions{yes: yes, suggestions: suggestions, schemas: datasets.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)}
	timeout, wait, err := cmdutil.WaitFlags(cmd)
	if err != nil || !wait {
		return opts, err
	}
	opts.wait = &tableRuleWait{
		Waiter:    rulewait.New(cmd, ctx, timeout),
		canPrompt: cmdutil.CanPrompt(),
		alerts:    alerts.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity),
	}
	return opts, nil
}

// writeNothingToWaitFor prints the line --wait leaves for a document whose
// apply started no wait.
func writeNothingToWaitFor(w io.Writer, why string) {
	fmt.Fprintf(w, "--wait: nothing to wait for: %s\n", why)
}

// writeStagedNothingToWaitFor is writeNothingToWaitFor for a staged
// instantiate; it does nothing when wait is nil.
func writeStagedNothingToWaitFor(w io.Writer, staged *dataset_rules.InstantiateSuggestion, wait *tableRuleWait) {
	if wait == nil {
		return
	}
	writeNothingToWaitFor(w, fmt.Sprintf("the instantiation was staged for review as suggestion %s, so no rule exists yet", staged.ID))
}

// nothingToWaitFor is why a 201 starts no wait, "" when it starts one: a wait
// starts for a rule in pending_validation whose validation_state is queued,
// in_flight or absent.
func nothingToWaitFor(created *dataset_rules.DatasetRuleDetail) string {
	label := fmt.Sprintf("table rule %s (%s)", terminal.Sanitize(created.InstanceName), created.ID)
	var validation api.ValidationEvidenceKind
	if created.ValidationState != nil {
		validation = *created.ValidationState
	}
	switch {
	case created.State == api.DatasetRuleStateEnabled:
		return label + " was created enabled"
	case created.State != api.DatasetRuleStatePendingValidation:
		return fmt.Sprintf("%s was created %s", label, terminal.Sanitize(string(created.State)))
	}
	switch validation {
	case "", api.ValidationEvidenceKindQueued, api.ValidationEvidenceKindInFlight:
		return ""
	case api.ValidationEvidenceKindNone:
		return label + " has no validation dry run queued (validation: none)"
	}
	return fmt.Sprintf("%s was created pending_validation (validation: %s)", label, terminal.Sanitize(string(validation)))
}

// waitForCreatedTableRule is --wait for a 201, and returns the rule as last
// read: created itself unless a poll read it again. It does nothing when wait
// is nil, and prints one line to errOut when the rule starts no wait
// (nothingToWaitFor). Otherwise it polls the rule until its validation
// settles, printing progress to errOut, and prints how it ended to out. The
// returned error is the timeout, a poll's permanent failure, the
// *qerrors.Interrupted of a signal, or dataset_rules.ValidationVerdict for an
// outcome that did not pass.
func waitForCreatedTableRule(out, errOut io.Writer, client *dataset_rules.Client, token string, created *dataset_rules.DatasetRuleDetail, wait *tableRuleWait) (*dataset_rules.DatasetRuleDetail, error) {
	if wait == nil {
		return created, nil
	}
	if why := nothingToWaitFor(created); why != "" {
		writeNothingToWaitFor(errOut, why)
		return created, nil
	}

	snapshot, outcome, err := wait.Await(errOut, client, token, created, nil)
	latest := created
	if snapshot != nil && snapshot.Rule != nil {
		latest = snapshot.Rule
	}
	if err != nil {
		return latest, err
	}

	dataset_rules.WriteValidationOutcome(out, snapshot, outcome)
	if outcome == dataset_rules.ValidationPassedPendingMigration {
		renderValidatedMigrationFollowUp(out, token, snapshot.Rule, wait)
	}
	fmt.Fprintln(out)
	return latest, dataset_rules.ValidationVerdict(snapshot, outcome, wait.Reason(token, snapshot, outcome))
}

// renderValidatedMigrationFollowUp prints the draft's review alert or its lookup,
// with unlock guidance when the table's period is locked.
func renderValidatedMigrationFollowUp(out io.Writer, token string, rule *dataset_rules.DatasetRuleDetail, wait *tableRuleWait) {
	migrationID := *rule.PendingMigrationModelID
	applyMigration := string(api.AlertActionApplyMigration)
	alertID, found := wait.alerts.FindMigrationReviewAlert(token, rule.DatasetID, migrationID)
	if !found {
		if table, err := wait.Datasets.GetDataset(token, rule.DatasetID); err == nil {
			if locked := datasets.LockedPeriodOf(table); locked != nil {
				renderLockedMigrationFollowUp(out, rule.DatasetID, locked, wait.canPrompt)
				return
			}
		}
	}
	if found {
		fmt.Fprintf(out, "  alert       : %d (needs_review_migration for draft migration %d)\n", alertID, migrationID)
	} else {
		fmt.Fprintf(out, "  alert       : no unresolved needs_review_migration alert on table %d names draft migration %d\n", rule.DatasetID, migrationID)
	}
	fmt.Fprintf(out, "  note        : %s applies the table's WHOLE draft migration, not only this rule's columns\n", applyMigration)
	fmt.Fprintln(out, "  key columns : a mirror or append table's first migration also takes --key-columns <a,b> or --no-key-columns")
	fmt.Fprintln(out)
	if found {
		renderBreadcrumbs(out, []breadcrumb{
			{fmt.Sprintf("qctl alert resolve %d --action %s%s", alertID, applyMigration, alerts.YesFlag(applyMigration, wait.canPrompt)), "apply the draft; that enables the rule"},
			{fmt.Sprintf("qctl describe table-schema --table-id %d", rule.DatasetID), "the draft carrying the columns"},
		})
		return
	}
	renderBreadcrumbs(out, []breadcrumb{
		{fmt.Sprintf("qctl get alerts --table-id %d --issue-type needs_review_migration", rule.DatasetID), "find the review alert"},
		{fmt.Sprintf("qctl describe table-schema --table-id %d", rule.DatasetID), "the draft carrying the columns"},
	})
}

// renderLockedMigrationFollowUp prints the lock and how to find the review alert after unlocking.
func renderLockedMigrationFollowUp(out io.Writer, datasetID int, locked *datasets.LockedPeriod, canPrompt bool) {
	fmt.Fprintf(out, "  alert       : %s is locked; unresolved migration alerts are hidden\n\n", locked)
	unlock := locked.UnlockCommand()
	if !canPrompt {
		unlock += " --yes"
	}
	renderBreadcrumbs(out, []breadcrumb{
		{unlock, "unlock the period (requires deliverable:admin)"},
		{fmt.Sprintf("qctl get alerts --table-id %d --issue-type needs_review_migration", datasetID), "find the review alert after unlocking"},
		{fmt.Sprintf("qctl describe table-schema --table-id %d", datasetID), "the draft carrying the columns"},
	})
}
