package table_rule //nolint:revive // Matches the command directory.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

// validatePath is the validate route of email_check on table 42.
func validatePath() string {
	return "/api/orgs/" + testOrgID + "/datasets/42/dataset-rules/" + ruleID("email_check").String() + "/validate"
}

// validatedRule is the rule detail the validate route answers with.
func validatedRule(state, validation string) map[string]any {
	return map[string]any{
		"id": ruleID("email_check"), "instance_name": "email_check", "dataset_id": 42,
		"state": state, "validation_state": validation, "position": 1, "severity": "as_declared",
	}
}

func runValidateCmd(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cmd := setupTestCommand()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(append([]string{"table-rule", "validate"}, args...))
	err = cmd.Execute()
	return out.String(), errOut.String(), err
}

func TestValidateQueuesTheRunAndNamesTheNextCommand(t *testing.T) {
	for _, tc := range []struct {
		state, validation, head string
		keeps                   bool
	}{
		{"enabled", "queued", "Validation queued", true},
		{"disabled", "queued", "Validation queued", true},
		{"pending_validation", "queued", "Validation queued", false},
		{"enabled", "in_flight", "Validation already running", true},
	} {
		t.Run(tc.state+"/"+tc.validation, func(t *testing.T) {
			e := newEnv(t, 42)
			posts := 0
			e.mock.RegisterHandler("POST", validatePath(), func(w http.ResponseWriter, _ *http.Request) {
				posts++
				testutil.RespondJSON(w, http.StatusOK, validatedRule(tc.state, tc.validation))
			})
			out, _, err := runValidateCmd(t, "email_check", "--table", "orders")
			if err != nil {
				t.Fatalf("validate: %v\n%s", err, out)
			}
			if posts != 1 {
				t.Fatalf("POSTs = %d", posts)
			}
			id := ruleID("email_check").String()
			head := fmt.Sprintf("%s: table rule email_check (%s) is %s (validation: %s)\n", tc.head, id, tc.state, tc.validation)
			if !strings.HasPrefix(out, head) {
				t.Errorf("output =\n%s\nwant prefix\n%s", out, head)
			}
			keeps := "The rule stays " + tc.state + " whatever the run's verdict."
			if strings.Contains(out, keeps) != tc.keeps {
				t.Errorf("output =\n%s\nkeeps-state line present = %t, want %t", out, !tc.keeps, tc.keeps)
			}
			next := "Next: qctl get table-rule " + id + " --table-id 42 --columns instance_name,state,validation_state\n"
			if !strings.HasSuffix(out, next) {
				t.Errorf("output =\n%s\nwant suffix\n%s", out, next)
			}
		})
	}
}

func TestValidateMachineOutputKeepsProseOnStderr(t *testing.T) {
	for _, format := range []string{"json", "yaml", "name"} {
		t.Run(format, func(t *testing.T) {
			e := newEnv(t, 42)
			e.mock.RegisterHandler("POST", validatePath(), func(w http.ResponseWriter, _ *http.Request) {
				testutil.RespondJSON(w, http.StatusOK, validatedRule("enabled", "queued"))
			})
			out, stderr, err := runValidateCmd(t, "email_check", "--table-id", "42", "-o", format)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(stderr, "Validation queued") {
				t.Errorf("stderr = %q", stderr)
			}
			id := ruleID("email_check").String()
			switch format {
			case "json":
				var doc map[string]any
				if err := json.Unmarshal([]byte(out), &doc); err != nil {
					t.Fatalf("stdout: %s: %v", out, err)
				}
				if doc["validation_state"] != "queued" || doc["id"] != id {
					t.Errorf("stdout = %v", doc)
				}
			case "yaml":
				if !strings.Contains(out, "validation_state: queued") {
					t.Errorf("stdout = %s", out)
				}
			case "name":
				if out != "table-rule/"+id+"\n" {
					t.Errorf("stdout = %q", out)
				}
			}
		})
	}
}

func TestValidateRefusalKeepsTheServerMessageAndExitCode(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   int
	}{
		{http.StatusConflict, qerrors.ExitBadUsage},
		{http.StatusForbidden, qerrors.ExitUnauthorized},
		{http.StatusNotFound, qerrors.ExitNotFound},
	} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			e := newEnv(t, 42)
			e.mock.RegisterHandler("POST", validatePath(), func(w http.ResponseWriter, _ *http.Request) {
				testutil.RespondJSON(w, tc.status, map[string]any{"detail": map[string]any{
					"msg": "This rule already passed validation with its current settings.",
				}})
			})
			_, _, err := runValidateCmd(t, "email_check", "--table-id", "42")
			if code := qerrors.GetExitCode(err); code != tc.want {
				t.Fatalf("exit = %d, want %d (%v)", code, tc.want, err)
			}
			if tc.status == http.StatusConflict && !strings.Contains(err.Error(), "already passed validation") {
				t.Errorf("error = %v", err)
			}
		})
	}
}

func TestValidateNeedsATableForARuleName(t *testing.T) {
	newEnv(t, 42)
	// An unregistered POST would fail the run differently; exit 2 before any
	// request proves the selector check ran first.
	_, _, err := runValidateCmd(t, "email_check")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Fatalf("exit = %d, want 2 (%v)", code, err)
	}
	if !strings.Contains(err.Error(), "r-* alias") {
		t.Errorf("error = %v", err)
	}
}
