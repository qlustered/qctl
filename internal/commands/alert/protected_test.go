package alert

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/config"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/resources"
	"github.com/qlustered/qctl/internal/testutil"
	"golang.org/x/term"
)

// protectCurrentContext marks the stored current context protected and
// returns its name.
func protectCurrentContext(t *testing.T) string {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	ctx, err := cfg.GetCurrentContext()
	if err != nil {
		t.Fatalf("GetCurrentContext: %v", err)
	}
	ctx.Protected = testutil.BoolPtr(true)
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	t.Cleanup(func() { config.SetContextOverride("") })
	return cfg.CurrentContext
}

func TestResolveDestructiveActionOnAProtectedContextNeedsTheContextNamed(t *testing.T) {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		t.Skip("test requires non-TTY stdin (as under 'go test' / CI)")
	}
	mock := newAlertTestEnv(t)
	registerResolvingGetAlert(mock, migrationAlert())
	registerEmptySuggestions(mock)
	var posts int
	mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/alerts/resolve/9",
		func(w http.ResponseWriter, r *http.Request) {
			posts++
			testutil.RespondJSON(w, http.StatusOK, api.AlertResolveResponseSchema{})
		})
	name := protectCurrentContext(t)

	_, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "discard_migration", "--yes")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Fatalf("exit code = %d, want %d (err = %v)", code, qerrors.ExitBadUsage, err)
	}
	if posts != 0 {
		t.Fatalf("refused resolve still sent %d POSTs", posts)
	}

	config.SetContextOverride(name)
	if out, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "discard_migration", "--yes"); err != nil {
		t.Fatalf("with --context %s: %v\n%s", name, err, out)
	}
	if posts != 1 {
		t.Errorf("POSTs = %d with the context named, want 1", posts)
	}
}

// contextGate is the state of the current context a gated resolve runs on.
type contextGate int

const (
	gateAllowlisted contextGate = iota // protected: false
	gateProtected                      // protected, --context not given
	gateNamed                          // protected, named with --context
)

// blockerOffering is open blocker alert 9 of issueType offering only action.
func blockerOffering(issueType api.AlertType, action api.AlertAction) alerts.AlertFull {
	resolved := false
	actions := []api.AlertAction{action}
	return alerts.AlertFull{
		ID: 9, DatasetID: 42, DatasetName: "bookings", IssueType: issueType,
		Severity: api.IssueSeverityBlocker, Resolved: &resolved, AlertActionsList: &actions,
	}
}

// missingRequiredColumnsBody is a preload_check_held body whose one
// missing_required_columns finding names columns.
func missingRequiredColumnsBody(columns ...string) *api.AlertBodySchema {
	findings := []api.PreloadCheckFinding{{Reason: api.MissingRequiredColumns, MissingColumns: &columns}}
	return &api.AlertBodySchema{Findings: &findings}
}

// resolveUnderGate runs args against alert, served as alert 9, on a context
// in state gate, and returns how many resolve POSTs reached the server and
// the command's output.
func resolveUnderGate(t *testing.T, alert alerts.AlertFull, gate contextGate, args ...string) (int, string, error) {
	t.Helper()
	mock := newAlertTestEnv(t)
	registerResolvingGetAlert(mock, alert)
	var posts int
	mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/alerts/resolve/9",
		func(w http.ResponseWriter, r *http.Request) {
			posts++
			testutil.RespondJSON(w, http.StatusOK, api.AlertResolveResponseSchema{})
		})
	config.SetContextOverride("")
	t.Cleanup(func() { config.SetContextOverride("") })
	if gate != gateAllowlisted {
		name := protectCurrentContext(t)
		if gate == gateNamed {
			config.SetContextOverride(name)
		}
	}
	out, err := runAlertCommand(t, args...)
	return posts, out, err
}

// resolutionManifest is a one-document AlertResolution for alert 9 with
// action and the extra spec lines.
func resolutionManifest(t *testing.T, action api.AlertAction, spec string) string {
	t.Helper()
	return writeManifest(t, "apiVersion: qluster.ai/v1\nkind: AlertResolution\nmetadata:\n  id: \"9\"\nspec:\n  action: "+
		string(action)+"\n"+spec)
}

