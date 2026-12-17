package get

import (
	"bytes"
	"encoding/json"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/config"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

const fileChangesRoute = "/api/orgs/" + testOrgID + "/stored-items/412/changes"

// fileChangesPreview is an atlas-shaped preview as FastAPI sends it: schema
// field order, compact separators, raw UTF-8 masks (mask_cell: "•••••" + the
// last 4 characters) and explicit nulls. The key map's order differs from
// key_columns, and every list holds fewer keys than its count allows only
// where detail_limit caps it.
const fileChangesPreview = `{"kind":"preview","computed_at":"2026-12-14T09:30:00.123456Z","replaced_stored_item_id":398,` +
	`"key_columns":["region","policy_id"],"added_count":3,"removed_count":1,"changed_count":2,"unchanged_count":40,` +
	`"conflict_cell_count":1,"detail_limit":2,` +
	`"added":[{"key":{"policy_id":"•••••0001","region":"EU"},"cells":[]},` +
	`{"key":{"policy_id":"•••••0002","region":null},"cells":[]}],` +
	`"removed":[{"key":{"policy_id":"•••••0009","region":"US"},"cells":[]}],` +
	`"changed":[{"key":{"policy_id":"•••••0003","region":"EU"},"cells":[` +
	`{"field_name":"premium","old_value":"100.00","new_value":"120.50","is_conflict":false},` +
	`{"field_name":"ssn","old_value":"•••••6789","new_value":"•••••4321","is_conflict":false},` +
	`{"field_name":"note","old_value":null,"new_value":"late fee","is_conflict":false}]},` +
	`{"key":{"policy_id":"•••••0004","region":"US"},"cells":[` +
	`{"field_name":"status","old_value":"active","new_value":null,"is_conflict":true}]}],` +
	`"findings":null}`

const fileChangesPreviewReport = `File 412: preview — what releasing the held file would change, computed when it was held
Computed: 2026-12-14T09:30:00Z (REL)
Replaces: file 398
Key columns: region, policy_id

Added:     3
Removed:   1
Changed:   2
Unchanged: 40
Conflicting cells: 1

ADDED (2 of 3 shown; the record keeps at most 2)
  region=EU, policy_id=•••••0001
  region=(blank), policy_id=•••••0002

REMOVED (1)
  region=US, policy_id=•••••0009

CHANGED (2)
  region=EU, policy_id=•••••0003
    premium: 100.00 -> 120.50
    ssn: •••••6789 -> •••••4321
    note: (blank) -> "late fee"
  region=US, policy_id=•••••0004
    status: active -> (blank)   [conflict: keeps a person's fix against the file's value]
`

// fileChangesLoad is an atlas-shaped load record of a file that replaced no
// loaded file: no added or removed keys, a changed list capped by
// detail_limit, and findings whose resolved list is capped too.
const fileChangesLoad = `{"kind":"load","computed_at":"2026-12-15T08:00:00Z","replaced_stored_item_id":null,` +
	`"key_columns":["policy_id"],"added_count":0,"removed_count":0,"changed_count":3,"unchanged_count":12,` +
	`"conflict_cell_count":0,"detail_limit":1,"added":[],"removed":[],` +
	`"changed":[{"key":{"policy_id":"P-7"},"cells":[` +
	`{"field_name":"amount","old_value":"","new_value":"(blank)","is_conflict":false}]}],` +
	`"findings":{"resolved_issue_ids":[7,9],"kept_issue_ids":[12],"new_issue_ids":[],` +
	`"resolved_count":5,"kept_count":1,"new_count":0}}`

const fileChangesLoadReport = `File 412: load — what loading the file changed
Computed: 2026-12-15T08:00:00Z (REL)
Replaces: -
Key columns: policy_id

Added:     0
Removed:   0
Changed:   3
Unchanged: 12
Conflicting cells: 0

CHANGED (1 of 3 shown; the record keeps at most 1)
  policy_id=P-7
    amount: "" -> "(blank)"

FINDINGS
  resolved: 2 of 5 shown  issues 7, 9
  kept:    1  issues 12
  new:     0
`

// fileChangesNotFound is atlas's 404 for a file with no record.
const fileChangesNotFound = `{"detail":{"msg":"file id 412 has no record of what it changes."}}`

type fileChangesEnv struct {
	mock     *testutil.MockAPIServer
	requests int
	status   int
	body     string
}

func newFileChangesEnv(t *testing.T, body string) *fileChangesEnv {
	t.Helper()
	te := testutil.NewTestEnv(t)
	t.Cleanup(te.Cleanup)
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)
	key, _ := config.NormalizeEndpointKey(mock.Server.URL)
	te.SetupConfigWithOrg(mock.Server.URL, "test@example.com", testOrgID)
	te.SetupCredential(key, testOrgID, "test-token")

	e := &fileChangesEnv{mock: mock, status: http.StatusOK, body: body}
	mock.RegisterHandler("GET", fileChangesRoute, func(w http.ResponseWriter, _ *http.Request) {
		e.requests++
		// Written as raw bytes, so the body the command sees is the one the
		// test holds.
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(e.status)
		_, _ = w.Write([]byte(e.body))
	})
	return e
}

