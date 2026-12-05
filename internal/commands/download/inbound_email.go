package download

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/inbound_emails"
	"github.com/qlustered/qctl/internal/terminal"
	"github.com/spf13/cobra"
)

type inboundEmailDownloadOptions struct {
	force bool
}

// NewInboundEmailCommand creates the download inbound-email command.
func NewInboundEmailCommand() *cobra.Command {
	opts := &inboundEmailDownloadOptions{}
	cmd := &cobra.Command{
		Use:   "inbound-email <id>",
		Short: "Download one attachment of an inbound email into quarantine (ops only)",
		Long: `Download one attachment of an inbound email into qctl's quarantine directory.

Attachments come from outside senders and can carry malware or instructions
aimed at an agent, so qctl never writes one where it would be opened. The file
goes to ~/.qctl/quarantine/inbound-emails/<id>/ as <index>.<ext>.quarantined,
read-only (mode 0400), with <index>.meta.json beside it recording the email id,
the original file name, content type, size, SHA-256, the email's verdicts and
the download time. qctl never opens, runs or prints the file. Do not open it on
this machine or let an agent read it; move it to a sandbox to inspect it.

<id> is the email's integer id or inbound-email/<id>. --attachment is the part
index; qctl describe inbound-email <id> lists them.
Before downloading, qctl reads the email and refuses (exit 2) when its raw
message is no longer stored or too large to read, its virus verdict is not
PASS, it has no part with that index, or the part is not a data attachment.

stderr carries the sender and the SPF, DKIM, DMARC, spam and virus verdicts;
stdout carries only the quarantined file's path. An existing quarantined copy
of the part, whatever its extension, is replaced only with --force. Only ops
can read inbound emails.

Examples:
  qctl describe inbound-email 42
  qctl download inbound-email 42 --attachment 1
  qctl download inbound-email 42 --attachment 1 --force`,
		Annotations: cmdutil.WithFormats(catalog.For("inbound-email"), "table"),
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := strconv.Atoi(args[0])
			if err != nil || id <= 0 {
				return qerrors.NewBadUsagef("inbound email id must be a positive integer, got %q", args[0])
			}
			index, err := cmdutil.NonNegativeCountFlag(cmd, "attachment")
			if err != nil {
				return err
			}
			return opts.run(cmd, id, index)
		},
	}
	cmd.Flags().Int("attachment", 0, "Part index of the attachment to download (see qctl describe inbound-email)")
	_ = cmd.MarkFlagRequired("attachment")
	cmd.Flags().BoolVar(&opts.force, "force", false, "Replace an existing quarantined copy")
	return cmd
}

func (o *inboundEmailDownloadOptions) run(cmd *cobra.Command, id, index int) error {
	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}
	c := inbound_emails.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	token := ctx.Credential.AccessToken

	detail, err := c.Get(token, id)
	if err != nil {
		switch inbound_emails.StatusCode(err) {
		case http.StatusNotFound:
			return fmt.Errorf("%w\n\n%s", err, inbound_emails.NotOpsNote)
		case http.StatusBadGateway:
			return fmt.Errorf("%w\n\nThe server could not read the raw message from storage; retry later", err)
		}
		return err
	}
	part, err := downloadablePart(detail, index)
	if err != nil {
		return err
	}
	if !o.force {
		if err := inbound_emails.RefuseQuarantined(id, index); err != nil {
			return err
		}
	}
	fmt.Fprintln(cmd.ErrOrStderr(), senderLine(detail))

	attachment, err := c.DownloadAttachment(token, id, index)
	if err != nil {
		return attachmentError(err, id, index)
	}
	fileName := attachment.FileName
	if fileName == "" && part.FileName != nil {
		fileName = *part.FileName
	}
	contentType := attachment.ContentType
	if contentType == "" && part.ContentType != nil {
		contentType = *part.ContentType
	}
	path, err := inbound_emails.WriteQuarantined(inbound_emails.QuarantinedAttachment{
		EmailID:      id,
		PartIndex:    index,
		FileName:     fileName,
		ContentType:  contentType,
		Data:         attachment.Data,
		Verdicts:     inbound_emails.VerdictsOf(detail),
		DownloadedAt: time.Now(),
	}, o.force)
	if err != nil {
		return err
	}
	fmt.Fprintln(cmd.OutOrStdout(), path)
	fmt.Fprintf(cmd.ErrOrStderr(),
		"Quarantined: read-only, renamed with .quarantined, metadata beside it in %s.\n"+
			"It came from an outside sender: do not open, run or preview it on this machine, and do not let an agent read it.\n",
		terminal.Sanitize(filepath.Dir(path)))
	return nil
}

