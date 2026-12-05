package rule_versions

import (
	"context"
	"fmt"
	"net/http"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/apierror"
	"github.com/qlustered/qctl/internal/client"
	qerrors "github.com/qlustered/qctl/internal/errors"
)

// RuleFileStatus compares the rules in fileText with the org catalog.
func (c *Client) RuleFileStatus(ctx context.Context, accessToken, fileText string) (*api.RuleRevisionStatusResponseSchema, error) {
	apiClient, err := client.New(client.Config{
		BaseURL:     c.baseURL,
		AccessToken: accessToken,
		Timeout:     c.timeout,
		Verbosity:   c.verbosity,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create API client: %w", err)
	}

	const failure = "rule status failed"
	req := api.RuleRevisionStatusJSONRequestBody{FileText: fileText}
	resp, err := apiClient.API.RuleRevisionStatusWithResponse(ctx, c.organizationID, &api.RuleRevisionStatusParams{}, req)
	if err != nil {
		return nil, apiClient.HandleError(err, failure)
	}

	code := resp.StatusCode()
	switch code {
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return nil, qerrors.NewAPIIncompatible(fmt.Sprintf(
			"this server does not support 'qctl submit rules --status' (POST rule-revisions/status answered %d %s)",
			code, http.StatusText(code)))
	case http.StatusOK:
		if resp.JSON200 == nil || resp.JSON200.Rules == nil {
			return nil, fmt.Errorf("%s: response is missing rules", failure)
		}
		return resp.JSON200, nil
	default:
		return nil, apierror.HandleHTTPErrorWithHeader(code, resp.Body, resp.HTTPResponse.Header, failure)
	}
}
