package deleted_column //nolint:revive // Package name mirrors the command.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/config"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

const (
	testOrgID   = "b2c3d4e5-f6a7-8901-bcde-f23456789012"
	listRoute   = "/api/orgs/" + testOrgID + "/datasets/42/deleted-columns"
	listRequest = "GET " + listRoute
)

// records are an applied own record of memo (17), an ended record of fax
// (12), a record of old_notes copied from table 41 (18) and a pending record
// of legacy (19).
const records = `[` +
	`{"id":17,"field_name":"memo","reason":"Free text nobody reads","future_files_policy":"keep_out",` +
	`"decided_by_user_id":null,"decided_by_name":null,"decided_at":"2026-11-01T08:30:00Z",` +
	`"deleted_in_dataset_id":42,"deleted_in_dataset_name":"orders","migration_model_id":50,"effective_at":"2026-11-01T09:00:00Z",` +
	`"has_restore_snapshot":true,"ended_at":null,"ended_by_user_id":null,"ended_by_name":null,"end_reason":null,` +
	`"restore_requested_at":null,"restore_requested_by_user_id":null,"restore_requested_by_name":null,"restore_outcome":null,` +
	`"copied_from_record_id":null,"edits":[]},` +
	`{"id":12,"field_name":"fax","reason":"Nobody faxes","future_files_policy":"ask",` +
	`"decided_by_user_id":null,"decided_by_name":null,"decided_at":"2026-09-01T08:30:00Z",` +
	`"deleted_in_dataset_id":42,"deleted_in_dataset_name":"orders","migration_model_id":60,"effective_at":"2026-09-01T09:00:00Z",` +
	`"has_restore_snapshot":true,"ended_at":"2026-09-05T08:00:00Z","ended_by_user_id":null,"ended_by_name":null,"end_reason":"restored",` +
	`"restore_requested_at":null,"restore_requested_by_user_id":null,"restore_requested_by_name":null,"restore_outcome":null,` +
	`"copied_from_record_id":null,"edits":[]},` +
	`{"id":18,"field_name":"old_notes","reason":"Retired","future_files_policy":"ask",` +
	`"decided_by_user_id":null,"decided_by_name":null,"decided_at":"2026-10-01T08:30:00Z",` +
	`"deleted_in_dataset_id":41,"deleted_in_dataset_name":"orders_2025","migration_model_id":70,"effective_at":"2026-10-01T09:00:00Z",` +
	`"has_restore_snapshot":true,"ended_at":null,"ended_by_user_id":null,"ended_by_name":null,"end_reason":null,` +
	`"restore_requested_at":null,"restore_requested_by_user_id":null,"restore_requested_by_name":null,"restore_outcome":null,` +
	`"copied_from_record_id":9,"edits":[]},` +
	`{"id":19,"field_name":"legacy","reason":"Unused","future_files_policy":"ask",` +
	`"decided_by_user_id":null,"decided_by_name":null,"decided_at":"2026-12-01T08:30:00Z",` +
	`"deleted_in_dataset_id":42,"deleted_in_dataset_name":"orders","migration_model_id":null,"effective_at":null,` +
	`"has_restore_snapshot":false,"ended_at":null,"ended_by_user_id":null,"ended_by_name":null,"end_reason":null,` +
	`"restore_requested_at":null,"restore_requested_by_user_id":null,"restore_requested_by_name":null,"restore_outcome":null,` +
	`"copied_from_record_id":null,"edits":[]}]`

func patchRoute(id string) string { return listRoute + "/" + id }

func setupTestCommand() *cobra.Command {
	rootCmd := &cobra.Command{Use: "qctl", SilenceUsage: true, SilenceErrors: true}
	rootCmd.PersistentFlags().String("server", "", "API server URL")
	rootCmd.PersistentFlags().String("user", "", "User email")
	rootCmd.PersistentFlags().StringP("output", "o", "table", "output format")
	rootCmd.PersistentFlags().Bool("allow-plaintext-secrets", false, "")
	rootCmd.PersistentFlags().Bool("allow-insecure-http", false, "")
	rootCmd.PersistentFlags().CountP("verbose", "v", "")
	rootCmd.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		return cmdutil.ValidateOutputFormat(cmd)
	}
	rootCmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return qerrors.Wrap(qerrors.ExitBadUsage, err, "")
	})
	rootCmd.AddCommand(NewCommand())
	cmdutil.TypeArgsErrors(rootCmd)
	return rootCmd
}

