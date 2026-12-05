// Package sender_notes reads the senders' notes awaiting the caller's review
// across the organization's files.
package sender_notes //nolint:revive // Matches the backend resource name.

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/client"
	"github.com/qlustered/qctl/internal/comments"
)

// List is the response of the sender-notes-awaiting-review route.
type List = api.SenderNotesAwaitingReviewSchema

// Note is one sender's note awaiting the caller, with its file, intake,
// table, period and walkthrough card.
type Note = api.SenderNoteAwaitingReviewSchema

// APIError carries the backend's error metadata.
type APIError = comments.APIError

// Client reads sender notes in one organization.
type Client struct {
	baseURL   string
	orgID     uuid.UUID
	verbosity int
}

// NewClient creates a sender-notes client.
func NewClient(baseURL, orgID string, verbosity int) *Client {
	id, _ := uuid.Parse(orgID)
	return &Client{baseURL: baseURL, orgID: id, verbosity: verbosity}
}

// AwaitingReview reads the senders' notes awaiting the caller, oldest first.
func (c *Client) AwaitingReview(token string) (*List, error) {
	apiClient, err := client.New(client.Config{
		BaseURL: c.baseURL, AccessToken: token,
		Timeout: client.ResolveTimeout(0), Verbosity: c.verbosity,
	})
	if err != nil {
		return nil, fmt.Errorf("create API client: %w", err)
	}
	const msg = "get sender notes awaiting review failed"
	resp, err := apiClient.API.GetSenderNotesAwaitingReviewWithResponse(context.Background(), c.orgID, &api.GetSenderNotesAwaitingReviewParams{})
	if err != nil {
		return nil, comments.WrapAPIError(apiClient, err, msg)
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, comments.HandleError(resp.StatusCode(), resp.Body, msg)
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("unexpected empty sender notes response")
	}
	return resp.JSON200, nil
}
