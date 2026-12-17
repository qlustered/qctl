package apply

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

// datasetGet is the table read apply makes for the stored schema overrides.
const datasetGet = "GET /api/orgs/" + testOrgID + "/datasets/42"

const deleteBoth = `apiVersion: qluster.ai/v1
kind: TableSchema
metadata: {id: 42}
spec:
  fields:
    amount: {type: String, args: [64], is_nullable: true, is_deleted: true}
    currency: {type: String, args: [3], is_nullable: false, is_deleted: true}
  column_deletions:
    amount: {reason: sender stopped sending it, future_files_policy: keep_out}
    currency: {reason: moved to its own table, future_files_policy: ask}
`

func TestApplyTableSchema_SendsADecisionForEachFreshDeletion(t *testing.T) {
	_, mock := setupTableSchemaApplyEnv(t)
	body := registerSchemaPatch(t, mock, http.StatusOK, tableSchemaPatchOK)
	if _, err := execApply(t, writeManifest(t, deleteBoth), "--yes"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(*body), &got); err != nil {
		t.Fatalf("the PATCH body is not JSON: %q", *body)
	}
	want := map[string]any{
		"settings_version_id": float64(7),
		"draft_version_id":    float64(12),
		"schema_overrides": map[string]any{
			"amount":   map[string]any{"type": "String", "args": []any{float64(64)}, "is_nullable": true, "is_deleted": true},
			"currency": map[string]any{"type": "String", "args": []any{float64(3)}, "is_nullable": false, "is_deleted": true},
		},
		"column_deletions": map[string]any{
			"amount":   map[string]any{"reason": "sender stopped sending it", "future_files_policy": "keep_out"},
			"currency": map[string]any{"reason": "moved to its own table", "future_files_policy": "ask"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("PATCH body\n got: %#v\nwant: %#v", got, want)
	}
}

func TestApplyTableSchema_PromptShowsEachDeletionsDecision(t *testing.T) {
	_, mock := setupTableSchemaApplyEnv(t)
	registerSchemaPatch(t, mock, http.StatusOK, tableSchemaPatchOK)
	confirmYes(t)
	out, err := execApply(t, writeManifest(t, deleteBoth))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, want := range []string{
		"  amount:\n    is_deleted: - → true\n    deletion reason: \"sender stopped sending it\"\n" +
			"    future_files_policy: keep_out (copies load a later file without the column)\n",
		"    deletion reason: \"moved to its own table\"\n" +
			"    future_files_policy: ask (copies hold a later file with data in the column for a decision)\n",
		"Waiting for review: this change opened a needs_review_migration alert.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the prompt is missing %q; got:\n%s", want, out)
		}
	}
}

func TestApplyTableSchema_AlreadyDeletedColumnTakesNoDecision(t *testing.T) {
	t.Run("deleted in the schema: unchanged, with a note", func(t *testing.T) {
		_, mock := setupTableSchemaApplyEnvWithDetail(t, tableSchemaDeletedAmountJSON)
		mock.RegisterHandler("PATCH", "/api/orgs/"+testOrgID+"/datasets/42/migrations",
			func(http.ResponseWriter, *http.Request) { t.Error("an unchanged apply must send nothing") })
		out, err := execApply(t, writeManifest(t, deleteAmount), "--yes")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{
			"Note: spec.column_deletions.amount is not sent: column amount is already deleted, so it takes no decision.\n",
			"table-schema/orders unchanged",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q; got:\n%s", want, out)
			}
		}
		if slices.Contains(mock.Requests(), datasetGet) {
			t.Error("an apply that deletes nothing read the table")
		}
	})
	t.Run("deleted by a stored override: sent with no decision", func(t *testing.T) {
		_, mock := setupTableSchemaApplyEnv(t)
		registerStoredOverrides(mock, `{"amount": {"type": "String", "is_deleted": true}}`)
		body := registerSchemaPatch(t, mock, http.StatusOK, tableSchemaPatchOK)
		out, err := execApply(t, writeManifest(t, deleteAmount), "--yes")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(*body, `"schema_overrides"`) || strings.Contains(*body, "column_deletions") {
			t.Errorf("want the override without column_deletions; got %s", *body)
		}
		if !strings.Contains(out, "column amount is already deleted") {
			t.Errorf("missing the note; got:\n%s", out)
		}
	})
}

