package get

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/config"
	"github.com/qlustered/qctl/internal/datasets"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

const ignoreEntriesRoute = "/api/orgs/" + testOrgID + "/datasets/42/ignore-entries"

// ignoreEntriesBody is shaped as atlas's list_table_ignore_entries answers: the
// table's names (Memo with provenance, old_notes a deleted column's without),
// its word internal, then a cloud source's name Fax.
const ignoreEntriesBody = `[` +
	`{"kind":"name","scope":"table","owner_id":7,"intake_name":null,"entry":"Memo","provenance":{` +
	`"added_by_user_id":"cccc0000-0000-0000-0000-000000000003","added_by_name":"Ana B",` +
	`"added_at":"2026-11-01T08:30:00Z","reason":"Free\ntext","origin":"unexpected_field_drop"},"hidden_column":false},` +
	`{"kind":"name","scope":"table","owner_id":7,"intake_name":null,"entry":"old_notes","provenance":null,"hidden_column":true},` +
	`{"kind":"word","scope":"table","owner_id":7,"intake_name":null,"entry":"internal","provenance":{` +
	`"added_by_user_id":null,"added_by_name":null,"added_at":"2026-11-02T08:30:00Z","reason":null,"origin":"table_edit"},` +
	`"hidden_column":false},` +
	`{"kind":"name","scope":"intake","owner_id":51,"intake_name":"S3 nightly","entry":"Fax","provenance":null,"hidden_column":false}]`

type ignoreEntriesEnv struct {
	mock    *testutil.MockAPIServer
	lookups *int
	calls   int
	status  int
	resp    string
}

func newIgnoreEntriesEnv(t *testing.T) *ignoreEntriesEnv {
	t.Helper()
	te := testutil.NewTestEnv(t)
	t.Cleanup(te.Cleanup)
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)
	key, _ := config.NormalizeEndpointKey(mock.Server.URL)
	te.SetupConfigWithOrg(mock.Server.URL, "test@example.com", testOrgID)
	te.SetupCredential(key, testOrgID, "test-token")

	e := &ignoreEntriesEnv{mock: mock, status: http.StatusOK, resp: ignoreEntriesBody}
	e.lookups = registerTableResolve(mock, "orders", 42)
	mock.RegisterHandler("GET", ignoreEntriesRoute, func(w http.ResponseWriter, _ *http.Request) {
		e.calls++
		if e.status != http.StatusOK {
			testutil.RespondError(w, e.status, "refused")
			return
		}
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(e.resp))
	})
	return e
}

func runGetIgnoreEntries(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := newTestRootCmd()
	root.PersistentFlags().String("columns", "", "")
	root.SilenceUsage, root.SilenceErrors = true, true
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return qerrors.Wrap(qerrors.ExitBadUsage, err, "")
	})
	getCmd := &cobra.Command{Use: "get"}
	getCmd.AddCommand(NewIgnoreEntriesCommand())
	root.AddCommand(getCmd)
	cmdutil.TypeArgsErrors(root)
	cmdutil.StripKindRefs(root)
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(append([]string{"get", "ignore-entries"}, args...))
	err = root.Execute()
	return out.String(), errOut.String(), err
}

func TestGetIgnoreEntries_TableByName(t *testing.T) {
	e := newIgnoreEntriesEnv(t)

	out, stderr, err := runGetIgnoreEntries(t, "orders")
	if err != nil {
		t.Fatalf("get ignore-entries: %v\n%s", err, stderr)
	}
	for _, want := range []string{
		"SCOPE", "CLOUD-SOURCE", "KIND", "ENTRY", "HIDDEN-COLUMN", "ADDED-BY", "REASON",
		"Memo", "Ana B", "Free text", "old_notes", "true", "word", "internal",
		"cloud-source/51", "S3 nightly", "Fax",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "ORIGIN") {
		t.Errorf("ORIGIN is a -v column:\n%s", out)
	}
	if *e.lookups != 1 || e.calls != 1 {
		t.Errorf("table lookups %d, list calls %d, want one each", *e.lookups, e.calls)
	}
}