func newTestEnv(t *testing.T) *testutil.MockAPIServer {
	t.Helper()
	env := testutil.NewTestEnv(t)
	t.Cleanup(env.Cleanup)
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)
	endpointKey, _ := config.NormalizeEndpointKey(mock.Server.URL)
	env.SetupConfigWithOrg(mock.Server.URL, "test@example.com", testOrgID)
	env.SetupCredential(endpointKey, testOrgID, "test-token")
	mock.RegisterHandler(http.MethodGet, listRoute, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("include_ended") != "true" {
			t.Errorf("list query = %q, want include_ended=true", r.URL.RawQuery)
		}
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(records))
	})
	return mock
}

func execEdit(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	cmd := setupTestCommand()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(append([]string{"deleted-column", "edit"}, args...))
	err := cmd.Execute()
	return out.String(), errOut.String(), err
}

// registerPatch answers the PATCH of record id with the record as the server
// would leave it: the sent fields set, and the values they replaced appended
// to edits. It returns the request body it saw.
func registerPatch(t *testing.T, mock *testutil.MockAPIServer, id string) *string {
	t.Helper()
	body := new(string)
	mock.RegisterHandler(http.MethodPatch, patchRoute(id), func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		*body = string(raw)
		var sent map[string]any
		if err := json.Unmarshal(raw, &sent); err != nil {
			t.Errorf("PATCH body is not JSON: %v", err)
		}
		var list []map[string]any
		_ = json.Unmarshal([]byte(records), &list)
		for _, rec := range list {
			if jsonNumber(rec["id"]) != id {
				continue
			}
			rec["edits"] = []any{map[string]any{"at": "2026-12-15T10:00:00Z", "by_user_id": nil, "by_name": nil,
				"reason": rec["reason"], "future_files_policy": rec["future_files_policy"]}}
			for k, v := range sent {
				rec[k] = v
			}
			testutil.RespondJSON(w, http.StatusOK, rec)
			return
		}
		t.Errorf("PATCH of unknown record %s", id)
	})
	return body
}

func jsonNumber(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func countPatches(mock *testutil.MockAPIServer) int {
	n := 0
	for _, r := range mock.Requests() {
		if strings.HasPrefix(r, http.MethodPatch+" ") {
			n++
		}
	}
	return n
}

func TestEditSendsOnlyTheFieldsGivenThatDiffer(t *testing.T) {
	for _, tc := range []struct {
		name     string
		id       string
		args     []string
		wantBody string
		want     []string
		absent   []string
	}{
		{
			name: "reason only", id: "17", args: []string{"--reason", "Replaced by memo_v2"},
			wantBody: `{"reason":"Replaced by memo_v2"}`,
			want: []string{"deleted-column record 17 (memo) of table/42 edited; the column stays deleted",
				"Reason\n", "Was:              Free text nobody reads", "Now:              Replaced by memo_v2"},
			absent: []string{"Future files"},
		},
		{
			name: "policy only", id: "17", args: []string{"--future-files-policy", "ask"},
			wantBody: `{"future_files_policy":"ask"}`,
			want: []string{"Future files\n", "Was:              keep_out (copies load a later file without the column)",
				"Now:              ask (copies hold a later file with data in the column for a decision)",
				"Later copies:", "unexpected_field_name", "This table:", "entry is removed only if"},
			absent: []string{"Reason\n"},
		},
		{
			name: "both fields", id: "17", args: []string{"--reason", "  Retired with v2  ", "--future-files-policy", "ask"},
			wantBody: `{"reason":"Retired with v2","future_files_policy":"ask"}`,
			want:     []string{"Reason\n", "Now:              Retired with v2", "Future files\n"},
		},
		{
			name: "unchanged reason is left out", id: "17",
			args:     []string{"--reason", "Free text nobody reads", "--future-files-policy", "ask"},
			wantBody: `{"future_files_policy":"ask"}`,
			want:     []string{"Future files\n"},
			absent:   []string{"Reason\n"},
		},
		{
			name: "inherited record", id: "18", args: []string{"--future-files-policy", "keep_out"},
			wantBody: `{"future_files_policy":"keep_out"}`,
			want: []string{"deleted-column record 18 (old_notes) of table/42 edited",
				"dropped_column_data", "joins the table's ignore_column_names only if"},
		},
		{
			name: "pending record", id: "19", args: []string{"--future-files-policy", "keep_out"},
			wantBody: `{"future_files_policy":"keep_out"}`,
			want:     []string{"has not applied yet", "Once the deletion has applied, a copy"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := newTestEnv(t)
			body := registerPatch(t, mock, tc.id)

			out, _, err := execEdit(t, append([]string{tc.id, "--table-id", "42"}, tc.args...)...)
			if err != nil {
				t.Fatalf("edit: %v", err)
			}
			if *body != tc.wantBody {
				t.Errorf("PATCH body = %s, want %s", *body, tc.wantBody)
			}
			if got := mock.Requests(); len(got) != 2 || got[0] != listRequest {
				t.Errorf("requests = %q, want the list read then the PATCH", got)
			}
			for _, want := range tc.want {
				if !strings.Contains(out, want) {
					t.Errorf("output lacks %q:\n%s", want, out)
				}
			}
			for _, absent := range tc.absent {
				if strings.Contains(out, absent) {
					t.Errorf("output has %q:\n%s", absent, out)
				}
			}
		})
	}
}

// Values the record already has send nothing: a reason is compared with its
// surrounding whitespace removed.
func TestEditUnchangedSendsNoPatch(t *testing.T) {
	mock := newTestEnv(t)
	registerPatch(t, mock, "17")

	out, _, err := execEdit(t, "17", "--table-id", "42", "--reason", " Free text nobody reads\n", "--future-files-policy", "keep_out")
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
	if n := countPatches(mock); n != 0 {
		t.Errorf("sent %d PATCH requests, want none", n)
	}
	if !strings.Contains(out, "deleted-column record 17 (memo) of table/42 unchanged") {
		t.Errorf("output does not say the record is unchanged:\n%s", out)
	}
}

// Input refused locally exits 2 before any request.
func TestEditRefusesBadInputBeforeAnyRequest(t *testing.T) {
	for name, args := range map[string][]string{
		"no edit flag":     {"17", "--table-id", "42"},
		"invalid policy":   {"17", "--table-id", "42", "--future-files-policy", "drop"},
		"blank reason":     {"17", "--table-id", "42", "--reason", "   "},
		"long reason":      {"17", "--table-id", "42", "--reason", strings.Repeat("x", 4001)},
		"record not a num": {"memo", "--table-id", "42", "--reason", "r"},
		"no table":         {"17", "--reason", "r"},
		"name output":      {"17", "--table-id", "42", "--reason", "r", "-o", "name"},
	} {
		t.Run(name, func(t *testing.T) {
			mock := newTestEnv(t)
			registerPatch(t, mock, "17")

			_, _, err := execEdit(t, args...)
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Fatalf("exit code = %d, want %d: %v", code, qerrors.ExitBadUsage, err)
			}
			if got := mock.Requests(); len(got) != 0 {
				t.Errorf("requests = %q, want none", got)
			}
		})
	}
}

