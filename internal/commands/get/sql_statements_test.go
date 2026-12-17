package get

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/sql_statements"
	"gopkg.in/yaml.v3"
)

const (
	sqlStatementsURL = "/api/orgs/" + testOrgID + "/sql/statements"
	sqlRunningID     = "01970000-0000-7000-8000-000000000004"
	sqlOKID          = "01970000-0000-7000-8000-000000000003"
	sqlErrorID       = "01970000-0000-7000-8000-000000000002"
	sqlCancelledID   = "01970000-0000-7000-8000-000000000001"
	sqlUserID        = "01970000-0000-7000-8000-0000000000aa"
	sqlTokenID       = "01970000-0000-7000-8000-0000000000bb"
	sqlDelegationID  = "01970000-0000-7000-8000-0000000000cc"
	sqlNextBeforeID  = sqlCancelledID
)

// sqlStatementsPage is a page of four statements, one per outcome, newest
// first: a running one with every nullable value null, an ok one sent with
// an API token and every value present, an error with a multi-line error and
// statement, and a cancelled one.
func sqlStatementsPage(nextBeforeID any) string {
	page := map[string]any{
		"statements": []map[string]any{
			{
				"id": sqlRunningID, "destination_id": 3, "database_name": "analytics", "user_id": sqlUserID,
				"api_token_id": nil, "delegation_id": nil, "token_scope": nil, "caller": nil, "answer_id": nil,
				"statement": "SELECT 1", "outcome": "running", "row_count": nil, "duration_ms": nil,
				"error": nil, "started_at": "2026-12-15T10:03:00Z", "finished_at": nil,
			},
			{
				"id": sqlOKID, "destination_id": 3, "database_name": "analytics", "user_id": sqlUserID,
				"api_token_id": sqlTokenID, "delegation_id": sqlDelegationID, "token_scope": "read_only",
				"caller": "claims-agent", "answer_id": "ans-42",
				"statement": "SELECT premium\n  FROM bordereau_view", "outcome": "ok", "row_count": 17, "duration_ms": 245,
				"error": nil, "started_at": "2026-12-15T10:02:00Z", "finished_at": "2026-12-15T10:02:00.245Z",
			},
			{
				"id": sqlErrorID, "destination_id": 4, "database_name": "warehouse", "user_id": sqlUserID,
				"api_token_id": nil, "delegation_id": nil, "token_scope": nil, "caller": "claims-agent",
				"answer_id": "ans-42", "statement": "SELECT nope\nFROM " + strings.Repeat("x", 150),
				"outcome": "error", "row_count": nil, "duration_ms": 3,
				"error": "column \"nope\" does not exist\nLINE 1: SELECT nope", "started_at": "2026-12-15T10:01:00Z",
				"finished_at": "2026-12-15T10:01:00.003Z",
			},
			{
				"id": sqlCancelledID, "destination_id": 3, "database_name": "analytics", "user_id": sqlUserID,
				"api_token_id": nil, "delegation_id": nil, "token_scope": nil, "caller": nil, "answer_id": "ans-41",
				"statement": "SELECT pg_sleep(60)", "outcome": "cancelled", "row_count": nil, "duration_ms": 30000,
				"error": "canceling statement due to user request", "started_at": "2026-12-15T10:00:00Z",
				"finished_at": "2026-12-15T10:00:30Z",
			},
		},
		"next_before_id": nextBeforeID,
	}
	raw, err := json.Marshal(page)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

const sqlEmptyPage = `{"statements":[],"next_before_id":null}`

func TestGetSQLStatementsTable(t *testing.T) {
	e := newDataReviewGetEnv(t)
	query := servePrivilege(e, sqlStatementsURL, http.StatusOK, []byte(sqlStatementsPage(nil)))

	out, stderr, err := e.run(t, NewSQLStatementsCommand(), "sql-statements")
	if err != nil {
		t.Fatalf("unexpected error: %v\n%s", err, stderr)
	}
	if len(*query) != 0 {
		t.Errorf("no flag given, but the request sent %v (limit included)", *query)
	}
	for _, header := range []string{"ID", "STARTED", "OUTCOME", "DURATION-MS", "ROWS", "DESTINATION", "DATABASE", "ANSWER", "CALLER"} {
		if !strings.Contains(out, header) {
			t.Errorf("missing header %q\n%s", header, out)
		}
	}
	for _, header := range []string{"USER", "TOKEN-SCOPE", "STATEMENT", "ERROR"} {
		if strings.Contains(out, header) {
			t.Errorf("the default table should not carry %q\n%s", header, out)
		}
	}
	want := map[string][]string{
		sqlRunningID:   {sqlRunningID, "running", "-", "-", "3", "analytics", "-", "-"},
		sqlOKID:        {sqlOKID, "ok", "245", "17", "3", "analytics", "ans-42", "claims-agent"},
		sqlErrorID:     {sqlErrorID, "error", "3", "-", "4", "warehouse", "ans-42", "claims-agent"},
		sqlCancelledID: {sqlCancelledID, "cancelled", "30000", "-", "3", "analytics", "ans-41", "-"},
	}
	for id, cells := range want {
		fields := rowFields(t, out, id)
		// STARTED is relative ("2 minutes ago"), so compare around it.
		got := append([]string{fields[0]}, fields[len(fields)-len(cells)+1:]...)
		if strings.Join(got, " ") != strings.Join(cells, " ") {
			t.Errorf("row %s = %v, want %v around STARTED", id, fields, cells)
		}
	}
	assertSQLStatementOrder(t, out, sqlRunningID, sqlOKID, sqlErrorID, sqlCancelledID)
	if strings.Contains(stderr, "--before-id") {
		t.Errorf("no next_before_id, but stderr names one: %q", stderr)
	}
	if strings.Contains(out, "bordereau_view") {
		t.Errorf("the default table should not print statement text\n%s", out)
	}
}

// The server's order is kept even when it is not the order of the ids.
func TestGetSQLStatementsKeepsTheServersOrder(t *testing.T) {
	e := newDataReviewGetEnv(t)
	page := `{"statements":[` + sqlEntryJSON(sqlCancelledID) + `,` + sqlEntryJSON(sqlRunningID) + `,` +
		sqlEntryJSON(sqlOKID) + `],"next_before_id":null}`
	servePrivilege(e, sqlStatementsURL, http.StatusOK, []byte(page))

	out, stderr, err := e.run(t, NewSQLStatementsCommand(), "sql-statements")
	if err != nil {
		t.Fatalf("unexpected error: %v\n%s", err, stderr)
	}
	assertSQLStatementOrder(t, out, sqlCancelledID, sqlRunningID, sqlOKID)
}

func sqlEntryJSON(id string) string {
	return `{"id":"` + id + `","destination_id":3,"database_name":"analytics","user_id":"` + sqlUserID + `",` +
		`"api_token_id":null,"delegation_id":null,"token_scope":null,"caller":null,"answer_id":null,` +
		`"statement":"SELECT 1","outcome":"ok","row_count":1,"duration_ms":1,"error":null,` +
		`"started_at":"2026-12-15T10:00:00Z","finished_at":"2026-12-15T10:00:00.001Z"}`
}

func assertSQLStatementOrder(t *testing.T, out string, ids ...string) {
	t.Helper()
	last := -1
	for _, id := range ids {
		at := strings.Index(out, id)
		if at <= last {
			t.Errorf("rows are not in the server's order %v\n%s", ids, out)
			return
		}
		last = at
	}
}

func TestGetSQLStatementsWide(t *testing.T) {
	e := newDataReviewGetEnv(t)
	servePrivilege(e, sqlStatementsURL, http.StatusOK, []byte(sqlStatementsPage(nil)))

	out, stderr, err := e.run(t, NewSQLStatementsCommand(), "sql-statements", "-o", "wide")
	if err != nil {
		t.Fatalf("unexpected error: %v\n%s", err, stderr)
	}
	for _, header := range []string{"ID", "OUTCOME", "CALLER", "USER", "TOKEN-SCOPE", "API-TOKEN", "DELEGATION", "FINISHED", "ERROR", "STATEMENT"} {
		if !strings.Contains(out, header) {
			t.Errorf("missing header %q\n%s", header, out)
		}
	}
	okRow := strings.Join(rowFields(t, out, sqlOKID), " ")
	for _, want := range []string{sqlUserID, "read_only", sqlTokenID, sqlDelegationID, "SELECT premium FROM bordereau_view"} {
		if !strings.Contains(okRow, want) {
			t.Errorf("ok row missing %q: %s", want, okRow)
		}
	}
	runningRow := rowFields(t, out, sqlRunningID)
	nulls := 0
	for _, field := range runningRow {
		if field == "-" {
			nulls++
		}
	}
	if nulls != 9 {
		t.Errorf("running row should print - for each of its 9 nulls, got %d: %v", nulls, runningRow)
	}
	errorLine := sqlStatementLine(t, out, sqlErrorID)
	if !strings.Contains(errorLine, `column "nope" does not exist LINE 1: SELECT nope`) {
		t.Errorf("the error should be on one line: %q", errorLine)
	}
	if !strings.Contains(errorLine, "SELECT nope FROM "+strings.Repeat("x", 83)+"…") ||
		strings.Contains(errorLine, strings.Repeat("x", 84)) {
		t.Errorf("the statement should be on one line, cut at 100 characters: %q", errorLine)
	}
}

func sqlStatementLine(t *testing.T, out, id string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, id) {
			return line
		}
	}
	t.Fatalf("no row for %s in\n%s", id, out)
	return ""
}

