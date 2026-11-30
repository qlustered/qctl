package table_series

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/terminal"
)

func writeRuleApprovalReview(b *strings.Builder, status *api.SeriesRuleApprovalStatusSchema) {
	if summary := status.Summary; summary != nil {
		fmt.Fprintf(b, "  Approval state: %s\n  Can approve: %t\n", terminal.Sanitize(string(summary.State)), summary.CanApprove)
		if summary.RequestedByMeAt != nil {
			fmt.Fprintf(b, "  Requested by you: %s\n", summary.RequestedByMeAt.UTC().Format(time.RFC3339))
		}
	}
	for _, approver := range status.Approvers {
		if approver.Name == nil {
			fmt.Fprintf(b, "  Other approver: %s\n", approver.UserID)
		} else {
			fmt.Fprintf(b, "  Other approver: %q (%s)\n", *approver.Name, approver.UserID)
		}
	}

	review := &status.Review
	if review.Tables == nil {
		return
	}
	fmt.Fprintf(b, "  Waiting reports: files %d, report updates %d\n", review.WaitingReports.Files, review.WaitingReports.ReportUpdates)
	if review.TableConfigurationsDiffer {
		b.WriteString("  Enabled rule configurations differ across tables.\n")
	}
	for _, table := range review.Tables {
		fmt.Fprintf(b, "  Period %q: %q (table/%d), configuration %d, %d enabled rules",
			table.PeriodKey, table.Name, table.DatasetID, table.Configuration, table.RuleCount)
		if table.MatchesApproval != nil {
			fmt.Fprintf(b, ", matches approval: %t", *table.MatchesApproval)
		}
		b.WriteByte('\n')
	}
	writeRuleChanges(b, &review.Changes)
	for i := range review.Rules {
		writeReviewedRule(b, &review.Rules[i])
	}
}

func writeRuleChanges(b *strings.Builder, changes *api.SeriesRuleChangesSchema) {
	if changes.NeverApproved {
		b.WriteString("  Changes: first approval\n")
	} else {
		fmt.Fprintf(b, "  Changes: %d added, %d changed, %d removed\n", changes.AddedCount, changes.ChangedCount, changes.RemovedCount)
	}
	for _, rule := range changes.Removed {
		fmt.Fprintf(b, "    Removed %q\n", rule.Name)
		for _, table := range rule.Tables {
			fmt.Fprintf(b, "      Period %q: %q (table/%d)\n", table.PeriodKey, table.Name, table.DatasetID)
		}
	}
}

func writeReviewedRule(b *strings.Builder, rule *api.SeriesRuleReviewRuleSchema) {
	fmt.Fprintf(b, "  Rule %q (%q)", rule.Name, rule.RuleName)
	if rule.Change != nil {
		fmt.Fprintf(b, " [%s]", terminal.Sanitize(string(*rule.Change)))
	}
	b.WriteByte('\n')
	if rule.Description != nil {
		fmt.Fprintf(b, "    Description: %q\n", *rule.Description)
	}
	for _, table := range rule.Tables {
		fmt.Fprintf(b, "    Period %q: %q (table/%d", table.PeriodKey, table.Name, table.DatasetID)
		if table.DatasetRuleID != uuid.Nil {
			fmt.Fprintf(b, ", table-rule/%s", table.DatasetRuleID)
		}
		b.WriteString(")\n")
	}
	if len(rule.ChangedParts) > 0 {
		b.WriteString("    Changed fields:")
		for _, part := range rule.ChangedParts {
			fmt.Fprintf(b, " %q", part)
		}
		b.WriteByte('\n')
	}
	b.WriteString("    Current configuration\n")
	writeReviewedConfiguration(b, &api.SeriesRuleReviewBeforeSchema{
		Release: &rule.Release, State: rule.State, Severity: rule.Severity, SeverityText: rule.SeverityText,
		RowFilter: rule.RowFilter, Parameters: rule.Parameters, Columns: rule.Columns,
		ProducedFields: rule.ProducedFields, MaskedFields: rule.MaskedFields,
	})
	if rule.Before != nil {
		b.WriteString("    Approved configuration\n")
		writeReviewedConfiguration(b, rule.Before)
	}
}

func writeReviewedConfiguration(b *strings.Builder, config *api.SeriesRuleReviewBeforeSchema) {
	if config.Release != nil {
		fmt.Fprintf(b, "      Release: %q\n", *config.Release)
	}
	fmt.Fprintf(b, "      State: %s\n      Severity: %s", terminal.Sanitize(string(config.State)), terminal.Sanitize(string(config.Severity)))
	if config.SeverityText != "" {
		fmt.Fprintf(b, " (%q)", config.SeverityText)
	}
	b.WriteByte('\n')
	if config.RowFilter != nil {
		fmt.Fprintf(b, "      Row filter: %q\n", *config.RowFilter)
	}
	for _, param := range config.Parameters {
		fmt.Fprintf(b, "      Parameter %q (%s): ", param.Label, terminal.Sanitize(param.Name))
		if param.Value == nil {
			b.WriteString("null\n")
		} else {
			fmt.Fprintf(b, "%q\n", *param.Value)
		}
	}
	for _, column := range config.Columns {
		fmt.Fprintf(b, "      Reads %q from %q\n", column.Label, column.Column)
	}
	for _, column := range config.ProducedFields {
		fmt.Fprintf(b, "      Produces %q in %q\n", column.Label, column.Column)
	}
	if len(config.MaskedFields) > 0 {
		fmt.Fprintf(b, "      Masked fields: %q\n", config.MaskedFields)
	}
}
