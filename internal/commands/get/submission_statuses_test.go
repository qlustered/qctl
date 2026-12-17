package get

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/config"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
	"github.com/spf13/cobra"
)

const (
	submissionSeriesID   = "11111111-2222-4333-8444-555555555555"
	submissionOrgPrefix  = "/api/orgs/" + testOrgID
	submissionBoardPath  = submissionOrgPrefix + "/table-series/" + submissionSeriesID + "/submissions"
	submissionIntakePath = submissionOrgPrefix + "/data-sources/42/submissions"
	submissionCountsPath = submissionOrgPrefix + "/submissions/series"
	submissionSeriesPath = submissionOrgPrefix + "/table-series"
)

const submissionCountsJSON = `{"expected":0,"late":1,"on_hold":1,"received_not_loaded":0,"received":1,"clean":1,"nil":0,"waived":0,"total":4}`

const submissionLateRow = `{"change_proposals_awaiting_review":0,"sender_notes_awaiting_review":0,"first_awaiting_review":null,"data_source_model_id":42,"period_key":"2026-09","period_start":"2026-09-01","period_end":"2026-09-30",
 "dataset_id":7,"status":"expected","is_locked":false,"pending_file":null,"not_loaded_file":null,"declaration":null,
 "broker_name":"Acme Brokers","board_status":"late","broker_due":"2026-10-10","days_late":6,
 "last_reminded_at":"2026-10-12T09:00:00Z","latest_file":null,"loaded_file":null,"file_count":0,"bad_row_count":null,
 "issues_report_sent_at":null,"issues_report_waiting_reason":null,"issues_report_target":null,"waiting_file":null}`

const submissionHeldRow = `{"change_proposals_awaiting_review":0,"sender_notes_awaiting_review":1,"first_awaiting_review":{"kind":"note","created_at":"2026-10-06T08:00:00Z","change_proposal_id":null,"stored_item_id":900,"comment_thread_id":"eeeeeeee-ffff-4000-8111-222222222222"},"data_source_model_id":43,"period_key":"2026-09","period_start":"2026-09-01","period_end":"2026-09-30",
 "dataset_id":7,"status":"received_not_loaded","is_locked":false,
 "pending_file":null,"not_loaded_file":{"stored_item_id":901,"file_name":"held.csv","created_at":"2026-10-03T08:00:00Z","alert_item_id":812,
  "fix_owner":"broker_file","is_on_hold":true,"hold_reasons":["row_drop","period_mismatch"],"channel":"email","sender":null,
  "sender_ask":{"asked_at":"2026-10-04T08:00:00Z","email":"ops@bolt.example","user_id":"bbbbbbbb-cccc-4ddd-8eee-ffffffffffff"},"waiting_on":"broker"},
 "declaration":null,"broker_name":"Bolt Re","board_status":"on_hold","broker_due":"2026-10-15","days_late":1,
 "last_reminded_at":null,"latest_file":{"stored_item_id":901,"file_name":"held.csv","created_at":"2026-10-03T08:00:00Z","channel":"email","sender":null},
 "loaded_file":null,"file_count":2,"bad_row_count":null,"issues_report_sent_at":null,"issues_report_waiting_reason":null,
 "issues_report_target":null,"waiting_file":null}`

// submissionDeltaLoadedFile is submissionPendingRow's loaded file.
const submissionDeltaLoadedFile = `{"stored_item_id":902,"file_name":"delta-sept.csv","created_at":"2026-10-02T08:00:00Z","channel":"email",
  "sender":{"id":"dddddddd-eeee-4fff-8000-333333333333","email":"ops@delta.example","first_name":"Dana","last_name":"Delta"}}`

// submissionPendingRow is a loaded file followed by a newer one held before
// loading: latest_file and pending_file are the held file, while loaded_file,
// the report target and the report fields stay on the loaded one.
const submissionPendingRow = `{"change_proposals_awaiting_review":0,"sender_notes_awaiting_review":0,"first_awaiting_review":null,"data_source_model_id":45,"period_key":"2026-09","period_start":"2026-09-01","period_end":"2026-09-30",
 "dataset_id":7,"status":"received","is_locked":false,"not_loaded_file":null,"declaration":null,
 "pending_file":{"stored_item_id":903,"file_name":"delta-sept-v2.csv","created_at":"2026-10-06T08:00:00Z","alert_item_id":814,
  "fix_owner":"mga","is_on_hold":true,"hold_reasons":["row_drop"],"channel":"portal",
  "sender":{"id":"dddddddd-eeee-4fff-8000-333333333333","email":"ops@delta.example","first_name":"Dana","last_name":"Delta"},
  "sender_ask":null,"waiting_on":"you"},
 "broker_name":"Delta Re","board_status":"received","broker_due":"2026-10-10","days_late":null,"last_reminded_at":null,
 "latest_file":{"stored_item_id":903,"file_name":"delta-sept-v2.csv","created_at":"2026-10-06T08:00:00Z","channel":"portal",
  "sender":{"id":"dddddddd-eeee-4fff-8000-333333333333","email":"ops@delta.example","first_name":"Dana","last_name":"Delta"}},
 "loaded_file":` + submissionDeltaLoadedFile + `,
 "file_count":2,"bad_row_count":2,"issues_report_sent_at":null,"issues_report_waiting_reason":"approval_required",
 "issues_report_target":{"stored_item_id":902,"file_name":"delta-sept.csv","broker_fixable_row_count":2,
  "recipient":{"id":"dddddddd-eeee-4fff-8000-333333333333","email":"ops@delta.example","first_name":"Dana","last_name":"Delta"},
  "recipient_refusal":null,"report_refusal":null},"waiting_file":null}`

