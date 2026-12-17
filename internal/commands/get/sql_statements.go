package get

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/catalog"
	"github.com/qlustered/qctl/internal/cmdutil"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/output"
	"github.com/qlustered/qctl/internal/pkg/tableui"
	"github.com/qlustered/qctl/internal/pkg/timeutil"
	"github.com/qlustered/qctl/internal/sql_statements"
	"github.com/spf13/cobra"
)

// sqlStatementColumns are the table's columns; -o wide adds the rest.
const (
	sqlStatementColumns     = "id,started,outcome,duration_ms,rows,destination,database,answer,caller"
	sqlStatementWideColumns = sqlStatementColumns + ",user,token_scope,api_token,delegation,finished,error,statement"
)

// sqlStatementTextMaxRunes is the most runes of a statement or error a table
// cell holds.
const sqlStatementTextMaxRunes = 100

// sqlStatementNull is the cell of a null value.
const sqlStatementNull = "-"

// sqlStatementRow is the table-display projection of one statement log entry.
type sqlStatementRow struct {
	ID          string `json:"id"`
	Started     string `json:"started"`
	Outcome     string `json:"outcome"`
	DurationMs  string `json:"duration_ms"`
	Rows        string `json:"rows"`
	Destination string `json:"destination"`
	Database    string `json:"database"`
	Answer      string `json:"answer"`
	Caller      string `json:"caller"`
	User        string `json:"user"`
	TokenScope  string `json:"token_scope"`
	APIToken    string `json:"api_token"`
	Delegation  string `json:"delegation"`
	Finished    string `json:"finished"`
	Error       string `json:"error"`
	Statement   string `json:"statement"`
}

// NewSQLStatementsCommand creates the get sql-statements command.
func NewSQLStatementsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sql-statements",
		Short: "List the organization's SQL statement log, newest first",
		Long: `List the SQL statements run on the organization's destination databases,
newest first, with each one's outcome, duration, row count and who ran it.

An admin or ops user reads every statement of the organization. A member,
editor, agent or read-only user reads only their own, and naming another
user's --user-id is refused (403, exit 4). An external user cannot read the
log (403, exit 4).

Filters, each sent only when given:
  --answer-id       the answer_id the statements were run with
  --destination-id  the destination the statements ran on
  --database        the database the statements ran on
  --user-id         the user the statements ran for (a UUID)

--limit sets the page size (1-200, the server's default is 50). When a page is
full, a table ends with a stderr line naming the --before-id value that
fetches the next page; repeat the same filters with it. That page can be
empty.

OUTCOME is running, ok, error or cancelled. DURATION-MS, ROWS, ANSWER and
CALLER print - when the server sent null, and ANSWER, CALLER and DATABASE
are put on one line. -o wide adds USER, TOKEN-SCOPE, API-TOKEN, DELEGATION,
FINISHED, ERROR and STATEMENT; ERROR and STATEMENT are put on one line and
hold at most 100 characters there. -o json and -o yaml emit the whole log
page: statements with every field, nulls kept as null, and next_before_id.

Examples:
  qctl get sql-statements --answer-id 7f1c2e
  qctl get sql-statements --destination-id 3 --database analytics -o wide
  qctl get sql-statements --limit 200 -o json`,
		Annotations: cmdutil.WithFormats(catalog.For("sql-statement"), "table", wideFormat, "json", "yaml"),
		Args:        cobra.NoArgs,
		RunE:        runSQLStatements,
	}
	cmd.Flags().String("answer-id", "", "Only the statements run with this answer_id")
	cmdutil.RefInt(cmd.Flags(), "destination-id", "destination", "Only the statements run on this destination")
	cmd.Flags().String("database", "", "Only the statements run on a database of this name")
	cmd.Flags().String("user-id", "", "Only the statements run for this user (UUID)")
	cmd.Flags().String("before-id", "", "Fetch the page after this next_before_id value")
	cmd.Flags().Int("limit", 50, "Maximum statements per page (1-200)")
	cmdutil.DeclareColumns(cmd, []sqlStatementRow(nil))
	return cmd
}

