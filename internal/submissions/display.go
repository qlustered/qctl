package submissions

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"
	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/pkg/timeutil"
	"github.com/qlustered/qctl/internal/terminal"
)

// SeriesBoardColumns are the default columns of a series board.
const SeriesBoardColumns = "cloud_source_id,cloud_source,status,broker_due,days_late,files,file,bad_rows,alert_id,waiting_on,last_reminded"

// IntakeBoardColumns are the default columns of an intake board.
const IntakeBoardColumns = "default,period_key,status,broker_due,days_late,files,file,bad_rows,alert_id,waiting_on,last_reminded,is_locked"

// CountsColumns are the default columns of the per-series counts.
const CountsColumns = "series,period_key,broker_due,late,on_hold,received_not_loaded,received,expected,clean,nil,waived,total"

const none = "-"

// RowDisplay is one board row's table row.
type RowDisplay struct {
	Default       string `json:"default"`
	CloudSourceID int    `json:"cloud_source_id"`
	CloudSource   string `json:"cloud_source"`
	PeriodKey     string `json:"period_key"`
	PeriodStart   string `json:"period_start"`
	PeriodEnd     string `json:"period_end"`
	Status        string `json:"status"`
	BrokerDue     string `json:"broker_due"`
	DaysLate      string `json:"days_late"`
	Files         int    `json:"files"`
	File          string `json:"file"`
	FileID        string `json:"file_id"`
	BadRows       string `json:"bad_rows"`
	AlertID       string `json:"alert_id"`
	FixOwner      string `json:"fix_owner"`
	HoldReasons   string `json:"hold_reasons"`
	WaitingOn     string `json:"waiting_on"`
	SenderAsked   string `json:"sender_asked"`
	Channel       string `json:"channel"`
	Sender        string `json:"sender"`
	LastReminded  string `json:"last_reminded"`
	DeclaredAt    string `json:"declared_at"`
	DeclaredBy    string `json:"declared_by"`
	Reason        string `json:"reason"`
	TableID       string `json:"table_id"`
	IsLocked      bool   `json:"is_locked"`
	Proposals     int    `json:"proposals"`
	SenderNotes   int    `json:"sender_notes"`

	LoadedFile          string `json:"loaded_file"`
	LoadedFileID        string `json:"loaded_file_id"`
	IssuesReportSent    string `json:"issues_report_sent"`
	IssuesReportWaiting string `json:"issues_report_waiting"`
	ReportFileID        string `json:"report_file_id"`
	ReportRecipient     string `json:"report_recipient"`
	ReportRefusal       string `json:"report_refusal"`
	RecipientRefusal    string `json:"recipient_refusal"`
	BrokerFixableRows   string `json:"broker_fixable_rows"`
}

