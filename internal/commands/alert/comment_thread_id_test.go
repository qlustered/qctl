package alert

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/alerts"
	qerrors "github.com/qlustered/qctl/internal/errors"
	pkgmanifest "github.com/qlustered/qctl/internal/pkg/manifest"
	"github.com/qlustered/qctl/internal/testutil"
)

const senderThread = "0190bbbb-1111-2222-3333-444444444444"

func TestResolveSendsTheCommentThreadFlag(t *testing.T) {
	for _, alert := range []alerts.AlertFull{ruleBlocker(), ruleWarning()} {
		t.Run(string(alert.Severity), func(t *testing.T) {
			bodies, _ := captureResolve(t, alert)
			out, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "ignore_rule_for_row",
				"--row-id", "1042", "--comment-thread-id", senderThread)
			if err != nil {
				t.Fatalf("resolve: %v\n%s", err, out)
			}
			if len(*bodies) != 1 {
				t.Fatalf("resolve requests = %d, want 1", len(*bodies))
			}
			body := (*bodies)[0]
			if body["comment_thread_id"] != senderThread || !reflect.DeepEqual(body["ids"], []any{float64(1042)}) {
				t.Errorf("resolve body = %#v, want ids [1042] and comment_thread_id %s", body, senderThread)
			}
		})
	}
}

func TestResolveWithoutTheCommentThreadFlagSendsNoThread(t *testing.T) {
	bodies, _ := captureResolve(t, ruleBlocker())
	if out, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "ignore_rule_for_row", "--row-id", "1"); err != nil {
		t.Fatalf("resolve: %v\n%s", err, out)
	}
	if thread := (*bodies)[0]["comment_thread_id"]; thread != nil {
		t.Errorf("comment_thread_id = %#v, want null without the flag", thread)
	}
}

func TestResolveFileSendsSpecCommentThreadID(t *testing.T) {
	bodies, _ := captureResolve(t, ruleBlocker())
	path := writeManifest(t, fmt.Sprintf("apiVersion: %s\nkind: %s\nmetadata:\n  id: 9\nspec:\n"+
		"  action: ignore_rule_for_row\n  ids: [1042]\n  comment_thread_id: %s\n",
		pkgmanifest.APIVersionV1, alerts.AlertResolutionKind, senderThread))
	out, err := runAlertCommand(t, "alert", "resolve", "-f", path)
	if err != nil {
		t.Fatalf("resolve -f: %v\n%s", err, out)
	}
	if len(*bodies) != 1 || (*bodies)[0]["comment_thread_id"] != senderThread {
		t.Errorf("resolve bodies = %#v, want one carrying comment_thread_id %s", *bodies, senderThread)
	}
}

func TestResolveRefusesTheCommentThreadFlagItCannotSend(t *testing.T) {
	path := writeManifest(t, fmt.Sprintf("apiVersion: %s\nkind: %s\nmetadata:\n  id: 9\nspec:\n  action: ignore_rule_for_row\n  ids: [1]\n",
		pkgmanifest.APIVersionV1, alerts.AlertResolutionKind))
	for _, tc := range []struct {
		name, want string
		args       []string
	}{
		{"not a UUID", "--comment-thread-id", []string{"9", "--action", "ignore_rule_for_row", "--row-id", "1", "--comment-thread-id", "abc"}},
		{"empty", "--comment-thread-id", []string{"9", "--action", "ignore_rule_for_row", "--row-id", "1", "--comment-thread-id", ""}},
		{"an action that does not read it", "map_value", []string{"9", "--action", "map_value", "--comment-thread-id", senderThread}},
		{"with -f", "spec.comment_thread_id", []string{"-f", path, "--comment-thread-id", senderThread}},
		{"with --dry-run", "spec.comment_thread_id", []string{"9", "--action", "ignore_rule_for_row", "--dry-run", "--comment-thread-id", senderThread}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bodies, gets := captureResolve(t, ruleBlocker())
			_, err := runAlertCommand(t, append([]string{"alert", "resolve"}, tc.args...)...)
			if code := qerrors.GetExitCode(err); err == nil || code != qerrors.ExitBadUsage {
				t.Fatalf("want exit %d, got %v (exit %d)", qerrors.ExitBadUsage, err, code)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("message %q must name %s", err, tc.want)
			}
			if *gets != 0 || len(*bodies) != 0 {
				t.Errorf("alert reads = %d, resolve requests = %d; the refusal must cost no request", *gets, len(*bodies))
			}
		})
	}
}

// The server's refusal of a thread that does not name the alert is a 422
// without an error code, which exits 2.
func TestResolveWithAThreadNotNamingTheAlertExitsTwo(t *testing.T) {
	mock := newAlertTestEnv(t)
	registerGetAlert(mock, ruleBlocker())
	mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/alerts/resolve/9", func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusUnprocessableEntity,
			map[string]any{"detail": map[string]any{"msg": "The comment thread has no target naming this issue."}})
	})
	_, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "ignore_rule_for_row", "--row-id", "1",
		"--comment-thread-id", senderThread)
	if code := qerrors.GetExitCode(err); err == nil || code != qerrors.ExitBadUsage {
		t.Fatalf("want exit %d, got %v (exit %d)", qerrors.ExitBadUsage, err, code)
	}
}
