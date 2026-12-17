package datasets

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"gopkg.in/yaml.v3"
)

func TestCheckColumnDeletionReason(t *testing.T) {
	for name, tc := range map[string]struct {
		reason string
		ok     bool
	}{
		"a reason":                   {"sender stopped sending fax", true},
		"empty":                      {"", false},
		"only whitespace":            {" \t\n ", false},
		"at the limit, multi-byte":   {strings.Repeat("é", ColumnDeletionReasonMaxLength), true},
		"past the limit, multi-byte": {strings.Repeat("é", ColumnDeletionReasonMaxLength+1), false},
		// The server counts the limit before it strips, so padding counts.
		"past the limit with padding": {" " + strings.Repeat("a", ColumnDeletionReasonMaxLength), false},
	} {
		err := CheckColumnDeletionReason("spec.column_deletions.fax.reason", tc.reason)
		if tc.ok && err != nil {
			t.Errorf("%s: refused: %v", name, err)
		}
		if !tc.ok && qerrors.GetExitCode(err) != qerrors.ExitBadUsage {
			t.Errorf("%s: exit = %d (%v), want 2", name, qerrors.GetExitCode(err), err)
		}
	}
}

func TestCheckFutureFilesPolicy(t *testing.T) {
	for _, policy := range api.EnumValues[api.FutureFilesPolicy]() {
		if err := CheckFutureFilesPolicy("future_files_policy", policy); err != nil {
			t.Errorf("%s refused: %v", policy, err)
		}
	}
	err := CheckFutureFilesPolicy("future_files_policy", "drop")
	if qerrors.GetExitCode(err) != qerrors.ExitBadUsage {
		t.Fatalf("exit = %d (%v), want 2", qerrors.GetExitCode(err), err)
	}
	for _, policy := range api.EnumValues[api.FutureFilesPolicy]() {
		if !strings.Contains(err.Error(), policy) {
			t.Errorf("error %v does not name %s", err, policy)
		}
	}
}

// schemaManifest is a TableSchema document for table 42 with spec.fields
// body fields and, when deletions is not empty, spec.column_deletions body
// deletions. Both are indented four spaces.
func schemaManifest(fields, deletions string) string {
	doc := "apiVersion: qluster.ai/v1\nkind: TableSchema\nmetadata: {id: 42}\nspec:\n  fields:\n" + fields
	if deletions != "" {
		doc += "  column_deletions:\n" + deletions
	}
	return doc
}

// planDeletions parses doc and plans it against schemaDetailFixture with
// storedDeleted and no key columns.
func planDeletions(t *testing.T, doc string, storedDeleted map[string]bool) (
	map[string]any, []SchemaFieldChange, map[string]api.ColumnDeletionDecision, []string, error) {
	t.Helper()
	return planDeletionsWithKeys(t, doc, storedDeleted, nil)
}

// planDeletionsWithKeys is planDeletions with the table's key columns.
func planDeletionsWithKeys(t *testing.T, doc string, storedDeleted map[string]bool, keyColumns []string) (
	map[string]any, []SchemaFieldChange, map[string]api.ColumnDeletionDecision, []string, error) {
	t.Helper()
	m, err := ParseTableSchemaManifest([]byte(doc), "f.yaml")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	overrides, changes, err := BuildSchemaOverrides(schemaDetailFixture(), m.Spec, "f.yaml")
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	send, notes, err := PlanColumnDeletions(changes, m.Spec.ColumnDeletions, storedDeleted, keyColumns, "f.yaml")
	return overrides, changes, send, notes, err
}

