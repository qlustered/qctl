package alert

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

const dropAction = string(api.AlertActionDropColumnsNoLongerSent)

// heldDroppingAlert is open preload_check_held blocker 9 on table 42
// offering drop_columns_no_longer_sent and release_held_file, whose
// missing_required_columns finding names fax and pager.
func heldDroppingAlert() alerts.AlertFull {
	alert := blockerOffering(api.AlertTypePreloadCheckHeld, api.AlertActionDropColumnsNoLongerSent)
	actions := []api.AlertAction{api.AlertActionDropColumnsNoLongerSent, api.AlertActionReleaseHeldFile}
	alert.AlertActionsList = &actions
	alert.Body = missingRequiredColumnsBody("pager", "fax")
	return alert
}

// dropFlags is a complete flag set for drop_columns_no_longer_sent.
var dropFlags = []string{"--drop-columns", "fax", "--reason", "sender stopped sending it", "--future-files-policy", "keep_out"}

// dropManifest is the -f document dropFlags corresponds to, with spec lines
// past action.
func dropManifest(t *testing.T, spec string) string {
	t.Helper()
	return resolutionManifest(t, api.AlertActionDropColumnsNoLongerSent, spec)
}

const dropSpecLines = "  columns: [fax]\n  reason: sender stopped sending it\n  future_files_policy: keep_out\n"

// sentFields is the keys of a resolve body whose value is not null.
func sentFields(body map[string]any) []string {
	var keys []string
	for key, value := range body {
		if value != nil {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

func TestDropColumnsSendsExactlyItsFields(t *testing.T) {
	want := map[string]any{
		"action":              dropAction,
		"columns":             []any{"fax", "pager"},
		"reason":              "sender stopped sending it",
		"future_files_policy": "ask",
	}
	for name, args := range map[string]func(t *testing.T) []string{
		"--action": func(*testing.T) []string {
			return []string{"alert", "resolve", "9", "--action", dropAction, "--drop-columns", "fax,pager", "--drop-columns", "fax",
				"--reason", "sender stopped sending it", "--future-files-policy", "ask"}
		},
		"-f": func(t *testing.T) []string {
			return []string{"alert", "resolve", "-f", dropManifest(t,
				"  columns: [fax, pager]\n  reason: sender stopped sending it\n  future_files_policy: ask\n")}
		},
	} {
		t.Run(name, func(t *testing.T) {
			bodies, _ := captureResolve(t, heldDroppingAlert())
			out, err := runAlertCommand(t, args(t)...)
			if err != nil {
				t.Fatalf("resolve: %v\n%s", err, out)
			}
			if len(*bodies) != 1 {
				t.Fatalf("resolve requests = %d, want 1", len(*bodies))
			}
			body := (*bodies)[0]
			if got, wantKeys := sentFields(body), []string{"action", "columns", "future_files_policy", "reason"}; !slices.Equal(got, wantKeys) {
				t.Errorf("sent fields = %v, want %v", got, wantKeys)
			}
			for key, value := range want {
				if got := body[key]; !reflect.DeepEqual(got, value) {
					t.Errorf("body[%s] = %#v, want %#v", key, got, value)
				}
			}
		})
	}
}

// countResolves serves alert as alert 9 and counts its GETs and resolve
// POSTs.
func countResolves(t *testing.T, alert alerts.AlertFull) (gets, posts *int) {
	t.Helper()
	mock := newAlertTestEnv(t)
	gets, posts = new(int), new(int)
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/alerts/9", func(w http.ResponseWriter, _ *http.Request) {
		*gets++
		testutil.RespondJSON(w, http.StatusOK, alert)
	})
	mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/alerts/resolve/9", func(w http.ResponseWriter, _ *http.Request) {
		*posts++
		testutil.RespondJSON(w, http.StatusOK, api.AlertResolveResponseSchema{})
	})
	return gets, posts
}