func TestGetSQLStatementsFlagsMapToQueryParams(t *testing.T) {
	all := []string{
		"--answer-id", "ans-42", "--destination-id", "destination/3", "--database", "analytics",
		"--user-id", sqlUserID, "--before-id", sqlNextBeforeID, "--limit", "25",
	}
	for name, tc := range map[string]struct {
		args []string
		want url.Values
	}{
		"answer":      {[]string{"--answer-id", "ans-42"}, url.Values{"answer_id": {"ans-42"}}},
		"destination": {[]string{"--destination-id", "3"}, url.Values{"destination_id": {"3"}}},
		"database":    {[]string{"--database", "analytics"}, url.Values{"database_name": {"analytics"}}},
		"user":        {[]string{"--user-id", sqlUserID}, url.Values{"user_id": {sqlUserID}}},
		"before":      {[]string{"--before-id", sqlNextBeforeID}, url.Values{"before_id": {sqlNextBeforeID}}},
		"limit 1":     {[]string{"--limit", "1"}, url.Values{"limit": {"1"}}},
		"limit 200":   {[]string{"--limit", "200"}, url.Values{"limit": {"200"}}},
		"all": {all, url.Values{
			"answer_id": {"ans-42"}, "destination_id": {"3"}, "database_name": {"analytics"},
			"user_id": {sqlUserID}, "before_id": {sqlNextBeforeID}, "limit": {"25"},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newDataReviewGetEnv(t)
			query := servePrivilege(e, sqlStatementsURL, http.StatusOK, []byte(sqlStatementsPage(nil)))
			if _, stderr, err := e.run(t, NewSQLStatementsCommand(), "sql-statements", tc.args...); err != nil {
				t.Fatalf("unexpected error: %v\n%s", err, stderr)
			}
			if query.Encode() != tc.want.Encode() {
				t.Errorf("query = %s, want %s", query.Encode(), tc.want.Encode())
			}
		})
	}
}

