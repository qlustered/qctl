package datasets

import (
	"encoding/json"
	"fmt"

	"github.com/qlustered/qctl/internal/pkg/jsonnum"
)

// WithThirdParty selects third-party data and table-name lookup routes on a copy of the client.
func (c *Client) WithThirdParty(enabled bool) *Client {
	selected := *c
	selected.thirdParty = enabled
	return &selected
}

// thirdPartyParams copies params into T, the third-party route's params type,
// by matching JSON field names.
func thirdPartyParams[T any](params any) (*T, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("encoding query parameters: %w", err)
	}
	var out T
	if err := jsonnum.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decoding query parameters: %w", err)
	}
	return &out, nil
}
