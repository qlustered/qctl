package diff

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

func TestDiffTableSchema_PreviewsEachDeletionsDecision(t *testing.T) {
	_, mock := newDiffTestEnv(t)
	registerSchemaDetail(mock)
	stdout, stderr, err := execDiff(t, writeSchemaManifest(t, diffDeleteAmount))
	if code := qerrors.GetExitCode(err); code != 1 || stderr != "" {
		t.Fatalf("want exit 1 and empty stderr: code %d, stderr %q, err %v", code, stderr, err)
	}
	for _, want := range []string{
		"amount:\n  is_deleted: - → true\n  deletion reason: \"sender stopped sending it\"\n" +
			"  future_files_policy: keep_out (copies load a later file without the column)\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout is missing %q; got:\n%s", want, stdout)
		}
	}
	_, body, found := strings.Cut(stdout, "request body:\n")
	if !found {
		t.Fatalf("diff did not print a request body:\n%s", stdout)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &got); err != nil {
		t.Fatalf("the printed body is not JSON: %q", body)
	}
	want := map[string]any{
		"settings_version_id": float64(7),
		"draft_version_id":    float64(12),
		"schema_overrides": map[string]any{
			"amount": map[string]any{"type": "String", "args": []any{float64(64)}, "is_nullable": true, "is_deleted": true},
		},
		"column_deletions": map[string]any{
			"amount": map[string]any{"reason": "sender stopped sending it", "future_files_policy": "keep_out"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("previewed body\n got: %#v\nwant: %#v", got, want)
	}
}

func TestDiffTableSchema_DeletionDecisionRefusalsExitTwo(t *testing.T) {
	head := "apiVersion: qluster.ai/v1\nkind: TableSchema\nmetadata: {id: 42}\nspec:\n  fields:\n"
	deleted := "    amount: {type: String, args: [64], is_nullable: true, is_deleted: true}\n"
	for name, manifest := range map[string]string{
		"missing":        head + deleted,
		"extra":          head + "    currency: {type: Text}\n  column_deletions:\n    currency: {reason: gone, future_files_policy: ask}\n",
		"invalid policy": head + deleted + "  column_deletions:\n    amount: {reason: gone, future_files_policy: drop}\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, mock := newDiffTestEnv(t)
			registerSchemaDetail(mock)
			_, _, err := execDiff(t, writeSchemaManifest(t, manifest))
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Errorf("exit = %d (%v), want 2", code, err)
			}
		})
	}
}

// A stored override that already deletes the column takes no decision: the
// body carries none, and the note says why the entry is not sent.
func TestDiffTableSchema_StoredDeletionTakesNoDecision(t *testing.T) {
	_, mock := newDiffTestEnv(t)
	registerSchemaDetail(mock)
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/datasets/42", func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(
			`{"id": 42, "settings_model": {"schema_overrides": {"amount": {"type": "String", "is_deleted": true}}}}`))
	})
	stdout, _, err := execDiff(t, writeSchemaManifest(t, diffDeleteAmount))
	if code := qerrors.GetExitCode(err); code != 1 {
		t.Fatalf("exit = %d (%v), want 1", code, err)
	}
	if strings.Contains(stdout, "column_deletions\":") || strings.Contains(stdout, "deletion reason") {
		t.Errorf("a stored deletion was given a decision:\n%s", stdout)
	}
	// apply prints its notes before the change list too.
	if note, change := strings.Index(stdout, "Note: spec.column_deletions.amount is not sent"), strings.Index(stdout, "amount:\n"); note < 0 || note > change {
		t.Errorf("want the note before the change list:\n%s", stdout)
	}
}
