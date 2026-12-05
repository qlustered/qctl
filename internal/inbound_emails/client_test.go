package inbound_emails //nolint:revive // Established package-path style in this repo.

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

const (
	testOrgID = "b2c3d4e5-f6a7-8901-bcde-f23456789012"
	opsPath   = "/api/orgs/" + testOrgID + "/ops/inbound-emails"
)

func TestListSendsTheFiltersAsQueryParams(t *testing.T) {
	mock := testutil.NewMockAPIServer()
	defer mock.Close()
	var query url.Values
	mock.RegisterHandler(http.MethodGet, opsPath, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		testutil.RespondJSON(w, http.StatusOK, map[string]interface{}{
			"emails": []map[string]interface{}{{
				"id": 9, "mail_from": "bounce@example.com", "recipient": "in@intake.example",
				"received_at": "2026-11-20T10:00:00Z", "state": "dropped", "reason": "not_authorized",
				"stored_item_ids": []int{},
			}},
			"next_cursor": "abc",
		})
	})
	sender, recipient, reason, cursor := "broker@example.com", "in@intake.example", "not_authorized", "c1"
	state := api.InboundEmailStateDropped
	sourceID, limit := 7, 20
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	before := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	page, err := NewClient(mock.URL(), testOrgID, 0).List("tok", &ListParams{
		Sender: &sender, Recipient: &recipient, DataSourceModelID: &sourceID, State: &state,
		Reason: &reason, ReceivedFrom: &from, ReceivedBefore: &before, Cursor: &cursor, Limit: &limit,
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(page.Emails) != 1 || page.Emails[0].ID != 9 || page.NextCursor == nil || *page.NextCursor != "abc" {
		t.Errorf("page = %+v", page)
	}
	want := map[string]string{
		"sender": sender, "recipient": recipient, "data_source_model_id": "7", "state": "dropped",
		"reason": reason, "received_from": "2026-11-01T00:00:00Z", "received_before": "2026-11-02T00:00:00Z",
		"cursor": cursor, "limit": "20",
	}
	for key, value := range want {
		if got := query.Get(key); got != value {
			t.Errorf("query %s = %q, want %q (query %v)", key, got, value, query)
		}
	}
	if query.Has("organization_id") {
		t.Errorf("organization_id sent without being set: %v", query)
	}
}

func TestListNilParamsSendsNoFilters(t *testing.T) {
	mock := testutil.NewMockAPIServer()
	defer mock.Close()
	var rawQuery string
	mock.RegisterHandler(http.MethodGet, opsPath, func(w http.ResponseWriter, r *http.Request) {
		rawQuery = r.URL.RawQuery
		testutil.RespondJSON(w, http.StatusOK, map[string]interface{}{"emails": []interface{}{}, "next_cursor": nil})
	})
	if _, err := NewClient(mock.URL(), testOrgID, 0).List("tok", nil); err != nil {
		t.Fatalf("List: %v", err)
	}
	if rawQuery != "" {
		t.Errorf("query = %q, want none", rawQuery)
	}
}

func TestGetReturnsTheDetail(t *testing.T) {
	mock := testutil.NewMockAPIServer()
	defer mock.Close()
	mock.RegisterHandler(http.MethodGet, opsPath+"/9", func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, map[string]interface{}{
			"id": 9, "mail_from": "bounce@example.com", "recipient": "in@intake.example", "ses_message_id": "m1",
			"received_at": "2026-11-20T10:00:00Z", "created_at": "2026-11-20T10:00:00Z",
			"updated_at": "2026-11-20T10:00:00Z", "next_attempt_at": "2026-11-20T10:00:00Z",
			"state": "dropped", "reason": "virus", "virus_verdict": "FAIL", "attempt_count": 1,
			"raw_available": true, "message_too_large": false, "body_truncated": false,
			"stored_item_ids": []int{}, "stored_items": []interface{}{},
			"attachments": []map[string]interface{}{{
				"index": 1, "file_name": "a.csv", "content_type": "text/csv", "size": 3, "kind": "data",
				"ignored_reason": nil, "containers": []string{},
			}},
		})
	})
	mock.RegisterHandler(http.MethodGet, opsPath+"/10", testutil.MockNotFoundHandler("Inbound email not found."))
	c := NewClient(mock.URL(), testOrgID, 0)
	d, err := c.Get("tok", 9)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if d.ID != 9 || d.VirusVerdict == nil || *d.VirusVerdict != "FAIL" || len(d.Attachments) != 1 ||
		d.Attachments[0].Kind != api.MailPartKindData {
		t.Errorf("detail = %+v", d)
	}
	_, err = c.Get("tok", 10)
	if qerrors.GetExitCode(err) != qerrors.ExitNotFound || StatusCode(err) != http.StatusNotFound {
		t.Errorf("Get(10) err = %v (status %d), want exit 3 and 404", err, StatusCode(err))
	}
}

