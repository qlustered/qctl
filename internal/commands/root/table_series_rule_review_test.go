package root

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/apierror"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

const typedRuleReviewFields = `"summary":{"state":"changed_since_approval","can_approve":false,
    "requested_by_me_at":"2026-11-05T10:00:00+01:00","waiting_reports_count":2},
  "approvers":[{"name":"Sam","user_id":"` + ruleApproverID + `"}],
  "review":{
    "tables":[{"name":"November","dataset_id":9007199254740993,"period_key":"2026-11","configuration":1,"rule_count":2,"matches_approval":false}],
    "table_configurations_differ":true,"waiting_reports":{"files":2,"report_updates":1},
    "changes":{"changed_count":1,"removed_count":1,"removed":[{"name":"Old dates","tables":[{"dataset_id":42,"name":"October","period_key":"2026-10"}]}]},
    "rules":[{"name":"Premium bounds","rule_name":"Premium Range","state":"enabled","release":"v2","severity":"Warning",
      "row_filter":"Region is masked","change":"changed","changed_parts":["parameters","row_filter"],
      "parameters":[{"name":"max","label":"Maximum","value":"[masked]"}],"masked_fields":["premium"],
      "before":{"release":"v1","state":"enabled","parameters":[{"name":"max","label":"Maximum","value":null}]}}]
  }`

func TestDescribeTableSeriesRuleApproval(t *testing.T) {
	record := strings.Replace(ruleApprovalRecord, `"approved":false`, `"approved":false,`+typedRuleReviewFields, 1)
	for _, format := range []string{"table", "json", "yaml", "name"} {
		t.Run(format, func(t *testing.T) {
			mock := ruleApprovalServer(t, record)
			out, err := runRoot(t, "describe", "table-series", seriesTestID, "--rule-approval", "-o", format)
			if err != nil {
				t.Fatal(err)
			}
			if got := mock.Requests(); !reflect.DeepEqual(got, []string{"GET " + ruleApprovalPath}) {
				t.Fatalf("requests = %v", got)
			}
			switch format {
			case "table":
				for _, field := range []string{
					"changed_since_approval", "Can approve: false", "2026-11-05T09:00:00Z", "Other approver: \"Sam\"",
					"files 2, report updates 1", "configurations differ", "table/9007199254740993", "matches approval: false",
					"1 changed, 1 removed", "Removed \"Old dates\"", "\"Premium bounds\"", "parameters\" \"row_filter",
					"Current configuration", "Approved configuration", "Release: \"v1\"", "Region is masked",
					"Maximum\" (max): null", "Maximum\" (max): \"[masked]\"",
				} {
					if !strings.Contains(out, field) {
						t.Errorf("missing %q in %s", field, out)
					}
				}
			case "json":
				assertSeriesJSON(t, out, record)
			case "yaml":
				testutil.AssertYAMLReadsAsJSON(t, out, record)
			case "name":
				if out != "table-series/"+seriesTestID+"\n" {
					t.Errorf("output = %q", out)
				}
			}
		})
	}
}

func TestGetTableSeriesRuleApprovalSummaryColumns(t *testing.T) {
	record := strings.Replace(ruleApprovalRecord, `"approved":false`, `"approved":false,`+typedRuleReviewFields, 1)
	ruleApprovalServer(t, record)
	t.Cleanup(func() { resetPersistentFlag(t, GetRootCmd(), "columns", "") })
	out, err := runRoot(t, "get", "table-series", seriesTestID, "--rule-approval",
		"--columns", "state,can_approve,requested_by_me_at,waiting_reports_count")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(strings.Fields(out), " "), "changed_since_approval false 2026-11-05T09:00:00Z 2") {
		t.Errorf("summary columns = %q", out)
	}
}

func TestDescribeTableSeriesRuleApprovalRejectsPeriod(t *testing.T) {
	if err := runOutsideGetWithoutContext(t, "describe", "table-series", seriesTestID, "--rule-approval", "--period", "2026-11"); qerrors.GetExitCode(err) != 2 {
		t.Fatalf("exit = %d, error = %v", qerrors.GetExitCode(err), err)
	}
}

