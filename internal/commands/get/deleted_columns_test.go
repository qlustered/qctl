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

const deletedColumnsRoute = "/api/orgs/" + testOrgID + "/datasets/42/deleted-columns"

// deletedColumnActive is the table's own applied record of memo, edited once,
// with a restore request and no outcome.
const deletedColumnActive = `{"id":17,"field_name":"memo","reason":"Free\ntext nobody reads","future_files_policy":"keep_out",` +
	`"decided_by_user_id":"cccc0000-0000-0000-0000-000000000003","decided_by_name":"Ana B","decided_at":"2026-11-01T08:30:00Z",` +
	`"deleted_in_dataset_id":42,"deleted_in_dataset_name":"orders","migration_model_id":88,"effective_at":"2026-11-01T09:00:00Z",` +
	`"has_restore_snapshot":true,"ended_at":null,"ended_by_user_id":null,"ended_by_name":null,"end_reason":null,` +
	`"restore_requested_at":"2026-11-03T10:00:00Z","restore_requested_by_user_id":"cccc0000-0000-0000-0000-000000000004",` +
	`"restore_requested_by_name":"Bo C","restore_outcome":null,"copied_from_record_id":null,` +
	`"edits":[{"at":"2026-11-02T08:30:00Z","by_user_id":null,"by_name":null,"reason":"old reason","future_files_policy":"ask"}]}`

// deletedColumnInherited is an applied record copied from table 41's
// record 9, decided by a user the server no longer knows.
const deletedColumnInherited = `{"id":18,"field_name":"old_notes","reason":"Retired","future_files_policy":"ask",` +
	`"decided_by_user_id":"cccc0000-0000-0000-0000-000000000005","decided_by_name":null,"decided_at":"2026-10-01T08:30:00Z",` +
	`"deleted_in_dataset_id":41,"deleted_in_dataset_name":"orders_2025","migration_model_id":70,"effective_at":"2026-10-01T09:00:00Z",` +
	`"has_restore_snapshot":true,"ended_at":null,"ended_by_user_id":null,"ended_by_name":null,"end_reason":null,` +
	`"restore_requested_at":null,"restore_requested_by_user_id":null,"restore_requested_by_name":null,"restore_outcome":null,` +
	`"copied_from_record_id":9,"edits":[]}`

// deletedColumnEnded is a record that ended restored, with its outcome.
const deletedColumnEnded = `{"id":12,"field_name":"fax","reason":"Nobody faxes","future_files_policy":"ask",` +
	`"decided_by_user_id":null,"decided_by_name":null,"decided_at":"2026-09-01T08:30:00Z",` +
	`"deleted_in_dataset_id":42,"deleted_in_dataset_name":"orders","migration_model_id":60,"effective_at":"2026-09-01T09:00:00Z",` +
	`"has_restore_snapshot":true,"ended_at":"2026-09-05T08:00:00Z","ended_by_user_id":"cccc0000-0000-0000-0000-000000000004",` +
	`"ended_by_name":"Bo C","end_reason":"restored",` +
	`"restore_requested_at":"2026-09-04T08:00:00Z","restore_requested_by_user_id":"cccc0000-0000-0000-0000-000000000004",` +
	`"restore_requested_by_name":"Bo C","restore_outcome":{"concept":{"action":"bound","concept_id":"dddd0000-0000-0000-0000-000000000001"},` +
	`"rules":[{"source_dataset_rule_id":"eeee0000-0000-0000-0000-000000000001","name":"fax-format","action":"created",` +
	`"dataset_rule_id":"eeee0000-0000-0000-0000-000000000002","note":null,"context":null},` +
	`{"source_dataset_rule_id":"eeee0000-0000-0000-0000-000000000003","name":"fax-unique","action":"skipped",` +
	`"note":"Its rule release no longer exists.","context":null}]},"copied_from_record_id":null,"edits":[]}`

type deletedColumnsEnv struct {
	mock    *testutil.MockAPIServer
	lookups *int
	queries []string
	status  int
}

func newDeletedColumnsEnv(t *testing.T) *deletedColumnsEnv {
	t.Helper()
	te := testutil.NewTestEnv(t)
	t.Cleanup(te.Cleanup)
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)
	key, _ := config.NormalizeEndpointKey(mock.Server.URL)
	te.SetupConfigWithOrg(mock.Server.URL, "test@example.com", testOrgID)
	te.SetupCredential(key, testOrgID, "test-token")

	e := &deletedColumnsEnv{mock: mock, status: http.StatusOK}
	e.lookups = registerTableResolve(mock, "orders", 42)
	mock.RegisterHandler("GET", deletedColumnsRoute, func(w http.ResponseWriter, r *http.Request) {
		e.queries = append(e.queries, r.URL.RawQuery)
		if e.status != http.StatusOK {
			testutil.RespondError(w, e.status, "refused")
			return
		}
		body := "[" + deletedColumnActive + "," + deletedColumnInherited + "]"
		if r.URL.Query().Get("include_ended") == "true" {
			body = "[" + deletedColumnActive + "," + deletedColumnEnded + "," + deletedColumnInherited + "]"
		}
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(body))
	})
	return e
}

