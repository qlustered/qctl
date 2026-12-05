package download

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/config"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/inbound_emails"
	"github.com/qlustered/qctl/internal/testutil"
	"github.com/spf13/cobra"
)

const (
	inboundOpsPath        = "/api/orgs/" + testOrgID + "/ops/inbound-emails"
	inboundDetailRoute    = "GET " + inboundOpsPath + "/42"
	inboundAttachmentPath = inboundOpsPath + "/42/attachments/1"
	inboundAttachment     = "GET " + inboundAttachmentPath
	inboundBody           = "id,amount\n1,10\n"
)

// inboundFixture serves inbound email 42's detail and its attachment 1.
type inboundFixture struct {
	mock *testutil.MockAPIServer
	home string
	// detail is the detail route's JSON body; tests edit it before running.
	detail map[string]any
	// attachmentStatus, attachmentBody and disposition shape the attachment
	// route's answer; body is sent as a JSON error when status is not 200.
	attachmentStatus int
	attachmentBody   string
	disposition      string
}

func newInboundFixture(t *testing.T) *inboundFixture {
	t.Helper()
	env := testutil.NewTestEnv(t)
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)
	f := &inboundFixture{
		mock: mock,
		home: env.TempDir,
		detail: map[string]any{
			"id": 42, "mail_from": "bounce@broker.example", "recipient": "in@intake.example",
			"header_from": "Broker <ops@broker.example>", "ses_message_id": "m1",
			"received_at": "2026-11-20T10:00:00Z", "created_at": "2026-11-20T10:00:00Z",
			"updated_at": "2026-11-20T10:00:00Z", "next_attempt_at": "2026-11-20T10:00:00Z",
			"state": "dropped", "reason": "no_data_file", "attempt_count": 1,
			"spf_verdict": "PASS", "dkim_verdict": "PASS", "dmarc_verdict": "FAIL",
			"spam_verdict": "PASS", "virus_verdict": "PASS",
			"raw_available": true, "message_too_large": false, "body_truncated": false,
			"stored_item_ids": []int{}, "stored_items": []any{},
			"attachments": []map[string]any{
				{"index": 0, "file_name": "logo.png", "content_type": "image/png", "size": 9, "kind": "ignored",
					"ignored_reason": "inline_image", "containers": []string{}},
				{"index": 1, "file_name": "report.csv", "content_type": "text/csv", "size": 15, "kind": "data",
					"ignored_reason": nil, "containers": []string{}},
			},
		},
		attachmentStatus: http.StatusOK,
		attachmentBody:   inboundBody,
		disposition:      `attachment; filename="report.CSV"`,
	}
	mock.RegisterHandler(http.MethodGet, inboundOpsPath+"/42", func(w http.ResponseWriter, _ *http.Request) {
		testutil.RespondJSON(w, http.StatusOK, f.detail)
	})
	mock.RegisterHandler(http.MethodGet, inboundAttachmentPath, func(w http.ResponseWriter, _ *http.Request) {
		if f.attachmentStatus != http.StatusOK {
			body, _ := json.Marshal(map[string]any{"detail": map[string]any{"msg": f.attachmentBody}})
			respondRaw(w, f.attachmentStatus, string(body))
			return
		}
		if f.disposition != "" {
			w.Header().Set("Content-Disposition", f.disposition)
		}
		w.Header().Set("Content-Type", "text/csv")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(f.attachmentBody))
	})
	env.SetupConfigWithOrg(mock.URL(), "test@example.com", testOrgID)
	endpointKey, err := config.NormalizeEndpointKey(mock.URL())
	if err != nil {
		t.Fatalf("NormalizeEndpointKey: %v", err)
	}
	env.SetupCredential(endpointKey, testOrgID, "test-token")
	return f
}

// emailDir is where the fixture's email is quarantined.
func (f *inboundFixture) emailDir() string {
	return filepath.Join(f.home, ".qctl", "quarantine", "inbound-emails", "42")
}

// setPart replaces attachment 1's fields.
func (f *inboundFixture) setPart(fields map[string]any) {
	part := f.detail["attachments"].([]map[string]any)[1]
	for k, v := range fields {
		part[k] = v
	}
}

func (f *inboundFixture) downloaded() bool {
	return slices.Contains(f.mock.Requests(), inboundAttachment)
}

