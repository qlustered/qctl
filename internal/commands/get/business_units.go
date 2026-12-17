package get

import (
	"fmt"
	"strings"

	"github.com/qlustered/qctl/internal/business_units"
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/output"
	"github.com/qlustered/qctl/internal/pkg/tableui"
	"github.com/qlustered/qctl/internal/pkg/timeutil"
	"github.com/spf13/cobra"
)

// businessUnitDisplay is a row of the business unit table.
type businessUnitDisplay struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	ID        string `json:"id"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

const businessUnitColumns = "code,name,id,updated_at"

// NewBusinessUnitsCommand creates the get business-units command.
func NewBusinessUnitsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "business-units [<code-or-id>...]",
		Short: "List business units, or display the ones named",
		Long: `List the current organization's business units, one page at a time,
ordered by code.

With arguments, display each business unit named: an argument shaped like a
UUID is a unit's id, anything else is its code. --page and --limit list one
page and are refused beside arguments.

-o json|yaml prints each unit as an applyable BusinessUnit manifest: one named
unit prints its manifest alone, and a list or several named units print a List
of manifests. -o name prints business-unit/<id>.

Examples:
  qctl get business-units
  qctl get business-units MAR AVI
  qctl get business-units MAR -o yaml > marine.yaml`,
		Annotations: catalog.For("business-unit"),
		Args:        cobra.ArbitraryArgs,
		RunE:        runGetBusinessUnits,
	}
	cmd.Flags().Int("limit", 50, "Maximum number of business units to return")
	cmd.Flags().Int("page", 1, "Page number")
	cmd.Flags().String("columns", "", "Comma-separated list of columns to display (table format only)\n"+
		"Available: "+strings.Join(cmdutil.DeclareColumns(cmd, []businessUnitDisplay(nil)), ", "))
	return cmd
}

func runGetBusinessUnits(cmd *cobra.Command, args []string) error {
	page, limit, err := paginationFlags(cmd)
	if err != nil {
		return err
	}
	if len(args) > 0 && (cmd.Flags().Changed("page") || cmd.Flags().Changed("limit")) {
		return qerrors.NewBadUsage("--page and --limit list one page; they do not apply to named business units")
	}
	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}
	client := business_units.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	if len(args) > 0 {
		return printNamedBusinessUnits(cmd, client, ctx.Credential.AccessToken, args)
	}

	resp, err := client.List(ctx.Credential.AccessToken, page, limit)
	if err != nil {
		return err
	}
	if len(resp.Results) == 0 {
		skip, err := printEmptyResult(cmd, ctx, "business units", []businessUnitDisplay{}, resp.TotalRows)
		if err != nil || skip {
			return err
		}
	}
	printContextBanner(cmd, ctx)
	lp := listPage{noun: "business units", page: &page, limit: &limit, total: resp.TotalRows, more: resp.Next != nil, noFilters: true}
	return printListPage(cmd, businessUnitManifests(resp.Results), lp, func(data any) error {
		return printBusinessUnits(cmd, data)
	})
}

// printNamedBusinessUnits prints the units refs name, in their order. A ref
// that names no unit fails the command before anything is printed.
func printNamedBusinessUnits(cmd *cobra.Command, client *business_units.Client, token string, refs []string) error {
	units, err := client.All(token)
	if err != nil {
		return err
	}
	var named []business_units.Unit
	var missing []string
	for _, ref := range refs {
		if unit := business_units.Match(units, ref); unit != nil {
			named = append(named, *unit)
		} else {
			missing = append(missing, ref)
		}
	}
	if len(missing) > 0 {
		return business_units.NotFound(missing...)
	}
	manifests := businessUnitManifests(named)
	var data any = manifests
	if format, _ := cmd.Flags().GetString("output"); format == string(output.FormatJSON) || format == string(output.FormatYAML) {
		if len(manifests) == 1 {
			data = manifests[0]
		} else {
			data = output.NewList(manifests, nil, nil, nil, nil)
		}
	}
	return printBusinessUnits(cmd, data)
}

// printBusinessUnits prints manifests through the display projection, and
// anything else, a manifest or a List of them, as it is.
func printBusinessUnits(cmd *cobra.Command, data any) error {
	if manifests, ok := data.([]*business_units.Manifest); ok {
		rows := make([]businessUnitDisplay, len(manifests))
		for i, m := range manifests {
			rows[i] = businessUnitDisplay{
				Code:      m.Metadata.Code,
				Name:      m.Spec.Name,
				ID:        m.Status.ID.String(),
				CreatedAt: timeutil.FormatRelative(m.Status.CreatedAt),
				UpdatedAt: timeutil.FormatRelative(m.Status.UpdatedAt),
			}
		}
		data = rows
	}
	if err := tableui.PrintFromCmd(cmd, data, businessUnitColumns); err != nil {
		return fmt.Errorf("failed to print output: %w", err)
	}
	return nil
}

func businessUnitManifests(units []business_units.Unit) []*business_units.Manifest {
	manifests := make([]*business_units.Manifest, len(units))
	for i := range units {
		manifests[i] = business_units.FromAPI(&units[i])
	}
	return manifests
}
