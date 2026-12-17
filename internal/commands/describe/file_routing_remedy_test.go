package describe

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/config"
	"github.com/qlustered/qctl/internal/stored_items"
	"github.com/qlustered/qctl/internal/testutil"
	"gopkg.in/yaml.v3"
)

const remedySeriesID = "0190dddd-1111-2222-3333-444444444444"

// fileProgressRemedy is fileProgress in series remedySeriesID with
// routing_remedy set to a JSON value.
func fileProgressRemedy(remedy string) string {
	p := strings.Replace(fileProgress("null", "null"), `"series_id":null`, `"series_id":"`+remedySeriesID+`"`, 1)
	return p[:len(p)-1] + `,"routing_remedy":` + remedy + `}`
}

// describeFileRemedy serves file 1, its progress (status, body) and nothing
// else, and returns stdout, stderr and every request made.
func describeFileRemedy(t *testing.T, status int, body string, args ...string) (string, string, []string) {
	t.Helper()
	env := testutil.NewTestEnv(t)
	t.Cleanup(env.Cleanup)
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)

	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/stored-items/1", func(w http.ResponseWriter, r *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, sampleStoredItemFull())
	})
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/stored-items/1/progress",
		func(w http.ResponseWriter, r *http.Request) {
			testutil.RespondJSON(w, status, json.RawMessage(body))
		})

	env.SetupConfigWithOrg(mock.URL(), "test@example.com", testOrgID)
	endpointKey, _ := config.NormalizeEndpointKey(mock.URL())
	env.SetupCredential(endpointKey, testOrgID, "test-token")

	rootCmd := setupFileDescribeTestCommand()
	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetArgs(append([]string{"describe", "file", "1"}, args...))
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return stdout.String(), stderr.String(), mock.Requests()
}

// remedyRequests are the reads describe file makes, the remedy adding none.
var remedyRequests = []string{
	"GET /api/orgs/" + testOrgID + "/stored-items/1",
	"GET /api/orgs/" + testOrgID + "/stored-items/1/replacement-question",
	"GET /api/orgs/" + testOrgID + "/submissions/files/1",
	"GET /api/orgs/" + testOrgID + "/stored-items/1/progress",
}

// nextCommands are the stderr lines offering a qctl command.
func nextCommands(stderr string) []string {
	var out []string
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "qctl ") || strings.HasPrefix(line, "Next: qctl ") {
			out = append(out, line)
		}
	}
	return out
}

