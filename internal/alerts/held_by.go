package alerts

import (
	"fmt"
	"strings"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/output"
)

// Holders are the change proposals holding an issue: Whole holds all of it,
// and each of Rows holds some of its rows.
type Holders struct {
	Whole *api.ChangeProposalSummarySchema
	Rows  []api.RowChangeProposalSummarySchema
}

// HoldersOf returns the holders an issue's change_proposal and
// row_change_proposals name.
func HoldersOf(whole *api.ChangeProposalSummarySchema, rows *[]api.RowChangeProposalSummarySchema) Holders {
	h := Holders{Whole: whole}
	if rows != nil {
		h.Rows = *rows
	}
	return h
}

// AlertHolders returns the holders of a.
func AlertHolders(a *AlertFull) Holders {
	return HoldersOf(a.ChangeProposal, a.RowChangeProposals)
}

// None reports whether h names no holder.
func (h Holders) None() bool {
	return h.Whole == nil && len(h.Rows) == 0
}

// ResolveObsoletes reports whether resolving an issue held by cp directly
// turns cp obsolete: cp is non-nil and neither executing nor terminal.
func ResolveObsoletes(cp *api.ChangeProposalSummarySchema) bool {
	return cp != nil && stateResolveObsoletes(cp.State)
}

// stateResolveObsoletes reports whether resolving an issue held by a proposal
// in state turns that proposal obsolete.
func stateResolveObsoletes(state api.ChangeProposalState) bool {
	switch state {
	case api.ChangeProposalStatePendingReview, api.ChangeProposalStateChangesRequested,
		api.ChangeProposalStateDraft:
		return true
	default:
		return false
	}
}

// RowCount renders n as "1 row" or "<n> rows".
func RowCount(n int) string {
	if n == 1 {
		return "1 row"
	}
	return fmt.Sprintf("%d rows", n)
}

// RenderHeldByPlain renders the HELD BY CHANGE PROPOSAL footer section for an
// issue of kind noun, as plain lines: the whole holder, then each row holder
// with the count of rows it holds, then a describe line per holder. Returns
// "" when h names no holder.
func RenderHeldByPlain(h Holders, noun string) string {
	if h.None() {
		return ""
	}
	obsoletes := fmt.Sprintf(" — resolving this %s directly turns the proposal obsolete", noun)
	var lines, next strings.Builder
	if cp := h.Whole; cp != nil {
		fmt.Fprintf(&lines, "  %s (%s)", cp.ID, cp.State)
		if ResolveObsoletes(cp) {
			lines.WriteString(obsoletes)
		}
		lines.WriteString("\n")
		fmt.Fprintf(&next, "Next: qctl describe change-proposal %s\n", cp.ID)
	}
	for _, cp := range h.Rows {
		fmt.Fprintf(&lines, "  %s (%s) holds %s", cp.ID, cp.State, RowCount(cp.HeldRowCount))
		if stateResolveObsoletes(cp.State) {
			lines.WriteString(obsoletes)
		}
		lines.WriteString("\n")
		fmt.Fprintf(&next, "Next: qctl describe change-proposal %s\n", cp.ID)
	}
	return "\nHELD BY CHANGE PROPOSAL\n" + lines.String() + next.String()
}

// RenderHeldBy is RenderHeldByPlain as a YAML comment block.
func RenderHeldBy(h Holders, noun string) string {
	return output.YAMLComment(RenderHeldByPlain(h, noun))
}

// HeldByResolveWarning is the stderr warning a direct resolve of issue
// <noun>/<id> prints, one line per holder of h that the resolve would turn
// obsolete, or "" when none would.
func HeldByResolveWarning(h Holders, noun string, id int) string {
	var b strings.Builder
	if cp := h.Whole; ResolveObsoletes(cp) {
		fmt.Fprintf(&b, "warning: %s %d is held by change proposal %s (%s); resolving it directly turns that proposal obsolete\n",
			noun, id, cp.ID, cp.State)
	}
	for _, cp := range h.Rows {
		if stateResolveObsoletes(cp.State) {
			fmt.Fprintf(&b, "warning: change proposal %s (%s) holds %s of %s %d; resolving the %s directly turns that proposal obsolete\n",
				cp.ID, cp.State, RowCount(cp.HeldRowCount), noun, id, noun)
		}
	}
	return b.String()
}
