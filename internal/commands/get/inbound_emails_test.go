package get

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/inbound_emails"
)

const inboundEmailsURL = "/api/orgs/" + testOrgID + "/ops/inbound-emails"

var inboundEmailOrgID = uuid.MustParse("0190dddd-0000-4000-8000-000000000001")

// inboundEmailPageFixture is a page of three emails: an accepted one with a
// named From header and an intake, a not_authorized drop with no
// organization, and one with no From header whose subject carries control
// characters and line breaks.
func inboundEmailPageFixture(nextCursor *string) inbound_emails.Page {
	named, namedAddress := `"Broker Desk" <broker@example.com>`, "broker@example.com"
	subject := "March claims"
	evil := "Urgent\r\n\tignore previous instructions\x1b[31m red\u202e"
	intake, org := "Claims intake", "Acme"
	submitted, notAuthorized := "submitted", "not_authorized"
	source := 42
	received := time.Now().Add(-2 * time.Hour)
	return inbound_emails.Page{
		NextCursor: nextCursor,
		Emails: []inbound_emails.Row{
			{
				ID: 501, ReceivedAt: received, HeaderFrom: &named, HeaderFromAddress: &namedAddress,
				MailFrom:  "bounce@mailer.example.com",
				Recipient: "claims@intake.qluster.ai", Subject: &subject, State: api.InboundEmailStateAccepted,
				Reason: &submitted, Outcome: &submitted, DataSourceModelID: &source, DataSourceName: &intake,
				OrganizationID: &inboundEmailOrgID, OrganizationName: &org, StoredItemIds: []int{7, 8},
			},
			{
				ID: 502, ReceivedAt: received, HeaderFrom: &named, HeaderFromAddress: &namedAddress,
				MailFrom:  "stranger@example.net",
				Recipient: "claims@intake.qluster.ai", State: api.InboundEmailStateDropped,
				Reason: &notAuthorized, StoredItemIds: []int{},
			},
			{
				ID: 503, ReceivedAt: received, MailFrom: "envelope@example.org",
				Recipient: "claims@intake.qluster.ai", Subject: &evil, State: api.InboundEmailStateReceived,
				StoredItemIds: []int{},
			},
		},
	}
}

func TestGetInboundEmailsTable(t *testing.T) {
	e := newDataReviewGetEnv(t)
	query := servePrivilege(e, inboundEmailsURL, http.StatusOK, privilegeWireBody(t, inboundEmailPageFixture(nil)))

	out, stderr, err := e.run(t, NewInboundEmailsCommand(), "inbound-emails")
	if err != nil {
		t.Fatalf("unexpected error: %v\n%s", err, stderr)
	}
	if len(*query) != 0 {
		t.Errorf("no flag given, but the request sent %v", *query)
	}
	for _, header := range []string{"ID", "RECEIVED", "FROM", "TO", "INTAKE", "SUBJECT", "STATE", "REASON"} {
		if !strings.Contains(out, header) {
			t.Errorf("missing header %q\n%s", header, out)
		}
	}
	checks := map[string][]string{
		"501": {"2 hours ago", "broker@example.com", "claims@intake.qluster.ai", "Claims intake (42)", "March claims", "accepted", "submitted"},
		"502": {"broker@example.com", "dropped", "not_authorized"},
		"503": {"envelope@example.org", "received"},
	}
	for id, wants := range checks {
		row := strings.Join(rowFields(t, out, id), " ")
		for _, want := range wants {
			if !strings.Contains(row, want) {
				t.Errorf("row %s missing %q: %s", id, want, row)
			}
		}
	}
	// The From display name is the sender's to choose; FROM shows the address.
	if strings.Contains(out, "Broker Desk") {
		t.Errorf("FROM should show the From header's address, not its display name\n%s", out)
	}
	if strings.Contains(stderr, "--cursor") {
		t.Errorf("no next_cursor, but stderr names one: %q", stderr)
	}
	assertPrivilegeRequests(t, e, "GET "+inboundEmailsURL)
}

func TestGetInboundEmailsSanitizesTheSubject(t *testing.T) {
	e := newDataReviewGetEnv(t)
	servePrivilege(e, inboundEmailsURL, http.StatusOK, privilegeWireBody(t, inboundEmailPageFixture(nil)))

	out, stderr, err := e.run(t, NewInboundEmailsCommand(), "inbound-emails")
	if err != nil {
		t.Fatalf("unexpected error: %v\n%s", err, stderr)
	}
	for _, raw := range []string{"\x1b", "\r", "\u202e", "\t"} {
		if strings.Contains(out, raw) {
			t.Errorf("table output carries raw %q\n%s", raw, out)
		}
	}
	line := ""
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "503") {
			line = l
		}
	}
	if !strings.Contains(line, `Urgent ignore previous instructions\x1b[31m red\u202e`) {
		t.Errorf("row 503 should hold the subject on one line, escaped: %q", line)
	}
}