func TestGetSQLStatementsRejectsBadFlagsBeforeAnyRequest(t *testing.T) {
	for name, args := range map[string][]string{
		"limit zero":           {"--limit", "0"},
		"limit over 200":       {"--limit", "201"},
		"answer id too long":   {"--answer-id", strings.Repeat("a", 201)},
		"answer id NUL":        {"--answer-id", "a\x00b"},
		"database too long":    {"--database", strings.Repeat("d", 64)},
		"database NUL":         {"--database", "an\x00alytics"},
		"destination zero":     {"--destination-id", "0"},
		"destination invalid":  {"--destination-id", "analytics"},
		"user id not a UUID":   {"--user-id", "alice@example.com"},
		"before id not a UUID": {"--before-id", "42"},
		"unknown column":       {"--columns", "nope"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newDataReviewGetEnv(t)
			_, _, err := e.run(t, NewSQLStatementsCommand(), "sql-statements", args...)
			assertExitCode(t, err, 2)
			assertPrivilegeRequests(t, e)
		})
	}
}

// The length bounds count characters, not bytes.
func TestGetSQLStatementsLabelBoundsCountCharacters(t *testing.T) {
	e := newDataReviewGetEnv(t)
	query := servePrivilege(e, sqlStatementsURL, http.StatusOK, []byte(sqlEmptyPage))
	answer, database := strings.Repeat("é", sql_statements.MaxAnswerIDLength), strings.Repeat("é", sql_statements.MaxDatabaseNameLength)
	if _, stderr, err := e.run(t, NewSQLStatementsCommand(), "sql-statements",
		"--answer-id", answer, "--database", database); err != nil {
		t.Fatalf("unexpected error: %v\n%s", err, stderr)
	}
	if query.Get("answer_id") != answer || query.Get("database_name") != database {
		t.Errorf("query = %v", *query)
	}
}

