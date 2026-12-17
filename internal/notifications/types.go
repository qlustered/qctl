// Package notifications is the domain client for the per-user notification
// inbox: review requests, mentions, review decisions, rule upgrades, severe
// rule bugs and validation failures, all delivered to one list.
//
// READ AND DISMISSED ARE TWO INDEPENDENT AXES. The backend keeps read_at and
// dismissed_at as separate columns, with separate single-item endpoints and
// separate bulk operations, and it never sets one from the other. Nothing in
// this package or its callers may collapse them into a single status.
package notifications

import (
	"strings"

	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
)

// Type is one notification_type value.
type Type = api.NotificationType

// Types is the complete notification_type vocabulary, in the order atlas
// declares it (common/common/types.py, class NotificationType).
//
// Every element is an api.* constant rather than a string literal, so a
// RENAMED value fails to compile. TestTypesCoversTheGeneratedEnum catches the
// other half: a value ADDED to the spec that nobody added here.
var Types = []Type{
	api.NotificationTypeRuleUpgrade,
	api.NotificationTypeReviewRequested,
	api.NotificationTypeReviewAssigned,
	api.NotificationTypeCommentMentioned,
	api.NotificationTypeExternalIssueComment,
	api.NotificationTypeCommentReply,
	api.NotificationTypeReviewDecision,
	api.NotificationTypeValidationFailed,
	api.NotificationTypeDataReviewRequested,
	api.NotificationTypeDataReviewAssigned,
	api.NotificationTypeDataReviewDecision,
	api.NotificationTypeDataReviewCleanAffected,
	api.NotificationTypeDataReviewGroupAssigned,
	api.NotificationTypeSevereRuleBug,
	api.NotificationTypeFileReadyToDownload,
	api.NotificationTypeFileDownloadFailed,
	api.NotificationTypeCorrectionsNotCarried,
	api.NotificationTypeQuarantinedRows,
	api.NotificationTypeEmailUndeliverable,
	api.NotificationTypeProblemOnOurSide,
	api.NotificationTypeSeriesEscalation,
	api.NotificationTypePeriodSummary,
	api.NotificationTypeSupportRequest,
	api.NotificationTypeFileNotLoaded,
	api.NotificationTypeChangeProposalSubmitted,
	api.NotificationTypeChangeProposalDecided,
	api.NotificationTypeChangeProposalExecutionFailed,
	api.NotificationTypeIssuesReportSent,
	api.NotificationTypePiiAccessRequested,
	api.NotificationTypePiiAccessRequestDecided,
	api.NotificationTypeIssuesReportUpdated,
	api.NotificationTypeSeriesRuleApprovalStale,
	api.NotificationTypeSeriesRuleApprovalRequested,
	api.NotificationTypeDuplicateGroupRowsChanged,
	api.NotificationTypeRowsMovedToQuarantine,
	api.NotificationTypeDuplicateGroupDecisionChanged,
	api.NotificationTypeDuplicateGroupResponse,
	api.NotificationTypeDuplicateThreadShared,
	api.NotificationTypeFileNeedsDecision,
	api.NotificationTypeDailySummary,
	api.NotificationTypeDeliverableAtRisk,
	api.NotificationTypeIssuesReportCountsChanged,
	api.NotificationTypeHeldFileReleasedBySender,
	api.NotificationTypeFileReleaseVetoed,
	api.NotificationTypeFileReleaseVetoWithdrawn,
	api.NotificationTypeFileReleaseVetoSenderReplied,
}

// needsYou mirrors atlas NEEDS_YOU_NOTIFICATION_TYPES (common/common/types.py)
// for the unread badge's needs_you count.
var needsYou = map[Type]bool{
	api.NotificationTypeCommentMentioned:            true,
	api.NotificationTypeReviewRequested:             true,
	api.NotificationTypeReviewAssigned:              true,
	api.NotificationTypeDataReviewRequested:         true,
	api.NotificationTypeDataReviewAssigned:          true,
	api.NotificationTypeDataReviewGroupAssigned:     true,
	api.NotificationTypeFileReadyToDownload:         true,
	api.NotificationTypeEmailUndeliverable:          true,
	api.NotificationTypeSeriesEscalation:            true,
	api.NotificationTypeSupportRequest:              true,
	api.NotificationTypeChangeProposalSubmitted:     true,
	api.NotificationTypePiiAccessRequested:          true,
	api.NotificationTypeSeriesRuleApprovalStale:     true,
	api.NotificationTypeSeriesRuleApprovalRequested: true,
	api.NotificationTypeFileNeedsDecision:           true,
	api.NotificationTypeDeliverableAtRisk:           true,
	api.NotificationTypeIssuesReportCountsChanged:   true,
}

// IsNeedsYou reports whether a type is counted in the badge's needs_you half.
// A file_needs_decision row counts only while its alert is unresolved.
func IsNeedsYou(t Type) bool { return needsYou[t] }

// TypeNames returns Types as strings, in declaration order. It is what builds
// the --type flag's help text, so the vocabulary a user is shown and the
// vocabulary the CLI accepts cannot drift apart.
func TypeNames() []string {
	out := make([]string, len(Types))
	for i, t := range Types {
		out[i] = string(t)
	}
	return out
}

// ParseTypes turns raw --type values into the enum, refusing an unknown one at
// exit 2 before any request is made.
//
// The check is not optional politeness: dismiss-by-type puts the value in the
// URL PATH, so an unchecked value is a 422 from the server rather than a
// filter the server ignores. Repeats are collapsed, because dismiss issues one
// request per type and a duplicate would spend a request dismissing nothing.
func ParseTypes(values []string) ([]Type, error) {
	if len(values) == 0 {
		return nil, nil
	}
	valid := make(map[string]Type, len(Types))
	for _, t := range Types {
		valid[string(t)] = t
	}
	seen := make(map[Type]bool, len(values))
	out := make([]Type, 0, len(values))
	for _, v := range values {
		t, ok := valid[v]
		if !ok {
			return nil, qerrors.NewBadUsagef(
				"unknown notification type %q\nvalid types: %s", v, strings.Join(TypeNames(), ", "))
		}
		if seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out, nil
}
