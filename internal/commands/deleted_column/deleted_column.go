// Package deleted_column implements the `qctl deleted-column` command group.
package deleted_column //nolint:revive // Package name mirrors the command.

import (
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/spf13/cobra"
)

// NewCommand creates the `deleted-column` parent command.
func NewCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "deleted-column",
		Short: "Change the decision recorded for a column deleted from a table",
		Long: `Change the decision recorded when a column was deleted from a table: its
reason and its future-files policy. None of these commands brings the column
back.

Read the records with:
  qctl get deleted-columns <table>
  qctl describe deleted-column <record-id> --table <table>`,
		Annotations: catalog.Parent(),
		RunE:        cmdutil.SubcommandRequired,
	}
	cmd.AddCommand(newEditCommand())
	return cmd
}
