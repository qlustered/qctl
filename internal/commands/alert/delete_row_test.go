package alert

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
)

const deleteAction = string(api.AlertActionDeleteRow)

// rowDeletingAlert is open row-level blocker 9 on table 42, from cloud source
// 7, offering delete_row.
func rowDeletingAlert() alerts.AlertFull {
	alert := blockerOffering(api.AlertTypeBadLookingFirstname, api.AlertActionDeleteRow)
	source := 7
	alert.DataSourceModelID = &source
	alert.IsRowLevel = true
	return alert
}

// deleteManifest is a one-document delete_row AlertResolution for alert 9
// with the spec lines past action.
func deleteManifest(t *testing.T, spec string) string {
	t.Helper()
	return resolutionManifest(t, api.AlertActionDeleteRow, spec)
}

const deleteSpecLines = "  ids: [1042]\n"

// deletePaths are the two ways to send delete_row of row 1042.
var deletePaths = map[string]func(t *testing.T) []string{
	"--action": func(*testing.T) []string {
		return []string{"alert", "resolve", "9", "--action", deleteAction, "--row-id", "1042"}
	},
	"-f": func(t *testing.T) []string {
		return []string{"alert", "resolve", "-f", deleteManifest(t, deleteSpecLines)}
	},
}

func TestDeleteRowSendsExactlyItsFields(t *testing.T) {
	for _, tc := range []struct {
		name string
		args func(t *testing.T) []string
		want map[string]any
	}{
		{"--action", func(*testing.T) []string {
			return []string{"alert", "resolve", "9", "--action", deleteAction, "--row-id", "1042", "--row-id", "7,1042",
				"--reason", "sent twice", "--comment-thread-id", senderThread}
		}, map[string]any{
			"action": deleteAction, "ids": []any{float64(1042), float64(7)}, "reason": "sent twice", "comment_thread_id": senderThread,
		}},
		{"-f", func(t *testing.T) []string {
			return []string{"alert", "resolve", "-f", deleteManifest(t,
				"  ids: [1042, 7]\n  reason: sent twice\n  comment_thread_id: "+senderThread+"\n")}
		}, map[string]any{
			"action": deleteAction, "ids": []any{float64(1042), float64(7)}, "reason": "sent twice", "comment_thread_id": senderThread,
		}},
		{"--row-id alone", deletePaths["--action"], map[string]any{"action": deleteAction, "ids": []any{float64(1042)}}},
		{"ids alone", deletePaths["-f"], map[string]any{"action": deleteAction, "ids": []any{float64(1042)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bodies, _ := captureResolve(t, rowDeletingAlert())
			out, err := runAlertCommand(t, tc.args(t)...)
			if err != nil {
				t.Fatalf("resolve: %v\n%s", err, out)
			}
			if len(*bodies) != 1 {
				t.Fatalf("resolve requests = %d, want 1", len(*bodies))
			}
			body := (*bodies)[0]
			var wantKeys []string
			for key := range tc.want {
				wantKeys = append(wantKeys, key)
			}
			slices.Sort(wantKeys)
			if got := sentFields(body); !slices.Equal(got, wantKeys) {
				t.Errorf("sent fields = %v, want %v", got, wantKeys)
			}
			for key, value := range tc.want {
				if got := body[key]; !reflect.DeepEqual(got, value) {
					t.Errorf("body[%s] = %#v, want %#v", key, got, value)
				}
			}
		})
	}
}

// delete_row has no warning contract, so a missing selector is refused
// before the alert is read, and an ids-less manifest before it too.
func TestDeleteRowWithoutRowsIsRefusedBeforeSending(t *testing.T) {
	for _, tc := range []struct {
		name string
		args func(t *testing.T) []string
		want string
	}{
		{"no --row-id", func(*testing.T) []string {
			return []string{"alert", "resolve", "9", "--action", deleteAction}
		}, "--row-id"},
		{"--reason but no --row-id", func(*testing.T) []string {
			return []string{"alert", "resolve", "9", "--action", deleteAction, "--reason", "sent twice"}
		}, "--row-id"},
		{"--row-id 0", func(*testing.T) []string {
			return []string{"alert", "resolve", "9", "--action", deleteAction, "--row-id=0"}
		}, "--row-id"},
		{"a negative --row-id", func(*testing.T) []string {
			return []string{"alert", "resolve", "9", "--action", deleteAction, "--row-id=-3"}
		}, "--row-id"},
		{"a manifest with no ids", func(t *testing.T) []string {
			return []string{"alert", "resolve", "-f", deleteManifest(t, "  reason: sent twice\n")}
		}, "ids"},
		{"ids: []", func(t *testing.T) []string {
			return []string{"alert", "resolve", "-f", deleteManifest(t, "  ids: []\n")}
		}, "ids"},
		{"a bare ids:", func(t *testing.T) []string {
			return []string{"alert", "resolve", "-f", deleteManifest(t, "  ids:\n")}
		}, "ids"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gets, posts := countResolves(t, rowDeletingAlert())
			_, err := runAlertCommand(t, tc.args(t)...)
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Fatalf("exit code = %d, want %d (err = %v)", code, qerrors.ExitBadUsage, err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("message %q does not name %s", err, tc.want)
			}
			if *gets+*posts != 0 {
				t.Errorf("refused resolve made %d GETs and %d POSTs", *gets, *posts)
			}
		})
	}
}

