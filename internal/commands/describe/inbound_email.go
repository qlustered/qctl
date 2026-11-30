package describe

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/inbound_emails"
	"github.com/qlustered/qctl/internal/output"
	"github.com/qlustered/qctl/internal/terminal"
	"github.com/spf13/cobra"
)

const showUntrustedFlag = "show-untrusted"

// NewInboundEmailCommand creates the describe inbound-email command.
func NewInboundEmailCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "inbound-email <id>",
		Short: "Describe one inbound email: senders, verdicts, outcome and attachments",
		Long: `Show one inbound email, by its integer id or inbound-email/<id>: when it
was received, its state, reason and outcome with a plain-language line for a
known reason, attempts and last error; the header From, envelope sender and
matched sender user; the envelope recipient and the organization and cloud
source it was routed to; subject and message headers; SPF, DKIM, DMARC, spam
and virus verdicts; the stored items (files) it produced; and the attachments
of the raw message, with the index 'qctl download inbound-email' takes.

The route requires the ops role in the current organization and answers 404
otherwise. Any email can be read whichever organization is current, including
one routed to no organization.

Everything taken from the email itself is attacker-controlled. The text view
labels each such field [untrusted] and prints it Go-quoted, on one line, cut
to 200 characters, with control and bidirectional characters escaped. The
body is withheld: only its length in characters is printed unless
--show-untrusted is passed, which prints it between fences with every line
prefixed by "| " and control characters escaped.

-o json or -o yaml emits the detail record. Without --show-untrusted its
body_text is null, body_text_withheld says whether a body was removed, and
body_text_length is the removed body's length in Unicode code points (null
when there was none). With --show-untrusted the record is emitted unchanged.
-o json writes each unprintable character from U+007F up (bidirectional,
zero-width, C1, tag) as a \u escape, which decodes back to the same value;
YAML values are not escaped beyond YAML's own encoding.

Examples:
  # Why was this email dropped?
  qctl describe inbound-email 42

  # Read its body too
  qctl describe inbound-email 42 --show-untrusted

  # The detail record, body withheld
  qctl describe inbound-email 42 -o json`,
		Annotations: cmdutil.WithFormats(catalog.For("inbound-email"), outputFormatTable, outputFormatJSON, outputFormatYAML),
		Args:        cobra.ExactArgs(1),
		RunE:        describeInboundEmail,
	}
	cmd.Flags().Bool(showUntrustedFlag, false, "Print the email body (untrusted, sanitized) and keep body_text in -o json|yaml")
	return cmd
}

func describeInboundEmail(cmd *cobra.Command, args []string) error {
	id, err := strconv.Atoi(args[0])
	if err != nil || id <= 0 {
		return qerrors.NewBadUsagef("inbound email id must be a positive integer, got %q", args[0])
	}
	showUntrusted, _ := cmd.Flags().GetBool(showUntrustedFlag)

	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}
	c := inbound_emails.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	detail, err := c.Get(ctx.Credential.AccessToken, id)
	if err != nil {
		switch inbound_emails.StatusCode(err) {
		case http.StatusNotFound:
			return fmt.Errorf("%w\n\n%s", err, inbound_emails.NotOpsNote)
		case http.StatusBadGateway:
			return fmt.Errorf("%w\n\nThe server could not read the email's stored raw message; retry later", err)
		}
		return err
	}

	format, _ := cmd.Flags().GetString("output")
	if format == outputFormatJSON || format == outputFormatYAML {
		var record any = withholdBody(detail)
		if showUntrusted {
			record = detail
		}
		if format == outputFormatJSON {
			return inbound_emails.WriteJSON(cmd.OutOrStdout(), record)
		}
		return output.WriteRaw(cmd.OutOrStdout(), format, record)
	}
	_, err = fmt.Fprint(cmd.OutOrStdout(), formatInboundEmail(detail, showUntrusted))
	return err
}

// withheldDetail is a detail record whose body_text is replaced by a marker.
type withheldDetail struct {
	*inbound_emails.Detail
	BodyText         *string `json:"body_text"`
	BodyTextWithheld bool    `json:"body_text_withheld"`
	BodyTextLength   *int    `json:"body_text_length"`
}