func TestGetIgnoreEntries_TableByIDFlagAndVerbose(t *testing.T) {
	e := newIgnoreEntriesEnv(t)

	out, stderr, err := runGetIgnoreEntries(t, "--table-id", "42", "-v")
	if err != nil {
		t.Fatalf("get ignore-entries: %v\n%s", err, stderr)
	}
	for _, want := range []string{"ADDED", "ORIGIN", "unexpected_field_drop", "table_edit"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if *e.lookups != 0 || e.calls != 1 {
		t.Errorf("table lookups %d, list calls %d, want no lookup and one list", *e.lookups, e.calls)
	}
}

func TestGetIgnoreEntries_JSONAndYAMLPassTheRecordsThrough(t *testing.T) {
	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			newIgnoreEntriesEnv(t)
			out, stderr, err := runGetIgnoreEntries(t, "orders", "-o", format)
			if err != nil {
				t.Fatalf("get ignore-entries -o %s: %v\n%s", format, err, stderr)
			}
			var list map[string]any
			if format == "yaml" {
				err = yaml.Unmarshal([]byte(out), &list)
			} else {
				err = json.Unmarshal([]byte(out), &list)
			}
			if err != nil {
				t.Fatalf("-o %s does not decode: %v\n%s", format, err, out)
			}
			items, _ := list["items"].([]any)
			if list["kind"] != "List" || len(items) != 4 || list["page"] != nil || list["next_page"] != nil {
				t.Fatalf("list = %v, want an unpaged List of the four records", list)
			}
			memo, _ := items[0].(map[string]any)
			prov, _ := memo["provenance"].(map[string]any)
			if prov["reason"] != "Free\ntext" || prov["origin"] != "unexpected_field_drop" || memo["intake_name"] != nil {
				t.Errorf("first item = %v, want the API record unprojected", memo)
			}
			hidden, _ := items[1].(map[string]any)
			if p, ok := hidden["provenance"]; !ok || p != nil || hidden["hidden_column"] != true {
				t.Errorf("second item = %v, want provenance present and null, hidden_column true", hidden)
			}
			intake, _ := items[3].(map[string]any)
			if intake["scope"] != "intake" || intake["intake_name"] != "S3 nightly" || numberOf(intake["owner_id"]) != 51 {
				t.Errorf("fourth item = %v, want the intake entry", intake)
			}
		})
	}
}

func TestGetIgnoreEntries_EmptyList(t *testing.T) {
	e := newIgnoreEntriesEnv(t)
	e.resp = `[]`

	out, stderr, err := runGetIgnoreEntries(t, "orders")
	if err != nil {
		t.Fatalf("get ignore-entries: %v", err)
	}
	if out != "" || !strings.Contains(stderr, "No ignore entries") {
		t.Errorf("stdout %q, stderr %q", out, stderr)
	}

	for _, format := range []string{"json", "yaml"} {
		out, _, err := runGetIgnoreEntries(t, "orders", "-o", format)
		if err != nil {
			t.Fatalf("-o %s: %v", format, err)
		}
		var list map[string]any
		if format == "yaml" {
			err = yaml.Unmarshal([]byte(out), &list)
		} else {
			err = json.Unmarshal([]byte(out), &list)
		}
		if err != nil {
			t.Fatalf("-o %s does not decode: %v\n%s", format, err, out)
		}
		items, ok := list["items"].([]any)
		if list["kind"] != "List" || !ok || len(items) != 0 {
			t.Errorf("-o %s = %v, want a List with empty items", format, list)
		}
	}
}

func TestGetIgnoreEntries_BadArgsSendNothing(t *testing.T) {
	for name, args := range map[string][]string{
		"no table":        {},
		"both selectors":  {"orders", "--table", "orders"},
		"two positionals": {"orders", "returns"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newIgnoreEntriesEnv(t)
			_, _, err := runGetIgnoreEntries(t, args...)
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Errorf("exit %d, want %d (err %v)", code, qerrors.ExitBadUsage, err)
			}
			if reqs := e.mock.Requests(); len(reqs) != 0 {
				t.Errorf("sent %v, want no request", reqs)
			}
		})
	}
}

func TestGetIgnoreEntries_ErrorStatusesExitWithTheirCodes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		want   int
	}{
		{"table of another organization", http.StatusNotFound, qerrors.ExitNotFound},
		{"external user", http.StatusForbidden, qerrors.ExitUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newIgnoreEntriesEnv(t)
			e.status = tc.status
			_, _, err := runGetIgnoreEntries(t, "--table-id", "42")
			if code := qerrors.GetExitCode(err); code != tc.want {
				t.Errorf("exit %d, want %d (err %v)", code, tc.want, err)
			}
		})
	}
}

func TestIgnoreEntryRows_ScopesKindsAndProvenance(t *testing.T) {
	var entries []datasets.IgnoreEntry
	if err := json.Unmarshal([]byte(ignoreEntriesBody), &entries); err != nil {
		t.Fatal(err)
	}
	rows := ignoreEntryRows(entries)
	want := []ignoreEntryRow{
		{Scope: "table", CloudSource: "-", Kind: "name", Entry: "Memo", AddedBy: "Ana B", Added: rows[0].Added,
			Origin: "unexpected_field_drop", Reason: "Free text"},
		{Scope: "table", CloudSource: "-", Kind: "name", Entry: "old_notes", HiddenColumn: true,
			AddedBy: "-", Added: "-", Origin: "-", Reason: "-"},
		{Scope: "table", CloudSource: "-", Kind: "word", Entry: "internal", AddedBy: "-", Added: rows[2].Added,
			Origin: "table_edit", Reason: "-"},
		{Scope: "cloud-source/51", CloudSource: "S3 nightly", Kind: "name", Entry: "Fax",
			AddedBy: "-", Added: "-", Origin: "-", Reason: "-"},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %+v", rows)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, rows[i], want[i])
		}
	}
	if rows[0].Added == "-" || rows[2].Added == "-" {
		t.Errorf("ADDED = %q, %q, want relative times", rows[0].Added, rows[2].Added)
	}
}