const submissionCleanRow = `{"change_proposals_awaiting_review":0,"sender_notes_awaiting_review":0,"first_awaiting_review":null,"data_source_model_id":44,"period_key":"2026-09","period_start":"2026-09-01","period_end":"2026-09-30",
 "dataset_id":7,"status":"clean","is_locked":false,"pending_file":null,"not_loaded_file":null,"declaration":null,
 "broker_name":"Cove Partners","board_status":"clean","broker_due":"2026-10-10","days_late":null,
 "last_reminded_at":null,"latest_file":{"stored_item_id":951,"file_name":"cove-sept-resend.csv","created_at":"2026-10-04T08:00:00Z","channel":"email",
  "sender":{"id":"cccccccc-dddd-4eee-8fff-000000000000","email":"files@cove.example","first_name":"Cora","last_name":"Vale"}},
 "loaded_file":{"stored_item_id":950,"file_name":"cove-sept.csv","created_at":"2026-10-02T08:00:00Z","channel":"email",
  "sender":{"id":"cccccccc-dddd-4eee-8fff-000000000000","email":"files@cove.example","first_name":"Cora","last_name":"Vale"}},
 "file_count":2,"bad_row_count":0,"issues_report_sent_at":"2026-10-02T09:00:00Z","issues_report_waiting_reason":null,
 "issues_report_target":{"stored_item_id":950,"file_name":"cove-sept.csv","broker_fixable_row_count":0,
  "recipient":{"id":"cccccccc-dddd-4eee-8fff-000000000000","email":"files@cove.example","first_name":"Cora","last_name":"Vale"},
  "recipient_refusal":null,"report_refusal":null},"waiting_file":null}`

var submissionBoardJSON = `{"series_id":"` + submissionSeriesID + `","series_name":"Monthly bordereau","frequency":"monthly",
 "files_waiting_for_period":[{"stored_item_id":970,"file_name":"which-month.csv","created_at":"2026-10-05T08:00:00Z",
  "data_source_model_id":43,"broker_name":"Bolt Re","sender":null,"alert_item_id":813,"reason":"no_period_in_name",
  "asked_user":null,"asked_at":null,"offered_period_keys":[],"waiting_on":"you"}],
 "period_key":"2026-09","period_start":"2026-09-01","period_end":"2026-09-30","broker_due":"2026-10-10",
 "mga_deadline":"2026-10-20","is_locked":true,"counts":` + submissionCountsJSON + `,
 "rows":[` + submissionLateRow + `,` + submissionHeldRow + `,` + submissionPendingRow + `,` + submissionCleanRow + `],
 "open_files":[{"stored_item_id":960,"file_name":"acme-oct.csv","created_at":"2026-11-02T08:00:00Z","alert_item_id":null,
  "fix_owner":null,"is_on_hold":false,"hold_reasons":[],"channel":"portal","sender":null,"sender_ask":null,
  "data_source_model_id":42,"broker_name":"Acme Brokers","period_key":"2026-10","waiting_on":"qluster"}],
 "change_proposals_awaiting_review":2,
 "deliverables":[{"deliverable_id":"dddddddd-eeee-4fff-8000-111111111111","name":"Monthly bordereau pack","receiver_label":"Lloyd's",
  "due":"2026-10-23","at_risk":"2026-10-20","state":"signed_off","signed_off_run_id":31,"signed_off_at":"2026-10-21T10:00:00Z",
  "current_run_id":31,"ready_for_my_sign_off":false},
 {"deliverable_id":"dddddddd-eeee-4fff-8000-222222222222","name":"Claims pack","receiver_label":"",
  "due":"2026-10-23","at_risk":"2026-10-20","state":"at_risk","signed_off_run_id":null,"signed_off_at":null,
  "current_run_id":44,"ready_for_my_sign_off":true}]}`

const submissionIntakeJSON = `[` +
	`{"is_default_period":true,"change_proposals_awaiting_review":1,"sender_notes_awaiting_review":0,"first_awaiting_review":{"kind":"change_proposal","created_at":"2026-11-03T08:00:00Z","change_proposal_id":"ffffffff-0000-4111-8222-333333333333","stored_item_id":null,"comment_thread_id":null},"data_source_model_id":42,"period_key":"2026-10","period_start":"2026-10-01","period_end":"2026-10-31",
 "dataset_id":null,"status":"expected","is_locked":false,"pending_file":null,"not_loaded_file":null,"declaration":null,
 "broker_name":"Acme Brokers","board_status":"expected","broker_due":"2026-11-10","days_late":null,
 "last_reminded_at":null,"latest_file":null,"loaded_file":null,"file_count":0,"bad_row_count":null,
 "issues_report_sent_at":null,"issues_report_waiting_reason":null,"issues_report_target":null,"waiting_file":null},` +
	`{"is_default_period":false,"change_proposals_awaiting_review":0,"sender_notes_awaiting_review":0,"first_awaiting_review":null,"data_source_model_id":42,"period_key":"2026-08","period_start":"2026-08-01","period_end":"2026-08-31",
 "dataset_id":6,"status":"waived","is_locked":true,"pending_file":null,"not_loaded_file":null,
 "declaration":{"id":5,"kind":"waived","declared_at":"2026-09-12T10:00:00Z","declared_by_id":"aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee","declared_by_name":"Ann Lee","reason":"Broker closed"},
 "broker_name":"Acme Brokers","board_status":"waived","broker_due":"2026-09-10","days_late":null,
 "last_reminded_at":null,"latest_file":null,"loaded_file":null,"file_count":0,"bad_row_count":null,
 "issues_report_sent_at":null,"issues_report_waiting_reason":null,"issues_report_target":null,"waiting_file":null}]`

