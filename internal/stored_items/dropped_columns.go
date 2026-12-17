package stored_items

import (
	"context"
	"fmt"
	"net/http"

	"github.com/qlustered/qctl/internal/api"
)

// DroppedColumn is one column a file dropped while it held data.
type DroppedColumn = api.DroppedColumnSchema

// DroppedColumnSource is one thing that dropped a column.
type DroppedColumnSource = api.DroppedColumnSourceReadSchema

// DroppedColumnList is one page of a file's dropped columns.
type DroppedColumnList = api.DroppedColumnListSchema

// ListDroppedColumns returns one page of the file's dropped columns
// (GET /stored-items/{id}/dropped-columns). A page or limit of zero is not
// sent. A non-2xx answer is an *APIError.
func (c *Client) ListDroppedColumns(accessToken string, storedItemID, page, limit int) (*DroppedColumnList, error) {
	apiClient, err := c.newAPIClient(accessToken)
	if err != nil {
		return nil, err
	}
	params := &api.ListStoredItemDroppedColumnsParams{Page: positiveOrNil(page), Limit: positiveOrNil(limit)}
	resp, err := apiClient.API.ListStoredItemDroppedColumnsWithResponse(context.Background(), c.organizationID, storedItemID, params)
	if err != nil {
		return nil, wrapAPIError(apiClient, err, "list dropped columns failed")
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, handleError(resp.StatusCode(), resp.Body, "list dropped columns failed")
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("unexpected empty response")
	}
	return resp.JSON200, nil
}
