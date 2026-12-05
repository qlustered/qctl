package describe

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/qlustered/qctl/internal/config"
	"github.com/qlustered/qctl/internal/testutil"
)

// fileProgressWaitingOn is fileProgress with waiting_on set to a JSON value.
func fileProgressWaitingOn(waitingOn string) string {
	p := fileProgress("4", "7")
	return p[:len(p)-1] + `,"waiting_on":` + waitingOn + `}`
}

func TestDescribeFileShowsWaitingOn(t *testing.T) {
	for _, who := range []string{"you", "broker", "qluster"} {
		for format, want := range map[string]string{
			"yaml":  "\n  waiting_on: " + who + "\n",
			"json":  "\n    \"waiting_on\": \"" + who + "\"\n",
			"table": `"waiting_on":"` + who + `"`,
		} {
			t.Run(who+"/"+format, func(t *testing.T) {
				stdout, stderr, err := describeFileWithQuarantine(t, http.StatusOK, fileProgressWaitingOn(`"`+who+`"`),
					"-o", format, "--max-column-width", "2000")
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !strings.Contains(stdout, want) {
					t.Errorf("output lacks %q:\n%s", want, stdout)
				}
				if stderr != "" {
					t.Errorf("stderr = %q, want nothing", stderr)
				}
			})
		}
	}
}

// Nothing stopped: waiting_on is left out while the quarantine split from the
// same read is shown.
func TestDescribeFileOmitsNullWaitingOn(t *testing.T) {
	for name, body := range map[string]string{
		"null":   fileProgressWaitingOn("null"),
		"absent": fileProgress("4", "7"),
	} {
		for _, format := range []string{"yaml", "json", "table"} {
			stdout, _, err := describeFileWithQuarantine(t, http.StatusOK, body, "-o", format, "--max-column-width", "2000")
			if err != nil {
				t.Fatalf("%s/%s: unexpected error: %v", name, format, err)
			}
			if strings.Contains(stdout, "waiting_on") {
				t.Errorf("%s/%s: waiting_on was rendered:\n%s", name, format, stdout)
			}
			if !strings.Contains(stdout, "rows_to_fix_count") {
				t.Errorf("%s/%s: status.quarantine is missing:\n%s", name, format, stdout)
			}
		}
	}
}

// A progress read that fails leaves waiting_on out; only a failure other than
// 403 or 404 warns.
func TestDescribeFileSurvivesUnreadableWaitingOn(t *testing.T) {
	for status, wantWarnings := range map[int]int{
		http.StatusNotFound:            0,
		http.StatusForbidden:           0,
		http.StatusInternalServerError: 1,
	} {
		stdout, stderr, err := describeFileWithQuarantine(t, status, `{"detail":{"msg":"no"}}`)
		if err != nil {
			t.Fatalf("%d: unexpected error: %v", status, err)
		}
		if strings.Contains(stdout, "waiting_on") {
			t.Errorf("%d: waiting_on was rendered:\n%s", status, stdout)
		}
		if got := strings.Count(stderr, "warning:"); got != wantWarnings {
			t.Errorf("%d: %d warnings, want %d: %q", status, got, wantWarnings, stderr)
		}
	}
}

// waiting_on and the quarantine split come from one progress read.
func TestDescribeFileReadsProgressOnce(t *testing.T) {
	env := testutil.NewTestEnv(t)
	t.Cleanup(env.Cleanup)
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)

	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/stored-items/1", func(w http.ResponseWriter, r *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, sampleStoredItemFull())
	})
	var reads atomic.Int32
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/stored-items/1/progress",
		func(w http.ResponseWriter, r *http.Request) {
			reads.Add(1)
			testutil.RespondJSON(w, http.StatusOK, json.RawMessage(fileProgressWaitingOn(`"you"`)))
		})

	env.SetupConfigWithOrg(mock.URL(), "test@example.com", testOrgID)
	endpointKey, _ := config.NormalizeEndpointKey(mock.URL())
	env.SetupCredential(endpointKey, testOrgID, "test-token")

	rootCmd := setupFileDescribeTestCommand()
	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetArgs([]string{"describe", "file", "1"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n := reads.Load(); n != 1 {
		t.Errorf("progress read %d times, want 1", n)
	}
	if !strings.Contains(stdout.String(), "\n  waiting_on: you\n") {
		t.Errorf("output lacks waiting_on: you:\n%s", stdout.String())
	}
}
