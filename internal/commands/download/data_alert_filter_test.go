package download

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/paramflags"
	"github.com/qlustered/qctl/internal/testutil"
)

// --alert-item-id is not derived from PutDataForDownloadParams (its field is
// the unsendable union), so the assertion has to be on the POST's query string.
func TestDownloadDataSendsAlertItemIDQueryParam(t *testing.T) {
	f := newDataTestServer(t)

	stdout, stderr, err := runDownloadData(t,
		"download", "data", exportDatasetID, "--is-bad-data", "--alert-item-id", "8817")
	if err != nil {
		t.Fatalf("expected success, got %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}

	_, _, _, _, query := f.counters()
	if !strings.Contains(query, "alert_item_id=8817") {
		t.Errorf("the POST did not carry the alert filter, query = %q", query)
	}
	// The request editor rewrites the whole query string; the derived filters
	// must survive it.
	if !strings.Contains(query, "is_bad_data=true") {
		t.Errorf("the editor dropped the derived filter, query = %q", query)
	}
}

// serveAlert answers GET /alerts/<id> with an alert of that severity, or a
// 404 when severity is "".
func serveAlert(f *dataFixture, id, severity string) {
	f.mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/alerts/"+id, func(w http.ResponseWriter, _ *http.Request) {
		if severity == "" {
			testutil.RespondJSON(w, http.StatusNotFound, map[string]any{"detail": map[string]any{"msg": "Alert not found."}})
			return
		}
		n, _ := strconv.Atoi(id)
		testutil.RespondJSON(w, http.StatusOK, map[string]any{"id": n, "severity": severity})
	})
}

// On clean rows the export route filters a warning's id and drops a
// blocker's, exactly as get_data does: the alternative to refusing a blocker
// is a full clean-rows CSV named as one alert's rows. One alert lookup decides,
// and nothing is enqueued for a blocker or a missing alert.
func TestDownloadDataAlertItemIDOnCleanRows(t *testing.T) {
	for _, tc := range []struct {
		name, severity string
		wantCode       int
		wantPosts      int
	}{
		{"warning is exported", "warning", 0, 1},
		{"blocker is refused", "blocker", qerrors.ExitBadUsage, 0},
		{"missing alert", "", qerrors.ExitNotFound, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDataTestServer(t)
			serveAlert(f, "8817", tc.severity)

			_, _, err := runDownloadData(t, "download", "data", exportDatasetID, "--alert-item-id", "8817", "--no-wait")
			if code := qerrors.GetExitCode(err); code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (err: %v)", code, tc.wantCode, err)
			}
			_, posts, _, _, query := f.counters()
			if posts != tc.wantPosts {
				t.Errorf("export POSTs = %d, want %d", posts, tc.wantPosts)
			}
			if tc.wantPosts == 1 && (!strings.Contains(query, "alert_item_id=8817") || strings.Contains(query, "is_bad_data")) {
				t.Errorf("query = %q, want alert_item_id=8817 and no is_bad_data", query)
			}
		})
	}
}

// With --is-bad-data the filter holds for either severity, so the alert is
// never looked up.
func TestDownloadDataAlertItemIDOnQuarantineSkipsTheLookup(t *testing.T) {
	f := newDataTestServer(t)
	serveAlert(f, "8817", "blocker")

	if _, _, err := runDownloadData(t, "download", "data", exportDatasetID, "--is-bad-data", "--alert-item-id", "8817", "--no-wait"); err != nil {
		t.Fatalf("exit code = %d, err = %v", qerrors.GetExitCode(err), err)
	}
	for _, req := range f.mock.Requests() {
		if strings.Contains(req, "/alerts/8817") {
			t.Errorf("a quarantine export looked the alert up: %q", req)
		}
	}
}

// A shared table's alert cannot be looked up, so a clean-rows filter on one is
// refused before any request.
func TestDownloadDataRefusesAlertItemIDOnASharedTablesCleanRows(t *testing.T) {
	f := newDataTestServer(t)
	_, _, err := runDownloadData(t, "download", "data", exportDatasetID, "--shared", "--alert-item-id", "8817")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Fatalf("exit code = %d, want %d (err: %v)", code, qerrors.ExitBadUsage, err)
	}
	if got := f.mock.Requests(); len(got) != 0 {
		t.Errorf("a refused export made requests: %v", got)
	}
}

func TestDownloadDataRefusesNonPositiveAlertItemID(t *testing.T) {
	for _, value := range []string{"0", "-3"} {
		t.Run(value, func(t *testing.T) {
			f := newDataTestServer(t)
			_, _, err := runDownloadData(t,
				"download", "data", exportDatasetID, "--is-bad-data", "--alert-item-id", value)
			if err == nil {
				t.Fatal("expected refusal")
			}
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Errorf("exit code = %d, want %d", code, qerrors.ExitBadUsage)
			}
			if requests, _, _, _, _ := f.counters(); requests != 0 {
				t.Errorf("a refused export still made %d request(s)", requests)
			}
		})
	}
}

// The denylist keeps alert_item_id out of the params struct -- writing that
// field is what panics the generated request builder -- while the flag itself
// is hand-registered.
func TestExportFlagsKeepAlertItemIDOutOfTheParams(t *testing.T) {
	cmd := NewDataCommand()
	if cmd.Flags().Lookup(paramflags.AlertItemIDFlag) == nil {
		t.Fatalf("--%s must be hand-registered even though it is denylisted", paramflags.AlertItemIDFlag)
	}
	if err := cmd.Flags().Parse([]string{"--is-bad-data", "--alert-item-id", "8817"}); err != nil {
		t.Fatal(err)
	}
	params, err := buildExportParams(cmd)
	if err != nil {
		t.Fatalf("buildExportParams: %v", err)
	}
	if params.AlertItemID != nil {
		t.Error("buildExportParams wrote PutDataForDownloadParams.AlertItemID; that field is " +
			"unsendable and the generated builder panics on it")
	}
}
