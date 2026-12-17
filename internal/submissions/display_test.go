package submissions

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/pkg/timeutil"
)

func TestCountsLine(t *testing.T) {
	for _, tc := range []struct {
		name   string
		counts Counts
		want   string
	}{
		{"zero total", Counts{}, "0 intakes"},
		{"one intake", Counts{Clean: 1, Total: 1}, "1 intake: 1 clean"},
		{"board order, zeros left out", Counts{Waived: 1, Late: 2, Received: 3, Total: 6}, "6 intakes: 2 late, 3 received, 1 waived"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := CountsLine(tc.counts); got != tc.want {
				t.Errorf("CountsLine = %q, want %q", got, tc.want)
			}
		})
	}
}

// REASON is a waiver's reason, and - for a row with no declaration or a
// declaration without one.
func TestRowsReason(t *testing.T) {
	reason, blank := "Broker closed for the month", ""
	rows := Rows([]Row{
		{BoardStatus: api.SubmissionBoardStatusExpected},
		{BoardStatus: api.SubmissionBoardStatusWaived, Declaration: &api.SubmissionBoardDeclarationSchema{
			Kind: api.SubmissionDeclarationKindWaived, Reason: &reason}},
		{BoardStatus: api.SubmissionBoardStatusNil, Declaration: &api.SubmissionBoardDeclarationSchema{
			Kind: api.SubmissionDeclarationKindNil}},
		{BoardStatus: api.SubmissionBoardStatusWaived, Declaration: &api.SubmissionBoardDeclarationSchema{
			Kind: api.SubmissionDeclarationKindWaived, Reason: &blank}},
	})
	for i, want := range []string{none, reason, none, none} {
		if rows[i].Reason != want {
			t.Errorf("row %d Reason = %q, want %q", i, rows[i].Reason, want)
		}
	}
}

func TestRowsTimes(t *testing.T) {
	reminded := time.Now().Add(-49 * time.Hour)
	declared := time.Now().Add(-73 * time.Hour)
	rows := Rows([]Row{
		{BoardStatus: api.SubmissionBoardStatusLate, LastRemindedAt: &reminded},
		{BoardStatus: api.SubmissionBoardStatusWaived, Declaration: &api.SubmissionBoardDeclarationSchema{
			Kind: api.SubmissionDeclarationKindWaived, DeclaredAt: declared, DeclaredByName: "Ann Lee"}},
	})
	if got, want := rows[0].LastReminded, timeutil.FormatRelative(reminded); got != want || got == "" {
		t.Errorf("LastReminded = %q, want %q", got, want)
	}
	if rows[0].DeclaredAt != none || rows[0].DeclaredBy != none {
		t.Errorf("DeclaredAt, DeclaredBy with no declaration = %q, %q, want %q", rows[0].DeclaredAt, rows[0].DeclaredBy, none)
	}
	if rows[1].LastReminded != none {
		t.Errorf("LastReminded with none sent = %q, want %q", rows[1].LastReminded, none)
	}
	if got, want := rows[1].DeclaredAt, timeutil.FormatRelative(declared); got != want || got == "" {
		t.Errorf("DeclaredAt = %q, want %q", got, want)
	}
	if got := rows[1].DeclaredBy; got != "Ann Lee" {
		t.Errorf("DeclaredBy = %q, want %q", got, "Ann Lee")
	}
}

// IntakeRows marks only the default period, and SeriesRows carries every
// field the two row types share.
func TestIntakeRows(t *testing.T) {
	late := 4
	rows := IntakeRows([]IntakeRow{
		{PeriodKey: "2026-11", BoardStatus: api.SubmissionBoardStatusExpected},
		{PeriodKey: "2026-10", BoardStatus: api.SubmissionBoardStatusLate, DaysLate: &late, IsDefaultPeriod: true,
			ChangeProposalsAwaitingReview: 2, SenderNotesAwaitingReview: 1},
	})
	if rows[0].Default != "" || rows[1].Default != "*" {
		t.Errorf("Default = %q, %q, want \"\", \"*\"", rows[0].Default, rows[1].Default)
	}
	if rows[1].PeriodKey != "2026-10" || rows[1].DaysLate != "4" || rows[1].Proposals != 2 || rows[1].SenderNotes != 1 {
		t.Errorf("row 1 = %+v, want the late 2026-10 period with 2 proposals and 1 note", rows[1])
	}
}

