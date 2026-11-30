package describe

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/rule_runs"
	"github.com/qlustered/qctl/internal/testutil"
	"gopkg.in/yaml.v3"
)

const ruleRunDetailPath = "/api/orgs/" + testOrgID + "/rule-runs/4712"

// ruleRunDetail is a skipped missing-record pass with one configured rule.
const ruleRunDetail = `{"id":4712,"manifest_id":"aaaa0000-0000-0000-0000-000000000001","dataset_id":42,` +
	`"data_source_model_id":7,"run_kind":"missing_record","state":"finished","ingestion_job_id":311,` +
	`"composite_run_job_id":null,"dry_run_job_id":null,"rows_evaluated":0,"rows_not_evaluated":0,` +
	`"rows_clean":0,"rows_bad":0,"guest_failure_count":0,"skip_reason":"key_drop_released",` +
	`"started_at":"2026-11-12T10:00:00Z","finished_at":"2026-11-12T10:00:05Z",` +
	`"organization_id":"` + testOrgID + `","attempt_id":5,"worker_job_id":null,"stored_item_id":88,` +
	`"stored_item_signature":"9f2a","settings_model_version_id":3,"dataset_version_id":4,` +
	`"execution_context":{"seed":17},"rule_load_errors":null,"artifacts_used":[],` +
	`"manifest":{"id":"aaaa0000-0000-0000-0000-000000000001","organization_id":"` + testOrgID + `",` +
	`"dataset_id":42,"manifest_sha256":"beef","rule_count":1,"created_at":"2026-11-01T00:00:00Z",` +
	`"environment":{"python":"3.13"},"entries":[{"position":0,"instance_name":"no_gaps",` +
	`"family_slug":"missing_record","release":"1.2.0","rule_kind":"cross_period",` +
	`"dataset_rule_id":"bbbb0000-0000-0000-0000-000000000001","dataset_rule_state":"enabled",` +
	`"dataset_rule_version_id":9,"rule_family_id":"cccc0000-0000-0000-0000-000000000001",` +
	`"rule_revision_id":"dddd0000-0000-0000-0000-000000000001","rule_revision_state":"enabled",` +
	`"code_sha256":"c0de","params":{"k":2},"row_filter":null,"data_matrix_digests":null}]}}`

func runDescribeRuleRun(t *testing.T, status int, args ...string) (string, error) {
	t.Helper()
	mock := replayDescribeEnv(t)
	mock.RegisterHandler(http.MethodGet, ruleRunDetailPath, func(w http.ResponseWriter, _ *http.Request) {
		if status != http.StatusOK {
			testutil.RespondError(w, status, "Rule run 4712 can not be found.")
			return
		}
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(ruleRunDetail))
	})
	root := setupRuleRunReplayTestCommand()
	for _, c := range root.Commands() {
		if c.Name() == "describe" {
			c.AddCommand(NewRuleRunCommand())
		}
	}
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs(append([]string{"describe", "rule-run"}, args...))
	err := root.Execute()
	return out.String(), err
}

func TestDescribeRuleRun_YAMLView(t *testing.T) {
	out, err := runDescribeRuleRun(t, http.StatusOK, "4712")
	if err != nil {
		t.Fatalf("describe rule-run: %v", err)
	}
	var view rule_runs.RunView
	if err := yaml.Unmarshal([]byte(out), &view); err != nil {
		t.Fatalf("yaml: %v\n%s", err, out)
	}
	if view.Kind != rule_runs.ManifestKind || view.Metadata.Name != "rule-run-4712" {
		t.Errorf("kind/name = %s/%s", view.Kind, view.Metadata.Name)
	}
	if view.Status.SkipReason != "key_drop_released" || view.Status.SkipNote == "" {
		t.Errorf("skip = %q / %q, want key_drop_released with a note", view.Status.SkipReason, view.Status.SkipNote)
	}
	if j := view.Spec.Jobs.IngestionJobID; j == nil || *j != 311 {
		t.Errorf("jobs.ingestion_job_id = %v, want 311", j)
	}
	if f := view.Spec.FileID; f == nil || *f != 88 {
		t.Errorf("file_id = %v, want 88", f)
	}
	rules := view.Spec.Manifest.Rules
	if len(rules) != 1 || rules[0].InstanceName != "no_gaps" || rules[0].TableRuleID != "bbbb0000-0000-0000-0000-000000000001" {
		t.Fatalf("manifest rules = %+v", rules)
	}
	if rules[0].Params != nil || rules[0].CodeSha256 != nil || view.Spec.Manifest.Environment != nil {
		t.Errorf("default view carries -v detail:\n%s", out)
	}
}

func TestDescribeRuleRun_VerboseAddsRuleDetail(t *testing.T) {
	out, err := runDescribeRuleRun(t, http.StatusOK, "4712", "-v", "-o", "json")
	if err != nil {
		t.Fatalf("describe rule-run -v: %v", err)
	}
	var view rule_runs.RunView
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	r := view.Spec.Manifest.Rules[0]
	if r.CodeSha256 == nil || *r.CodeSha256 != "c0de" || r.Params == nil || (*r.Params)["k"] != float64(2) {
		t.Errorf("-v rule = %+v", r)
	}
	if view.Spec.Manifest.Environment["python"] != "3.13" {
		t.Errorf("-v environment = %v", view.Spec.Manifest.Environment)
	}
}

func TestDescribeRuleRun_Errors(t *testing.T) {
	if _, err := runDescribeRuleRun(t, http.StatusNotFound, "4712"); qerrors.GetExitCode(err) != qerrors.ExitNotFound {
		t.Errorf("404: exit = %d (%v), want %d", qerrors.GetExitCode(err), err, qerrors.ExitNotFound)
	}
	_, err := runDescribeRuleRun(t, http.StatusOK, "abc")
	if qerrors.GetExitCode(err) != qerrors.ExitBadUsage {
		t.Errorf("non-integer id: exit = %d (%v), want %d", qerrors.GetExitCode(err), err, qerrors.ExitBadUsage)
	}
	if err != nil && !strings.Contains(err.Error(), "rule run id") {
		t.Errorf("non-integer id message = %v", err)
	}
}
