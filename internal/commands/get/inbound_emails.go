package get

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/inbound_emails"
	"github.com/qlustered/qctl/internal/output"
	"github.com/qlustered/qctl/internal/pkg/tableui"
	"github.com/qlustered/qctl/internal/pkg/timeutil"
	"github.com/qlustered/qctl/internal/terminal"
	"github.com/spf13/cobra"
)

const inboundEmailColumns = "id,received,from,to,intake,subject,state,reason"

// inboundEmailMaxLimit is the largest page the list route serves.
const inboundEmailMaxLimit = 200

// inboundEmailRow is the table-display projection of one inbound email.
type inboundEmailRow struct {
	ID             string `json:"id"`
	Received       string `json:"received"`
	ReceivedAt     string `json:"received_at"`
	From           string `json:"from"`
	HeaderFrom     string `json:"header_from"`
	MailFrom       string `json:"mail_from"`
	To             string `json:"to"`
	Intake         string `json:"intake"`
	CloudSourceID  string `json:"cloud_source_id"`
	Organization   string `json:"organization"`
	OrganizationID string `json:"organization_id"`
	Subject        string `json:"subject"`
	State          string `json:"state"`
	Reason         string `json:"reason"`
	Outcome        string `json:"outcome"`
	StoredItemIDs  string `json:"stored_item_ids"`
}

// NewInboundEmailsCommand creates the get inbound-emails command.
func NewInboundEmailsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "inbound-emails",
		Short: "List inbound emails, newest first (ops, platform-wide)",
		Long: `List the emails the platform received, newest first, with what became of
each one: its STATE and the REASON code behind it.

This is an operations surface: the routes answer 404 (exit 3) to anyone whose
role in the current organization is not ops. The list is platform-wide --
every organization's emails, whichever organization the current context
points at -- and includes emails routed to no organization, such as a
not_authorized drop from an unknown sender.

Filters, each sent only when given:
  --from             the From header address or the envelope sender, exact and
                     case-insensitive; "Name <address>" is accepted
  --to               the envelope recipient, case-insensitive
  --cloud-source-id  the cloud source (email intake) the email was routed to
  --state            one of received, processing, accepted, held, dropped,
                     failed, expired
  --reason           a reason code such as not_authorized, address_retired or
                     no_data_file; passed to the server as typed
  --since            received at or after: an RFC 3339 timestamp, a date
                     (midnight UTC) or a duration before now (24h, 90m)
  --until            received before: an RFC 3339 timestamp or a date
                     (midnight UTC)

--limit sets the page size (1-200, the server's default is 50). When more
emails match, a table ends with a stderr line naming the --cursor value that
fetches the next page; repeat the same filters with it.

FROM is the From header's address as the server parsed it -- the address
--from matches -- when that header holds a single mailbox, the whole From
header when it holds anything else, and the envelope sender (MAIL_FROM) when
there is no From header. INTAKE is the cloud source the email
was routed to, as name (id). Every value taken from the email itself -- FROM,
HEADER_FROM, MAIL_FROM, TO and SUBJECT -- is shown on one line with control
characters escaped and cut at 200 characters.

Available columns: id, received, received_at, from, header_from, mail_from,
to, intake, cloud_source_id, organization, organization_id, subject, state,
reason, outcome, stored_item_ids. -o json and -o yaml emit the wire page,
next_cursor included; -o json writes each unprintable character from U+007F
up as a \u escape. -o name prints inbound-email/<id> for each email.

Examples:
  qctl get inbound-emails --from broker@example.com
  qctl get inbound-emails --state dropped --reason not_authorized
  qctl get inbound-emails --since 24h
  qctl get inbound-emails --cloud-source-id 42 --limit 200 -o json`,
		Annotations: output.WithNameKind(catalog.For("inbound-email"), inbound_emails.RefKind),
		Args:        cobra.NoArgs,
		RunE:        runInboundEmails,
	}
	cmd.Flags().String("from", "", "Only emails from this address (From header address or envelope sender)")
	cmd.Flags().String("to", "", "Only emails sent to this envelope recipient")
	cmdutil.RefInt(cmd.Flags(), "cloud-source-id", "cloud-source", "Only emails routed to this cloud source")
	cmd.Flags().String("state", "", "Only emails in this state: "+strings.Join(api.EnumValues[api.InboundEmailState](), ", "))
	cmd.Flags().String("reason", "", "Only emails with this reason code, e.g. not_authorized")
	cmd.Flags().String("since", "", "Only emails received at or after this time: 2026-08-30T14:00:00Z, 2026-08-30 (midnight UTC), or 24h")
	cmd.Flags().String("until", "", "Only emails received before this time: 2026-08-30T14:00:00Z or 2026-08-30 (midnight UTC)")
	cmd.Flags().Int("limit", 50, "Maximum emails per page (1-200)")
	cmd.Flags().String("cursor", "", "Fetch the page after this next_cursor value")
	cmdutil.DeclareColumns(cmd, []inboundEmailRow(nil))
	return cmd
}