// Every field of a series row has a same-named field of the same type on an
// intake row, so SeriesRows copies all of them; a regen that breaks that
// panics here, not on a user's board.
func TestSeriesRowsCopiesEveryField(t *testing.T) {
	var in IntakeRow
	src := reflect.ValueOf(&in).Elem()
	for i := range src.NumField() {
		f := src.Field(i)
		switch f.Kind() {
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Int:
			f.SetInt(int64(i + 1))
		case reflect.String:
			f.SetString(src.Type().Field(i).Name)
		case reflect.Ptr:
			f.Set(reflect.New(f.Type().Elem()))
		}
	}
	in.PeriodStart = openapi_types.Date{Time: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)}
	out := SeriesRows([]IntakeRow{in})[0]
	dst := reflect.ValueOf(out)
	for i := range dst.NumField() {
		name := dst.Type().Field(i).Name
		if !reflect.DeepEqual(dst.Field(i).Interface(), src.FieldByName(name).Interface()) {
			t.Errorf("SeriesRows dropped %s: got %v, want %v", name, dst.Field(i).Interface(), src.FieldByName(name).Interface())
		}
	}
}

// An on_hold or received_not_loaded row names its unloaded file; any other
// row names its newest file, even when an unloaded one is attached.
func TestRowsFile(t *testing.T) {
	unloaded := &api.SubmissionBoardNotLoadedFileSchema{StoredItemID: 2, FileName: "held.csv"}
	latest := &api.SubmissionBoardFileSchema{StoredItemID: 1, FileName: "latest.csv"}
	for _, tc := range []struct {
		status api.SubmissionBoardStatus
		want   string
	}{
		{api.SubmissionBoardStatusOnHold, "held.csv"},
		{api.SubmissionBoardStatusReceivedNotLoaded, "held.csv"},
		{api.SubmissionBoardStatusReceived, "latest.csv"},
	} {
		row := Rows([]Row{{BoardStatus: tc.status, NotLoadedFile: unloaded, LatestFile: latest}})[0]
		if row.File != tc.want {
			t.Errorf("%s: File = %q, want %q", tc.status, row.File, tc.want)
		}
	}
	if row := Rows([]Row{{BoardStatus: api.SubmissionBoardStatusExpected}})[0]; row.File != none || row.FileID != none {
		t.Errorf("no file: File %q, FileID %q", row.File, row.FileID)
	}
}

// A row on hold for a file waiting for its period names that file, its alert
// and its hold reason, over any other file that has not loaded.
func TestRowsWaitingFile(t *testing.T) {
	alert, other := 77, 66
	waiting := &api.SubmissionBoardNotLoadedFileSchema{StoredItemID: 3, FileName: "which-month.csv",
		AlertItemID: &alert, IsOnHold: true, HoldReasons: []string{"waiting_for_period"}}
	notLoaded := &api.SubmissionBoardNotLoadedFileSchema{StoredItemID: 2, FileName: "held.csv", AlertItemID: &other}
	for _, tc := range []struct {
		name string
		row  Row
	}{
		{"expected", Row{BoardStatus: api.SubmissionBoardStatusOnHold, Status: api.SubmissionStatusExpected,
			WaitingFile: waiting}},
		{"received_not_loaded", Row{BoardStatus: api.SubmissionBoardStatusOnHold,
			Status: api.SubmissionStatusReceivedNotLoaded, WaitingFile: waiting, NotLoadedFile: notLoaded}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := Rows([]Row{tc.row})[0]
			got := []string{row.File, row.FileID, row.AlertID, row.HoldReasons}
			want := []string{"which-month.csv", "3", "77", "waiting_for_period"}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("file, id, alert, hold reasons = %v, want %v", got, want)
			}
			if ids := AlertIDs([]Row{tc.row}); !reflect.DeepEqual(ids, []int{77}) {
				t.Errorf("AlertIDs = %v, want [77]", ids)
			}
		})
	}
}

func TestRenderBoardHeaderUnlocked(t *testing.T) {
	day := openapi_types.Date{Time: time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)}
	var out bytes.Buffer
	RenderBoardHeader(&out, &Board{SeriesName: "S", Frequency: api.Monthly, PeriodKey: "2026-09",
		PeriodStart: day, PeriodEnd: day, BrokerDue: day, MgaDeadline: day})
	if strings.Contains(out.String(), "locked") || !strings.Contains(out.String(), "Period:        2026-09 (2026-09-30 to 2026-09-30)\n") {
		t.Errorf("header:\n%s", out.String())
	}
}

