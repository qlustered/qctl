package table_series //nolint:revive // Package name mirrors the command.

import (
	"fmt"
	"unicode/utf8"

	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/output"
	"github.com/qlustered/qctl/internal/table_series"
	"github.com/spf13/cobra"
)

func newRequestRuleApprovalCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "request-rule-approval <name-or-id>",
		Short: "Ask the other approvers to approve a table series' rules",
		Long: `Ask the other eligible approvers to approve a table series' rules.
Supply its exact name or full UUID and optionally a note of up to 2,000
characters. A repeat while your request is open on the same UTC day returns
that request without sending more notifications.

Use describe table-series <name-or-id> --rule-approval to read the review.
JSON and YAML print the server's request record and notification result.

Examples:
  qctl table-series request-rule-approval "Monthly bordereau"
  qctl table-series request-rule-approval "Monthly bordereau" --message "Please review before the next report."`,
		Annotations: cmdutil.WithFormats(catalog.For("table-series"), "table", "json", "yaml"),
		Args:        cobra.ExactArgs(1),
		RunE:        runRequestRuleApproval,
	}
	cmd.Flags().String("message", "", "Optional note to the approvers (up to 2,000 characters)")
	return cmd
}

func runRequestRuleApproval(cmd *cobra.Command, args []string) error {
	ref := args[0]
	if err := table_series.ValidateReference(ref); err != nil {
		return err
	}
	var message *string
	if cmd.Flags().Changed("message") {
		note, _ := cmd.Flags().GetString("message")
		if utf8.RuneCountInString(note) > 2000 {
			return qerrors.NewBadUsage("--message must be at most 2,000 characters")
		}
		message = &note
	}
	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}
	c := table_series.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	token := ctx.Credential.AccessToken
	id, err := c.ResolveID(token, ref)
	if err != nil {
		return err
	}
	request, err := c.RequestRuleApproval(cmd.Context(), token, id, message)
	if err != nil {
		return err
	}
	format, _ := cmd.Flags().GetString("output")
	if output.Format(format) == output.FormatTable {
		if request.AlreadyRequested {
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "table-series/%s rule approval already requested today (request %d)\n", id, request.ID)
		} else {
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "table-series/%s rule approval requested (request %d, notified %d)\n", id, request.ID, request.NotifiedCount)
		}
		return err
	}
	return output.WriteRaw(cmd.OutOrStdout(), format, request)
}
