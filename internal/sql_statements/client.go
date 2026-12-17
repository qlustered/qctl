// Package sql_statements is the domain client for an organization's SQL
// statement log.
package sql_statements //nolint:revive // Established package-path style in this repo (rule_reviews, inbound_emails).

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/client"
	"github.com/qlustered/qctl/internal/comments"
)

// Type aliases to the generated schemas.
type (
	Log        = api.SQLStatementLog
	Entry      = api.SQLStatementLogEntry
	Outcome    = api.StatementOutcome
	TokenScope = api.TokenScope
	ListParams = api.ReadSQLStatementsViewParams
	APIError   = comments.APIError
)

// Bounds the statement log route enforces on its query parameters.
const (
	// MaxLimit is the largest page the route serves.
	MaxLimit = 200
	// MaxAnswerIDLength is the most characters an answer_id may hold.
	MaxAnswerIDLength = 200
	// MaxDatabaseNameLength is the most characters a database_name may hold.
	MaxDatabaseNameLength = 63
)

// textFields are the log entry keys that hold SQL statement or Postgres error
// text.
var textFields = []string{"statement", "error"}

// Client handles HTTP requests for the statement log route.
type Client struct {
	baseURL        string
	organizationID openapi_types.UUID
	verbosity      int
}

// NewClient creates a statement log client for organizationID.
func NewClient(baseURL, organizationID string, verbosity int) *Client {
	orgUUID, _ := uuid.Parse(organizationID)
	return &Client{baseURL: baseURL, organizationID: orgUUID, verbosity: verbosity}
}

func (c *Client) newAPIClient(accessToken string) (*client.Client, error) {
	apiClient, err := client.New(client.Config{
		BaseURL:       c.baseURL,
		AccessToken:   accessToken,
		Verbosity:     c.verbosity,
		LogOmitFields: textFields,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create API client: %w", err)
	}
	return apiClient, nil
}

// List returns one page of the statement log in the server's order. A nil
// params sends no filters.
func (c *Client) List(ctx context.Context, accessToken string, params *ListParams) (*Log, error) {
	const msg = "list SQL statements failed"
	if params == nil {
		params = &ListParams{}
	}
	apiClient, err := c.newAPIClient(accessToken)
	if err != nil {
		return nil, err
	}
	resp, err := apiClient.API.ReadSQLStatementsViewWithResponse(ctx, c.organizationID, params)
	if err != nil {
		return nil, comments.WrapAPIError(apiClient, err, msg)
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, comments.HandleError(resp.StatusCode(), resp.Body, msg)
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("%s: unexpected empty response", msg)
	}
	return resp.JSON200, nil
}