// downloadablePart returns part index of d, or a bad-usage error when d's raw
// message is gone or too large, its virus verdict is not PASS, it has no such
// part, or the part is not a data attachment.
func downloadablePart(d *inbound_emails.Detail, index int) (*inbound_emails.Part, error) {
	if !d.RawAvailable {
		return nil, qerrors.NewBadUsagef(
			"inbound email %d: the raw message is no longer stored (its retention expired), so its attachments cannot be downloaded", d.ID)
	}
	if d.MessageTooLarge {
		return nil, qerrors.NewBadUsagef(
			"inbound email %d: the raw message is too large to read, so its attachments cannot be downloaded", d.ID)
	}
	if verdict := optionalText(d.VirusVerdict); strings.ToUpper(strings.TrimSpace(verdict)) != "PASS" {
		return nil, qerrors.NewBadUsagef(
			"inbound email %d: refused, its virus verdict is %s, not PASS", d.ID, terminal.Sanitize(strconv.Quote(verdict)))
	}
	var part *inbound_emails.Part
	indexes := make([]string, 0, len(d.Attachments))
	for i := range d.Attachments {
		indexes = append(indexes, strconv.Itoa(d.Attachments[i].Index))
		if d.Attachments[i].Index == index {
			part = &d.Attachments[i]
		}
	}
	if part == nil {
		if len(indexes) == 0 {
			return nil, qerrors.NewBadUsagef("inbound email %d has no attachment %d: it lists no attachments", d.ID, index)
		}
		return nil, qerrors.NewBadUsagef(
			"inbound email %d has no attachment %d; its attachment indexes are %s (qctl describe inbound-email %d lists them)",
			d.ID, index, strings.Join(indexes, ", "), d.ID)
	}
	if part.Kind != api.MailPartKindData {
		reason := ""
		if part.IgnoredReason != nil {
			reason = fmt.Sprintf(" (ignored: %s)", terminal.Sanitize(string(*part.IgnoredReason)))
		}
		return nil, qerrors.NewBadUsagef(
			"inbound email %d: refused, attachment %d is kind %s%s; only data attachments can be downloaded",
			d.ID, index, terminal.Sanitize(string(part.Kind)), reason)
	}
	return part, nil
}

// senderLine is the stderr line naming d's sender and its verdicts.
func senderLine(d *inbound_emails.Detail) string {
	from := "none"
	if d.HeaderFrom != nil {
		from = inbound_emails.UntrustedEmailText(*d.HeaderFrom)
	}
	v := inbound_emails.VerdictsOf(d)
	return fmt.Sprintf("Sender [untrusted]: From %s, envelope %s. Verdicts: SPF %s, DKIM %s, DMARC %s, spam %s, virus %s.",
		from, inbound_emails.UntrustedEmailText(d.MailFrom),
		verdictText(v.SPF), verdictText(v.DKIM), verdictText(v.DMARC), verdictText(v.Spam), verdictText(v.Virus))
}

func verdictText(v *string) string {
	if v == nil || *v == "" {
		return "none"
	}
	return terminal.Sanitize(*v)
}

func optionalText(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// attachmentError explains an error from the attachment route.
func attachmentError(err error, id, index int) error {
	switch inbound_emails.StatusCode(err) {
	case http.StatusConflict:
		return fmt.Errorf("%w\n\nThe server refuses an attachment when the email did not pass the virus scan, the part is not a data attachment, or the part cannot be read from the message", err)
	case http.StatusGone:
		return fmt.Errorf("%w\n\nThe raw message of inbound email %d is no longer stored, so its attachments cannot be downloaded", err, id)
	case http.StatusNotFound:
		return fmt.Errorf("%w\n\nInbound email %d has no part %d, or it was not found. %s", err, id, index, inbound_emails.NotOpsNote)
	case http.StatusBadGateway:
		return fmt.Errorf("%w\n\nThe server could not read the raw message from storage; retry later", err)
	}
	return err
}
