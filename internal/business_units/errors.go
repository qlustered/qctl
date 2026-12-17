package business_units //nolint:revive // Public package name matches the established resource domain.

import (
	"errors"

	"github.com/qlustered/qctl/internal/apierror"
	"github.com/qlustered/qctl/internal/client"
	"github.com/qlustered/qctl/internal/comments"
)

// APIError carries the backend's error code and context.
type APIError = comments.APIError

// wrapAPIError is comments.WrapAPIError with operationID's permission note on
// a 403; an empty operationID adds none.
func wrapAPIError(apiClient *client.Client, err error, message, operationID string) error {
	err = comments.WrapAPIError(apiClient, err, message)
	var apiErr *APIError
	if operationID != "" && errors.As(err, &apiErr) {
		return apierror.WithPermissionNote(err, apiErr.StatusCode, operationID)
	}
	return err
}

// handleError is comments.HandleError with operationID's permission note on a
// 403; an empty operationID adds none.
func handleError(statusCode int, body []byte, message, operationID string) error {
	err := comments.HandleError(statusCode, body, message)
	if operationID == "" {
		return err
	}
	return apierror.WithPermissionNote(err, statusCode, operationID)
}
