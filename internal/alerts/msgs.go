package alerts

import (
	"context"
	"fmt"
	"net/http"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/apierror"
	"github.com/qlustered/qctl/internal/client"
)

// msgsListMaxIDs chunks a MsgsList request.
//
// get_alerts_msgs_list_core (atlas capi/capi/views/alert_view_core.py)
// authorizes the requested ids with a select capped at `.limit(1000)`, so an
// id past that limit comes back missing rather than as an error —
// indistinguishable from an id this table has no issue for.
const msgsListMaxIDs = 1000

// MsgsList hydrates issue ids into their display messages and the user flags
// on each (user_submitted_issues), keyed by id.
//
// This is the batch join the web grid makes for a page of data
// (cosmosview useAlertMessagesProvider): one request per page rather than one
// `describe alert` per id. It needs `alert:list`, which `get data` does not.
//
// severity narrows the answer to issues of that severity; nil answers for
// both.
//
// An id the server does not answer for is absent from the map, not an error:
// the handler selects on id, settings model, severity when one is sent and,
// for an external user, associated data sources, so an id this table has no
// such issue for simply is not in the response. Callers report the gap; they
// must not read it as an empty message.
//
// It never reads `resolved`: an issue whose token is still on a row answers
// with its message whether or not somebody has resolved it.
func (c *Client) MsgsList(accessToken string, datasetID int, ids []int, severity *api.IssueSeverity) (map[int]api.AlertsMsgsListResponseSchema, error) {
	msgs := map[int]api.AlertsMsgsListResponseSchema{}
	if len(ids) == 0 {
		return msgs, nil
	}
	apiClient, err := client.New(client.Config{
		BaseURL:     c.baseURL,
		AccessToken: accessToken,
		Timeout:     c.timeout,
		Verbosity:   c.verbosity,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create API client: %w", err)
	}

	for start := 0; start < len(ids); start += msgsListMaxIDs {
		end := start + msgsListMaxIDs
		if end > len(ids) {
			end = len(ids)
		}
		resp, err := apiClient.API.GetAlertsMsgsListWithResponse(
			context.Background(), c.organizationID, datasetID,
			&api.GetAlertsMsgsListParams{Severity: severity},
			api.AlertsMsgsListRequestSchema{Ids: ids[start:end]})
		if err != nil {
			return nil, apiClient.HandleError(err, "failed to get alert messages")
		}
		if resp.StatusCode() != http.StatusOK {
			return nil, apierror.HandleHTTPErrorFromBytes(resp.StatusCode(), resp.Body, "failed to get alert messages")
		}
		if resp.JSON200 == nil {
			return nil, fmt.Errorf("unexpected empty response")
		}
		for _, item := range *resp.JSON200 {
			msgs[item.ID] = item
		}
	}
	return msgs, nil
}
