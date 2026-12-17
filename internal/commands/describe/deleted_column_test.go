package describe

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/cmdutil"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

const deletedColumnRoute = "/api/orgs/" + rowDescribeOrgID + "/datasets/42/deleted-columns"

// deletedColumnRecords are an active record of memo edited twice, a record of
// fax that ended restored with its outcome, and one copied from table 41.
const deletedColumnRecords = `[` +
	`{"id":17,"field_name":"memo","reason":"Free text\nnobody reads","future_files_policy":"keep_out",` +
	`"decided_by_user_id":"cccc0000-0000-0000-0000-000000000003","decided_by_name":"Ana B","decided_at":"2026-11-01T08:30:00Z",` +
	`"deleted_in_dataset_id":42,"deleted_in_dataset_name":"orders","migration_model_id":null,"effective_at":null,` +
	`"has_restore_snapshot":false,"ended_at":null,"ended_by_user_id":null,"ended_by_name":null,"end_reason":null,` +
	`"restore_requested_at":null,"restore_requested_by_user_id":null,"restore_requested_by_name":null,"restore_outcome":null,` +
	`"copied_from_record_id":null,"edits":[` +
	`{"at":"2026-11-02T08:30:00Z","by_user_id":null,"by_name":null,"reason":"first reason","future_files_policy":"ask"},` +
	`{"at":"2026-11-03T08:30:00Z","by_user_id":"cccc0000-0000-0000-0000-000000000004","by_name":"Bo C","reason":"second reason","future_files_policy":"ask"}]},` +
	`{"id":12,"field_name":"fax","reason":"Nobody faxes","future_files_policy":"ask",` +
	`"decided_by_user_id":null,"decided_by_name":null,"decided_at":"2026-09-01T08:30:00Z",` +
	`"deleted_in_dataset_id":42,"deleted_in_dataset_name":"orders","migration_model_id":60,"effective_at":"2026-09-01T09:00:00Z",` +
	`"has_restore_snapshot":true,"ended_at":"2026-09-05T08:00:00Z","ended_by_user_id":"cccc0000-0000-0000-0000-000000000004",` +
	`"ended_by_name":"Bo C","end_reason":"restored",` +
	`"restore_requested_at":"2026-09-04T08:00:00Z","restore_requested_by_user_id":"cccc0000-0000-0000-0000-000000000004",` +
	`"restore_requested_by_name":"Bo C","restore_outcome":{"concept":{"action":"skipped","note":"The column already has a standard field."},` +
	`"rules":[{"source_dataset_rule_id":"eeee0000-0000-0000-0000-000000000001","name":"fax-format","action":"created",` +
	`"dataset_rule_id":"eeee0000-0000-0000-0000-000000000002","note":null,"context":null},` +
	`{"source_dataset_rule_id":"eeee0000-0000-0000-0000-000000000003","name":"fax-unique","action":"skipped",` +
	`"note":"Columns it reads are not in the table: region.","context":{"missing_columns":["region"]}}]},` +
	`"copied_from_record_id":null,"edits":[]},` +
	`{"id":18,"field_name":"old_notes","reason":"Retired","future_files_policy":"ask",` +
	`"decided_by_user_id":"cccc0000-0000-0000-0000-000000000005","decided_by_name":null,"decided_at":"2026-10-01T08:30:00Z",` +
	`"deleted_in_dataset_id":41,"deleted_in_dataset_name":"orders_2025","migration_model_id":70,"effective_at":"2026-10-01T09:00:00Z",` +
	`"has_restore_snapshot":true,"ended_at":null,"ended_by_user_id":null,"ended_by_name":null,"end_reason":null,` +
	`"restore_requested_at":null,"restore_requested_by_user_id":null,"restore_requested_by_name":null,"restore_outcome":null,` +
	`"copied_from_record_id":9,"edits":[]}]`

func newDeletedColumnEnv(t *testing.T, status int) (*testutil.MockAPIServer, *[]string) {
	t.Helper()
	mock := newRowDescribeEnv(t)
	rowRegisterTableResolve(mock)
	var queries []string
	mock.RegisterHandler("GET", deletedColumnRoute, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		if status != http.StatusOK {
			testutil.RespondError(w, status, "refused")
			return
		}
		testutil.RespondJSON(w, http.StatusOK, json.RawMessage(deletedColumnRecords))
	})
	return mock, &queries
}

func runDescribeDeletedColumnCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := &cobra.Command{Use: "qctl"}
	root.PersistentFlags().String("server", "", "")
	root.PersistentFlags().String("user", "", "")
	root.PersistentFlags().StringP("output", "o", "table", "")
	root.PersistentFlags().Bool("allow-plaintext-secrets", false, "")
	root.PersistentFlags().Bool("allow-insecure-http", false, "")
	root.PersistentFlags().CountP("verbose", "v", "")
	root.SilenceUsage, root.SilenceErrors = true, true
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return qerrors.Wrap(qerrors.ExitBadUsage, err, "")
	})
	describeCmd := &cobra.Command{Use: "describe"}
	describeCmd.AddCommand(NewDeletedColumnCommand())
	root.AddCommand(describeCmd)
	cmdutil.TypeArgsErrors(root)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs(append([]string{"describe", "deleted-column"}, args...))
	err := root.Execute()
	return out.String(), err
}