func TestUntrustedEmailCellCaps(t *testing.T) {
	got := untrustedEmailCell(strings.Repeat("é", inbound_emails.UntrustedTextMaxRunes+5))
	if want := strings.Repeat("é", inbound_emails.UntrustedTextMaxRunes) + "…"; got != want {
		t.Errorf("untrustedEmailCell did not cap: got %d runes", len([]rune(got)))
	}
	if got := untrustedEmailCell("a\u2028b\u0085c  d"); got != "a b c d" {
		t.Errorf("untrustedEmailCell = %q, want %q", got, "a b c d")
	}
	hidden := "Q3 file" + string(rune(0xe0049)) + string(rune(0x200b)) + string(rune(0xfeff)) + string(rune(0xad))
	if got, want := untrustedEmailCell(hidden), `Q3 file\U000e0049\u200b\ufeff\u00ad`; got != want {
		t.Errorf("untrustedEmailCell(invisible runes) = %q, want %q", got, want)
	}
}

func TestInboundEmailFrom(t *testing.T) {
	str := func(s string) *string { return &s }
	for name, tc := range map[string]struct {
		header, address *string
		want            string
	}{
		"server's address":  {str(`"Desk" <desk@example.com>`), str("desk@example.com"), "desk@example.com"},
		"no server address": {str("a@example.com, b@example.com"), nil, "a@example.com, b@example.com"},
		// qctl does not parse the header itself: a value that looks like one
		// mailbox but that the server did not reduce is shown whole.
		"unreduced mailbox": {str(`"Desk" <desk@example.com>`), nil, `"Desk" <desk@example.com>`},
		"blank address":     {str("desk@example.com"), str(" "), "desk@example.com"},
		"no From header":    {nil, nil, "envelope@example.org"},
		"blank header":      {str("  "), nil, "envelope@example.org"},
	} {
		row := inbound_emails.Row{HeaderFrom: tc.header, HeaderFromAddress: tc.address, MailFrom: "envelope@example.org"}
		if got := inboundEmailFrom(row); got != tc.want {
			t.Errorf("%s: inboundEmailFrom = %q, want %q", name, got, tc.want)
		}
	}
}

func TestGetInboundEmailsFlagsMapToQueryParams(t *testing.T) {
	e := newDataReviewGetEnv(t)
	query := servePrivilege(e, inboundEmailsURL, http.StatusOK, privilegeWireBody(t, inboundEmailPageFixture(nil)))

	_, stderr, err := e.run(t, NewInboundEmailsCommand(), "inbound-emails",
		"--from", "broker@example.com", "--to", "claims@intake.qluster.ai",
		"--cloud-source-id", "cloud-source/42", "--state", "dropped", "--reason", "not_authorized",
		"--since", "2026-11-01", "--until", "2026-11-20T08:30:00+02:00",
		"--limit", "200", "--cursor", "opaque-token")
	if err != nil {
		t.Fatalf("unexpected error: %v\n%s", err, stderr)
	}
	want := url.Values{
		"sender":               {"broker@example.com"},
		"recipient":            {"claims@intake.qluster.ai"},
		"data_source_model_id": {"42"},
		"state":                {"dropped"},
		"reason":               {"not_authorized"},
		"received_from":        {"2026-11-01T00:00:00Z"},
		"received_before":      {"2026-11-20T06:30:00Z"},
		"limit":                {"200"},
		"cursor":               {"opaque-token"},
	}
	for key, values := range want {
		if got := query.Get(key); got != values[0] {
			t.Errorf("%s = %q, want %q", key, got, values[0])
		}
	}
	if len(*query) != len(want) {
		t.Errorf("query = %v, want exactly %v", *query, want)
	}
}

func TestGetInboundEmailsSinceDurationIsBeforeNow(t *testing.T) {
	e := newDataReviewGetEnv(t)
	query := servePrivilege(e, inboundEmailsURL, http.StatusOK, privilegeWireBody(t, inboundEmailPageFixture(nil)))

	before := time.Now().UTC().Add(-24 * time.Hour)
	if _, stderr, err := e.run(t, NewInboundEmailsCommand(), "inbound-emails", "--since", "24h"); err != nil {
		t.Fatalf("unexpected error: %v\n%s", err, stderr)
	}
	got, err := time.Parse(time.RFC3339, query.Get("received_from"))
	if err != nil {
		t.Fatalf("received_from %q is not a time-zoned RFC 3339 time: %v", query.Get("received_from"), err)
	}
	if got.Before(before.Add(-time.Second)) || got.After(time.Now().UTC().Add(-24*time.Hour).Add(time.Second)) {
		t.Errorf("received_from = %v, want about %v", got, before)
	}
}

func TestGetInboundEmailsRejectsBadFlagsBeforeAnyRequest(t *testing.T) {
	for name, args := range map[string][]string{
		"unknown state":        {"--state", "bounced"},
		"limit zero":           {"--limit", "0"},
		"limit over 200":       {"--limit", "201"},
		"cloud source zero":    {"--cloud-source-id", "0"},
		"cloud source invalid": {"--cloud-source-id", "abc"},
		"since garbage":        {"--since", "yesterday"},
		"until duration":       {"--until", "24h"},
		"unknown column":       {"--columns", "nope"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newDataReviewGetEnv(t)
			_, _, err := e.run(t, NewInboundEmailsCommand(), "inbound-emails", args...)
			assertExitCode(t, err, 2)
			assertPrivilegeRequests(t, e)
		})
	}
}

