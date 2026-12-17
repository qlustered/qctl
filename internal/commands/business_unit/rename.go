package business_unit //nolint:revive // Package path matches the command group's noun.

import (
	"fmt"

	"github.com/qlustered/qctl/internal/business_units"
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/terminal"
	"github.com/spf13/cobra"
)

func newRenameCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "rename <code-or-id> <new-name>",
		Short: "Give a business unit a new name",
		Long: `Give a business unit of the current organization a new name. The unit's
code does not change.

<code-or-id> is the unit's id when it is shaped like a UUID, and its code
otherwise. <new-name> is 1-255 characters; surrounding whitespace is removed,
as the server does. A unit already called <new-name> is left alone and
nothing is sent. A unit the organization does not have exits 3. Renaming a
unit needs the business_unit:edit permission.

Output: business-unit/<code> renamed, or business-unit/<code> unchanged.
-o json and -o yaml print the unit's applyable BusinessUnit manifest; -o name
prints business-unit/<id>.

Examples:
  qctl business-unit rename MAR "Marine and Energy"
  qctl business-unit rename 0193c0de-1a2b-7c3d-8e4f-5a6b7c8d9e0f Marine`,
		Annotations: cmdutil.WithArgKinds(cmdutil.WithFormats(catalog.For("business-unit"), "table", "json", "yaml", "name"), "business-unit", "-"),
		Args:        cobra.ExactArgs(2),
		RunE:        runRename,
	}
}

func runRename(cmd *cobra.Command, args []string) error {
	name, err := business_units.CheckName("<new-name>", args[1])
	if err != nil {
		return err
	}
	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}
	client := business_units.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	token := ctx.Credential.AccessToken
	unit, err := client.Resolve(token, args[0])
	if err != nil {
		return err
	}
	action := "unchanged"
	if unit.Name != name {
		if unit, err = client.Rename(token, unit.ID, name); err != nil {
			return err
		}
		action = "renamed"
	}
	w := cmdutil.NewResultWriter(cmd)
	fmt.Fprintf(w.Human, "business-unit/%s %s\n", terminal.Sanitize(unit.Code), action)
	return w.Write(business_units.FromAPI(unit), "business-unit/"+unit.ID.String())
}