func TestDescribeFileRoutingRemedy(t *testing.T) {
	for _, tc := range []struct {
		name       string
		remedy     string
		wantAction *stored_items.FileRoutingAction
		wantPeriod string
		wantWhy    string
		wantNext   []string
		wantProse  string
		wantNoStep bool
	}{
		{
			name:       "fix_and_resend",
			remedy:     `{"reason":"file_read_failed","period_key":null,"action":{"kind":"fix_and_resend"}}`,
			wantAction: &stored_items.FileRoutingAction{Kind: "fix_and_resend"},
			wantWhy:    "File 1 waits for its reporting period: the file could not be read to find its period (file_read_failed).",
			wantProse:  "Next: ask the sender for a corrected copy of the file; qctl has no command for this step.",
		},
		{
			name:       "assign_month",
			remedy:     `{"reason":"no_unlocked_period","period_key":"2026-09","action":{"kind":"assign_month"}}`,
			wantAction: &stored_items.FileRoutingAction{Kind: "assign_month"},
			wantPeriod: "2026-09",
			wantWhy:    "File 1 waits for its reporting period 2026-09: its cloud source had no unlocked period to send it to (no_unlocked_period).",
			wantNext:   []string{"Next: qctl file set-period 1 2026-09   # period 2026-09 is unlocked"},
		},
		{
			name:       "unlock_month",
			remedy:     `{"reason":"no_unlocked_period","period_key":"2026-09","action":{"kind":"unlock_month","dataset_id":33}}`,
			wantAction: &stored_items.FileRoutingAction{Kind: "unlock_month", DatasetID: ptr(33)},
			wantPeriod: "2026-09",
			wantNext: []string{"Next: qctl table-series unlock " + remedySeriesID +
				" --period 2026-09   # period 2026-09 is locked"},
		},
		{
			name: "open_new_month",
			remedy: `{"reason":"no_unlocked_period","period_key":null,` +
				`"action":{"kind":"open_new_month","period_keys":["2026-10","2026-11"]}}`,
			wantAction: &stored_items.FileRoutingAction{Kind: "open_new_month", PeriodKeys: []string{"2026-10", "2026-11"}},
			wantProse:  "Next: send the file to a new period with one of:",
			wantNext: []string{
				"qctl file set-period 1 2026-10",
				"qctl file set-period 1 2026-11",
			},
		},
		{
			name:       "open_newer_file",
			remedy:     `{"reason":"superseded","period_key":"2026-09","action":{"kind":"open_newer_file","stored_item_id":9}}`,
			wantAction: &stored_items.FileRoutingAction{Kind: "open_newer_file", StoredItemID: ptr(9)},
			wantPeriod: "2026-09",
			wantWhy:    "File 1 waits for its reporting period 2026-09: a later file of its cloud source has already loaded into its period (superseded).",
			wantNext:   []string{"Next: qctl describe file 9   # the later file that loaded into its period"},
		},
		{
			name:      "no action",
			remedy:    `{"reason":"delta_file","period_key":null,"action":null}`,
			wantWhy:   "File 1 waits for its reporting period: a delta file needs its period chosen explicitly (delta_file).",
			wantProse: "No step for it is offered to you.",
		},
		{
			name:       "no action for no_unlocked_period",
			remedy:     `{"reason":"no_unlocked_period","period_key":"2026-09","action":null}`,
			wantPeriod: "2026-09",
			wantWhy:    "File 1 waits for its reporting period 2026-09: its cloud source had no unlocked period to send it to (no_unlocked_period).",
			wantProse:  "No step for it is offered to you.",
		},
		{
			name:       "action without a kind",
			remedy:     `{"reason":"no_unlocked_period","period_key":"2026-09","action":{"type":"teleport"}}`,
			wantAction: &stored_items.FileRoutingAction{},
			wantPeriod: "2026-09",
			wantNoStep: true,
		},
		{
			name:       "unknown kind",
			remedy:     `{"reason":"no_unlocked_period","period_key":"2026-09","action":{"kind":"teleport","period_keys":["2027-01"]}}`,
			wantAction: &stored_items.FileRoutingAction{Kind: "teleport"},
			wantPeriod: "2026-09",
			wantNoStep: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, requests := describeFileRemedy(t, http.StatusOK, fileProgressRemedy(tc.remedy))
			if !slices.Equal(requests, remedyRequests) {
				t.Errorf("requests = %q, want %q", requests, remedyRequests)
			}
			var manifest stored_items.FileManifest
			if err := yaml.Unmarshal([]byte(stdout), &manifest); err != nil {
				t.Fatalf("output is not valid YAML: %v\n%s", err, stdout)
			}
			got := manifest.Status.RoutingRemedy
			if got == nil {
				t.Fatalf("status.routing_remedy missing:\n%s", stdout)
			}
			if (got.PeriodKey == nil) != (tc.wantPeriod == "") || (got.PeriodKey != nil && *got.PeriodKey != tc.wantPeriod) {
				t.Errorf("period_key = %v, want %q", got.PeriodKey, tc.wantPeriod)
			}
			if !sameAction(got.Action, tc.wantAction) {
				t.Errorf("action = %+v, want %+v\n%s", got.Action, tc.wantAction, stdout)
			}
			if tc.wantWhy != "" && !strings.Contains(stderr, tc.wantWhy+"\n") {
				t.Errorf("stderr lacks %q:\n%s", tc.wantWhy, stderr)
			}
			if tc.wantProse != "" && !strings.Contains(stderr, tc.wantProse+"\n") {
				t.Errorf("stderr lacks %q:\n%s", tc.wantProse, stderr)
			}
			if tc.wantNoStep && strings.Contains(stderr, "No step for it is offered to you.") {
				t.Errorf("stderr says no step was offered for an action the server sent:\n%s", stderr)
			}
			if next := nextCommands(stderr); !slices.Equal(next, tc.wantNext) {
				t.Errorf("commands on stderr = %q, want %q", next, tc.wantNext)
			}
			if strings.Contains(stdout, "qctl ") {
				t.Errorf("a hint leaked into stdout:\n%s", stdout)
			}
		})
	}
}

func ptr(n int) *int { return &n }

func sameAction(got, want *stored_items.FileRoutingAction) bool {
	if got == nil || want == nil {
		return got == want
	}
	return got.Kind == want.Kind && slices.Equal(got.PeriodKeys, want.PeriodKeys) &&
		sameInt(got.DatasetID, want.DatasetID) && sameInt(got.StoredItemID, want.StoredItemID)
}