// Rows returns one table row per board row, in the given order. FILE is the
// row's unloaded file while the status is on_hold or received_not_loaded,
// else the newest counted file; CHANNEL and SENDER are that file's.
// ALERT-ID, FIX-OWNER, HOLD-REASONS, WAITING-ON and SENDER-ASKED are the
// unloaded file's. LOADED-FILE and LOADED-FILE-ID are the row's loaded file.
// The REPORT-* columns and BROKER-FIXABLE-ROWS are the row's issues report
// target. PROPOSALS and SENDER-NOTES are the row's change proposals and
// sender notes awaiting the caller's review. DEFAULT is empty.
func Rows(items []Row) []RowDisplay {
	rows := make([]RowDisplay, 0, len(items))
	for _, item := range items {
		row := RowDisplay{
			CloudSourceID: item.DataSourceModelID,
			CloudSource:   item.BrokerName,
			PeriodKey:     item.PeriodKey,
			PeriodStart:   dateText(item.PeriodStart),
			PeriodEnd:     dateText(item.PeriodEnd),
			Status:        string(item.BoardStatus),
			BrokerDue:     dateText(item.BrokerDue),
			DaysLate:      intText(item.DaysLate),
			Files:         item.FileCount,
			File:          none,
			FileID:        none,
			BadRows:       intText(item.BadRowCount),
			AlertID:       none,
			FixOwner:      none,
			HoldReasons:   none,
			WaitingOn:     none,
			SenderAsked:   none,
			Channel:       none,
			Sender:        none,
			LastReminded:  orNone(timeutil.FormatRelativePtr(item.LastRemindedAt)),
			DeclaredAt:    none,
			DeclaredBy:    none,
			Reason:        none,
			TableID:       intText(item.DatasetID),
			IsLocked:      item.IsLocked,
			Proposals:     item.ChangeProposalsAwaitingReview,
			SenderNotes:   item.SenderNotesAwaitingReview,

			LoadedFile:          none,
			LoadedFileID:        none,
			IssuesReportSent:    orNone(timeutil.FormatRelativePtr(item.IssuesReportSentAt)),
			IssuesReportWaiting: none,
			ReportFileID:        none,
			ReportRecipient:     none,
			ReportRefusal:       none,
			RecipientRefusal:    none,
			BrokerFixableRows:   none,
		}
		if f, ok := rowFile(item); ok {
			row.File, row.FileID = f.name, strconv.Itoa(f.id)
			if f.channel != nil {
				row.Channel = string(*f.channel)
			}
			row.Sender = userText(f.sender)
		}
		if f := item.LoadedFile; f != nil {
			row.LoadedFile, row.LoadedFileID = f.FileName, strconv.Itoa(f.StoredItemID)
		}
		if r := item.IssuesReportWaitingReason; r != nil {
			row.IssuesReportWaiting = string(*r)
		}
		if t := item.IssuesReportTarget; t != nil {
			row.ReportFileID = strconv.Itoa(t.StoredItemID)
			row.ReportRecipient = userText(t.Recipient)
			if t.ReportRefusal != nil {
				row.ReportRefusal = string(*t.ReportRefusal)
			}
			row.RecipientRefusal = orNone(recipientRefusal(t))
			row.BrokerFixableRows = strconv.Itoa(t.BrokerFixableRowCount)
		}
		if f := unloadedFile(item); f != nil {
			row.AlertID = intText(f.AlertItemID)
			row.WaitingOn = string(f.WaitingOn)
			if f.SenderAsk != nil {
				row.SenderAsked = timeutil.FormatRelative(f.SenderAsk.AskedAt)
			}
			if f.FixOwner != nil {
				row.FixOwner = string(*f.FixOwner)
			}
			if len(f.HoldReasons) > 0 {
				row.HoldReasons = strings.Join(f.HoldReasons, ",")
			}
		}
		if d := item.Declaration; d != nil {
			row.DeclaredAt = timeutil.FormatRelative(d.DeclaredAt)
			row.DeclaredBy = orNone(d.DeclaredByName)
			if r := d.Reason; r != nil && *r != "" {
				row.Reason = *r
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// IntakeRows returns Rows of items, with DEFAULT "*" on the period the server
// shows when none is named.
func IntakeRows(items []IntakeRow) []RowDisplay {
	rows := Rows(SeriesRows(items))
	for i, item := range items {
		if item.IsDefaultPeriod {
			rows[i].Default = "*"
		}
	}
	return rows
}

// SeriesRows returns each of items without is_default_period, in order.
func SeriesRows(items []IntakeRow) []Row {
	rows := make([]Row, len(items))
	for i, item := range items {
		dst, src := reflect.ValueOf(&rows[i]).Elem(), reflect.ValueOf(item)
		for f := range dst.NumField() {
			dst.Field(f).Set(src.FieldByName(dst.Type().Field(f).Name))
		}
	}
	return rows
}

// boardFile is the parts of a board file the FILE, FILE-ID, CHANNEL and
// SENDER columns show.
type boardFile struct {
	name    string
	id      int
	channel *api.SubmissionChannel
	sender  *api.UserInfoTinySchema
}

func rowFile(item Row) (boardFile, bool) {
	unloaded := item.BoardStatus == api.SubmissionBoardStatusOnHold ||
		item.BoardStatus == api.SubmissionBoardStatusReceivedNotLoaded
	if f := unloadedFile(item); unloaded && f != nil {
		return boardFile{f.FileName, f.StoredItemID, f.Channel, f.Sender}, true
	}
	if f := item.LatestFile; f != nil {
		return boardFile{f.FileName, f.StoredItemID, f.Channel, f.Sender}, true
	}
	return boardFile{}, false
}

// userText is u's email, or - for nil.
func userText(u *api.UserInfoTinySchema) string {
	if u == nil || u.Email == "" {
		return none
	}
	return u.Email
}

// recipientRefusal is t's recipient refusal reason, or "" when it is null.
func recipientRefusal(t *api.SubmissionIssuesReportTargetSchema) string {
	raw, err := t.RecipientRefusal.MarshalJSON()
	if err != nil || len(raw) == 0 {
		return ""
	}
	var reason *string
	if json.Unmarshal(raw, &reason) != nil || reason == nil {
		return ""
	}
	return *reason
}

// unloadedFile is item's file waiting for its period, else its file that has
// not loaded, else nil.
func unloadedFile(item Row) *api.SubmissionBoardNotLoadedFileSchema {
	if item.WaitingFile != nil {
		return item.WaitingFile
	}
	return item.NotLoadedFile
}

// CountsDisplay is one series' counts table row.
type CountsDisplay struct {
	SeriesID          string `json:"series_id"`
	Series            string `json:"series"`
	PeriodKey         string `json:"period_key"`
	PeriodStart       string `json:"period_start"`
	PeriodEnd         string `json:"period_end"`
	BrokerDue         string `json:"broker_due"`
	Late              int    `json:"late"`
	OnHold            int    `json:"on_hold"`
	ReceivedNotLoaded int    `json:"received_not_loaded"`
	Received          int    `json:"received"`
	Expected          int    `json:"expected"`
	Clean             int    `json:"clean"`
	Nil               int    `json:"nil"`
	Waived            int    `json:"waived"`
	Total             int    `json:"total"`
}

// CountsRows returns one table row per series, in the given order.
func CountsRows(items []SeriesCounts) []CountsDisplay {
	rows := make([]CountsDisplay, 0, len(items))
	for _, item := range items {
		c := item.Counts
		rows = append(rows, CountsDisplay{
			SeriesID: item.SeriesID.String(), Series: item.SeriesName, PeriodKey: item.PeriodKey,
			PeriodStart: dateText(item.PeriodStart), PeriodEnd: dateText(item.PeriodEnd),
			BrokerDue: dateText(item.BrokerDue),
			Late:      c.Late, OnHold: c.OnHold, ReceivedNotLoaded: c.ReceivedNotLoaded, Received: c.Received,
			Expected: c.Expected, Clean: c.Clean, Nil: c.Nil, Waived: c.Waived, Total: c.Total,
		})
	}
	return rows
}

// RenderBoardHeader writes b's series, period and deadlines as aligned text.
func RenderBoardHeader(out io.Writer, b *Board) {
	line := func(label, value string) {
		fmt.Fprintf(out, "%-14s %s\n", label, terminal.Sanitize(value))
	}
	line("Series:", fmt.Sprintf("%s (%s), %s", b.SeriesName, b.SeriesID, b.Frequency))
	period := fmt.Sprintf("%s (%s to %s)", b.PeriodKey, dateText(b.PeriodStart), dateText(b.PeriodEnd))
	if b.IsLocked {
		period += ", locked"
	}
	line("Period:", period)
	line("Broker due:", dateText(b.BrokerDue))
	line("MGA deadline:", dateText(b.MgaDeadline))
}

// CountsLine is c's total and each nonzero status count, in board order:
// "9 intakes: 2 late, 1 on_hold, 6 clean".
func CountsLine(c Counts) string {
	noun := "intakes"
	if c.Total == 1 {
		noun = "intake"
	}
	var parts []string
	for _, s := range []struct {
		name  api.SubmissionBoardStatus
		count int
	}{
		{api.SubmissionBoardStatusLate, c.Late},
		{api.SubmissionBoardStatusOnHold, c.OnHold},
		{api.SubmissionBoardStatusReceivedNotLoaded, c.ReceivedNotLoaded},
		{api.SubmissionBoardStatusReceived, c.Received},
		{api.SubmissionBoardStatusExpected, c.Expected},
		{api.SubmissionBoardStatusClean, c.Clean},
		{api.SubmissionBoardStatusNil, c.Nil},
		{api.SubmissionBoardStatusWaived, c.Waived},
	} {
		if s.count > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", s.count, s.name))
		}
	}
	text := fmt.Sprintf("%d %s", c.Total, noun)
	if len(parts) > 0 {
		text += ": " + strings.Join(parts, ", ")
	}
	return text
}

// AlertIDs returns the alert stopping each row's unloaded file, in row order,
// without repeats.
func AlertIDs(items []Row) []int {
	var ids []int
	seen := map[int]bool{}
	for _, item := range items {
		if f := unloadedFile(item); f != nil && f.AlertItemID != nil && !seen[*f.AlertItemID] {
			seen[*f.AlertItemID] = true
			ids = append(ids, *f.AlertItemID)
		}
	}
	return ids
}

func dateText(date openapi_types.Date) string {
	return date.Format("2006-01-02")
}

func intText(n *int) string {
	if n == nil {
		return none
	}
	return strconv.Itoa(*n)
}

func orNone(s string) string {
	if s == "" {
		return none
	}
	return s
}

// StatusLine is s on one line: the cloud source, the period and its dates,
// the status, when the declaration in effect was made, the file that has not
// loaded, the file waiting for its period, the period's table and whether the
// period is locked.
func StatusLine(s *PeriodStatus) string {
	text := fmt.Sprintf("cloud-source/%d period %q (%s to %s): %s", s.DataSourceModelID,
		terminal.Sanitize(s.PeriodKey), dateText(s.PeriodStart), dateText(s.PeriodEnd), s.Status)
	if d := s.Declaration; d != nil {
		text += fmt.Sprintf(", declared %s", timeutil.FormatRelative(d.DeclaredAt))
	}
	if f := s.NotLoadedFile; f != nil {
		text += fmt.Sprintf(", file %q not loaded", terminal.Sanitize(f.FileName))
	}
	if f := s.WaitingFile; f != nil {
		text += fmt.Sprintf(", file %q waiting for its period", terminal.Sanitize(f.FileName))
	}
	if s.DatasetID != nil {
		text += fmt.Sprintf(", table %d", *s.DatasetID)
	} else {
		text += ", no table"
	}
	if s.IsLocked {
		text += ", locked"
	}
	return text
}

// NeedsYouFile is one series file that has not loaded, from the board's open
// files or its files waiting for their period.
type NeedsYouFile struct {
	StoredItemID int
	FileName     string
	BrokerName   string
	// PeriodKey is the period the file counts toward; "" for a file waiting
	// for its period.
	PeriodKey string
	CreatedAt time.Time
	WaitingOn api.WaitingOn
}

// NeedsYou splits b's open files and files waiting for their period into the
// ones waiting on the caller and the rest, each oldest first.
func NeedsYou(b *Board) (mine, others []NeedsYouFile) {
	files := make([]NeedsYouFile, 0, len(b.OpenFiles)+len(b.FilesWaitingForPeriod))
	for _, f := range b.OpenFiles {
		files = append(files, NeedsYouFile{f.StoredItemID, f.FileName, f.BrokerName, f.PeriodKey, f.CreatedAt, f.WaitingOn})
	}
	for _, f := range b.FilesWaitingForPeriod {
		files = append(files, NeedsYouFile{f.StoredItemID, f.FileName, f.BrokerName, "", f.CreatedAt, f.WaitingOn})
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].CreatedAt.Before(files[j].CreatedAt) })
	for _, f := range files {
		if f.WaitingOn == api.You {
			mine = append(mine, f)
		} else {
			others = append(others, f)
		}
	}
	return mine, others
}

// NeedsYouLine is how many files wait on the caller, naming the oldest, and
// how many wait on someone else; "" when there are none.
func NeedsYouLine(mine, others []NeedsYouFile) string {
	var parts []string
	if len(mine) > 0 {
		f := mine[0]
		where := "waiting for its period"
		if f.PeriodKey != "" {
			where = f.PeriodKey
		}
		parts = append(parts, fmt.Sprintf("%s you, oldest file/%d %q (%s, %s)",
			counted(len(mine), "file needs", "files need"), f.StoredItemID, terminal.Sanitize(f.FileName),
			terminal.Sanitize(f.BrokerName), terminal.Sanitize(where)))
	}
	if len(others) > 0 {
		parts = append(parts, counted(len(others), "file waits", "files wait")+" on a broker or Qluster")
	}
	return strings.Join(parts, "; ")
}

// ProposalsLine says how many change proposals on b's series await the
// caller's review; "" when none do.
func ProposalsLine(b *Board) string {
	if b.ChangeProposalsAwaitingReview <= 0 {
		return ""
	}
	return counted(b.ChangeProposalsAwaitingReview, "change proposal awaits", "change proposals await") + " your review on this series"
}

// AwaitingReviewLine says how many change proposals and sender notes await
// the caller's review on where, leaving out a kind with none; "" when neither
// has any.
func AwaitingReviewLine(proposals, notes int, where string) string {
	var parts []string
	if proposals > 0 {
		parts = append(parts, counted(proposals, "change proposal", "change proposals"))
	}
	if notes > 0 {
		parts = append(parts, counted(notes, "sender note", "sender notes"))
	}
	if len(parts) == 0 {
		return ""
	}
	verb := "await"
	if proposals+notes == 1 {
		verb = "awaits"
	}
	return fmt.Sprintf("%s %s your review on %s", strings.Join(parts, " and "), verb, where)
}

// AwaitingReviewCounts sums rows' change proposals and sender notes awaiting
// the caller's review.
func AwaitingReviewCounts(rows []Row) (proposals, notes int) {
	for _, r := range rows {
		proposals += r.ChangeProposalsAwaitingReview
		notes += r.SenderNotesAwaitingReview
	}
	return proposals, notes
}

// AwaitingReviewCommand is the command that shows the oldest of rows'
// first_awaiting_review: describe change-proposal for a proposal, get
// sender-notes for a note; "" when no row has one.
func AwaitingReviewCommand(rows []Row) string {
	var oldest *api.SubmissionAwaitingAnswerSchema
	for _, r := range rows {
		if a := r.FirstAwaitingReview; a != nil && (oldest == nil || a.CreatedAt.Before(oldest.CreatedAt)) {
			oldest = a
		}
	}
	switch {
	case oldest == nil:
		return ""
	case oldest.Kind == api.SubmissionAwaitingAnswerSchemaKindChangeProposal && oldest.ChangeProposalID != nil:
		return "qctl describe change-proposal " + oldest.ChangeProposalID.String()
	case oldest.Kind == api.SubmissionAwaitingAnswerSchemaKindNote:
		return "qctl get sender-notes"
	}
	return ""
}

// DeliverableLines is one line per deliverable of b, in the board's order:
// its name, receiver, state, due and at-risk dates, the run signed off, and
// the current run when it is another, with whether it is ready for the
// caller's sign-off.
func DeliverableLines(b *Board) []string {
	lines := make([]string, 0, len(b.Deliverables))
	for _, d := range b.Deliverables {
		text := fmt.Sprintf("Deliverable %q", terminal.Sanitize(d.Name))
		if d.ReceiverLabel != "" {
			text += " to " + terminal.Sanitize(d.ReceiverLabel)
		}
		text += fmt.Sprintf(": %s, due %s, at risk from %s", d.State, dateText(d.Due), dateText(d.AtRisk))
		if d.SignedOffRunID != nil {
			text += fmt.Sprintf(", run %d signed off", *d.SignedOffRunID)
			if d.SignedOffAt != nil {
				text += " " + timeutil.FormatRelative(*d.SignedOffAt)
			}
		}
		if run := d.CurrentRunID; run != nil && (d.SignedOffRunID == nil || *run != *d.SignedOffRunID) {
			text += fmt.Sprintf(", current run %d", *run)
			if d.ReadyForMySignOff {
				text += " ready for your sign-off"
			}
		}
		lines = append(lines, text)
	}
	return lines
}

// ReadyForSignOff is the first deliverable of b whose current run is ready
// for the caller's sign-off; nil when none is.
func ReadyForSignOff(b *Board) *api.SubmissionBoardDeliverableSchema {
	for i, d := range b.Deliverables {
		if d.ReadyForMySignOff && d.CurrentRunID != nil {
			return &b.Deliverables[i]
		}
	}
	return nil
}

// ReportToSend is the issues report target of the first row whose target is
// its loaded file and has rows the broker can fix, no refusal, no report sent
// and no send waiting for the series rule approval; nil when no row has one.
func ReportToSend(items []Row) *api.SubmissionIssuesReportTargetSchema {
	for _, item := range items {
		t := item.IssuesReportTarget
		if t == nil || item.LoadedFile == nil || item.LoadedFile.StoredItemID != t.StoredItemID ||
			t.BrokerFixableRowCount <= 0 || t.ReportRefusal != nil || recipientRefusal(t) != "" ||
			item.IssuesReportSentAt != nil {
			continue
		}
		if r := item.IssuesReportWaitingReason; r != nil && *r == api.IssuesReportSendReasonApprovalRequired {
			continue
		}
		return t
	}
	return nil
}

// counted is n followed by one when n is 1, else by many.
func counted(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
