package sender_notes //nolint:revive // Matches the backend resource name.

import (
	"fmt"
	"strings"

	"github.com/qlustered/qctl/internal/api"
	"github.com/qlustered/qctl/internal/cmdutil"
	"github.com/qlustered/qctl/internal/pkg/timeutil"
	"github.com/qlustered/qctl/internal/terminal"
)

// DefaultColumns are the columns `get sender-notes` shows without --columns.
const DefaultColumns = "alert_id,row_id,table,file,period,sender,note,age"

// Row is the table projection of one note. KEEP and FIX are the way the
// caller may give that answer (resolve or propose), blank when it is not
// offered.
type Row struct {
	AlertID       int    `json:"alert_id"`
	RowID         int    `json:"row_id"`
	Severity      string `json:"severity"`
	Table         string `json:"table"`
	TableID       int    `json:"table_id"`
	File          string `json:"file"`
	FileID        int    `json:"file_id"`
	CloudSource   string `json:"cloud_source"`
	CloudSourceID int    `json:"cloud_source_id"`
	Period        string `json:"period"`
	PeriodKey     string `json:"period_key"`
	Sender        string `json:"sender"`
	Note          string `json:"note"`
	Reason        string `json:"reason"`
	Fields        string `json:"fields"`
	Keep          string `json:"keep"`
	Fix           string `json:"fix"`
	Thread        string `json:"thread"`
	NotedAt       string `json:"noted_at"`
	Age           string `json:"age"`
}

// Rows projects the notes in their order.
func Rows(notes []Note) []Row {
	rows := make([]Row, 0, len(notes))
	for _, n := range notes {
		item := n.Item
		row := Row{
			AlertID:       item.AlertItemID,
			RowID:         item.RowID,
			Severity:      string(item.Severity),
			Table:         n.DatasetName,
			TableID:       n.DatasetID,
			File:          n.FileName,
			FileID:        n.StoredItemID,
			CloudSource:   n.DataSourceName,
			CloudSourceID: n.DataSourceModelID,
			Period:        deref(n.PeriodLabel),
			PeriodKey:     deref(n.PeriodKey),
			Reason:        item.Reason,
			Fields:        fieldsText(item.Fields),
			Keep:          offeredMode(item, api.WalkthroughAnswerKindKeepAsIs),
			Fix:           offeredMode(item, api.WalkthroughAnswerKindFixValue),
		}
		if a := item.Answer; a != nil {
			row.Sender = userLabel(a.AnsweredBy)
			row.Note = deref(a.NoteText)
			row.NotedAt = a.CreatedAt.UTC().Format("2006-01-02T15:04:05Z")
			row.Age = timeutil.FormatRelative(a.CreatedAt)
			if a.CommentThreadID != nil {
				row.Thread = a.CommentThreadID.String()
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// NextLines are the commands that read note n and give each answer it
// offers the caller, each followed by a comment saying what it does.
func NextLines(n Note) []string {
	item := n.Item
	var thread string
	if item.Answer != nil && item.Answer.CommentThreadID != nil {
		thread = item.Answer.CommentThreadID.String()
	}
	var lines []string
	if thread != "" {
		lines = append(lines, fmt.Sprintf("qctl describe comment-thread %s --table-id %d   # read the oldest note", thread, n.DatasetID))
	}
	for _, kind := range []api.WalkthroughAnswerKind{api.WalkthroughAnswerKindKeepAsIs, api.WalkthroughAnswerKindFixValue} {
		if line := answerLine(item, kind, thread); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// answerLine is the command that gives answer kind on item, following the
// note in thread, or "" when the caller is not offered it.
func answerLine(item api.WalkthroughItemSchema, kind api.WalkthroughAnswerKind, thread string) string {
	offered := offered(item, kind)
	if offered == nil || offered.Action == nil || offered.Mode == api.ActionModeNone {
		return ""
	}
	action := terminal.Sanitize(*offered.Action)
	what := "keep the value as the note asks"
	if kind == api.WalkthroughAnswerKindFixValue {
		what = "fix the value as the note asks"
	}
	if args, ok := flagArgs(item, offered, action); ok {
		line := fmt.Sprintf("qctl alert resolve %d --action %s --row-id %d%s", item.AlertItemID, action, item.RowID, args)
		if thread != "" {
			line += " --comment-thread-id " + thread
		}
		return line + "   # " + what
	}
	verb := "resolve"
	if offered.Mode == api.ActionModePropose {
		verb = "propose"
		what += " (as a change proposal)"
	}
	fill := fmt.Sprintf("ids: [%d]", item.RowID)
	if thread != "" {
		fill += ", comment_thread_id: " + thread
	}
	return fmt.Sprintf("qctl alert %s %d --action %s --dry-run   # %s; the manifest takes %s", verb, item.AlertItemID, action, what, fill)
}

// flagArgs are the `alert resolve` flags after --row-id that give offered on
// item, and false when only a manifest can give it. Flags give a resolve with
// ignore_rule_for_row, and one with overwrite_value on an item with fields.
func flagArgs(item api.WalkthroughItemSchema, offered *api.WalkthroughActionSchema, action string) (string, bool) {
	if offered.Mode != api.ActionModeResolve {
		return "", false
	}
	switch {
	case action == string(api.AlertActionIgnoreRuleForRow):
		if offered.ReasonRequired {
			return ` --reason "<text>"`, true
		}
		return "", true
	case action == string(api.AlertActionOverwriteValue) && len(item.Fields) > 0:
		var b strings.Builder
		for _, f := range item.Fields {
			b.WriteString(" --set " + cmdutil.ShellArg(terminal.Sanitize(f.FieldName)) + "=<value>")
		}
		return b.String(), true
	}
	return "", false
}

// offered is item's action for answer kind, nil when it has none.
func offered(item api.WalkthroughItemSchema, kind api.WalkthroughAnswerKind) *api.WalkthroughActionSchema {
	for i := range item.Actions {
		if item.Actions[i].Kind == kind {
			return &item.Actions[i]
		}
	}
	return nil
}

// offeredMode is the mode answer kind is offered in, "" when it is not.
func offeredMode(item api.WalkthroughItemSchema, kind api.WalkthroughAnswerKind) string {
	a := offered(item, kind)
	if a == nil || a.Mode == api.ActionModeNone {
		return ""
	}
	return string(a.Mode)
}

// fieldsText renders fields as "name=value" pairs separated by "; ", with a
// null value as "-".
func fieldsText(fields []api.WalkthroughFieldValueSchema) string {
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		value := "-"
		if f.Value != nil {
			value = *f.Value
		}
		parts = append(parts, f.FieldName+"="+value)
	}
	return strings.Join(parts, "; ")
}

// userLabel is u's name, else u's email.
func userLabel(u api.UserInfoTinySchema) string {
	if name := strings.TrimSpace(u.FirstName + " " + u.LastName); name != "" {
		return name
	}
	return u.Email
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
