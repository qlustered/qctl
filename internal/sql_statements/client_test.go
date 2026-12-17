package sql_statements //nolint:revive // Established package-path style in this repo.

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/client"
	qerrors "github.com/qlustered/qctl/internal/errors"
	"github.com/qlustered/qctl/internal/testutil"
)

const (
	testOrgID = "b2c3d4e5-f6a7-8901-bcde-f23456789012"
	logPath   = "/api/orgs/" + testOrgID + "/sql/statements"
	statement = "SELECT premium FROM bordereau_view WHERE policy_id = 'P-1'"
)

func serveLog(t *testing.T, status int, body any) (*testutil.MockAPIServer, *url.Values) {
	t.Helper()
	mock := testutil.NewMockAPIServer()
	t.Cleanup(mock.Close)
	var query url.Values
	mock.RegisterHandler(http.MethodGet, logPath, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		testutil.RespondJSON(w, status, body)
	})
	return mock, &query
}

func onePage() map[string]any {
	return map[string]any{
		"statements": []map[string]any{{
			"id": "01970000-0000-7000-8000-000000000002", "destination_id": 3, "database_name": "analytics",
			"user_id": "01970000-0000-7000-8000-0000000000aa", "api_token_id": nil, "delegation_id": nil,
			"token_scope": nil, "caller": "agent", "answer_id": "ans-1", "statement": statement,
			"outcome": "ok", "row_count": 4, "duration_ms": 12, "error": "LINE 1: " + statement,
			"started_at": "2026-12-15T10:00:00Z", "finished_at": "2026-12-15T10:00:00.012Z",
		}},
		"next_before_id": nil,
	}
}

func TestListSendsTheFiltersAsQueryParams(t *testing.T) {
	mock, query := serveLog(t, http.StatusOK, onePage())
	answer, database := "ans-1", "analytics"
	destination, limit := 3, 1
	user, before := uuid.MustParse("01970000-0000-7000-8000-0000000000aa"), uuid.MustParse("01970000-0000-7000-8000-000000000009")
	log, err := NewClient(mock.URL(), testOrgID, 0).List(context.Background(), "tok", &ListParams{
		AnswerID: &answer, DatabaseName: &database, DestinationID: &destination,
		UserID: &user, BeforeID: &before, Limit: &limit,
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(log.Statements) != 1 || log.Statements[0].Statement != statement || log.NextBeforeID != nil {
		t.Errorf("log = %+v", log)
	}
	want := url.Values{
		"answer_id": {answer}, "database_name": {database}, "destination_id": {"3"},
		"user_id": {user.String()}, "before_id": {before.String()}, "limit": {"1"},
	}
	if query.Encode() != want.Encode() {
		t.Errorf("query = %s, want %s", query.Encode(), want.Encode())
	}
}

func TestListWithNoParamsSendsNoFilter(t *testing.T) {
	mock, query := serveLog(t, http.StatusOK, onePage())
	if _, err := NewClient(mock.URL(), testOrgID, 0).List(context.Background(), "tok", nil); err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(*query) != 0 {
		t.Errorf("query = %v, want none", *query)
	}
}

func TestListForbiddenKeepsTheServersMessage(t *testing.T) {
	for _, msg := range []string{"You don't have access to read data in this table. Please contact your administrator to request access.", "You can read only your own statements."} {
		mock, _ := serveLog(t, http.StatusForbidden, map[string]any{"detail": map[string]any{"msg": msg}})
		_, err := NewClient(mock.URL(), testOrgID, 0).List(context.Background(), "tok", nil)
		if err == nil {
			t.Fatal("expected an error")
		}
		if got := qerrors.GetExitCode(err); got != qerrors.ExitUnauthorized {
			t.Errorf("exit code = %d, want %d", got, qerrors.ExitUnauthorized)
		}
		if !strings.Contains(err.Error(), msg) {
			t.Errorf("error %q lost the server's message %q", err, msg)
		}
	}
}

// At -v 7 the response body is logged; the statement and error text are
// masked in it.
func TestListVerboseLogMasksTheStatement(t *testing.T) {
	mock, _ := serveLog(t, http.StatusOK, onePage())
	var diag strings.Builder
	ctx := client.WithDiagnosticWriter(context.Background(), &diag)
	log, err := NewClient(mock.URL(), testOrgID, client.VerbosityStructured).List(ctx, "tok", nil)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if log.Statements[0].Statement != statement || *log.Statements[0].Error != "LINE 1: "+statement {
		t.Errorf("the caller's entry was changed: %+v", log.Statements[0])
	}
	if strings.Contains(diag.String(), "bordereau_view") {
		t.Errorf("the verbose log carries the statement text:\n%s", diag.String())
	}
	if !strings.Contains(diag.String(), `"statement":"***"`) || !strings.Contains(diag.String(), `"error":"***"`) ||
		!strings.Contains(diag.String(), "ans-1") {
		t.Errorf("the verbose log should show the body with only the statement and error masked:\n%s", diag.String())
	}
}