// submissionIntakeLoadedJSON is an intake board with no file for 2026-11, a
// loaded file followed by a held one for 2026-10, and a loaded file followed
// by an unchanged re-send for 2026-09.
const submissionIntakeLoadedJSON = `[` +
	`{"is_default_period":false,"change_proposals_awaiting_review":0,"sender_notes_awaiting_review":0,"first_awaiting_review":null,"data_source_model_id":42,"period_key":"2026-11","period_start":"2026-11-01","period_end":"2026-11-30",
 "dataset_id":null,"status":"expected","is_locked":false,"pending_file":null,"not_loaded_file":null,"waiting_file":null,"declaration":null,
 "broker_name":"Acme Brokers","board_status":"expected","broker_due":"2026-12-10","days_late":null,"last_reminded_at":null,
 "latest_file":null,"loaded_file":null,"file_count":0,"bad_row_count":null,
 "issues_report_sent_at":null,"issues_report_waiting_reason":null,"issues_report_target":null},` +
	`{"is_default_period":true,"change_proposals_awaiting_review":0,"sender_notes_awaiting_review":0,"first_awaiting_review":null,"data_source_model_id":42,"period_key":"2026-10","period_start":"2026-10-01","period_end":"2026-10-31",
 "dataset_id":8,"status":"received","is_locked":false,"not_loaded_file":null,"waiting_file":null,"declaration":null,
 "pending_file":{"stored_item_id":981,"file_name":"acme-oct-v2.csv","created_at":"2026-11-06T08:00:00Z","alert_item_id":815,
  "fix_owner":"mga","is_on_hold":true,"hold_reasons":["row_drop"],"channel":"portal","sender":null,"sender_ask":null,"waiting_on":"you"},
 "broker_name":"Acme Brokers","board_status":"received","broker_due":"2026-11-10","days_late":null,"last_reminded_at":null,
 "latest_file":{"stored_item_id":981,"file_name":"acme-oct-v2.csv","created_at":"2026-11-06T08:00:00Z","channel":"portal","sender":null},
 "loaded_file":{"stored_item_id":980,"file_name":"acme-oct.csv","created_at":"2026-11-02T08:00:00Z","channel":"portal","sender":null},
 "file_count":2,"bad_row_count":3,"issues_report_sent_at":null,"issues_report_waiting_reason":null,
 "issues_report_target":{"stored_item_id":980,"file_name":"acme-oct.csv","broker_fixable_row_count":3,
  "recipient":{"id":"aaaaaaaa-bbbb-4ccc-8ddd-ffffffffffff","email":"ops@acme.example","first_name":"Abe","last_name":"Acme"},
  "recipient_refusal":null,"report_refusal":null}},` +
	`{"is_default_period":false,"change_proposals_awaiting_review":0,"sender_notes_awaiting_review":0,"first_awaiting_review":null,"data_source_model_id":42,"period_key":"2026-09","period_start":"2026-09-01","period_end":"2026-09-30",
 "dataset_id":7,"status":"clean","is_locked":false,"pending_file":null,"not_loaded_file":null,"waiting_file":null,"declaration":null,
 "broker_name":"Acme Brokers","board_status":"clean","broker_due":"2026-10-10","days_late":null,"last_reminded_at":null,
 "latest_file":{"stored_item_id":971,"file_name":"acme-sept-resend.csv","created_at":"2026-10-05T08:00:00Z","channel":"email","sender":null},
 "loaded_file":{"stored_item_id":970,"file_name":"acme-sept.csv","created_at":"2026-10-01T08:00:00Z","channel":"email","sender":null},
 "file_count":2,"bad_row_count":0,"issues_report_sent_at":"2026-10-01T09:00:00Z","issues_report_waiting_reason":null,
 "issues_report_target":{"stored_item_id":970,"file_name":"acme-sept.csv","broker_fixable_row_count":0,
  "recipient":{"id":"aaaaaaaa-bbbb-4ccc-8ddd-ffffffffffff","email":"ops@acme.example","first_name":"Abe","last_name":"Acme"},
  "recipient_refusal":null,"report_refusal":null}}]`

var submissionSeriesCountsJSON = `[{"series_id":"` + submissionSeriesID + `","series_name":"Monthly bordereau",
 "period_key":"2026-09","period_start":"2026-09-01","period_end":"2026-09-30","broker_due":"2026-10-10",
 "counts":` + submissionCountsJSON + `},
 {"series_id":"99999999-2222-4333-8444-555555555555","series_name":"Quarterly","period_key":"2026-Q3",
 "period_start":"2026-07-01","period_end":"2026-09-30","broker_due":"2026-10-15",
 "counts":{"expected":0,"late":0,"on_hold":0,"received_not_loaded":0,"received":0,"clean":0,"nil":0,"waived":0,"total":0}}]`

func setupSubmissionStatusesCommand() *cobra.Command {
	root := newTestRootCmd()
	root.SilenceUsage = true
	getCmd := &cobra.Command{Use: "get"}
	getCmd.AddCommand(NewSubmissionStatusesCommand())
	root.AddCommand(getCmd)
	return root
}

