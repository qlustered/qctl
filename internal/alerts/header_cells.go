package alerts

import (
	"fmt"
	"strings"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/output"
)

// HeaderCellFailureInfo is one header cell a header_cell_not_found alert's
// file could not be read for: its label and why.
type HeaderCellFailureInfo struct {
	Label  string `yaml:"label" json:"label"`
	Reason string `yaml:"reason" json:"reason"`
}

// headerCellReasons explains each header_cell_failures reason.
var headerCellReasons = map[api.HeaderCellFailureSchemaReason]string{
	api.HeaderCellFailureSchemaReasonNotFound: "not found: no cell above the data table holds the label",
	api.HeaderCellFailureSchemaReasonRepeated: "repeated: the label has a value in more than one place",
	api.HeaderCellFailureSchemaReasonNoValue:  "no value: no cell right of the label holds a value",
}

// headerCellFailuresOf copies body.header_cell_failures in order, nil when
// body is nil or carries none.
func headerCellFailuresOf(body *api.AlertBodySchema) []HeaderCellFailureInfo {
	if body == nil || body.HeaderCellFailures == nil || len(*body.HeaderCellFailures) == 0 {
		return nil
	}
	out := make([]HeaderCellFailureInfo, 0, len(*body.HeaderCellFailures))
	for _, f := range *body.HeaderCellFailures {
		out = append(out, HeaderCellFailureInfo{Label: f.Label, Reason: string(f.Reason)})
	}
	return out
}

// RenderHeaderCellsPlain renders a's body.header_cell_failures as the HEADER
// CELLS footer section, one line per label in the body's order, as plain
// lines. Returns "" when a is nil or its body carries none.
func RenderHeaderCellsPlain(a *AlertFull) string {
	if a == nil || a.Body == nil || a.Body.HeaderCellFailures == nil || len(*a.Body.HeaderCellFailures) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nHEADER CELLS\n")
	for _, f := range *a.Body.HeaderCellFailures {
		reason, ok := headerCellReasons[f.Reason]
		if !ok {
			reason = string(f.Reason)
		}
		fmt.Fprintf(&b, "  %q %s\n", f.Label, reason)
	}
	return b.String()
}

// RenderHeaderCells is RenderHeaderCellsPlain as a YAML comment block.
func RenderHeaderCells(a *AlertFull) string {
	return output.YAMLComment(RenderHeaderCellsPlain(a))
}

// headerCellLines is the NEXT ACTIONS route from a header_cell_not_found
// alert to its cloud source's header_cells, and "" for any other alert.
func headerCellLines(a *AlertFull) string {
	if a.IssueType != api.AlertTypeHeaderCellNotFound {
		return ""
	}
	source := "<cloud-source-id>"
	if a.DataSourceModelID != nil {
		source = fmt.Sprint(*a.DataSourceModelID)
	}
	return fmt.Sprintf("the labels are the cloud source's spec.header_cells: qctl get cloud-source %s -o yaml > cloud-source.yaml\n", source) +
		"  correct them there and run qctl apply -f cloud-source.yaml, or have the file corrected\n"
}
