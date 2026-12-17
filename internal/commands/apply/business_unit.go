package apply

import (
	"fmt"

	"github.com/qlustered/qctl/internal/business_units"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/terminal"
	"github.com/spf13/cobra"
)

func applyBusinessUnit(cmd *cobra.Command, doc manifestDoc) (*applyResult, error) {
	m, err := business_units.ParseManifest(doc.Data)
	if err != nil {
		return nil, err
	}
	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return nil, err
	}
	c := business_units.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	p, err := c.Prepare(ctx.Credential.AccessToken, m)
	if err != nil {
		return nil, fmt.Errorf("prepare business unit apply: %w", err)
	}
	label := "business-unit/" + terminal.Sanitize(m.Metadata.Code)
	if len(p.Changes) == 0 {
		fmt.Fprintf(humanOut(cmd), "%s unchanged\n", label)
		return namedApplyResult(business_units.FromAPI(p.Current), "business-unit", p.Current.ID), nil
	}
	unit, err := c.Apply(ctx.Credential.AccessToken, p)
	if err != nil {
		return nil, err
	}
	action := "renamed"
	if p.Create() {
		action = actionCreated
	}
	fmt.Fprintf(humanOut(cmd), "%s %s\n", label, action)
	return namedApplyResult(business_units.FromAPI(unit), "business-unit", unit.ID), nil
}
