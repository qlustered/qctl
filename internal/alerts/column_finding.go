package alerts

import (
	"slices"

	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
)

// IsColumnFinding reports whether issueType is a column finding: a member of
// the AlertType enum that is not a key of api.IssueTypeAlertActions.
func IsColumnFinding(issueType api.AlertType) bool {
	if _, ok := api.IssueTypeAlertActions[string(issueType)]; ok {
		return false
	}
	return slices.Contains(api.EnumValues[api.AlertType](), string(issueType))
}

// refuseColumnFinding returns a bad-usage error naming a when a is a column
// finding, and nil otherwise.
func refuseColumnFinding(a *AlertFull) error {
	if a == nil || !IsColumnFinding(a.IssueType) {
		return nil
	}
	return qerrors.NewBadUsagef(
		"alert %d is a column finding (%s): it changes only with its data, and the backend "+
			"refuses every action on it", a.ID, a.IssueType)
}