func TestPlanColumnDeletions_SendsEachFreshDeletionsDecision(t *testing.T) {
	doc := schemaManifest(
		"    amount: {type: String, args: [64], is_deleted: true}\n"+
			"    currency: {type: String, args: [3], is_deleted: true}\n",
		"    amount: {reason: sender stopped sending it, future_files_policy: keep_out}\n"+
			"    currency: {reason: \"  moved to its own table  \", future_files_policy: ask}\n")
	overrides, changes, send, notes, err := planDeletions(t, doc, nil)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(notes) != 0 {
		t.Errorf("notes = %q, want none", notes)
	}
	raw, err := json.Marshal(SchemaPatchBody(schemaDetailFixture(), overrides, send))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"settings_version_id": float64(7),
		"draft_version_id":    float64(12),
		"schema_overrides": map[string]any{
			"amount": map[string]any{"type": "String", "args": []any{float64(64)}, "is_nullable": true,
				"display_decimals": float64(0), "is_deleted": true},
			"currency": map[string]any{"type": "String", "args": []any{float64(3)}, "is_nullable": false, "is_deleted": true},
		},
		// The reason is sent as written; the server strips it.
		"column_deletions": map[string]any{
			"amount":   map[string]any{"reason": "sender stopped sending it", "future_files_policy": "keep_out"},
			"currency": map[string]any{"reason": "  moved to its own table  ", "future_files_policy": "ask"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("body\n got: %#v\nwant: %#v", got, want)
	}
	text := FormatSchemaFieldChanges(changes, "")
	for _, line := range []string{
		"  deletion reason: \"sender stopped sending it\"\n",
		"  future_files_policy: keep_out (copies load a later file without the column)\n",
		"  future_files_policy: ask (copies hold a later file with data in the column for a decision)\n",
	} {
		if !strings.Contains(text, line) {
			t.Errorf("change list lacks %q:\n%s", line, text)
		}
	}
}

func TestPlanColumnDeletions_AlreadyDeletedTakesNoDecision(t *testing.T) {
	t.Run("deleted in the schema", func(t *testing.T) {
		doc := schemaManifest("    legacy: {type: String, args: [10], is_nullable: true, is_deleted: true}\n",
			"    legacy: {reason: gone, future_files_policy: ask}\n")
		overrides, _, send, notes, err := planDeletions(t, doc, nil)
		if err != nil {
			t.Fatalf("plan: %v", err)
		}
		if len(overrides) != 0 || len(send) != 0 {
			t.Errorf("overrides = %v, decisions = %v; want neither", overrides, send)
		}
		if len(notes) != 1 || !strings.Contains(notes[0], "legacy is already deleted") {
			t.Errorf("notes = %q, want one naming legacy", notes)
		}
	})
	t.Run("deleted by a stored override", func(t *testing.T) {
		doc := schemaManifest("    amount: {type: String, args: [64], is_deleted: true}\n",
			"    amount: {reason: gone, future_files_policy: keep_out}\n")
		overrides, changes, send, notes, err := planDeletions(t, doc, map[string]bool{"amount": true})
		if err != nil {
			t.Fatalf("plan: %v", err)
		}
		if overrides["amount"] == nil || len(send) != 0 || changes[0].Deletion != nil {
			t.Errorf("overrides = %v, decisions = %v; want the override and no decision", overrides, send)
		}
		if body := SchemaPatchBody(schemaDetailFixture(), overrides, send); body["column_deletions"] != nil {
			t.Errorf("body carries column_deletions: %v", body)
		}
		if len(notes) != 1 || !strings.Contains(notes[0], "amount is already deleted") {
			t.Errorf("notes = %q, want one naming amount", notes)
		}
	})
	t.Run("stored override, no entry", func(t *testing.T) {
		doc := schemaManifest("    amount: {type: String, args: [64], is_deleted: true}\n", "")
		if _, _, _, _, err := planDeletions(t, doc, map[string]bool{"amount": true}); err != nil {
			t.Errorf("refused: %v", err)
		}
	})
}

func TestPlanColumnDeletions_RefusesEveryFreshDeletionWithoutADecision(t *testing.T) {
	doc := schemaManifest(
		"    amount: {type: String, args: [64], is_deleted: true}\n"+
			"    currency: {type: String, args: [3], is_deleted: true}\n"+
			"    id: {type: Integer, is_deleted: true}\n",
		"    currency: {reason: gone, future_files_policy: ask}\n")
	_, _, _, _, err := planDeletions(t, doc, nil)
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Fatalf("exit = %d (%v), want 2", code, err)
	}
	if !strings.Contains(err.Error(), "deleting column amount, id (f.yaml)") {
		t.Errorf("error does not name amount and id: %v", err)
	}
}

func TestPlanColumnDeletions_KeyColumnGoesOutWithoutADecision(t *testing.T) {
	doc := schemaManifest(
		"    id: {type: Integer, is_deleted: true}\n"+
			"    amount: {type: String, args: [64], is_deleted: true}\n",
		"    amount: {reason: gone, future_files_policy: ask}\n")
	overrides, _, send, _, err := planDeletionsWithKeys(t, doc, nil, []string{"id"})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if overrides["id"] == nil || len(send) != 1 || send["amount"].Reason != "gone" {
		t.Errorf("overrides = %v, decisions = %v; want id sent without one and amount with its own", overrides, send)
	}
	doc = schemaManifest("    id: {type: Integer, is_deleted: true}\n    currency: {type: String, args: [3], is_deleted: true}\n", "")
	_, _, _, _, err = planDeletionsWithKeys(t, doc, nil, []string{"id"})
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage || !strings.Contains(err.Error(), "deleting column currency (f.yaml)") {
		t.Errorf("want exit 2 naming currency alone; got %d: %v", code, err)
	}
}

