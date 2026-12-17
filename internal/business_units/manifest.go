package business_units //nolint:revive // Public package name matches the established resource domain.

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	qerrors "github.com/qlustered/qctl/internal/errors"
	pkgmanifest "github.com/qlustered/qctl/internal/pkg/manifest"
)

// Kind is the manifest kind of a business unit.
const Kind = "BusinessUnit"

// Longest code and name the server takes, in characters.
const (
	maxCodeLength = 64
	maxNameLength = 255
)

// Manifest is the writable business unit document.
type Manifest struct {
	APIVersion string   `yaml:"apiVersion" json:"apiVersion"`
	Kind       string   `yaml:"kind" json:"kind"`
	Metadata   Metadata `yaml:"metadata" json:"metadata"`
	Spec       Spec     `yaml:"spec" json:"spec"`
	Status     *Status  `yaml:"status,omitempty" json:"status,omitempty"`
}

// Metadata identifies a business unit by its code.
type Metadata struct {
	Code string `yaml:"code" json:"code"`
}

// Spec is a business unit's writable state.
type Spec struct {
	Name string `yaml:"name" json:"name"`
}

// Status is a business unit's read-only state; apply ignores it.
type Status struct {
	ID             uuid.UUID `yaml:"id" json:"id"`
	OrganizationID uuid.UUID `yaml:"organization_id" json:"organization_id"`
	CreatedAt      time.Time `yaml:"created_at" json:"created_at"`
	UpdatedAt      time.Time `yaml:"updated_at" json:"updated_at"`
}

// ParseManifest validates a BusinessUnit document and trims surrounding
// whitespace from its code and name.
func ParseManifest(data []byte) (*Manifest, error) {
	var m Manifest
	if err := pkgmanifest.StrictUnmarshal(data, &m); err != nil {
		return nil, qerrors.Wrap(qerrors.ExitBadUsage, err, "invalid BusinessUnit manifest")
	}
	if m.APIVersion != pkgmanifest.APIVersionV1 || m.Kind != Kind {
		return nil, qerrors.NewBadUsage("BusinessUnit requires apiVersion: qluster.ai/v1 and kind: BusinessUnit")
	}
	var err error
	if m.Metadata.Code, err = CheckCode("metadata.code", m.Metadata.Code); err != nil {
		return nil, err
	}
	if m.Spec.Name, err = CheckName("spec.name", m.Spec.Name); err != nil {
		return nil, err
	}
	return &m, nil
}

// CheckCode returns code without surrounding whitespace, or a bad-usage error
// naming field when that is empty or longer than the server takes.
func CheckCode(field, code string) (string, error) {
	return checkText(field, code, maxCodeLength)
}

// CheckName returns name without surrounding whitespace, or a bad-usage error
// naming field when that is empty or longer than the server takes.
func CheckName(field, name string) (string, error) {
	return checkText(field, name, maxNameLength)
}

func checkText(field, value string, maxLength int) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || utf8.RuneCountInString(value) > maxLength {
		return "", qerrors.NewBadUsagef("%s must be 1-%d characters after surrounding whitespace is removed", field, maxLength)
	}
	return value, nil
}

// FromAPI converts a business unit to an applyable manifest.
func FromAPI(unit *Unit) *Manifest {
	return &Manifest{
		APIVersion: pkgmanifest.APIVersionV1,
		Kind:       Kind,
		Metadata:   Metadata{Code: unit.Code},
		Spec:       Spec{Name: unit.Name},
		Status: &Status{
			ID:             unit.ID,
			OrganizationID: unit.OrganizationID,
			CreatedAt:      unit.CreatedAt,
			UpdatedAt:      unit.UpdatedAt,
		},
	}
}

// Change describes one business unit field change.
type Change struct {
	Field string
	Old   any
	New   any
}

// Plan is what apply sends for a manifest and diff displays.
type Plan struct {
	// Current is the unit with the manifest's code; nil for a create.
	Current *Unit
	Code    string
	Name    string
	Changes []Change
}

// Create reports whether the plan creates the unit.
func (p *Plan) Create() bool { return p.Current == nil }

// Prepare compares m with the organization's unit of the same code.
func (c *Client) Prepare(token string, m *Manifest) (*Plan, error) {
	current, err := c.ByCode(token, m.Metadata.Code)
	if err != nil {
		return nil, err
	}
	p := &Plan{Current: current, Code: m.Metadata.Code, Name: m.Spec.Name}
	switch {
	case current == nil:
		p.Changes = []Change{{"code", nil, p.Code}, {"name", nil, p.Name}}
	case current.Name != p.Name:
		p.Changes = []Change{{"name", current.Name, p.Name}}
	}
	return p, nil
}

// RequestJSON encodes the body apply sends: the code and name of a create, or
// the name of a rename.
func (p *Plan) RequestJSON() ([]byte, error) {
	if p.Create() {
		return json.Marshal(map[string]string{"code": p.Code, "name": p.Name})
	}
	return json.Marshal(map[string]string{"name": p.Name})
}

// Apply creates or renames the unit p plans.
func (c *Client) Apply(token string, p *Plan) (*Unit, error) {
	if p.Create() {
		return c.Create(token, p.Code, p.Name)
	}
	return c.Rename(token, p.Current.ID, p.Name)
}