// The destructive actions Atlas 2.148.0 added are refused on a protected
// context unless it is named, on --action and -f alike, whatever --yes says.
func TestResolveNewDestructiveActionsNeedTheContextNamed(t *testing.T) {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		t.Skip("test requires non-TTY stdin (as under 'go test' / CI)")
	}
	for _, tc := range []struct {
		action    api.AlertAction
		issueType api.AlertType
		flags     []string
		spec      string // the -f document's spec lines past action, "" for no -f case
		body      *api.AlertBodySchema
	}{
		{api.AlertActionDeleteRow, api.AlertTypeBadLookingFirstname, []string{"--row-id", "5"}, "  ids: [5]\n", nil},
		{api.AlertActionVetoHeldFileRelease, api.AlertTypePreloadCheckHeld,
			[]string{"--comment", "not the sender's file"}, "  comment: not the sender's file\n", nil},
		{api.AlertActionDropColumnsNoLongerSent, api.AlertTypePreloadCheckHeld,
			[]string{"--drop-columns", "amount", "--reason", "sender stopped sending it", "--future-files-policy", "keep_out"},
			"  columns: [amount]\n  reason: sender stopped sending it\n  future_files_policy: keep_out\n",
			missingRequiredColumnsBody("amount")},
	} {
		alert := blockerOffering(tc.issueType, tc.action)
		alert.Body = tc.body
		paths := map[string]func(t *testing.T) []string{
			"--action": func(*testing.T) []string {
				return append([]string{"alert", "resolve", "9", "--action", string(tc.action)}, tc.flags...)
			},
		}
		if tc.spec != "" {
			paths["-f"] = func(t *testing.T) []string {
				return []string{"alert", "resolve", "-f", resolutionManifest(t, tc.action, tc.spec)}
			}
		}
		for path, args := range paths {
			t.Run(string(tc.action)+" "+path, func(t *testing.T) {
				for _, yes := range []bool{false, true} {
					a := args(t)
					if yes {
						a = append(a, "--yes")
					}
					posts, out, err := resolveUnderGate(t, alert, gateProtected, a...)
					if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
						t.Fatalf("protected, --yes=%v: exit code = %d, want %d (err = %v)\n%s", yes, code, qerrors.ExitBadUsage, err, out)
					}
					if posts != 0 {
						t.Fatalf("protected, --yes=%v: refused resolve still sent %d POSTs", yes, posts)
					}
				}
				for gate, label := range map[contextGate]string{gateNamed: "named with --context", gateAllowlisted: "allowlisted"} {
					posts, out, err := resolveUnderGate(t, alert, gate, args(t)...)
					if err != nil {
						t.Fatalf("%s: %v\n%s", label, err, out)
					}
					if posts != 1 {
						t.Errorf("%s: POSTs = %d, want 1", label, posts)
					}
				}
			})
		}
	}
}

// The actions Atlas 2.148.0 added that IsDestructiveAction leaves out run on
// a protected context without --context.
func TestResolveNewNonDestructiveActionsRunOnAProtectedContext(t *testing.T) {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		t.Skip("test requires non-TTY stdin (as under 'go test' / CI)")
	}
	for _, tc := range []struct {
		action    api.AlertAction
		issueType api.AlertType
	}{
		{api.AlertActionWithdrawHeldFileReleaseVeto, api.AlertTypePreloadCheckHeld},
		{api.AlertActionStopIgnoringColumn, api.AlertTypeDroppedColumnData},
		{api.AlertActionKeepIgnoringColumn, api.AlertTypeDroppedColumnData},
		{api.AlertActionRestoreDeletedColumn, api.AlertTypeDroppedColumnData},
		{api.AlertActionUnhideColumn, api.AlertTypeDroppedColumnData},
	} {
		t.Run(string(tc.action), func(t *testing.T) {
			posts, out, err := resolveUnderGate(t, blockerOffering(tc.issueType, tc.action), gateProtected,
				"alert", "resolve", "9", "--action", string(tc.action))
			if err != nil {
				t.Fatalf("on a protected context: %v\n%s", err, out)
			}
			if posts != 1 {
				t.Errorf("POSTs = %d, want 1", posts)
			}
		})
	}
}

func TestResolveNonDestructiveActionOnAProtectedContextRuns(t *testing.T) {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		t.Skip("test requires non-TTY stdin (as under 'go test' / CI)")
	}
	mock := newAlertTestEnv(t)
	registerResolvingGetAlert(mock, migrationAlert())
	registerEmptySuggestions(mock)
	var posts int
	mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/alerts/resolve/9",
		func(w http.ResponseWriter, r *http.Request) {
			posts++
			testutil.RespondJSON(w, http.StatusOK, api.AlertResolveResponseSchema{})
		})
	protectCurrentContext(t)

	if out, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "apply_migration", "--yes"); err != nil {
		t.Fatalf("apply_migration on a protected context: %v\n%s", err, out)
	}
	if posts != 1 {
		t.Errorf("POSTs = %d, want 1", posts)
	}
}

// protectedActionsBullet starts the alert page's gotcha that lists the
// actions the protected-context gate covers.
const protectedActionsBullet = "On a protected context, `alert resolve` with an action"

// The alert page's protected-context bullet names the delete_* and discard_*
// prefixes and every other action IsDestructiveAction classifies, so a new
// destructive action fails here until the page names it.
func TestAlertPageNamesEveryProtectedAction(t *testing.T) {
	page, ok := resources.LookupPage("alert")
	if !ok {
		t.Fatal("no alert resource page")
	}
	var bullet string
	for _, g := range page.Gotchas {
		if strings.HasPrefix(g.Text, protectedActionsBullet) {
			bullet = g.Text
		}
	}
	if bullet == "" {
		t.Fatalf("the alert page has no gotcha starting %q", protectedActionsBullet)
	}
	for _, prefix := range []string{"delete_", "discard_"} {
		if !strings.Contains(bullet, "`"+prefix+"*`") {
			t.Errorf("the protected-context bullet does not name `%s*`", prefix)
		}
	}
	for _, a := range api.StringEnumValues["AlertAction"] {
		if strings.HasPrefix(a, "delete_") || strings.HasPrefix(a, "discard_") || !cmdutil.IsDestructiveAction(a) {
			continue
		}
		if !strings.Contains(bullet, "`"+a+"`") {
			t.Errorf("the protected-context bullet does not name %s, which the gate covers", a)
		}
	}
}
