// Package rule_runs is the domain client for rule runs: the record of one
// execution of a table's rules, read through a table-scoped listing and an
// org-scoped read of one run.
package rule_runs //nolint:revive // Package name matches the resource domain, as every other domain client does.

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/apierror"
	"github.com/qlustered/qctl/internal/client"
)

// RefKind is the kind `-o name` prints for a rule run.
const RefKind = "rule-run"

// Type aliases for the generated schemas.
type (
	// Run is one rule run as the listing renders it.
	Run = api.RuleRunTinySchema
	// Detail is one rule run with the manifest it executed inlined.
	Detail = api.RuleRunFullSchema
	// List is one page of a table's rule runs.
	List = api.RuleRunsListSchema
)

// Client handles HTTP requests for rule-run operations.
type Client struct {
	baseURL        string
	organizationID openapi_types.UUID
	verbosity      int
	timeout        time.Duration
}

// NewClient creates a new rule-runs client.
func NewClient(baseURL, organizationID string, verbosity int) (*Client, error) {
	orgID, err := uuid.Parse(organizationID)
	if err != nil {
		return nil, fmt.Errorf("invalid organization ID: %w", err)
	}
	return &Client{
		baseURL:        baseURL,
		organizationID: orgID,
		verbosity:      verbosity,
	}, nil
}

func (c *Client) newAPIClient(accessToken string) (*client.Client, error) {
	return client.New(client.Config{
		BaseURL:     c.baseURL,
		AccessToken: accessToken,
		Timeout:     c.timeout,
		Verbosity:   c.verbosity,
	})
}

// ListFilter narrows List. A zero or nil field is not sent.
type ListFilter struct {
	RunKinds          []api.RuleRunKind
	IngestionJobID    int
	CompositeRunJobID int
	StartedAfter      *time.Time
	StartedBefore     *time.Time
	OrderBy           string
	// Reverse flips the route's default order, which is descending.
	Reverse bool
	Page    int
	Limit   int
}

// List returns one page of a table's rule runs.
func (c *Client) List(accessToken string, datasetID int, f ListFilter) (*List, error) {
	apiClient, err := c.newAPIClient(accessToken)
	if err != nil {
		return nil, fmt.Errorf("failed to create API client: %w", err)
	}

	params := &api.GetRuleRunsParams{
		IngestionJobID:    positiveOrNil(f.IngestionJobID),
		CompositeRunJobID: positiveOrNil(f.CompositeRunJobID),
		StartedAfter:      f.StartedAfter,
		StartedBefore:     f.StartedBefore,
		Page:              positiveOrNil(f.Page),
		Limit:             positiveOrNil(f.Limit),
	}
	if len(f.RunKinds) > 0 {
		kinds := append([]api.RuleRunKind(nil), f.RunKinds...)
		params.RunKind = &kinds
	}
	if f.OrderBy != "" {
		orderBy := api.RuleRunOrderBy(f.OrderBy)
		params.OrderBy = &orderBy
	}
	if f.Reverse {
		notReversed := false
		params.Reverse = &notReversed
	}

	resp, err := apiClient.API.GetRuleRunsWithResponse(context.Background(), c.organizationID, datasetID, params)
	if err != nil {
		return nil, apiClient.HandleError(err, "failed to list rule runs")
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, apierror.HandleHTTPErrorFromBytes(resp.StatusCode(), resp.Body, "failed to list rule runs")
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("unexpected empty response")
	}
	return resp.JSON200, nil
}

// Get reads one rule run by id.
func (c *Client) Get(accessToken string, ruleRunID int) (*Detail, error) {
	apiClient, err := c.newAPIClient(accessToken)
	if err != nil {
		return nil, fmt.Errorf("failed to create API client: %w", err)
	}

	resp, err := apiClient.API.GetRuleRunWithResponse(context.Background(), c.organizationID, ruleRunID, &api.GetRuleRunParams{})
	if err != nil {
		return nil, apiClient.HandleError(err, "failed to get rule run")
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, apierror.HandleHTTPErrorFromBytes(resp.StatusCode(), resp.Body, "failed to get rule run")
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("unexpected empty response")
	}
	return resp.JSON200, nil
}

func positiveOrNil(v int) *int {
	if v <= 0 {
		return nil
	}
	return &v
}