func TestDeleteRowDryRunWritesAManifestNeedingIDs(t *testing.T) {
	gets, posts := countResolves(t, rowDeletingAlert())
	out, err := runAlertCommand(t, "alert", "resolve", "9", "--action", deleteAction, "--dry-run")
	if err != nil {
		t.Fatalf("dry run: %v\n%s", err, out)
	}
	if *gets != 1 || *posts != 0 {
		t.Errorf("--dry-run made %d GETs and %d POSTs, want 1 and 0", *gets, *posts)
	}
	for _, line := range []string{
		"# ids are the alert's quarantine rows: qctl get data 42 --is-bad-data --alert-item-id 9\n",
		"  ids:\n", "  # reason:\n", "  # comment_thread_id:\n",
		"# note from the backend: ",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("skeleton lacks %q:\n%s", line, out)
		}
	}
	res, err := alerts.ParseResolution([]byte(out))
	if err != nil {
		t.Fatalf("the skeleton does not parse: %v", err)
	}
	if res.Spec.IDs != nil || res.Spec.Reason != nil || res.Spec.CommentThreadID != nil {
		t.Errorf("the skeleton fills in a value: %+v", res.Spec)
	}
	if code := qerrors.GetExitCode(res.Spec.Validate()); code != qerrors.ExitBadUsage {
		t.Errorf("the unedited skeleton validates: exit %d", code)
	}
}

func TestDeleteRowPassesTheServersRefusalsThrough(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		detail map[string]any
		exit   int
		want   []string // in the error besides the message
	}{
		{"ROW_DELETED", http.StatusConflict, map[string]any{
			"msg": "Row ids [1042] were deleted.", "error_code": "ROW_DELETED",
			"context": map[string]any{"deleted_row_ids": []any{map[string]any{"id": 1042, "row_delete_id": 17}}},
		}, qerrors.ExitBadUsage, []string{"qctl get deleted-rows <table> --delete-id 17  # rows 1042"}},
		{"PLACEHOLDER_ROW_REFUSED", http.StatusConflict, map[string]any{
			"msg": "Rows [1042] are placeholders for missing records.", "error_code": "PLACEHOLDER_ROW_REFUSED",
			"context": map[string]any{"placeholder_row_ids": []any{1042}},
		}, qerrors.ExitBadUsage, nil},
		{"COMPOSITE_ROW_DELETE_REFUSED", http.StatusUnprocessableEntity, map[string]any{
			"msg": "Rows of a composite table cannot be deleted.", "error_code": "COMPOSITE_ROW_DELETE_REFUSED",
		}, qerrors.ExitBadUsage, []string{"qctl get linked-table <table> -o yaml"}},
		{"a row not carrying the alert", http.StatusNotFound, map[string]any{
			"msg": "Row ids [1042] are not live quarantine rows of this data source carrying this issue.",
		}, qerrors.ExitNotFound, nil},
	} {
		for path, args := range deletePaths {
			t.Run(tc.name+" "+path, func(t *testing.T) {
				mock := newAlertTestEnv(t)
				registerGetAlert(mock, rowDeletingAlert())
				posts := registerDropRefusal(mock, tc.status, tc.detail)
				_, err := runAlertCommand(t, args(t)...)
				if code := qerrors.GetExitCode(err); code != tc.exit {
					t.Fatalf("exit code = %d, want %d (err = %v)", code, tc.exit, err)
				}
				if *posts != 1 {
					t.Errorf("POSTs = %d, want 1", *posts)
				}
				for _, want := range append([]string{tc.detail["msg"].(string)}, tc.want...) {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("the error lacks %q:\n%v", want, err)
					}
				}
			})
		}
	}
}

