package get

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/config"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

const ruleRunsRoute = "/api/orgs/" + testOrgID + "/datasets/42/rule-runs"

type ruleRunsEnv struct {
	queries []url.Values
	status  int
	resp    string
}

func newRuleRunsEnv(t *testing.T) *ruleRunsEnv {
	t.Helper()
	te := testutil.NewTestEnv(t)
	t.Cleanup(te.Cleanup)
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)
	key, _ := config.NormalizeEndpointKey(mock.Server.URL)
	te.SetupConfigWithOrg(mock.Server.URL, "test@example.com", testOrgID)
	te.SetupCredential(key, testOrgID, "test-token")
	registerTableResolve(mock, "orders", 42)

	e := &ruleRunsEnv{status: http.StatusOK, resp: ruleRunsPage}
	mock.RegisterHandler("GET", ruleRunsRoute, func(w http.ResponseWriter, r *http.Request) {
		e.queries = append(e.queries, r.URL.Query())
		if e.status != http.StatusOK {
			testutil.RespondError(w, e.status, "refused")
			return
		}
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(e.resp))
	})
	return e
}

// ruleRunsPage holds a skipped missing-record pass of an ingestion job and a
// running dry run.
const ruleRunsPage = `{"page":1,"total_rows":2,"results":[` +
	`{"id":4712,"manifest_id":"aaaa0000-0000-0000-0000-000000000001","dataset_id":42,"data_source_model_id":7,` +
	`"run_kind":"missing_record","state":"finished","ingestion_job_id":311,"composite_run_job_id":null,"dry_run_job_id":null,` +
	`"rows_evaluated":0,"rows_not_evaluated":0,"rows_clean":0,"rows_bad":0,"guest_failure_count":0,` +
	`"skip_reason":"key_drop_released","started_at":"2026-11-12T10:00:00Z","finished_at":"2026-11-12T10:00:05Z"},` +
	`{"id":4711,"manifest_id":"aaaa0000-0000-0000-0000-000000000002","dataset_id":42,"data_source_model_id":7,` +
	`"run_kind":"dry_run","state":"running","ingestion_job_id":null,"composite_run_job_id":null,"dry_run_job_id":900,` +
	`"rows_evaluated":120,"rows_not_evaluated":3,"rows_clean":100,"rows_bad":20,"guest_failure_count":2,` +
	`"skip_reason":null,"started_at":"2026-11-12T09:00:00Z","finished_at":null}]}`

func runGetRuleRuns(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := newTestRootCmd()
	root.PersistentFlags().String("columns", "", "")
	root.SilenceUsage, root.SilenceErrors = true, true
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return qerrors.Wrap(qerrors.ExitBadUsage, err, "")
	})
	getCmd := &cobra.Command{Use: "get"}
	getCmd.AddCommand(NewRuleRunsCommand())
	root.AddCommand(getCmd)
	cmdutil.TypeArgsErrors(root)
	cmdutil.StripKindRefs(root)
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(append([]string{"get", "rule-runs"}, args...))
	err = root.Execute()
	return out.String(), errOut.String(), err
}