func TestApplyTableSchema_NoDeletionSendsNoDecisionsAndReadsNoTable(t *testing.T) {
	for name, tc := range map[string]struct {
		detail, manifest string
	}{
		"an unrelated edit": {tableSchemaDetailJSON, retypeAmount},
		"an undelete": {tableSchemaDeletedAmountJSON, `apiVersion: qluster.ai/v1
kind: TableSchema
metadata: {id: 42}
spec:
  fields:
    amount: {type: String, args: [64], is_nullable: true, is_deleted: false}
`},
	} {
		t.Run(name, func(t *testing.T) {
			_, mock := setupTableSchemaApplyEnvWithDetail(t, tc.detail)
			body := registerSchemaPatch(t, mock, http.StatusOK, tableSchemaPatchOK)
			if _, err := execApply(t, writeManifest(t, tc.manifest), "--yes"); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if *body == "" || strings.Contains(*body, "column_deletions") {
				t.Errorf("want a body without column_deletions; got %q", *body)
			}
			if slices.Contains(mock.Requests(), datasetGet) {
				t.Error("an apply that deletes nothing read the table")
			}
		})
	}
}

func TestApplyTableSchema_DeletionDecisionRefusalsSendNothing(t *testing.T) {
	head := "apiVersion: qluster.ai/v1\nkind: TableSchema\nmetadata: {id: 42}\nspec:\n  fields:\n"
	deleted := "    amount: {type: String, args: [64], is_nullable: true, is_deleted: true}\n"
	for name, manifest := range map[string]string{
		"missing":   head + deleted,
		"extra":     head + "    currency: {type: Text}\n  column_deletions:\n    currency: {reason: gone, future_files_policy: ask}\n",
		"blank":     head + deleted + "  column_deletions:\n    amount: {reason: \" \", future_files_policy: ask}\n",
		"over-long": head + deleted + "  column_deletions:\n    amount: {reason: " + strings.Repeat("x", 4001) + ", future_files_policy: ask}\n",
		"no policy": head + deleted + "  column_deletions:\n    amount: {reason: gone}\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, mock := setupTableSchemaApplyEnv(t)
			mock.RegisterHandler("PATCH", "/api/orgs/"+testOrgID+"/datasets/42/migrations",
				func(http.ResponseWriter, *http.Request) { t.Error("a refused apply must send nothing") })
			_, err := execApply(t, writeManifest(t, manifest), "--yes")
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Errorf("exit = %d (%v), want 2", code, err)
			}
		})
	}
}

func TestApplyTableSchema_TableReadFailureIsFatal(t *testing.T) {
	_, mock := setupTableSchemaApplyEnv(t)
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/datasets/42", func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondError(w, http.StatusForbidden, "no access")
	})
	mock.RegisterHandler("PATCH", "/api/orgs/"+testOrgID+"/datasets/42/migrations",
		func(http.ResponseWriter, *http.Request) {
			t.Error("an apply that could not read the table must send nothing")
		})
	_, err := execApply(t, writeManifest(t, deleteAmount), "--yes")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitUnauthorized {
		t.Errorf("exit = %d (%v), want %d", code, err, qerrors.ExitUnauthorized)
	}
}

func TestApplyTableSchema_ServerDeletionRefusalPassesThrough(t *testing.T) {
	_, mock := setupTableSchemaApplyEnv(t)
	msg := "Deleting column amount needs a reason and a future_files_policy (keep_out or ask) for the files of this table's copies that still carry it."
	registerSchemaPatch(t, mock, http.StatusUnprocessableEntity,
		`{"detail":{"msg":"`+msg+`","error_code":"ERR_VALIDATION","loc":["body","column_deletions","amount"]}}`)
	_, err := execApply(t, writeManifest(t, deleteAmount), "--yes")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Fatalf("exit = %d (%v), want 2", code, err)
	}
	if !strings.Contains(err.Error(), msg) || strings.Contains(err.Error(), "Re-read") {
		t.Errorf("want the server's message with no guidance; got:\n%v", err)
	}
}

