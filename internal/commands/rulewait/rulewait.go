// Package rulewait is --wait for a table rule's validation. apply -f and
// table-rule validate share it.
package rulewait

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/dataset_rules"
	"github.com/qlustered/qctl/internal/datasets"
	"github.com/qlustered/qctl/internal/dry_runs"
	"github.com/qlustered/qctl/internal/notifications"
	"github.com/spf13/cobra"
)

// Waiter is one command's --wait: its timeout, and the clients a wait reads
// beyond the rule itself.
type Waiter struct {
	// Cmd is the command a wait's cmdutil.StartWait runs under.
	Cmd           *cobra.Command
	Timeout       time.Duration
	DryRuns       *dry_runs.Client
	Notifications *notifications.Client
	Datasets      *datasets.Client
}

// New is a Waiter for cmd with ctx's clients.
func New(cmd *cobra.Command, ctx *cmdutil.CommandContext, timeout time.Duration) *Waiter {
	return &Waiter{
		Cmd:           cmd,
		Timeout:       timeout,
		DryRuns:       dry_runs.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity),
		Notifications: notifications.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity),
		Datasets:      datasets.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity),
	}
}

// Await is dataset_rules.WaitForValidation for rule, classified by classify
// (ClassifyValidation when nil), writing progress to errOut, inside a
// cmdutil.StartWait on w.Cmd whose banner names
// dataset_rules.ValidationCheckCommand, and returns what Waiter.Ended makes
// of the wait's error.
func (w *Waiter) Await(errOut io.Writer, client *dataset_rules.Client, token string,
	rule *dataset_rules.DatasetRuleDetail, classify func(*dataset_rules.ValidationSnapshot) dataset_rules.ValidationOutcome,
) (*dataset_rules.ValidationSnapshot, dataset_rules.ValidationOutcome, error) {
	ctx, waiter := cmdutil.StartWait(w.Cmd, cmdutil.WaitSpec{
		Kind:      cmdutil.WaitUntilDone,
		Budget:    w.Timeout,
		SelfTimed: true,
		Doing:     fmt.Sprintf("waiting for table rule %s to finish validation", rule.InstanceName),
		Next:      dataset_rules.ValidationCheckCommand(rule),
		NextVerb:  "check with",
	})
	defer waiter.Stop()
	ruleID := rule.ID.String()
	snapshot, outcome, err := dataset_rules.WaitForValidation(ctx, rule,
		func(ctx context.Context) (*dataset_rules.DatasetRuleDetail, error) {
			return client.GetDatasetRuleDetailContext(ctx, token, ruleID)
		},
		func(ctx context.Context, jobID int) (*api.DryRunJobFullSchema, error) {
			return w.DryRuns.GetDryRunJobContext(ctx, token, jobID)
		},
		dataset_rules.ValidationWaitOptions{
			Timeout:  w.Timeout,
			Progress: func(s *dataset_rules.ValidationSnapshot) { dataset_rules.WriteValidationProgress(errOut, s) },
			LockedPeriod: func(ctx context.Context, datasetID int) (*datasets.LockedPeriod, error) {
				table, err := w.Datasets.GetDatasetContext(ctx, token, datasetID)
				if err != nil {
					return nil, err
				}
				return datasets.LockedPeriodOf(table), nil
			},
			Classify: classify,
		})
	return snapshot, outcome, waiter.Ended(err)
}

// Reason gathers what ValidationVerdict reports for an outcome that did not
// pass: the caller's validation_failed notification for the rule, for a
// failed rule, one with no validation queued or started, or one held by a
// locked period; and, except for ValidationNotStarted, the rule's validation
// dry run -- the snapshot's, or for a failed rule, read by id. A read that
// fails leaves its part out.
func (w *Waiter) Reason(token string, s *dataset_rules.ValidationSnapshot, outcome dataset_rules.ValidationOutcome) dataset_rules.ValidationReason {
	if outcome.Passed() {
		return dataset_rules.ValidationReason{}
	}
	reason := dataset_rules.ValidationReason{Job: s.Job}
	switch outcome {
	case dataset_rules.ValidationFailed, dataset_rules.ValidationNotQueued,
		dataset_rules.ValidationNotStarted, dataset_rules.ValidationHeldLocked:
		reason.Notification = validationFailedNotification(token, s.Rule, w.Notifications)
	}
	if outcome == dataset_rules.ValidationNotStarted {
		reason.Job = nil
	}
	if reason.Job == nil && outcome == dataset_rules.ValidationFailed && s.Rule.ValidationDryRunJobID != nil {
		if job, err := w.DryRuns.GetDryRunJob(token, *s.Rule.ValidationDryRunJobID); err == nil {
			reason.Job = job
		}
	}
	return reason
}

// notificationLimit is the notification listing's maximum page size.
const notificationLimit = 100

// validationFailedNotification is the msg of the caller's validation_failed
// notification for rule, dismissed ones included, or "" when the first page
// holds none.
func validationFailedNotification(token string, rule *dataset_rules.DatasetRuleDetail, client *notifications.Client) string {
	list, err := client.List(token, notifications.ListOptions{
		Types:            []notifications.Type{api.NotificationTypeValidationFailed},
		IncludeDismissed: true,
		Limit:            notificationLimit,
	})
	if err != nil {
		return ""
	}
	for _, n := range list.Results {
		if n.DatasetRuleID != nil && *n.DatasetRuleID == rule.ID && n.Msg != nil {
			return *n.Msg
		}
	}
	return ""
}
