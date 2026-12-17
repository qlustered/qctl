// Package cloudsource plans a kind: CloudSource manifest for `qctl apply -f`
// and `qctl diff -f`.
package cloudsource

import (
	"fmt"
	"os"
	"strings"

	"github.com/qlustered/qctl/internal/business_units"
	"github.com/qlustered/qctl/internal/cloud_sources"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/datasets"
	qerrors "github.com/qlustered/qctl/internal/errors"
	pkgmanifest "github.com/qlustered/qctl/internal/pkg/manifest"
	"github.com/qlustered/qctl/internal/pkg/secrets"
	"github.com/spf13/cobra"
)

// Prepared is a planned CloudSource apply.
type Prepared struct {
	Manifest *cloud_sources.CloudSourceManifest
	Ctx      *cmdutil.CommandContext
	Client   *cloud_sources.Client
	Plan     *cloud_sources.ApplyPlan
}

// Prepare parses data as a CloudSource manifest, expands its credentials'
// ${VAR} references, validates it, fills in spec.settings_model_id and, from
// spec.business_unit, spec.business_unit_id, and plans the apply, without
// writing anything.
func Prepare(cmd *cobra.Command, data []byte) (*Prepared, error) {
	m, err := ParseManifest(data)
	if err != nil {
		return nil, qerrors.Wrap(qerrors.ExitBadUsage, err, "failed to load manifest")
	}

	ExpandCredentialEnv(m)

	if errs := m.Validate(); len(errs) > 0 {
		var messages []string
		for _, e := range errs {
			messages = append(messages, e.Error())
		}
		return nil, qerrors.NewBadUsagef("manifest validation failed:\n  - %s", strings.Join(messages, "\n  - "))
	}

	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return nil, err
	}

	if err := resolveSettingsModelID(ctx, m); err != nil {
		return nil, err
	}
	if err := resolveBusinessUnit(ctx, m); err != nil {
		return nil, err
	}

	client, err := cloud_sources.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	if err != nil {
		return nil, fmt.Errorf("failed to create client: %w", err)
	}
	plan, err := client.PrepareApply(ctx.Credential.AccessToken, m)
	if err != nil {
		return nil, fmt.Errorf("failed to prepare cloud source apply: %w", err)
	}
	return &Prepared{Manifest: m, Ctx: ctx, Client: client, Plan: plan}, nil
}

// ParseManifest strictly decodes data as one kind: CloudSource document.
func ParseManifest(data []byte) (*cloud_sources.CloudSourceManifest, error) {
	generic, err := pkgmanifest.LoadBytes(data)
	if err != nil {
		return nil, err
	}

	if generic.APIVersion != pkgmanifest.APIVersionV1 {
		return nil, qerrors.NewBadUsagef("expected apiVersion '%s', got '%s'", pkgmanifest.APIVersionV1, generic.APIVersion)
	}
	if generic.Kind != "CloudSource" {
		return nil, qerrors.NewBadUsagef("expected kind 'CloudSource', got '%s'", generic.Kind)
	}
	if err := cloud_sources.CheckRenamedKeys(generic.Spec); err != nil {
		return nil, err
	}

	var manifest cloud_sources.CloudSourceManifest
	if err := pkgmanifest.StrictUnmarshal(data, &manifest); err != nil {
		return nil, err
	}

	return &manifest, nil
}

// ExpandCredentialEnv replaces each of cloud_sources.CredentialFields in m's
// spec that is exactly ${VAR} with VAR's value, and sets a credential that is
// then "" to nil.
func ExpandCredentialEnv(m *cloud_sources.CloudSourceManifest) {
	for _, field := range cloud_sources.CredentialFields(&m.Spec.CloudSourceFields) {
		expandPointer(field)
	}
}

func expandPointer(field **string) {
	if field == nil || *field == nil {
		return
	}
	expanded := **field
	if key, ok := secrets.ExactEnvRef(expanded); ok {
		expanded = os.Getenv(key)
	}
	if expanded == "" {
		*field = nil
		return
	}
	*field = &expanded
}

