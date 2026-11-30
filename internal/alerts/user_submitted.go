package alerts

import (
	"context"
	"fmt"
	"net/http"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/client"
)

// SubmitUserIssues raises an ad-hoc, human-authored issue of body.Severity on
// named cells of named QUARANTINED rows, sending blocker when body.Severity is
// nil. A blocker holds each flagged row in quarantine until the flag is
// retracted or the flagged value changes; a warning does not hold the row.
//
// The 200 is a PER-ROW partial success: every row comes back with its own
// status, and a row that failed is reported in the body rather than by the
// status code. Callers render it with user_submitted.ReportSubmit.
func (c *Client) SubmitUserIssues(accessToken string, datasetID int,
	body api.UserSubmittedIssueCreateSchema,
) (*api.UserSubmittedIssueCreateResponseSchema, error) {
	if body.Severity == nil {
		blocker := api.IssueSeverityBlocker
		body.Severity = &blocker
	}
	apiClient, err := c.newUserIssueClient(accessToken)
	if err != nil {
		return nil, err
	}
	resp, err := apiClient.API.SubmitUserSubmittedAlertsWithResponse(
		context.Background(), c.organizationID, datasetID,
		&api.SubmitUserSubmittedAlertsParams{}, body)
	if err != nil {
		return nil, wrapAPIError(apiClient, err, "submit alert failed")
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, handleError(resp.StatusCode(), resp.Body, "submit alert failed")
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("unexpected empty response")
	}
	return resp.JSON200, nil
}

// RetractUserIssues withdraws the user-submitted issue, a fetched issue of
// either severity, from body.RowIds on issue's table. It sends issue's ID as
// issue_item_id and, when issue has a severity, that severity, overriding
// body's.
//
// Retract is NOT resolve: it means "I flagged the wrong cell", not "this is
// fixed". It is keyed by (severity, issue_item_id, row_ids) rather than by the
// per-row record UUID.
func (c *Client) RetractUserIssues(accessToken string, issue *AlertFull,
	body api.UserSubmittedIssueRetractSchema,
) (*api.UserSubmittedIssueRetractResponseSchema, error) {
	if issue == nil {
		return nil, fmt.Errorf("no issue to retract")
	}
	body.IssueItemID = issue.ID
	if issue.Severity != "" {
		severity := issue.Severity
		body.Severity = &severity
	}
	apiClient, err := c.newUserIssueClient(accessToken)
	if err != nil {
		return nil, err
	}
	resp, err := apiClient.API.RetractUserSubmittedAlertsWithResponse(
		context.Background(), c.organizationID, issue.DatasetID,
		&api.RetractUserSubmittedAlertsParams{}, body)
	if err != nil {
		return nil, wrapAPIError(apiClient, err, "retract alert failed")
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, handleError(resp.StatusCode(), resp.Body, "retract alert failed")
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("unexpected empty response")
	}
	return resp.JSON200, nil
}

// newUserIssueClient is the standard construction the other methods on this
// client inline; it is a helper here only because the two verbs above would
// otherwise spell it twice.
func (c *Client) newUserIssueClient(accessToken string) (*client.Client, error) {
	apiClient, err := client.New(client.Config{
		BaseURL:     c.baseURL,
		AccessToken: accessToken,
		Timeout:     c.timeout,
		Verbosity:   c.verbosity,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create API client: %w", err)
	}
	return apiClient, nil
}