func withholdBody(d *inbound_emails.Detail) withheldDetail {
	w := withheldDetail{Detail: d}
	if d.BodyText != nil {
		n := utf8.RuneCountInString(*d.BodyText)
		w.BodyTextWithheld = true
		w.BodyTextLength = &n
	}
	return w
}

const inboundEmailLabelWidth = 32

// emailLines builds the text view one labelled line at a time.
type emailLines struct {
	b strings.Builder
}

func (l *emailLines) heading(s string) {
	if l.b.Len() > 0 {
		l.b.WriteByte('\n')
	}
	l.b.WriteString(s)
	l.b.WriteByte('\n')
}

func (l *emailLines) field(label, value string) {
	fmt.Fprintf(&l.b, "  %-*s %s\n", inboundEmailLabelWidth, label+":", value)
}

// untrusted writes an attacker-controlled field; nil prints "-".
func (l *emailLines) untrusted(label string, v *string) {
	value := "-"
	if v != nil {
		value = inbound_emails.UntrustedEmailText(*v)
	}
	l.field(label+" [untrusted]", value)
}

func (l *emailLines) line(s string) {
	l.b.WriteString("  ")
	l.b.WriteString(s)
	l.b.WriteByte('\n')
}

// plain renders a server-produced value; nil or "" prints "-".
func plain(v *string) string {
	if v == nil || *v == "" {
		return "-"
	}
	return terminal.Sanitize(*v)
}

func emailTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// virusPassed reports whether the virus verdict, trimmed and upper-cased, is
// PASS.
func virusPassed(d *inbound_emails.Detail) bool {
	return d.VirusVerdict != nil && strings.ToUpper(strings.TrimSpace(*d.VirusVerdict)) == "PASS"
}

func formatInboundEmail(d *inbound_emails.Detail, showUntrusted bool) string {
	var l emailLines
	l.heading(fmt.Sprintf("Inbound email %d", d.ID))
	l.field("Received", emailTime(d.ReceivedAt))
	l.field("State", terminal.Sanitize(string(d.State)))
	l.field("Reason", inboundEmailReason(d.Reason))
	l.field("Outcome", plain(d.Outcome))
	l.field("Attempts", strconv.Itoa(d.AttemptCount))
	l.field("Next attempt", emailTime(d.NextAttemptAt))
	l.field("Last error", plain(d.LastError))

	l.heading("Sender")
	l.untrusted("From", d.HeaderFrom)
	l.untrusted("From address", d.HeaderFromAddress)
	l.untrusted("Envelope sender", &d.MailFrom)
	matched := "-"
	if d.SenderUserID != nil {
		matched = d.SenderUserID.String()
	}
	l.field("Matched sender user", matched)

	l.heading("Recipient")
	l.untrusted("Envelope recipient", &d.Recipient)
	if d.OrganizationID == nil {
		l.field("Intake", "not routed (no organization)")
	} else {
		l.field("Organization", fmt.Sprintf("%s (%s)", plain(d.OrganizationName), d.OrganizationID.String()))
		cloudSource := "-"
		if d.DataSourceModelID != nil {
			cloudSource = fmt.Sprintf("%s (%d)", plain(d.DataSourceName), *d.DataSourceModelID)
		}
		l.field("Cloud source", cloudSource)
	}

	l.heading("Message")
	l.untrusted("Subject", d.Subject)
	l.untrusted("Message-ID", d.HeaderMessageID)
	l.untrusted("In-Reply-To", d.InReplyTo)
	l.untrusted("References", d.HeaderReferences)
	l.untrusted("Auto-Submitted", d.AutoSubmitted)
	l.untrusted("Precedence", d.Precedence)

	l.heading("Verdicts")
	l.field("SPF", plain(d.SpfVerdict))
	l.field("DKIM", plain(d.DkimVerdict))
	dmarc := plain(d.DmarcVerdict)
	if d.DmarcPolicy != nil && *d.DmarcPolicy != "" {
		dmarc += " (policy " + terminal.Sanitize(*d.DmarcPolicy) + ")"
	}
	l.field("DMARC", dmarc)
	l.field("Spam", plain(d.SpamVerdict))
	l.field("Virus", plain(d.VirusVerdict))
	if !virusPassed(d) {
		l.line("The virus verdict is not PASS, so attachment downloads are refused.")
	}

	writeStoredItems(&l, d.StoredItems)
	writeRawMessage(&l, d)
	writeAttachments(&l, d)
	writeBody(&l, d, showUntrusted)
	return l.b.String()
}

