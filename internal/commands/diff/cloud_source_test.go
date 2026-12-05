package diff

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/cloud_sources"
	"github.com/qlustered/qctl/internal/datasets"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

// csManifest is a CloudSource manifest for name in table 11 with the fields a
// test adds under spec.
func csManifest(name, fields string) string {
	return `apiVersion: qluster.ai/v1
kind: CloudSource
metadata:
  name: ` + name + `
spec:
  dataset_id: 11
  data_source_type: s3
  s3_region_name: us-east-1
` + fields
}

// registerCloudSource serves table 11 and one live cloud source, s3-orders
// (id 42), and fails t on any write.
func registerCloudSource(t *testing.T, mock *testutil.MockAPIServer, live *cloud_sources.CloudSourceFull) {
	t.Helper()
	org := "/api/orgs/" + testOrgID
	mock.RegisterHandler("GET", org+"/datasets/11", func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, datasets.DatasetFull{
			ID: 11, Name: "orders", SettingsModel: api.SettingsSchema{ID: 2},
		})
	})
	mock.RegisterHandler("GET", org+"/data-sources", func(w http.ResponseWriter, r *http.Request) {
		page := cloud_sources.CloudSourcesPage{Page: testutil.IntPtr(1), TotalRows: testutil.IntPtr(0)}
		if r.URL.Query().Get("search_query") == "s3-orders" {
			page.Results = []cloud_sources.CloudSourceTiny{{
				ID: 42, Name: "s3-orders", DataSourceType: api.DataSourceType("s3"),
				DatasetID: 11, DatasetName: "orders", State: api.DataSourceState("active"),
			}}
			page.TotalRows = testutil.IntPtr(1)
		}
		testutil.RespondJSON(w, http.StatusOK, page)
	})
	mock.RegisterHandler("GET", org+"/data-sources/42", func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, live)
	})
	for _, write := range []string{"POST " + org + "/data-sources", "PATCH " + org + "/data-sources/42"} {
		method, path, _ := strings.Cut(write, " ")
		mock.RegisterHandler(method, path, func(w http.ResponseWriter, _ *http.Request) {
			t.Errorf("diff sent %s", write)
			w.WriteHeader(http.StatusInternalServerError)
		})
	}
}

func liveCloudSource() *cloud_sources.CloudSourceFull {
	ptr := func(s string) *string { return &s }
	id, datasetID, versionID, settingsModelID := 42, 11, 3, 2
	state := api.DataSourceState("active")
	dsType := api.DataSourceType("s3")
	return &cloud_sources.CloudSourceFull{
		ID:              &id,
		Name:            ptr("s3-orders"),
		DatasetID:       &datasetID,
		DatasetName:     ptr("orders"),
		DataSourceType:  &dsType,
		SettingsModelID: &settingsModelID,
		VersionID:       &versionID,
		S3Bucket:        ptr("raw-orders"),
		S3RegionName:    ptr("us-east-1"),
		S3SecretKey:     ptr("**********"),
		CsvDelimiter:    ptr(";"),
		State:           &state,
	}
}

// csRequestBody returns the JSON object stdout prints after line.
func csRequestBody(t *testing.T, stdout, line string) map[string]json.RawMessage {
	t.Helper()
	_, rest, ok := strings.Cut(stdout, line+"\n")
	if !ok {
		t.Fatalf("stdout has no %q line:\n%s", line, stdout)
	}
	var body map[string]json.RawMessage
	if err := json.NewDecoder(strings.NewReader(rest)).Decode(&body); err != nil {
		t.Fatalf("decode the body after %q: %v\n%s", line, err, rest)
	}
	return body
}

// An update prints the changes and the PATCH apply would send, without
// sending it, and keeps stderr empty.
func TestDiffCloudSource_Update(t *testing.T) {
	env, mock := newDiffTestEnv(t)
	registerCloudSource(t, mock, liveCloudSource())

	stdout, stderr, err := execDiff(t, env.CreateFile("cs.yaml", csManifest("s3-orders", `  s3_bucket: raw-orders
  csv_delimiter: ","
  settings_overrides:
    null_values: ["N/A"]
`)))
	if code := qerrors.GetExitCode(err); err == nil || code != 1 {
		t.Fatalf("differences must exit 1, got %v (code %d)", err, code)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	for _, want := range []string{
		"Cloud source : s3-orders (id: 42)",
		"Table        : orders (id: 11)",
		`REPLACE  spec.csv_delimiter: ";" → ","`,
		`SET      spec.settings_overrides.null_values: null → ["N/A"]`,
		"When a CSV dialect field changes",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}
	body := csRequestBody(t, stdout, "PATCH /data-sources/42")
	got := strings.Join(slices.Sorted(maps.Keys(body)), ",")
	if want := "csv_delimiter,id,null_values_override,version_id"; got != want {
		t.Errorf("PATCH keys = %s, want %s", got, want)
	}
}

// A repointing update without its stored secrets is refused, exit 2, as
// apply refuses it.
func TestDiffCloudSource_RepointWithoutSecretsIsRefused(t *testing.T) {
	env, mock := newDiffTestEnv(t)
	registerCloudSource(t, mock, liveCloudSource())

	stdout, _, err := execDiff(t, env.CreateFile("cs.yaml", csManifest("s3-orders", `  s3_bucket: new-bucket
  csv_delimiter: ";"
`)))
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Fatalf("exit code = %d, want 2: %v", code, err)
	}
	if stdout != "" {
		t.Errorf("a refused manifest must print no preview: %q", stdout)
	}
}

