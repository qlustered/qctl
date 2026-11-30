package reveal

import (
	"fmt"

	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/cmdutil"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/markdown"
	"github.com/qlustered/qctl/internal/pii_reveals"
	"github.com/spf13/cobra"
)

func newAlertCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "alert <alert-id>",
		Short: "Show one alert's message with its personal data unmasked",
		Long: `Show one alert's message with the personal-data values in it unmasked. The
alert may be a blocker or a warning; both share one id space.

The alert is named by its id, or as alert/<id>. Its table is read from the
alert itself (one extra request); --table <name> or --table-id <id> names it
instead, and one that is not on that table is refused (404, exit 3).

The message is printed alone on stdout, rendered as qctl describe alert
renders it; the line saying the reveal was recorded goes to stderr. -o json
and -o yaml print the server's answer, {value, event_id}, with the message
markup intact.

Examples:
  qctl reveal alert 123
  qctl reveal alert alert/123 --table orders -o json`,
		Annotations: annotations(pii_reveals.KindAlert),
		Args:        cobra.ExactArgs(1),
		RunE:        runAlert,
	}
	cmdutil.AddTableFlags(cmd, "Table the alert is on (default: read from the alert)")
	return cmd
}

func runAlert(cmd *cobra.Command, args []string) error {
	id, err := cmdutil.ParseIntArgs(args, "alert ID")
	if err != nil {
		return err
	}
	if id[0] <= 0 {
		return qerrors.NewBadUsagef("invalid alert ID: %s", args[0])
	}
	if err := cmdutil.ValidateOptionalTableSelector(cmd, ""); err != nil {
		return err
	}
	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}
	tableID, given, err := cmdutil.OptionalTableID(ctx, cmd, "")
	if err != nil {
		return err
	}
	if !given {
		alert, err := alerts.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity).
			GetAlert(ctx.Credential.AccessToken, id[0])
		if err != nil {
			return fmt.Errorf("failed to find the table of alert/%d: %w", id[0], err)
		}
		tableID = alert.DatasetID
	}
	what := fmt.Sprintf("alert/%d's message", id[0])
	return send(cmd, ctx, tableID, pii_reveals.AlertTarget(id[0]), what, markdown.PlainText)
}
