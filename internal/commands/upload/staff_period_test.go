package upload

import (
	"net/http"
	"strings"
	"testing"

	qerrors "github.com/qlustered/qctl/internal/errors"
)

var routedModes = []string{"file_name", "column", routingLatestUnlocked}

// An internal user's --period names the period on a series source of any
// routing mode, with or without the period's table as --table.
func TestInternalUploadNamesAPeriodOnAnySeriesSource(t *testing.T) {
	for _, mode := range routedModes {
		for _, args := range [][]string{
			{"--cloud-source-id", "7", "--period", "2026-07"},
			{"--table-id", "42", "--cloud-source-id", "7", "--period", "2026-07"},
		} {
			t.Run(mode+"/"+strings.Join(args, " "), func(t *testing.T) {
				f := &deltaFixture{
					table: periodTable("2026-07"), source: periodSource(mode, periodTemplateID), periods: submissionPeriods("2026-07"),
				}
				got, stderr := uploadDocument(t, f, args...)
				if got["table_id"] != float64(deltaTableID) || got["period_key"] != "2026-07" || got["routing_pending"] != false {
					t.Errorf("document = %v", got)
				}
				if len(f.putBodies) != 1 || f.putBodies[0]["period_key"] != "2026-07" {
					t.Errorf("upload requests = %v", f.putBodies)
				}
				if len(f.correctedQueries) != 1 || f.correctedQueries[0].Get("period_key") != "2026-07" {
					t.Errorf("corrected-row queries = %v", f.correctedQueries)
				}
				if want := "Table        : orders_2026_07 (id=42)\nPeriod       : 2026-07\n"; !strings.Contains(stderr, want) {
					t.Errorf("stderr missing %q:\n%s", want, stderr)
				}
			})
		}
	}
}

// An internal user's --period that the listing has no table for, such as a
// sender's history period, is sent without a table read; the server creates
// the period's table or refuses the key.
func TestInternalUploadSendsAPeriodWithNoTable(t *testing.T) {
	notCreatable := creatablePeriods()
	notCreatable[1]["creatable"] = false
	for _, tc := range []struct {
		name, period string
		periods      any
	}{
		{"unlisted", "2025-01", submissionPeriods("2026-07")},
		{"listed, not creatable", "2026-07", notCreatable},
	} {
		for _, mode := range append([]string{routingUploaderChooses}, routedModes...) {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				f := &deltaFixture{source: periodSource(mode, periodTemplateID), periods: tc.periods}
				mock, stdout, stderr, err := runDeltaUploadSplit(t, f, "--cloud-source-id", "7", "--period", tc.period, "-o", "json")
				if err != nil {
					t.Fatalf("upload failed: %v", err)
				}
				for _, field := range []string{`"table_id": 0`, `"table": ""`, `"period_key": "` + tc.period + `"`, `"routing_pending": false`} {
					if !strings.Contains(stdout, field) {
						t.Errorf("document missing %s:\n%s", field, stdout)
					}
				}
				if len(f.putBodies) != 1 || f.putBodies[0]["period_key"] != tc.period {
					t.Errorf("upload requests = %v", f.putBodies)
				}
				if want := "Table        : the table of period " + tc.period + "\nPeriod       : " + tc.period + "\n"; !strings.Contains(stderr, want) {
					t.Errorf("stderr missing %q:\n%s", want, stderr)
				}
				for _, req := range mock.Requests() {
					if strings.Contains(req, "/datasets") {
						t.Errorf("a period with no table made a table request: %s", req)
					}
				}
			})
		}
	}
}

// The server's refusal of an internal user's period with no table is the
// command's error, before any bytes are uploaded.
func TestInternalUploadOfAPeriodWithNoTablePreservesServerRefusals(t *testing.T) {
	for _, tc := range []struct {
		name string
		body map[string]any
		want string
	}{
		{"no such period", map[string]any{"msg": "The table series has no active period '2030-01'."}, "The table series has no active period"},
		{"locked", map[string]any{"msg": "Period '2030-01' is locked. Unlock it before changing its data.", "error_code": "PERIOD_LOCKED"},
			"Period '2030-01', the one this upload targets, takes no uploads while it is locked"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status := http.StatusBadRequest
			if tc.body["error_code"] != nil {
				status = http.StatusConflict
			}
			f := &deltaFixture{
				source: periodSource(routingLatestUnlocked, periodTemplateID), periods: submissionPeriods("2026-07"),
				putStatus: status, putBody: map[string]any{"detail": tc.body},
			}
			mock, _, err := runDeltaUpload(t, f, "--cloud-source-id", "7", "--period", "2030-01")
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Fatalf("exit = %d, want 2: %v", code, err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want %q", err, tc.want)
			}
			if n := countRequests(mock, func(r string) bool { return r == "PUT /upload/99" || strings.HasSuffix(r, "/publish-for-ingestion") }); n != 0 {
				t.Errorf("refused upload made %d storage/publish requests", n)
			}
		})
	}
}

// An internal delta upload naming a period of a file_name or column source is
// checked against that period's table and its own applied cursor.
func TestInternalDeltaUploadNamingAPeriodChecksThePeriod(t *testing.T) {
	for _, mode := range []string{"file_name", "column"} {
		for _, tc := range []struct {
			name, process, cursor, want string
		}{
			{"not mirror", "append", "10", "only valid for data_loading_process=mirror"},
			{"cursor at the period's", "mirror", "9", "applied cursor 9 of period '2026-07' of cloud source 7"},
			{"cursor beats the period's", "mirror", "10", ""},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				f := &deltaFixture{
					table: deltaPeriodTable(tc.process, []string{"id"}), periods: submissionPeriods("2026-07"),
					source: cursorSource(mode, periodTemplateID, 1000, periodCursor("2026-06", 100), periodCursor("2026-07", 9)),
				}
				args := []string{"--cloud-source-id", "7", "--period", "2026-07", "--delta", "--delta-cursor", tc.cursor}
				if tc.want != "" {
					refusedBeforeThePut(t, f, tc.want, args...)
					return
				}
				_, out, err := runDeltaUpload(t, f, args...)
				if err != nil {
					t.Fatalf("upload failed: %v", err)
				}
				if want := "Delta        : cursor 10 (applied cursor of period 2026-07: 9)\n"; !strings.Contains(out, want) {
					t.Errorf("confirmation missing %q:\n%s", want, out)
				}
				if len(f.putBodies) != 1 || f.putBodies[0]["period_key"] != "2026-07" || f.putBodies[0]["is_delta"] != true {
					t.Errorf("delta request = %v", f.putBodies)
				}
			})
		}
	}
}
