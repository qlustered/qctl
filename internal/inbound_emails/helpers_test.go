package inbound_emails //nolint:revive // Established package-path style in this repo.

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// atlasReasonCodes is InboundEmailReason in atlas
// cettings/controllers/inbound_email_processor.py, in its declared order.
var atlasReasonCodes = []string{
	"submitted", "virus", "not_authorized", "address_retired", "auth_failed", "multiple_data_files",
	"message_too_large", "attachment_too_large", "cloud_link_only", "no_data_file", "unsupported_attachment",
	"raw_missing", "submission_refused", "publish_refused", "publish_deferred_exhausted", "attempts_exhausted",
	"retention_elapsed", "comment_posted", "reply_token_unknown", "reply_sender_refused", "reply_suppressed",
	"reply_token_expired", "reply_thread_resolved", "reply_access_lost", "reply_empty", "nil_recorded",
	"demo_terms_not_accepted",
}

func TestEveryAtlasReasonHasADescription(t *testing.T) {
	for _, code := range atlasReasonCodes {
		description, ok := ReasonDescription(code)
		if !ok || strings.TrimSpace(description) == "" {
			t.Errorf("ReasonDescription(%q) = %q, %v", code, description, ok)
		}
	}
	if len(reasonDescriptions) != len(atlasReasonCodes) {
		t.Errorf("%d descriptions for %d atlas codes: a description names a code atlas does not have",
			len(reasonDescriptions), len(atlasReasonCodes))
	}
}

func TestReasonDescriptionUnknownCode(t *testing.T) {
	if description, ok := ReasonDescription("made_up"); ok || description != "" {
		t.Errorf("ReasonDescription(made_up) = %q, %v", description, ok)
	}
}

func TestUntrustedEmailText(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"plain", "Monthly bordereau", `"Monthly bordereau"`},
		{"quotes are escaped", `say "hi"`, `"say \"hi\""`},
		{"line breaks and tabs collapse", "line one\r\n\tline two\nthree", `"line one line two three"`},
		{"unicode separators collapse", "a\u2028b\u0085c", `"a b c"`},
		{"escape sequence", "\x1b[31mred\x1b[0m", `"\x1b[31mred\x1b[0m"`},
		{"bidi override", "invoice\u202egpj.exe", `"invoice\u202egpj.exe"`},
		{"invalid utf-8", "a\xffb", "\"a\ufffdb\""},
		{"non-ASCII text stays", "Café", `"Café"`},
		{"empty", "", `""`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := UntrustedEmailText(tc.in); got != tc.want {
				t.Errorf("UntrustedEmailText(%q) = %s, want %s", tc.in, got, tc.want)
			}
		})
	}
}

func TestUntrustedEmailTextCapsLength(t *testing.T) {
	exact := strings.Repeat("é", UntrustedTextMaxRunes)
	if got := UntrustedEmailText(exact); got != `"`+exact+`"` {
		t.Errorf("a value of exactly the cap was changed: %s", got)
	}
	got := UntrustedEmailText(exact + "x")
	if got != `"`+exact+`"…` {
		t.Errorf("over-cap value = %s", got)
	}
	if n := utf8.RuneCountInString(got); n != UntrustedTextMaxRunes+3 {
		t.Errorf("rune count = %d", n)
	}
	// Collapsed breaks count once toward the cap.
	collapsed := strings.Repeat("\n", 1000) + "tail"
	if got := UntrustedEmailText(collapsed); got != `" tail"` {
		t.Errorf("collapsed = %s", got)
	}
}

func TestQuarantineExt(t *testing.T) {
	cases := map[string]string{
		"report.csv":          "csv",
		"x.CSV":               "csv",
		"../../evil.sh":       "sh",
		`..\..\evil.BAT`:      "bat",
		"noext":               "",
		"a.toolongextension1": "",
		"a.abcdefghij":        "abcdefghij",
		"trailing.":           "",
		"a.tar.gz":            "gz",
		"a.c$v":               "",
		"a.çsv":               "",
		"dir.d/noext":         "",
		"":                    "",
	}
	for in, want := range cases {
		if got := quarantineExt(in); got != want {
			t.Errorf("quarantineExt(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEscapeUnprintableJSON(t *testing.T) {
	value := "a\u202eb\u009bc\u200bd\U000E0041e\x7ff\u00a0g é😀 <tag>\u2028"
	encoded, err := json.MarshalIndent(map[string]string{"subject": value}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	escaped := string(EscapeUnprintableJSON(encoded))
	for _, esc := range []string{`\u202e`, `\u009b`, `\u200b`, `\udb40\udc41`, `\u007f`, `\u00a0`, `\u2028`} {
		if !strings.Contains(escaped, esc) {
			t.Errorf("output lacks %s: %s", esc, escaped)
		}
	}
	for _, r := range escaped {
		if r >= 0x7f && !strconv.IsPrint(r) {
			t.Errorf("output keeps %U raw: %q", r, escaped)
		}
	}
	if !strings.Contains(escaped, "é😀") {
		t.Errorf("printable characters were escaped: %s", escaped)
	}
	var decoded map[string]string
	if err := json.Unmarshal([]byte(escaped), &decoded); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, escaped)
	}
	if decoded["subject"] != value {
		t.Errorf("decoded %q, want %q", decoded["subject"], value)
	}
}