// empty makes the route answer an empty list.
func (e *deletedColumnsEnv) empty() {
	e.mock.RegisterHandler("GET", deletedColumnsRoute, func(w http.ResponseWriter, r *http.Request) {
		e.queries = append(e.queries, r.URL.RawQuery)
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(`[]`))
	})
}

func runGetDeletedColumns(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := newTestRootCmd()
	root.PersistentFlags().String("columns", "", "")
	root.SilenceUsage, root.SilenceErrors = true, true
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return qerrors.Wrap(qerrors.ExitBadUsage, err, "")
	})
	getCmd := &cobra.Command{Use: "get"}
	getCmd.AddCommand(NewDeletedColumnsCommand())
	root.AddCommand(getCmd)
	cmdutil.TypeArgsErrors(root)
	cmdutil.StripKindRefs(root)
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(append([]string{"get", "deleted-columns"}, args...))
	err = root.Execute()
	return out.String(), errOut.String(), err
}

func TestGetDeletedColumns_DefaultListsActiveRecordsWithoutIncludeEnded(t *testing.T) {
	e := newDeletedColumnsEnv(t)

	out, stderr, err := runGetDeletedColumns(t, "orders")
	if err != nil {
		t.Fatalf("get deleted-columns: %v\n%s", err, stderr)
	}
	if len(e.queries) != 1 || strings.Contains(e.queries[0], "include_ended") {
		t.Errorf("queries = %q, want one request without include_ended", e.queries)
	}
	for _, want := range []string{
		"ID", "COLUMN", "POLICY", "DELETED-IN", "DECIDED-BY", "STATE", "RESTORE", "EDITS", "REASON",
		"memo", "keep_out", "Ana B", "applied", "requested", "Free text nobody reads",
		"old_notes", "orders_2025 (inherited)", "cccc0000-0000-0000-0000-000000000005",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "fax") || strings.Contains(out, "EFFECTIVE") {
		t.Errorf("default view shows an ended record or a -v column:\n%s", out)
	}
	if *e.lookups != 1 {
		t.Errorf("table lookups %d, want 1", *e.lookups)
	}
}

