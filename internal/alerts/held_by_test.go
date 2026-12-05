package alerts

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/api"
)

var heldByID = uuid.MustParse("6f1c2d3e-4b5a-4c6d-8e7f-90a1b2c3d4e5")

func TestResolveObsoletesFollowsTheProposalState(t *testing.T) {
	for state, want := range map[api.ChangeProposalState]bool{
		api.ChangeProposalStatePendingReview:    true,
		api.ChangeProposalStateChangesRequested: true,
		api.ChangeProposalStateExecuting:        false,
		api.ChangeProposalStateExecuted:         false,
		api.ChangeProposalStateObsolete:         false,
	} {
		cp := &api.ChangeProposalSummarySchema{ID: heldByID, State: state}
		if got := ResolveObsoletes(cp); got != want {
			t.Errorf("ResolveObsoletes(%s) = %t, want %t", state, got, want)
		}
	}
	if ResolveObsoletes(nil) {
		t.Error("ResolveObsoletes(nil) = true, want false")
	}
}

func TestRenderHeldByPlain(t *testing.T) {
	if got := RenderHeldByPlain(Holders{}, "alert"); got != "" {
		t.Errorf("RenderHeldByPlain(nil) = %q, want empty", got)
	}

	pending := RenderHeldByPlain(Holders{Whole: &api.ChangeProposalSummarySchema{ID: heldByID, State: api.ChangeProposalStatePendingReview}}, "alert")
	want := "\nHELD BY CHANGE PROPOSAL\n" +
		"  " + heldByID.String() + " (pending_review) — resolving this alert directly turns the proposal obsolete\n" +
		"Next: qctl describe change-proposal " + heldByID.String() + "\n"
	if pending != want {
		t.Errorf("RenderHeldByPlain(pending_review) =\n%q\nwant\n%q", pending, want)
	}

	executing := RenderHeldByPlain(Holders{Whole: &api.ChangeProposalSummarySchema{ID: heldByID, State: api.ChangeProposalStateExecuting}}, "alert")
	if strings.Contains(executing, "obsolete") || !strings.Contains(executing, "(executing)") {
		t.Errorf("an executing holder is named without the obsolete note:\n%s", executing)
	}
}

func TestHeldByResolveWarning(t *testing.T) {
	cp := &api.ChangeProposalSummarySchema{ID: heldByID, State: api.ChangeProposalStateChangesRequested}
	want := "warning: alert 9 is held by change proposal " + heldByID.String() +
		" (changes_requested); resolving it directly turns that proposal obsolete\n"
	if got := HeldByResolveWarning(Holders{Whole: cp}, "alert", 9); got != want {
		t.Errorf("HeldByResolveWarning = %q, want %q", got, want)
	}
	cp.State = api.ChangeProposalStateExecuting
	if got := HeldByResolveWarning(Holders{Whole: cp}, "alert", 9); got != "" {
		t.Errorf("HeldByResolveWarning(executing) = %q, want empty", got)
	}
}

var rowHolderID = uuid.MustParse("0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d")

// rowHeld is an issue held by rows alone: heldByID holds 3 rows pending
// review, rowHolderID 1 row while executing.
func rowHeld() Holders {
	return HoldersOf(nil, &[]api.RowChangeProposalSummarySchema{
		{ID: heldByID, State: api.ChangeProposalStatePendingReview, HeldRowCount: 3},
		{ID: rowHolderID, State: api.ChangeProposalStateExecuting, HeldRowCount: 1},
	})
}

func TestRenderHeldByPlainNamesRowHolders(t *testing.T) {
	want := "\nHELD BY CHANGE PROPOSAL\n" +
		"  " + heldByID.String() + " (pending_review) holds 3 rows — resolving this alert directly turns the proposal obsolete\n" +
		"  " + rowHolderID.String() + " (executing) holds 1 row\n" +
		"Next: qctl describe change-proposal " + heldByID.String() + "\n" +
		"Next: qctl describe change-proposal " + rowHolderID.String() + "\n"
	if got := RenderHeldByPlain(rowHeld(), "alert"); got != want {
		t.Errorf("RenderHeldByPlain(row holders) =\n%q\nwant\n%q", got, want)
	}
}

func TestHeldByResolveWarningNamesObsoletedRowHolders(t *testing.T) {
	want := "warning: change proposal " + heldByID.String() +
		" (pending_review) holds 3 rows of alert 9; resolving the alert directly turns that proposal obsolete\n"
	if got := HeldByResolveWarning(rowHeld(), "alert", 9); got != want {
		t.Errorf("HeldByResolveWarning(row holders) = %q, want %q", got, want)
	}
}

func TestProposeNoteNamesEachHolder(t *testing.T) {
	if got := ProposeNote(Holders{}, "alert"); strings.Contains(got, "CHANGE_PROPOSAL_ACTIVE") {
		t.Errorf("an unheld issue's note names no refusal:\n%s", got)
	}
	whole := ProposeNote(Holders{Whole: &api.ChangeProposalSummarySchema{ID: heldByID, State: api.ChangeProposalStatePendingReview}}, "alert")
	if !strings.Contains(whole, "refused while change proposal "+heldByID.String()+" holds this alert (409 CHANGE_PROPOSAL_ACTIVE)") {
		t.Errorf("the whole holder is named:\n%s", whole)
	}
	rows := ProposeNote(rowHeld(), "alert")
	for _, want := range []string{
		"change proposal " + heldByID.String() + " holds 3 rows of this alert: proposing the whole alert, or one of\n" +
			"    those rows, is refused (409 CHANGE_PROPOSAL_ACTIVE)\n",
		"change proposal " + rowHolderID.String() + " holds 1 row of this alert",
	} {
		if !strings.Contains(rows, want) {
			t.Errorf("ProposeNote(row holders) lacks %q:\n%s", want, rows)
		}
	}
}
