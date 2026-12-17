package get

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/output"
	"github.com/qlustered/qctl/internal/pkg/timeutil"
	"github.com/qlustered/qctl/internal/stored_items"
	"github.com/qlustered/qctl/internal/terminal"
	"github.com/spf13/cobra"
)

// fileChangesNotFoundNote follows a 404 from the changes route.
const fileChangesNotFoundNote = `Only a non-delta file of a keyed table that loads by mirror, held or loaded as
the replacement of the loaded file of its period, has a record of what it
changes. A 404 means the file is missing or was never compared, not that it
changes nothing.`

// NewFileChangesCommand creates the get file-changes command.
func NewFileChangesCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "file-changes <file-id>",
		Short: "Show what a keyed mirror file changes, by key: a held file's preview or a loaded file's record",
		Long: `Show what a file of a keyed table that loads by mirror changes in the live
rows of its period, by key: the keys it adds, removes and changes, and for a
changed key each changed cell's old and new value.

  qctl get file-changes 412
  qctl get file-changes file/412 -o yaml

The record is one of two kinds. A preview is computed when the file is held as
replacing the loaded file of its period (a preload_check_held alert with a
replaces_loaded_file finding): what releasing it would change, against the
live rows then. Once the file loads, its load's record replaces the preview and
adds FINDINGS: the issues the live rows carried before the load and not after
(resolved), before and after (kept), and after only (new).

The counts cover every key; each list holds at most the record's detail_limit
keys, and each findings list is capped too. A section that holds fewer than
its count says so.

A cell marked conflict keeps a person's fix (its OLD value) against the value
the file sends, and raises a cell_override_conflict issue. A PII column's
values are masked when you may not see the table's PII unmasked. A blank value
prints as (blank).

A file with no record exits 3 (not found): it was never compared, which is not
the same as changing nothing.

-o json and -o yaml print the server's document as sent.`,
		Annotations: cmdutil.WithFormats(catalog.For("file"), "table", "json", "yaml"),
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runFileChanges(cmd, args[0])
		},
	}
	return cmd
}

func runFileChanges(cmd *cobra.Command, fileArg string) error {
	fileID, err := parseFileLineID(fileArg)
	if err != nil {
		return err
	}
	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}
	client, err := stored_items.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity)
	if err != nil {
		return err
	}
	changes, body, err := client.GetFileChanges(ctx.Credential.AccessToken, fileID)
	if err != nil {
		var apiErr *stored_items.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return fmt.Errorf("%w\n\n%s", err, fileChangesNotFoundNote)
		}
		return err
	}

	switch format, _ := cmd.Flags().GetString("output"); format {
	case "json": //nolint:goconst // Keep output format handling local to this command.
		return output.WriteIndentedJSON(cmd.OutOrStdout(), body)
	case "yaml": //nolint:goconst // Keep output format handling local to this command.
		return output.WriteJSONAsYAML(cmd.OutOrStdout(), body)
	}
	printContextBanner(cmd, ctx)
	writeFileChanges(cmd.OutOrStdout(), fileID, changes)
	return nil
}

// writeFileChanges prints changes, the record of file fileID, as text.
func writeFileChanges(w io.Writer, fileID int, c *stored_items.FileChanges) {
	fmt.Fprintf(w, "File %d: %s\n", fileID, fileChangesKindLabel(c.Kind))
	fmt.Fprintf(w, "Computed: %s (%s)\n", c.ComputedAt.UTC().Format(time.RFC3339), timeutil.FormatRelative(c.ComputedAt))
	if c.ReplacedStoredItemID != nil {
		fmt.Fprintf(w, "Replaces: file %d\n", *c.ReplacedStoredItemID)
	} else {
		fmt.Fprintln(w, "Replaces: -")
	}
	fmt.Fprintf(w, "Key columns: %s\n", joinOrDash(sanitizeAll(c.KeyColumns)))

	fmt.Fprintln(w)
	fmt.Fprintf(w, "Added:     %d\n", c.AddedCount)
	fmt.Fprintf(w, "Removed:   %d\n", c.RemovedCount)
	fmt.Fprintf(w, "Changed:   %d\n", c.ChangedCount)
	fmt.Fprintf(w, "Unchanged: %d\n", c.UnchangedCount)
	fmt.Fprintf(w, "Conflicting cells: %d\n", c.ConflictCellCount)

	writeFileChangeKeys(w, "ADDED", c.AddedCount, c.Added, c)
	writeFileChangeKeys(w, "REMOVED", c.RemovedCount, c.Removed, c)
	writeFileChangeKeys(w, "CHANGED", c.ChangedCount, c.Changed, c)
	if f := c.Findings; f != nil {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "FINDINGS")
		writeIssueIDs(w, "resolved", f.ResolvedCount, f.ResolvedIssueIds)
		writeIssueIDs(w, "kept", f.KeptCount, f.KeptIssueIds)
		writeIssueIDs(w, "new", f.NewCount, f.NewIssueIds)
	}
}