func TestDropColumnsFlagsAreRefusedBeforeSending(t *testing.T) {
	without := func(flag string) []string {
		var args []string
		for i := 0; i < len(dropFlags); i += 2 {
			if dropFlags[i] != flag {
				args = append(args, dropFlags[i], dropFlags[i+1])
			}
		}
		return args
	}
	with := func(flag, value string) []string {
		return append(without(flag), flag, value)
	}
	for _, tc := range []struct {
		name   string
		action string
		args   []string
		gets   bool // whether the refusal needs the fetched alert
	}{
		{"no policy, never a default", dropAction, without("--future-files-policy"), false},
		{"no columns", dropAction, without("--drop-columns"), false},
		{"no reason", dropAction, without("--reason"), false},
		{"a blank reason", dropAction, with("--reason", " \t "), false},
		{"an empty reason", dropAction, with("--reason", ""), false},
		{"an empty --drop-columns", dropAction, with("--drop-columns", ""), false},
		{"an invalid policy", dropAction, with("--future-files-policy", "drop"), false},
		{"a column no finding names", dropAction, with("--drop-columns", "region"), true},
		{"--drop-columns on another action", "release_held_file", []string{"--drop-columns", "fax"}, false},
		{"--future-files-policy on another action", "release_held_file", []string{"--future-files-policy", "ask"}, false},
		{"--drop-columns with --dry-run", dropAction, []string{"--dry-run", "--drop-columns", "fax"}, false},
		{"--future-files-policy with --dry-run", dropAction, []string{"--dry-run", "--future-files-policy", "ask"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gets, posts := countResolves(t, heldDroppingAlert())
			args := append([]string{"alert", "resolve", "9", "--action", tc.action}, tc.args...)
			_, err := runAlertCommand(t, args...)
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Fatalf("exit code = %d, want %d (err = %v)", code, qerrors.ExitBadUsage, err)
			}
			if *posts != 0 {
				t.Errorf("refused resolve still sent %d POSTs", *posts)
			}
			if (*gets > 0) != tc.gets {
				t.Errorf("GETs = %d, want a GET: %v", *gets, tc.gets)
			}
		})
	}
}

func TestDropColumnsFlagsAreRefusedWithAFile(t *testing.T) {
	for _, flags := range [][]string{{"--drop-columns", "fax"}, {"--future-files-policy", "ask"}} {
		gets, posts := countResolves(t, heldDroppingAlert())
		args := append([]string{"alert", "resolve", "-f", dropManifest(t, dropSpecLines)}, flags...)
		_, err := runAlertCommand(t, args...)
		if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
			t.Errorf("%v: exit code = %d, want %d (err = %v)", flags, code, qerrors.ExitBadUsage, err)
		}
		if *gets+*posts != 0 {
			t.Errorf("%v: refused resolve made %d GETs and %d POSTs", flags, *gets, *posts)
		}
	}
}

func TestDropColumnsManifestIsRefusedBeforeSending(t *testing.T) {
	for name, spec := range map[string]string{
		"no policy, never a default": "  columns: [fax]\n  reason: r\n",
		"no columns":                 "  reason: r\n  future_files_policy: ask\n",
		"empty columns":              "  columns: []\n  reason: r\n  future_files_policy: ask\n",
		"no reason":                  "  columns: [fax]\n  future_files_policy: ask\n",
		"a blank reason":             "  columns: [fax]\n  reason: \"   \"\n  future_files_policy: ask\n",
		"an invalid policy":          "  columns: [fax]\n  reason: r\n  future_files_policy: drop\n",
		"a column no finding names":  "  columns: [fax, region]\n  reason: r\n  future_files_policy: ask\n",
		"a repeated column":          "  columns: [fax, fax]\n  reason: r\n  future_files_policy: ask\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, posts := countResolves(t, heldDroppingAlert())
			_, err := runAlertCommand(t, "alert", "resolve", "-f", dropManifest(t, spec))
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Fatalf("exit code = %d, want %d (err = %v)", code, qerrors.ExitBadUsage, err)
			}
			if *posts != 0 {
				t.Errorf("refused resolve still sent %d POSTs", *posts)
			}
		})
	}
}