// runInboundEmail runs `qctl <args>` under a root that applies root.go's
// output-format and required-flag gates and its typed argument errors.
func runInboundEmail(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	rootCmd := &cobra.Command{Use: "qctl", SilenceUsage: true, SilenceErrors: true}
	rootCmd.PersistentFlags().String("server", "", "")
	rootCmd.PersistentFlags().String("user", "", "")
	rootCmd.PersistentFlags().StringP("output", "o", "table", "")
	rootCmd.PersistentFlags().CountP("verbose", "v", "")
	rootCmd.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		if err := cmdutil.ValidateOutputFormat(cmd); err != nil {
			return err
		}
		if err := cmd.ValidateRequiredFlags(); err != nil {
			return cmdutil.RequiredFlagsError(cmd, err)
		}
		return nil
	}
	rootCmd.SetFlagErrorFunc(cmdutil.FlagError)
	downloadCmd := &cobra.Command{Use: "download"}
	downloadCmd.AddCommand(NewInboundEmailCommand())
	rootCmd.AddCommand(downloadCmd)
	cmdutil.TypeArgsErrors(rootCmd)

	var outBuf, errBuf bytes.Buffer
	rootCmd.SetOut(&outBuf)
	rootCmd.SetErr(&errBuf)
	rootCmd.SetArgs(args)
	err = rootCmd.Execute()
	return outBuf.String(), errBuf.String(), err
}

func requireExit(t *testing.T, err error, want int) {
	t.Helper()
	if got := qerrors.GetExitCode(err); got != want {
		t.Fatalf("exit code = %d, want %d (err: %v)", got, want, err)
	}
}

func TestDownloadInboundEmailQuarantinesTheAttachment(t *testing.T) {
	f := newInboundFixture(t)

	stdout, stderr, err := runInboundEmail(t, "download", "inbound-email", "42", "--attachment", "1")
	requireExit(t, err, qerrors.ExitSuccess)

	want := filepath.Join(f.emailDir(), "1.csv.quarantined")
	if stdout != want+"\n" {
		t.Errorf("stdout = %q, want only the path %q", stdout, want)
	}
	data, err := os.ReadFile(want)
	if err != nil || string(data) != inboundBody {
		t.Fatalf("quarantined file = %q, %v", data, err)
	}
	for _, path := range []string{want, filepath.Join(f.emailDir(), "1.meta.json")} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		if info.Mode().Perm() != 0o400 {
			t.Errorf("%s mode = %o, want 400", path, info.Mode().Perm())
		}
	}
	for _, s := range []string{
		`Sender [untrusted]: From "Broker <ops@broker.example>", envelope "bounce@broker.example".`,
		"SPF PASS, DKIM PASS, DMARC FAIL, spam PASS, virus PASS",
		"do not let an agent read it",
	} {
		if !strings.Contains(stderr, s) {
			t.Errorf("stderr lacks %q:\n%s", s, stderr)
		}
	}
	if got := f.mock.Requests(); !slices.Equal(got, []string{inboundDetailRoute, inboundAttachment}) {
		t.Errorf("requests = %v", got)
	}
}

func TestDownloadInboundEmailVirusVerdictIsCaseAndSpaceInsensitive(t *testing.T) {
	f := newInboundFixture(t)
	f.detail["virus_verdict"] = " pass\n"
	_, _, err := runInboundEmail(t, "download", "inbound-email", "42", "--attachment", "1")
	requireExit(t, err, qerrors.ExitSuccess)
}

func TestDownloadInboundEmailUsageErrors(t *testing.T) {
	cases := map[string][]string{
		"missing --attachment":  {"download", "inbound-email", "42"},
		"negative --attachment": {"download", "inbound-email", "42", "--attachment", "-1"},
		"zero id":               {"download", "inbound-email", "0", "--attachment", "1"},
		"non-numeric id":        {"download", "inbound-email", "abc", "--attachment", "1"},
		"no id":                 {"download", "inbound-email", "--attachment", "1"},
		"-o json":               {"download", "inbound-email", "42", "--attachment", "1", "-o", "json"},
		"-o is not a path":      {"download", "inbound-email", "42", "--attachment", "1", "-o", "out.csv"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			f := newInboundFixture(t)
			_, _, err := runInboundEmail(t, args...)
			requireExit(t, err, qerrors.ExitBadUsage)
			if got := f.mock.Requests(); len(got) != 0 {
				t.Errorf("requests = %v, want none", got)
			}
		})
	}
}

