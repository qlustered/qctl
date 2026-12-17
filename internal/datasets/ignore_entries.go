package datasets

import (
	"context"
	"fmt"
	"net/http"

	"github.com/qlustered/qctl/internal/api"
)

// IgnoreEntry is one entry of an ignore list of a table or of one of its
// intakes.
type IgnoreEntry = api.TableIgnoreEntrySchema

// ListIgnoreEntries returns the table's ignore entries
// (GET /datasets/{id}/ignore-entries), never nil. A non-2xx answer is an
// *APIError.
func (c *Client) ListIgnoreEntries(accessToken string, datasetID int) ([]IgnoreEntry, error) {
	apiClient, err := c.newAPIClient(accessToken)
	if err != nil {
		return nil, err
	}
	resp, err := apiClient.API.ListDatasetIgnoreEntriesWithResponse(context.Background(), c.organizationID, datasetID, &api.ListDatasetIgnoreEntriesParams{})
	if err != nil {
		return nil, wrapAPIError(apiClient, err, "list ignore entries failed")
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, handleError(resp.StatusCode(), resp.Body, "list ignore entries failed")
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("unexpected empty response")
	}
	if *resp.JSON200 == nil {
		return []IgnoreEntry{}, nil
	}
	return *resp.JSON200, nil
}