func runGetFileChanges(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := newTestRootCmd()
	root.SilenceUsage, root.SilenceErrors = true, true
	getCmd := &cobra.Command{Use: "get"}
	getCmd.AddCommand(NewFileChangesCommand())
	root.AddCommand(getCmd)
	cmdutil.TypeArgsErrors(root)
	cmdutil.StripKindRefs(root)
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(append([]string{"get", "file-changes"}, args...))
	err = root.Execute()
	return out.String(), errOut.String(), err
}

var computedRelative = regexp.MustCompile(`(?m)^(Computed: \S+) \(.*\)$`)

// normalizeComputed replaces the relative age, which moves with the clock.
func normalizeComputed(report string) string {
	return computedRelative.ReplaceAllString(report, "$1 (REL)")
}

func TestGetFileChanges_PreviewReport(t *testing.T) {
	e := newFileChangesEnv(t, fileChangesPreview)

	out, stderr, err := runGetFileChanges(t, "412")
	if err != nil {
		t.Fatalf("get file-changes: %v\n%s", err, stderr)
	}
	if got := normalizeComputed(out); got != fileChangesPreviewReport {
		t.Errorf("report =\n%s\nwant\n%s", got, fileChangesPreviewReport)
	}
	if strings.Contains(out, "FINDINGS") {
		t.Errorf("a preview with null findings printed a FINDINGS section:\n%s", out)
	}
	if e.requests != 1 {
		t.Errorf("requests = %d, want 1", e.requests)
	}
}

func TestGetFileChanges_LoadReport(t *testing.T) {
	newFileChangesEnv(t, fileChangesLoad)

	out, stderr, err := runGetFileChanges(t, "412")
	if err != nil {
		t.Fatalf("get file-changes: %v\n%s", err, stderr)
	}
	if got := normalizeComputed(out); got != fileChangesLoadReport {
		t.Errorf("report =\n%s\nwant\n%s", got, fileChangesLoadReport)
	}
}

// A load record whose findings are all empty still has findings: the section
// shows, with zero counts, rather than vanishing like a preview's.
func TestGetFileChanges_EmptyFindingsStillShow(t *testing.T) {
	newFileChangesEnv(t, strings.Replace(fileChangesLoad,
		`"findings":{"resolved_issue_ids":[7,9],"kept_issue_ids":[12],"new_issue_ids":[],"resolved_count":5,"kept_count":1,"new_count":0}`,
		`"findings":{"resolved_issue_ids":[],"kept_issue_ids":[],"new_issue_ids":[],"resolved_count":0,"kept_count":0,"new_count":0}`, 1))

	out, stderr, err := runGetFileChanges(t, "412")
	if err != nil {
		t.Fatalf("get file-changes: %v\n%s", err, stderr)
	}
	if want := "FINDINGS\n  resolved: 0\n  kept:    0\n  new:     0\n"; !strings.HasSuffix(out, want) {
		t.Errorf("report does not end with %q:\n%s", want, out)
	}
}

func TestGetFileChanges_FileRefForm(t *testing.T) {
	e := newFileChangesEnv(t, fileChangesPreview)

	out, stderr, err := runGetFileChanges(t, "file/412")
	if err != nil {
		t.Fatalf("get file-changes file/412: %v\n%s", err, stderr)
	}
	if e.requests != 1 || !strings.HasPrefix(out, "File 412: preview") {
		t.Errorf("requests = %d, output:\n%s", e.requests, out)
	}
}

func TestGetFileChanges_BadArgsSendNothing(t *testing.T) {
	for name, args := range map[string][]string{
		"name":      {"orders.csv"},
		"zero":      {"0"},
		"table ref": {"table/412"},
		"no file":   {},
	} {
		t.Run(name, func(t *testing.T) {
			e := newFileChangesEnv(t, fileChangesPreview)
			_, _, err := runGetFileChanges(t, args...)
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Errorf("exit %d, want %d (err %v)", code, qerrors.ExitBadUsage, err)
			}
			if e.requests != 0 {
				t.Errorf("sent %d requests, want none", e.requests)
			}
		})
	}
}