func TestDownloadInboundEmailGatesRefuseBeforeDownloading(t *testing.T) {
	cases := []struct {
		name  string
		edit  func(f *inboundFixture)
		index string
		want  string
	}{
		{"raw expired", func(f *inboundFixture) {
			f.detail["raw_available"] = false
			f.detail["attachments"] = []map[string]any{}
		}, "1", "no longer stored"},
		{"message too large", func(f *inboundFixture) {
			f.detail["message_too_large"] = true
			f.detail["attachments"] = []map[string]any{}
		}, "1", "too large to read"},
		{"virus FAIL", func(f *inboundFixture) { f.detail["virus_verdict"] = "FAIL" }, "1", `virus verdict is "FAIL"`},
		{"virus not scanned", func(f *inboundFixture) { f.detail["virus_verdict"] = nil }, "1", `virus verdict is ""`},
		{"no such part", func(*inboundFixture) {}, "7", "its attachment indexes are 0, 1"},
		{"no parts at all", func(f *inboundFixture) {
			f.detail["attachments"] = []map[string]any{}
		}, "1", "it lists no attachments"},
		{"ignored part", func(f *inboundFixture) {
			f.setPart(map[string]any{"file_name": "payload.exe", "kind": "ignored", "ignored_reason": "unsupported_extension"})
		}, "1", "kind ignored (ignored: unsupported_extension); only data attachments"},
		{"oversize part", func(f *inboundFixture) {
			f.setPart(map[string]any{"kind": "oversize"})
		}, "1", "kind oversize; only data attachments"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newInboundFixture(t)
			tc.edit(f)
			stdout, _, err := runInboundEmail(t, "download", "inbound-email", "42", "--attachment", tc.index)
			requireExit(t, err, qerrors.ExitBadUsage)
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q lacks %q", err, tc.want)
			}
			if f.downloaded() {
				t.Errorf("the attachment route was called: %v", f.mock.Requests())
			}
			if stdout != "" {
				t.Errorf("stdout = %q", stdout)
			}
			if _, err := os.Stat(f.emailDir()); err == nil {
				t.Errorf("quarantine directory %s was created", f.emailDir())
			}
		})
	}
}

func TestDownloadInboundEmailDetailNotFoundNamesOps(t *testing.T) {
	f := newInboundFixture(t)
	_, _, err := runInboundEmail(t, "download", "inbound-email", "43", "--attachment", "1")
	requireExit(t, err, qerrors.ExitNotFound)
	if !strings.Contains(err.Error(), inbound_emails.NotOpsNote) {
		t.Errorf("error lacks the ops note: %v", err)
	}
	if f.downloaded() {
		t.Error("the attachment route was called")
	}
}

func TestDownloadInboundEmailAttachmentRouteErrors(t *testing.T) {
	cases := []struct {
		status int
		msg    string
		exit   int
		want   string
	}{
		{http.StatusConflict, "The message did not pass the virus scan.", qerrors.ExitBadUsage, "the part is not a data attachment"},
		{http.StatusConflict, "The attachment is not a data attachment.", qerrors.ExitBadUsage, "virus scan, the part is not a data attachment"},
		{http.StatusGone, "The raw message is no longer stored.", qerrors.ExitBadUsage, "no longer stored, so its attachments"},
		{http.StatusNotFound, "Attachment not found.", qerrors.ExitNotFound, inbound_emails.NotOpsNote},
		{http.StatusBadGateway, "The raw message could not be read.", qerrors.ExitGenericError, "retry later"},
	}
	for _, tc := range cases {
		t.Run(tc.msg, func(t *testing.T) {
			f := newInboundFixture(t)
			f.attachmentStatus, f.attachmentBody = tc.status, tc.msg
			stdout, _, err := runInboundEmail(t, "download", "inbound-email", "42", "--attachment", "1")
			requireExit(t, err, tc.exit)
			for _, s := range []string{tc.msg, tc.want} {
				if !strings.Contains(err.Error(), s) {
					t.Errorf("error %q lacks %q", err, s)
				}
			}
			if stdout != "" {
				t.Errorf("stdout = %q", stdout)
			}
			if entries, _ := os.ReadDir(f.emailDir()); len(entries) != 0 {
				t.Errorf("quarantine directory holds %v", entries)
			}
		})
	}
}