// An ended record is refused after the read, with no PATCH; an ID the table
// does not have is not found.
func TestEditRefusesAnEndedOrUnknownRecord(t *testing.T) {
	for _, tc := range []struct {
		id   string
		want int
	}{
		{"12", qerrors.ExitBadUsage},
		{"99", qerrors.ExitNotFound},
	} {
		t.Run(tc.id, func(t *testing.T) {
			mock := newTestEnv(t)
			registerPatch(t, mock, tc.id)

			_, _, err := execEdit(t, tc.id, "--table-id", "42", "--reason", "r")
			if code := qerrors.GetExitCode(err); code != tc.want {
				t.Fatalf("exit code = %d, want %d: %v", code, tc.want, err)
			}
			if n := countPatches(mock); n != 0 {
				t.Errorf("sent %d PATCH requests, want none", n)
			}
		})
	}
}

// Each refusal of the PATCH keeps its status's exit code; the change review
// refusal carries the Hint: naming the policy command.
func TestEditPatchRefusals(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		body     string
		wantCode int
		want     string
	}{
		{"change review", http.StatusForbidden,
			`{"detail":{"msg":"This table's change review policy refuses this change.","error_code":"CHANGE_REVIEW_POLICY_DENIED",` +
				`"context":{"operation":"migration_patch","verb":"resolve","denied_keys":[["schema"]]}}}`,
			qerrors.ExitUnauthorized, "qctl get change-review-policy --table <table>"},
		{"no permission", http.StatusForbidden, `{"detail":{"msg":"Permission denied."}}`, qerrors.ExitUnauthorized, ""},
		{"not of the table", http.StatusNotFound,
			`{"detail":{"msg":"Deleted-column record 17 not found in table 42."}}`, qerrors.ExitNotFound, ""},
		{"ended meanwhile", http.StatusConflict,
			`{"detail":{"msg":"Deleted-column record 17 has ended and cannot be edited."}}`, qerrors.ExitBadUsage, "has ended"},
		{"refused body", http.StatusUnprocessableEntity,
			`{"detail":{"msg":"send a reason, a future_files_policy or both"}}`, qerrors.ExitBadUsage, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := newTestEnv(t)
			mock.RegisterHandler(http.MethodPatch, patchRoute("17"), func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			_, _, err := execEdit(t, "17", "--table-id", "42", "--future-files-policy", "ask")
			if code := qerrors.GetExitCode(err); code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d: %v", code, tc.wantCode, err)
			}
			if tc.want != "" && !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error lacks %q:\n%v", tc.want, err)
			}
		})
	}
}

