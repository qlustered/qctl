package stored_items

import (
	"bytes"
	"net/http"
	"testing"
	"time"

	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

const fileChangesPath = "/api/orgs/" + siOrgID + "/stored-items/412/changes"

// fileChangesBody is an atlas-shaped preview: schema field order, compact
// separators, raw UTF-8 masks and explicit nulls.
const fileChangesBody = `{"kind":"preview","computed_at":"2026-12-14T09:30:00.123456Z","replaced_stored_item_id":398,` +
	`"key_columns":["policy_id"],"added_count":0,"removed_count":0,"changed_count":1,"unchanged_count":7,` +
	`"conflict_cell_count":1,"detail_limit":1000,"added":[],"removed":[],` +
	`"changed":[{"key":{"policy_id":"•••••0003"},"cells":[{"field_name":"status","old_value":"active",` +
	`"new_value":null,"is_conflict":true}]}],"findings":null}`

func TestGetFileChanges_DecodesAndKeepsTheBodyAsSent(t *testing.T) {
	c, mock := newSIClient(t)
	mock.RegisterHandler(http.MethodGet, fileChangesPath, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(fileChangesBody))
	})

	changes, raw, err := c.GetFileChanges("tok", 412)
	if err != nil {
		t.Fatalf("GetFileChanges: %v", err)
	}
	if !bytes.Equal(raw, []byte(fileChangesBody)) {
		t.Errorf("raw body =\n%s\nwant it verbatim:\n%s", raw, fileChangesBody)
	}
	if changes.Kind != FileChangesKindPreview || changes.ReplacedStoredItemID == nil || *changes.ReplacedStoredItemID != 398 ||
		changes.ChangedCount != 1 || changes.UnchangedCount != 7 || changes.DetailLimit != 1000 || changes.Findings != nil {
		t.Errorf("changes = %+v", changes)
	}
	if want := time.Date(2026, 12, 14, 9, 30, 0, 123456000, time.UTC); !changes.ComputedAt.Equal(want) {
		t.Errorf("computed_at = %v, want %v", changes.ComputedAt, want)
	}
	if len(changes.Changed) != 1 || changes.Changed[0].Cells == nil || len(*changes.Changed[0].Cells) != 1 {
		t.Fatalf("changed = %+v, want one key with one cell", changes.Changed)
	}
	if key := changes.Changed[0].Key["policy_id"]; key == nil || *key != "•••••0003" {
		t.Errorf("key = %v, want the mask as sent", changes.Changed[0].Key)
	}
	cell := (*changes.Changed[0].Cells)[0]
	if cell.FieldName != "status" || cell.OldValue == nil || *cell.OldValue != "active" || cell.NewValue != nil ||
		cell.IsConflict == nil || !*cell.IsConflict {
		t.Errorf("cell = %+v, want status active -> null, a conflict", cell)
	}
}

func TestGetFileChanges_ErrorStatusesKeepTheirExitCodes(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   int
	}{
		{http.StatusNotFound, qerrors.ExitNotFound},
		{http.StatusForbidden, qerrors.ExitUnauthorized},
	} {
		c, mock := newSIClient(t)
		mock.RegisterHandler(http.MethodGet, fileChangesPath, func(w http.ResponseWriter, _ *http.Request) {
			testutil.RespondError(w, tc.status, "nope")
		})
		changes, raw, err := c.GetFileChanges("tok", 412)
		if code := qerrors.GetExitCode(err); code != tc.want {
			t.Errorf("status %d: exit code = %d, want %d (err %v)", tc.status, code, tc.want, err)
		}
		if changes != nil || raw != nil {
			t.Errorf("status %d: returned %+v and %q alongside the error", tc.status, changes, raw)
		}
	}
}