func fileChangesKindLabel(kind string) string {
	switch kind {
	case stored_items.FileChangesKindPreview:
		return "preview — what releasing the held file would change, computed when it was held"
	case stored_items.FileChangesKindLoad:
		return "load — what loading the file changed"
	}
	return terminal.Sanitize(kind)
}

// writeFileChangeKeys prints one section of keys, saying when it shows fewer
// than count.
func writeFileChangeKeys(w io.Writer, title string, count int, rows []stored_items.FileChangeRow, c *stored_items.FileChanges) {
	if count == 0 && len(rows) == 0 {
		return
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "%s (%s)\n", title, shownOf(len(rows), count, c.DetailLimit))
	for i := range rows {
		fmt.Fprintf(w, "  %s\n", fileChangeKey(rows[i].Key, c.KeyColumns))
		if rows[i].Cells == nil {
			continue
		}
		for _, cell := range *rows[i].Cells {
			line := fmt.Sprintf("    %s: %s -> %s", terminal.Sanitize(cell.FieldName),
				fileChangeValue(cell.OldValue), fileChangeValue(cell.NewValue))
			if cell.IsConflict != nil && *cell.IsConflict {
				line += "   [conflict: keeps a person's fix against the file's value]"
			}
			fmt.Fprintln(w, line)
		}
	}
}

// shownOf says how many of count a section shows, naming limit when it is
// positive.
func shownOf(shown, count, limit int) string {
	if shown >= count {
		return strconv.Itoa(count)
	}
	if limit <= 0 {
		return fmt.Sprintf("%d of %d shown", shown, count)
	}
	return fmt.Sprintf("%d of %d shown; the record keeps at most %d", shown, count, limit)
}

// fileChangeKey renders key as column=value pairs in keyColumns order, then
// any other column in name order.
func fileChangeKey(key map[string]*string, keyColumns []string) string {
	parts := make([]string, 0, len(key))
	seen := make(map[string]bool, len(keyColumns))
	for _, column := range keyColumns {
		if value, ok := key[column]; ok {
			parts = append(parts, terminal.Sanitize(column)+"="+fileChangeValue(value))
			seen[column] = true
		}
	}
	rest := make([]string, 0, len(key)-len(seen))
	for column := range key {
		if !seen[column] {
			rest = append(rest, column)
		}
	}
	sort.Strings(rest)
	for _, column := range rest {
		parts = append(parts, terminal.Sanitize(column)+"="+fileChangeValue(key[column]))
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, ", ")
}

// fileChangeValue renders a cell: (blank) for nil, the value as is when it
// needs no quoting, else Go-quoted.
func fileChangeValue(value *string) string {
	if value == nil {
		return "(blank)"
	}
	v := *value
	if v == "" || v == "(blank)" || strings.ContainsAny(v, " \t\r\n,=\"\\") || strings.Contains(v, "->") ||
		terminal.Sanitize(v) != v {
		return strconv.Quote(v)
	}
	return v
}

// writeIssueIDs prints one findings list, saying when it shows fewer than
// count.
func writeIssueIDs(w io.Writer, label string, count int, ids []int) {
	fmt.Fprintf(w, "  %-8s %s", label+":", shownOf(len(ids), count, 0))
	if len(ids) == 0 {
		fmt.Fprintln(w)
		return
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(id)
	}
	fmt.Fprintf(w, "  issues %s\n", strings.Join(parts, ", "))
}

func sanitizeAll(values []string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = terminal.Sanitize(v)
	}
	return out
}

func joinOrDash(values []string) string {
	if len(values) == 0 {
		return "-"
	}
	return strings.Join(values, ", ")
}