func sameInt(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// The YAML carries the decoded action's fields, which the generated union
// type would drop.
func TestDescribeFileRoutingRemedyYAMLKeepsActionFields(t *testing.T) {
	for remedy, want := range map[string]string{
		`{"reason":"no_unlocked_period","period_key":null,"action":{"kind":"open_new_month","period_keys":["2026-10","2026-11"]}}`: "" +
			"  routing_remedy:\n    reason: no_unlocked_period\n    period_key: null\n    action:\n" +
			"      kind: open_new_month\n      period_keys:\n        - 2026-10\n        - 2026-11\n",
		`{"reason":"no_unlocked_period","period_key":"2026-09","action":{"kind":"unlock_month","dataset_id":33}}`: "" +
			"  routing_remedy:\n    reason: no_unlocked_period\n    period_key: 2026-09\n    action:\n" +
			"      kind: unlock_month\n      dataset_id: 33\n",
		`{"reason":"superseded","period_key":"2026-09","action":{"kind":"open_newer_file","stored_item_id":9}}`: "" +
			"  routing_remedy:\n    reason: superseded\n    period_key: 2026-09\n    action:\n" +
			"      kind: open_newer_file\n      stored_item_id: 9\n",
		`{"reason":"delta_file","period_key":null,"action":null}`: "" +
			"  routing_remedy:\n    reason: delta_file\n    period_key: null\n    action: null\n",
	} {
		stdout, _, _ := describeFileRemedy(t, http.StatusOK, fileProgressRemedy(remedy))
		if !strings.Contains(stdout, want) {
			t.Errorf("YAML lacks\n%s\nin:\n%s", want, stdout)
		}
		jsonOut, _, _ := describeFileRemedy(t, http.StatusOK, fileProgressRemedy(remedy), "-o", "json")
		testutil.AssertYAMLReadsAsJSON(t, stdout, jsonOut)
	}
}

// JSON keeps the wire's nulls and the action's fields.
func TestDescribeFileRoutingRemedyJSON(t *testing.T) {
	stdout, _, _ := describeFileRemedy(t, http.StatusOK, fileProgressRemedy(
		`{"reason":"no_unlocked_period","period_key":null,"action":{"kind":"open_new_month","period_keys":["2026-10"]}}`),
		"-o", "json")
	var got struct {
		Status struct {
			RoutingRemedy map[string]json.RawMessage `json:"routing_remedy"`
		} `json:"status"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, stdout)
	}
	r := got.Status.RoutingRemedy
	if string(r["reason"]) != `"no_unlocked_period"` || string(r["period_key"]) != "null" {
		t.Errorf("routing_remedy = %s", stdout)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, r["action"]); err != nil {
		t.Fatal(err)
	}
	if compact.String() != `{"kind":"open_new_month","period_keys":["2026-10"]}` {
		t.Errorf("action = %s", compact.String())
	}
}

// No remedy, or no progress read: routing_remedy is left out and nothing about
// routing is printed.
func TestDescribeFileWithoutRoutingRemedy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"null", http.StatusOK, fileProgressRemedy("null")},
		{"absent", http.StatusOK, fileProgress("null", "null")},
		{"forbidden", http.StatusForbidden, `{"detail":{"msg":"no"}}`},
		{"not found", http.StatusNotFound, `{"detail":{"msg":"no"}}`},
		{"server error", http.StatusInternalServerError, `{"detail":{"msg":"boom"}}`},
	} {
		for _, format := range []string{"yaml", "json"} {
			stdout, stderr, requests := describeFileRemedy(t, tc.status, tc.body, "-o", format)
			if strings.Contains(stdout, "routing_remedy") {
				t.Errorf("%s/%s: routing_remedy was rendered:\n%s", tc.name, format, stdout)
			}
			if strings.Contains(stderr, "reporting period") || len(nextCommands(stderr)) != 0 {
				t.Errorf("%s/%s: stderr = %q", tc.name, format, stderr)
			}
			if !slices.Equal(requests, remedyRequests) {
				t.Errorf("%s/%s: requests = %q", tc.name, format, requests)
			}
		}
	}
}

// Without the file's series, unlock_month names the locked period's table
// rather than an unlock command.
func TestDescribeFileUnlockMonthWithoutSeries(t *testing.T) {
	p := fileProgress("null", "null")
	body := p[:len(p)-1] + `,"routing_remedy":{"reason":"no_unlocked_period","period_key":"2026-09",` +
		`"action":{"kind":"unlock_month","dataset_id":33}}}`
	_, stderr, _ := describeFileRemedy(t, http.StatusOK, body)
	want := []string{"Next: qctl describe table 33   # the table holding the locked period"}
	if next := nextCommands(stderr); !slices.Equal(next, want) {
		t.Errorf("commands on stderr = %q, want %q", next, want)
	}
}
