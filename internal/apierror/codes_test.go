package apierror

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qlustered/qctl/internal/api"
	qerrors "github.com/qlustered/qctl/internal/errors"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/error-code-outcomes.txt")

const goldenPath = "testdata/error-code-outcomes.txt"

// TestEveryErrorCodeHasARecordedOutcome is the ticket's first acceptance
// criterion. Passthrough is the default, so a new backend code needs no code
// change to render sensibly — but it must not slip in unnoticed either. The
// golden file is the record: regenerating it puts the new code in a reviewable
// diff next to the outcome it silently received. A third column, "hint", marks
// the codes whose Classification carries a Hint, so adding or dropping one is
// a reviewed diff too.
//
// Regenerate with:
//
//	go test ./internal/apierror -run TestEveryErrorCodeHasARecordedOutcome -update
func TestEveryErrorCodeHasARecordedOutcome(t *testing.T) {
	var b strings.Builder
	for _, code := range api.ErrorCodes {
		class := Classify(code)
		fmt.Fprintf(&b, "%s\t%s", code, class.Outcome)
		if class.Hint != nil {
			b.WriteString("\thint")
		}
		b.WriteString("\n")
	}
	got := b.String()

	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
			t.Fatalf("mkdir testdata: %v", err)
		}
		if err := os.WriteFile(goldenPath, []byte(got), 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
		return
	}

	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden (regenerate with -update): %v", err)
	}
	if got != string(want) {
		t.Errorf("error-code outcomes changed.\n--- want (%s)\n%s\n--- got\n%s\n"+
			"If the backend added or renamed a code, confirm the new outcome is "+
			"right, then regenerate with:\n"+
			"  go test ./internal/apierror -run TestEveryErrorCodeHasARecordedOutcome -update",
			goldenPath, want, got)
	}
}

// TestClassifiedCodesExistInTheCatalog catches the other direction: a
// hand-written entry for a code the backend no longer sends is dead weight
// that the golden file cannot see, because the golden is built by walking the
// catalog.
func TestClassifiedCodesExistInTheCatalog(t *testing.T) {
	catalog := make(map[string]bool, len(api.ErrorCodes))
	for _, c := range api.ErrorCodes {
		catalog[c] = true
	}
	for code := range classifications {
		if !catalog[code] {
			t.Errorf("classifications has %q, which is not in api.ErrorCodes — "+
				"the backend renamed or dropped it", code)
		}
	}
}

// TestEveryReplaceCarriesText guards the one way a Replace entry can be worse
// than Passthrough: suppressing the server's message and printing nothing.
//
// An EmptyState entry that sets Text follows the exact same Format() branch
// as Replace (see parser.go), so it is exposed to the identical defect: Text
// present but blank after trimming would suppress the server's message and
// render nothing in its place. An EmptyState entry that leaves Text empty is
// fine -- Format() falls back to Passthrough for it -- so only a
// non-empty-but-blank Text is an error.
func TestEveryReplaceCarriesText(t *testing.T) {
	for code, c := range classifications {
		if c.Outcome == Replace && strings.TrimSpace(c.Text) == "" {
			t.Errorf("%s is Replace with no replacement text", code)
		}
		if c.Outcome == EmptyState && c.Text != "" && strings.TrimSpace(c.Text) == "" {
			t.Errorf("%s is EmptyState with whitespace-only text", code)
		}
	}
}

func TestClassifyUnknownCodeIsPassthrough(t *testing.T) {
	for _, code := range []string{"", "SOME_CODE_INVENTED_LATER"} {
		if got := Classify(code); got.Outcome != Passthrough {
			t.Errorf("Classify(%q).Outcome = %v, want Passthrough", code, got.Outcome)
		}
	}
}

