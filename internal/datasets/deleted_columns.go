package datasets

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/qlustered/qctl/internal/api"
)

// DeletedColumnRecord is one deletion of a table's column: its reason and
// future-files policy, who decided it, and its application, end and restore.
type DeletedColumnRecord = api.DeletedColumnRecordSchema

// ListDeletedColumns returns the table's deleted-column records
// (GET /datasets/{id}/deleted-columns), never nil: the active ones, and the
// ended ones too when includeEnded. A non-2xx answer is an *APIError.
func (c *Client) ListDeletedColumns(accessToken string, datasetID int, includeEnded bool) ([]DeletedColumnRecord, error) {
	apiClient, err := c.newAPIClient(accessToken)
	if err != nil {
		return nil, err
	}
	params := &api.ListDatasetDeletedColumnsParams{}
	if includeEnded {
		params.IncludeEnded = &includeEnded
	}
	resp, err := apiClient.API.ListDatasetDeletedColumnsWithResponse(context.Background(), c.organizationID, datasetID, params)
	if err != nil {
		return nil, wrapAPIError(apiClient, err, "list deleted columns failed")
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, handleError(resp.StatusCode(), resp.Body, "list deleted columns failed")
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("unexpected empty response")
	}
	if *resp.JSON200 == nil {
		return []DeletedColumnRecord{}, nil
	}
	return *resp.JSON200, nil
}

// DeletedColumnPatch is a PATCH body for a deleted-column record: a nil field
// is left out of the body, so the server keeps its value.
type DeletedColumnPatch struct {
	Reason            *string                `json:"reason,omitempty"`
	FutureFilesPolicy *api.FutureFilesPolicy `json:"future_files_policy,omitempty"`
}

// PatchDeletedColumn sends patch to record recordID of the table
// (PATCH /datasets/{id}/deleted-columns/{record_id}) and returns the record
// the server answers with. A non-2xx answer is an *APIError.
func (c *Client) PatchDeletedColumn(accessToken string, datasetID, recordID int, patch DeletedColumnPatch) (*DeletedColumnRecord, error) {
	apiClient, err := c.newAPIClient(accessToken)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(patch)
	if err != nil {
		return nil, fmt.Errorf("failed to encode the deleted-column edit: %w", err)
	}
	resp, err := apiClient.API.PatchDatasetDeletedColumnWithBodyWithResponse(context.Background(), c.organizationID,
		datasetID, recordID, &api.PatchDatasetDeletedColumnParams{}, "application/json", bytes.NewReader(raw))
	if err != nil {
		return nil, wrapAPIError(apiClient, err, "edit deleted column failed")
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, handleError(resp.StatusCode(), resp.Body, "edit deleted column failed")
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("edit deleted column failed: unexpected empty response")
	}
	return resp.JSON200, nil
}