func TestStatusLine(t *testing.T) {
	start := openapi_types.Date{Time: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)}
	end := openapi_types.Date{Time: time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)}
	declared := time.Now().Add(-3 * time.Hour)
	table := 314
	for _, tc := range []struct {
		name   string
		status PeriodStatus
		want   string
	}{
		{"waived, locked", PeriodStatus{
			DataSourceModelID: 42, PeriodKey: "2026-09", PeriodStart: start, PeriodEnd: end,
			Status: api.SubmissionStatusWaived, DatasetID: &table, IsLocked: true,
			Declaration: &api.SubmissionDeclarationSchema{Kind: api.SubmissionDeclarationKindWaived, DeclaredAt: declared},
		}, `cloud-source/42 period "2026-09" (2026-09-01 to 2026-09-30): waived, declared ` +
			timeutil.FormatRelative(declared) + ", table 314, locked"},
		{"not loaded, no table", PeriodStatus{
			DataSourceModelID: 42, PeriodKey: "2026-09", PeriodStart: start, PeriodEnd: end,
			Status:        api.SubmissionStatusReceivedNotLoaded,
			NotLoadedFile: &api.SubmissionNotLoadedFileSchema{FileName: "bdx\x1b.csv"},
		}, `cloud-source/42 period "2026-09" (2026-09-01 to 2026-09-30): received_not_loaded, file "bdx\\x1b.csv" not loaded, no table`},
		{"waiting for its period", PeriodStatus{
			DataSourceModelID: 42, PeriodKey: "2026-09", PeriodStart: start, PeriodEnd: end,
			Status: api.SubmissionStatusExpected, DatasetID: &table,
			WaitingFile: &api.SubmissionNotLoadedFileSchema{FileName: "which-month.csv"},
		}, `cloud-source/42 period "2026-09" (2026-09-01 to 2026-09-30): expected, file "which-month.csv" waiting for its period, table 314`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := StatusLine(&tc.status); got != tc.want {
				t.Errorf("StatusLine =\n%q\nwant\n%q", got, tc.want)
			}
		})
	}
}

// WAITING-ON and SENDER-ASKED come from the unloaded file, CHANNEL and SENDER
// from the file FILE names, and the REPORT-* columns from the row's target.
func TestRowsWaitingOnSenderAndReport(t *testing.T) {
	asked := time.Now().Add(-26 * time.Hour)
	sent := time.Now().Add(-5 * time.Hour)
	email, portal := api.SubmissionChannelEmail, api.SubmissionChannelPortal
	notSent := api.IssuesReportSendReasonNothingNew
	refused := api.BrokerReportRefusalNothingNew
	var unsendable api.SubmissionIssuesReportTargetSchema_RecipientRefusal
	if err := unsendable.FromFileReportUnsendable(api.FileReportUnsendableRepliesSuppressed); err != nil {
		t.Fatal(err)
	}
	held := &api.SubmissionBoardNotLoadedFileSchema{StoredItemID: 2, FileName: "held.csv", Channel: &email,
		Sender: &api.UserInfoTinySchema{Email: "ann@broker.example"}, WaitingOn: api.Broker,
		SenderAsk: &api.FileProgressSenderAskSchema{AskedAt: asked}}
	latest := &api.SubmissionBoardFileSchema{StoredItemID: 1, FileName: "latest.csv", Channel: &portal}
	rows := Rows([]Row{
		{BoardStatus: api.SubmissionBoardStatusOnHold, NotLoadedFile: held, LatestFile: latest},
		{BoardStatus: api.SubmissionBoardStatusReceived, NotLoadedFile: held, LatestFile: latest,
			IssuesReportSentAt: &sent, IssuesReportWaitingReason: &notSent,
			IssuesReportTarget: &api.SubmissionIssuesReportTargetSchema{StoredItemID: 1, BrokerFixableRowCount: 4,
				Recipient: &api.UserInfoTinySchema{Email: "joe@broker.example"}, ReportRefusal: &refused,
				RecipientRefusal: unsendable}},
		{BoardStatus: api.SubmissionBoardStatusExpected},
	})
	cols := func(r RowDisplay) []string {
		return []string{r.WaitingOn, r.SenderAsked, r.Channel, r.Sender, r.IssuesReportSent, r.IssuesReportWaiting,
			r.ReportFileID, r.ReportRecipient, r.ReportRefusal, r.RecipientRefusal, r.BrokerFixableRows}
	}
	askedText, sentText := timeutil.FormatRelative(asked), timeutil.FormatRelative(sent)
	for i, want := range [][]string{
		{"broker", askedText, "email", "ann@broker.example", none, none, none, none, none, none, none},
		{"broker", askedText, "portal", none, sentText, "nothing_new", "1", "joe@broker.example", "nothing_new",
			"replies_suppressed", "4"},
		{none, none, none, none, none, none, none, none, none, none, none},
	} {
		if got := cols(rows[i]); !reflect.DeepEqual(got, want) {
			t.Errorf("row %d = %v, want %v", i, got, want)
		}
	}
}

