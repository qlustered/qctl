package diff

import (
	"encoding/json"
	"fmt"

	"github.com/qlustered/qctl/internal/business_units"
	"github.com/qlustered/qctl/internal/cmdutil"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/terminal"
	"github.com/spf13/cobra"
)

func diffBusinessUnit(cmd *cobra.Command, doc document) error {
	m, err := business_units.ParseManifest(doc.Data)
	if err != nil {
		return err
	}
	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}
	c := business_units.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	p, err := c.Prepare(ctx.Credential.AccessToken, m)
	if err != nil {
		return fmt.Errorf("prepare business unit diff: %w", err)
	}
	if len(p.Changes) == 0 {
		return nil
	}
	for _, change := range p.Changes {
		oldValue, _ := json.Marshal(change.Old)
		newValue, _ := json.Marshal(change.New)
		fmt.Fprintf(cmd.OutOrStdout(), "%s : %s -> %s\n", change.Field, terminal.Sanitize(string(oldValue)), terminal.Sanitize(string(newValue)))
	}
	body, err := p.RequestJSON()
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "\nrequest body:\n%s\n", terminal.Sanitize(string(body)))
	return qerrors.ErrDiffDifferences
}
