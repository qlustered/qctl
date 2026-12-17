package change_proposal_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
)

// droppedColumnAlert is open dropped_column_data alert 9 offering actions.
func droppedColumnAlert(actions ...api.AlertAction) alerts.AlertFull {
	a := issueAlert(actions...)
	a.IssueType = api.AlertTypeDroppedColumnData
	return a
}

// atlas's catalog makes keep_ignoring_column proposable, so it is proposed
// as its resolve body.
func TestAlertProposeKeepIgnoringColumn(t *testing.T) {
	mock := newEnv(t)
	serveJSON(mock, "GET", alertURL, http.StatusOK,
		droppedColumnAlert(api.AlertActionStopIgnoringColumn, api.AlertActionKeepIgnoringColumn))
	got := captureJSON(mock, "POST", proposalsURL, http.StatusCreated, proposal(api.ChangeProposalStatePendingReview, 1))

	if _, _, err := run(t, "alert", "propose", "9", "--action", "keep_ignoring_column"); err != nil {
		t.Fatalf("propose: %v", err)
	}
	payload, _ := (*got)["payload"].(map[string]interface{})
	if payload["action"] != "keep_ignoring_column" || (*got)["operation"] != "alert_resolve" {
		t.Errorf("create body = %v", *got)
	}
}

// atlas's catalog makes stop_ignoring_column direct_only, which
// _proposer_denial refuses with a 422; qctl refuses it before sending, on
// --action and -f alike, and an alert not offering it is refused as such.
func TestAlertProposeRefusesStopIgnoringColumn(t *testing.T) {
	manifest := "apiVersion: qluster.ai/v1\nkind: AlertResolution\nmetadata:\n  id: 9\nspec:\n  action: stop_ignoring_column\n"
	for name, tc := range map[string]struct {
		offered []api.AlertAction
		file    bool
		want    []string
	}{
		"--action": {
			offered: []api.AlertAction{api.AlertActionStopIgnoringColumn, api.AlertActionKeepIgnoringColumn},
			want: []string{
				`action "stop_ignoring_column" on a dropped_column_data alert cannot be proposed`, "direct_only",
				"Run it directly with: qctl alert resolve 9 --action stop_ignoring_column",
			},
		},
		"-f": {
			offered: []api.AlertAction{api.AlertActionStopIgnoringColumn},
			file:    true,
			want:    []string{"cannot be proposed", "qctl alert resolve 9 --action stop_ignoring_column"},
		},
		"not offered": {
			offered: []api.AlertAction{api.AlertActionKeepIgnoringColumn},
			want:    []string{`"stop_ignoring_column" is not offered by alert 9`, "keep_ignoring_column"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			mock := newEnv(t)
			serveJSON(mock, "GET", alertURL, http.StatusOK, droppedColumnAlert(tc.offered...))
			posted := false
			mock.RegisterHandler("POST", proposalsURL, func(w http.ResponseWriter, _ *http.Request) {
				posted = true
				w.WriteHeader(http.StatusCreated)
			})
			args := []string{"alert", "propose", "9", "--action", "stop_ignoring_column"}
			if tc.file {
				args = []string{"alert", "propose", "-f", writeFile(t, manifest)}
			}
			stdout, stderr, err := run(t, args...)
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Fatalf("exit code = %d, want %d: %v\n%s%s", code, qerrors.ExitBadUsage, err, stdout, stderr)
			}
			all := err.Error() + stdout + stderr
			for _, want := range tc.want {
				if !strings.Contains(all, want) {
					t.Errorf("refusal lacks %q:\n%s", want, all)
				}
			}
			if posted {
				t.Error("a proposal was sent")
			}
		})
	}
}
