package change_proposal_test

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
)

func TestAlertProposeFileIDPayload(t *testing.T) {
	manifest := writeFile(t, `apiVersion: qluster.ai/v1
kind: AlertResolution
metadata:
  id: "9"
spec:
  action: trash_file
  stored_item_id: 6
  comment: duplicate upload
`)
	for _, tc := range []struct {
		name   string
		args   []string
		fileID *int
		draft  bool
	}{
		{name: "all files", args: []string{"9", "--action", "trash_file", "--comment", "duplicate upload"}},
		{name: "one file", args: []string{"9", "--action", "trash_file", "--file-id", "6", "--comment", "duplicate upload"}, fileID: intPtr(6)},
		{name: "one file draft", args: []string{"9", "--action", "trash_file", "--file-id", "6", "--comment", "duplicate upload", "--draft"}, fileID: intPtr(6), draft: true},
		{name: "manifest", args: []string{"-f", manifest}, fileID: intPtr(6)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := newEnv(t)
			serveJSON(mock, "GET", alertURL, http.StatusOK, issueAlert(api.AlertActionTrashFile))
			p := proposal(api.ChangeProposalStatePendingReview, 1)
			if tc.draft {
				p.State = api.ChangeProposalStateDraft
			}
			action := api.AlertActionTrashFile
			comment := "duplicate upload"
			want := asJSON(t, api.AlertResolveSchema{Action: &action, StoredItemID: tc.fileID, Comment: &comment})
			p.Payload = want
			got := captureJSON(mock, "POST", proposalsURL, http.StatusCreated, p)

			_, _, err := run(t, append([]string{"alert", "propose"}, tc.args...)...)
			if err != nil {
				t.Fatalf("propose: %v", err)
			}
			if !reflect.DeepEqual((*got)["payload"], interface{}(want)) {
				t.Errorf("payload = %v, want %v", (*got)["payload"], want)
			}
			if (*got)["operation"] != "alert_resolve" || (*got)["alert_item_id"] != float64(9) || (*got)["submit"] != !tc.draft {
				t.Errorf("create body = %v", *got)
			}
			if n := countRequests(mock, "POST"); n != 1 {
				t.Errorf("%d POSTs, want only the proposal create", n)
			}
		})
	}
}

func TestAlertProposeFileIDRefusalsCostNoRequest(t *testing.T) {
	manifest := writeFile(t, mapValueDoc)
	for name, args := range map[string][]string{
		"an action that takes no file": {"9", "--action", "ignore_issue_for_value", "--file-id", "6"},
		"with --dry-run":               {"9", "--action", "trash_file", "--file-id", "6", "--dry-run"},
		"with -f":                      {"-f", manifest, "--file-id", "6"},
		"zero id":                      {"9", "--action", "trash_file", "--file-id", "0"},
		"negative id":                  {"9", "--action", "trash_file", "--file-id", "-1"},
	} {
		t.Run(name, func(t *testing.T) {
			mock := newEnv(t)
			_, _, err := run(t, append([]string{"alert", "propose"}, args...)...)
			wantExit(t, err, qerrors.ExitBadUsage)
			if err == nil || !strings.Contains(err.Error(), "--file-id") {
				t.Errorf("error = %v, want a --file-id explanation", err)
			}
			if requests := mock.Requests(); len(requests) != 0 {
				t.Errorf("requests = %v, want none", requests)
			}
		})
	}
}

// A keep proposed on a sender's note carries the note's thread in the payload.
func TestAlertProposeFileCarriesCommentThreadID(t *testing.T) {
	manifest := writeFile(t, `apiVersion: qluster.ai/v1
kind: AlertResolution
metadata:
  id: "9"
spec:
  action: ignore_rule_for_row
  ids: [1042]
  comment_thread_id: 0190bbbb-1111-2222-3333-444444444444
`)
	mock := newEnv(t)
	serveJSON(mock, "GET", alertURL, http.StatusOK, issueAlert(api.AlertActionIgnoreRuleForRow))
	p := proposal(api.ChangeProposalStatePendingReview, 1)
	action := api.AlertActionIgnoreRuleForRow
	ids := []int{1042}
	thread := uuid.MustParse("0190bbbb-1111-2222-3333-444444444444")
	want := asJSON(t, api.AlertResolveSchema{Action: &action, Ids: &ids, CommentThreadID: &thread})
	p.Payload = want
	got := captureJSON(mock, "POST", proposalsURL, http.StatusCreated, p)

	if _, _, err := run(t, "alert", "propose", "-f", manifest); err != nil {
		t.Fatalf("propose: %v", err)
	}
	if !reflect.DeepEqual((*got)["payload"], interface{}(want)) {
		t.Errorf("payload = %v, want %v", (*got)["payload"], want)
	}
}

// deleteRowDoc proposes deleting rows 1042 and 7 of alert 9 with a reason and
// the sender's note it follows.
const deleteRowDoc = `apiVersion: qluster.ai/v1
kind: AlertResolution
metadata:
  id: "9"
spec:
  action: delete_row
  ids: [1042, 7]
  reason: sent twice
  comment_thread_id: 0190bbbb-1111-2222-3333-444444444444
`

// A delete_row proposal stores the resolve body, ids, reason and thread
// included, and proposing it runs on a protected context without --context:
// nothing is deleted until an approver approves it.
func TestAlertProposeFileCarriesDeleteRowFields(t *testing.T) {
	requireNonTTY(t)
	manifest := writeFile(t, deleteRowDoc)
	mock := newEnv(t)
	serveJSON(mock, "GET", alertURL, http.StatusOK, issueAlert(api.AlertActionDeleteRow))
	p := proposal(api.ChangeProposalStatePendingReview, 1)
	action := api.AlertActionDeleteRow
	ids := []int{1042, 7}
	reason := "sent twice"
	thread := uuid.MustParse("0190bbbb-1111-2222-3333-444444444444")
	want := asJSON(t, api.AlertResolveSchema{Action: &action, Ids: &ids, Reason: &reason, CommentThreadID: &thread})
	p.Payload = want
	got := captureJSON(mock, "POST", proposalsURL, http.StatusCreated, p)
	protectCurrentContext(t)

	if _, _, err := run(t, "alert", "propose", "-f", manifest); err != nil {
		t.Fatalf("propose on a protected context: %v", err)
	}
	if !reflect.DeepEqual((*got)["payload"], interface{}(want)) {
		t.Errorf("payload = %v, want %v", (*got)["payload"], want)
	}
	if n := countRequests(mock, "POST"); n != 1 {
		t.Errorf("%d POSTs, want only the proposal create", n)
	}
}

// A row-scoped 409 CHANGE_PROPOSAL_ACTIVE answering a delete_row proposal
// exits 2 naming the holder and the held rows.
func TestAlertProposeDeleteRowAgainstHeldRows(t *testing.T) {
	mock := newEnv(t)
	serveJSON(mock, "GET", alertURL, http.StatusOK, issueAlert(api.AlertActionDeleteRow))
	serveJSON(mock, "POST", proposalsURL, http.StatusConflict, apiError("CHANGE_PROPOSAL_ACTIVE", "These rows are held.",
		map[string]interface{}{"active_change_proposal_ids": []string{holderID}, "alert_item_ids": []int{9}, "row_ids": []int{7}}))
	_, _, err := run(t, "alert", "propose", "-f", writeFile(t, deleteRowDoc))
	wantExit(t, err, qerrors.ExitBadUsage)
	for _, want := range []string{"qctl describe change-proposal " + holderID, "or its rows 7"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err, want)
		}
	}
}
