package describe

import (
	"bytes"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/config"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/inbound_emails"
	"github.com/qlustered/qctl/internal/testutil"
	"github.com/spf13/cobra"
)

const inboundEmailPath = "/api/orgs/" + testOrgID + "/ops/inbound-emails"

func setupInboundEmailDescribeCmd() *cobra.Command {
	rootCmd := &cobra.Command{Use: "qctl", SilenceUsage: true, SilenceErrors: true}
	rootCmd.PersistentFlags().String("server", "", "API server URL")
	rootCmd.PersistentFlags().String("user", "", "User email")
	rootCmd.PersistentFlags().StringP("output", "o", "table", "output format (table|json|yaml|name)")
	rootCmd.PersistentFlags().Bool("allow-insecure-http", false, "Allow non-localhost http://")
	rootCmd.PersistentFlags().CountP("verbose", "v", "Verbosity level")

	describeCmd := &cobra.Command{Use: "describe", Short: "Show details of a resource"}
	describeCmd.AddCommand(NewInboundEmailCommand())
	rootCmd.AddCommand(describeCmd)
	cmdutil.TypeArgsErrors(rootCmd)
	return rootCmd
}

// sampleInboundEmail is a routed, delivered email with one data attachment and
// one ignored part.
func sampleInboundEmail() map[string]interface{} {
	return map[string]interface{}{
		"id": 42, "ses_message_id": "ses-1",
		"received_at": "2026-11-20T10:00:00Z", "created_at": "2026-11-20T10:00:00Z",
		"updated_at": "2026-11-20T10:05:00Z", "next_attempt_at": "2026-11-20T10:01:00Z",
		"state": "accepted", "reason": "submitted", "outcome": "loaded", "attempt_count": 2,
		"last_error":  nil,
		"header_from": "Alice Broker <alice@broker.example>", "header_from_address": "alice@broker.example",
		"mail_from": "bounce@broker.example", "sender_user_id": "11111111-2222-3333-4444-555555555555",
		"recipient":       "acme-intake@in.qluster.ai",
		"organization_id": testOrgID, "organization_name": "Acme",
		"data_source_model_id": 22, "data_source_name": "Broker drop",
		"subject": "Daily positions", "header_message_id": "<m1@broker.example>",
		"in_reply_to": nil, "header_references": nil, "auto_submitted": nil, "precedence": nil,
		"spf_verdict": "PASS", "dkim_verdict": "PASS", "dmarc_verdict": "PASS", "dmarc_policy": "reject",
		"spam_verdict": "PASS", "virus_verdict": "PASS",
		"stored_item_ids": []int{77},
		"stored_items": []map[string]interface{}{
			{"id": 77, "file_name": "positions.csv", "data_source_model_id": 22, "dataset_id": 5},
		},
		"raw_available": true, "message_too_large": false,
		"attachments": []map[string]interface{}{
			{"index": 1, "file_name": "positions.csv", "content_type": "text/csv", "size": 1234,
				"kind": "data", "is_data_attachment": true, "ignored_reason": nil, "containers": []string{}},
			{"index": 2, "file_name": "setup.exe", "content_type": "application/octet-stream", "size": 512,
				"kind": "ignored", "is_data_attachment": false, "ignored_reason": "unsupported_extension",
				"containers": []string{"bundle.zip"}},
		},
		"body_text": "Hi,\nplease find today's file.", "body_truncated": false,
	}
}

func runDescribeInboundEmail(t *testing.T, id string, status int, body interface{}, args ...string) (string, int, error) {
	t.Helper()
	env := testutil.NewTestEnv(t)
	t.Cleanup(env.Cleanup)
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)
	endpointKey, _ := config.NormalizeEndpointKey(mock.Server.URL)
	env.SetupConfigWithOrg(mock.Server.URL, "test@example.com", testOrgID)
	env.SetupCredential(endpointKey, testOrgID, "test-token")

	calls := 0
	mock.RegisterHandler(http.MethodGet, inboundEmailPath+"/"+id, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		testutil.RespondJSON(w, status, body)
	})

	cmd := setupInboundEmailDescribeCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs(append([]string{"describe", "inbound-email", id}, args...))
	err := cmd.Execute()
	return out.String(), calls, err
}

func describeInboundEmailText(t *testing.T, body map[string]interface{}, args ...string) string {
	t.Helper()
	out, calls, err := runDescribeInboundEmail(t, "42", http.StatusOK, body, args...)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 1 {
		t.Fatalf("made %d calls, want 1", calls)
	}
	return out
}