func TestDropColumnsDryRunListsTheEligibleColumnsAndPolicies(t *testing.T) {
	_, posts := countResolves(t, heldDroppingAlert())
	out, err := runAlertCommand(t, "alert", "resolve", "9", "--action", dropAction, "--dry-run")
	if err != nil {
		t.Fatalf("dry run: %v\n%s", err, out)
	}
	if *posts != 0 {
		t.Errorf("--dry-run sent %d POSTs", *posts)
	}
	for _, line := range []string{
		"# missing_required_columns: fax, pager\n",
		"# future_files_policy is one of: " + strings.Join(api.EnumValues[api.FutureFilesPolicy](), ", ") + "\n",
		"  columns:\n", "  reason:\n", "  future_files_policy:\n",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("skeleton lacks %q:\n%s", line, out)
		}
	}
	res, err := alerts.ParseResolution([]byte(out))
	if err != nil {
		t.Fatalf("the skeleton does not parse: %v", err)
	}
	if res.Spec.FutureFilesPolicy != nil || res.Spec.Columns != nil || res.Spec.Reason != nil {
		t.Errorf("the skeleton fills in a value: %+v", res.Spec)
	}
	if code := qerrors.GetExitCode(res.Spec.Validate()); code != qerrors.ExitBadUsage {
		t.Errorf("the unedited skeleton validates: exit %d", code)
	}
}

// registerDropRefusal answers the resolve POST of alert 9 with status and
// the object-shaped detail atlas sends.
func registerDropRefusal(mock *testutil.MockAPIServer, status int, detail map[string]any) *int {
	posts := 0
	mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/alerts/resolve/9", func(w http.ResponseWriter, _ *http.Request) {
		posts++
		testutil.RespondJSON(w, status, map[string]any{"detail": detail})
	})
	return &posts
}

func TestDropColumnsPassesTheServersRefusalsThrough(t *testing.T) {
	for _, tc := range []struct {
		code   string
		detail map[string]any
	}{
		{"KEY_COLUMN_NOT_DROPPABLE", map[string]any{
			"msg": "Key column fax cannot be dropped.", "error_code": "KEY_COLUMN_NOT_DROPPABLE", "loc": []string{"body", "columns"},
		}},
		{"ERR_FIELD_IN_USE_BY_COMPOSITE", map[string]any{
			"msg": "Column 'fax' is used by composite table 'Combined'. Remove it from its setup first.", "error_code": "ERR_FIELD_IN_USE_BY_COMPOSITE",
			"loc": []string{"schema_overrides", "fax"}, "context": map[string]any{"dataset_id": 42, "field_name": "fax"},
		}},
		{"ERR_MIGRATION_CONFLICT", map[string]any{
			"msg": "This table's schema is frozen and cannot be changed.", "error_code": "ERR_MIGRATION_CONFLICT",
		}},
		{"HELD_FILE_SETTLED", map[string]any{
			"msg": "This file is no longer held.", "error_code": "HELD_FILE_SETTLED",
			"context": map[string]any{"decision": nil, "decided_at": nil, "decided_by_user_id": nil, "decided_by_name": nil},
		}},
		{"PERIOD_LOCKED", map[string]any{
			"msg": "Period 2026-06 is locked. Unlock it before changing its data.", "error_code": "PERIOD_LOCKED",
		}},
	} {
		for path, args := range map[string]func(t *testing.T) []string{
			"--action": func(*testing.T) []string {
				return append([]string{"alert", "resolve", "9", "--action", dropAction}, dropFlags...)
			},
			"-f": func(t *testing.T) []string { return []string{"alert", "resolve", "-f", dropManifest(t, dropSpecLines)} },
		} {
			t.Run(tc.code+" "+path, func(t *testing.T) {
				mock := newAlertTestEnv(t)
				registerGetAlert(mock, heldDroppingAlert())
				posts := registerDropRefusal(mock, http.StatusConflict, tc.detail)
				_, err := runAlertCommand(t, args(t)...)
				if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
					t.Fatalf("exit code = %d, want %d (err = %v)", code, qerrors.ExitBadUsage, err)
				}
				if *posts != 1 {
					t.Errorf("POSTs = %d, want 1", *posts)
				}
				if msg := tc.detail["msg"].(string); !strings.Contains(err.Error(), msg) {
					t.Errorf("the server's message %q is lost:\n%v", msg, err)
				}
			})
		}
	}
}