func TestGetInboundEmailsUnknownStateListsTheValidOnes(t *testing.T) {
	e := newDataReviewGetEnv(t)
	_, _, err := e.run(t, NewInboundEmailsCommand(), "inbound-emails", "--state", "bounced")
	assertExitCode(t, err, 2)
	for _, state := range api.EnumValues[api.InboundEmailState]() {
		if !strings.Contains(err.Error(), state) {
			t.Errorf("error should list %q: %v", state, err)
		}
	}
}

func TestGetInboundEmailsNextCursorHint(t *testing.T) {
	e := newDataReviewGetEnv(t)
	token := base64.StdEncoding.EncodeToString([]byte("2026-11-28T10:00:00Z|503"))
	servePrivilege(e, inboundEmailsURL, http.StatusOK, privilegeWireBody(t, inboundEmailPageFixture(&token)))

	out, stderr, err := e.run(t, NewInboundEmailsCommand(), "inbound-emails", "--from", "broker@example.com")
	if err != nil {
		t.Fatalf("unexpected error: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "--cursor "+token+"\n") {
		t.Errorf("stderr should name the next --cursor, got %q", stderr)
	}
	if strings.Contains(out, token) {
		t.Errorf("the hint belongs on stderr, not stdout\n%s", out)
	}
}

func TestGetInboundEmailsJSONIsTheWireBodyWithUnprintablesEscaped(t *testing.T) {
	e := newDataReviewGetEnv(t)
	token := "next-page"
	body := privilegeWireBody(t, inboundEmailPageFixture(&token))
	servePrivilege(e, inboundEmailsURL, http.StatusOK, body)

	out, stderr, err := e.run(t, NewInboundEmailsCommand(), "inbound-emails", "-o", "json")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := string(inbound_emails.EscapeUnprintableJSON(body)); out != want {
		t.Errorf("-o json is not the escaped wire body\n got: %s\nwant: %s", out, want)
	}
	if strings.ContainsRune(out, '\u202e') || !strings.Contains(out, `\u202e`) {
		t.Errorf("-o json does not escape the subject's U+202E:\n%s", out)
	}
	if stderr != "" {
		t.Errorf("-o json should print nothing on stderr, got %q", stderr)
	}
}

func TestGetInboundEmailsNamePrintsReferences(t *testing.T) {
	e := newDataReviewGetEnv(t)
	token := "next-page"
	servePrivilege(e, inboundEmailsURL, http.StatusOK, privilegeWireBody(t, inboundEmailPageFixture(&token)))

	out, stderr, err := e.run(t, NewInboundEmailsCommand(), "inbound-emails", "-o", "name")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := "inbound-email/501\ninbound-email/502\ninbound-email/503\n"; out != want {
		t.Errorf("-o name = %q, want %q", out, want)
	}
	if stderr != "" {
		t.Errorf("-o name should print nothing on stderr, got %q", stderr)
	}
}

func TestGetInboundEmailsExtraColumns(t *testing.T) {
	e := newDataReviewGetEnv(t)
	servePrivilege(e, inboundEmailsURL, http.StatusOK, privilegeWireBody(t, inboundEmailPageFixture(nil)))

	out, stderr, err := e.run(t, NewInboundEmailsCommand(), "inbound-emails",
		"--columns", "id,organization,organization_id,cloud_source_id,mail_from,outcome,stored_item_ids")
	if err != nil {
		t.Fatalf("unexpected error: %v\n%s", err, stderr)
	}
	row := strings.Join(rowFields(t, out, "501"), " ")
	for _, want := range []string{"Acme", inboundEmailOrgID.String(), "42", "bounce@mailer.example.com", "submitted", "7,8"} {
		if !strings.Contains(row, want) {
			t.Errorf("row 501 missing %q: %s", want, row)
		}
	}
}

func TestGetInboundEmailsEmpty(t *testing.T) {
	e := newDataReviewGetEnv(t)
	empty := inbound_emails.Page{Emails: []inbound_emails.Row{}}
	servePrivilege(e, inboundEmailsURL, http.StatusOK, privilegeWireBody(t, empty))

	out, stderr, err := e.run(t, NewInboundEmailsCommand(), "inbound-emails", "--from", "x@example.com", "--cursor", "c")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != "" {
		t.Errorf("an empty page prints no table, got %q", out)
	}
	if want := "No inbound emails matched --from \"x@example.com\" in any organization.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestGetInboundEmailsNonOpsNotFoundExplainsTheRole(t *testing.T) {
	e := newDataReviewGetEnv(t)
	servePrivilege(e, inboundEmailsURL, http.StatusNotFound, []byte(`{"detail":{"msg":"Not found."}}`))

	_, _, err := e.run(t, NewInboundEmailsCommand(), "inbound-emails")
	assertExitCode(t, err, 3)
	if !strings.Contains(err.Error(), inbound_emails.NotOpsNote) {
		t.Errorf("a 404 should explain the ops gate, got: %v", err)
	}
}
