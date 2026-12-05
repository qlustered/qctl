package alert

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

func TestResolveMigrationNeedsAnExplicitSuggestionChoiceWithYes(t *testing.T) {
	for _, manifest := range []bool{false, true} {
		t.Run(fmt.Sprintf("manifest=%t", manifest), func(t *testing.T) {
			mock := newAlertTestEnv(t)
			registerGetAlert(mock, migrationAlert())
			profiled := suggestionDetail("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", api.SuggestionActionCreate, "Profiled Rule")
			profiled.Source = api.SuggestionSourceProfiling
			profiled.MigrationModelID = nil
			registerPendingSuggestions(mock, profiled)

			out, err := runAlertCommand(t, append(migrationResolveArgs(t, manifest), "--yes")...)
			if err == nil || qerrors.GetExitCode(err) != qerrors.ExitBadUsage {
				t.Fatalf("resolve error = %v, want exit 2", err)
			}
			for _, want := range []string{"--suggestions accept", "--suggestions dismiss"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error missing %q: %v", want, err)
				}
			}
			if !strings.Contains(out, "Profiled Rule") {
				t.Errorf("pre-flight omitted the pending suggestion:\n%s", out)
			}
			for _, request := range mock.Requests() {
				if strings.HasPrefix(request, "POST ") {
					t.Errorf("unexpected write %s", request)
				}
			}
		})
	}
}

func TestResolveMigrationDismissesDraftAndJobSuggestions(t *testing.T) {
	for _, tc := range []struct {
		name      string
		manifest  bool
		response  api.BulkSuggestionResultSchema
		wantError string
	}{
		{name: "flag", response: api.BulkSuggestionResultSchema{Processed: 1}},
		{name: "manifest", manifest: true, response: api.BulkSuggestionResultSchema{Processed: 1}},
		{name: "partial", response: api.BulkSuggestionResultSchema{Skipped: 1, Errors: []string{"dismiss refused"}}, wantError: "dismiss refused"},
		{name: "no longer pending", response: api.BulkSuggestionResultSchema{}, wantError: "dismissed 0 of 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := newAlertTestEnv(t)
			registerResolvingGetAlert(mock, migrationAlert())
			draft := suggestionDetail("22222222-2222-2222-2222-222222222222", api.SuggestionActionUpdate, "Draft Blocker")
			profiled := suggestionDetail("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", api.SuggestionActionCreate, "Profiled Rule")
			profiled.Source = api.SuggestionSourceProfiling
			profiled.MigrationModelID = nil
			registerPendingSuggestions(mock, draft, profiled)

			bulkPath := "/api/orgs/" + testOrgID + "/datasets/42/rule-suggestions/bulk-dismiss"
			resolvePath := "/api/orgs/" + testOrgID + "/alerts/resolve/9"
			mock.RegisterHandler("POST", bulkPath, func(w http.ResponseWriter, r *http.Request) {
				var body api.BulkDismissSuggestionsJSONRequestBody
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if body.SuggestionIds == nil || !slices.Equal(*body.SuggestionIds, []uuid.UUID{profiled.ID}) ||
					body.Source != nil || body.Action != nil || body.DismissFamily != nil {
					t.Errorf("bulk dismissal = %+v, want only %s", body, profiled.ID)
				}
				testutil.RespondJSON(w, http.StatusOK, tc.response)
			})
			mock.RegisterHandler("POST", resolvePath, func(w http.ResponseWriter, r *http.Request) {
				var body api.AlertResolveSchema
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if body.DismissSuggestionIds == nil || !slices.Equal(*body.DismissSuggestionIds, []uuid.UUID{draft.ID}) {
					t.Errorf("draft dismissals = %v, want only %s", body.DismissSuggestionIds, draft.ID)
				}
				okResolve(w, r)
			})

			out, err := runAlertCommand(t, append(migrationResolveArgs(t, tc.manifest), "--yes", "--suggestions", "dismiss")...)
			requests := mock.Requests()
			bulk := slices.Index(requests, "POST "+bulkPath)
			resolve := slices.Index(requests, "POST "+resolvePath)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) || bulk < 0 || resolve != -1 {
					t.Fatalf("want dismissal failure and no resolve, got %v and %v", err, requests)
				}
				return
			}
			if err != nil || bulk < 0 || resolve <= bulk {
				t.Fatalf("want dismissal before resolve, got %v and %v\n%s", err, requests, out)
			}
			for _, want := range []string{"1 will be dismissed by this request", "1 will be dismissed separately"} {
				if !strings.Contains(out, want) {
					t.Errorf("pre-flight missing %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestResolveMigrationInteractiveConfirmationWithPendingSuggestions(t *testing.T) {
	mock := newAlertTestEnv(t)
	registerResolvingGetAlert(mock, migrationAlert())
	registerPendingSuggestions(mock,
		suggestionDetail("11111111-1111-1111-1111-111111111111", api.SuggestionActionCreate, "Draft Create"))
	path := "/api/orgs/" + testOrgID + "/alerts/resolve/9"
	mock.RegisterHandler("POST", path, okResolve)
	answerPrompts(t, "y")

	out, err := runAlertCommand(t, migrationResolveArgs(t, false)...)
	if err != nil || !slices.Contains(mock.Requests(), "POST "+path) || !strings.Contains(out, "Apply the draft schema migration") {
		t.Fatalf("want an interactive confirmation and a resolve, got %v\n%s", err, out)
	}
}

func TestResolveMigrationValidatesSuggestionsFlag(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"9", "--action", "apply_migration", "--suggestions", "skip"}, "invalid --suggestions"},
		{[]string{"9", "--action", "apply_migration", "--suggestions="}, "invalid --suggestions"},
		{[]string{"9", "--action", "apply_migration", "--dry-run", "--suggestions", "accept"}, "--dry-run"},
		{[]string{"9", "--action", "discard_migration", "--suggestions", "accept"}, "requires --action apply_migration"},
		{[]string{"-f", applyMigrationManifest(t, "  dismiss_suggestion_ids: [22222222-2222-2222-2222-222222222222]\n"), "--suggestions", "accept"}, "cannot be combined"},
	} {
		t.Run(tc.want+"/"+strings.Join(tc.args, " "), func(t *testing.T) {
			mock := newAlertTestEnv(t)
			_, err := runAlertCommand(t, append([]string{"alert", "resolve"}, tc.args...)...)
			if err == nil || qerrors.GetExitCode(err) != qerrors.ExitBadUsage || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want exit 2 mentioning %q, got %v", tc.want, err)
			}
			if len(mock.Requests()) != 0 {
				t.Errorf("flag error made requests: %v", mock.Requests())
			}
		})
	}
}