// A change review refusal under an operation drop_columns_no_longer_sent
// implies is passed through at exit 4 with no alert-level next step, on
// --action and -f alike.
func TestDropColumnsChangeReviewRefusalIsPassedThrough(t *testing.T) {
	for _, ctx := range []string{
		`{"operation":"migration_patch","verb":"resolve","denied_keys":[["schema"]]}`,
		`{"operation":"dataset_rule_patch","verb":"resolve","denied_keys":[["state"]]}`,
	} {
		for path, args := range map[string]func(t *testing.T) []string{
			"--action": func(*testing.T) []string {
				return append([]string{"alert", "resolve", "9", "--action", dropAction}, dropFlags...)
			},
			"-f": func(t *testing.T) []string { return []string{"alert", "resolve", "-f", dropManifest(t, dropSpecLines)} },
		} {
			mock := newAlertTestEnv(t)
			registerGetAlert(mock, heldDroppingAlert())
			registerChangeReview403(mock, "CHANGE_REVIEW_POLICY_DENIED", ctx)
			_, err := runAlertCommand(t, args(t)...)
			if exit := qerrors.GetExitCode(err); exit != qerrors.ExitUnauthorized {
				t.Fatalf("%s %s: exit code = %d, want %d: %v", path, ctx, exit, qerrors.ExitUnauthorized, err)
			}
			if strings.Contains(err.Error(), "Instead:") || strings.Contains(err.Error(), "Next:") {
				t.Errorf("%s %s: a refusal under another operation gets an alert-level next step:\n%v", path, ctx, err)
			}
		}
	}
}

// An alert that carries no findings leaves the columns to the server.
func TestDropColumnsWithoutFindingsIsLeftToTheServer(t *testing.T) {
	for path, args := range map[string]func(t *testing.T) []string{
		"--action": func(*testing.T) []string {
			return []string{"alert", "resolve", "9", "--action", dropAction, "--drop-columns", "region",
				"--reason", "r", "--future-files-policy", "ask"}
		},
		"-f": func(t *testing.T) []string {
			return []string{"alert", "resolve", "-f", dropManifest(t, "  columns: [region]\n  reason: r\n  future_files_policy: ask\n")}
		},
	} {
		t.Run(path, func(t *testing.T) {
			alert := heldDroppingAlert()
			alert.Body = nil
			bodies, _ := captureResolve(t, alert)
			if out, err := runAlertCommand(t, args(t)...); err != nil {
				t.Fatalf("resolve: %v\n%s", err, out)
			}
			if len(*bodies) != 1 || !reflect.DeepEqual((*bodies)[0]["columns"], []any{"region"}) {
				t.Errorf("resolve bodies = %v, want one naming columns [region]", *bodies)
			}
		})
	}
}

// An empty --reason on an action that requires one says it is required.
func TestDropColumnsEmptyReasonIsRequired(t *testing.T) {
	gets, posts := countResolves(t, heldDroppingAlert())
	_, err := runAlertCommand(t, "alert", "resolve", "9", "--action", dropAction, "--drop-columns", "fax",
		"--reason", "", "--future-files-policy", "ask")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Fatalf("exit code = %d, want %d (err = %v)", code, qerrors.ExitBadUsage, err)
	}
	if strings.Contains(err.Error(), "omit it") {
		t.Errorf("a required reason is advised to be omitted: %v", err)
	}
	if *gets+*posts != 0 {
		t.Errorf("refused resolve made %d GETs and %d POSTs", *gets, *posts)
	}
}

// The NEXT ACTIONS line and the help name the same flags the command has.
func TestDropColumnsFlagFormRuns(t *testing.T) {
	alert := heldDroppingAlert()
	form := alerts.FlagForm(&alert, dropAction)
	cmd := newResolveCommand()
	for _, flag := range []string{"--drop-columns", "--reason", "--future-files-policy"} {
		if !strings.Contains(form, flag) {
			t.Errorf("flag form %q lacks %s", form, flag)
		}
		if cmd.Flags().Lookup(strings.TrimPrefix(flag, "--")) == nil {
			t.Errorf("alert resolve has no %s", flag)
		}
	}
}