// An alert another live row still carries stays open after a delete, and
// qctl says how to find what is left before deleting more.
func TestDeleteRowOnAnAlertStillOpenNamesTheReRead(t *testing.T) {
	for path, args := range deletePaths {
		t.Run(path, func(t *testing.T) {
			countResolves(t, rowDeletingAlert())
			out, err := runAlertCommand(t, args(t)...)
			if err != nil {
				t.Fatalf("resolve: %v\n%s", err, out)
			}
			for _, line := range []string{
				"alert 9 — action delete_row deleted the named rows; the alert stays open while another live row carries it",
				"409 ROW_DELETED",
				"qctl get data 42 --is-bad-data --alert-item-id 9\n",
				"qctl describe alert 9",
			} {
				if !strings.Contains(out, line) {
					t.Errorf("output lacks %q:\n%s", line, out)
				}
			}
			if strings.Contains(out, "web UI") || strings.Contains(out, "rule ignore") {
				t.Errorf("a delete reads as another action's outcome:\n%s", out)
			}
		})
	}
}

func TestDeleteRowThatResolvesTheAlertSaysSo(t *testing.T) {
	for path, args := range deletePaths {
		t.Run(path, func(t *testing.T) {
			captureResolve(t, rowDeletingAlert())
			out, err := runAlertCommand(t, args(t)...)
			if err != nil {
				t.Fatalf("resolve: %v\n%s", err, out)
			}
			if !strings.Contains(out, "alert 9 resolved — action delete_row") {
				t.Errorf("output lacks the resolved headline:\n%s", out)
			}
			if strings.Contains(out, "stays open") {
				t.Errorf("a resolved alert is reported open:\n%s", out)
			}
		})
	}
}

// The NEXT ACTIONS line names flags alert resolve has.
func TestDeleteRowFlagFormRuns(t *testing.T) {
	alert := rowDeletingAlert()
	form := alerts.FlagForm(&alert, deleteAction)
	cmd := newResolveCommand()
	for _, flag := range []string{"--row-id", "--reason"} {
		if !strings.Contains(form, flag) {
			t.Errorf("flag form %q lacks %s", form, flag)
		}
		if cmd.Flags().Lookup(strings.TrimPrefix(flag, "--")) == nil {
			t.Errorf("alert resolve has no %s", flag)
		}
	}
}

// The resolve help states the effect and the re-read before deleting more.
func TestResolveHelpExplainsDeleteRow(t *testing.T) {
	long := strings.Join(strings.Fields(newResolveCommand().Long), " ")
	for _, want := range []string{
		"qctl alert resolve 9 --action delete_row --row-id 1042",
		"same initial signature",
		"409 ROW_DELETED",
		"qctl get data <table-id> --is-bad-data --alert-item-id <id>",
		"--context",
	} {
		if !strings.Contains(long, want) {
			t.Errorf("alert resolve --help lacks %q", want)
		}
	}
}
