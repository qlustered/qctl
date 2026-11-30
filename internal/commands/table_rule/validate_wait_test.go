package table_rule //nolint:revive // Matches the command directory.

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/qlustered/qctl/internal/dataset_rules"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

// ruleDetail is validatedRule with validation dry run jobID (omitted when 0).
func ruleDetail(state, validation string, jobID int) map[string]any {
	d := validatedRule(state, validation)
	if jobID != 0 {
		d["validation_dry_run_job_id"] = jobID
	}
	return d
}

// validateWaitEnv is a table whose rule detail reads answer with reads in
// turn, repeating the last; the first is the read made before the request.
type validateWaitEnv struct {
	*env
	reads    int
	jobReads []string
	posts    int
}

func serveValidateWait(t *testing.T, answer map[string]any, reads ...map[string]any) *validateWaitEnv {
	t.Helper()
	now := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	dataset_rules.SetWaitClock(func() time.Time { return now }, func(d time.Duration) { now = now.Add(d) })
	t.Cleanup(dataset_rules.ResetWaitClock)

	e := &validateWaitEnv{env: newEnv(t, 42)}
	e.mock.RegisterHandler("POST", validatePath(), func(w http.ResponseWriter, _ *http.Request) {
		e.posts++
		testutil.RespondJSON(w, http.StatusOK, answer)
	})
	e.mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/dataset-rules/"+ruleID("email_check").String(), func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, reads[min(e.reads, len(reads)-1)])
		e.reads++
	})
	for _, id := range []int{70, 77} {
		e.mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/dry-runs/"+strconv.Itoa(id), func(w http.ResponseWriter, _ *http.Request) {
			e.jobReads = append(e.jobReads, strconv.Itoa(id))
			testutil.RespondJSON(w, http.StatusOK, map[string]any{
				"id": id, "dataset_id": 42, "data_source_model_id": 3, "state": "finished",
				"rule_run_specs": []any{}, "sampling": map[string]any{},
				"error_message": "run " + strconv.Itoa(id) + " found 3 nulls",
			})
		})
	}
	e.mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/notifications", func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, map[string]any{"results": []any{map[string]any{
			"id": "0b8c3f9e-1d2a-4e5f-9a6b-7c8d9e0f1a2b", "type": "validation_failed", "dataset_rule_id": ruleID("email_check"),
			"msg":        "Validation of rule \"email_check\" could not start: this table has no active data source.",
			"created_at": "2026-10-01T10:00:00Z", "is_dismissed": false, "is_read": false,
		}}})
	})
	return e
}

func TestValidateWaitFollowsAnEnabledRuleToItsVerdict(t *testing.T) {
	e := serveValidateWait(t, ruleDetail("enabled", "queued", 0),
		ruleDetail("enabled", "failed", 70),
		ruleDetail("enabled", "in_flight", 77),
		ruleDetail("enabled", "passed", 77))
	out, stderr, err := runValidateCmd(t, "email_check", "--table-id", "42", "--wait")
	if err != nil {
		t.Fatalf("validate --wait: %v\nstdout:\n%s\nstderr:\n%s", err, out, stderr)
	}
	id := ruleID("email_check").String()
	want := "Validation passed: email_check (" + id + ") is enabled (validation: passed, dry run 77)\n"
	if !strings.HasSuffix(out, want) {
		t.Errorf("stdout =\n%s\nwant suffix\n%s", out, want)
	}
	if strings.Contains(out, "Next: qctl get table-rule") {
		t.Errorf("stdout names the no-wait follow-up under --wait:\n%s", out)
	}
	if !strings.Contains(stderr, "table rule email_check: enabled (validation: in_flight, dry run 77)") {
		t.Errorf("stderr lacks the in-flight progress line:\n%s", stderr)
	}
	if e.posts != 1 || e.reads != 3 || len(e.jobReads) != 0 {
		t.Errorf("posts = %d, rule reads = %d, job reads = %v; want 1, 3 (one before the request), none", e.posts, e.reads, e.jobReads)
	}
}

