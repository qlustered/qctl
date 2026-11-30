package dataset_rules //nolint:revive // Public package name matches the established resource domain.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/qlustered/qctl/internal/api"
)

func TestClassifyRequestedValidation(t *testing.T) {
	enabled, disabled := api.DatasetRuleStateEnabled, api.DatasetRuleStateDisabled
	pending := api.DatasetRuleStatePendingValidation
	failed := api.ValidationEvidenceKindFailed
	prior := 70
	queued := ValidationRequest{PriorRunID: &prior, Queued: true}
	running := ValidationRequest{PriorRunID: &prior}
	cases := []struct {
		name string
		rule *DatasetRuleDetail
		job  string
		req  ValidationRequest
		want ValidationOutcome
	}{
		{"queued", waitRule(enabled, api.ValidationEvidenceKindQueued, 0), "", queued, ValidationRunning},
		{"in flight", waitRule(disabled, api.ValidationEvidenceKindInFlight, 77), "", queued, ValidationRunning},
		{"in flight on the prior run", waitRule(enabled, api.ValidationEvidenceKindInFlight, 70), "", queued, ValidationRunning},
		{"passed", waitRule(enabled, api.ValidationEvidenceKindPassed, 77), "", queued, ValidationPassed},
		{"passed while disabled", waitRule(disabled, api.ValidationEvidenceKindPassed, 77), "", queued, ValidationPassed},
		{"stale", waitRule(enabled, api.ValidationEvidenceKindStale, 77), "", queued, ValidationStale},
		{"none", waitRule(enabled, api.ValidationEvidenceKindNone, 0), "", queued, ValidationNotQueued},
		{"failed, run finished", waitRule(enabled, failed, 77), "finished", queued, ValidationFailed},
		{"failed, run not read", waitRule(enabled, failed, 77), "", queued, ValidationFailed},
		{"failed, run killed", waitRule(disabled, failed, 77), "killed", queued, ValidationStopped},
		{"failed, run stopped", waitRule(enabled, failed, 77), "stopped", queued, ValidationStopped},
		{"failed, file missing", waitRule(enabled, failed, 77), "file_missing", queued, ValidationStopped},
		{"failed, run error", waitRule(enabled, failed, 77), "error", queued, ValidationRunning},
		{"failed, run blocked", waitRule(enabled, failed, 77), "blocked", queued, ValidationRunning},
		{"failed, version_id_mismatch", waitRule(enabled, failed, 77), "version_id_mismatch", queued, ValidationRunning},
		{"not needed", waitRule(enabled, api.ValidationEvidenceKindNotNeeded, 0), "", queued, ValidationUnexpected},
		{"back on the prior run", waitRule(enabled, failed, 70), "finished", queued, ValidationNotStarted},
		{"back on the prior run, pending", waitRule(pending, failed, 70), "finished", queued, ValidationNotStarted},
		{"back to no run", waitRule(disabled, api.ValidationEvidenceKindNone, 0), "", ValidationRequest{Queued: true}, ValidationNotStarted},
		{"prior run after an in-flight answer", waitRule(enabled, failed, 70), "finished", running, ValidationFailed},
		{"pending goes to ClassifyValidation", waitRule(pending, failed, 77), "finished", queued, ValidationRunning},
		{"pending, passed", waitRule(pending, api.ValidationEvidenceKindPassed, 77), "", queued, ValidationRunning},
		{"validation_failed", waitRule(api.DatasetRuleStateValidationFailed, failed, 70), "", queued, ValidationFailed},
		{"deleted", waitRule(api.DatasetRuleStateDeleted, failed, 77), "", queued, ValidationUnexpected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &ValidationSnapshot{Rule: tc.rule}
			if tc.job != "" {
				s.Job = jobInState(t, tc.job)
			}
			if got := ClassifyRequestedValidation(s, tc.req); got != tc.want {
				t.Errorf("ClassifyRequestedValidation = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestClassifyRequestedValidationWrittenSummaryIsInconclusive(t *testing.T) {
	for _, state := range []string{"error", "blocked"} {
		s := &ValidationSnapshot{
			Rule: waitRule(api.DatasetRuleStateEnabled, api.ValidationEvidenceKindFailed, 77),
			Job: waitJob(t, `{"id": 77, "dataset_id": 8, "data_source_model_id": 3, "state": "`+state+`",
				"rule_run_specs": [], "sampling": {}, "summary": "ran out of memory"}`),
		}
		if got := ClassifyRequestedValidation(s, ValidationRequest{Queued: true}); got != ValidationInconclusive {
			t.Errorf("%s: ClassifyRequestedValidation = %d, want inconclusive", state, got)
		}
	}
}

func TestWaitForValidationUsesClassifyAndReadsAnEnabledRulesFailedRun(t *testing.T) {
	stubWaitClock(t)
	enabled := api.DatasetRuleStateEnabled
	getRule, polls := pollRules(
		waitRule(enabled, api.ValidationEvidenceKindInFlight, 77),
		waitRule(enabled, api.ValidationEvidenceKindFailed, 77),
	)
	var jobReads []int
	getJob := func(_ context.Context, id int) (*api.DryRunJobFullSchema, error) {
		jobReads = append(jobReads, id)
		return jobInState(t, "finished"), nil
	}
	req := ValidationRequest{Queued: true}
	_, outcome, err := WaitForValidation(context.Background(), waitRule(enabled, api.ValidationEvidenceKindQueued, 0), getRule, getJob,
		ValidationWaitOptions{
			Timeout:  time.Minute,
			Classify: func(s *ValidationSnapshot) ValidationOutcome { return ClassifyRequestedValidation(s, req) },
		})
	if err != nil {
		t.Fatalf("WaitForValidation: %v", err)
	}
	if outcome != ValidationFailed {
		t.Errorf("outcome = %d, want failed (ClassifyValidation would have said passed on the first poll)", outcome)
	}
	if *polls != 2 || len(jobReads) != 1 || jobReads[0] != 77 {
		t.Errorf("polls = %d, job reads = %v; want 2 polls and one read of 77", *polls, jobReads)
	}
}

func TestValidationVerdictRequestedOutcomes(t *testing.T) {
	enabled := api.DatasetRuleStateEnabled
	cases := []struct {
		name     string
		rule     *DatasetRuleDetail
		job      string
		outcome  ValidationOutcome
		sentinel error
		want     []string
	}{
		{
			name: "stale", rule: waitRule(enabled, api.ValidationEvidenceKindStale, 77),
			outcome: ValidationStale, sentinel: ErrValidationStale,
			want: []string{
				"is enabled (validation: stale, dry run 77); the run passed for a revision, column mapping or produced fields the rule no longer has",
				"Next: qctl table-rule validate " + waitRuleID + " --table-id 8",
			},
		},
		{
			name: "not started", rule: waitRule(enabled, api.ValidationEvidenceKindFailed, 70),
			outcome: ValidationNotStarted, sentinel: ErrValidationNotStarted,
			want: []string{
				"is enabled (validation: failed, dry run 70); the backend ended the request without a run, so this is the validation from before it",
				"Next: qctl table-rule validate " + waitRuleID + " --table-id 8",
			},
		},
		{
			name: "stopped on an enabled rule", rule: waitRule(enabled, api.ValidationEvidenceKindFailed, 77), job: "killed",
			outcome: ValidationStopped, sentinel: ErrValidationStopped,
			want: []string{"is enabled (validation: failed, dry run 77 killed); only the wait ended: the backend re-runs a validation automatically only for a pending_validation rule"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &ValidationSnapshot{Rule: tc.rule}
			if tc.job != "" {
				s.Job = jobInState(t, tc.job)
			}
			err := ValidationVerdict(s, tc.outcome, ValidationReason{})
			if !errors.Is(err, tc.sentinel) {
				t.Fatalf("err = %v, want it to wrap %v", err, tc.sentinel)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error lacks %q:\n%s", want, err.Error())
				}
			}
		})
	}
}