func runInboundEmails(cmd *cobra.Command, _ []string) error {
	params, err := inboundEmailListParams(cmd)
	if err != nil {
		return err
	}
	if isTableFormat(cmd) {
		if err := validateColumnsFlag(cmd, []inboundEmailRow(nil)); err != nil {
			return err
		}
	}
	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}

	page, err := inbound_emails.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity).
		List(ctx.Credential.AccessToken, params)
	if err != nil {
		if qerrors.GetExitCode(err) == qerrors.ExitNotFound {
			return fmt.Errorf("failed to list inbound emails: %w\n\n%s", err, inbound_emails.NotOpsNote)
		}
		return fmt.Errorf("failed to list inbound emails: %w", err)
	}

	format, _ := cmd.Flags().GetString("output")
	switch format {
	case string(output.FormatJSON):
		return inbound_emails.WriteJSON(cmd.OutOrStdout(), page)
	case string(output.FormatYAML):
		return output.WriteRaw(cmd.OutOrStdout(), format, page)
	case string(output.FormatName):
		for _, email := range page.Emails {
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s/%d\n", inbound_emails.RefKind, email.ID); err != nil {
				return err
			}
		}
		return nil
	}
	return printInboundEmailTable(cmd, ctx, page)
}

// printInboundEmailTable prints page as a table, or a stderr line when it is
// empty, and the next-page hint on stderr.
func printInboundEmailTable(cmd *cobra.Command, ctx *cmdutil.CommandContext, page *inbound_emails.Page) error {
	stderr := cmd.ErrOrStderr()
	if len(page.Emails) == 0 {
		if filters := activeFilters(cmd); len(filters) > 0 {
			fmt.Fprintf(stderr, "No inbound emails matched %s in any organization.\n", strings.Join(filters, ", "))
		} else {
			fmt.Fprintln(stderr, "No inbound emails found in any organization.")
		}
		return nil
	}
	printContextBanner(cmd, ctx)
	if err := tableui.PrintFromCmd(cmd, inboundEmailRows(page.Emails), inboundEmailColumns); err != nil {
		return err
	}
	if page.NextCursor != nil && *page.NextCursor != "" {
		fmt.Fprintf(stderr, "\nMore emails match. For the next page, repeat the same filters with: --cursor %s\n",
			terminal.Sanitize(*page.NextCursor))
	}
	return nil
}

