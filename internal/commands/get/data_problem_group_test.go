package get

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

const (
	problemRuleID       = "22222222-3333-4444-8555-666666666666"
	wholeRowProblemType = "duplicate_not_loaded"
)

// The group's severity goes out as severity, the parameter that replaced
// problem_kind; problem_kind itself is never sent.
func TestGetDataProblemGroupReachesTheWire(t *testing.T) {
	for _, tc := range []struct {
		name      string
		severity  string
		issueType string
		args      []string
		want      map[string][]string
	}{
		{
			"blocker rule group, as a table-rule reference", "blocker", "validation_problem",
			[]string{"--problem-dataset-rule-id", "table-rule/" + problemRuleID},
			map[string][]string{"problem_dataset_rule_id": {problemRuleID}},
		},
		{
			"warning field group", "warning", "validation_problem",
			[]string{"--problem-field-names", "email", "--problem-field-names", "phone"},
			map[string][]string{"problem_field_names": {"email", "phone"}},
		},
		{"whole-row group", "blocker", wholeRowProblemType, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"1", "--is-bad-data", "--severity", tc.severity, "--problem-issue-type", tc.issueType}, tc.args...)
			saw := false
			runData(t, args, func(w http.ResponseWriter, r *http.Request) {
				saw = true
				query := r.URL.Query()
				if got := query.Get("severity"); got != tc.severity {
					t.Errorf("severity = %q, want %s", got, tc.severity)
				}
				if query.Has("problem_kind") {
					t.Errorf("problem_kind sent: %s", r.URL.RawQuery)
				}
				if got := query.Get("problem_issue_type"); got != tc.issueType {
					t.Errorf("problem_issue_type = %q, want %s", got, tc.issueType)
				}
				for _, key := range []string{"problem_dataset_rule_id", "problem_field_names"} {
					if got, want := query[key], tc.want[key]; !slices.Equal(got, want) {
						t.Errorf("%s = %v, want %v", key, got, want)
					}
				}
				testutil.RespondJSON(w, http.StatusOK, sampleGetData())
			})
			if !saw {
				t.Fatal("no data request")
			}
		})
	}
}

// No problem-group flag, no severity parameter: the server reads an absent
// severity as "no problem group".
func TestGetDataOmitsSeverityWithoutAProblemGroup(t *testing.T) {
	saw := false
	runData(t, []string{"1", "--is-bad-data"}, func(w http.ResponseWriter, r *http.Request) {
		saw = true
		if q := r.URL.Query(); q.Has("severity") || q.Has("problem_kind") {
			t.Errorf("problem-group parameter sent without its flags: %s", r.URL.RawQuery)
		}
		testutil.RespondJSON(w, http.StatusOK, sampleGetData())
	})
	if !saw {
		t.Fatal("no data request")
	}
}

func TestGetThirdPartyDataSendsAWholeRowProblemGroup(t *testing.T) {
	mock := dataTestMock(t)
	var query url.Values
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/third-party/datasets/42/data", func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(`{"dataset_name":"shared","fields":["id"],"labels":[null],`+
			`"field_types":["integer"],"field_display_formats":[null],"results":[[1]],"total_page_count":1,"total_rows":1}`))
	})
	out, err := execData(t, []string{"--table-id", "42", "--shared", "--is-bad-data", "--severity", "blocker",
		"--problem-issue-type", wholeRowProblemType})
	if err != nil {
		t.Fatalf("exit code = %d, err = %v\noutput:\n%s", qerrors.GetExitCode(err), err, out)
	}
	if query.Get("severity") != "blocker" || query.Get("problem_issue_type") != wholeRowProblemType {
		t.Errorf("third-party query = %v, want blocker severity and %s issue type", query, wholeRowProblemType)
	}
	for _, key := range []string{"problem_dataset_rule_id", "problem_field_names", "problem_kind"} {
		if query.Has(key) {
			t.Errorf("unexpected %s in third-party query: %v", key, query)
		}
	}
}

func TestGetDataRefusesAPartialProblemGroup(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"severity alone", []string{"--severity", "blocker"}, "a problem group needs"},
		{"issue type alone", []string{"--problem-issue-type", wholeRowProblemType}, "a problem group needs"},
		{"no severity", []string{"--problem-issue-type", "validation_problem", "--problem-field-names", "email"}, "a problem group needs"},
		{"rule and fields", []string{"--severity", "blocker", "--problem-issue-type", "validation_problem",
			"--problem-dataset-rule-id", problemRuleID, "--problem-field-names", "email"}, "cannot be used together"},
		{"severity outside the enum", []string{"--severity", "alert", "--problem-issue-type", "x", "--problem-field-names", "email"}, "--severity"},
		{"removed problem-kind", []string{"--problem-kind", "alert", "--problem-issue-type", "x", "--problem-field-names", "email"}, "problem-kind"},
		{"malformed rule id", []string{"--severity", "blocker", "--problem-issue-type", "x", "--problem-dataset-rule-id", "not-a-uuid"}, "--problem-dataset-rule-id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := dataTestMock(t)
			_, err := execData(t, append([]string{"orders", "--is-bad-data"}, tc.args...))
			if err == nil || qerrors.GetExitCode(err) != qerrors.ExitBadUsage {
				t.Fatalf("error = %v, want exit 2", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want it to mention %q", err, tc.want)
			}
			if got := mock.Requests(); len(got) != 0 {
				t.Errorf("requests = %v, want none before refusal", got)
			}
		})
	}
}

func TestGetDataProblemGroupRequiresQuarantine(t *testing.T) {
	mock := dataTestMock(t)
	_, err := execData(t, []string{"orders", "--severity", "blocker", "--problem-issue-type", wholeRowProblemType})
	if err == nil || qerrors.GetExitCode(err) != qerrors.ExitBadUsage {
		t.Fatalf("error = %v, want exit 2", err)
	}
	if !strings.Contains(err.Error(), "--is-bad-data") {
		t.Errorf("error = %v, want --is-bad-data advice", err)
	}
	if got := mock.Requests(); len(got) != 0 {
		t.Errorf("requests = %v, want none before refusal", got)
	}
}