func TestResolveFileExplainsNotPendingSuggestionIDs(t *testing.T) {
	for _, field := range []string{"accept_suggestion_ids", "dismiss_suggestion_ids"} {
		t.Run(field, func(t *testing.T) {
			mock := newAlertTestEnv(t)
			registerGetAlert(mock, migrationAlert())
			registerEmptySuggestions(mock)
			const id = "22222222-2222-2222-2222-222222222222"
			posts := 0
			mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/alerts/resolve/9", func(w http.ResponseWriter, r *http.Request) {
				posts++
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				ids, _ := body[field].([]any)
				if len(ids) != 1 || ids[0] != id {
					t.Errorf("%s = %v", field, body[field])
				}
				testutil.RespondJSON(w, http.StatusConflict, map[string]any{
					"detail": map[string]any{"msg": "These rule suggestions are not pending on the draft migration: " + id + "."},
				})
			})
			doc := fmt.Sprintf("apiVersion: qluster.ai/v1\nkind: AlertResolution\nmetadata:\n  id: 9\nspec:\n  action: apply_migration\n  %s: [%s]\n", field, id)
			_, err := runAlertCommand(t, "alert", "resolve", "-f", writeManifest(t, doc), "--yes")
			if err == nil || qerrors.GetExitCode(err) != qerrors.ExitBadUsage || posts != 1 {
				t.Fatalf("err = %v, posts = %d; want exit 2 after one POST", err, posts)
			}
			for _, want := range []string{id, "nothing was applied", "spec.accept_suggestion_ids", "spec.dismiss_suggestion_ids",
				"qctl get rule-suggestions --table-id 42 --show-kind", "qctl describe rule-suggestion <id> --table-id 42 -o json",
				"Remove or replace", "qctl change-proposal edit <proposal-id> -f <file> --submit"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error missing %q: %v", want, err)
				}
			}
		})
	}
}

func TestResolveFileLeavesPeriodicSuggestionDecisionsToTheServer(t *testing.T) {
	mock := newAlertTestEnv(t)
	registerResolvingGetAlert(mock, migrationAlert())
	const id = "22222222-2222-2222-2222-222222222222"
	periodic := suggestionDetail(id, api.SuggestionActionUpdate, "Periodic rule")
	periodic.Source = api.SuggestionSourcePeriodic
	registerPendingSuggestions(mock, periodic)
	posts := 0
	mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/alerts/resolve/9", func(w http.ResponseWriter, r *http.Request) {
		posts++
		var body api.AlertResolveSchema
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.DismissSuggestionIds == nil || len(*body.DismissSuggestionIds) != 1 || (*body.DismissSuggestionIds)[0].String() != id {
			t.Errorf("dismiss_suggestion_ids = %v", body.DismissSuggestionIds)
		}
		okResolve(w, r)
	})
	doc := "apiVersion: qluster.ai/v1\nkind: AlertResolution\nmetadata:\n  id: 9\nspec:\n  action: apply_migration\n  dismiss_suggestion_ids: [" + id + "]\n"
	_, err := runAlertCommand(t, "alert", "resolve", "-f", writeManifest(t, doc), "--yes")
	if err != nil || posts != 1 {
		t.Fatalf("periodic decision: %v; posts = %d, want 1", err, posts)
	}
}