// resolveSettingsModelID fills in spec.settings_model_id from the table
// spec.dataset_id names, and refuses a supplied one that belongs to a different
// table.
//
// It reads the table on EVERY apply, not only when the field is absent, because
// the check and the fill need the same fact -- which settings model
// spec.dataset_id actually owns -- and there is no cheaper source of it.
//
// The check is not a new rule; it closes a live silent-wrong-table bug. The
// create route drops dataset_id via ignore_keys
// (atlas _create_new_data_source_model_async,
// capi/capi/views/data_source_view.py) and, when settings_model_id is present,
// derives dataset_id from THAT (get_dataset_id_for_settings_model_id_async). So
// a manifest pairing dataset_id: 7 with another table's settings_model_id
// creates the source in the settings model's table, while qctl's own
// PrepareApply existence check looked in table 7 -- a create that lands
// somewhere the manifest does not name, and that the next apply does not find.
//
// Cross-domain composition lives at the command layer here, as it does in
// internal/commands/rows: internal/cloud_sources does not import
// internal/datasets.
func resolveSettingsModelID(ctx *cmdutil.CommandContext, m *cloud_sources.CloudSourceManifest) error {
	dsClient := datasets.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	table, err := dsClient.GetDataset(ctx.Credential.AccessToken, m.Spec.DatasetID)
	if err != nil {
		return fmt.Errorf("failed to read the table named by spec.dataset_id (%d): %w", m.Spec.DatasetID, err)
	}

	// api.DataSetSchemaFull.SettingsModel is a non-pointer struct whose ID is a
	// non-pointer int, so a response body that omits settings_model -- or sends
	// an id of 0 -- decodes silently to the zero value. Filling that in would
	// post settings_model_id: 0 and land in the very
	// get_dataset_id_for_settings_model_id(0) branch this function exists to
	// avoid; on the supplied-value path it would instead produce the nonsense
	// refusal "table \"orders\" owns settings model 0". Exit 1, not 2: the
	// manifest is fine and the user has nothing to correct -- the server
	// answered with something qctl cannot act on -- which is the same reading
	// as PrepareApply's "settings_model_id was not resolved" guard.
	owned := table.SettingsModel.ID
	if owned <= 0 {
		return fmt.Errorf("table %d (%q) reported no settings model", m.Spec.DatasetID, table.Name)
	}
	if m.Spec.SettingsModelID == nil {
		m.Spec.SettingsModelID = &owned
		return nil
	}
	if *m.Spec.SettingsModelID != owned {
		return qerrors.NewBadUsagef(
			"spec.settings_model_id %d does not belong to spec.dataset_id %d (table %q owns settings model %d).\n"+
				"The server derives the target table from settings_model_id, so this manifest would create the\n"+
				"cloud source in a different table than it names.\n"+
				"Drop spec.settings_model_id and let qctl fill it in.",
			*m.Spec.SettingsModelID, m.Spec.DatasetID, table.Name, owned)
	}
	return nil
}

// resolveBusinessUnit sets spec.business_unit_id to the id of the business
// unit spec.business_unit names, when it names one. A code that names no unit
// of the organization is a not-found error, and a spec.business_unit_id that
// names a different unit is bad usage.
func resolveBusinessUnit(ctx *cmdutil.CommandContext, m *cloud_sources.CloudSourceManifest) error {
	if m.Spec.BusinessUnit == nil {
		return nil
	}
	code := *m.Spec.BusinessUnit
	units := business_units.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	unit, err := units.Resolve(ctx.Credential.AccessToken, code)
	if err != nil {
		return fmt.Errorf("spec.business_unit: %w", err)
	}
	if id := m.Spec.BusinessUnitID; id != nil && *id != unit.ID {
		return qerrors.NewBadUsagef(
			"spec.business_unit %q is business unit %s, but spec.business_unit_id is %s: "+
				"keep one of the two keys, or make both name the same unit",
			code, unit.ID, *id)
	}
	m.Spec.BusinessUnitID = &unit.ID
	return nil
}