func TestGetRuleRuns_Table(t *testing.T) {
	e := newRuleRunsEnv(t)

	out, stderr, err := runGetRuleRuns(t, "orders")
	if err != nil {
		t.Fatalf("get rule-runs: %v\n%s", err, stderr)
	}
	for _, want := range []string{
		"ID", "KIND", "STATE", "JOB", "EVALUATED", "CLEAN", "BAD", "SKIP-REASON", "STARTED", "FINISHED",
		"4712", "missing_record", "ingestion-job/311", "key_drop_released",
		"4711", "dry_run", "running", "dry-run-job/900",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, verboseOnly := range []string{"NOT-EVALUATED", "GUEST-FAILURES", "MANIFEST-ID"} {
		if strings.Contains(out, verboseOnly) {
			t.Errorf("default columns include -v column %s:\n%s", verboseOnly, out)
		}
	}
	if len(e.queries) != 1 {
		t.Fatalf("requests = %d, want 1", len(e.queries))
	}
	q := e.queries[0]
	if q.Get("page") != "1" || q.Get("limit") != "20" || q.Get("order_by") != "id" {
		t.Errorf("query = %v, want page 1, limit 20, order_by id", q)
	}
	for _, absent := range []string{"reverse", "run_kind", "ingestion_job_id", "composite_run_job_id", "started_after", "started_before"} {
		if q.Has(absent) {
			t.Errorf("query sends %s unasked: %v", absent, q)
		}
	}
}

func TestGetRuleRuns_VerboseAddsColumns(t *testing.T) {
	newRuleRunsEnv(t)

	out, stderr, err := runGetRuleRuns(t, "orders", "-v")
	if err != nil {
		t.Fatalf("get rule-runs -v: %v\n%s", err, stderr)
	}
	for _, want := range []string{"NOT-EVALUATED", "GUEST-FAILURES", "CLOUD-SOURCE-ID", "MANIFEST-ID", "aaaa0000-0000-0000-0000-000000000002"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestGetRuleRuns_FiltersMapToQueryParams(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		param string
		want  []string
	}{
		{"run kinds", []string{"--run-kind", "dry_run", "--run-kind", "missing_record"}, "run_kind", []string{"dry_run", "missing_record"}},
		{"ingestion job", []string{"--ingestion-job-id", "311"}, "ingestion_job_id", []string{"311"}},
		{"ingestion job ref", []string{"--ingestion-job-id", "ingestion-job/311"}, "ingestion_job_id", []string{"311"}},
		{"composite run job", []string{"--composite-run-job-id", "12"}, "composite_run_job_id", []string{"12"}},
		{"since", []string{"--since", "2026-11-01"}, "started_after", []string{"2026-11-01T00:00:00Z"}},
		{"until", []string{"--until", "2026-11-02T10:00:00Z"}, "started_before", []string{"2026-11-02T10:00:00Z"}},
		{"order by", []string{"--order-by", "started_at"}, "order_by", []string{"started_at"}},
		{"reverse flips the descending default", []string{"--reverse"}, "reverse", []string{"false"}},
		{"page and limit", []string{"--page", "3", "--limit", "5"}, "page", []string{"3"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newRuleRunsEnv(t)
			if _, stderr, err := runGetRuleRuns(t, append([]string{"--table", "orders"}, tc.args...)...); err != nil {
				t.Fatalf("get rule-runs %v: %v\n%s", tc.args, err, stderr)
			}
			if len(e.queries) != 1 {
				t.Fatalf("requests = %d, want 1", len(e.queries))
			}
			got := e.queries[0][tc.param]
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("%s = %v, want %v (query %v)", tc.param, got, tc.want, e.queries[0])
			}
		})
	}
}

func TestGetRuleRuns_BadFlagsExit2BeforeAnyRequest(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"unknown run kind", []string{"orders", "--run-kind", "nightly"}},
		{"unknown order by", []string{"orders", "--order-by", "rows_bad"}},
		{"bad since", []string{"orders", "--since", "yesterday"}},
		{"duration until", []string{"orders", "--until", "24h"}},
		{"zero limit", []string{"orders", "--limit", "0"}},
		{"zero ingestion job", []string{"orders", "--ingestion-job-id", "0"}},
		{"no table", nil},
		{"both table forms", []string{"orders", "--table-id", "42"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newRuleRunsEnv(t)
			_, _, err := runGetRuleRuns(t, tc.args...)
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Fatalf("exit = %d (%v), want %d", code, err, qerrors.ExitBadUsage)
			}
			if len(e.queries) != 0 {
				t.Errorf("sent %d list requests for a refused command line", len(e.queries))
			}
		})
	}
}

func TestGetRuleRuns_NamePrintsRefs(t *testing.T) {
	newRuleRunsEnv(t)

	out, stderr, err := runGetRuleRuns(t, "orders", "-o", "name")
	if err != nil {
		t.Fatalf("get rule-runs -o name: %v\n%s", err, stderr)
	}
	if out != "rule-run/4712\nrule-run/4711\n" {
		t.Errorf("-o name =\n%q", out)
	}
	ref, err := cmdutil.ParseKindRef("rule-run", "rule-run/4712")
	if err != nil || ref != "4712" {
		t.Errorf("ParseKindRef(rule-run/4712) = %q, %v; want the id back", ref, err)
	}
}

func TestGetRuleRuns_YAMLCarriesTheWireRecords(t *testing.T) {
	newRuleRunsEnv(t)

	out, stderr, err := runGetRuleRuns(t, "orders", "-o", "yaml")
	if err != nil {
		t.Fatalf("get rule-runs -o yaml: %v\n%s", err, stderr)
	}
	var doc struct {
		Items []map[string]any `yaml:"items"`
	}
	if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("yaml: %v\n%s", err, out)
	}
	if len(doc.Items) != 2 {
		t.Fatalf("items = %d, want 2:\n%s", len(doc.Items), out)
	}
	if got := doc.Items[0]["skip_reason"]; got != "key_drop_released" {
		t.Errorf("items[0].skip_reason = %v, want key_drop_released", got)
	}
	if got := doc.Items[1]["dry_run_job_id"]; got != 900 {
		t.Errorf("items[1].dry_run_job_id = %v, want 900", got)
	}
}

func TestGetRuleRuns_NotFoundExits3(t *testing.T) {
	e := newRuleRunsEnv(t)
	e.status = http.StatusNotFound

	_, _, err := runGetRuleRuns(t, "orders")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitNotFound {
		t.Fatalf("exit = %d (%v), want %d", code, err, qerrors.ExitNotFound)
	}
}
