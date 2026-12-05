package get

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

const senderNotesRoute = "/api/orgs/" + testOrgID + "/sender-notes-awaiting-review"

// senderNotesBody holds two notes, oldest first: one on a blocker whose keep
// is offered as a resolve and whose fix as a proposal, and one newer.
const senderNotesBody = `{"items":[
{"stored_item_id":970,"file_name":"oct.csv","data_source_model_id":7,"data_source_name":"Bolt Re",
 "dataset_id":42,"dataset_name":"orders","period_key":"2026-10","period_label":"Oct 2026",
 "item":{"alert_item_id":55,"row_id":1042,"severity":"blocker","reason":"premium is negative","open":true,"answered":true,
  "fields":[{"field_name":"premium","label":"Premium","value":"-10"}],"identifying_fields":[],"current_values":null,
  "excel_row":3,"held_by_change_proposal_id":null,"placeholder":null,
  "actions":[{"kind":"keep_as_is","action":"ignore_rule_for_row","mode":"resolve","reason_required":false},
             {"kind":"fix_value","action":"overwrite_value","mode":"propose","reason_required":false},
             {"kind":"note","action":null,"mode":"resolve","reason_required":false}],
  "answer":{"kind":"note","state":"note_open","note_text":"It is a refund","comment_thread_id":"0190bbbb-1111-2222-3333-444444444444",
   "created_at":"2026-10-03T10:00:00Z","answered_by":{"id":"11111111-1111-1111-1111-111111111111","email":"ann@broker.example","first_name":"Ann","last_name":"Lee"},
   "can_change":false,"pending_approval":false,"change_proposal_id":null,"decided_at":null,"decided_by":null,"decision_reason":null,
   "keep_reason":null,"last_reply_at":null,"last_reply_text":null,"proposed_values":null}}},
{"stored_item_id":971,"file_name":"nov.csv","data_source_model_id":8,"data_source_name":"Acme",
 "dataset_id":43,"dataset_name":"claims","period_key":null,"period_label":null,
 "item":{"alert_item_id":56,"row_id":7,"severity":"warning","reason":"date looks late","open":true,"answered":true,
  "fields":[],"identifying_fields":[],"current_values":null,"excel_row":null,"held_by_change_proposal_id":null,"placeholder":null,
  "actions":[{"kind":"keep_as_is","action":"ignore_rule_for_row","mode":"resolve","reason_required":false}],
  "answer":{"kind":"note","state":"note_open","note_text":"Late on purpose","comment_thread_id":"0190cccc-1111-2222-3333-444444444444",
   "created_at":"2026-11-03T10:00:00Z","answered_by":{"id":"22222222-2222-2222-2222-222222222222","email":"bo@acme.example","first_name":"","last_name":""},
   "can_change":false,"pending_approval":false,"change_proposal_id":null,"decided_at":null,"decided_by":null,"decision_reason":null,
   "keep_reason":null,"last_reply_at":null,"last_reply_text":null,"proposed_values":null}}}
]}`

func serveSenderNotes(t *testing.T, status int, body string) {
	t.Helper()
	mock := newTableSuggestionEnv(t)
	mock.RegisterHandler("GET", senderNotesRoute, func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, status, json.RawMessage(body))
	})
}