// A key column's delete goes out without a decision, so the server's
// KEY_COLUMN_NOT_DROPPABLE, which it checks before the decisions, is what
// the user meets.
func TestApplyTableSchema_KeyColumnDeleteNeedsNoDecision(t *testing.T) {
	_, mock := setupTableSchemaApplyEnv(t)
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/datasets/42", func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(
			`{"id": 42, "settings_model": {"key_columns": ["amount"], "schema_overrides": {}}}`))
	})
	body := registerSchemaPatch(t, mock, http.StatusConflict,
		`{"detail":{"msg":"Key column **amount** cannot be deleted.","error_code":"KEY_COLUMN_NOT_DROPPABLE",`+
			`"loc":["body","schema_overrides","amount"]}}`)
	_, err := execApply(t, writeManifest(t, `apiVersion: qluster.ai/v1
kind: TableSchema
metadata: {id: 42}
spec:
  fields:
    amount: {type: String, args: [64], is_nullable: true, is_deleted: true}
`), "--yes")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Fatalf("exit = %d (%v), want 2", code, err)
	}
	if *body == "" || strings.Contains(*body, "column_deletions") {
		t.Errorf("want the delete sent without column_deletions; got %q", *body)
	}
	if !strings.Contains(err.Error(), "A key column cannot be deleted") {
		t.Errorf("missing the key-column guidance:\n%v", err)
	}
}

// A delete waiting only in the draft is already deleted as far as qctl's
// read goes, so the entry for it is not sent and nothing else is either.
func TestApplyTableSchema_DraftOnlyDeletionTakesNoDecision(t *testing.T) {
	_, mock := setupTableSchemaApplyEnvWithDetail(t, `{
  "confirmed": false, "created_at": "2026-07-09T10:00:00Z", "updated_at": "2026-07-11T07:00:00Z",
  "dataset_id": 42, "dataset_name": "orders",
  "diff_summary": {"total_fields": 2},
  "fields": {
    "amount":   {"action": "removed",
                 "current": {"type": "String", "args": [64], "is_nullable": true},
                 "new":     {"type": "String", "args": [64], "is_nullable": true, "is_deleted": true}},
    "currency": {"current": {"type": "String", "args": [3], "is_nullable": false}}
  },
  "migration_id": 91, "migration_model_version_id": 12, "settings_model_version_id": 7,
  "migration_state": "draft_with_current", "state": "draft"
}`)
	mock.RegisterHandler("PATCH", "/api/orgs/"+testOrgID+"/datasets/42/migrations",
		func(http.ResponseWriter, *http.Request) { t.Error("an unchanged apply must send nothing") })
	out, err := execApply(t, writeManifest(t, deleteAmount), "--yes")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, want := range []string{"column amount is already deleted", "table-schema/orders unchanged"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q; got:\n%s", want, out)
		}
	}
}

func TestApplyTableSchema_ServerUnaskedDecisionRefusalPassesThrough(t *testing.T) {
	_, mock := setupTableSchemaApplyEnv(t)
	msg := "Column amount is not deleted by this request, so it takes no column_deletions entry."
	registerSchemaPatch(t, mock, http.StatusUnprocessableEntity,
		`{"detail":{"msg":"`+msg+`","error_code":"ERR_VALIDATION","loc":["body","column_deletions","amount"]}}`)
	_, err := execApply(t, writeManifest(t, deleteAmount), "--yes")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Fatalf("exit = %d (%v), want 2", code, err)
	}
	if !strings.Contains(err.Error(), msg) || strings.Contains(err.Error(), "Re-read") {
		t.Errorf("want the server's message with no guidance; got:\n%v", err)
	}
}
