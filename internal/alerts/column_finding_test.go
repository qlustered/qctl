package alerts

import (
	"testing"

	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
)

// columnFindingTypes are the six column findings of atlas 2.148.0.
var columnFindingTypes = []api.AlertType{
	api.AlertTypeSegmentTotalMoved,
	api.AlertTypeSegmentRowCountMoved,
	api.AlertTypeSegmentPresenceChanged,
	api.AlertTypeSeriesTotalsDiffer,
	api.AlertTypeSeriesRatioMoved,
	api.AlertTypeControlTotalDiffers,
}

func TestIsColumnFindingTellsTheSixFromActionableTypes(t *testing.T) {
	for _, issueType := range columnFindingTypes {
		if !IsColumnFinding(issueType) {
			t.Errorf("IsColumnFinding(%s) = false, want true", issueType)
		}
	}
	for _, issueType := range []api.AlertType{
		api.AlertTypePass2RunsFailing,
		api.AlertTypeUnboundConcepts,
		// A key with an empty action list is actionless, not a finding.
		api.AlertTypeRanOutOfMemory,
		api.AlertTypeSevereRuleBug,
		// In neither the enum nor the keys: a type from a newer server.
		"a_type_from_a_newer_server",
		"",
	} {
		if IsColumnFinding(issueType) {
			t.Errorf("IsColumnFinding(%q) = true, want false", issueType)
		}
	}
}

func TestRefuseColumnFindingIsBadUsageForAFindingOnly(t *testing.T) {
	finding := alertOffering(api.AlertActionTryAgain)
	finding.IssueType = api.AlertTypeSeriesTotalsDiffer
	err := refuseColumnFinding(finding)
	if err == nil {
		t.Fatal("want a refusal for a column finding")
	}
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Errorf("exit code = %d, want %d", code, qerrors.ExitBadUsage)
	}

	actionable := alertOffering(api.AlertActionTryAgain)
	actionable.IssueType = api.AlertTypePass2RunsFailing
	if err := refuseColumnFinding(actionable); err != nil {
		t.Errorf("refuseColumnFinding(pass2_runs_failing) = %v, want nil", err)
	}
	if err := refuseColumnFinding(nil); err != nil {
		t.Errorf("refuseColumnFinding(nil) = %v, want nil", err)
	}
}