// -o json prints the server's body indented and nothing else: key order,
// nulls, the absent-vs-null findings and the masks' raw UTF-8 as sent.
func TestGetFileChanges_JSONIsTheBodyAsSent(t *testing.T) {
	for name, body := range map[string]string{"preview": fileChangesPreview, "load": fileChangesLoad} {
		t.Run(name, func(t *testing.T) {
			newFileChangesEnv(t, body)
			out, stderr, err := runGetFileChanges(t, "412", "-o", "json")
			if err != nil {
				t.Fatalf("get file-changes -o json: %v\n%s", err, stderr)
			}
			var want bytes.Buffer
			if err := json.Indent(&want, []byte(body), "", "  "); err != nil {
				t.Fatal(err)
			}
			want.WriteByte('\n')
			if out != want.String() {
				t.Errorf("-o json =\n%s\nwant the body indented:\n%s", out, want.String())
			}
			var compact bytes.Buffer
			if err := json.Compact(&compact, []byte(out)); err != nil {
				t.Fatalf("-o json does not compact: %v", err)
			}
			if compact.String() != body {
				t.Errorf("-o json compacted =\n%s\nwant the body byte for byte:\n%s", compact.String(), body)
			}
		})
	}
}

func TestGetFileChanges_JSONKeepsNullsMasksAndOrder(t *testing.T) {
	newFileChangesEnv(t, fileChangesPreview)
	out, _, err := runGetFileChanges(t, "412", "-o", "json")
	if err != nil {
		t.Fatalf("get file-changes -o json: %v", err)
	}
	for _, want := range []string{`"findings": null`, `"region": null`, `"new_value": null`, `"•••••4321"`} {
		if !strings.Contains(out, want) {
			t.Errorf("-o json lacks %s:\n%s", want, out)
		}
	}
	if k, c := strings.Index(out, `"kind"`), strings.Index(out, `"computed_at"`); k < 0 || c < k {
		t.Errorf("kind at %d, computed_at at %d: want the server's field order", k, c)
	}
	if p, r := strings.Index(out, `"policy_id": "•••••0001"`), strings.Index(out, `"region": "EU"`); p < 0 || r < p {
		t.Errorf("key map order not kept:\n%s", out)
	}
}

// -o yaml decodes to the same document as the body: no field, null or mask
// lost.
func TestGetFileChanges_YAMLIsLossless(t *testing.T) {
	for name, body := range map[string]string{"preview": fileChangesPreview, "load": fileChangesLoad} {
		t.Run(name, func(t *testing.T) {
			newFileChangesEnv(t, body)
			out, stderr, err := runGetFileChanges(t, "412", "-o", "yaml")
			if err != nil {
				t.Fatalf("get file-changes -o yaml: %v\n%s", err, stderr)
			}
			var fromYAML any
			if err := yaml.Unmarshal([]byte(out), &fromYAML); err != nil {
				t.Fatalf("-o yaml does not decode: %v\n%s", err, out)
			}
			// Through JSON, so YAML's ints compare with JSON's numbers.
			reencoded, err := json.Marshal(fromYAML)
			if err != nil {
				t.Fatalf("yaml document does not encode as JSON: %v", err)
			}
			var got, want any
			if err := json.Unmarshal(reencoded, &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(body), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("-o yaml decodes to\n%v\nwant\n%v\nyaml:\n%s", got, want, out)
			}
		})
	}
}

// Neither a refusal nor a missing record is an empty diff: both are errors
// with their exit codes and nothing on stdout.
func TestGetFileChanges_ErrorsAreNotAnEmptyDiff(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		body     string
		want     int
		wantNote bool
	}{
		{"no record", http.StatusNotFound, fileChangesNotFound, qerrors.ExitNotFound, true},
		{"not granted", http.StatusForbidden, `{"detail":{"msg":"Forbidden"}}`, qerrors.ExitUnauthorized, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newFileChangesEnv(t, tc.body)
			e.status = tc.status
			out, _, err := runGetFileChanges(t, "412")
			if code := qerrors.GetExitCode(err); code != tc.want {
				t.Errorf("exit %d, want %d (err %v)", code, tc.want, err)
			}
			if out != "" {
				t.Errorf("stdout = %q, want nothing", out)
			}
			if err == nil {
				return
			}
			if got := strings.Contains(err.Error(), fileChangesNotFoundNote); got != tc.wantNote {
				t.Errorf("error carries the not-found note = %v, want %v:\n%v", got, tc.wantNote, err)
			}
		})
	}
}

func TestGetFileChanges_ErrorsPrintNothingInEveryFormat(t *testing.T) {
	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			e := newFileChangesEnv(t, fileChangesNotFound)
			e.status = http.StatusNotFound
			out, _, err := runGetFileChanges(t, "412", "-o", format)
			if code := qerrors.GetExitCode(err); code != qerrors.ExitNotFound {
				t.Errorf("exit %d, want %d (err %v)", code, qerrors.ExitNotFound, err)
			}
			if out != "" {
				t.Errorf("stdout = %q, want nothing", out)
			}
		})
	}
}
