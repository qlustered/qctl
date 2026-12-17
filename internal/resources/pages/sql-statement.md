---
summary: the organization's SQL statement log, one entry per read statement run on a destination database, with its outcome and who ran it
aliases: [sql-statements]
kind:
schema:
guide:
signature: 855da30
---

## USAGE

    qctl get sql-statements

## EXAMPLES

    # every statement one answer ran, newest first
    qctl get sql-statements --answer-id 7f1c2e

    # the next page: repeat the same filters with the printed --before-id
    qctl get sql-statements --answer-id 7f1c2e --before-id 0193f1d2-4c5e-7a10-8b2c-3d4e5f607182

    # statements on one destination database, with who sent them, the error and the statement text
    qctl get sql-statements --destination-id 3 --database analytics -o wide

    # one user's statements (an admin or ops user may name anyone, other roles only themselves)
    qctl get sql-statements --user-id 0193f1d2-0000-7000-8000-0000000000aa

    # the whole log page as JSON: statements with every value as sent, and next_before_id
    qctl get sql-statements --limit 200 -o json

## GOTCHAS

- Following one answer from query to log: an agent sends the same `answer_id` in the body of every `POST /api/orgs/{organization_id}/destinations/{destination_id}/databases/{database_name}/sql` it makes for one answer (the `SqlStatementRequest` field, at most 200 characters, no NUL) and names itself in `caller`. The `statement_id` a run answers with, and the one a failed statement's 400 carries in its error context, is the `id` of that statement's log entry. `get sql-statements --answer-id <answer-id>` then lists the answer's statements newest first, paged with `--before-id`. [backend]
- An admin or ops user reads every statement of the organization. A member, editor, agent or read-only user reads only their own: without `--user-id` the list is silently kept to the caller's own rows rather than refused, and naming another user's `--user-id` answers 403 `You can read only your own statements.` An external user cannot read the log: the route needs `dataset:data:read`, which the external role lacks, so it answers 403 `You don't have access to read data in this table. Please contact your administrator to request access.` whatever the filters. qctl prints the message and exits 4. [backend]
- The log is ordered by entry id, newest first, and `--before-id` returns only entries with a smaller id. `next_before_id` is the last entry's id whenever the page holds exactly `--limit` entries, so the page it names can be empty; a shorter page has none. [backend]
- `--limit` is 1 to 200 (the server's default is 50), `--answer-id` at most 200 characters, `--database` at most 63 and `--destination-id` at least 1, and neither text filter may hold a NUL. These are the route's own bounds, which it answers with 422; qctl refuses an out-of-range value with exit 2 before sending anything. [backend]
- Every filter is an exact match: `--answer-id` and `--database` match the whole value, case included, never a prefix. [backend]
- OUTCOME `running` has no finish time, duration or row count yet; `ok` carries the rows returned and the duration; `error` carries the error text, Postgres's or `The statement could not be run.` when it failed outside Postgres; `cancelled` means the server cancelled it because its client disconnected, its request was cancelled or its read grant's deadline passed. Neither `error` nor `cancelled` has a row count. [backend]
- A data subject's row erasure (`POST /api/orgs/{organization_id}/datasets/{dataset_id}/erase-rows`) rewrites this log in place, once for the erased table and once for each composite or placeholder table it also erases, on that table's destination database: an entry's `statement` and its `error` each become `[erased]` whole when the text holds a value of at least 3 characters that the erased rows had in a `String` or `Text` column erased on that table and that no row of that table still holds in that column (a deleted row counts, a placeholder does not). A value matches in any case, with no letter, digit or `_` on either side, as is or with each `'` doubled; part of a value (`'%smith%'` for `Jane Smith`) never matches, nor does a value of a number or date column. The rest of the entry is kept, `caller` and `answer_id` unchecked, so `get sql-statements --answer-id` still lists it, and the erasure's response names it in `erased_sql_statement_ids`, at the top level or in that table's `composite_erasures` or `placeholder_erasures` entry. Text logged after the erasure is kept, and erasing the row again does not reach it. [backend]
- An entry can stay `running` after its statement ended: when recording the outcome fails, the server logs a warning and leaves the row as it was. [backend]
- `api_token_id`, `delegation_id` and `token_scope` are set only when the statement was sent with an API token. `caller` and `answer_id` are whatever the sender put in its request, checked only for length and NUL. [backend]
- The table prints `-` for a null DURATION-MS, ROWS, ANSWER or CALLER, and `-o wide` the same for TOKEN-SCOPE, API-TOKEN, DELEGATION, FINISHED and ERROR. ANSWER, CALLER and DATABASE are put on one line, so a line break the sender wrote cannot start a row; `-o wide` does the same to ERROR and STATEMENT and shows at most 100 characters of each. `-o json|yaml` emit the whole log page, every field with nulls kept as null and statement text whole, and `next_before_id` beside `statements`. `-o name` is refused: no command takes a log entry.
- Statement and error text are printed only as data, by `-o wide`, `-o json` and `-o yaml`: wherever `-v` logs this route's response body, each `statement` and `error` shows as `***`, since a Postgres error can quote the statement.

## SEE ALSO

- `qctl explain destination`