// DRY_RUN_RATE_LIMIT is Passthrough on purpose, not by accident of the
// default. Replace is reserved for copy written for the React frontend (see
// Outcome's doc comment), and this message is written for a person: "You have
// 3 dry run(s) in progress (limit: 3). Please wait for an existing dry run to
// complete before starting a new one." A Replace could not improve on that
// anyway -- Classification.Text is a fixed string and Format() does not
// interpolate, so it would drop the very counts that make the sentence useful.
//
// This test exists because the golden file cannot carry that reasoning: it is
// regenerated wholesale by -update, so a future regen could flip this code to
// Replace and produce a green, reviewed-looking diff.
func TestDryRunRateLimitIsDeliberatelyPassthrough(t *testing.T) {
	class := Classify("DRY_RUN_RATE_LIMIT")
	if class.Outcome != Passthrough {
		t.Errorf("Classify(DRY_RUN_RATE_LIMIT).Outcome = %s, want passthrough — the backend's own "+
			"sentence carries current_count and max_allowed, and Text cannot "+
			"interpolate them back in", class.Outcome)
	}
	if class.Text != "" {
		t.Errorf("Classify(DRY_RUN_RATE_LIMIT).Text = %q, want empty", class.Text)
	}
}

// Atlas's COMPOSITE_BUILD_STALLED message already tells a terminal user what
// happened and what to do: retry, then contact support if it recurs. Unlike the
// composite codes classified above, it names no frontend tab, menu, or route,
// so replacing it would throw away useful backend context. The command that
// retries comes from its RETRY_BUILD action (actions.go), appended rather than
// substituted.
func TestCompositeBuildStalledIsDeliberatelyPassthrough(t *testing.T) {
	class := Classify("COMPOSITE_BUILD_STALLED")
	if class.Outcome != Passthrough {
		t.Errorf("outcome = %s, want passthrough", class.Outcome)
	}
	if class.Text != "" {
		t.Errorf("replacement text = %q, want none", class.Text)
	}
}

// seriesConflictBody is a 409 detail as atlas's middleware sends it: title
// "Error", the message as msg, and context only when contextJSON is non-empty.
func seriesConflictBody(code, msg, contextJSON string) []byte {
	ctx := ""
	if contextJSON != "" {
		ctx = `,"context":` + contextJSON
	}
	return []byte(fmt.Sprintf(`{"detail":{"msg":%q,"title":"Error","severity":"error","error_code":%q,"error_id":"req-1"%s}}`,
		msg, code, ctx))
}

func formatBody(t *testing.T, body []byte) string {
	t.Helper()
	opErr, err := ParseErrorResponse(body, 409)
	if err != nil {
		t.Fatalf("ParseErrorResponse: %v", err)
	}
	return opErr.Format()
}

func TestPeriodLockedHintNamesUnlockCommand(t *testing.T) {
	msg := "Period '2026-07' is locked. Unlock it before changing its data."
	got := formatBody(t, seriesConflictBody(CodePeriodLocked, msg, ""))
	want := msg + "\n" +
		"(Code: PERIOD_LOCKED, ID: req-1)\n" +
		"Hint: An account with deliverable:admin can run `qctl table-series unlock <series> --period <key> --yes`. " +
		"`qctl get table-series` shows series and period keys; " +
		"`qctl get table-series <series-uuid> --periods` shows lock state (is_locked)."
	if got != want {
		t.Errorf("Format() =\n%s\nwant\n%s", got, want)
	}
}