// A credential's value appears neither in the change list nor in the body.
func TestDiffCloudSource_NeverPrintsASecret(t *testing.T) {
	env, mock := newDiffTestEnv(t)
	registerCloudSource(t, mock, liveCloudSource())

	stdout, _, err := execDiff(t, env.CreateFile("cs.yaml", csManifest("s3-orders", `  s3_bucket: raw-orders
  csv_delimiter: ";"
  s3_secret_key: supersecret
`)))
	if qerrors.GetExitCode(err) != 1 {
		t.Fatalf("differences must exit 1, got %v", err)
	}
	if strings.Contains(stdout, "supersecret") {
		t.Errorf("stdout carries the secret:\n%s", stdout)
	}
	body := csRequestBody(t, stdout, "PATCH /data-sources/42")
	if got := string(body["s3_secret_key"]); got != `"(secret, not shown)"` {
		t.Errorf("body s3_secret_key = %s, want it hidden", got)
	}
}

// A manifest matching the live source is silent and exits 0.
func TestDiffCloudSource_Unchanged(t *testing.T) {
	env, mock := newDiffTestEnv(t)
	registerCloudSource(t, mock, liveCloudSource())

	stdout, stderr, err := execDiff(t, env.CreateFile("cs.yaml", csManifest("s3-orders", `  s3_bucket: raw-orders
  csv_delimiter: ";"
`)))
	if err != nil {
		t.Fatalf("no differences must exit 0, got %v", err)
	}
	if stdout != "" || stderr != "" {
		t.Errorf("no differences must print nothing; stdout=%q stderr=%q", stdout, stderr)
	}
}

// A create prints the POST apply would send, credentials hidden.
func TestDiffCloudSource_Create(t *testing.T) {
	env, mock := newDiffTestEnv(t)
	registerCloudSource(t, mock, liveCloudSource())

	stdout, _, err := execDiff(t, env.CreateFile("cs.yaml", csManifest("s3-new", `  s3_bucket: new-bucket
  s3_access_key: AKIA
  s3_secret_key: supersecret
`)))
	if qerrors.GetExitCode(err) != 1 {
		t.Fatalf("a create must exit 1, got %v", err)
	}
	if strings.Contains(stdout, "supersecret") || strings.Contains(stdout, "AKIA") {
		t.Errorf("stdout carries a credential:\n%s", stdout)
	}
	body := csRequestBody(t, stdout, "POST /data-sources")
	for key, want := range map[string]string{
		"name":              `"s3-new"`,
		"dataset_id":        "11",
		"settings_model_id": "2",
		"s3_bucket":         `"new-bucket"`,
		"s3_secret_key":     `"(secret, not shown)"`,
	} {
		if got := string(body[key]); got != want {
			t.Errorf("body %s = %s, want %s", key, got, want)
		}
	}
}

