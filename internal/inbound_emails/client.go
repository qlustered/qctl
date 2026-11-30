// Package inbound_emails is the domain client for the ops inbound-email
// routes: the platform-wide list, one email's detail and one attachment's
// bytes. It also holds the helpers the inbound-email commands share: reason
// descriptions, rendering of untrusted email text and the quarantine writer.
package inbound_emails //nolint:revive // Established package-path style in this repo (rule_reviews, comment_threads, email_intake).

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/client"
	"github.com/qlustered/qctl/internal/comments"
)

// Type aliases to the generated schemas.
type (
	Page       = api.InboundEmailListSchema
	Row        = api.InboundEmailRowSchema
	Detail     = api.InboundEmailDetailSchema
	Part       = api.InboundEmailPartSchema
	StoredItem = api.InboundEmailStoredItemSchema
	State      = api.InboundEmailState
	ListParams = api.ListOpsInboundEmailsParams
	APIError   = comments.APIError
)

// RefKind is the reference prefix of an inbound email: inbound-email/<id>.
const RefKind = "inbound-email"

// NotOpsNote explains a 404 from the inbound-email routes.
const NotOpsNote = "The inbound-email routes answer 404 unless your role in the current organization is ops."

// Attachment is one downloaded attachment.
type Attachment struct {
	Data []byte
	// FileName is the Content-Disposition file name; "" when the header
	// carries none.
	FileName string
	// ContentType is the response's Content-Type header.
	ContentType string
}

// Client handles HTTP requests for the ops inbound-email routes.
type Client struct {
	baseURL        string
	organizationID openapi_types.UUID
	verbosity      int
}

// NewClient creates an inbound-email client. organizationID is the
// organization the ops role is checked in.
func NewClient(baseURL, organizationID string, verbosity int) *Client {
	orgUUID, _ := uuid.Parse(organizationID)
	return &Client{baseURL: baseURL, organizationID: orgUUID, verbosity: verbosity}
}

func (c *Client) newAPIClient(accessToken string) (*client.Client, error) {
	apiClient, err := client.New(client.Config{
		BaseURL:     c.baseURL,
		AccessToken: accessToken,
		Verbosity:   c.verbosity,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create API client: %w", err)
	}
	return apiClient, nil
}

// List returns one page of inbound emails. A nil params sends no filters.
func (c *Client) List(accessToken string, params *ListParams) (*Page, error) {
	const msg = "list inbound emails failed"
	if params == nil {
		params = &ListParams{}
	}
	apiClient, err := c.newAPIClient(accessToken)
	if err != nil {
		return nil, err
	}
	resp, err := apiClient.API.ListOpsInboundEmailsWithResponse(context.Background(), c.organizationID, params)
	if err != nil {
		return nil, comments.WrapAPIError(apiClient, err, msg)
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, comments.HandleError(resp.StatusCode(), resp.Body, msg)
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("%s: unexpected empty response", msg)
	}
	return resp.JSON200, nil
}

// Get returns the detail of inbound email id.
func (c *Client) Get(accessToken string, id int) (*Detail, error) {
	msg := fmt.Sprintf("get inbound email %d failed", id)
	apiClient, err := c.newAPIClient(accessToken)
	if err != nil {
		return nil, err
	}
	resp, err := apiClient.API.GetOpsInboundEmailWithResponse(
		context.Background(), c.organizationID, id, &api.GetOpsInboundEmailParams{})
	if err != nil {
		return nil, comments.WrapAPIError(apiClient, err, msg)
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, comments.HandleError(resp.StatusCode(), resp.Body, msg)
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("%s: unexpected empty response", msg)
	}
	return resp.JSON200, nil
}

// DownloadAttachment returns the bytes of part index of inbound email id. A
// non-200 answer is an *APIError; StatusCode reads its status.
func (c *Client) DownloadAttachment(accessToken string, id, index int) (*Attachment, error) {
	msg := fmt.Sprintf("download attachment %d of inbound email %d failed", index, id)
	apiClient, err := c.newAPIClient(accessToken)
	if err != nil {
		return nil, err
	}
	resp, err := apiClient.API.DownloadOpsInboundEmailAttachmentWithResponse(
		context.Background(), c.organizationID, id, index, &api.DownloadOpsInboundEmailAttachmentParams{})
	if err != nil {
		return nil, comments.WrapAPIError(apiClient, err, msg)
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, comments.HandleError(resp.StatusCode(), resp.Body, msg)
	}
	attachment := &Attachment{Data: resp.Body}
	if resp.HTTPResponse != nil {
		attachment.FileName = dispositionFileName(resp.HTTPResponse.Header.Get("Content-Disposition"))
		attachment.ContentType = resp.HTTPResponse.Header.Get("Content-Type")
	}
	return attachment, nil
}

// dispositionFileName returns the file name of a Content-Disposition header
// value: the RFC 5987 filename* parameter when it decodes, else filename. It
// returns "" when the value does not parse or names no file.
func dispositionFileName(header string) string {
	if header == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(header)
	if err != nil {
		return ""
	}
	return params["filename"]
}

// StatusCode returns the HTTP status of the *APIError in err's chain, or 0
// when there is none.
func StatusCode(err error) int {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode
	}
	return 0
}