func TestDownloadAttachmentReadsTheDispositionFileName(t *testing.T) {
	cases := []struct {
		name, header, want string
	}{
		{"atlas form prefers filename*", `attachment; filename="_evil.csv"; filename*=UTF-8''%E2%80%AEevil%20%C3%A9.csv`, "\u202eevil é.csv"},
		{"quoted filename only", `attachment; filename="report.xlsx"`, "report.xlsx"},
		{"no header", "", ""},
		{"unparsable", `attachment; filename="unterminated`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mock := testutil.NewMockAPIServer()
			defer mock.Close()
			mock.RegisterHandler(http.MethodGet, opsPath+"/9/attachments/2", func(w http.ResponseWriter, _ *http.Request) {
				if tc.header != "" {
					w.Header().Set("Content-Disposition", tc.header)
				}
				w.Header().Set("Content-Type", "text/csv")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("a,b\n1,2\n"))
			})
			got, err := NewClient(mock.URL(), testOrgID, 0).DownloadAttachment("tok", 9, 2)
			if err != nil {
				t.Fatalf("DownloadAttachment: %v", err)
			}
			if got.FileName != tc.want || got.ContentType != "text/csv" || string(got.Data) != "a,b\n1,2\n" {
				t.Errorf("attachment = %+v, want file name %q", got, tc.want)
			}
		})
	}
}

func TestDownloadAttachmentErrorsKeepTheirStatus(t *testing.T) {
	cases := []struct {
		status   int
		msg      string
		wantExit int
	}{
		{http.StatusNotFound, "Attachment not found.", qerrors.ExitNotFound},
		{http.StatusConflict, "The message did not pass the virus scan.", qerrors.ExitBadUsage},
		{http.StatusConflict, "The attachment is not a data attachment.", qerrors.ExitBadUsage},
		{http.StatusGone, "The raw message is no longer stored.", qerrors.ExitBadUsage},
		{http.StatusBadGateway, "The raw message could not be read.", qerrors.ExitGenericError},
	}
	for _, tc := range cases {
		t.Run(tc.msg, func(t *testing.T) {
			mock := testutil.NewMockAPIServer()
			defer mock.Close()
			mock.RegisterHandler(http.MethodGet, opsPath+"/9/attachments/0", func(w http.ResponseWriter, _ *http.Request) {
				testutil.RespondJSON(w, tc.status, map[string]interface{}{"detail": map[string]interface{}{"msg": tc.msg}})
			})
			_, err := NewClient(mock.URL(), testOrgID, 0).DownloadAttachment("tok", 9, 0)
			if err == nil {
				t.Fatal("DownloadAttachment succeeded")
			}
			if StatusCode(err) != tc.status {
				t.Errorf("StatusCode = %d, want %d (err %v)", StatusCode(err), tc.status, err)
			}
			if got := qerrors.GetExitCode(err); got != tc.wantExit {
				t.Errorf("exit = %d, want %d (err %v)", got, tc.wantExit, err)
			}
		})
	}
}

func TestStatusCodeWithoutAnAPIError(t *testing.T) {
	if got := StatusCode(nil); got != 0 {
		t.Errorf("StatusCode(nil) = %d", got)
	}
	if got := StatusCode(qerrors.NewBadUsage("x")); got != 0 {
		t.Errorf("StatusCode(bad usage) = %d", got)
	}
}
