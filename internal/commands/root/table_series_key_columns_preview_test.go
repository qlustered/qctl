package root

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

const keyColumnsPreviewVerb = "preview-key-columns"
const keyColumnsPreviewPath = periodOpsLegacyPath + "/key-columns-preview"

const keyColumnsPreviewResponse = `{"rows_checked":100000,"whole_table":false,"key_column_sets":[
 {"columns":["sku"],"duplicate_rows":9,"identical_rows":3,"blank_rows":4},
 {"columns":["Policy, ID","region"],"duplicate_rows":2,"identical_rows":0,"blank_rows":7}]}`

func keyColumnsPreviewServer(t *testing.T) *testutil.MockAPIServer {
	t.Helper()
	mock := tableSeriesTestServer(t)
	setCurrentContextProtected(t, nil)
	resetAllCommandFlags(t, "table-series", keyColumnsPreviewVerb)
	return mock
}

func TestTableSeriesPreviewKeyColumnsFormats(t *testing.T) {
	for _, format := range []string{"table", "json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			mock := keyColumnsPreviewServer(t)
			ref := seriesTestID
			requests := []string{"POST " + keyColumnsPreviewPath}
			if format == "table" {
				ref = "Monthly bordereau"
				requests = append([]string{"GET " + seriesTestPath}, requests...)
			}
			mock.RegisterHandler(http.MethodPost, keyColumnsPreviewPath, func(w http.ResponseWriter, r *http.Request) {
				requireEscapedPeriod(t, r)
				if got := r.Header.Get("Authorization"); got != "Bearer series-token" {
					t.Errorf("Authorization = %q", got)
				}
				var body api.SeriesPeriodKeyColumnsPreviewRequestSchema
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode preview body: %v", err)
				}
				want := [][]string{{"sku"}, {"Policy, ID", "region"}}
				if !reflect.DeepEqual(body.KeyColumnSets, want) {
					t.Errorf("key_column_sets = %v, want %v", body.KeyColumnSets, want)
				}
				testutil.RespondJSON(w, http.StatusOK, json.RawMessage(keyColumnsPreviewResponse))
			})
			out, err := runRoot(t, "table-series", keyColumnsPreviewVerb, ref, "--period", "FY/Z",
				"--key-columns", "sku", "--key-columns", `"Policy, ID",region`, "-o", format)
			if err != nil {
				t.Fatal(err)
			}
			if got := mock.Requests(); !reflect.DeepEqual(got, requests) {
				t.Errorf("requests = %v, want %v", got, requests)
			}
			switch format {
			case "table":
				for _, fragment := range []string{`["sku"]`, `["Policy, ID" "region"]`, "Rows checked: 100000 (partial scan"} {
					if !strings.Contains(out, fragment) {
						t.Errorf("output lacks %q:\n%s", fragment, out)
					}
				}
			case "json":
				assertSeriesJSON(t, out, keyColumnsPreviewResponse)
			case "yaml":
				testutil.AssertYAMLReadsAsJSON(t, out, keyColumnsPreviewResponse)
			}
		})
	}
}

func TestTableSeriesPreviewKeyColumnsRejectsBadUsageBeforeRequests(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"missing set", nil},
		{"empty set", []string{"--key-columns="}},
		{"repeated column", []string{"--key-columns=sku,sku"}},
		{"blank column", []string{"--key-columns=sku, "}},
		{"multiple records", []string{"--key-columns=sku\nregion"}},
		{"too many sets", []string{"--key-columns=a", "--key-columns=b", "--key-columns=c", "--key-columns=d", "--key-columns=e", "--key-columns=f"}},
		{"unsupported format", []string{"--key-columns=sku", "-o", "name"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := keyColumnsPreviewServer(t)
			args := append([]string{"table-series", keyColumnsPreviewVerb, seriesTestID, "--period", "FY/Z"}, tc.args...)
			_, err := runRoot(t, args...)
			if got := qerrors.GetExitCode(err); got != qerrors.ExitBadUsage {
				t.Fatalf("exit = %d (%v), want bad usage", got, err)
			}
			if got := mock.Requests(); len(got) != 0 {
				t.Errorf("requests = %v, want none", got)
			}
		})
	}
}

func TestTableSeriesPreviewKeyColumnsAPIRefusals(t *testing.T) {
	for _, tc := range []struct {
		status  int
		exit    int
		message string
	}{
		{http.StatusNotFound, qerrors.ExitNotFound, "Series has no such period."},
		{http.StatusConflict, qerrors.ExitBadUsage, "The period has no applied schema."},
		{http.StatusUnprocessableEntity, qerrors.ExitBadUsage, "The column is a rule output."},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			mock := keyColumnsPreviewServer(t)
			mock.RegisterHandler(http.MethodPost, keyColumnsPreviewPath, func(w http.ResponseWriter, _ *http.Request) {
				testutil.RespondJSON(w, tc.status, map[string]any{"detail": map[string]any{
					"msg": tc.message, "loc": []string{"body", "key_column_sets", "0"},
				}})
			})
			out, err := runRoot(t, "table-series", keyColumnsPreviewVerb, seriesTestID, "--period", "FY/Z", "--key-columns=sku", "-o", "json")
			if got := qerrors.GetExitCode(err); got != tc.exit || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("exit = %d (%v), want %d with %q", got, err, tc.exit, tc.message)
			}
			if out != "" {
				t.Errorf("stdout = %q, want empty", out)
			}
		})
	}
}