// newSubmissionsEnv wires config, credentials and a mock server serving the
// three board routes and the series listing.
func newSubmissionsEnv(t *testing.T) *testutil.MockAPIServer {
	t.Helper()
	env := testutil.NewTestEnv(t)
	mock := testutil.NewMockAPIServer()
	t.Cleanup(func() {
		mock.Close()
		env.Cleanup()
	})
	endpointKey, _ := config.NormalizeEndpointKey(mock.URL())
	env.SetupConfigWithOrg(mock.URL(), "test@example.com", testOrgID)
	env.SetupCredential(endpointKey, testOrgID, "test-token")
	mock.RegisterHandler("GET", submissionSeriesPath, func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(`[{"id":"`+submissionSeriesID+`","name":"Monthly bordereau","members":[]}]`))
	})
	mock.RegisterHandler("GET", submissionBoardPath, func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(submissionBoardJSON))
	})
	mock.RegisterHandler("GET", submissionIntakePath, func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(submissionIntakeJSON))
	})
	mock.RegisterHandler("GET", submissionCountsPath, func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(submissionSeriesCountsJSON))
	})
	return mock
}

func runGetSubmissionStatuses(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	cmd := setupSubmissionStatusesCommand()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(append([]string{"get", "submission-statuses"}, args...))
	err := cmd.Execute()
	return out.String(), errOut.String(), err
}

func assertContainsAll(t *testing.T, label, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("%s lacks %q:\n%s", label, want, got)
		}
	}
}

func TestGetSubmissionStatusesScopes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		requests []string
		query    string
		stdout   []string
		stderr   []string
	}{
		{
			name:     "series by name, period being collected",
			args:     []string{"--series", "Monthly bordereau"},
			requests: []string{"GET " + submissionSeriesPath, "GET " + submissionBoardPath},
			stdout: []string{"CLOUD-SOURCE-ID", "STATUS", "DAYS-LATE", "ALERT-ID", "WAITING-ON", "LAST-REMINDED",
				"Acme Brokers", "late", "Bolt Re", "on_hold", "held.csv", "812", "broker", "Delta Re", "received",
				"delta-sept-v2.csv", "Cove Partners", "clean", "cove-sept-resend.csv"},
			stderr: []string{
				"Series:        Monthly bordereau (" + submissionSeriesID + "), monthly\n",
				"Period:        2026-09 (2026-09-01 to 2026-09-30), locked\n",
				"Broker due:    2026-10-10\n", "MGA deadline:  2026-10-20\n",
				"4 intakes: 1 late, 1 on_hold, 1 received, 1 clean\n" +
					`1 file needs you, oldest file/970 "which-month.csv" (Bolt Re, waiting for its period); ` +
					"1 file waits on a broker or Qluster\n" +
					"2 change proposals await your review on this series\n" +
					"1 sender note awaits your review on this period's files\n" +
					`Deliverable "Monthly bordereau pack" to Lloyd's: signed_off, due 2026-10-23, at risk from 2026-10-20, run 31 signed off `,
				`Deliverable "Claims pack": at_risk, due 2026-10-23, at risk from 2026-10-20, current run 44 ready for your sign-off` + "\n",
				"Next: qctl describe file 970 ",
				"Next: qctl get change-proposals --reviewable --series " + submissionSeriesID + " ",
				"Next: qctl get sender-notes   # the oldest change proposal or sender note awaiting your review\n",
				`Next: qctl deliverable-run sign-off 44   # deliverable "Claims pack" is ready for your sign-off` + "\n",
				"Next: qctl describe alert 812",
			},
		},
		{
			name:     "series by UUID with a period",
			args:     []string{"--series", "table-series/" + submissionSeriesID, "--period", "2026-Q3"},
			requests: []string{"GET " + submissionBoardPath},
			query:    "period_key=2026-Q3",
			stdout:   []string{"Acme Brokers"},
		},
		{
			name:     "intake",
			args:     []string{"--cloud-source-id", "cloud-source/42"},
			requests: []string{"GET " + submissionIntakePath},
			stdout:   []string{"DEFAULT", "PERIOD-KEY", "IS-LOCKED", "2026-10", "expected", "2026-11-10", "2026-08", "waived", "true"},
			stderr: []string{"Cloud source: Acme Brokers (id: 42)\n",
				"1 change proposal awaits your review on this cloud source\n",
				"Next: qctl describe change-proposal ffffffff-0000-4111-8222-333333333333   # the oldest change proposal or sender note awaiting your review\n"},
		},
		{
			name:     "per-series counts",
			requests: []string{"GET " + submissionCountsPath},
			stdout: []string{"SERIES", "RECEIVED-NOT-LOADED", "TOTAL", "Monthly bordereau", "2026-09", "2026-10-10",
				"Quarterly", "2026-Q3"},
			stderr: []string{"Next: qctl get submission-statuses --series <name-or-id>"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := newSubmissionsEnv(t)
			var gotQuery string
			if tc.query != "" {
				mock.RegisterHandler("GET", submissionBoardPath, func(w http.ResponseWriter, r *http.Request) {
					gotQuery = r.URL.RawQuery
					testutil.RespondJSON(w, http.StatusOK, json.RawMessage(submissionBoardJSON))
				})
			}
			out, errOut, err := runGetSubmissionStatuses(t, append(tc.args, "--max-column-width", "0")...)
			if err != nil {
				t.Fatalf("Execute: %v\n%s", err, errOut)
			}
			if !reflect.DeepEqual(mock.Requests(), tc.requests) {
				t.Errorf("requests = %v, want %v", mock.Requests(), tc.requests)
			}
			if gotQuery != tc.query {
				t.Errorf("query = %q, want %q", gotQuery, tc.query)
			}
			assertContainsAll(t, "stdout", out, tc.stdout...)
			assertContainsAll(t, "stderr", errOut, tc.stderr...)
			if strings.Contains(out, "Series:") || strings.Contains(out, "Next:") || strings.Contains(out, "intakes:") {
				t.Errorf("prose reached stdout:\n%s", out)
			}
		})
	}
}

