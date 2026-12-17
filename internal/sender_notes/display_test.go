package sender_notes //nolint:revive // Match the established package under test.

import (
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qlustered/qctl/internal/api"
)

const thread = "0190bbbb-1111-2222-3333-444444444444"

func note(actions ...api.WalkthroughActionSchema) Note {
	id := uuid.MustParse(thread)
	return Note{
		DatasetID: 42,
		Item: api.WalkthroughItemSchema{
			AlertItemID: 55, RowID: 1042, Actions: actions,
			Answer: &api.WalkthroughAnswerSchema{Kind: api.WalkthroughAnswerKindNote, CommentThreadID: &id, CreatedAt: time.Now()},
		},
	}
}

func action(kind api.WalkthroughAnswerKind, name string, mode api.ActionMode) api.WalkthroughActionSchema {
	return api.WalkthroughActionSchema{Kind: kind, Action: &name, Mode: mode}
}

// withFields gives n's issue the fields names.
func withFields(n Note, names ...string) Note {
	for _, name := range names {
		n.Item.Fields = append(n.Item.Fields, api.WalkthroughFieldValueSchema{FieldName: name, Label: name})
	}
	return n
}

func TestNextLines(t *testing.T) {
	read := "qctl describe comment-thread " + thread + " --table-id 42   # read the oldest note"
	keep := action(api.WalkthroughAnswerKindKeepAsIs, "ignore_rule_for_row", api.ActionModeResolve)
	reasoned := keep
	reasoned.ReasonRequired = true
	fix := action(api.WalkthroughAnswerKindFixValue, "overwrite_value", api.ActionModeResolve)
	for _, tc := range []struct {
		name string
		n    Note
		want []string
	}{
		{"keep as a resolve", note(keep), []string{read,
			"qctl alert resolve 55 --action ignore_rule_for_row --row-id 1042 --comment-thread-id " + thread + "   # keep the value as the note asks"}},
		{"keep that needs a reason", note(reasoned), []string{read,
			`qctl alert resolve 55 --action ignore_rule_for_row --row-id 1042 --reason "<text>" --comment-thread-id ` + thread + "   # keep the value as the note asks"}},
		{"keep as a proposal", note(action(api.WalkthroughAnswerKindKeepAsIs, "ignore_rule_for_row", api.ActionModePropose)), []string{read,
			"qctl alert propose 55 --action ignore_rule_for_row --dry-run   # keep the value as the note asks (as a change proposal); the manifest takes ids: [1042], comment_thread_id: " + thread}},
		{"fix as a resolve", withFields(note(fix), "brand", "unit price"), []string{read,
			"qctl alert resolve 55 --action overwrite_value --row-id 1042 --set brand=<value> --set 'unit price'=<value> --comment-thread-id " + thread + "   # fix the value as the note asks"}},
		{"fix as a resolve naming no field", note(fix), []string{read,
			"qctl alert resolve 55 --action overwrite_value --dry-run   # fix the value as the note asks; the manifest takes ids: [1042], comment_thread_id: " + thread}},
		{"fix as a proposal", withFields(note(action(api.WalkthroughAnswerKindFixValue, "overwrite_value", api.ActionModePropose)), "brand"), []string{read,
			"qctl alert propose 55 --action overwrite_value --dry-run   # fix the value as the note asks (as a change proposal); the manifest takes ids: [1042], comment_thread_id: " + thread}},
		{"answers not offered", note(action(api.WalkthroughAnswerKindKeepAsIs, "ignore_rule_for_row", api.ActionModeNone),
			api.WalkthroughActionSchema{Kind: api.WalkthroughAnswerKindNote, Mode: api.ActionModeResolve}), []string{read}},
	} {
		if got := NextLines(tc.n); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
	}
}

func TestNextLinesWithoutAThread(t *testing.T) {
	n := note(action(api.WalkthroughAnswerKindKeepAsIs, "ignore_rule_for_row", api.ActionModeResolve))
	n.Item.Answer.CommentThreadID = nil
	want := []string{"qctl alert resolve 55 --action ignore_rule_for_row --row-id 1042   # keep the value as the note asks"}
	if got := NextLines(n); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestNextLinesFixWithoutAThread(t *testing.T) {
	n := withFields(note(action(api.WalkthroughAnswerKindFixValue, "overwrite_value", api.ActionModeResolve)), "brand")
	n.Item.Answer.CommentThreadID = nil
	want := []string{"qctl alert resolve 55 --action overwrite_value --row-id 1042 --set brand=<value>   # fix the value as the note asks"}
	if got := NextLines(n); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRowsBlankAnUnofferedAnswer(t *testing.T) {
	rows := Rows([]Note{note(
		action(api.WalkthroughAnswerKindKeepAsIs, "ignore_rule_for_row", api.ActionModeNone),
		action(api.WalkthroughAnswerKindFixValue, "overwrite_value", api.ActionModePropose),
	)})
	if rows[0].Keep != "" || rows[0].Fix != "propose" || rows[0].Thread != thread {
		t.Errorf("row = %+v", rows[0])
	}
}
