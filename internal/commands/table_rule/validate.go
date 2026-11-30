package table_rule //nolint:revive // Matches the command directory.

import (
	"fmt"
	"io"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/commands/rulewait"
	"github.com/qlustered/qctl/internal/dataset_rules"
	"github.com/qlustered/qctl/internal/terminal"
	"github.com/spf13/cobra"
)

func newValidateCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "validate <name-or-id>",
		Short: "Queue a validation dry run of a table rule's saved configuration",
		Long: `Queue a validation dry run of a table rule's saved configuration, without
editing the rule.

This is the run an enable refused with RULE_VALIDATION_REQUIRED asks for: a
rule whose validation_state is none, failed or stale. A rule whose validation
is already queued or running is returned unchanged. An enabled or disabled rule
keeps its state and settings whatever the run's verdict. The table's change
review policy does not apply.

The server refuses (exit 2) a rule that is broken, deleted, staged for
deletion or validation_failed, one that needs no validation, one that already
passed with its current settings, and one whose table has no data yet.

Rules use the same names, short IDs, UUIDs and r-* aliases as
'table-rule move'.

--wait follows the run to its verdict, printing progress to stderr. It exits
0 when the rule's validation passes, 1 when it does not (failed, stale,
stopped, inconclusive, or the request ended without a run), and 124 when
--wait-timeout runs out, which stops only the wait.

Examples:
  qctl table-rule validate vin_check --table orders
  qctl table-rule validate vin_check --table orders --wait
  qctl table-rule validate r-3 -o json

-o json|yaml prints the rule as the server answers it, or under --wait as
last read, -o name its table-rule/<id>; prose goes to stderr.`,
		Annotations: cmdutil.WithFormats(catalog.For("table-rule"), "table", "json", "yaml", "name"),
		Args:        cobra.ExactArgs(1), RunE: runValidate,
	}
	cmdutil.AddTableFlags(cmd, "Table (dataset)")
	cmdutil.AddWaitFlags(cmd, "the validation dry run's verdict")
	return cmd
}

func runValidate(cmd *cobra.Command, args []string) error {
	input := args[0]
	if err := validateRuleSelector(cmd, input); err != nil {
		return err
	}
	timeout, wait, err := cmdutil.WaitFlags(cmd)
	if err != nil {
		return err
	}
	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}
	found, err := resolveRuleOnTable(ctx, cmd, input)
	if err != nil {
		return err
	}
	token, ruleID := ctx.Credential.AccessToken, found.rule.ID.String()
	var prior *dataset_rules.DatasetRuleDetail
	if wait {
		if prior, err = found.client.GetDatasetRuleDetail(token, ruleID); err != nil {
			return err
		}
	}
	rule, err := found.client.ValidateDatasetRule(token, found.tableID, ruleID)
	if err != nil {
		return err
	}
	w := cmdutil.NewResultWriter(cmd)
	writeValidateResult(w.Human, rule, found.tableID, !wait)
	if !wait {
		return w.Write(rule, "table-rule/"+rule.ID.String())
	}

	latest, waitErr := waitForRequestedValidation(cmd, ctx, w.Human, found.client, rule, prior,
		rulewait.New(cmd, ctx, timeout))
	if err := w.Write(latest, "table-rule/"+latest.ID.String()); err != nil {
		return err
	}
	return waitErr
}

// waitForRequestedValidation follows the validation that the validate answer
// rule reports, prior being the rule as read before the request, and returns
// the rule as last read with the wait's error: the timeout, a poll's
// permanent failure, the *qerrors.Interrupted of a signal, or
// dataset_rules.ValidationVerdict for an outcome that did not pass. Progress
// goes to stderr and how the wait ended to out.
func waitForRequestedValidation(cmd *cobra.Command, ctx *cmdutil.CommandContext, out io.Writer,
	client *dataset_rules.Client, rule, prior *dataset_rules.DatasetRuleDetail, waiter *rulewait.Waiter,
) (*dataset_rules.DatasetRuleDetail, error) {
	req := dataset_rules.ValidationRequest{
		PriorRunID: prior.ValidationDryRunJobID,
		Queued:     rule.ValidationState != nil && *rule.ValidationState == api.ValidationEvidenceKindQueued,
	}
	token := ctx.Credential.AccessToken
	snapshot, outcome, err := waiter.Await(cmd.ErrOrStderr(), client, token, rule,
		func(s *dataset_rules.ValidationSnapshot) dataset_rules.ValidationOutcome {
			return dataset_rules.ClassifyRequestedValidation(s, req)
		})
	if err != nil {
		return rule, err
	}
	dataset_rules.WriteValidationOutcome(out, snapshot, outcome)
	if outcome == dataset_rules.ValidationPassedPendingMigration {
		fmt.Fprintf(out, "Next: qctl get alerts --table-id %d --issue-type needs_review_migration\n", snapshot.Rule.DatasetID)
	}
	return snapshot.Rule, dataset_rules.ValidationVerdict(snapshot, outcome, waiter.Reason(token, snapshot, outcome))
}

// writeValidateResult prints what the validate answer says about rule on
// table tableID and, when next is set, the command that follows its
// validation.
func writeValidateResult(out io.Writer, rule *dataset_rules.DatasetRuleDetail, tableID int, next bool) {
	var validation api.ValidationEvidenceKind
	if rule.ValidationState != nil {
		validation = *rule.ValidationState
	}
	head := "Validation requested"
	switch validation {
	case api.ValidationEvidenceKindQueued:
		head = "Validation queued"
	case api.ValidationEvidenceKindInFlight:
		head = "Validation already running"
	}
	label := fmt.Sprintf("%s (%s)", terminal.Sanitize(rule.InstanceName), rule.ID)
	state := terminal.Sanitize(string(rule.State))
	if validation != "" {
		state += " (validation: " + terminal.Sanitize(string(validation)) + ")"
	}
	fmt.Fprintf(out, "%s: table rule %s is %s\n", head, label, state)
	switch rule.State {
	case api.DatasetRuleStateEnabled, api.DatasetRuleStateDisabled:
		fmt.Fprintf(out, "The rule stays %s whatever the run's verdict.\n", rule.State)
	}
	if next {
		fmt.Fprintf(out, "Next: qctl get table-rule %s --table-id %d --columns instance_name,state,validation_state\n", rule.ID, tableID)
	}
}
