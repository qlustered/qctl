package change_proposal //nolint:revive // Package name mirrors the hyphenated command.

import (
	"fmt"
	"io"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/alerts"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/change_proposals"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/commands/resolveexplain"
	"github.com/qlustered/qctl/internal/terminal"
)

// writeStagedKeyword reports a keyword change staged by an approved resolution.
func writeStagedKeyword(out io.Writer, ctx *cmdutil.CommandContext, p *change_proposals.Proposal) {
	if p.State != api.ChangeProposalStateExecuted || p.ExecutionResult == nil || p.DatasetID == nil {
		return
	}
	if writeRecordedStaging(out, p) {
		return
	}
	if p.Operation != api.ChangeReviewOperationAlertResolve || p.AlertItemID == nil {
		return
	}
	issueID := *p.AlertItemID
	response, _ := (*p.ExecutionResult)["response"].(map[string]interface{})
	id, _ := response["dataset_rule_suggestion_id"].(string)
	suggestionID, err := uuid.Parse(id)
	if err != nil {
		return
	}
	staged := resolveexplain.Staged(ctx, *p.DatasetID, &suggestionID)
	issue, err := alerts.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity).
		GetAlert(ctx.Credential.AccessToken, issueID)
	resolved := err == nil && issue.Resolved != nil && *issue.Resolved
	rerun := "qctl alert resolve -f <file.yaml> # the same PAYLOAD shown above"
	fmt.Fprint(out, terminal.Sanitize(staged.Report("alert", issueID, resolved, err, rerun)))
}

func writeRecordedStaging(out io.Writer, p *change_proposals.Proposal) bool {
	explanation := change_proposals.StagedAs(p)
	if explanation == "" || p.Operation == api.ChangeReviewOperationDatasetRulePatch {
		return false
	}
	fmt.Fprint(out, terminal.Sanitize(explanation))
	result := *p.ExecutionResult
	id, _ := result["dataset_rule_suggestion_id"].(string)
	if id == "" {
		response, _ := result["response"].(map[string]interface{})
		id, _ = response["dataset_rule_suggestion_id"].(string)
	}
	if suggestionID, err := uuid.Parse(id); err == nil {
		fmt.Fprintf(out, "Staged suggestion: %s — see it: qctl describe rule-suggestion %s --table-id %d\n",
			suggestionID, suggestionID, *p.DatasetID)
	}
	return true
}