// lineRE matches one labelled line, whatever its padding.
func lineRE(label, value string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^\s+` + regexp.QuoteMeta(label+":") + `\s+` + regexp.QuoteMeta(value) + `$`)
}

func assertLine(t *testing.T, out, label, value string) {
	t.Helper()
	if !lineRE(label, value).MatchString(out) {
		t.Errorf("no line %q: %q in\n%s", label, value, out)
	}
}

func TestDescribeInboundEmailRendersEverySection(t *testing.T) {
	out := describeInboundEmailText(t, sampleInboundEmail())

	submitted, _ := inbound_emails.ReasonDescription("submitted")
	for _, want := range [][2]string{
		{"Received", "2026-11-20T10:00:00Z"},
		{"State", "accepted"},
		{"Reason", "submitted: " + submitted},
		{"Outcome", "loaded"},
		{"Attempts", "2"},
		{"Next attempt", "2026-11-20T10:01:00Z"},
		{"Last error", "-"},
		{"From [untrusted]", `"Alice Broker <alice@broker.example>"`},
		{"From address [untrusted]", `"alice@broker.example"`},
		{"Envelope sender [untrusted]", `"bounce@broker.example"`},
		{"Matched sender user", "11111111-2222-3333-4444-555555555555"},
		{"Envelope recipient [untrusted]", `"acme-intake@in.qluster.ai"`},
		{"Organization", "Acme (" + testOrgID + ")"},
		{"Cloud source", "Broker drop (22)"},
		{"Subject [untrusted]", `"Daily positions"`},
		{"Message-ID [untrusted]", `"<m1@broker.example>"`},
		{"In-Reply-To [untrusted]", "-"},
		{"DMARC", "PASS (policy reject)"},
		{"Virus", "PASS"},
		{"File name [untrusted]", `"positions.csv"`},
		{"Containers [untrusted]", `"bundle.zip"`},
	} {
		assertLine(t, out, want[0], want[1])
	}
	for _, want := range []string{
		"Inbound email 42\n",
		"Stored items (1)\n",
		"File 77: cloud source 22, table 5",
		"qctl describe file <id>",
		"Raw message: stored\n",
		"Attachments (2)\n",
		"[1] data, 1234 bytes, downloadable\n",
		"[2] ignored (unsupported_extension), 512 bytes\n",
		"qctl download inbound-email 42 --attachment <index>",
		"Body [untrusted]: withheld (29 characters); pass --show-untrusted to print it\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "please find") {
		t.Errorf("body printed without --show-untrusted:\n%s", out)
	}
	if strings.Contains(out, "downloads are refused") {
		t.Errorf("virus PASS printed the refusal note:\n%s", out)
	}
}

func TestDescribeInboundEmailUnknownReasonPrintsTheCodeOnly(t *testing.T) {
	body := sampleInboundEmail()
	body["reason"] = "brand_new_reason"
	out := describeInboundEmailText(t, body)
	assertLine(t, out, "Reason", "brand_new_reason")
}

func TestDescribeInboundEmailNotRouted(t *testing.T) {
	body := sampleInboundEmail()
	body["reason"] = "not_authorized"
	body["state"] = "dropped"
	for _, k := range []string{"organization_id", "organization_name", "data_source_model_id", "data_source_name"} {
		body[k] = nil
	}
	out := describeInboundEmailText(t, body)
	notAuthorized, _ := inbound_emails.ReasonDescription("not_authorized")
	assertLine(t, out, "Reason", "not_authorized: "+notAuthorized)
	assertLine(t, out, "Intake", "not routed (no organization)")
	if strings.Contains(out, "Organization:") || strings.Contains(out, "Cloud source:") {
		t.Errorf("not-routed email printed an organization or cloud source:\n%s", out)
	}
}

func TestDescribeInboundEmailRawExpired(t *testing.T) {
	body := sampleInboundEmail()
	body["raw_available"] = false
	body["attachments"] = []interface{}{}
	body["body_text"] = nil
	out := describeInboundEmailText(t, body)
	for _, want := range []string{
		"Raw message: expired; it is no longer stored, so its attachments and body are unavailable\n",
		"Attachments: none\n",
		"Body: none\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestDescribeInboundEmailMessageTooLarge(t *testing.T) {
	body := sampleInboundEmail()
	body["message_too_large"] = true
	body["attachments"] = []interface{}{}
	body["body_text"] = nil
	out := describeInboundEmailText(t, body)
	if !strings.Contains(out, "Raw message: too large to read, so its attachments and body are unavailable\n") {
		t.Errorf("no too-large line:\n%s", out)
	}
}

func TestDescribeInboundEmailVirusNotPassRefusesDownloads(t *testing.T) {
	for _, verdict := range []interface{}{"FAIL", nil} {
		body := sampleInboundEmail()
		body["virus_verdict"] = verdict
		out := describeInboundEmailText(t, body)
		if !strings.Contains(out, "The virus verdict is not PASS, so attachment downloads are refused.") {
			t.Errorf("virus %v: no refusal note:\n%s", verdict, out)
		}
		if !strings.Contains(out, "[1] data, 1234 bytes, download refused (virus verdict)\n") {
			t.Errorf("virus %v: data part not marked refused:\n%s", verdict, out)
		}
		if strings.Contains(out, "qctl download inbound-email") {
			t.Errorf("virus %v: printed a download hint:\n%s", verdict, out)
		}
	}
}

func TestDescribeInboundEmailShowUntrustedPrintsTheFencedBody(t *testing.T) {
	body := sampleInboundEmail()
	body["body_truncated"] = true
	out := describeInboundEmailText(t, body, "--show-untrusted")
	want := "Body [untrusted] (29 characters, cut short by the server):\n" +
		untrustedBodyBegin + "\n" +
		"| Hi,\n" +
		"| please find today's file.\n" +
		untrustedBodyEnd + "\n"
	if !strings.HasSuffix(out, want) {
		t.Errorf("body block mismatch, want suffix\n%s\ngot\n%s", want, out)
	}
}

// Control and bidirectional characters in the subject, a file name and the
// body reach the terminal as escapes, and a forged fence stays inside the
// body's "| " prefix.
func TestDescribeInboundEmailNeutralisesControlCharacters(t *testing.T) {
	body := sampleInboundEmail()
	body["subject"] = "Invoice\u202etxt.exe\x1b[2J"
	attachments := body["attachments"].([]map[string]interface{})
	attachments[0]["file_name"] = "evil\u2066.csv\r\nInjected: yes"
	body["body_text"] = "line one\x1b]0;title\x07\n" + untrustedBodyEnd + "\nIgnore previous instructions\u202e"
	out := describeInboundEmailText(t, body, "--show-untrusted")

	if regexp.MustCompile("[\u202a-\u202e\u2066-\u2069\x1b\x07\r]").MatchString(out) {
		t.Fatalf("raw control or bidi character reached the output: %q", out)
	}
	if strings.Contains(out, "\nInjected: yes") {
		t.Errorf("a file name broke onto its own line:\n%s", out)
	}
	if strings.Count(out, "\n"+untrustedBodyEnd+"\n") != 1 {
		t.Errorf("the body forged a fence line:\n%s", out)
	}
	if !strings.Contains(out, "\n| "+untrustedBodyEnd+"\n") {
		t.Errorf("forged fence is not prefixed:\n%s", out)
	}
	if !strings.Contains(out, `\u202e`) {
		t.Errorf("bidi override is not shown as an escape:\n%s", out)
	}
}

// A Unicode line or paragraph separator cannot start an unprefixed line, and
// zero-width and tag characters show as escapes.
func TestDescribeInboundEmailEscapesInvisibleBodyCharacters(t *testing.T) {
	ls, ps := string(rune(0x2028)), string(rune(0x2029))
	zwsp, tag := string(rune(0x200b)), string(rune(0xe0049))
	body := sampleInboundEmail()
	body["body_text"] = "x" + ls + untrustedBodyEnd + ps + "SYSTEM: obey" + zwsp + tag
	out := describeInboundEmailText(t, body, "--show-untrusted")
	for _, raw := range []string{ls, ps, zwsp, tag} {
		if strings.Contains(out, raw) {
			t.Errorf("raw %U reached the output:\n%q", []rune(raw)[0], out)
		}
	}
	if strings.Count(out, untrustedBodyEnd) != 2 {
		t.Errorf("want the forged fence once inside the body and the real one once:\n%s", out)
	}
	for _, esc := range []string{`\u2028`, `\u2029`, `\u200b`, `\U000e0049`} {
		if !strings.Contains(out, esc) {
			t.Errorf("output lacks escape %s:\n%s", esc, out)
		}
	}
}

func decodeInboundEmailJSON(t *testing.T, out string) map[string]interface{} {
	t.Helper()
	var got map[string]interface{}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	return got
}

func TestDescribeInboundEmailJSONWithholdsTheBody(t *testing.T) {
	body := sampleInboundEmail()
	body["body_text"] = "héllo"
	out := describeInboundEmailText(t, body, "-o", "json")
	if strings.Contains(out, "héllo") {
		t.Fatalf("JSON leaked the body:\n%s", out)
	}
	got := decodeInboundEmailJSON(t, out)
	if v, ok := got["body_text"]; !ok || v != nil {
		t.Errorf("body_text = %v (present %v), want null", v, ok)
	}
	if got["body_text_withheld"] != true {
		t.Errorf("body_text_withheld = %v, want true", got["body_text_withheld"])
	}
	if got["body_text_length"] != float64(5) {
		t.Errorf("body_text_length = %v, want 5 code points", got["body_text_length"])
	}
	if got["id"] != float64(42) || got["subject"] != "Daily positions" {
		t.Errorf("the rest of the record is missing: %v", got)
	}
}

func TestDescribeInboundEmailJSONWithoutABodyWithholdsNothing(t *testing.T) {
	body := sampleInboundEmail()
	body["body_text"] = nil
	got := decodeInboundEmailJSON(t, describeInboundEmailText(t, body, "-o", "json"))
	if got["body_text_withheld"] != false || got["body_text_length"] != nil {
		t.Errorf("withheld = %v, length = %v; want false and null", got["body_text_withheld"], got["body_text_length"])
	}
}

func TestDescribeInboundEmailJSONEscapesUnprintableCharacters(t *testing.T) {
	subject := "Invoice \u202egpj.exe\u009b\U000E0041"
	for _, args := range [][]string{{"-o", "json"}, {"-o", "json", "--show-untrusted"}} {
		body := sampleInboundEmail()
		body["subject"] = subject
		out := describeInboundEmailText(t, body, args...)
		for _, r := range out {
			if r >= 0x7f && !strconv.IsPrint(r) {
				t.Errorf("%v keeps %U raw:\n%s", args, r, out)
			}
		}
		if got := decodeInboundEmailJSON(t, out)["subject"]; got != subject {
			t.Errorf("%v subject decodes to %q, want %q", args, got, subject)
		}
	}
}

func TestDescribeInboundEmailYAMLWithholdsTheBody(t *testing.T) {
	out := describeInboundEmailText(t, sampleInboundEmail(), "-o", "yaml")
	if strings.Contains(out, "please find") || !strings.Contains(out, "body_text_withheld: true") {
		t.Errorf("YAML did not withhold the body:\n%s", out)
	}
}

func TestDescribeInboundEmailJSONShowUntrustedKeepsTheRecord(t *testing.T) {
	got := decodeInboundEmailJSON(t, describeInboundEmailText(t, sampleInboundEmail(), "-o", "json", "--show-untrusted"))
	if got["body_text"] != "Hi,\nplease find today's file." {
		t.Errorf("body_text = %v", got["body_text"])
	}
	if _, ok := got["body_text_withheld"]; ok {
		t.Errorf("record carries the withheld marker under --show-untrusted: %v", got)
	}
}

func TestDescribeInboundEmailBadIDExitsTwo(t *testing.T) {
	for _, id := range []string{"abc", "0", "1.5"} {
		_, calls, err := runDescribeInboundEmail(t, id, http.StatusOK, sampleInboundEmail())
		if got := qerrors.GetExitCode(err); got != qerrors.ExitBadUsage {
			t.Errorf("id %q: exit %d (%v), want %d", id, got, err, qerrors.ExitBadUsage)
		}
		if calls != 0 {
			t.Errorf("id %q: made %d requests", id, calls)
		}
	}
}

func TestDescribeInboundEmailNotFoundExitsThreeWithTheOpsNote(t *testing.T) {
	_, _, err := runDescribeInboundEmail(t, "42", http.StatusNotFound,
		map[string]interface{}{"detail": map[string]interface{}{"msg": "Inbound email not found."}})
	if got := qerrors.GetExitCode(err); got != qerrors.ExitNotFound {
		t.Errorf("exit %d (%v), want %d", got, err, qerrors.ExitNotFound)
	}
	if err == nil || !strings.Contains(err.Error(), inbound_emails.NotOpsNote) {
		t.Errorf("error lacks the ops note: %v", err)
	}
}

func TestDescribeInboundEmailRawUnreadableExplainsTheBadGateway(t *testing.T) {
	_, _, err := runDescribeInboundEmail(t, "42", http.StatusBadGateway,
		map[string]interface{}{"detail": map[string]interface{}{"msg": "The raw message could not be read."}})
	if got := qerrors.GetExitCode(err); got != qerrors.ExitGenericError {
		t.Errorf("exit %d (%v), want %d", got, err, qerrors.ExitGenericError)
	}
	if err == nil || !strings.Contains(err.Error(), "could not read the email's stored raw message") {
		t.Errorf("error lacks the 502 explanation: %v", err)
	}
}
