package stored_items

import (
	"context"
	"fmt"
	"net/http"

	"github.com/qlustered/qctl/internal/api"
)

// SkippedTotalLine is one file line skipped because it matched total words.
type SkippedTotalLine = api.SkippedTotalLineSchema

// ListSkippedTotalLines returns one page of a file's skipped total lines.
func (c *Client) ListSkippedTotalLines(ctx context.Context, accessToken string, storedItemID, page, limit int) (*api.SkippedTotalLineListSchema, error) {
	const message = "list skipped total lines failed"
	apiClient, err := c.newAPIClient(accessToken)
	if err != nil {
		return nil, err
	}
	params := &api.ListStoredItemSkippedTotalLinesParams{Page: positiveOrNil(page), Limit: positiveOrNil(limit)}
	resp, err := apiClient.API.ListStoredItemSkippedTotalLinesWithResponse(ctx, c.organizationID, storedItemID, params)
	if err != nil {
		return nil, wrapAPIError(apiClient, err, message)
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, handleError(resp.StatusCode(), resp.Body, message)
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("list skipped total lines: unexpected empty response")
	}
	return resp.JSON200, nil
}