func runSQLStatements(cmd *cobra.Command, _ []string) error {
	params, err := sqlStatementListParams(cmd)
	if err != nil {
		return err
	}
	format, _ := cmd.Flags().GetString("output")
	tabular := isTableFormat(cmd) || format == wideFormat
	if tabular {
		if err := validateColumnsFlag(cmd, []sqlStatementRow(nil)); err != nil {
			return err
		}
	}
	ctx, err := cmdutil.Bootstrap(cmd)
	if err != nil {
		return err
	}

	log, err := sql_statements.NewClient(ctx.ServerURL, ctx.OrganizationID, ctx.Verbosity).
		List(cmd.Context(), ctx.Credential.AccessToken, params)
	if err != nil {
		return fmt.Errorf("failed to list SQL statements: %w", err)
	}

	if !tabular {
		return output.WriteRaw(cmd.OutOrStdout(), format, log)
	}
	return printSQLStatementTable(cmd, ctx, log, format == wideFormat)
}

// printSQLStatementTable prints log as a table, or a stderr line when it is
// empty, and the next-page hint on stderr.
func printSQLStatementTable(cmd *cobra.Command, ctx *cmdutil.CommandContext, log *sql_statements.Log, wide bool) error {
	stderr := cmd.ErrOrStderr()
	if len(log.Statements) == 0 {
		if filters := activeFilters(cmd); len(filters) > 0 {
			fmt.Fprintf(stderr, "No SQL statements matched %s in org %q (context: %q).\n",
				strings.Join(filters, ", "), orgLabel(ctx), contextLabel(ctx))
		} else {
			fmt.Fprintf(stderr, "No SQL statements found in org %q (context: %q).\n", orgLabel(ctx), contextLabel(ctx))
		}
		return nil
	}
	printContextBanner(cmd, ctx)
	columns := sqlStatementColumns
	if wide {
		columns = sqlStatementWideColumns
	}
	if raw, _ := cmd.Flags().GetString("columns"); raw != "" {
		columns = raw
	}
	noHeaders, _ := cmd.Flags().GetBool("no-headers")
	if err := tableui.Render(cmd.OutOrStdout(), output.ParseColumns(columns), sqlStatementRows(log.Statements),
		noHeaders, output.MaxColumnWidth(cmd)); err != nil {
		return err
	}
	if log.NextBeforeID != nil {
		fmt.Fprintf(stderr, "\nThe page is full. For the next page, repeat the same filters with: --before-id %s\n",
			log.NextBeforeID.String())
	}
	return nil
}

// sqlStatementListParams validates the filter flags and returns the query
// parameters for the ones the user set.
func sqlStatementListParams(cmd *cobra.Command) (*sql_statements.ListParams, error) {
	params := &sql_statements.ListParams{}

	if cmd.Flags().Changed("answer-id") {
		value, _ := cmd.Flags().GetString("answer-id")
		if err := checkSQLStatementLabel("answer-id", value, sql_statements.MaxAnswerIDLength); err != nil {
			return nil, err
		}
		params.AnswerID = &value
	}
	if cmd.Flags().Changed("database") {
		value, _ := cmd.Flags().GetString("database")
		if err := checkSQLStatementLabel("database", value, sql_statements.MaxDatabaseNameLength); err != nil {
			return nil, err
		}
		params.DatabaseName = &value
	}

	destinationID, haveDestination, err := cmdutil.PositiveIDFlag(cmd, "destination-id")
	if err != nil {
		return nil, err
	}
	if haveDestination {
		params.DestinationID = &destinationID
	}

	if params.UserID, err = sqlStatementUUIDFlag(cmd, "user-id"); err != nil {
		return nil, err
	}
	if params.BeforeID, err = sqlStatementUUIDFlag(cmd, "before-id"); err != nil {
		return nil, err
	}

	limit, err := cmdutil.PositiveCountFlag(cmd, "limit")
	if err != nil {
		return nil, err
	}
	if limit > sql_statements.MaxLimit {
		return nil, qerrors.NewBadUsagef("--limit must be between 1 and %d (got %d)", sql_statements.MaxLimit, limit)
	}
	if cmd.Flags().Changed("limit") {
		params.Limit = &limit
	}
	return params, nil
}