// A row whose issues report target is its loaded file and has rows the broker
// can fix, no refusal and no report sent gets a send-issues-report hint naming
// that file on either board; a row whose last send waits for the rule approval
// does not, and neither does a row whose report fields describe no loaded file.
func TestGetSubmissionStatusesReportHint(t *testing.T) {
	ready := strings.Replace(submissionPendingRow, `"issues_report_waiting_reason":"approval_required"`,
		`"issues_report_waiting_reason":null`, 1)
	noLoadedFile := strings.Replace(ready, submissionDeltaLoadedFile, "null", 1)
	// resendReady is submissionCleanRow with a bad row the broker can fix and
	// no report sent, so received; fewer bad rows than Delta Re keep it after
	// that row.
	resendReady := strings.NewReplacer(`"status":"clean"`, `"status":"received"`, `"board_status":"clean"`, `"board_status":"received"`,
		`"bad_row_count":0`, `"bad_row_count":1`, `"issues_report_sent_at":"2026-10-02T09:00:00Z"`, `"issues_report_sent_at":null`,
		`"broker_fixable_row_count":0`, `"broker_fixable_row_count":1`).Replace(submissionCleanRow)
	board := func(pending, clean string) string {
		return strings.NewReplacer(submissionPendingRow, pending, submissionCleanRow, clean).Replace(submissionBoardJSON)
	}
	const deltaHint = `Next: qctl file send-issues-report 902   # email the broker the rows it can fix in "delta-sept.csv" (LOADED-FILE)` + "\n"
	for _, tc := range []struct {
		name string
		args []string
		path string
		body string
		hint string // "" for none
	}{
		{"series board, waiting for the rule approval", []string{"--series", submissionSeriesID}, submissionBoardPath,
			submissionBoardJSON, ""},
		{"series board, loaded file followed by a held one", []string{"--series", submissionSeriesID}, submissionBoardPath,
			board(ready, submissionCleanRow), deltaHint},
		{"series board, unchanged re-send", []string{"--series", submissionSeriesID}, submissionBoardPath,
			strings.Replace(board(submissionPendingRow, resendReady), `"received":1,"clean":1`, `"received":2,"clean":0`, 1),
			`Next: qctl file send-issues-report 950   # email the broker the rows it can fix in "cove-sept.csv" (LOADED-FILE)` + "\n"},
		{"series board, no loaded file", []string{"--series", submissionSeriesID}, submissionBoardPath,
			board(noLoadedFile, submissionCleanRow), ""},
		{"intake board", []string{"--cloud-source-id", "42"}, submissionIntakePath,
			`[{"is_default_period":true,` + strings.TrimPrefix(ready, "{") + "]", deltaHint},
		{"intake board, loaded file followed by a held one", []string{"--cloud-source-id", "42"}, submissionIntakePath,
			submissionIntakeLoadedJSON,
			`Next: qctl file send-issues-report 980   # email the broker the rows it can fix in "acme-oct.csv" (LOADED-FILE)` + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := newSubmissionsEnv(t)
			mock.RegisterHandler("GET", tc.path, func(w http.ResponseWriter, _ *http.Request) {
				testutil.RespondJSON(w, http.StatusOK, json.RawMessage(tc.body))
			})
			out, errOut, err := runGetSubmissionStatuses(t, tc.args...)
			if err != nil {
				t.Fatalf("Execute: %v\n%s", err, errOut)
			}
			if tc.hint == "" {
				if strings.Contains(errOut, "send-issues-report") {
					t.Errorf("hint shown:\n%s", errOut)
				}
			} else if !strings.Contains(errOut, tc.hint) {
				t.Errorf("stderr lacks %q:\n%s", tc.hint, errOut)
			}
			if strings.Contains(out, "Next:") {
				t.Errorf("hint reached stdout:\n%s", out)
			}
		})
	}
}