func TestDescribeDeletedColumn_DecisionAndEditHistoryOldestFirst(t *testing.T) {
	_, queries := newDeletedColumnEnv(t, http.StatusOK)

	out, err := runDescribeDeletedColumnCmd(t, "17", "--table", "orders")
	if err != nil {
		t.Fatalf("describe deleted-column: %v", err)
	}
	if len(*queries) != 1 || (*queries)[0] != "include_ended=true" {
		t.Errorf("queries = %q, want one read with include_ended=true", *queries)
	}
	for _, want := range []string{
		"Deleted column:     memo", "Record:             17 (table/42)", "State:              pending",
		"Free text\n", "nobody reads", "keep_out (copies load a later file without the column)", "Once the deletion has applied, a copy", "dropped_column_data",
		"Ana B", "Deleted in:       orders (table/42), this table", "awaiting its migration", "Restore snapshot: none",
		"each shows the values the edit replaced", "first reason", "second reason", "Bo C",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Copied from") || strings.Contains(out, "\nEnded\n") || strings.Contains(out, "\nRestore\n") {
		t.Errorf("an own, active record with no restore shows origin, end or restore sections:\n%s", out)
	}
	first, second := strings.Index(out, "1. 2026-11-02"), strings.Index(out, "2. 2026-11-03")
	if first < 0 || second < first {
		t.Errorf("edits are not listed oldest first:\n%s", out)
	}
	if !strings.Contains(out, "1. 2026-11-02T08:30:00Z") || !strings.Contains(out, "by -") {
		t.Errorf("an edit by no known user should read \"by -\":\n%s", out)
	}
}

func TestDescribeDeletedColumn_EndedRecordWithRestoreOutcome(t *testing.T) {
	newDeletedColumnEnv(t, http.StatusOK)

	out, err := runDescribeDeletedColumnCmd(t, "12", "--table-id", "42")
	if err != nil {
		t.Fatalf("describe deleted-column: %v", err)
	}
	for _, want := range []string{
		"State:              ended:restored", "ask (copies hold a later file with data in the column for a decision)",
		"The record has ended, so a copy of the table no longer", "Migration:        60", "Restore snapshot: kept",
		"End reason:       restored", "Ended by:         Bo C", "Requested by:     Bo C",
		"Standard field:   skipped: The column already has a standard field.",
		"created fax-format as table rule eeee0000-0000-0000-0000-000000000002, from table rule eeee0000-0000-0000-0000-000000000001",
		"skipped fax-unique, from table rule eeee0000-0000-0000-0000-000000000003: Columns it reads are not in the table: region.",
		"Edits (oldest first; each shows the values the edit replaced)\n  none",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "unexpected_field_name") {
		t.Errorf("an ended record says what copies do with a later file:\n%s", out)
	}
}

func TestDescribeDeletedColumn_InheritedRecord(t *testing.T) {
	newDeletedColumnEnv(t, http.StatusOK)

	out, err := runDescribeDeletedColumnCmd(t, "18", "--table-id", "42")
	if err != nil {
		t.Fatalf("describe deleted-column: %v", err)
	}
	for _, want := range []string{
		"Deleted in:       orders_2025 (table/41)\n", "record 9 of the table this one was copied from",
		"Decided by:       cccc0000-0000-0000-0000-000000000005",
		"A copy of the table that carries its schema", "unexpected_field_name",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestDescribeDeletedColumn_RawRecordKeepsNulls(t *testing.T) {
	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			newDeletedColumnEnv(t, http.StatusOK)
			out, err := runDescribeDeletedColumnCmd(t, "17", "--table-id", "42", "-o", format)
			if err != nil {
				t.Fatalf("describe deleted-column -o %s: %v", format, err)
			}
			var rec map[string]any
			if format == "yaml" {
				err = yaml.Unmarshal([]byte(out), &rec)
			} else {
				err = json.Unmarshal([]byte(out), &rec)
			}
			if err != nil {
				t.Fatalf("-o %s does not decode: %v\n%s", format, err, out)
			}
			for _, key := range []string{"effective_at", "migration_model_id", "restore_outcome", "copied_from_record_id", "end_reason"} {
				if v, ok := rec[key]; !ok || v != nil {
					t.Errorf("%s = %v (present %v), want present and null", key, v, ok)
				}
			}
			if edits, _ := rec["edits"].([]any); len(edits) != 2 || rec["field_name"] != "memo" {
				t.Errorf("record = %v, want memo with two edits", rec)
			}
		})
	}
}

func TestDescribeDeletedColumn_MissingRecordIsNotFound(t *testing.T) {
	newDeletedColumnEnv(t, http.StatusOK)

	_, err := runDescribeDeletedColumnCmd(t, "99", "--table-id", "42")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitNotFound {
		t.Errorf("exit %d, want %d (err %v)", code, qerrors.ExitNotFound, err)
	}
}

func TestDescribeDeletedColumn_ErrorStatusesExitWithTheirCodes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		want   int
	}{
		{"table of another organization", http.StatusNotFound, qerrors.ExitNotFound},
		{"external user", http.StatusForbidden, qerrors.ExitUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			newDeletedColumnEnv(t, tc.status)
			_, err := runDescribeDeletedColumnCmd(t, "17", "--table-id", "42")
			if code := qerrors.GetExitCode(err); code != tc.want {
				t.Errorf("exit %d, want %d (err %v)", code, tc.want, err)
			}
		})
	}
}

func TestDescribeDeletedColumn_BadArgsSendNothing(t *testing.T) {
	for name, args := range map[string][]string{
		"no table":       {"17"},
		"no record id":   {"--table", "orders"},
		"non-numeric id": {"memo", "--table", "orders"},
		"both selectors": {"17", "--table", "orders", "--table-id", "42"},
	} {
		t.Run(name, func(t *testing.T) {
			mock, _ := newDeletedColumnEnv(t, http.StatusOK)
			_, err := runDescribeDeletedColumnCmd(t, args...)
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Errorf("exit %d, want %d (err %v)", code, qerrors.ExitBadUsage, err)
			}
			if reqs := mock.Requests(); len(reqs) != 0 {
				t.Errorf("sent %v, want no request", reqs)
			}
		})
	}
}