func TestSubmissionDeclarationHintsNameTheCommandThatHelps(t *testing.T) {
	for _, tt := range []struct{ code, msg, hint string }{
		{"SUBMISSION_PERIOD_NOT_EXPECTED", "The intake is not expected to submit for this period.",
			"`qctl get submission-statuses --cloud-source-id <id>` lists the periods the cloud source is expected for."},
		{"SUBMISSION_ALREADY_DECLARED", "A waiver is already in effect for this period.",
			"A waiver is already in effect for the period; " +
				"`qctl submission-status unwaive --cloud-source-id <id> --period <key>` withdraws it."},
	} {
		t.Run(tt.code, func(t *testing.T) {
			got := formatBody(t, seriesConflictBody(tt.code, tt.msg, ""))
			want := tt.msg + "\n(Code: " + tt.code + ", ID: req-1)\nHint: " + tt.hint
			if got != want {
				t.Errorf("Format() =\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestSeriesDeadlineScheduleInvalidHintNamesWhereTheDaysAreShown(t *testing.T) {
	msg := "The broker due date (60 days after the period ends) falls after the MGA deadline (30 days after the period ends)."
	body := seriesConflictBody("SERIES_DEADLINE_SCHEDULE_INVALID", msg, "")
	got := formatBody(t, body)
	want := msg + "\n(Code: SERIES_DEADLINE_SCHEDULE_INVALID, ID: req-1)\nHint: " + seriesDeadlineScheduleInvalidHint
	if got != want {
		t.Errorf("Format() =\n%s\nwant\n%s", got, want)
	}
	err := HandleHTTPErrorFromBytes(422, body, "patch table series deadline schedule failed")
	if code := qerrors.GetExitCode(err); code != qerrors.ExitBadUsage {
		t.Errorf("exit code = %d, want 2", code)
	}
	if !strings.HasSuffix(err.Error(), "\nHint: "+seriesDeadlineScheduleInvalidHint) {
		t.Errorf("error lacks the hint line:\n%s", err.Error())
	}
}

func TestSeriesReferencedBySourceHintNamesEachSourceFromContext(t *testing.T) {
	msg := "Series 'Monthly' is the series of data source(s) 'Feed A' (id 12), 'Feed B' (id 15). " +
		"A series an undeleted data source references can not be deleted."
	got := formatBody(t, seriesConflictBody(CodeSeriesReferencedBySource, msg,
		`{"data_sources":[{"id":12,"name":"Feed A"},{"id":15,"name":"Feed B"}]}`))
	want := msg + "\n" +
		"(Code: SERIES_REFERENCED_BY_SOURCE, ID: req-1)\n" +
		"Hint: Delete the cloud sources that use this series, then delete the series again:\n" +
		"  qctl delete cloud-source 12 # \"Feed A\"\n" +
		"  qctl delete cloud-source 15 # \"Feed B\""
	if got != want {
		t.Errorf("Format() =\n%s\nwant\n%s", got, want)
	}
}

func TestSeriesReferencedBySourceHintFallsBackWithoutUsableContext(t *testing.T) {
	msg := "Series 'Monthly' is the series of data source(s) 'Feed A' (id 12)."
	want := msg + "\n" +
		"(Code: SERIES_REFERENCED_BY_SOURCE, ID: req-1)\n" +
		"Hint: Delete each cloud source the message names with `qctl delete cloud-source <id>`, " +
		"then delete the series again."
	for name, ctx := range map[string]string{
		"absent":          "",
		"null":            "null",
		"empty object":    `{}`,
		"empty list":      `{"data_sources":[]}`,
		"no ids":          `{"data_sources":[{"name":"Feed A"}]}`,
		"unexpected type": `{"data_sources":"Feed A"}`,
		"not an object":   `"data_sources"`,
	} {
		t.Run(name, func(t *testing.T) {
			if got := formatBody(t, seriesConflictBody(CodeSeriesReferencedBySource, msg, ctx)); got != want {
				t.Errorf("Format() =\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestSeriesSourceFilesHintHandlesMissingAndUnsafeContext(t *testing.T) {
	for name, ctx := range map[string]string{
		"absent": "", "null": "null", "empty": `{}`, "wrong shape": `{"data_sources":"feed"}`,
		"invalid ids": `{"data_sources":[{"id":0,"name":"zero"},{"id":-1,"name":"negative"},{"name":"missing"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			got := formatBody(t, seriesConflictBody("SERIES_SOURCE_FILES_IN_TABLE", "Refused", ctx))
			if !strings.Contains(got, "`qctl describe cloud-source <id>`") || strings.Contains(got, "qctl describe cloud-source 0") {
				t.Errorf("fallback = %s", got)
			}
		})
	}
	got := formatBody(t, seriesConflictBody("SERIES_SOURCE_FILES_IN_TABLE", "Refused",
		`{"data_sources":[{"id":12,"name":"Feed\n\u001b[31m"}]}`))
	if !strings.Contains(got, `qctl describe cloud-source 12 # "Feed\n\x1b[31m"`) || strings.ContainsAny(got, "\x1b\r") {
		t.Errorf("unsafe source name: %q", got)
	}
}

func TestSeriesReferencedByDeliverableHintNamesTheDraftOnlyWayOut(t *testing.T) {
	msg := "Series 'Monthly' is referenced by bindings of Deliverable revision(s): 'Board pack' (release 'r1'). " +
		"A series a deliverable binding references can not be deleted."
	got := formatBody(t, seriesConflictBody("SERIES_REFERENCED_BY_DELIVERABLE", msg, ""))
	want := msg + "\n" +
		"(Code: SERIES_REFERENCED_BY_DELIVERABLE, ID: req-1)\n" +
		"Hint: Only a draft revision can change: remove the series from its sheet and cell bindings, " +
		"or delete the draft with `qctl delete deliverable-revision <deliverable> --release <release>`. " +
		"An enabled or disabled revision's bindings cannot change, so a series it binds cannot be deleted."
	if got != want {
		t.Errorf("Format() =\n%s\nwant\n%s", got, want)
	}
}

func TestCompositeRowDeleteRefusedHintNamesTheUpstreamTable(t *testing.T) {
	msg := "Rows of a composite table cannot be deleted: they are built from its upstream tables. " +
		"Delete the row in the upstream table it comes from; a clean row there is moved to quarantine first."
	body := seriesConflictBody("COMPOSITE_ROW_DELETE_REFUSED", msg, "")
	err := HandleHTTPErrorFromBytes(422, body, "delete rows failed")
	if got := qerrors.GetExitCode(err); got != 2 {
		t.Errorf("exit code = %d, want 2", got)
	}
	want := msg + "\n(Code: COMPOSITE_ROW_DELETE_REFUSED, ID: req-1)\n" +
		"Hint: For an organization-owned linked table, inspect its sources with `qctl get linked-table <table> -o yaml`. " +
		"In the upstream table that supplies the row, move it to quarantine first if it is clean with " +
		"`qctl rows send-to-quarantine <upstream-table> --row-id <upstream-row-id>`, then delete it with " +
		"`qctl rows delete-quarantined <upstream-table> --signature <upstream-signature> --exclude-from-future-uploads=<true|false> --reason <reason>`."
	if got := formatBody(t, body); got != want {
		t.Errorf("Format() =\n%s\nwant\n%s", got, want)
	}
}

func TestRowDeletedHintNamesEachDelete(t *testing.T) {
	msg := "Row ids [12, 13, 14] were deleted."
	body := seriesConflictBody(CodeRowDeleted, msg,
		`{"deleted_row_ids":[{"id":12,"row_delete_id":17},{"id":13,"row_delete_id":null},{"id":14,"row_delete_id":17}]}`)
	err := HandleHTTPErrorFromBytes(409, body, "set cell failed")
	if got := qerrors.GetExitCode(err); got != 2 {
		t.Errorf("exit code = %d, want 2", got)
	}
	want := msg + "\n(Code: ROW_DELETED, ID: req-1)\n" +
		"Hint: The rows are deleted. See who deleted them and why:\n" +
		"  qctl get deleted-rows <table> --delete-id 17  # rows 12, 14\n" +
		"  qctl get data <table> --deleted-rows all  # rows 13, no delete id"
	if got := formatBody(t, body); got != want {
		t.Errorf("Format() =\n%s\nwant\n%s", got, want)
	}
}

func TestRowDeletedHintWithoutContextFallsBack(t *testing.T) {
	msg := "Row ids [12] were deleted."
	want := msg + "\n(Code: ROW_DELETED, ID: req-1)\n" +
		"Hint: The rows are deleted. `qctl get deleted-rows <table>` lists who deleted them and why; " +
		"`qctl get data <table> --deleted-rows all` shows them with their Row State."
	for _, ctx := range []string{"", `{"deleted_row_ids":[]}`} {
		if got := formatBody(t, seriesConflictBody(CodeRowDeleted, msg, ctx)); got != want {
			t.Errorf("context %q: Format() =\n%s\nwant\n%s", ctx, got, want)
		}
	}
}

func TestCleanRowsImmutableHintNamesTheQuarantineRoute(t *testing.T) {
	msg := "Rows in clean data cannot be deleted. Move them to quarantine first " +
		"(POST datasets/42/move-rows-to-quarantine), then delete them there."
	body := seriesConflictBody("CLEAN_ROWS_IMMUTABLE", msg, "")
	err := HandleHTTPErrorFromBytes(422, body, "delete rows failed")
	if got := qerrors.GetExitCode(err); got != 2 {
		t.Errorf("exit code = %d, want 2", got)
	}
	want := msg + "\n" +
		"(Code: CLEAN_ROWS_IMMUTABLE, ID: req-1)\n" +
		"Hint: Send the rows to quarantine with `qctl rows send-to-quarantine <table> --row-id <id>`, " +
		"then delete them with `qctl rows delete-quarantined <table> --signature <signature> --exclude-from-future-uploads=<true|false> --reason <reason>`."
	if got := formatBody(t, body); got != want {
		t.Errorf("Format() =\n%s\nwant\n%s", got, want)
	}
}

// A code with no hint renders exactly as before context was kept, even when
// it carries the same data_sources context SERIES_REFERENCED_BY_SOURCE reads.
func TestCodeWithoutAHintRendersUnchanged(t *testing.T) {
	msg := "The table is the template of data source 'Feed A' (id 12)."
	got := formatBody(t, seriesConflictBody("SERIES_SOURCE_TEMPLATE_TABLE", msg,
		`{"data_sources":[{"id":12,"name":"Feed A"}]}`))
	want := msg + "\n(Code: SERIES_SOURCE_TEMPLATE_TABLE, ID: req-1)"
	if got != want {
		t.Errorf("Format() =\n%s\nwant\n%s", got, want)
	}
}

func TestParseKeepsContextAndDropsANullOne(t *testing.T) {
	for name, tc := range map[string]struct {
		ctx  string
		want string
	}{
		"absent": {"", ""},
		"null":   {"null", ""},
		"object": {`{"data_sources":[{"id":12,"name":"Feed A"}]}`, `{"data_sources":[{"id":12,"name":"Feed A"}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			opErr, err := ParseErrorResponse(seriesConflictBody("SERIES_SOURCE_TEMPLATE_TABLE", "m", tc.ctx), 409)
			if err != nil {
				t.Fatalf("ParseErrorResponse: %v", err)
			}
			if got := string(opErr.Context); got != tc.want {
				t.Errorf("Context = %q, want %q", got, tc.want)
			}
			if tc.want == "" && opErr.Context != nil {
				t.Errorf("Context = %#v, want nil", opErr.Context)
			}
		})
	}
}

// Every hint must say something with no context at all, since a hint is
// rendered whatever the server sent alongside the code.
func TestEveryHintSaysSomethingWithoutContext(t *testing.T) {
	for code, c := range classifications {
		if c.Hint == nil {
			continue
		}
		if got := c.Hint(&OperationalError{ErrorCode: code}); strings.TrimSpace(got) == "" {
			t.Errorf("%s: Hint with no context = %q, want advice", code, got)
		}
	}
}

// The hint rides the same *OperationalError the HTTP layer wraps, so a 409
// carrying one still exits with the contract's code for a 409.
func TestAHintedConflictStillExitsTwo(t *testing.T) {
	body := seriesConflictBody(CodePeriodLocked, "Period '2026-07' is locked. Unlock it before changing its data.", "")
	err := HandleHTTPErrorFromBytes(409, body, "move rows to quarantine failed")
	if got := qerrors.GetExitCode(err); got != 2 {
		t.Errorf("exit code = %d, want 2", got)
	}
	if !strings.Contains(err.Error(), "\nHint: An account with deliverable:admin can run `qctl table-series unlock ") {
		t.Errorf("error lacks the hint line:\n%s", err.Error())
	}
}

func TestTableHasPeriodRulesHintNamesEachRule(t *testing.T) {
	msg := "Table 42 is period '2026-07' of series 'Monthly' and its rule(s) 'in-period' (id 550e8400-e29b-41d4-a716-446655440000) " +
		"check dates against that period. Disable or delete them before the table leaves its series."
	body := seriesConflictBody("TABLE_HAS_PERIOD_RULES", msg,
		`{"dataset_rules":[{"id":"550e8400-e29b-41d4-a716-446655440000","instance_name":"in-period"},{"id":"","instance_name":"no-id"}]}`)
	err := HandleHTTPErrorFromBytes(409, body, "apply failed")
	if got := qerrors.GetExitCode(err); got != 2 {
		t.Errorf("exit code = %d, want 2", got)
	}
	want := msg + "\n(Code: TABLE_HAS_PERIOD_RULES, ID: req-1)\n" +
		"Hint: Disable each rule: apply its TableRule manifest with `spec.state: disabled`, then retry:\n" +
		"  qctl get table-rule 550e8400-e29b-41d4-a716-446655440000 --table-id <table> -o yaml # \"in-period\""
	if got := formatBody(t, body); got != want {
		t.Errorf("Format() =\n%s\nwant\n%s", got, want)
	}
}

func TestTableHasPeriodRulesHintWithoutContextFallsBack(t *testing.T) {
	msg := "Table 42 is period '2026-07' of series 'Monthly' and its rule(s) check dates against that period."
	want := msg + "\n(Code: TABLE_HAS_PERIOD_RULES, ID: req-1)\n" +
		"Hint: Disable each rule: apply its TableRule manifest with `spec.state: disabled`, then retry. " +
		"`qctl get table-rule <id> --table-id <table> -o yaml` writes the manifest of a rule the message names."
	for _, ctx := range []string{"", `{"dataset_rules":[]}`, `{"dataset_rules":"x"}`} {
		if got := formatBody(t, seriesConflictBody("TABLE_HAS_PERIOD_RULES", msg, ctx)); got != want {
			t.Errorf("context %q: Format() =\n%s\nwant\n%s", ctx, got, want)
		}
	}
}

func TestRuleValidationRequiredHintNamesTheValidateCommand(t *testing.T) {
	msg := "Cannot enable Table Rule — its last validation, dry run #9, failed."
	hint := "Hint: Start the validation dry run with `qctl table-rule validate <rule> --table <table> --wait`, then enable the rule once it passes."
	for _, tc := range []struct {
		context string
		hinted  bool
	}{
		{`{"validation_evidence":"none","dry_run_job_id":null}`, true},
		{`{"validation_evidence":"failed","dry_run_job_id":9}`, true},
		{`{"validation_evidence":"stale","dry_run_job_id":9}`, true},
		{`{"validation_evidence":"queued","dry_run_job_id":9}`, false},
		{`{"validation_evidence":"in_flight","dry_run_job_id":9}`, false},
	} {
		want := msg + "\n(Code: RULE_VALIDATION_REQUIRED, ID: req-1)"
		if tc.hinted {
			want += "\n" + hint
		}
		if got := formatBody(t, seriesConflictBody(CodeRuleValidationRequired, msg, tc.context)); got != want {
			t.Errorf("context %q: Format() =\n%s\nwant\n%s", tc.context, got, want)
		}
	}
}

func TestRuleValidationRequiredHintWithoutContextIsConditional(t *testing.T) {
	msg := "Cannot enable Table Rule."
	want := msg + "\n(Code: RULE_VALIDATION_REQUIRED, ID: req-1)\n" +
		"Hint: Unless the rule's validation is already queued or running, start it with " +
		"`qctl table-rule validate <rule> --table <table> --wait`, then enable the rule once it passes."
	for _, ctx := range []string{"", `{"dry_run_job_id":9}`, `{"validation_evidence":7}`} {
		if got := formatBody(t, seriesConflictBody(CodeRuleValidationRequired, msg, ctx)); got != want {
			t.Errorf("context %q: Format() =\n%s\nwant\n%s", ctx, got, want)
		}
	}
}

// atlasErrorBody is an APIError detail as atlas's APIError.to_dict sends it:
// title "Error", the message as msg, and loc and context only when given.
func atlasErrorBody(t *testing.T, code, msg string, loc []string, contextJSON string) []byte {
	t.Helper()
	detail := map[string]any{"msg": msg, "title": "Error", "severity": "error", "error_code": code, "error_id": "req-1"}
	if loc != nil {
		detail["loc"] = loc
	}
	if contextJSON != "" {
		detail["context"] = json.RawMessage(contextJSON)
	}
	body, err := json.Marshal(map[string]any{"detail": detail})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// A read-only token's refusal is about the token, so the advice is a full
// login: no organization-scope note and no role note.
func TestTokenReadOnlyNamesAFullAccessLogin(t *testing.T) {
	setScopeForTest(t, "Qluster-dev", scopeTestSource)
	msg := "This token is read-only: it cannot change anything."
	err := HandleHTTPErrorFromBytes(http.StatusForbidden, atlasErrorBody(t, CodeTokenReadOnly, msg, nil, ""), "apply failed")
	err = FinalizeScopeNote(WithPermissionNote(err, http.StatusForbidden, "create_deliverable"))
	if got := qerrors.GetExitCode(err); got != qerrors.ExitUnauthorized {
		t.Errorf("exit code = %d, want %d", got, qerrors.ExitUnauthorized)
	}
	want := "apply failed: " + msg + "\n(Code: AUTH_ERR_TOKEN_READ_ONLY, ID: req-1)\n" +
		"Hint: This login can only read. A change needs a full-access login: " +
		"ask the user to run `qctl auth login` in their own terminal, then re-run this command."
	if err.Error() != want {
		t.Errorf("error =\n%s\nwant\n%s", err, want)
	}
}

// DELIVERABLE_TABLE_ACCESS_REQUIRED names the table; tableAccessNote supplies
// the grant, and the role note stays off because the role already passed.
func TestDeliverableTableAccessRequiredKeepsTheTableAndTheGrantAdvice(t *testing.T) {
	setScopeForTest(t, "Qluster-dev", scopeTestSource)
	msg := "User is not authorized to access table 42"
	err := HandleHTTPErrorFromBytes(http.StatusForbidden, atlasErrorBody(t, CodeDeliverableTableAccessRequired, msg, nil, ""),
		"create deliverable sheet binding failed")
	err = FinalizeScopeNote(WithPermissionNote(err, http.StatusForbidden, "create_deliverable_sheet_binding"))
	if got := qerrors.GetExitCode(err); got != qerrors.ExitUnauthorized {
		t.Errorf("exit code = %d, want %d", got, qerrors.ExitUnauthorized)
	}
	if Classify(CodeDeliverableTableAccessRequired).Hint != nil {
		t.Errorf("%s has a hint; tableAccessNote already gives the grant", CodeDeliverableTableAccessRequired)
	}
	for _, want := range []string{
		msg + "\n(Code: DELIVERABLE_TABLE_ACCESS_REQUIRED, ID: req-1)",
		"This account has no access to table 42.",
		"qctl share table 42 --to <email from qctl auth me>",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%s", want, err)
		}
	}
	if strings.Contains(err.Error(), "This operation needs") {
		t.Errorf("error carries the role note:\n%s", err)
	}
}

func TestSeriesTableInOtherDatabaseHintSaysWhereTheDatabaseIsShown(t *testing.T) {
	msg := "Table **Orders · Jul 2026** is in another destination or database than the tables of series **Orders**. " +
		"The tables of a series share one database."
	for _, loc := range [][]string{{"body", "dataset_id"}, {"body", "series_id"}, {"body", "series", "dataset_id"}} {
		err := HandleHTTPErrorFromBytes(http.StatusConflict,
			atlasErrorBody(t, "SERIES_TABLE_IN_OTHER_DATABASE", msg, loc, ""), "add table series member failed")
		if got := qerrors.GetExitCode(err); got != qerrors.ExitBadUsage {
			t.Errorf("loc %v: exit code = %d, want %d", loc, got, qerrors.ExitBadUsage)
		}
		want := "add table series member failed: Table Orders · Jul 2026 is in another destination or database than the tables of series Orders. " +
			"The tables of a series share one database.\n" +
			"Field: " + strings.Join(loc[1:], ".") + "\n" +
			"(Code: SERIES_TABLE_IN_OTHER_DATABASE, ID: req-1)\n" +
			"Hint: A table joins a series only in the destination and database of its undeleted tables; their schemas may differ. " +
			"`qctl get table <table> -o yaml` shows a table's spec.destination_id and spec.database_name: " +
			"compare the table with an undeleted table `qctl get table-series <series>` lists."
		if err.Error() != want {
			t.Errorf("loc %v: error =\n%s\nwant\n%s", loc, err, want)
		}
	}
}

// These codes render the server's message, loc and code line with no hint:
// see the deliberately absent list above classifications.
func TestDeliberatelyUnhintedCodesKeepTheServerDetail(t *testing.T) {
	for _, tc := range []struct {
		code, msg   string
		status      int
		loc         []string
		contextJSON string
		exit        int
		want        string
	}{
		{"KEY_COLUMN_NOT_DROPPABLE", "Key column **source** cannot be deleted.", http.StatusConflict,
			[]string{"body", "schema_overrides", "source"}, "", qerrors.ExitBadUsage,
			"Key column source cannot be deleted.\nField: schema_overrides.source\n(Code: KEY_COLUMN_NOT_DROPPABLE, ID: req-1)"},
		{"HELD_FILE_LOADING", "The file is still loading; veto its release once it has loaded.", http.StatusConflict,
			nil, "", qerrors.ExitBadUsage,
			"The file is still loading; veto its release once it has loaded.\n(Code: HELD_FILE_LOADING, ID: req-1)"},
		{"ERR_SQL_SERIES_NOT_READY", "The statement names series whose views cannot be read now. Orders: its views are being rebuilt.",
			http.StatusConflict, nil, `{"series":[{"series_id":"0190bbbb-1111-2222-3333-444444444444","name":"Orders","reason":"its views are being rebuilt"}]}`,
			qerrors.ExitBadUsage,
			"The statement names series whose views cannot be read now. Orders: its views are being rebuilt.\n(Code: ERR_SQL_SERIES_NOT_READY, ID: req-1)"},
		{"ERR_SQL_STATEMENT", "syntax error at or near \"FORM\"\nHINT: Check the FROM clause.", http.StatusBadRequest,
			nil, `{"statement_id":"0190bbbb-1111-2222-3333-444444444444","sqlstate":"42601","position":10,"cancelled_by":null}`,
			qerrors.ExitBadUsage,
			"syntax error at or near \"FORM\"\nHINT: Check the FROM clause.\n(Code: ERR_SQL_STATEMENT, ID: req-1)"},
		{"ERR_SQL_BUSY", "You already run as many SQL statements at once as you may. This one was refused, not queued.",
			http.StatusTooManyRequests, nil, "", qerrors.ExitGenericError,
			"You already run as many SQL statements at once as you may. This one was refused, not queued.\n(Code: ERR_SQL_BUSY, ID: req-1)"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			class := Classify(tc.code)
			if class.Outcome != Passthrough || class.Hint != nil {
				t.Errorf("Classify(%s) = %s, hint %t; want passthrough without a hint", tc.code, class.Outcome, class.Hint != nil)
			}
			err := HandleHTTPErrorFromBytes(tc.status, atlasErrorBody(t, tc.code, tc.msg, tc.loc, tc.contextJSON), "request failed")
			if got := qerrors.GetExitCode(err); got != tc.exit {
				t.Errorf("exit code = %d, want %d", got, tc.exit)
			}
			if want := "request failed: " + tc.want; err.Error() != want {
				t.Errorf("error =\n%s\nwant\n%s", err, want)
			}
		})
	}
}