// The new row columns render from the board's files and report target.
func TestGetSubmissionStatusesSenderAndReportColumns(t *testing.T) {
	newSubmissionsEnv(t)
	out, errOut, err := runGetSubmissionStatuses(t, "--series", submissionSeriesID, "--no-headers", "--columns",
		"cloud_source_id,waiting_on,channel,sender,issues_report_waiting,report_file_id,report_recipient,report_refusal,recipient_refusal,broker_fixable_rows")
	if err != nil {
		t.Fatalf("Execute: %v\n%s", err, errOut)
	}
	want := [][]string{
		{"42", "-", "-", "-", "-", "-", "-", "-", "-", "-"},
		{"43", "broker", "email", "-", "-", "-", "-", "-", "-", "-"},
		{"45", "-", "portal", "ops@delta.example", "approval_required", "902", "ops@delta.example", "-", "-", "2"},
		{"44", "-", "email", "files@cove.example", "-", "950", "files@cove.example", "-", "-", "0"},
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != len(want) {
		t.Fatalf("rows = %q", out)
	}
	for i, line := range lines {
		if got := strings.Fields(line); !reflect.DeepEqual(got, want[i]) {
			t.Errorf("row %d = %v, want %v", i, got, want[i])
		}
	}
}

// LOADED-FILE and LOADED-FILE-ID name the row's loaded file beside FILE's
// newer held file or unchanged re-send, on both boards, and are - while no
// file has loaded; REPORT-FILE-ID and the report columns stay on the loaded
// file.
func TestGetSubmissionStatusesLoadedFile(t *testing.T) {
	const columns = "status,file,file_id,loaded_file,loaded_file_id,report_file_id,issues_report_waiting,issues_report_sent"
	for _, tc := range []struct {
		name string
		args []string
		body string // the intake board's body, when one is needed
		want [][]string
		sent []bool // whether ISSUES-REPORT-SENT is set, per row
	}{
		{"series board", []string{"--series", submissionSeriesID, "--columns", "cloud_source_id," + columns}, "",
			[][]string{
				{"42", "late", "-", "-", "-", "-", "-", "-"},
				{"43", "on_hold", "held.csv", "901", "-", "-", "-", "-"},
				{"45", "received", "delta-sept-v2.csv", "903", "delta-sept.csv", "902", "902", "approval_required"},
				{"44", "clean", "cove-sept-resend.csv", "951", "cove-sept.csv", "950", "950", "-"},
			}, []bool{false, false, false, true}},
		{"intake board", []string{"--cloud-source-id", "42", "--columns", "period_key," + columns}, submissionIntakeLoadedJSON,
			[][]string{
				{"2026-11", "expected", "-", "-", "-", "-", "-", "-"},
				{"2026-10", "received", "acme-oct-v2.csv", "981", "acme-oct.csv", "980", "980", "-"},
				{"2026-09", "clean", "acme-sept-resend.csv", "971", "acme-sept.csv", "970", "970", "-"},
			}, []bool{false, false, true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := newSubmissionsEnv(t)
			if tc.body != "" {
				mock.RegisterHandler("GET", submissionIntakePath, func(w http.ResponseWriter, _ *http.Request) {
					testutil.RespondJSON(w, http.StatusOK, json.RawMessage(tc.body))
				})
			}
			out, errOut, err := runGetSubmissionStatuses(t, append(tc.args, "--no-headers")...)
			if err != nil {
				t.Fatalf("Execute: %v\n%s", err, errOut)
			}
			lines := strings.Split(strings.TrimSpace(out), "\n")
			if len(lines) != len(tc.want) {
				t.Fatalf("rows = %q", out)
			}
			for i, line := range lines {
				fields := strings.Fields(line)
				n := len(tc.want[i])
				if len(fields) <= n || !reflect.DeepEqual(fields[:n], tc.want[i]) {
					t.Errorf("row %d = %v, want %v then ISSUES-REPORT-SENT", i, fields, tc.want[i])
					continue
				}
				if sent := strings.Join(fields[n:], " ") != "-"; sent != tc.sent[i] {
					t.Errorf("row %d ISSUES-REPORT-SENT = %q, want set: %v", i, strings.Join(fields[n:], " "), tc.sent[i])
				}
			}
		})
	}
}

// The series board puts the server's period default to work: no period_key
// is sent unless --period names one.
func TestGetSubmissionStatusesSendsNoDefaultPeriod(t *testing.T) {
	mock := newSubmissionsEnv(t)
	mock.RegisterHandler("GET", submissionBoardPath, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("query = %q, want none", r.URL.RawQuery)
		}
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(submissionBoardJSON))
	})
	if _, errOut, err := runGetSubmissionStatuses(t, "--series", submissionSeriesID); err != nil {
		t.Fatalf("Execute: %v\n%s", err, errOut)
	}
}

func TestGetSubmissionStatusesFile(t *testing.T) {
	newSubmissionsEnv(t)
	out, _, err := runGetSubmissionStatuses(t, "--series", submissionSeriesID, "--no-headers",
		"--columns", "cloud_source_id,file,file_id,alert_id,fix_owner,hold_reasons,days_late,bad_rows")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	want := [][]string{
		{"42", "-", "-", "-", "-", "-", "6", "-"},
		{"43", "held.csv", "901", "812", "broker_file", "row_drop,period_mismatch", "1", "-"},
		{"45", "delta-sept-v2.csv", "903", "-", "-", "-", "-", "2"},
		{"44", "cove-sept-resend.csv", "951", "-", "-", "-", "-", "0"},
	}
	if len(lines) != len(want) {
		t.Fatalf("rows = %q", out)
	}
	for i, line := range lines {
		if got := strings.Fields(line); !reflect.DeepEqual(got, want[i]) {
			t.Errorf("row %d = %v, want %v", i, got, want[i])
		}
	}
}

func decodeJSONValue(t *testing.T, s string) any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode: %v\n%s", err, s)
	}
	return v
}