func inboundEmailReason(reason *string) string {
	if reason == nil || *reason == "" {
		return "-"
	}
	code := terminal.Sanitize(*reason)
	if description, ok := inbound_emails.ReasonDescription(*reason); ok {
		return code + ": " + description
	}
	return code
}

func writeStoredItems(l *emailLines, items []inbound_emails.StoredItem) {
	if len(items) == 0 {
		l.heading("Stored items: none")
		return
	}
	l.heading(fmt.Sprintf("Stored items (%d)", len(items)))
	for _, item := range items {
		l.line(fmt.Sprintf("File %d: cloud source %d, table %d", item.ID, item.DataSourceModelID, item.DatasetID))
		l.untrusted("  File name", item.FileName)
	}
	l.line("Run 'qctl describe file <id>' for one of them.")
}

func writeRawMessage(l *emailLines, d *inbound_emails.Detail) {
	switch {
	case !d.RawAvailable:
		l.heading("Raw message: expired; it is no longer stored, so its attachments and body are unavailable")
	case d.MessageTooLarge:
		l.heading("Raw message: too large to read, so its attachments and body are unavailable")
	default:
		l.heading("Raw message: stored")
	}
}

func writeAttachments(l *emailLines, d *inbound_emails.Detail) {
	if len(d.Attachments) == 0 {
		l.heading("Attachments: none")
		return
	}
	l.heading(fmt.Sprintf("Attachments (%d)", len(d.Attachments)))
	passed := virusPassed(d)
	downloadable := false
	for _, part := range d.Attachments {
		summary := terminal.Sanitize(string(part.Kind))
		if part.IgnoredReason != nil {
			summary += " (" + terminal.Sanitize(string(*part.IgnoredReason)) + ")"
		}
		if part.Size != nil {
			summary += fmt.Sprintf(", %d bytes", *part.Size)
		}
		if part.Kind == api.MailPartKindData {
			if passed {
				summary += ", downloadable"
				downloadable = true
			} else {
				summary += ", download refused (virus verdict)"
			}
		}
		l.line(fmt.Sprintf("[%d] %s", part.Index, summary))
		l.untrusted("  File name", part.FileName)
		l.untrusted("  Content type", part.ContentType)
		if len(part.Containers) > 0 {
			quoted := make([]string, len(part.Containers))
			for i, c := range part.Containers {
				quoted[i] = inbound_emails.UntrustedEmailText(c)
			}
			l.field("  Containers [untrusted]", strings.Join(quoted, " > "))
		}
	}
	if downloadable {
		l.line(fmt.Sprintf("Download a data attachment: qctl download inbound-email %d --attachment <index>", d.ID))
	}
}

const (
	untrustedBodyBegin = "----- BEGIN UNTRUSTED EMAIL BODY -----"
	untrustedBodyEnd   = "----- END UNTRUSTED EMAIL BODY -----"
)

func writeBody(l *emailLines, d *inbound_emails.Detail, showUntrusted bool) {
	if d.BodyText == nil {
		l.heading("Body: none")
		return
	}
	size := fmt.Sprintf("%d characters", utf8.RuneCountInString(*d.BodyText))
	if d.BodyTruncated {
		size += ", cut short by the server"
	}
	if !showUntrusted {
		l.heading(fmt.Sprintf("Body [untrusted]: withheld (%s); pass --%s to print it", size, showUntrustedFlag))
		return
	}
	l.heading(fmt.Sprintf("Body [untrusted] (%s):", size))
	l.b.WriteString(untrustedBodyBegin + "\n")
	for _, line := range strings.Split(*d.BodyText, "\n") {
		line = inbound_emails.EscapeUnprintable(strings.TrimSuffix(line, "\r"))
		l.b.WriteString("| " + terminal.Sanitize(line) + "\n")
	}
	l.b.WriteString(untrustedBodyEnd + "\n")
}
