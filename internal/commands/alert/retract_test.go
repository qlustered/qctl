package alert

import (
	"net/http"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

// Retract sends the severity of the alert it read, with no flag to set it.
func TestAlertRetractSendsTheFetchedSeverity(t *testing.T) {
	for _, severity := range []api.IssueSeverity{api.IssueSeverityBlocker, api.IssueSeverityWarning} {
		t.Run(string(severity), func(t *testing.T) {
			mock := newAlertTestEnv(t)
			a := userSubmittedAlert()
			a.Severity = severity
			registerGetAlert8817(mock, a)
			var got map[string]interface{}
			registerAlertRetract(mock, &got, api.UserSubmittedIssueRetractResponseSchema{
				Results: []api.UserSubmittedIssueRetractResultSchema{{RowID: 1042, Status: api.UserSubmittedIssueRetractResultSchemaStatusRetracted}},
			})

			stdout, stderr, err := runAlertCommandSplit(t, "alert", "retract", "8817", "--row", "1042", "--yes")
			if err != nil {
				t.Fatalf("alert retract: %v (stderr: %s)", err, stderr)
			}
			if got["severity"] != string(severity) {
				t.Errorf("wire severity = %v, want %s", got["severity"], severity)
			}
			assertRetractBody(t, got, 1042)
			if !strings.Contains(stdout, "alert/8817 retracted from row 1042") {
				t.Errorf("stdout = %q", stdout)
			}
		})
	}
}

// A rule-raised warning is refused like a rule-raised blocker: bad usage,
// before the DELETE.
func TestAlertRetractRefusesARuleRaisedWarning(t *testing.T) {
	mock := newAlertTestEnv(t)
	a := userSubmittedAlert()
	a.Severity = api.IssueSeverityWarning
	a.IssueType = api.AlertTypeRuleValidation
	registerGetAlert8817(mock, a)
	deletes := 0
	mock.RegisterHandler("DELETE", "/api/orgs/"+testOrgID+"/datasets/42/alerts/submitted",
		func(w http.ResponseWriter, _ *http.Request) {
			deletes++
			testutil.RespondJSON(w, http.StatusOK, api.UserSubmittedIssueRetractResponseSchema{})
		})

	_, _, err := runAlertCommandSplit(t, "alert", "retract", "8817", "--row", "1042", "--yes")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Errorf("exit code = %d, want %d (err: %v)", code, qerrors.ExitBadUsage, err)
	}
	if deletes != 0 {
		t.Error("a rule-raised warning must be refused before the DELETE")
	}
}