// A full page carries next_before_id; the page it names can be empty, and
// then carries none.
func TestGetSQLStatementsTwoCursorPages(t *testing.T) {
	e := newDataReviewGetEnv(t)
	var queries []url.Values
	e.mock.RegisterHandler("GET", sqlStatementsURL, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query())
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("before_id") == sqlNextBeforeID {
			_, _ = w.Write([]byte(sqlEmptyPage))
			return
		}
		_, _ = w.Write([]byte(sqlStatementsPage(sqlNextBeforeID)))
	})

	out, stderr, err := e.run(t, NewSQLStatementsCommand(), "sql-statements", "--answer-id", "ans-42", "--limit", "4")
	if err != nil {
		t.Fatalf("page 1: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "--before-id "+sqlNextBeforeID+"\n") {
		t.Errorf("stderr should name the next --before-id, got %q", stderr)
	}
	if strings.Contains(out, "--before-id") {
		t.Errorf("the hint belongs on stderr, not stdout\n%s", out)
	}

	out, stderr, err = e.run(t, NewSQLStatementsCommand(), "sql-statements",
		"--answer-id", "ans-42", "--limit", "4", "--before-id", sqlNextBeforeID)
	if err != nil {
		t.Fatalf("page 2: %v\n%s", err, stderr)
	}
	if out != "" {
		t.Errorf("an empty page prints no table, got %q", out)
	}
	if strings.Contains(stderr, "next page") || !strings.Contains(stderr, "No SQL statements matched") {
		t.Errorf("page 2 should say nothing matched and name no next page: %q", stderr)
	}
	if len(queries) != 2 || queries[0].Has("before_id") || queries[1].Get("before_id") != sqlNextBeforeID ||
		queries[1].Get("answer_id") != "ans-42" || queries[1].Get("limit") != "4" {
		t.Errorf("queries = %v", queries)
	}
}

func TestGetSQLStatementsEmpty(t *testing.T) {
	e := newDataReviewGetEnv(t)
	servePrivilege(e, sqlStatementsURL, http.StatusOK, []byte(sqlEmptyPage))

	for _, format := range []string{"table", "wide"} {
		out, stderr, err := e.run(t, NewSQLStatementsCommand(), "sql-statements", "-o", format)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if out != "" {
			t.Errorf("-o %s: an empty page prints no table, got %q", format, out)
		}
		if !strings.HasPrefix(stderr, "No SQL statements found in org ") {
			t.Errorf("-o %s: stderr = %q", format, stderr)
		}
	}
}

func TestGetSQLStatementsForbiddenKeepsTheServersMessage(t *testing.T) {
	// An external user lacks dataset:data:read and is refused before the
	// route runs; another role naming someone else's --user-id is refused by
	// the route.
	for _, msg := range []string{
		"You don't have access to read data in this table. Please contact your administrator to request access.",
		"You can read only your own statements.",
	} {
		t.Run(msg, func(t *testing.T) {
			e := newDataReviewGetEnv(t)
			servePrivilege(e, sqlStatementsURL, http.StatusForbidden, []byte(`{"detail":{"msg":"`+msg+`"}}`))

			_, _, err := e.run(t, NewSQLStatementsCommand(), "sql-statements", "--user-id", sqlUserID)
			assertExitCode(t, err, 4)
			if !strings.Contains(err.Error(), msg) {
				t.Errorf("error %q lost the server's message", err)
			}
		})
	}
}

