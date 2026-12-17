package alerts

import (
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/api"
)

// droppedColumnAlert is an open dropped_column_data alert offering actions.
func droppedColumnAlert(actions ...api.AlertAction) *AlertFull {
	a := alertOffering(actions...)
	a.IssueType = api.AlertTypeDroppedColumnData
	a.DataSourceModelID = nil
	return a
}

// The footer offers exactly the actions the alert's own list names, each with
// its catalog entry.
func TestNextActionsOffersTheDroppedColumnActionsTheAlertLists(t *testing.T) {
	both := droppedColumnAlert(api.AlertActionStopIgnoringColumn, api.AlertActionKeepIgnoringColumn)
	out := RenderNextActionsPlain(both, noTerminal)
	for _, want := range []string{
		"  qctl alert resolve 1 --action stop_ignoring_column\n",
		"  qctl alert resolve 1 --action keep_ignoring_column\n",
		"Removes the ignore entry that drops the columns",
		"Records who chose to keep ignoring the entry",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("footer lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "--dry-run") || strings.Contains(out, "--yes") {
		t.Errorf("both actions take no input and do not prompt:\n%s", out)
	}

	// atlas filter_stop_ignoring_column withholds stop_ignoring_column when no
	// ignore list holds the entry, e.g. for a column deleted from the table.
	keepOnly := droppedColumnAlert(api.AlertActionKeepIgnoringColumn)
	out = RenderNextActionsPlain(keepOnly, noTerminal)
	if strings.Contains(out, "stop_ignoring_column") {
		t.Errorf("footer offers an action the alert does not list:\n%s", out)
	}
	if !strings.Contains(out, "--action keep_ignoring_column") {
		t.Errorf("footer lacks the listed action:\n%s", out)
	}
	if err := ValidateAction(keepOnly, string(api.AlertActionStopIgnoringColumn)); err == nil ||
		!strings.Contains(err.Error(), "allowed actions are: keep_ignoring_column") {
		t.Errorf("ValidateAction = %v, want a refusal naming keep_ignoring_column", err)
	}
}

// Under a change review policy the footer follows action_modes: atlas makes
// keep_ignoring_column proposable and stop_ignoring_column direct_only.
func TestNextActionsFollowsTheDroppedColumnActionModes(t *testing.T) {
	a := droppedColumnAlert(api.AlertActionStopIgnoringColumn, api.AlertActionKeepIgnoringColumn)
	a.ActionModes = &map[string]api.ActionMode{
		"stop_ignoring_column": api.ActionModeNone,
		"keep_ignoring_column": api.ActionModePropose,
	}
	out := RenderNextActionsPlain(a, noTerminal)
	for _, want := range []string{
		"  stop_ignoring_column: not open to you\n",
		"  qctl alert propose 1 --action keep_ignoring_column\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("footer lacks %q:\n%s", want, out)
		}
	}
}

// atlas AlertEnricher keeps the actions allowed on a resolved alert in a
// resolved dropped_column_data alert's list, so its footer still offers them.
func TestNextActionsOfAResolvedDroppedColumnAlert(t *testing.T) {
	yes := true
	offering := droppedColumnAlert(api.AlertActionStopIgnoringColumn)
	offering.Resolved = &yes
	out := RenderNextActionsPlain(offering, noTerminal)
	if !strings.Contains(out, "this alert is resolved; these actions are still offered on it\n") ||
		!strings.Contains(out, "  qctl alert resolve 1 --action stop_ignoring_column\n") {
		t.Errorf("resolved footer:\n%s", out)
	}
	if got := RenderNextActions(offering, noTerminal); !strings.Contains(got, "# NEXT ACTIONS") {
		t.Errorf("YAML footer = %q", got)
	}

	nothing := droppedColumnAlert()
	nothing.Resolved = &yes
	if got := RenderNextActionsPlain(nothing, noTerminal); got != "" {
		t.Errorf("a resolved alert offering nothing has footer %q", got)
	}
}
