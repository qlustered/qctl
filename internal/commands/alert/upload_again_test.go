package alert

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

// missingFileAlert is an unresolved remote_key_not_found alert 9 linked to
// file 5, claims.csv, offering upload_file_again and mark_file_unavailable.
func missingFileAlert() alerts.AlertFull {
	resolved := false
	list := []api.AlertAction{api.AlertActionUploadFileAgain, api.AlertActionMarkFileUnavailable}
	name := "claims.csv"
	links := []api.StoredItemToAlertSchema{{StoredItemID: 5, FileName: &name}}
	return alerts.AlertFull{
		ID:                  9,
		DatasetID:           42,
		DatasetName:         "claims",
		IssueType:           api.AlertTypeRemoteKeyNotFound,
		Resolved:            &resolved,
		AlertActionsList:    &list,
		StoredItemsToAlerts: &links,
	}
}

// reuploadServer records what the upload_file_again flow sends.
type reuploadServer struct {
	sent        api.AlertResolveSchema
	stored      []byte
	storageCode int // 0 serves the storage PUT with 200
	publishes   int
}

// register serves alert 9 (resolved on the re-read), a resolve answering
// with an upload URL for file 5 on the mock's own /storage path, that path,
// and a publish naming ingestion job 555.
func (s *reuploadServer) register(mock *testutil.MockAPIServer) {
	registerResolvingGetAlert(mock, missingFileAlert())
	mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/alerts/resolve/9",
		func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&s.sent)
			testutil.RespondJSON(w, http.StatusOK, map[string]any{"stored_item_url": map[string]any{
				"id": 5, "url": mock.Server.URL + "/storage/claims.csv", "http_method": "PUT", "fields": nil, "msg": "",
			}})
		})
	mock.RegisterHandler("PUT", "/storage/claims.csv", func(w http.ResponseWriter, r *http.Request) {
		s.stored, _ = io.ReadAll(r.Body)
		if s.storageCode != 0 {
			w.WriteHeader(s.storageCode)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mock.RegisterHandler("PUT", "/api/orgs/"+testOrgID+"/stored-items/5/publish-for-ingestion",
		func(w http.ResponseWriter, _ *http.Request) {
			s.publishes++
			testutil.RespondJSON(w, http.StatusOK, map[string]any{"ingestion_job_id": 555})
		})
}

// localFile writes body to a file called name in a temporary directory and
// returns its path.
func localFile(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// --upload-file sends the action, puts the file's bytes at the returned URL,
// publishes the file and reports the ingestion job the publish names.
func TestResolveUploadFileAgainUploadsAndPublishes(t *testing.T) {
	mock := newAlertTestEnv(t)
	srv := &reuploadServer{}
	srv.register(mock)
	path := localFile(t, "claims.csv", "id,amount\n1,10\n")

	stdout, stderr, err := runAlertCommandSplit(t, "alert", "resolve", "9", "--action", "upload_file_again",
		"--upload-file", path)
	if err != nil {
		t.Fatalf("resolve: %v\n%s", err, stderr)
	}
	if srv.sent.Action == nil || *srv.sent.Action != api.AlertActionUploadFileAgain {
		t.Errorf("action did not reach the wire: %+v", srv.sent)
	}
	if string(srv.stored) != "id,amount\n1,10\n" {
		t.Errorf("storage received %q", srv.stored)
	}
	if srv.publishes != 1 {
		t.Errorf("publishes = %d, want 1", srv.publishes)
	}
	for _, want := range []string{
		"alert 9 resolved — action upload_file_again",
		"Ingestion job 555 loads file 5.",
		"Next: qctl describe ingestion-job 555",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output lacks %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stderr, "Warning:") {
		t.Errorf("a file of the alert's own name drew a warning:\n%s", stderr)
	}
}

// -o json adds the published file and its ingestion job to the document.
func TestResolveUploadFileAgainDocument(t *testing.T) {
	mock := newAlertTestEnv(t)
	(&reuploadServer{}).register(mock)

	stdout, _, err := runAlertCommandSplit(t, "alert", "resolve", "9", "--action", "upload_file_again",
		"--upload-file", localFile(t, "claims.csv", "x"), "-o", "json")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	if doc["stored_item_id"] != float64(5) || doc["ingestion_job_id"] != float64(555) || doc["resolved"] != true {
		t.Errorf("document = %v", doc)
	}
}

// A local file named unlike the alert's file is still sent, with a warning
// naming both.
func TestResolveUploadFileAgainWarnsOnAnotherName(t *testing.T) {
	mock := newAlertTestEnv(t)
	(&reuploadServer{}).register(mock)

	_, stderr, err := runAlertCommandSplit(t, "alert", "resolve", "9", "--action", "upload_file_again",
		"--upload-file", localFile(t, "claims-fixed.csv", "x"))
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	want := "Warning: claims-fixed.csv is not the name of the alert's file (claims.csv)"
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr lacks %q:\n%s", want, stderr)
	}
}

// A failed storage upload publishes nothing and names the command to run
// again.
func TestResolveUploadFileAgainStorageFailure(t *testing.T) {
	mock := newAlertTestEnv(t)
	srv := &reuploadServer{storageCode: http.StatusForbidden}
	srv.register(mock)

	_, _, err := runAlertCommandSplit(t, "alert", "resolve", "9", "--action", "upload_file_again",
		"--upload-file", localFile(t, "claims.csv", "x"))
	if err == nil {
		t.Fatal("a refused storage upload succeeded")
	}
	if srv.publishes != 0 {
		t.Errorf("publishes = %d after a failed upload, want 0", srv.publishes)
	}
	if want := "qctl alert resolve 9 --action upload_file_again --upload-file"; !strings.Contains(err.Error(), want) {
		t.Errorf("error lacks %q:\n%v", want, err)
	}
}

// A path that is not a readable file fails before any request.
func TestResolveUploadFileAgainMissingPath(t *testing.T) {
	mock := newAlertTestEnv(t)
	requests := 0
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/alerts/9",
		func(w http.ResponseWriter, _ *http.Request) { requests++ })

	for _, path := range []string{filepath.Join(t.TempDir(), "absent.csv"), t.TempDir()} {
		_, err := runAlertCommand(t, "alert", "resolve", "9", "--action", "upload_file_again", "--upload-file", path)
		if err == nil {
			t.Errorf("--upload-file %s was accepted", path)
		}
	}
	if requests != 0 {
		t.Errorf("%d request(s) sent before the refusal", requests)
	}
}

// Each wrong combination exits 2 before any request.
func TestResolveUploadFileAgainRefusals(t *testing.T) {
	file := localFile(t, "claims.csv", "x")
	upload := "apiVersion: qluster.ai/v1\nkind: AlertResolution\nmetadata:\n  id: \"9\"\nspec:\n  action: upload_file_again\n"
	other := "apiVersion: qluster.ai/v1\nkind: AlertResolution\nmetadata:\n  id: \"9\"\nspec:\n  action: mark_file_unavailable\n"
	cases := map[string][]string{
		"upload_file_again without --upload-file": {"9", "--action", "upload_file_again"},
		"--upload-file on another action":         {"9", "--action", "mark_file_unavailable", "--upload-file", file},
		"an empty --upload-file":                  {"9", "--action", "upload_file_again", "--upload-file", ""},
		"upload_file_again with --dry-run":        {"9", "--action", "upload_file_again", "--dry-run"},
		"--upload-file with --dry-run":            {"9", "--action", "upload_file_again", "--upload-file", file, "--dry-run"},
		"--upload-file with -f":                   {"-f", writeManifest(t, other), "--upload-file", file},
		"upload_file_again in a manifest":         {"-f", writeManifest(t, upload)},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			mock := newAlertTestEnv(t)
			requests := 0
			mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/alerts/9",
				func(w http.ResponseWriter, _ *http.Request) { requests++ })
			mock.RegisterHandler("POST", "/api/orgs/"+testOrgID+"/alerts/resolve/9",
				func(w http.ResponseWriter, _ *http.Request) { requests++ })

			_, err := runAlertCommand(t, append([]string{"alert", "resolve"}, args...)...)
			if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
				t.Fatalf("exit code = %d, want %d (err %v)", code, qerrors.ExitBadUsage, err)
			}
			if requests != 0 {
				t.Errorf("%d request(s) sent before the refusal", requests)
			}
		})
	}
}

// NEXT ACTIONS offers upload_file_again with the flag that names the file.
func TestNextActionsUploadFileAgainNamesTheFlag(t *testing.T) {
	a := missingFileAlert()
	want := "qctl alert resolve 9 --action upload_file_again --upload-file <path>"
	if got := alerts.FlagForm(&a, string(api.AlertActionUploadFileAgain)); got != want {
		t.Errorf("FlagForm = %q, want %q", got, want)
	}
}