// inboundEmailListParams validates the filter flags and returns the query
// parameters for the ones the user set.
func inboundEmailListParams(cmd *cobra.Command) (*inbound_emails.ListParams, error) {
	params := &inbound_emails.ListParams{}
	for name, dst := range map[string]**string{
		"from": &params.Sender, "to": &params.Recipient, "reason": &params.Reason, "cursor": &params.Cursor,
	} {
		if cmd.Flags().Changed(name) {
			value, _ := cmd.Flags().GetString(name)
			*dst = &value
		}
	}

	sourceID, haveSource, err := cmdutil.PositiveIDFlag(cmd, "cloud-source-id")
	if err != nil {
		return nil, err
	}
	if haveSource {
		params.DataSourceModelID = &sourceID
	}

	if cmd.Flags().Changed("state") {
		value, _ := cmd.Flags().GetString("state")
		values := api.EnumValues[api.InboundEmailState]()
		if !slices.Contains(values, value) {
			return nil, qerrors.NewBadUsagef("--state must be one of: %s", strings.Join(values, ", "))
		}
		state := inbound_emails.State(value)
		params.State = &state
	}

	if params.ReceivedFrom, err = parseHistoryTimeFlag(cmd, "since", true); err != nil {
		return nil, err
	}
	if params.ReceivedBefore, err = parseHistoryTimeFlag(cmd, "until", false); err != nil {
		return nil, err
	}

	limit, err := cmdutil.PositiveCountFlag(cmd, "limit")
	if err != nil {
		return nil, err
	}
	if limit > inboundEmailMaxLimit {
		return nil, qerrors.NewBadUsagef("--limit must be between 1 and %d (got %d)", inboundEmailMaxLimit, limit)
	}
	if cmd.Flags().Changed("limit") {
		params.Limit = &limit
	}
	return params, nil
}

func inboundEmailRows(emails []inbound_emails.Row) []inboundEmailRow {
	rows := make([]inboundEmailRow, 0, len(emails))
	for _, e := range emails {
		row := inboundEmailRow{
			ID:         strconv.Itoa(e.ID),
			Received:   timeutil.FormatRelative(e.ReceivedAt),
			ReceivedAt: e.ReceivedAt.UTC().Format(time.RFC3339),
			From:       untrustedEmailCell(inboundEmailFrom(e)),
			MailFrom:   untrustedEmailCell(e.MailFrom),
			To:         untrustedEmailCell(e.Recipient),
			State:      string(e.State),
			Reason:     stringOrEmpty(e.Reason),
			Outcome:    stringOrEmpty(e.Outcome),
			Subject:    untrustedEmailCell(stringOrEmpty(e.Subject)),
			HeaderFrom: untrustedEmailCell(stringOrEmpty(e.HeaderFrom)),
		}
		if e.DataSourceModelID != nil {
			row.CloudSourceID = strconv.Itoa(*e.DataSourceModelID)
			row.Intake = row.CloudSourceID
			if name := stringOrEmpty(e.DataSourceName); name != "" {
				row.Intake = fmt.Sprintf("%s (%d)", name, *e.DataSourceModelID)
			}
		}
		row.Organization = stringOrEmpty(e.OrganizationName)
		if e.OrganizationID != nil {
			row.OrganizationID = e.OrganizationID.String()
		}
		ids := make([]string, len(e.StoredItemIds))
		for i, id := range e.StoredItemIds {
			ids[i] = strconv.Itoa(id)
		}
		row.StoredItemIDs = strings.Join(ids, ",")
		rows = append(rows, row)
	}
	return rows
}

// inboundEmailFrom returns e's header_from_address when it has one, else its
// From header when that is not blank, else its envelope sender.
func inboundEmailFrom(e inbound_emails.Row) string {
	if addr := strings.TrimSpace(stringOrEmpty(e.HeaderFromAddress)); addr != "" {
		return addr
	}
	if header := strings.TrimSpace(stringOrEmpty(e.HeaderFrom)); header != "" {
		return header
	}
	return e.MailFrom
}

// untrustedEmailCell renders a value taken from an email for one table cell:
// every run of whitespace becomes one space, the value is cut to
// inbound_emails.UntrustedTextMaxRunes runes (a cut value ends with "…"), and
// terminal.Sanitize escapes what control characters remain.
func untrustedEmailCell(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if runes := []rune(s); len(runes) > inbound_emails.UntrustedTextMaxRunes {
		s = string(runes[:inbound_emails.UntrustedTextMaxRunes]) + "…"
	}
	return terminal.Sanitize(inbound_emails.EscapeUnprintable(s))
}

// stringOrEmpty returns *s, or "" for nil.
func stringOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
