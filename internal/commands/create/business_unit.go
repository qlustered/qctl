package create

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/qlustered/qctl/internal/business_units"
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/terminal"
	"github.com/spf13/cobra"
)

// NewBusinessUnitCommand creates the 'create business-unit' command.
func NewBusinessUnitCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "business-unit <code>",
		Short: "Create a business unit from a code and a name",
		Long: `Create a business unit in the current organization.

<code> is the unit's key: unique in the organization, 1-64 characters, and
fixed once the unit exists. --name is what the unit is called, 1-255
characters, and can be changed later with 'qctl business-unit rename'.
Surrounding whitespace is removed from both, as the server does.

A code the organization already uses exits 2. Creating a unit needs the
business_unit:create permission.

Output: business-unit/<code> created. -o json and -o yaml print the unit's
applyable BusinessUnit manifest; -o name prints business-unit/<id>.

Examples:
  qctl create business-unit MAR --name Marine
  qctl create business-unit AVI --name "Aviation and Space" -o yaml`,
		Annotations: cmdutil.WithArgKinds(cmdutil.WithFormats(catalog.For("business-unit"), "table", "json", "yaml", "name"), "-"),
		Args:        cobra.ExactArgs(1),
		RunE:        runCreateBusinessUnit,
	}
	cmd.Flags().String("name", "", "Name of the business unit (required)")
	_ = cmd.MarkFlagRequired("name")
	return cmd
}

func runCreateBusinessUnit(cmd *cobra.Command, args []string) error {
	code, err := business_units.CheckCode("<code>", args[0])
	if err != nil {
		return err
	}
	rawName, _ := cmd.Flags().GetString("name")
	name, err := business_units.CheckName("--name", rawName)
	if err != nil {
		return err
	}
	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}
	client := business_units.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	unit, err := client.Create(ctx.Credential.AccessToken, code, name)
	if err != nil {
		return withCodeTakenHint(err, code)
	}
	w := cmdutil.NewResultWriter(cmd)
	fmt.Fprintf(w.Human, "business-unit/%s created\n", terminal.Sanitize(unit.Code))
	return w.Write(business_units.FromAPI(unit), "business-unit/"+unit.ID.String())
}

// withCodeTakenHint adds to a 409 from the create the commands that change an
// existing unit instead.
func withCodeTakenHint(err error, code string) error {
	var apiErr *business_units.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusConflict {
		return err
	}
	ref := cmdutil.ShellArg(code)
	hint := fmt.Sprintf("the organization already has a business unit with code %s, and a code never changes. "+
		"Rename that unit with 'qctl business-unit rename %s <new-name>', or declare it in a BusinessUnit manifest for 'qctl apply -f'.",
		ref, ref)
	return fmt.Errorf("%w\n\nHint: %s", err, hint)
}
