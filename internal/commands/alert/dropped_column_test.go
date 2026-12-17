package alert

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

// droppedColumnAlert is open dropped_column_data blocker 9 on table 42
// offering actions.
func droppedColumnAlert(actions ...api.AlertAction) alerts.AlertFull {
	a := blockerOffering(api.AlertTypeDroppedColumnData, api.AlertActionKeepIgnoringColumn)
	list := append([]api.AlertAction{}, actions...)
	a.AlertActionsList = &list
	return a
}

// Both actions take no request field, so --action alone sends them.
func TestResolveSendsEitherDroppedColumnAction(t *testing.T) {
	for _, action := range []api.AlertAction{api.AlertActionStopIgnoringColumn, api.AlertActionKeepIgnoringColumn} {
		t.Run(string(action), func(t *testing.T) {
			bodies, _ := captureResolve(t, droppedColumnAlert(api.AlertActionStopIgnoringColumn, api.AlertActionKeepIgnoringColumn))
			out, err := runAlertCommand(t, "alert", "resolve", "9", "--action", string(action))
			if err != nil {
				t.Fatalf("resolve: %v\n%s", err, out)
			}
			if len(*bodies) != 1 || !reflect.DeepEqual(sentFields((*bodies)[0]), []string{"action"}) ||
				(*bodies)[0]["action"] != string(action) {
				t.Fatalf("resolve bodies = %v, want one carrying only action %s", *bodies, action)
			}
			if !strings.Contains(out, "alert 9 resolved — action "+string(action)) {
				t.Errorf("output:\n%s", out)
			}
		})
	}
}

// atlas filter_stop_ignoring_column withholds stop_ignoring_column when no
// ignore list of the alert's table holds the entry: qctl refuses it from the
// alert's own list before sending.
func TestResolveRefusesADroppedColumnActionTheAlertDoesNotOffer(t *testing.T) {
	bodies, _ := captureResolve(t, droppedColumnAlert(api.AlertActionKeepIgnoringColumn))
	_, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "stop_ignoring_column")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Fatalf("exit code = %d, want %d: %v", code, qerrors.ExitBadUsage, err)
	}
	if !strings.Contains(err.Error(), "allowed actions are: keep_ignoring_column") {
		t.Errorf("refusal must name what the alert offers: %v", err)
	}
	if len(*bodies) != 0 {
		t.Errorf("sent %d resolves", len(*bodies))
	}
}

// A resolved alert still offering stop_ignoring_column, as atlas's enricher
// leaves it after keep_ignoring_column, takes it.
func TestResolveStopIgnoringColumnOnAResolvedAlert(t *testing.T) {
	a := droppedColumnAlert(api.AlertActionStopIgnoringColumn)
	done := true
	a.Resolved = &done
	bodies, _ := captureResolve(t, a)
	if out, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "stop_ignoring_column"); err != nil {
		t.Fatalf("resolve: %v\n%s", err, out)
	}
	if len(*bodies) != 1 {
		t.Errorf("sent %d resolves, want 1", len(*bodies))
	}
}

// Under a change review policy that does not list the action's alert_resolve
// key for the caller's role, atlas ChangeReviewGate.enforce refuses it: 403
// CHANGE_REVIEW_POLICY_DENIED for direct_only stop_ignoring_column, and
// CHANGE_PROPOSAL_REQUIRED for proposable keep_ignoring_column when the
// policy lets the role propose it. Both exit 4.
func TestResolveDroppedColumnActionUnderAChangeReviewPolicy(t *testing.T) {
	for name, tc := range map[string]struct {
		action, code, msg string
		want              []string
		notWant           []string
	}{
		"stop_ignoring_column denied": {
			action: "stop_ignoring_column", code: "CHANGE_REVIEW_POLICY_DENIED",
			msg: "This table's change review policy does not let the agent role resolve this change.",
			want: []string{
				"alert_resolve key dropped_column_data/stop_ignoring_column",
				"Next: `qctl get change-review-policy --table-id 42`",
			},
			notWant: []string{"Instead:"},
		},
		"keep_ignoring_column needs a proposal": {
			action: "keep_ignoring_column", code: "CHANGE_PROPOSAL_REQUIRED",
			msg:  "This table's change review policy requires a change proposal for this change. Propose it for review instead of applying it.",
			want: []string{"Instead: propose it for review with `qctl alert propose 9 --action keep_ignoring_column`"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			mock := newAlertTestEnv(t)
			registerGetAlert(mock, droppedColumnAlert(api.AlertActionStopIgnoringColumn, api.AlertActionKeepIgnoringColumn))
			mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/alerts/resolve/9",
				func(w http.ResponseWriter, _ *http.Request) {
					testutil.RespondJSON(w, http.StatusForbidden, map[string]any{"detail": map[string]any{
						"msg": tc.msg, "error_code": tc.code,
						"context": map[string]any{
							"operation": "alert_resolve", "verb": "resolve",
							"denied_keys": [][]string{{"dropped_column_data", tc.action}},
						},
					}})
				})
			_, err := runAlertCommand(t, "alert", "resolve", "9", "--action", tc.action)
			if code := qerrors.GetExitCode(err); code != qerrors.ExitUnauthorized {
				t.Fatalf("exit code = %d, want %d: %v", code, qerrors.ExitUnauthorized, err)
			}
			for _, want := range append([]string{tc.msg}, tc.want...) {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error lacks %q:\n%v", want, err)
				}
			}
			for _, notWant := range tc.notWant {
				if strings.Contains(err.Error(), notWant) {
					t.Errorf("error has %q:\n%v", notWant, err)
				}
			}
		})
	}
}