// LOADED-FILE and LOADED-FILE-ID come from the row's loaded file whatever
// FILE names, and are "-" while it is null.
func TestRowsLoadedFile(t *testing.T) {
	held := &api.SubmissionBoardNotLoadedFileSchema{StoredItemID: 2, FileName: "held.csv"}
	rows := Rows([]Row{
		{BoardStatus: api.SubmissionBoardStatusReceived, PendingFile: held,
			LatestFile: &api.SubmissionBoardFileSchema{StoredItemID: 2, FileName: "held.csv"},
			LoadedFile: &api.SubmissionBoardFileSchema{StoredItemID: 1, FileName: "loaded.csv"}},
		{BoardStatus: api.SubmissionBoardStatusOnHold, NotLoadedFile: held,
			LatestFile: &api.SubmissionBoardFileSchema{StoredItemID: 2, FileName: "held.csv"}},
	})
	for i, want := range [][]string{{"held.csv", "2", "loaded.csv", "1"}, {"held.csv", "2", none, none}} {
		if got := []string{rows[i].File, rows[i].FileID, rows[i].LoadedFile, rows[i].LoadedFileID}; !reflect.DeepEqual(got, want) {
			t.Errorf("row %d file, id, loaded file, id = %v, want %v", i, got, want)
		}
	}
}

// A target whose recipient refusal is null leaves RECIPIENT-REFUSAL "-".
func TestRowsNullRecipientRefusal(t *testing.T) {
	var target api.SubmissionIssuesReportTargetSchema
	if err := json.Unmarshal([]byte(`{"stored_item_id":5,"file_name":"f.csv","broker_fixable_row_count":0,
		"recipient":null,"recipient_refusal":null,"report_refusal":null}`), &target); err != nil {
		t.Fatal(err)
	}
	row := Rows([]Row{{IssuesReportTarget: &target}})[0]
	if row.RecipientRefusal != none || row.ReportRecipient != none || row.BrokerFixableRows != "0" {
		t.Errorf("recipient refusal %q, recipient %q, fixable %q", row.RecipientRefusal, row.ReportRecipient, row.BrokerFixableRows)
	}
}

// Open files and files waiting for their period are merged oldest first,
// then split on whether they wait on the caller.
func TestNeedsYou(t *testing.T) {
	at := func(day int) time.Time { return time.Date(2026, 10, day, 0, 0, 0, 0, time.UTC) }
	b := &Board{
		OpenFiles: []api.SubmissionOpenFileSchema{
			{StoredItemID: 3, FileName: "c.csv", BrokerName: "Cove", PeriodKey: "2026-10", CreatedAt: at(3), WaitingOn: api.You},
			{StoredItemID: 4, FileName: "d.csv", BrokerName: "Dune", PeriodKey: "2026-10", CreatedAt: at(4), WaitingOn: api.Qluster},
		},
		FilesWaitingForPeriod: []api.SubmissionWaitingFileSchema{
			{StoredItemID: 1, FileName: "a.csv", BrokerName: "Acme", CreatedAt: at(1), WaitingOn: api.You},
			{StoredItemID: 2, FileName: "b.csv", BrokerName: "Bolt", CreatedAt: at(2), WaitingOn: api.Broker},
		},
	}
	mine, others := NeedsYou(b)
	ids := func(files []NeedsYouFile) (out []int) {
		for _, f := range files {
			out = append(out, f.StoredItemID)
		}
		return out
	}
	if !reflect.DeepEqual(ids(mine), []int{1, 3}) || !reflect.DeepEqual(ids(others), []int{2, 4}) {
		t.Fatalf("mine %v, others %v", ids(mine), ids(others))
	}
	if got, want := NeedsYouLine(mine, others),
		`2 files need you, oldest file/1 "a.csv" (Acme, waiting for its period); 2 files wait on a broker or Qluster`; got != want {
		t.Errorf("NeedsYouLine = %q, want %q", got, want)
	}
	if got, want := NeedsYouLine(mine[1:], nil), `1 file needs you, oldest file/3 "c.csv" (Cove, 2026-10)`; got != want {
		t.Errorf("NeedsYouLine = %q, want %q", got, want)
	}
	if got := NeedsYouLine(nil, nil); got != "" {
		t.Errorf("NeedsYouLine with no files = %q", got)
	}
}