// A user who is neither admin nor ops gets only their own rows; qctl prints
// what the server sent and adds no user filter of its own.
func TestGetSQLStatementsPrintsTheRowsTheServerScoped(t *testing.T) {
	e := newDataReviewGetEnv(t)
	own := `{"statements":[` + sqlEntryJSON(sqlOKID) + `],"next_before_id":null}`
	query := servePrivilege(e, sqlStatementsURL, http.StatusOK, []byte(own))

	out, stderr, err := e.run(t, NewSQLStatementsCommand(), "sql-statements", "--database", "analytics", "-o", "wide")
	if err != nil {
		t.Fatalf("unexpected error: %v\n%s", err, stderr)
	}
	if query.Has("user_id") || query.Encode() != "database_name=analytics" {
		t.Errorf("query = %s, want only database_name", query.Encode())
	}
	if !strings.Contains(out, sqlOKID) || !strings.Contains(out, sqlUserID) || strings.Count(out, sqlUserID) != 1 {
		t.Errorf("want exactly the server's one row\n%s", out)
	}
}

// -o json and -o yaml emit the whole page: every entry key, nulls as null,
// and next_before_id whether null or set.
func TestGetSQLStatementsStructuredOutputIsTheWholeLog(t *testing.T) {
	for _, format := range []string{"json", "yaml"} {
		for _, next := range []any{nil, sqlNextBeforeID} {
			e := newDataReviewGetEnv(t)
			body := sqlStatementsPage(next)
			servePrivilege(e, sqlStatementsURL, http.StatusOK, []byte(body))

			out, stderr, err := e.run(t, NewSQLStatementsCommand(), "sql-statements", "-o", format)
			if err != nil {
				t.Fatalf("-o %s: %v", format, err)
			}
			if stderr != "" {
				t.Errorf("-o %s should print nothing on stderr, got %q", format, stderr)
			}
			var got, want map[string]any
			if format == "json" {
				err = json.Unmarshal([]byte(out), &got)
			} else {
				err = yaml.Unmarshal([]byte(out), &got)
			}
			if err != nil {
				t.Fatalf("-o %s does not parse: %v\n%s", format, err, out)
			}
			if err := json.Unmarshal([]byte(body), &want); err != nil {
				t.Fatal(err)
			}
			if gotJSON, wantJSON := sqlNormalize(t, got), sqlNormalize(t, want); gotJSON != wantJSON {
				t.Errorf("-o %s is not the wire log\n got: %s\nwant: %s", format, gotJSON, wantJSON)
			}
			if _, ok := got["next_before_id"]; !ok {
				t.Errorf("-o %s dropped next_before_id\n%s", format, out)
			}
			first := got["statements"].([]any)[0].(map[string]any)
			for _, key := range []string{"duration_ms", "row_count", "error", "token_scope", "api_token_id", "delegation_id", "caller", "answer_id", "finished_at"} {
				if value, ok := first[key]; !ok || value != nil {
					t.Errorf("-o %s: running entry %s = %v (present %v), want null", format, key, value, ok)
				}
			}
		}
	}
}

// sqlNormalize re-encodes a decoded document as JSON with every timestamp
// in the form the wire sent it, so YAML's time values compare like JSON's.
func sqlNormalize(t *testing.T, doc map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	normalized, _ := json.Marshal(back)
	return string(normalized)
}

// ANSWER, CALLER and DATABASE are sender-supplied text: a line break in one
// must not start a new table row.
func TestGetSQLStatementsPutsSenderTextOnOneLine(t *testing.T) {
	e := newDataReviewGetEnv(t)
	entry := strings.NewReplacer(
		`"caller":null`, `"caller":"agent\n`+sqlOKID+` ok fake row"`,
		`"answer_id":null`, `"answer_id":"ans\r\n\u2028two"`,
		`"database_name":"analytics"`, `"database_name":"ana\tlytics\nx"`,
	).Replace(sqlEntryJSON(sqlRunningID))
	servePrivilege(e, sqlStatementsURL, http.StatusOK, []byte(`{"statements":[`+entry+`],"next_before_id":null}`))

	for _, format := range []string{"table", "wide"} {
		out, stderr, err := e.run(t, NewSQLStatementsCommand(), "sql-statements", "-o", format)
		if err != nil {
			t.Fatalf("-o %s: %v\n%s", format, err, stderr)
		}
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, sqlOKID) && !strings.Contains(l, sqlRunningID) {
				t.Errorf("-o %s: the caller's line break started a fake row\n%s", format, out)
			}
		}
		line := sqlStatementLine(t, out, sqlRunningID)
		for _, want := range []string{"agent " + sqlOKID[:8], "ans two", "ana lytics x"} {
			if !strings.Contains(line, want) {
				t.Errorf("-o %s: row should hold %q on one line: %q", format, want, line)
			}
		}
	}
}