// checkSQLStatementLabel refuses a --name value longer than maxChars
// characters or holding a NUL character.
func checkSQLStatementLabel(name, value string, maxChars int) error {
	if n := utf8.RuneCountInString(value); n > maxChars {
		return qerrors.NewBadUsagef("--%s must be at most %d characters (got %d)", name, maxChars, n)
	}
	if strings.ContainsRune(value, 0) {
		return qerrors.NewBadUsagef("--%s must not contain a NUL character", name)
	}
	return nil
}

// sqlStatementUUIDFlag returns the UUID flag name holds, or nil when it is
// not set.
func sqlStatementUUIDFlag(cmd *cobra.Command, name string) (*uuid.UUID, error) {
	if !cmd.Flags().Changed(name) {
		return nil, nil
	}
	value, _ := cmd.Flags().GetString(name)
	id, err := uuid.Parse(value)
	if err != nil {
		return nil, qerrors.NewBadUsagef("--%s must be a UUID, got %q", name, value)
	}
	return &id, nil
}

func sqlStatementRows(entries []sql_statements.Entry) []map[string]string {
	rows := make([]map[string]string, 0, len(entries))
	for _, e := range entries {
		row := map[string]string{
			"id":          e.ID.String(),
			"started":     timeutil.FormatRelative(e.StartedAt),
			"outcome":     string(e.Outcome),
			"duration_ms": sqlStatementInt(e.DurationMs),
			"rows":        sqlStatementInt(e.RowCount),
			"destination": strconv.Itoa(e.DestinationID),
			"database":    sqlStatementOneLine(e.DatabaseName),
			"answer":      sqlStatementString(e.AnswerID),
			"caller":      sqlStatementString(e.Caller),
			"user":        e.UserID.String(),
			"token_scope": sqlStatementNull,
			"api_token":   sqlStatementNull,
			"delegation":  sqlStatementNull,
			"finished":    sqlStatementNull,
			"error":       sqlStatementText(e.Error),
			"statement":   sqlStatementText(&e.Statement),
		}
		if e.TokenScope != nil {
			row["token_scope"] = string(*e.TokenScope)
		}
		if e.APITokenID != nil {
			row["api_token"] = e.APITokenID.String()
		}
		if e.DelegationID != nil {
			row["delegation"] = e.DelegationID.String()
		}
		if e.FinishedAt != nil {
			row["finished"] = timeutil.FormatRelative(*e.FinishedAt)
		}
		rows = append(rows, row)
	}
	return rows
}

// sqlStatementInt renders *n, or sqlStatementNull for nil.
func sqlStatementInt(n *int) string {
	if n == nil {
		return sqlStatementNull
	}
	return strconv.Itoa(*n)
}

// sqlStatementString renders *s on one line, or sqlStatementNull for nil.
func sqlStatementString(s *string) string {
	if s == nil {
		return sqlStatementNull
	}
	return sqlStatementOneLine(*s)
}

// sqlStatementOneLine returns s with every run of whitespace, line breaks
// included, replaced by one space and none at either end.
func sqlStatementOneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// sqlStatementText renders *s on one line, every run of whitespace one space,
// cut to sqlStatementTextMaxRunes runes (a cut value ends with "…"), or
// sqlStatementNull for nil.
func sqlStatementText(s *string) string {
	if s == nil {
		return sqlStatementNull
	}
	text := sqlStatementOneLine(*s)
	if runes := []rune(text); len(runes) > sqlStatementTextMaxRunes {
		text = string(runes[:sqlStatementTextMaxRunes]) + "…"
	}
	return text
}