func TestValidateWaitFailedRunOfAnEnabledRuleExitsOne(t *testing.T) {
	e := serveValidateWait(t, ruleDetail("disabled", "queued", 0),
		ruleDetail("disabled", "none", 0),
		ruleDetail("disabled", "failed", 77))
	out, _, err := runValidateCmd(t, "email_check", "--table-id", "42", "--wait")
	if !errors.Is(err, dataset_rules.ErrValidationFailed) {
		t.Fatalf("err = %v, want ErrValidationFailed", err)
	}
	if code := qerrors.GetExitCode(err); code != qerrors.ExitGenericError {
		t.Errorf("exit = %d, want 1", code)
	}
	for _, want := range []string{"run 77 found 3 nulls", "Next: qctl describe dry-run-job 77"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
	if !strings.Contains(out, "Validation failed: email_check") {
		t.Errorf("stdout =\n%s", out)
	}
	if len(e.jobReads) != 1 || e.jobReads[0] != "77" {
		t.Errorf("job reads = %v, want one read of 77", e.jobReads)
	}
}

func TestValidateWaitRequestEndingWithoutARunIsNotTheOldVerdict(t *testing.T) {
	e := serveValidateWait(t, ruleDetail("enabled", "queued", 0),
		ruleDetail("enabled", "failed", 70),
		ruleDetail("enabled", "queued", 0),
		ruleDetail("enabled", "failed", 70))
	out, _, err := runValidateCmd(t, "email_check", "--table-id", "42", "--wait")
	if !errors.Is(err, dataset_rules.ErrValidationNotStarted) {
		t.Fatalf("err = %v, want ErrValidationNotStarted", err)
	}
	if code := qerrors.GetExitCode(err); code != qerrors.ExitGenericError {
		t.Errorf("exit = %d, want 1", code)
	}
	if !strings.Contains(err.Error(), "reason: Validation of rule \"email_check\" could not start: this table has no active data source.") {
		t.Errorf("error lacks the notification's reason:\n%v", err)
	}
	if strings.Contains(err.Error(), "run 70 found 3 nulls") {
		t.Errorf("error reports the run from before the request as this request's:\n%v", err)
	}
	if !strings.Contains(out, "Validation not started: email_check") {
		t.Errorf("stdout =\n%s", out)
	}
	if e.posts != 1 {
		t.Errorf("posts = %d, want 1", e.posts)
	}
}

func TestValidateWaitTimeoutExits124(t *testing.T) {
	serveValidateWait(t, ruleDetail("enabled", "in_flight", 77), ruleDetail("enabled", "in_flight", 77))
	out, _, err := runValidateCmd(t, "email_check", "--table-id", "42", "--wait", "--wait-timeout", "5")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitTimeout {
		t.Fatalf("exit = %d, want 124 (%v)", code, err)
	}
	if !errors.Is(err, dataset_rules.ErrValidationWaitTimeout) || !strings.Contains(err.Error(), "Next: qctl describe dry-run-job 77") {
		t.Errorf("err = %v", err)
	}
	if strings.Contains(out, "Validation passed") || strings.Contains(out, "Validation failed") {
		t.Errorf("stdout names an outcome after a timeout:\n%s", out)
	}
}

func TestValidateWaitMachineOutputIsTheLastReadRule(t *testing.T) {
	serveValidateWait(t, ruleDetail("enabled", "queued", 0),
		ruleDetail("enabled", "none", 0),
		ruleDetail("enabled", "passed", 77))
	out, stderr, err := runValidateCmd(t, "email_check", "--table-id", "42", "--wait", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("stdout: %s: %v", out, err)
	}
	if doc["validation_state"] != "passed" {
		t.Errorf("stdout = %v, want the rule as last read", doc)
	}
	if !strings.Contains(stderr, "Validation passed: email_check") {
		t.Errorf("stderr =\n%s", stderr)
	}
}

func TestValidateWaitTimeoutIsValidatedBeforeAnyRequest(t *testing.T) {
	for name, args := range map[string][]string{
		"without --wait": {"--wait-timeout", "5"},
		"zero":           {"--wait", "--wait-timeout", "0"},
		"negative":       {"--wait", "--wait-timeout", "-1"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, 42)
			_, _, err := runValidateCmd(t, append([]string{"email_check", "--table-id", "42"}, args...)...)
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Fatalf("exit = %d, want 2 (%v)", code, err)
			}
			if e.listHit != 0 {
				t.Errorf("rule list read %d times before the usage error", e.listHit)
			}
		})
	}
}