func TestGetDeletedColumns_IncludeEndedSendsTrueAndShowsEndedRecords(t *testing.T) {
	e := newDeletedColumnsEnv(t)

	out, stderr, err := runGetDeletedColumns(t, "--table-id", "42", "--include-ended", "-v")
	if err != nil {
		t.Fatalf("get deleted-columns: %v\n%s", err, stderr)
	}
	if len(e.queries) != 1 || e.queries[0] != "include_ended=true" {
		t.Errorf("queries = %q, want include_ended=true", e.queries)
	}
	for _, want := range []string{
		"fax", "ended:restored", "done", "Bo C",
		"COPIED-FROM", "DECIDED", "EFFECTIVE", "MIGRATION", "ENDED", "ENDED-BY", "88",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if *e.lookups != 0 {
		t.Errorf("table lookups %d, want none for --table-id", *e.lookups)
	}
}

func TestDeletedColumnRows_InheritedEditsAndRestore(t *testing.T) {
	var records []datasets.DeletedColumnRecord
	body := "[" + deletedColumnActive + "," + deletedColumnEnded + "," + deletedColumnInherited + "]"
	if err := json.Unmarshal([]byte(body), &records); err != nil {
		t.Fatal(err)
	}
	rows := deletedColumnRows(records, 42)
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	own, ended, inherited := rows[0], rows[1], rows[2]
	if own.DeletedIn != "orders" || own.CopiedFrom != "-" || own.Edits != 1 || own.Restore != "requested" ||
		own.State != "applied" || own.Migration != "88" || own.Ended != "-" || own.EndedBy != "-" {
		t.Errorf("own record row = %+v", own)
	}
	if ended.State != "ended:restored" || ended.Restore != "done" || ended.EndedBy != "Bo C" || ended.DecidedBy != "-" ||
		ended.Ended == "-" {
		t.Errorf("ended record row = %+v", ended)
	}
	if inherited.DeletedIn != "orders_2025 (inherited)" || inherited.CopiedFrom != "9" || inherited.Edits != 0 ||
		inherited.Restore != "-" || inherited.Policy != "ask" {
		t.Errorf("inherited record row = %+v", inherited)
	}
}

func TestDeletedColumnRows_PendingAndInheritedByCopiedFromAlone(t *testing.T) {
	var r datasets.DeletedColumnRecord
	if err := json.Unmarshal([]byte(deletedColumnActive), &r); err != nil {
		t.Fatal(err)
	}
	r.EffectiveAt, r.MigrationModelID, r.DeletedInDatasetName = nil, nil, nil
	nine := 9
	r.CopiedFromRecordID = &nine
	row := deletedColumnRows([]datasets.DeletedColumnRecord{r}, 42)[0]
	if row.State != "pending" || row.Effective != "-" || row.Migration != "-" ||
		row.DeletedIn != "table/42 (inherited)" {
		t.Errorf("row = %+v, want pending, and inherited by copied_from_record_id alone", row)
	}
}

func TestGetDeletedColumns_JSONAndYAMLKeepNullsEditsAndOutcome(t *testing.T) {
	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			newDeletedColumnsEnv(t)
			out, stderr, err := runGetDeletedColumns(t, "orders", "--include-ended", "-o", format)
			if err != nil {
				t.Fatalf("get deleted-columns -o %s: %v\n%s", format, err, stderr)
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
			if list["kind"] != "List" || len(items) != 3 || list["page"] != nil {
				t.Fatalf("list = %v, want an unpaged List of three records", list)
			}
			active, _ := items[0].(map[string]any)
			for _, key := range []string{"ended_at", "end_reason", "ended_by_user_id", "ended_by_name", "restore_outcome", "copied_from_record_id"} {
				if v, ok := active[key]; !ok || v != nil {
					t.Errorf("%s = %v (present %v), want present and null", key, v, ok)
				}
			}
			edits, _ := active["edits"].([]any)
			var edit map[string]any
			if len(edits) == 1 {
				edit, _ = edits[0].(map[string]any)
			}
			if edit == nil || edit["reason"] != "old reason" || edit["future_files_policy"] != "ask" {
				t.Errorf("edits = %v, want the one edit with the values it replaced", active["edits"])
			} else if v, ok := edit["by_name"]; !ok || v != nil {
				t.Errorf("edit by_name = %v (present %v), want present and null", v, ok)
			}
			ended, _ := items[1].(map[string]any)
			outcome, _ := ended["restore_outcome"].(map[string]any)
			concept, _ := outcome["concept"].(map[string]any)
			rules, _ := outcome["rules"].([]any)
			if concept["action"] != "bound" || len(rules) != 2 {
				t.Fatalf("restore_outcome = %v, want the bound concept and two rules", ended["restore_outcome"])
			}
			created, _ := rules[0].(map[string]any)
			if v, ok := created["note"]; !ok || v != nil || created["dataset_rule_id"] != "eeee0000-0000-0000-0000-000000000002" {
				t.Errorf("created rule = %v, want note present and null", created)
			}
			inherited, _ := items[2].(map[string]any)
			if numberOf(inherited["copied_from_record_id"]) != 9 || numberOf(inherited["deleted_in_dataset_id"]) != 41 {
				t.Errorf("inherited record = %v", inherited)
			}
		})
	}
}

func TestGetDeletedColumns_EmptyListHintsAtIncludeEnded(t *testing.T) {
	e := newDeletedColumnsEnv(t)
	e.empty()

	out, stderr, err := runGetDeletedColumns(t, "orders")
	if err != nil {
		t.Fatalf("get deleted-columns: %v", err)
	}
	if out != "" || !strings.Contains(stderr, "No deleted-column records") || !strings.Contains(stderr, "add --include-ended") {
		t.Errorf("stdout %q, stderr %q", out, stderr)
	}

	_, stderr, err = runGetDeletedColumns(t, "orders", "--include-ended")
	if err != nil {
		t.Fatalf("get deleted-columns --include-ended: %v", err)
	}
	if !strings.Contains(stderr, "No deleted-column records") || strings.Contains(stderr, "add --include-ended") {
		t.Errorf("--include-ended stderr %q, want no hint", stderr)
	}

	for _, format := range []string{"json", "yaml"} {
		out, _, err := runGetDeletedColumns(t, "orders", "-o", format)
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

func TestGetDeletedColumns_BadArgsSendNothing(t *testing.T) {
	for name, args := range map[string][]string{
		"no table":        {},
		"both selectors":  {"orders", "--table", "orders"},
		"two positionals": {"orders", "returns"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newDeletedColumnsEnv(t)
			_, _, err := runGetDeletedColumns(t, args...)
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Errorf("exit %d, want %d (err %v)", code, qerrors.ExitBadUsage, err)
			}
			if reqs := e.mock.Requests(); len(reqs) != 0 {
				t.Errorf("sent %v, want no request", reqs)
			}
		})
	}
}

func TestGetDeletedColumns_ErrorStatusesExitWithTheirCodes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		want   int
	}{
		{"table of another organization", http.StatusNotFound, qerrors.ExitNotFound},
		{"external user", http.StatusForbidden, qerrors.ExitUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newDeletedColumnsEnv(t)
			e.status = tc.status
			_, _, err := runGetDeletedColumns(t, "--table-id", "42")
			if code := qerrors.GetExitCode(err); code != tc.want {
				t.Errorf("exit %d, want %d (err %v)", code, tc.want, err)
			}
		})
	}
}
