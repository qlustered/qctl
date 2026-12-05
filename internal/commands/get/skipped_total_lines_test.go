package get

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/config"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

const skippedTotalLinesRoute = "/api/orgs/" + testOrgID + "/stored-items/311/skipped-total-lines"

const skippedTotalLineRecord = `{"row_number":5,"words":["total","sum"],"values":[` +
	`{"field_name":"label","value":"Grand\ntotal"},{"field_name":"premium","value":"1,200"},` +
	`{"field_name":"email","value":"a***@x.com"},{"field_name":"note","value":null}]}`

type skippedTotalLinesMock struct {
	*testutil.MockAPIServer
	query url.Values
}

func mockSkippedTotalLines(t *testing.T, status int, body string) *skippedTotalLinesMock {
	t.Helper()
	env := testutil.NewTestEnv(t)
	t.Cleanup(env.Cleanup)
	mock := &skippedTotalLinesMock{MockAPIServer: testutil.NewMockAPIServer()}
	t.Cleanup(mock.Close)
	key, err := config.NormalizeEndpointKey(mock.Server.URL)
	if err != nil {
		t.Fatal(err)
	}
	env.SetupConfigWithOrg(mock.Server.URL, "test@example.com", testOrgID)
	env.SetupCredential(key, testOrgID, "test-token")
	mock.RegisterHandler(http.MethodGet, skippedTotalLinesRoute, func(w http.ResponseWriter, r *http.Request) {
		mock.query = r.URL.Query()
		if status == http.StatusOK {
			testutil.RespondJSON(w, status, json.RawMessage(body))
			return
		}
		testutil.RespondError(w, status, "refused")
	})
	return mock
}

func runGetSkippedTotalLines(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := newTestRootCmd()
	root.PersistentFlags().String("columns", "", "")
	root.SilenceUsage, root.SilenceErrors = true, true
	root.AddCommand(NewCommand())
	cmdutil.TypeArgsErrors(root)
	cmdutil.StripKindRefs(root)
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(append([]string{"get", "skipped-total-lines"}, args...))
	err = root.Execute()
	return out.String(), errOut.String(), err
}

func TestGetSkippedTotalLines_Table(t *testing.T) {
	mock := mockSkippedTotalLines(t, http.StatusOK, `{"page":1,"total_rows":51,"results":[`+skippedTotalLineRecord+`]}`)
	out, stderr, err := runGetSkippedTotalLines(t, "311")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"LINE", "WORDS", "VALUES", "total, sum", "label=Grand total, premium=1,200, email=a***@x.com, note="} {
		if !strings.Contains(out, want) {
			t.Errorf("table lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(stderr, "use --page 2.") {
		t.Errorf("stderr = %q, want a next-page hint", stderr)
	}
	requests := mock.Requests()
	if len(requests) != 1 || mock.query.Get("page") != "1" || mock.query.Get("limit") != "50" {
		t.Errorf("requests = %v, query = %v, want one with page 1 and limit 50", requests, mock.query)
	}
}

func TestGetSkippedTotalLines_StructuredPage(t *testing.T) {
	mock := mockSkippedTotalLines(t, http.StatusOK, `{"page":2,"total_rows":3,"results":[`+skippedTotalLineRecord+`]}`)
	jsonOut, _, err := runGetSkippedTotalLines(t, "file/311", "--page", "2", "--limit", "1", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	requests := mock.Requests()
	if len(requests) != 1 || mock.query.Get("page") != "2" || mock.query.Get("limit") != "1" {
		t.Errorf("requests = %v, query = %v, want one with page 2 and limit 1", requests, mock.query)
	}
	var got, want any
	if err := json.Unmarshal([]byte(jsonOut), &got); err != nil {
		t.Fatal(err)
	}
	expected := `{"kind":"List","items":[` + skippedTotalLineRecord + `],"page":2,"limit":1,"total":3,"next_page":3}`
	if err := json.Unmarshal([]byte(expected), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("JSON = %s, want %s", jsonOut, expected)
	}
	yamlOut, _, err := runGetSkippedTotalLines(t, "311", "--page", "2", "--limit", "1", "-o", "yaml")
	if err != nil {
		t.Fatal(err)
	}
	testutil.AssertYAMLReadsAsJSON(t, yamlOut, jsonOut)
}

func TestGetSkippedTotalLines_Empty(t *testing.T) {
	mockSkippedTotalLines(t, http.StatusOK, `{"page":1,"total_rows":0,"results":[]}`)
	out, stderr, err := runGetSkippedTotalLines(t, "311")
	if err != nil || out != "" || !strings.Contains(stderr, "No skipped total lines") {
		t.Fatalf("stdout = %q, stderr = %q, err = %v", out, stderr, err)
	}
	out, _, err = runGetSkippedTotalLines(t, "311", "-o", "json")
	if err != nil || !strings.Contains(out, `"items": []`) || !strings.Contains(out, `"next_page": null`) {
		t.Errorf("JSON = %q, err = %v", out, err)
	}
}

func TestGetSkippedTotalLines_BadUsageBeforeCredentials(t *testing.T) {
	env := testutil.NewTestEnv(t)
	t.Cleanup(env.Cleanup)
	for _, args := range [][]string{nil, {"0"}, {"report.csv"}, {"table/311"}, {"311", "--limit", "101"}} {
		_, _, err := runGetSkippedTotalLines(t, args...)
		if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
			t.Errorf("args %v: exit %d, want 2: %v", args, code, err)
		}
	}
}

func TestGetSkippedTotalLines_HTTPErrorCodes(t *testing.T) {
	for _, tc := range []struct{ status, exitCode int }{
		{http.StatusNotFound, qerrors.ExitNotFound},
		{http.StatusForbidden, qerrors.ExitUnauthorized},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			mockSkippedTotalLines(t, tc.status, "")
			out, _, err := runGetSkippedTotalLines(t, "311", "-o", "json")
			if code := qerrors.GetExitCode(err); code != tc.exitCode || out != "" {
				t.Errorf("stdout = %q, exit %d, want empty stdout and exit %d: %v", out, code, tc.exitCode, err)
			}
		})
	}
}
