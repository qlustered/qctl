package submit

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/cmdutil"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/rule_versions"
	"github.com/qlustered/qctl/internal/terminal"
	"github.com/spf13/cobra"
)

func runRuleFileStatus(cmd *cobra.Command, client *rule_versions.Client, token string, files []string, verbose bool) error {
	writer := cmdutil.NewResultWriter(cmd)
	var results []any
	var runErr error
	outOfSync := false
	for _, file := range files {
		fileText, err := readAndValidateRuleFile(file)
		if err != nil {
			runErr = err
			break
		}
		result, err := client.RuleFileStatus(cmd.Context(), token, fileText)
		if err != nil {
			runErr = fmt.Errorf("%s: %w", statusCell(file), err)
			break
		}
		if !writer.Machine() {
			if err := displayRuleFileStatus(writer.Human, file, result.Rules, verbose); err != nil {
				return err
			}
		}
		results = append(results, result)
		outOfSync = outOfSync || slices.ContainsFunc(result.Rules, func(rule api.RuleStatusItem) bool {
			return rule.Status != api.RuleStatusInSync
		})
	}
	writeErr := writer.WriteRun(len(files), results)
	if runErr != nil {
		return runErr
	}
	if writeErr != nil {
		return writeErr
	}
	if outOfSync {
		return qerrors.ErrDiffDifferences
	}
	return nil
}

func displayRuleFileStatus(out io.Writer, file string, rules []api.RuleStatusItem, verbose bool) error {
	var report strings.Builder
	fmt.Fprintf(&report, "Rule status for %s\n", statusCell(file))
	table := tabwriter.NewWriter(&report, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "NAME\tRELEASE\tSTATUS\tACTION\tREVISION STATE\tNEWEST ENABLED\tDEFAULT")
	for _, rule := range rules {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			statusCell(rule.Name), statusCell(rule.Release), statusCell(string(rule.Status)), statusCell(string(rule.Action)),
			catalogValue(rule.RevisionState), catalogValue(rule.NewestEnabledRelease), catalogValue(rule.DefaultRelease))
	}
	table.Flush()
	for _, rule := range rules {
		appendRuleStatusDetails(&report, rule, verbose)
	}
	_, err := io.WriteString(out, report.String())
	return err
}

func appendRuleStatusDetails(report *strings.Builder, rule api.RuleStatusItem, verbose bool) {
	if rule.Reason == nil && rule.DuplicateOfRelease == nil && rule.Diff == nil {
		return
	}
	fmt.Fprintf(report, "\n%s %s\n", statusCell(rule.Name), statusCell(rule.Release))
	if rule.Reason != nil {
		fmt.Fprintln(report, terminal.Sanitize(*rule.Reason))
	}
	if rule.DuplicateOfRelease != nil {
		fmt.Fprintf(report, "Duplicate of release %s\n", statusCell(*rule.DuplicateOfRelease))
	}
	if rule.Diff != nil {
		diff := rule.Diff.Compact
		if verbose {
			diff = rule.Diff.Full
		}
		fmt.Fprintf(report, "Code diff against release %s\n%s\n", statusCell(rule.Diff.BaseRelease),
			terminal.Sanitize(strings.TrimSuffix(diff, "\n")))
	}
}

var statusCellEscapes = strings.NewReplacer("\n", `\n`, "\t", `\t`)

func statusCell(text string) string {
	return statusCellEscapes.Replace(terminal.Sanitize(text))
}

func catalogValue[T ~string](value *T) string {
	if value == nil {
		return "-"
	}
	return statusCell(string(*value))
}