// Every document is previewed; only those that differ print, each under its
// header, and the run exits 1.
func TestDiffMultiDocument_PreviewsEveryDocument(t *testing.T) {
	env, mock := newDiffTestEnv(t)
	registerCloudSource(t, mock, liveCloudSource())

	file := env.CreateFile("series.yaml", csManifest("s3-orders", "  s3_bucket: raw-orders\n  csv_delimiter: \",\"\n")+
		"---\n"+csManifest("s3-orders", "  s3_bucket: raw-orders\n  csv_delimiter: \";\"\n")+
		"---\n"+csManifest("s3-new", "  s3_bucket: other\n  s3_access_key: AKIA\n  s3_secret_key: k\n"))
	stdout, stderr, err := execDiff(t, file)
	if qerrors.GetExitCode(err) != 1 || err != qerrors.ErrDiffDifferences {
		t.Fatalf("differences must exit 1 silently, got %v", err)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
	first := "# " + file + "[1]: CloudSource/s3-orders\n"
	third := "# " + file + "[3]: CloudSource/s3-new\n"
	if !strings.HasPrefix(stdout, first) {
		t.Errorf("stdout does not start with %q:\n%s", first, stdout)
	}
	if strings.Contains(stdout, "[2]") {
		t.Errorf("the unchanged document 2 printed:\n%s", stdout)
	}
	i := strings.Index(stdout, "\n"+third)
	if i < 0 || !strings.Contains(stdout[i:], "POST /data-sources") || !strings.Contains(stdout[:i], "PATCH /data-sources/42") {
		t.Errorf("want document 1's PATCH, a blank line, then document 3 under %q:\n%s", third, stdout)
	}
}

// A file of documents none of which differs exits 0 and prints nothing.
func TestDiffMultiDocument_NoDifferences(t *testing.T) {
	env, mock := newDiffTestEnv(t)
	registerCloudSource(t, mock, liveCloudSource())
	doc := csManifest("s3-orders", "  s3_bucket: raw-orders\n  csv_delimiter: \";\"\n")

	stdout, stderr, err := execDiff(t, env.CreateFile("same.yaml", doc+"---\n"+doc))
	if err != nil {
		t.Fatalf("no differences must exit 0, got %v", err)
	}
	if stdout != "" || stderr != "" {
		t.Errorf("no differences must print nothing; stdout=%q stderr=%q", stdout, stderr)
	}
}

// A failing document does not stop the next, and the run exits with the
// first failure's code, naming the document.
func TestDiffMultiDocument_FailureDoesNotStopTheRest(t *testing.T) {
	env, mock := newDiffTestEnv(t)
	registerCloudSource(t, mock, liveCloudSource())
	mock.RegisterHandler("GET", "/api/orgs/"+testOrgID+"/datasets/99", func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusNotFound, map[string]any{"detail": "Not found"})
	})
	missing := strings.Replace(csManifest("s3-gone", "  s3_bucket: b\n"), "dataset_id: 11", "dataset_id: 99", 1)

	file := env.CreateFile("mixed.yaml", missing+"---\n"+csManifest("s3-orders", "  s3_bucket: raw-orders\n"))
	stdout, _, err := execDiff(t, file)
	if code := qerrors.GetExitCode(err); code != qerrors.ExitNotFound {
		t.Fatalf("exit code = %d, want %d (the first failure's): %v", code, qerrors.ExitNotFound, err)
	}
	if err == nil || !strings.Contains(err.Error(), file+"[1]: CloudSource/s3-gone") {
		t.Errorf("the error does not name the failed document: %v", err)
	}
	if !strings.Contains(stdout, "# "+file+"[2]: CloudSource/s3-orders") || !strings.Contains(stdout, "PATCH /data-sources/42") {
		t.Errorf("document 2 was not previewed after document 1 failed:\n%s", stdout)
	}
}

// A document diff cannot preview refuses the whole file before any request.
func TestDiffMultiDocument_UnsupportedKindRefusesTheFile(t *testing.T) {
	env, mock := newDiffTestEnv(t)
	registerCloudSource(t, mock, liveCloudSource())
	destination := "apiVersion: qluster.ai/v1\nkind: Destination\nmetadata:\n  name: wh\nspec: {}\n"

	stdout, _, err := execDiff(t, env.CreateFile("mixed.yaml", csManifest("s3-orders", "  s3_bucket: new-bucket\n")+"---\n"+destination))
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Fatalf("exit code = %d, want 2: %v", code, err)
	}
	if !strings.Contains(err.Error(), "mixed.yaml[2]") {
		t.Errorf("the error does not name document 2: %v", err)
	}
	if stdout != "" || len(mock.Requests()) != 0 {
		t.Errorf("a refused file must print nothing and send nothing; stdout=%q requests=%v", stdout, mock.Requests())
	}
}

// A TableRuleTemplate must be alone in its file, as apply requires.
func TestDiffMultiDocument_TemplateMustBeAlone(t *testing.T) {
	env, mock := newDiffTestEnv(t)
	template := "apiVersion: qluster.ai/v1\nkind: TableRuleTemplate\nmetadata:\n  name: t\nspec:\n  rules: []\n"

	_, _, err := execDiff(t, env.CreateFile("t.yaml", template+"---\n"+csManifest("s3-orders", "")))
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Fatalf("exit code = %d, want 2: %v", code, err)
	}
	if len(mock.Requests()) != 0 {
		t.Errorf("a refused file must send nothing: %v", mock.Requests())
	}
}
