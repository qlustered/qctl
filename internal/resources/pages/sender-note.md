---
summary: a note a sender left on an open issue of their file, waiting for you to keep the value or fix it as it asks
aliases:
kind:
schema: openapi:SenderNoteAwaitingReviewSchema
guide: check-inbox
signature: 057a528
---

## USAGE

    qctl get sender-notes

## EXAMPLES

    # the notes awaiting you, oldest first, with Next: lines for the oldest
    qctl get sender-notes

    # what each note is about and how you may answer it
    qctl get sender-notes --columns alert_id,row_id,table,fields,note,keep,fix

    # each note with its walkthrough card, as the API returns it
    qctl get sender-notes -o yaml

    # each note's comment thread as a reference
    qctl get sender-notes -o name

## GOTCHAS

- The list is every note in the organization at once, oldest first by when the note was written, with no filter or paging flags: the route takes none. A note is listed while it is the latest answer on an open issue and row of one of the counted files of its cloud source and table (not phantom, discarded, replaced, a partition slice or an unconfirmed signed-URL upload with no ingestion job), it was written by an external member of the organization as a public comment thread naming the issue, its card offers you `keep_as_is` or `fix_value`, and no change proposal holds its row or the whole issue; it is listed once, from the newest file showing it, and files you have no grant on are left out. An external caller gets 403 (exit 4). [backend]
- `keep` and `fix` say how the card offers each answer: `resolve`, `propose` (the table's change review policy makes it a change proposal) or blank. The table view's `Next:` lines for the oldest note read its thread (`qctl describe comment-thread <thread> --table-id <table_id>`) and give each answer offered: a `keep_as_is` offered as a resolve with `ignore_rule_for_row` is a one-line `qctl alert resolve <alert_id> --action ignore_rule_for_row --row-id <row_id> --comment-thread-id <thread>`, with `--reason` when the card requires one; a `fix_value` offered as a resolve with `overwrite_value` on an issue naming fields is a one-line `qctl alert resolve <alert_id> --action overwrite_value --row-id <row_id> --set <field>=<value> --comment-thread-id <thread>`, with `--set` once per field and `<value>` left for you to fill; any other answer is an `alert resolve` or `alert propose` `--dry-run` whose manifest takes `ids` and `comment_thread_id`.
- A fix of a card's fields goes through `overwrite_value` with the row in `ids`, the thread in `comment_thread_id` and each changed field in `field_name_to_value`, from a manifest or as `qctl alert resolve <alert_id> --action overwrite_value --row-id <row_id> --set <field>=<value> --comment-thread-id <thread>`, with `--set` repeated per field. It needs no `new_value`: atlas ignores `new_value` on `overwrite_value` once `field_name_to_value` is set, and `new_value` alone writes only the issue's first field. [backend]
- `comment_thread_id` on the resolve records the note on the change: every history item the resolve writes carries it. The server answers 422 (exit 2) when no target of the thread names that alert. [backend]

## SEE ALSO

- `qctl explain alert`
- `qctl explain comment-thread`
- `qctl explain submission-status`
