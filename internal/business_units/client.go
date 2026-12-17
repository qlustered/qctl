// Package business_units is the domain client for an organization's business
// units: listing, creating and renaming them, and finding one by code or id.
package business_units //nolint:revive // Public package name matches the established resource domain.

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/apierror"
	"github.com/qlustered/qctl/internal/client"
	qerrors "github.com/qlustered/qctl/internal/errors"
)

// Type aliases for generated types.
type (
	Unit = api.BusinessUnitSchemaFull
	Page = api.BusinessUnitsListSchema
)

const (
	opCreate = "create_business_unit"
	opRename = "rename_business_unit"
	// lookupPageSize is the page size of the listing a lookup reads.
	lookupPageSize = 1000
)

// Client handles HTTP requests for business unit operations.
type Client struct {
	baseURL        string
	organizationID openapi_types.UUID
	verbosity      int
	// lookupLimit is the page size a lookup lists with; tests lower it to put
	// a unit on a later page.
	lookupLimit int
}

// NewClient creates a business units client for organizationID.
func NewClient(baseURL, organizationID string, verbosity int) *Client {
	orgUUID, _ := uuid.Parse(organizationID)
	return &Client{
		baseURL:        baseURL,
		organizationID: orgUUID,
		verbosity:      verbosity,
		lookupLimit:    lookupPageSize,
	}
}

func (c *Client) newAPIClient(token string) (*client.Client, error) {
	apiClient, err := client.New(client.Config{BaseURL: c.baseURL, AccessToken: token, Verbosity: c.verbosity})
	if err != nil {
		return nil, fmt.Errorf("failed to create API client: %w", err)
	}
	return apiClient, nil
}

// List returns one page of the organization's business units, ordered by
// code. A page or limit of 0 is not sent.
func (c *Client) List(token string, page, limit int) (*Page, error) {
	apiClient, err := c.newAPIClient(token)
	if err != nil {
		return nil, err
	}
	params := &api.GetBusinessUnitsParams{}
	if page > 0 {
		params.Page = &page
	}
	if limit > 0 {
		params.Limit = &limit
	}
	resp, err := apiClient.API.GetBusinessUnitsWithResponse(context.Background(), c.organizationID, params)
	if err != nil {
		return nil, wrapAPIError(apiClient, err, "failed to list business units", "")
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, handleError(resp.StatusCode(), resp.Body, "failed to list business units", "")
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("unexpected empty business unit list response")
	}
	return resp.JSON200, nil
}

// Create adds a business unit with code and name to the organization.
func (c *Client) Create(token, code, name string) (*Unit, error) {
	apiClient, err := c.newAPIClient(token)
	if err != nil {
		return nil, err
	}
	resp, err := apiClient.API.CreateBusinessUnitWithResponse(context.Background(), c.organizationID,
		&api.CreateBusinessUnitParams{}, api.CreateBusinessUnitJSONRequestBody{Code: code, Name: name})
	if err != nil {
		return nil, wrapAPIError(apiClient, err, "failed to create business unit", opCreate)
	}
	if resp.StatusCode() != http.StatusCreated {
		return nil, handleError(resp.StatusCode(), resp.Body, "failed to create business unit", opCreate)
	}
	if resp.JSON201 == nil {
		return nil, fmt.Errorf("unexpected empty create business unit response")
	}
	return resp.JSON201, nil
}

// Rename sets the name of business unit id.
func (c *Client) Rename(token string, id uuid.UUID, name string) (*Unit, error) {
	apiClient, err := c.newAPIClient(token)
	if err != nil {
		return nil, err
	}
	resp, err := apiClient.API.RenameBusinessUnitWithResponse(context.Background(), c.organizationID, id,
		&api.RenameBusinessUnitParams{}, api.RenameBusinessUnitJSONRequestBody{Name: name})
	if err != nil {
		return nil, wrapAPIError(apiClient, err, "failed to rename business unit", opRename)
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, handleError(resp.StatusCode(), resp.Body, "failed to rename business unit", opRename)
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("unexpected empty rename business unit response")
	}
	return resp.JSON200, nil
}

// ByCode returns the organization's business unit whose code is code, or nil
// when it has none. It reads the list page by page until the unit appears.
func (c *Client) ByCode(token, code string) (*Unit, error) {
	return c.find(token, func(u *Unit) bool { return u.Code == code })
}

// ByID returns the organization's business unit id, or nil when it has none.
// It reads the list page by page until the unit appears.
func (c *Client) ByID(token string, id uuid.UUID) (*Unit, error) {
	return c.find(token, func(u *Unit) bool { return u.ID == id })
}

// Resolve returns the business unit ref names: ref is an id when it is a
// UUID, else a code. A ref that names no unit of the organization is a
// not-found error.
func (c *Client) Resolve(token, ref string) (*Unit, error) {
	var unit *Unit
	var err error
	if id, ok := ParseID(ref); ok {
		unit, err = c.ByID(token, id)
	} else {
		unit, err = c.ByCode(token, ref)
	}
	if err != nil {
		return nil, err
	}
	if unit == nil {
		return nil, NotFound(ref)
	}
	return unit, nil
}

// All returns every business unit of the organization, ordered by code.
func (c *Client) All(token string) ([]Unit, error) {
	var units []Unit
	seen := map[uuid.UUID]bool{}
	_, err := c.find(token, func(u *Unit) bool {
		if !seen[u.ID] {
			seen[u.ID] = true
			units = append(units, *u)
		}
		return false
	})
	return units, err
}

// find returns the first listed unit match accepts, or nil after the last
// page. A page ends the listing when it is empty, when the rows read reach
// the server's total, or, with no total, when it is short of the limit.
func (c *Client) find(token string, match func(*Unit) bool) (*Unit, error) {
	read := 0
	for page := 1; ; page++ {
		resp, err := c.List(token, page, c.lookupLimit)
		if err != nil {
			return nil, err
		}
		for i := range resp.Results {
			if match(&resp.Results[i]) {
				return &resp.Results[i], nil
			}
		}
		read += len(resp.Results)
		switch {
		case len(resp.Results) == 0:
			return nil, nil
		case resp.TotalRows != nil && read >= *resp.TotalRows:
			return nil, nil
		case resp.TotalRows == nil && len(resp.Results) < c.lookupLimit:
			return nil, nil
		}
	}
}

// ParseID returns ref as a unit id when it is a UUID in its 36-character
// form.
func ParseID(ref string) (uuid.UUID, bool) {
	if len(ref) != 36 {
		return uuid.UUID{}, false
	}
	id, err := uuid.Parse(ref)
	return id, err == nil
}

// Match returns the unit of units that ref names, read as Resolve reads it,
// or nil.
func Match(units []Unit, ref string) *Unit {
	id, isID := ParseID(ref)
	for i := range units {
		if isID && units[i].ID == id || !isID && units[i].Code == ref {
			return &units[i]
		}
	}
	return nil
}

// NotFound is the not-found error (exit 3) for refs that name no business
// unit of the organization.
func NotFound(refs ...string) error {
	lines := make([]string, len(refs))
	for i, ref := range refs {
		lines[i] = fmt.Sprintf("no business unit has code %q", ref)
		if _, ok := ParseID(ref); ok {
			lines[i] = "no business unit has id " + ref
		}
	}
	return qerrors.NewNotFound(apierror.WithScopeNote(strings.Join(lines, "\n")))
}