func TestProposalsLine(t *testing.T) {
	for n, want := range map[int]string{
		0: "", 1: "1 change proposal awaits your review on this series", 3: "3 change proposals await your review on this series",
	} {
		if got := ProposalsLine(&Board{ChangeProposalsAwaitingReview: n}); got != want {
			t.Errorf("ProposalsLine(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestDeliverableLines(t *testing.T) {
	day := func(d int) openapi_types.Date {
		return openapi_types.Date{Time: time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC)}
	}
	run, signed, reissue, rendered := 31, time.Now().Add(-50*time.Hour), 35, 40
	board := &Board{Deliverables: []api.SubmissionBoardDeliverableSchema{
		{Name: "Pack", ReceiverLabel: "Lloyd's", State: api.DeliverableDueStateAtRisk, Due: day(5), AtRisk: day(1)},
		{Name: "Bdx\x1b", State: api.DeliverableDueStateSignedOff, Due: day(5), AtRisk: day(1),
			SignedOffRunID: &run, SignedOffAt: &signed, CurrentRunID: &run},
		{Name: "Reissue", State: api.DeliverableDueStateSignedOff, Due: day(5), AtRisk: day(1),
			SignedOffRunID: &run, CurrentRunID: &reissue},
		{Name: "Claims", State: api.DeliverableDueStateUpcoming, Due: day(5), AtRisk: day(1),
			CurrentRunID: &rendered, ReadyForMySignOff: true},
	}}
	want := []string{
		`Deliverable "Pack" to Lloyd's: at_risk, due 2026-12-05, at risk from 2026-12-01`,
		`Deliverable "Bdx\\x1b": signed_off, due 2026-12-05, at risk from 2026-12-01, run 31 signed off ` +
			timeutil.FormatRelative(signed),
		`Deliverable "Reissue": signed_off, due 2026-12-05, at risk from 2026-12-01, run 31 signed off, current run 35`,
		`Deliverable "Claims": upcoming, due 2026-12-05, at risk from 2026-12-01, current run 40 ready for your sign-off`,
	}
	if got := DeliverableLines(board); !reflect.DeepEqual(got, want) {
		t.Errorf("DeliverableLines =\n%q\nwant\n%q", got, want)
	}
	if d := ReadyForSignOff(board); d == nil || d.Name != "Claims" {
		t.Errorf("ReadyForSignOff = %+v, want the Claims deliverable", d)
	}
	if d := ReadyForSignOff(&Board{Deliverables: board.Deliverables[:3]}); d != nil {
		t.Errorf("ReadyForSignOff with none ready = %+v, want nil", d)
	}
}

func TestAwaitingReviewLine(t *testing.T) {
	for _, tc := range []struct {
		proposals, notes int
		want             string
	}{
		{0, 0, ""},
		{1, 0, "1 change proposal awaits your review on X"},
		{0, 1, "1 sender note awaits your review on X"},
		{0, 3, "3 sender notes await your review on X"},
		{2, 1, "2 change proposals and 1 sender note await your review on X"},
	} {
		if got := AwaitingReviewLine(tc.proposals, tc.notes, "X"); got != tc.want {
			t.Errorf("AwaitingReviewLine(%d, %d) = %q, want %q", tc.proposals, tc.notes, got, tc.want)
		}
	}
	p, n := AwaitingReviewCounts([]Row{
		{ChangeProposalsAwaitingReview: 2}, {SenderNotesAwaitingReview: 3}, {ChangeProposalsAwaitingReview: 1, SenderNotesAwaitingReview: 1},
	})
	if p != 3 || n != 4 {
		t.Errorf("AwaitingReviewCounts = %d, %d, want 3, 4", p, n)
	}
}

// AwaitingReviewCommand opens the oldest first_awaiting_review across rows,
// by its kind.
func TestAwaitingReviewCommand(t *testing.T) {
	proposal, thread := uuid.MustParse("11111111-1111-1111-1111-111111111111"), uuid.MustParse("22222222-2222-2222-2222-222222222222")
	older, newer := time.Now().Add(-48*time.Hour), time.Now().Add(-time.Hour)
	note := &api.SubmissionAwaitingAnswerSchema{Kind: api.SubmissionAwaitingAnswerSchemaKindNote, CommentThreadID: &thread, CreatedAt: older}
	prop := &api.SubmissionAwaitingAnswerSchema{Kind: api.SubmissionAwaitingAnswerSchemaKindChangeProposal, ChangeProposalID: &proposal, CreatedAt: newer}
	for _, tc := range []struct {
		name string
		rows []Row
		want string
	}{
		{"none", []Row{{}}, ""},
		{"the older note wins", []Row{{FirstAwaitingReview: prop}, {}, {FirstAwaitingReview: note}},
			"qctl get sender-notes"},
		{"a proposal alone", []Row{{FirstAwaitingReview: prop}}, "qctl describe change-proposal " + proposal.String()},
		{"a note without its thread", []Row{{FirstAwaitingReview: &api.SubmissionAwaitingAnswerSchema{
			Kind: api.SubmissionAwaitingAnswerSchemaKindNote, CreatedAt: older}}}, "qctl get sender-notes"},
	} {
		if got := AwaitingReviewCommand(tc.rows); got != tc.want {
			t.Errorf("%s: AwaitingReviewCommand = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// ReportToSend skips a row with no target, a target that is not its loaded
// file, no rows the broker can fix, a refusal, a report already sent, or a
// send waiting for the rule approval.
func TestReportToSend(t *testing.T) {
	sent := time.Now()
	refused := api.BrokerReportRefusalNothingNew
	approval := api.IssuesReportSendReasonApprovalRequired
	other := api.IssuesReportSendReasonError
	var unsendable api.SubmissionIssuesReportTargetSchema_RecipientRefusal
	if err := unsendable.FromFileReportUnsendable(api.FileReportUnsendableNoUploader); err != nil {
		t.Fatal(err)
	}
	target := func(id, fixable int) *api.SubmissionIssuesReportTargetSchema {
		return &api.SubmissionIssuesReportTargetSchema{StoredItemID: id, BrokerFixableRowCount: fixable}
	}
	withRefusal := target(3, 2)
	withRefusal.ReportRefusal = &refused
	withRecipientRefusal := target(4, 2)
	withRecipientRefusal.RecipientRefusal = unsendable
	loaded := func(id int) *api.SubmissionBoardFileSchema {
		return &api.SubmissionBoardFileSchema{StoredItemID: id}
	}
	rows := []Row{
		{},
		{IssuesReportTarget: target(9, 2)},
		{IssuesReportTarget: target(10, 2), LoadedFile: loaded(11)},
		{IssuesReportTarget: target(2, 0), LoadedFile: loaded(2)},
		{IssuesReportTarget: withRefusal, LoadedFile: loaded(3)},
		{IssuesReportTarget: withRecipientRefusal, LoadedFile: loaded(4)},
		{IssuesReportTarget: target(5, 2), LoadedFile: loaded(5), IssuesReportSentAt: &sent},
		{IssuesReportTarget: target(6, 2), LoadedFile: loaded(6), IssuesReportWaitingReason: &approval},
		{IssuesReportTarget: target(7, 2), LoadedFile: loaded(7), IssuesReportWaitingReason: &other},
		{IssuesReportTarget: target(8, 2), LoadedFile: loaded(8)},
	}
	if got := ReportToSend(rows); got == nil || got.StoredItemID != 7 {
		t.Errorf("ReportToSend = %+v, want target 7", got)
	}
	if got := ReportToSend(rows[:8]); got != nil {
		t.Errorf("ReportToSend = %+v, want nil", got)
	}
}