func TestPlanColumnDeletions_UnrelatedEditSendsNoDecisions(t *testing.T) {
	overrides, _, send, notes, err := planDeletions(t, schemaManifest("    amount: {type: Decimal, args: [12, 2]}\n", ""), nil)
	if err != nil || len(send) != 0 || len(notes) != 0 {
		t.Fatalf("send = %v, notes = %q, err = %v", send, notes, err)
	}
	if body := SchemaPatchBody(schemaDetailFixture(), overrides, send); body["column_deletions"] != nil {
		t.Errorf("body carries column_deletions: %v", body)
	}
}

func TestSchemaPatchBody_ColumnDeletionsBesideEachMigrationState(t *testing.T) {
	deletions := map[string]api.ColumnDeletionDecision{"amount": {Reason: "r", FutureFilesPolicy: api.FutureFilesPolicyAsk}}
	overrides := map[string]any{"amount": map[string]any{"type": "String", "is_deleted": true}}
	for state, wantDraft := range map[api.MigrationRelativeState]bool{api.CurrentOnly: false, api.DraftWithCurrent: true} {
		detail := schemaDetailFixture()
		detail.MigrationState = state
		body := SchemaPatchBody(detail, overrides, deletions)
		if _, ok := body["draft_version_id"]; ok != wantDraft {
			t.Errorf("%s: draft_version_id present = %t, want %t", state, ok, wantDraft)
		}
		if !reflect.DeepEqual(body["column_deletions"], deletions) {
			t.Errorf("%s: column_deletions = %v", state, body["column_deletions"])
		}
	}
}

func TestParseTableSchemaManifest_ColumnDeletionRefusals(t *testing.T) {
	deleted := "    amount: {type: String, is_deleted: true}\n"
	for name, doc := range map[string]string{
		"null entry":             schemaManifest(deleted, "    amount: null\n"),
		"no reason":              schemaManifest(deleted, "    amount: {future_files_policy: ask}\n"),
		"no policy":              schemaManifest(deleted, "    amount: {reason: gone}\n"),
		"blank reason":           schemaManifest(deleted, "    amount: {reason: \"  \", future_files_policy: ask}\n"),
		"overlong reason":        schemaManifest(deleted, "    amount: {reason: "+strings.Repeat("x", ColumnDeletionReasonMaxLength+1)+", future_files_policy: ask}\n"),
		"invalid policy":         schemaManifest(deleted, "    amount: {reason: gone, future_files_policy: drop}\n"),
		"unknown key":            schemaManifest(deleted, "    amount: {reason: gone, future_files_policy: ask, when: now}\n"),
		"no block":               schemaManifest(deleted, "    currency: {reason: gone, future_files_policy: ask}\n"),
		"null block":             schemaManifest("    amount: null\n", "    amount: {reason: gone, future_files_policy: ask}\n"),
		"block deletes nothing":  schemaManifest("    amount: {type: String}\n", "    amount: {reason: gone, future_files_policy: ask}\n"),
		"block restores the col": schemaManifest("    amount: {type: String, is_deleted: false}\n", "    amount: {reason: gone, future_files_policy: ask}\n"),
	} {
		_, err := ParseTableSchemaManifest([]byte(doc), "f.yaml")
		if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
			t.Errorf("%s: exit = %d (%v), want 2", name, code, err)
		}
	}
}

func TestSchemaDetailToManifest_EmitsNoColumnDeletions(t *testing.T) {
	emitted, err := yaml.Marshal(SchemaDetailToManifest(schemaDetailFixture()))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(emitted), "column_deletions") {
		t.Errorf("emitted manifest carries column_deletions:\n%s", emitted)
	}
}

func TestStoredDeletedColumns(t *testing.T) {
	yes, no := true, false
	ds := &DatasetFull{}
	ds.SettingsModel.SchemaOverrides = &map[string]api.OverridableFieldDetailDict{
		"fax": {IsDeleted: &yes}, "pager": {IsDeleted: &no}, "amount": {},
	}
	if got := StoredDeletedColumns(ds); !reflect.DeepEqual(got, map[string]bool{"fax": true}) {
		t.Errorf("StoredDeletedColumns = %v, want fax only", got)
	}
	if got := StoredDeletedColumns(&DatasetFull{}); len(got) != 0 {
		t.Errorf("no overrides: %v", got)
	}
}