func TestGetSenderNotesTable(t *testing.T) {
	serveSenderNotes(t, http.StatusOK, senderNotesBody)
	out, stderr, err := runTableSuggestion(t, NewSenderNotesCommand())
	if err != nil {
		t.Fatalf("get sender-notes: %v\n%s", err, stderr)
	}
	for _, want := range []string{"ALERT-ID", "ROW-ID", "TABLE", "FILE", "PERIOD", "SENDER", "NOTE", "AGE",
		"55", "1042", "orders", "oct.csv", "Oct 2026", "Ann Lee", "It is a refund", "bo@acme.example", "Late on purpose"} {
		if !strings.Contains(out, want) {
			t.Errorf("table output missing %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "It is a refund") > strings.Index(out, "Late on purpose") {
		t.Errorf("notes must keep the response's oldest-first order:\n%s", out)
	}
	wantNext := "Next: qctl describe comment-thread 0190bbbb-1111-2222-3333-444444444444 --table-id 42   # read the oldest note\n" +
		"Next: qctl alert resolve 55 --action ignore_rule_for_row --row-id 1042 --comment-thread-id 0190bbbb-1111-2222-3333-444444444444   # keep the value as the note asks\n" +
		"Next: qctl alert propose 55 --action overwrite_value --dry-run   # fix the value as the note asks (as a change proposal); the manifest takes ids: [1042], comment_thread_id: 0190bbbb-1111-2222-3333-444444444444\n"
	if !strings.HasSuffix(stderr, wantNext) {
		t.Errorf("stderr must end with the oldest note's Next lines\nwant suffix:\n%s\ngot:\n%s", wantNext, stderr)
	}
	if strings.Contains(stderr, "0190cccc") {
		t.Errorf("Next lines must be for the oldest note only:\n%s", stderr)
	}
}

func TestGetSenderNotesColumns(t *testing.T) {
	serveSenderNotes(t, http.StatusOK, senderNotesBody)
	out, _, err := runTableSuggestion(t, NewSenderNotesCommand(), "--columns", "alert_id,fields,keep,fix,thread,period_key,cloud_source")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"premium=-10", "resolve", "propose", "0190bbbb-1111-2222-3333-444444444444", "2026-10", "Bolt Re"} {
		if !strings.Contains(out, want) {
			t.Errorf("--columns output missing %q:\n%s", want, out)
		}
	}
}

func TestGetSenderNotesStructuredOutput(t *testing.T) {
	serveSenderNotes(t, http.StatusOK, senderNotesBody)
	out, stderr, err := runTableSuggestion(t, NewSenderNotesCommand(), "-o", "name")
	if err != nil {
		t.Fatal(err)
	}
	if want := "comment-thread/0190bbbb-1111-2222-3333-444444444444\ncomment-thread/0190cccc-1111-2222-3333-444444444444\n"; out != want {
		t.Errorf("-o name = %q, want %q", out, want)
	}
	if strings.Contains(stderr, "Next:") {
		t.Errorf("-o name must print no Next lines:\n%s", stderr)
	}
	out, stderr, err = runTableSuggestion(t, NewSenderNotesCommand(), "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &raw); err != nil || len(raw.Items) != 2 || raw.Items[0]["item"] == nil {
		t.Errorf("-o json must carry the response with each card: %v\n%s", err, out)
	}
	if strings.Contains(stderr, "Next:") {
		t.Errorf("-o json must print no Next lines:\n%s", stderr)
	}
}

func TestGetSenderNotesEmpty(t *testing.T) {
	serveSenderNotes(t, http.StatusOK, `{"items":[]}`)
	out, stderr, err := runTableSuggestion(t, NewSenderNotesCommand())
	if err != nil {
		t.Fatal(err)
	}
	if out != "" || !strings.Contains(stderr, "sender notes awaiting your review") || strings.Contains(stderr, "Next:") {
		t.Errorf("empty list: stdout %q, stderr %q", out, stderr)
	}
}

func TestGetSenderNotesExternalCallerExitsFour(t *testing.T) {
	serveSenderNotes(t, http.StatusForbidden, `{"detail":{"msg":"Only members of the organization can read the senders' answers."}}`)
	_, _, err := runTableSuggestion(t, NewSenderNotesCommand())
	if code := qerrors.GetExitCode(err); err == nil || code != qerrors.ExitUnauthorized {
		t.Fatalf("want exit %d, got %v (exit %d)", qerrors.ExitUnauthorized, err, code)
	}
}

func TestGetSenderNotesRefusesAnUnknownColumn(t *testing.T) {
	serveSenderNotes(t, http.StatusOK, senderNotesBody)
	_, _, err := runTableSuggestion(t, NewSenderNotesCommand(), "--columns", "nope")
	if code := qerrors.GetExitCode(err); err == nil || code != qerrors.ExitBadUsage {
		t.Errorf("--columns nope: want exit %d, got %v (exit %d)", qerrors.ExitBadUsage, err, code)
	}
}