func TestDownloadInboundEmailALeftoverDataFileRefusesBeforeDownloading(t *testing.T) {
	f := newInboundFixture(t)
	if err := os.MkdirAll(f.emailDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	leftover := filepath.Join(f.emailDir(), "1.xlsx.quarantined")
	if err := os.WriteFile(leftover, []byte("old"), 0o400); err != nil {
		t.Fatal(err)
	}
	_, _, err := runInboundEmail(t, "download", "inbound-email", "42", "--attachment", "1")
	requireExit(t, err, qerrors.ExitBadUsage)
	if !strings.Contains(err.Error(), leftover) {
		t.Errorf("err = %v, want it to name %s", err, leftover)
	}
	if f.downloaded() {
		t.Error("the attachment was downloaded before the refusal")
	}
}

func TestDownloadInboundEmailReplacesOnlyWithForce(t *testing.T) {
	f := newInboundFixture(t)
	args := []string{"download", "inbound-email", "42", "--attachment", "1"}
	if _, _, err := runInboundEmail(t, args...); err != nil {
		t.Fatalf("first download: %v", err)
	}
	path := filepath.Join(f.emailDir(), "1.csv.quarantined")

	f.attachmentBody = "id,amount\n2,20\n"
	stdout, _, err := runInboundEmail(t, args...)
	requireExit(t, err, qerrors.ExitBadUsage)
	if !strings.Contains(err.Error(), "--force") || stdout != "" {
		t.Errorf("err = %v, stdout = %q", err, stdout)
	}
	if data, _ := os.ReadFile(path); string(data) != inboundBody {
		t.Errorf("file was changed without --force: %q", data)
	}
	// The refusal comes before the audited attachment download.
	downloads := 0
	for _, route := range f.mock.Requests() {
		if route == inboundAttachment {
			downloads++
		}
	}
	if downloads != 1 {
		t.Errorf("attachment downloaded %d times; the refused re-run must not download", downloads)
	}

	stdout, _, err = runInboundEmail(t, append(args, "--force")...)
	requireExit(t, err, qerrors.ExitSuccess)
	if stdout != path+"\n" {
		t.Errorf("stdout = %q", stdout)
	}
	if data, _ := os.ReadFile(path); string(data) != f.attachmentBody {
		t.Errorf("file not replaced with --force: %q", data)
	}
}

func TestDownloadInboundEmailAttackerFileNameStaysInQuarantine(t *testing.T) {
	cases := map[string]struct {
		disposition, partName, wantBase string
	}{
		"traversal in Content-Disposition":                   {`attachment; filename="../../x.sh"`, "report.csv", "1.sh.quarantined"},
		"no Content-Disposition, traversal in the part name": {"", `..\..\x.BAT`, "1.bat.quarantined"},
		"no usable extension":                                {`attachment; filename="../../.bashrc/"`, "report.csv", "1.quarantined"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newInboundFixture(t)
			f.disposition = tc.disposition
			f.setPart(map[string]any{"file_name": tc.partName})
			stdout, _, err := runInboundEmail(t, "download", "inbound-email", "42", "--attachment", "1")
			requireExit(t, err, qerrors.ExitSuccess)
			want := filepath.Join(f.emailDir(), tc.wantBase)
			if stdout != want+"\n" {
				t.Errorf("stdout = %q, want %q", stdout, want)
			}
			entries, err := os.ReadDir(f.emailDir())
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, e := range entries {
				names = append(names, e.Name())
			}
			if !slices.Equal(names, []string{tc.wantBase, "1.meta.json"}) && !slices.Equal(names, []string{"1.meta.json", tc.wantBase}) {
				t.Errorf("quarantine directory holds %v", names)
			}
			for _, outside := range []string{filepath.Join(f.home, "x.sh"), filepath.Join(f.home, ".qctl", "x.sh"),
				filepath.Join(f.home, ".qctl", "quarantine", "x.sh")} {
				if _, err := os.Lstat(outside); err == nil {
					t.Errorf("%s was written", outside)
				}
			}
			meta, err := os.ReadFile(filepath.Join(f.emailDir(), "1.meta.json"))
			if err != nil {
				t.Fatal(err)
			}
			var recorded struct {
				OriginalFileName string `json:"original_file_name"`
			}
			if err := json.Unmarshal(meta, &recorded); err != nil {
				t.Fatal(err)
			}
			wantName := tc.partName
			if tc.disposition != "" {
				wantName = strings.TrimSuffix(strings.TrimPrefix(tc.disposition, `attachment; filename="`), `"`)
			}
			if recorded.OriginalFileName != wantName {
				t.Errorf("original_file_name = %q, want %q", recorded.OriginalFileName, wantName)
			}
		})
	}
}