func TestGetSubmissionStatusesStructuredOutput(t *testing.T) {
	list := func(items string) string {
		return fmt.Sprintf(`{"kind":"List","items":%s,"page":null,"limit":null,"total":null,"next_page":null}`, items)
	}
	for _, tc := range []struct {
		name string
		args []string
		body string // the intake board's body, when not submissionIntakeJSON
		want string
	}{
		{"series board object", []string{"--series", submissionSeriesID}, "", submissionBoardJSON},
		{"intake list", []string{"--cloud-source-id", "42"}, "", list(submissionIntakeJSON)},
		{"intake list with loaded files", []string{"--cloud-source-id", "42"}, submissionIntakeLoadedJSON,
			list(submissionIntakeLoadedJSON)},
		{"counts list", nil, "", list(submissionSeriesCountsJSON)},
	} {
		for _, format := range []string{"json", "yaml"} {
			t.Run(tc.name+"/"+format, func(t *testing.T) {
				mock := newSubmissionsEnv(t)
				if tc.body != "" {
					mock.RegisterHandler("GET", submissionIntakePath, func(w http.ResponseWriter, _ *http.Request) {
						testutil.RespondJSON(w, http.StatusOK, json.RawMessage(tc.body))
					})
				}
				out, errOut, err := runGetSubmissionStatuses(t, append(tc.args, "-o", format)...)
				if err != nil {
					t.Fatalf("Execute: %v\n%s", err, errOut)
				}
				if errOut != "" {
					t.Errorf("stderr under -o %s: %q", format, errOut)
				}
				if format == "yaml" {
					testutil.AssertYAMLReadsAsJSON(t, out, tc.want)
					return
				}
				if !reflect.DeepEqual(decodeJSONValue(t, out), decodeJSONValue(t, tc.want)) {
					t.Errorf("-o json is not the API record:\n%s", out)
				}
			})
		}
	}
}

func TestGetSubmissionStatusesNames(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"series board", []string{"--series", submissionSeriesID}, "cloud-source/42\ncloud-source/43\ncloud-source/45\ncloud-source/44\n"},
		{"intake board skips a period with no table", []string{"--cloud-source-id", "42"}, "table/6\n"},
		{"counts", nil, "table-series/" + submissionSeriesID + "\ntable-series/99999999-2222-4333-8444-555555555555\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			newSubmissionsEnv(t)
			out, errOut, err := runGetSubmissionStatuses(t, append(tc.args, "-o", "name")...)
			if err != nil {
				t.Fatalf("Execute: %v\n%s", err, errOut)
			}
			if out != tc.want {
				t.Errorf("names = %q, want %q", out, tc.want)
			}
		})
	}
}

func TestGetSubmissionStatusesEmpty(t *testing.T) {
	for _, format := range []string{"table", "json"} {
		t.Run(format, func(t *testing.T) {
			mock := newSubmissionsEnv(t)
			mock.RegisterHandler("GET", submissionIntakePath, func(w http.ResponseWriter, _ *http.Request) {
				testutil.RespondJSON(w, http.StatusOK, json.RawMessage(`[]`))
			})
			out, errOut, err := runGetSubmissionStatuses(t, "--cloud-source-id", "42", "-o", format)
			if err != nil {
				t.Fatalf("Execute: %v\n%s", err, errOut)
			}
			if format == "table" {
				if out != "" || !strings.Contains(errOut, "No submission statuses") {
					t.Errorf("stdout %q, stderr %q", out, errOut)
				}
				return
			}
			want := `{"kind":"List","items":[],"page":null,"limit":null,"total":null,"next_page":null}`
			if !reflect.DeepEqual(decodeJSONValue(t, out), decodeJSONValue(t, want)) {
				t.Errorf("empty list = %s", out)
			}
		})
	}
}

// Every local mistake exits 2 before config or credentials are read.
func TestGetSubmissionStatusesBadUsage(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"series and cloud source", []string{"--series", submissionSeriesID, "--cloud-source-id", "42"}},
		{"period without series", []string{"--period", "2026-09"}},
		{"period with cloud source", []string{"--cloud-source-id", "42", "--period", "2026-09"}},
		{"blank series", []string{"--series", "  "}},
		{"blank period", []string{"--series", submissionSeriesID, "--period", ""}},
		{"padded period", []string{"--series", submissionSeriesID, "--period", " 2026-09"}},
		{"zero cloud source", []string{"--cloud-source-id", "0"}},
		{"counts column on a board", []string{"--series", submissionSeriesID, "--columns", "late"}},
		{"board column on the counts", []string{"--columns", "cloud_source"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := testutil.NewTestEnv(t)
			defer env.Cleanup()
			_, _, err := runGetSubmissionStatuses(t, tc.args...)
			if got := qerrors.GetExitCode(err); got != 2 {
				t.Fatalf("exit = %d (%v), want 2", got, err)
			}
		})
	}
}

func TestGetSubmissionStatusesServerErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		path   string
		status int
		body   string
		args   []string
		exit   int
	}{
		{"unseen series", submissionBoardPath, http.StatusNotFound,
			`{"detail":{"msg":"Table series can not be found in this organization."}}`,
			[]string{"--series", submissionSeriesID}, 3},
		{"period key not in the frequency", submissionBoardPath, http.StatusUnprocessableEntity,
			`{"detail":{"msg":"period_key is not in the format of the series frequency.","error_code":"SERIES_PERIOD_KEY_INVALID"}}`,
			[]string{"--series", submissionSeriesID, "--period", "2026-Q3"}, 2},
		{"unknown intake", submissionIntakePath, http.StatusNotFound,
			`{"detail":{"msg":"Data source 42 can not be found in this organization."}}`,
			[]string{"--cloud-source-id", "42"}, 3},
		{"counts forbidden", submissionCountsPath, http.StatusForbidden,
			`{"detail":{"msg":"Missing permission dataset:read"}}`, nil, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := newSubmissionsEnv(t)
			mock.RegisterHandler("GET", tc.path, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			out, _, err := runGetSubmissionStatuses(t, tc.args...)
			if got := qerrors.GetExitCode(err); got != tc.exit {
				t.Fatalf("exit = %d (%v), want %d", got, err, tc.exit)
			}
			if out != "" {
				t.Errorf("stdout on failure: %q", out)
			}
		})
	}
}