// serveDroppedAlert serves heldDroppingAlert as alert 9, resolved with
// columns_no_longer_sent on every read after the first, and accepts its
// resolve.
func serveDroppedAlert(t *testing.T, ruleIDs ...string) {
	t.Helper()
	mock := newAlertTestEnv(t)
	gets := 0
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/alerts/9", func(w http.ResponseWriter, _ *http.Request) {
		gets++
		alert := heldDroppingAlert()
		if gets > 1 {
			done := true
			alert.Resolved = &done
			ids := make([]uuid.UUID, len(ruleIDs))
			for i, id := range ruleIDs {
				ids[i] = uuid.MustParse(id)
			}
			alert.Body.ColumnsNoLongerSent = &api.ColumnsNoLongerSentSchema{Columns: []string{"fax"}, DisabledDatasetRuleIds: ids}
		}
		testutil.RespondJSON(w, http.StatusOK, alert)
	})
	mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/alerts/resolve/9", okResolve)
}

func TestDropColumnsReportsWhatTheResolveRecorded(t *testing.T) {
	const rule = "11111111-2222-3333-4444-555555555555"
	for path, args := range map[string]func(t *testing.T) []string{
		"--action": func(*testing.T) []string {
			return append([]string{"alert", "resolve", "9", "--action", dropAction}, dropFlags...)
		},
		"-f": func(t *testing.T) []string { return []string{"alert", "resolve", "-f", dropManifest(t, dropSpecLines)} },
	} {
		t.Run(path, func(t *testing.T) {
			serveDroppedAlert(t, rule)
			out, err := runAlertCommand(t, args(t)...)
			if err != nil {
				t.Fatalf("resolve: %v\n%s", err, out)
			}
			for _, line := range []string{
				"alert 9 resolved",
				"Columns no longer sent: fax\n",
				"Rules disabled because they read them: " + rule + "\n",
				"qctl describe table-schema 42",
			} {
				if !strings.Contains(out, line) {
					t.Errorf("output lacks %q:\n%s", line, out)
				}
			}

			serveDroppedAlert(t)
			stdout, stderr, err := runAlertCommandSplit(t, append(args(t), "-o", "json")...)
			if err != nil {
				t.Fatalf("-o json: %v\n%s", err, stderr)
			}
			if !strings.Contains(stderr, "Rules disabled because they read them: none\n") {
				t.Errorf("stderr lacks the disabled rules line:\n%s", stderr)
			}
			var doc struct {
				ColumnsNoLongerSent *struct {
					Columns                []string `json:"columns"`
					DisabledDatasetRuleIDs []string `json:"disabled_dataset_rule_ids"`
				} `json:"columns_no_longer_sent"`
			}
			if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
				t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
			}
			got := doc.ColumnsNoLongerSent
			if got == nil || !slices.Equal(got.Columns, []string{"fax"}) || got.DisabledDatasetRuleIDs == nil ||
				len(got.DisabledDatasetRuleIDs) != 0 {
				t.Errorf("columns_no_longer_sent = %+v, want columns [fax] and no disabled rule\n%s", got, stdout)
			}
		})
	}
}

// Another action's result carries no columns_no_longer_sent.
func TestOtherActionsCarryNoColumnsNoLongerSent(t *testing.T) {
	serveDroppedAlert(t)
	stdout, stderr, err := runAlertCommandSplit(t, "alert", "resolve", "9", "--action", "release_held_file", "-o", "json")
	if err != nil {
		t.Fatalf("resolve: %v\n%s", err, stderr)
	}
	if strings.Contains(stdout, "columns_no_longer_sent") || strings.Contains(stderr, "Columns no longer sent") {
		t.Errorf("release_held_file reports a drop:\n%s\n%s", stdout, stderr)
	}
}