// A refused read keeps its status's exit code and sends no PATCH.
func TestEditReadRefusal(t *testing.T) {
	mock := newTestEnv(t)
	mock.RegisterHandler(http.MethodGet, listRoute, func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondError(w, http.StatusForbidden, "internal users only")
	})
	registerPatch(t, mock, "17")

	_, _, err := execEdit(t, "17", "--table-id", "42", "--reason", "r")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitUnauthorized {
		t.Fatalf("exit code = %d, want %d: %v", code, qerrors.ExitUnauthorized, err)
	}
	if n := countPatches(mock); n != 0 {
		t.Errorf("sent %d PATCH requests, want none", n)
	}
}

// -o json|yaml print the server's record, nulls and edits kept, and move the
// text to stderr; an unchanged edit prints the record as read.
func TestEditStructuredOutput(t *testing.T) {
	mock := newTestEnv(t)
	registerPatch(t, mock, "17")

	out, errOut, err := execEdit(t, "17", "--table-id", "42", "--future-files-policy", "ask", "-o", "json")
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if doc["future_files_policy"] != "ask" {
		t.Errorf("future_files_policy = %v, want ask", doc["future_files_policy"])
	}
	if v, ok := doc["ended_at"]; !ok || v != nil {
		t.Errorf("ended_at = %v (present %v), want a kept null", v, ok)
	}
	if edits, _ := doc["edits"].([]any); len(edits) != 1 {
		t.Errorf("edits = %v, want the one edit the server appended", doc["edits"])
	}
	if !strings.Contains(errOut, "edited; the column stays deleted") {
		t.Errorf("stderr lacks the text:\n%s", errOut)
	}

	out, errOut, err = execEdit(t, "17", "--table-id", "42", "--future-files-policy", "keep_out", "-o", "yaml")
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
	var ydoc map[string]any
	if err := yaml.Unmarshal([]byte(out), &ydoc); err != nil {
		t.Fatalf("stdout is not YAML: %v\n%s", err, out)
	}
	if ydoc["future_files_policy"] != "keep_out" || ydoc["id"] != 17 {
		t.Errorf("unchanged record = %v", ydoc)
	}
	if _, ok := ydoc["restore_outcome"]; !ok {
		t.Errorf("restore_outcome is left out of the YAML:\n%s", out)
	}
	if !strings.Contains(errOut, "unchanged") {
		t.Errorf("stderr lacks the unchanged line:\n%s", errOut)
	}
}

// --table resolves a name.
func TestEditByTableName(t *testing.T) {
	mock := newTestEnv(t)
	mock.RegisterHandler(http.MethodGet, "/api/orgs/"+testOrgID+"/datasets", func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(
			`{"total_rows":1,"page":1,"results":[{"id":42,"name":"orders","state":"active"}]}`))
	})
	body := registerPatch(t, mock, "17")

	if _, _, err := execEdit(t, "17", "--table", "orders", "--reason", "New"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if *body != `{"reason":"New"}` {
		t.Errorf("PATCH body = %s", *body)
	}
}

// A PATCH the server answers with the record as it was says unchanged: here
// the reason differs only by a U+001C the server strips and Go's TrimSpace
// keeps.
func TestEditServerKeptTheValues(t *testing.T) {
	mock := newTestEnv(t)
	var body string
	mock.RegisterHandler(http.MethodPatch, patchRoute("17"), func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		var list []json.RawMessage
		_ = json.Unmarshal([]byte(records), &list)
		testutil.RespondJSON(w, http.StatusOK, list[0])
	})

	out, _, err := execEdit(t, "17", "--table-id", "42", "--reason", "\x1cFree text nobody reads")
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
	if body != `{"reason":"\u001cFree text nobody reads"}` {
		t.Errorf("PATCH body = %s", body)
	}
	if !strings.Contains(out, "deleted-column record 17 (memo) of table/42 unchanged") || strings.Contains(out, "edited") {
		t.Errorf("output does not say the record is unchanged:\n%s", out)
	}
}