// A series name that matches no series exits 3 before the board is read.
func TestGetSubmissionStatusesUnknownSeriesName(t *testing.T) {
	mock := newSubmissionsEnv(t)
	_, _, err := runGetSubmissionStatuses(t, "--series", "No such series")
	if got := qerrors.GetExitCode(err); got != 3 {
		t.Fatalf("exit = %d (%v), want 3", got, err)
	}
	if want := []string{"GET " + submissionSeriesPath}; !reflect.DeepEqual(mock.Requests(), want) {
		t.Errorf("requests = %v, want %v", mock.Requests(), want)
	}
}

var submissionEmptyBoardJSON = `{"series_id":"` + submissionSeriesID + `","series_name":"Monthly bordereau","frequency":"monthly","files_waiting_for_period":[],
 "period_key":"2026-09","period_start":"2026-09-01","period_end":"2026-09-30","broker_due":"2026-10-10",
 "mga_deadline":"2026-10-20","is_locked":false,
 "counts":{"expected":0,"late":0,"on_hold":0,"received_not_loaded":0,"received":0,"clean":0,"nil":0,"waived":0,"total":0},
 "rows":[],"open_files":[],"change_proposals_awaiting_review":0,"deliverables":[]}`

// A board with no row still names its series and period in a table, keeps
// rows: [] in JSON, and prints no reference under -o name.
func TestGetSubmissionStatusesEmptySeriesBoard(t *testing.T) {
	for _, format := range []string{"table", "json", "name"} {
		t.Run(format, func(t *testing.T) {
			mock := newSubmissionsEnv(t)
			mock.RegisterHandler("GET", submissionBoardPath, func(w http.ResponseWriter, _ *http.Request) {
				testutil.RespondJSON(w, http.StatusOK, json.RawMessage(submissionEmptyBoardJSON))
			})
			out, errOut, err := runGetSubmissionStatuses(t, "--series", submissionSeriesID, "-o", format)
			if err != nil {
				t.Fatalf("Execute: %v\n%s", err, errOut)
			}
			switch format {
			case "table":
				if out != "" {
					t.Errorf("stdout = %q, want empty", out)
				}
				assertContainsAll(t, "stderr", errOut, "Period:        2026-09 (2026-09-01 to 2026-09-30)\n", "No submission statuses")
			case "json":
				if !reflect.DeepEqual(decodeJSONValue(t, out), decodeJSONValue(t, submissionEmptyBoardJSON)) {
					t.Errorf("-o json is not the API record:\n%s", out)
				}
			case "name":
				if out != "" {
					t.Errorf("names = %q, want none", out)
				}
			}
		})
	}
}

func TestGetSubmissionStatusesEmptyCounts(t *testing.T) {
	for _, format := range []string{"table", "json", "name"} {
		t.Run(format, func(t *testing.T) {
			mock := newSubmissionsEnv(t)
			mock.RegisterHandler("GET", submissionCountsPath, func(w http.ResponseWriter, _ *http.Request) {
				testutil.RespondJSON(w, http.StatusOK, json.RawMessage(`[]`))
			})
			out, errOut, err := runGetSubmissionStatuses(t, "-o", format)
			if err != nil {
				t.Fatalf("Execute: %v\n%s", err, errOut)
			}
			switch format {
			case "table":
				if out != "" || !strings.Contains(errOut, "No table series") || strings.Contains(errOut, "Next:") {
					t.Errorf("stdout %q, stderr %q", out, errOut)
				}
			case "json":
				want := `{"kind":"List","items":[],"page":null,"limit":null,"total":null,"next_page":null}`
				if !reflect.DeepEqual(decodeJSONValue(t, out), decodeJSONValue(t, want)) {
					t.Errorf("empty list = %s", out)
				}
			case "name":
				if out != "" {
					t.Errorf("names = %q, want none", out)
				}
			}
		})
	}
}

// The intake board renders a waiver's declaration time and a reminder time
// through the relative formatter; neither is "-" when the server sent one.
func TestGetSubmissionStatusesTimes(t *testing.T) {
	newSubmissionsEnv(t)
	out, errOut, err := runGetSubmissionStatuses(t, "--cloud-source-id", "42", "--no-headers",
		"--columns", "period_key,declared_at,last_reminded")
	if err != nil {
		t.Fatalf("Execute: %v\n%s", err, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("rows = %q", out)
	}
	if got := strings.Fields(lines[0]); !reflect.DeepEqual(got, []string{"2026-10", "-", "-"}) {
		t.Errorf("expected row = %v", got)
	}
	if !strings.HasPrefix(strings.TrimSpace(lines[1]), "2026-08") || !strings.Contains(lines[1], "ago") {
		t.Errorf("waived row lacks a relative declaration time: %q", lines[1])
	}
}

// The review-count and declarer columns render on request, and DEFAULT
// marks only the period the server named.
func TestGetSubmissionStatusesReviewColumns(t *testing.T) {
	newSubmissionsEnv(t)
	out, errOut, err := runGetSubmissionStatuses(t, "--cloud-source-id", "42", "--no-headers",
		"--columns", "default,period_key,proposals,sender_notes,declared_by")
	if err != nil {
		t.Fatalf("Execute: %v\n%s", err, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("rows = %q", out)
	}
	if got := strings.Fields(lines[0]); !reflect.DeepEqual(got, []string{"*", "2026-10", "1", "0", "-"}) {
		t.Errorf("default row = %v", got)
	}
	if got := strings.Fields(lines[1]); !reflect.DeepEqual(got, []string{"2026-08", "0", "0", "Ann", "Lee"}) {
		t.Errorf("waived row = %v", got)
	}
}
