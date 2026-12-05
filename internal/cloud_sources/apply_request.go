package cloud_sources

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"github.com/qlustered/qctl/internal/terminal"
)

// hiddenSecret replaces a credential's value in WriteRequest's body.
const hiddenSecret = "(secret, not shown)"

// WriteRequest writes the request ApplyPrepared sends for the plan: its method
// and path, then its JSON body indented, every non-null credential or
// simple_url value replaced by "(secret, not shown)". An update with no
// changes writes nothing.
func (p *ApplyPlan) WriteRequest(out io.Writer) error {
	if !p.IsCreate() && len(p.changes) == 0 {
		return nil
	}
	line := "POST /data-sources"
	if !p.IsCreate() {
		line = fmt.Sprintf("PATCH /data-sources/%d", derefInt(p.existing.ID))
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(p.body, &members); err != nil {
		return fmt.Errorf("failed to decode the cloud source request: %w", err)
	}
	for key, value := range members {
		if isCopyCredential(key) && !isNull(value) {
			members[key] = json.RawMessage(`"` + hiddenSecret + `"`)
		}
	}
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(members); err != nil {
		return err
	}
	_, err := io.WriteString(out, terminal.Sanitize(line+"\n"+body.String()))
	return err
}
