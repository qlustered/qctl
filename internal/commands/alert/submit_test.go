package alert

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

// oneFlaggedRow is a submit response that flagged row 1042 into alert 8817.
func oneFlaggedRow() api.UserSubmittedIssueCreateResponseSchema {
	return api.UserSubmittedIssueCreateResponseSchema{
		IssueItemIds: []int{8817},
		Results: []api.UserSubmittedIssueResultSchema{
			{RowID: 1042, Status: api.UserSubmittedIssueResultSchemaStatusCreated, FieldNames: []string{"amount"}, IssueItemID: intPtr(8817)},
		},
	}
}

// Omitted, --severity is blocker, and the body says so rather than leaving it
// to the server's default.
func TestAlertSubmitSendsSeverity(t *testing.T) {
	for _, tc := range []struct {
		args     []string
		want     string
		headline string
	}{
		{[]string{"--yes"}, "blocker", "alert/8817 flagged row 1042"},
		{[]string{"--severity", "blocker", "-y"}, "blocker", "alert/8817 flagged row 1042"},
		{[]string{"--severity", "warning"}, "warning", "alert/8817 (warning) flagged row 1042"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			mock := newAlertTestEnv(t)
			registerTableResolveForAlerts(mock)
			var got map[string]interface{}
			registerAlertSubmit(mock, &got, oneFlaggedRow())

			stdout, stderr, err := runAlertCommandSplit(t, append([]string{"alert", "submit",
				"--table", "orders", "--row", "1042", "--field", "amount", "--comment", "looks off"}, tc.args...)...)
			if err != nil {
				t.Fatalf("alert submit: %v (stderr: %s)", err, stderr)
			}
			if got["severity"] != tc.want {
				t.Errorf("wire severity = %v, want %s", got["severity"], tc.want)
			}
			if !strings.Contains(stdout, tc.headline) {
				t.Errorf("stdout = %q, want %q", stdout, tc.headline)
			}
		})
	}
}

// -o name prints the resource name, which is alert/<id> for either severity.
func TestAlertSubmitWarningNameIsAnAlert(t *testing.T) {
	mock := newAlertTestEnv(t)
	registerTableResolveForAlerts(mock)
	var got map[string]interface{}
	registerAlertSubmit(mock, &got, oneFlaggedRow())

	stdout, stderr, err := runAlertCommandSplit(t, "alert", "submit", "--severity", "warning",
		"--table", "orders", "--row", "1042", "--field", "amount", "--comment", "looks off", "-o", "name")
	if err != nil {
		t.Fatalf("alert submit: %v (stderr: %s)", err, stderr)
	}
	if stdout != "alert/8817\n" {
		t.Errorf("stdout = %q, want alert/8817", stdout)
	}
}

// An unknown severity is bad usage, decided before the table lookup.
func TestAlertSubmitRejectsAnUnknownSeverity(t *testing.T) {
	for _, value := range []string{"critical", "Blocker", ""} {
		t.Run(value, func(t *testing.T) {
			mock := newAlertTestEnv(t)
			lookups := registerTableResolveForAlerts(mock)
			submitted := false
			mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/datasets/42/alerts/submit",
				func(w http.ResponseWriter, _ *http.Request) {
					submitted = true
					testutil.RespondJSON(w, http.StatusOK, oneFlaggedRow())
				})

			_, _, err := runAlertCommandSplit(t, "alert", "submit", "--severity", value,
				"--table", "orders", "--row", "1042", "--field", "amount", "--comment", "x", "--yes")
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Errorf("exit code = %d, want %d (err: %v)", code, qerrors.ExitBadUsage, err)
			}
			if *lookups != 0 || submitted {
				t.Errorf("a bad --severity must cost no request (lookups %d, submitted %v)", *lookups, submitted)
			}
		})
	}
}

func TestAlertSubmitSeverityCompletion(t *testing.T) {
	cmd := newSubmitCommand()
	complete, ok := cmd.GetFlagCompletionFunc("severity")
	if !ok {
		t.Fatal("--severity has no completion function registered")
	}
	if got, _ := complete(cmd, nil, ""); !reflect.DeepEqual(got, []string{"blocker", "warning"}) {
		t.Errorf("completion = %v, want [blocker warning]", got)
	}
	if got, _ := complete(cmd, nil, "b"); !reflect.DeepEqual(got, []string{"blocker"}) {
		t.Errorf("completion for b = %v, want [blocker]", got)
	}
}