func TestRequestTableSeriesRuleApproval(t *testing.T) {
	const path = ruleApprovalPath + "/requests"
	for _, tc := range []struct {
		name, format, message, ref string
		alreadyRequested           bool
	}{
		{name: "requested by UUID", format: "table", ref: seriesTestID},
		{name: "already requested by series reference", format: "table", ref: "table-series/" + seriesTestID, alreadyRequested: true},
		{name: "JSON by name with message", format: "json", ref: "Monthly bordereau", message: "Please review by Monday."},
		{name: "YAML with max-length Unicode message", format: "yaml", ref: seriesTestID, message: strings.Repeat("é", 2000)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := ruleApprovalServer(t, ruleApprovalRecord)
			var note *string
			args := []string{"table-series", "request-rule-approval", tc.ref, "-o", tc.format}
			if tc.message != "" {
				note = &tc.message
				args = append(args, "--message", tc.message)
			}
			result := map[string]any{
				"id": 19, "series_id": seriesTestID, "requested_by_id": ruleApproverID, "message": note,
				"created_at": "2026-11-05T09:00:00Z", "notified_count": 3, "already_requested": tc.alreadyRequested,
			}
			mock.RegisterHandler("POST", path, func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				var sent any
				if note != nil {
					sent = *note
				}
				if !reflect.DeepEqual(body, map[string]any{"message": sent}) {
					t.Errorf("request body = %v", body)
				}
				testutil.RespondJSON(w, http.StatusOK, result)
			})
			out, err := runRoot(t, args...)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"POST " + path}
			if tc.ref == "Monthly bordereau" {
				want = append([]string{"GET " + seriesTestPath}, want...)
			}
			if got := mock.Requests(); !reflect.DeepEqual(got, want) {
				t.Errorf("requests = %v, want %v", got, want)
			}
			expectedJSON, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			switch tc.format {
			case "json":
				assertSeriesJSON(t, out, string(expectedJSON))
			case "yaml":
				testutil.AssertYAMLReadsAsJSON(t, out, string(expectedJSON))
			case "table":
				if tc.alreadyRequested {
					if !strings.Contains(out, "already requested today (request 19)") || strings.Contains(out, "notified") {
						t.Errorf("repeat result = %q", out)
					}
				} else if !strings.Contains(out, "requested (request 19, notified 3)") {
					t.Errorf("new result = %q", out)
				}
			}
		})
	}
}

func TestRequestTableSeriesRuleApprovalRefusals(t *testing.T) {
	t.Run("message length is checked before authentication", func(t *testing.T) {
		err := runOutsideGetWithoutContext(t, "table-series", "request-rule-approval", seriesTestID, "--message", strings.Repeat("é", 2001))
		if qerrors.GetExitCode(err) != 2 {
			t.Fatalf("exit = %d, error = %v", qerrors.GetExitCode(err), err)
		}
	})
	t.Run("backend conflict code is preserved", func(t *testing.T) {
		mock := ruleApprovalServer(t, ruleApprovalRecord)
		const code = "SERIES_RULES_NO_OTHER_APPROVER"
		mock.RegisterHandler("POST", ruleApprovalPath+"/requests", func(w http.ResponseWriter, _ *http.Request) {
			testutil.RespondJSON(w, http.StatusConflict, json.RawMessage(`{"detail":{"msg":"Nobody else can approve these rules.","error_code":"`+code+`"}}`))
		})
		out, err := runRoot(t, "table-series", "request-rule-approval", seriesTestID, "-o", "json")
		if qerrors.GetExitCode(err) != 2 || apierror.ErrorCodeOf(err) != code || out != "" {
			t.Fatalf("exit = %d, code = %q, stdout = %q, error = %v", qerrors.GetExitCode(err), apierror.ErrorCodeOf(err), out, err)
		}
	})
}
