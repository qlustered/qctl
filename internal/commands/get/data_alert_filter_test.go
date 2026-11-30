package get

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

// --alert-item-id is not derived from GetDataParams (its field is an unsendable
// union), so the assertion that matters is that the value reaches the WIRE.
func TestGetDataSendsAlertItemIDQueryParam(t *testing.T) {
	mock := dataTestMock(t)
	var gotAlert, gotBad string
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/datasets/1/data",
		func(w http.ResponseWriter, r *http.Request) {
			gotAlert = r.URL.Query().Get("alert_item_id")
			gotBad = r.URL.Query().Get("is_bad_data")
			testutil.RespondJSON(w, http.StatusOK, sampleIssueData())
		})

	out, err := execData(t, []string{"1", "--is-bad-data", "--alert-item-id", "8817"})
	if err != nil {
		t.Fatalf("execute: %v\noutput:\n%s", err, out)
	}
	if gotAlert != "8817" {
		t.Errorf("alert_item_id = %q, want %q", gotAlert, "8817")
	}
	// The request editor rewrites the whole query string; the derived flags
	// must survive it.
	if gotBad != "true" {
		t.Errorf("is_bad_data = %q, want true", gotBad)
	}
	// Control for the "no request was made" assertion in the refusal test
	// below: prove a get_data request DOES show up in mock.Requests() as a
	// string containing "/data", so that assertion can actually go red.
	var sawData bool
	for _, req := range mock.Requests() {
		if strings.Contains(req, "/data") {
			sawData = true
		}
	}
	if !sawData {
		t.Fatalf("mock.Requests() never records \"/data\" (%v); the no-request assertions "+
			"in the refusal tests below cannot fail", mock.Requests())
	}
}

// serveDataAlert answers GET /alerts/<id> with an alert of that severity, or
// a 404 when severity is "".
func serveDataAlert(mock *testutil.MockAPIServer, id int, severity string) {
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/alerts/"+strconv.Itoa(id), func(w http.ResponseWriter, _ *http.Request) {
		if severity == "" {
			testutil.RespondJSON(w, http.StatusNotFound, map[string]any{"detail": map[string]any{"msg": "Alert not found."}})
			return
		}
		testutil.RespondJSON(w, http.StatusOK, map[string]any{"id": id, "severity": severity})
	})
}

// On clean rows the backend filters a warning's id but drops a blocker's and
// answers 200 with the whole unfiltered page, so qctl looks the alert up
// first: a warning's clean rows are fetched, a blocker is refused (exit 2) and
// a missing alert is a 404 (exit 3), neither of them reaching /data.
func TestGetDataAlertItemIDOnCleanRows(t *testing.T) {
	for _, tc := range []struct {
		name, severity string
		wantCode       int
		wantData       bool
	}{
		{"warning", "warning", 0, true},
		{"blocker", "blocker", qerrors.ExitBadUsage, false},
		{"missing", "", qerrors.ExitNotFound, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := dataTestMock(t)
			serveDataAlert(mock, 8817, tc.severity)
			var query string
			sawData := false
			mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/datasets/1/data",
				func(w http.ResponseWriter, r *http.Request) {
					sawData, query = true, r.URL.RawQuery
					testutil.RespondJSON(w, http.StatusOK, sampleIssueData())
				})

			out, err := execData(t, []string{"1", "--alert-item-id", "8817"})
			if code := qerrors.GetExitCode(err); code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (err: %v)\n%s", code, tc.wantCode, err, out)
			}
			if sawData != tc.wantData {
				t.Errorf("data request made = %v, want %v", sawData, tc.wantData)
			}
			if tc.wantData && (!strings.Contains(query, "alert_item_id=8817") || strings.Contains(query, "is_bad_data")) {
				t.Errorf("query = %q, want alert_item_id=8817 and no is_bad_data", query)
			}
		})
	}
}

// With --is-bad-data the filter holds for either severity: no lookup.
func TestGetDataAlertItemIDOnQuarantineSkipsTheLookup(t *testing.T) {
	mock := dataTestMock(t)
	serveDataAlert(mock, 8817, "blocker")
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/datasets/1/data",
		func(w http.ResponseWriter, _ *http.Request) {
			testutil.RespondJSON(w, http.StatusOK, sampleIssueData())
		})

	if out, err := execData(t, []string{"1", "--is-bad-data", "--alert-item-id", "8817"}); err != nil {
		t.Fatalf("exit code = %d, err = %v\n%s", qerrors.GetExitCode(err), err, out)
	}
	for _, req := range mock.Requests() {
		if strings.Contains(req, "/alerts/8817") {
			t.Errorf("a quarantine request looked the alert up: %q", req)
		}
	}
}

// A shared table's alert cannot be looked up, so a clean-rows filter on one is
// refused, and the refusal costs no request at all.
func TestGetDataRefusesAlertItemIDOnASharedTablesCleanRows(t *testing.T) {
	mock := dataTestMock(t)
	out, err := execData(t, []string{"--table-id", "42", "--shared", "--alert-item-id", "8817"})
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Fatalf("exit code = %d, want 2 (err: %v)\n%s", code, err, out)
	}
	if got := mock.Requests(); len(got) != 0 {
		t.Errorf("refusal must precede every request; saw %v", got)
	}
}

// A non-positive id is a client-side usage error too: 0 is what an unset pflag
// reads back as, and a negative can never name an alert.
func TestGetDataRefusesNonPositiveAlertItemID(t *testing.T) {
	for _, value := range []string{"0", "-3"} {
		t.Run(value, func(t *testing.T) {
			dataTestMock(t)
			_, err := execData(t, []string{"1", "--is-bad-data", "--alert-item-id", value})
			if err == nil {
				t.Fatal("expected refusal")
			}
			if code := qerrors.GetExitCode(err); code != 2 {
				t.Errorf("exit code = %d, want 2 (err: %v)", code, err)
			}
		})
	}
}

// One id space: --alert-item-id names a blocker or a warning, so the
// separate --warning-item-id the old warning_item_id_ parameter derived is
// gone, and passing it is a usage error that costs no request.
func TestGetDataHasNoWarningItemIDFlag(t *testing.T) {
	mock := dataTestMock(t)
	out, err := execData(t, []string{"1", "--is-bad-data", "--warning-item-id", "55"})
	if err == nil {
		t.Fatalf("expected --warning-item-id to be refused, got success:\n%s", out)
	}
	if code := qerrors.GetExitCode(err); code != 2 {
		t.Errorf("exit code = %d, want 2 (err: %v)", code, err)
	}
	for _, req := range mock.Requests() {
		if strings.Contains(req, "/data") {
			t.Errorf("refusal must precede every request; saw %q", req)
		}
	}
}

// No flag, no parameter. alert_item_id=0 would be read as a real alert id the
// backend then 404s on.
func TestGetDataOmitsAlertItemIDWhenUnset(t *testing.T) {
	mock := dataTestMock(t)
	var raw string
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/datasets/1/data",
		func(w http.ResponseWriter, r *http.Request) {
			raw = r.URL.RawQuery
			testutil.RespondJSON(w, http.StatusOK, sampleIssueData())
		})

	if out, err := execData(t, []string{"1", "--is-bad-data"}); err != nil {
		t.Fatalf("execute: %v\noutput:\n%s", err, out)
	}
	if strings.Contains(raw, "alert_item_id") {
		t.Errorf("alert_item_id sent without the flag, query = %q", raw)
	}
}
