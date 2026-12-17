package stored_items

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/qlustered/qctl/internal/api"
)

// FileChanges is what a file of a keyed-mirror intake changes in the live
// rows of its period, by key.
type FileChanges = api.FileChanges

// FileChangeRow is one key a file adds, removes or changes.
type FileChangeRow = api.FileChangeRow

// FileChangeCell is one cell a file changes in a row of its key.
type FileChangeCell = api.FileChangeCell

// FileChangeFindings is the issues a load resolved, kept and added.
type FileChangeFindings = api.FileChangeFindings

// FileChangesKindPreview and FileChangesKindLoad are the kinds of a
// FileChanges document.
const (
	FileChangesKindPreview = "preview"
	FileChangesKindLoad    = "load"
)

// GetFileChanges reads what the file changes with
// GET /stored-items/{id}/changes and returns it decoded and as the body sent.
// A non-2xx answer is an *APIError.
func (c *Client) GetFileChanges(accessToken string, storedItemID int) (*FileChanges, json.RawMessage, error) {
	apiClient, err := c.newAPIClient(accessToken)
	if err != nil {
		return nil, nil, err
	}
	resp, err := apiClient.API.GetStoredItemChangesWithResponse(
		context.Background(), c.organizationID, storedItemID, &api.GetStoredItemChangesParams{})
	if err != nil {
		return nil, nil, wrapAPIError(apiClient, err, "get file changes failed")
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, nil, handleError(resp.StatusCode(), resp.Body, "get file changes failed")
	}
	if resp.JSON200 == nil {
		return nil, nil, fmt.Errorf("unexpected empty response")
	}
	return resp.JSON200, json.RawMessage(resp.Body), nil
}
