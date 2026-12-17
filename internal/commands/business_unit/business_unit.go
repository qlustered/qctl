// Package business_unit implements the `qctl business-unit` command group:
// changes to one of an organization's business units.
package business_unit //nolint:revive // Package path matches the command group's noun.

import (
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/spf13/cobra"
)

// NewCommand creates the `business-unit` parent command.
func NewCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "business-unit",
		Short: "Change one of the organization's business units",
		Long: `Change one of the current organization's business units (-O selects another).

  rename   give a business unit a new name; its code never changes

List the units with:
  qctl get business-units
Create one with:
  qctl create business-unit <code> --name <name>`,
		Annotations: catalog.Parent(),
		RunE:        cmdutil.SubcommandRequired,
	}
	cmd.AddCommand(newRenameCommand())
	return cmd
}
