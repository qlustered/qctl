package dataset_rules //nolint:revive // Public package name matches the established resource domain.

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/apierror"
	"github.com/qlustered/qctl/internal/client"
	"github.com/qlustered/qctl/internal/pkg/jsonnum"
)

// ValidateDatasetRule queues the validation dry run of the rule's saved
// configuration and returns the rule as the server answers it.
func (c *Client) ValidateDatasetRule(token string, tableID int, ruleID string) (*DatasetRuleDetail, error) {
	id, err := uuid.Parse(ruleID)
	if err != nil {
		return nil, fmt.Errorf("invalid table rule ID: %w", err)
	}
	cl, err := client.New(client.Config{BaseURL: c.baseURL, AccessToken: token, Timeout: c.timeout, Verbosity: c.verbosity})
	if err != nil {
		return nil, err
	}
	resp, err := cl.API.ValidateDatasetRuleWithResponse(context.Background(), c.organizationID, tableID, id, &api.ValidateDatasetRuleParams{})
	if err != nil {
		return nil, cl.HandleError(err, "validation request failed")
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, apierror.HandleHTTPErrorFromBytes(resp.StatusCode(), resp.Body, "validation request failed")
	}
	var detail DatasetRuleDetail
	if err := jsonnum.Unmarshal(resp.Body, &detail); err != nil {
		return nil, fmt.Errorf("failed to decode table rule response: %w", err)
	}
	return &detail, nil
}
