package diff

import (
	"fmt"

	"github.com/qlustered/qctl/internal/cloud_sources"
	"github.com/qlustered/qctl/internal/commands/cloudsource"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/terminal"
	"github.com/spf13/cobra"
)

// diffCloudSource previews the cloud_sources.ApplyPlan apply sends for doc. An
// update prints the source and its table, the plan's warnings, its changes and
// side effects; a create or an update then prints the request, credentials
// hidden. An update with no changes prints nothing and returns nil.
func diffCloudSource(cmd *cobra.Command, doc document) error {
	prepared, err := cloudsource.Prepare(cmd, doc.Data)
	if err != nil {
		return err
	}
	plan := prepared.Plan
	if !plan.IsCreate() && len(plan.Changes()) == 0 {
		return nil
	}
	out := cmd.OutOrStdout()
	if !plan.IsCreate() {
		existing := plan.Existing()
		fmt.Fprintf(out, "Cloud source : %s (id: %d)\n", terminal.Sanitize(deref(existing.Name)), deref(existing.ID))
		fmt.Fprintf(out, "Table        : %s (id: %d)\n\n", terminal.Sanitize(deref(existing.DatasetName)), deref(existing.DatasetID))
		for _, warning := range plan.Warnings() {
			fmt.Fprintln(out, terminal.Sanitize("Warning: "+warning))
		}
		if exported, live, ok := plan.StaleExport(); ok {
			fmt.Fprintf(out, "Warning: cloud source changed since this manifest was exported (version %d, now %d); "+
				"applying it may undo an edit made since then.\n", exported, live)
		}
		fmt.Fprint(out, cloud_sources.FormatChanges(plan.Changes(), "  "))
		fmt.Fprintln(out)
		if effects := plan.SideEffects(); len(effects) > 0 {
			fmt.Fprintln(out, "Side effects of this update:")
			for _, effect := range effects {
				fmt.Fprintf(out, "  - %s\n", effect)
			}
			fmt.Fprintln(out)
		}
	}
	if err := plan.WriteRequest(out); err != nil {
		return err
	}
	return qerrors.ErrDiffDifferences
}

// deref returns *p, or the zero value when p is nil.
func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}
