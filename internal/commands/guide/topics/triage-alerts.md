# Resolve alerts and warnings

Every issue is an **alert** of one of two severities. A **blocker** needs a
decision and holds the rows it names in quarantine. A **warning** is advisory
and always row level. Most blockers come from ingestion (an unreadable header,
a datetime format, a schema migration to review); the rest come from table
rules, whose `spec.severity` decides which severity each finding raises
(`qctl explain table-rule.spec.severity`).

## Find the table or series

For organization-wide triage, start with standalone tables and series totals:

    qctl get tables-overview --view needs-attention

A series's top alert names its affected table and period. The `PERIOD` column
shows the latest selected period, which can be different. To inspect the
series's individual periods and then one table's blockers:

    qctl get tables --series 11111111-2222-3333-4444-555555555555 --needs-attention
    qctl describe table 42

## Do this

    qctl get alerts --table orders        # unresolved alerts, both severities (the default)
    qctl get alerts --table orders --severity warning   # unresolved warnings only
    qctl describe alert 9                 # its actions, and the exact commands to run
    qctl alert resolve 9 --action apply_migration --yes

1. List what fired. The `SEVERITY` column says which is which. `--resolved`
   shows the resolved ones instead; row-level blockers need `--is-row-level`,
   while warnings are listed without it.
2. Describe one. Its `spec.actions` are the only values `--action` takes,
   filtered by your role and by its severity, so two alerts of one issue type
   can differ.
3. Run the action the user asked for, with `--yes`: without a terminal a
   prompt exits 2. Act only on the alerts in the request.
4. qctl re-reads the alert afterwards and says `resolved`, or
   `accepted, but the alert is still unresolved` — a 200 is not a resolution.
5. `validation_add_a_new_keyword` can instead report `keyword change staged as
   rule suggestion <id>; the alert stays open`: the keyword waits on the
   table's draft migration or on a validation run. Follow the step it prints —
   `qctl suggestion accept`, or wait for a revalidation candidate's run — then
   re-read the alert once the keyword is live. Applying the suggestion
   resolves the alert when the keyword is the alert's own value; if it is
   still open, re-run the same resolve. A second keyword staged on the same
   rule joins that suggestion and reports the same id, unless the
   suggestion is a draft-staged update that an approved change proposal is
   still waiting to apply: then the keyword is refused with a 409. A compound
   `validation_add_a_new_keyword__*` action is refused with a 409 instead of
   being staged; its error names the plain keyword action to send first.

## Read the NEXT ACTIONS footer

`describe alert` ends with suggested commands. When flags can supply the
required inputs, the footer shows the flags with placeholders. When an action
requires a manifest, it shows the `--dry-run` command that generates one.
Under each command, the backend's catalog entry describes what the action
does on this issue type, its scope (`file`, `source`, `table`, `rows` or
`none`), whether it modifies data, whether it can be undone, and what runs
afterward. For example, a file header alert can show these actions.

    qctl describe alert 9

    # NEXT ACTIONS
    #   qctl alert resolve 9 --action resolve_sniff_header --dry-run
    #     needs extra input (cant_sniff_header_params) that --action alone cannot supply, so the
    #     runnable form is the generator above — edit what it writes, then:
    #       qctl alert resolve -f <file>
    #     Sets where the header and data start, and optionally the column names and
    #     CSV dialect, for this alert's files or for the whole data source, then
    #     resolves the alert and requeues the files.
    #     scope: file, source; modifies data: yes; reversible: no
    #     follow-on: requeues_file, starts_learning
    #   qctl alert resolve 9 --action increase_chunk_size_to_read_for_header
    #     Increases how much of each file the data source reads when looking for the
    #     header row by 8096 bytes, resolves the alert and requeues the file.
    #     scope: source; modifies data: yes; reversible: yes
    #     follow-on: requeues_file, starts_learning
    #   qctl alert resolve 9 --action identify_header_by_column_names --dry-run
    #     needs extra input (cant_sniff_header_params) that --action alone cannot supply, so the
    #     runnable form is the generator above — edit what it writes, then:
    #       qctl alert resolve -f <file>
    #     Tells the data source to find the header row by the given column names,
    #     resolves the alert and requeues the file.
    #     scope: source; modifies data: yes; reversible: yes
    #     follow-on: requeues_file, starts_learning
    #   qctl alert resolve 9 --action trash_file --comment <text>
    #     Ignores every file linked to the alert, removing rows they already loaded,
    #     and resolves the alert; with stored_item_id, discards only that file and
    #     leaves the alert open while it links another kept file.
    #     scope: file; modifies data: yes; reversible: yes

`-o json` has no footer; read `spec.actions` there. The catalog is offline:
`qctl explain alert.alert_actions_list` lists every action's general entry,
and `qctl explain alert.issue_type` gives each issue type's label and who
usually fixes it.

## Actions that need input

For a cell-override conflict, the footer shows how to keep the current fix
or take the upstream value. Replace `<id>` with the affected row's ID. Repeat
`--row-id` to select multiple rows.

    #   qctl alert resolve 9 --action reapply_cell_override --row-id <id>
    #   qctl alert resolve 9 --action discard_cell_override --row-id <id>

To edit the fix, use `reapply_cell_override --dry-run` to generate a manifest
and fill in `spec.ids` and `spec.new_value`. Other actions that need a
manifest, such as `map_value`, follow the same workflow. Generate the
manifest, edit it, then submit it.

    qctl alert resolve 9 --action map_value --dry-run > fix.yaml
    qctl alert resolve -f fix.yaml --yes

The skeleton carries the alert's values as comments, every required key bare,
the optional ones commented out, and the backend's note for the action:

    # alert 9 on table orders (id 42)
    # field_name: amount
    # field_value: 1,420.00
    #
    # Fill in every key below, then:  qctl alert resolve -f <file>
    apiVersion: qluster.ai/v1
    kind: AlertResolution
    metadata:
      id: "9"
    spec:
      action: map_value
      new_value:
      # another_field_new_value:
      # map_value_once:
    #
    # note from the backend: ... map_value_once records a one-off mapping instead of a learned one, and is REQUIRED to map a blank value ...

- An unedited skeleton is refused with exit 2: a bare key is YAML null, and
  `new_value` is never prefilled.
- A one-of group (`# set exactly one of: ids, initial_signatures`) needs exactly
  one member uncommented.
- `overwrite_value` carries a second group, `new_value, field_name_to_value`:
  a `field_name_to_value` map writes the columns it names, and `new_value` is
  then ignored. An alert that names no column takes only the map. The map
  also runs from flags, `--set` once per column:
  `qctl alert resolve 9 --action overwrite_value --row-id 1042 --set brand=ACME`.
- An unknown key, the other verb's `kind`, or a missing `metadata.id` is exit 2.
- One file may hold several `---` documents, applied in order; the run goes on
  past a failure unless `--fail-fast`.
- `map_value_once` is for blockers only; `qctl alert resolve -f` refuses it on
  a warning.

### Column mappings during onboarding

An `initial_fields` or `unexpected_field_name` alert accepts column mappings
without an action. Generate its template, decide what to do with each incoming
column, then submit it:

    qctl alert resolve 9 --dry-run > columns.yaml
    qctl alert resolve -f columns.yaml --yes

The template includes incoming names from the alert's suggestions. Fill in
`field_name`, `operation`, and `scope` for each entry; keep `spec.action` absent.
For example:

    apiVersion: qluster.ai/v1
    kind: AlertResolution
    metadata:
      id: "9"
    spec:
      field_names_resolution:
        - incoming_field_name: Customer Name
          field_name: customer_name
          operation: new
          scope: dataset
        - incoming_field_name: Unused
          field_name: ""
          operation: delete
          scope: stored_item
          reason: the sender's internal row counter, not business data

`new` introduces a column, `map` names an existing column, and `delete` ignores
the incoming column. `field_name: ""` keeps the normalized incoming name with
`new`; it is also valid for `delete`. `scope` is `dataset`, `data_source_model`,
or `stored_item`; `expand` optionally requests flattening of nested data.

`reason` says why a `delete` drops the column, and is recorded with the drop.
State what the column holds and why the table does not need it; do not invent
one, ask whoever knows the data. On `unexpected_field_name` the server refuses
a `delete` without a `reason` with 422 (exit 2), unless an ignore list already
names the column; `qctl alert resolve -f` names the refused entry as
`spec.field_names_resolution[N]` with its `incoming_field_name`. On
`initial_fields` a `reason` is optional. qctl refuses a `reason` on any other
operation, which the server would discard, before sending (exit 2).

The template comments each entry with the server's recommendation
(`# recommended: map customer_name`) and with `# blank in this file` when every
row leaves the column empty, and ends with the table's columns, marking the
required ones.

Not every scope is open to every role. The template lists the scopes in the
alert's `field_mapping_scopes` and prefills `scope` with the widest of them.
Editors and other roles without `dataset` scope cannot `delete`, `map` to a
column or `expand` at `dataset`, and `qctl alert resolve -f` refuses that before
sending (exit 2); `new` needs ops or admin whatever the scope. To ask an
approver for a `dataset`-scope change, use `qctl alert propose -f` instead.

On `unexpected_field_name`, a required column that ends up with no data from
the file is a 422 naming the column. That happens when no file column maps to
it, or when the only one that does is blank. The template flags a required
column the file lacks when no column with data is recommended for it.

The backend checks mapping permissions and target names. Submission may park
the alert until its schema migration completes; re-read the alert and follow
its NEXT ACTIONS footer before applying the migration.

### Where `ids` comes from

`ids` names a different set of rows per action, and a wrong id is often silent:

| action | rows | a stranger id |
|---|---|---|
| `overwrite_value`, `validation_add_a_new_keyword__overwrite_value` | composite table: live clean or quarantined rows; any other table: quarantined bad rows | composite: 404, the whole request fails; otherwise skipped, and 400 when no id qualifies |
| `ignore_rule_for_row`, and `overwrite_rule_outputs` on a warning | clean or quarantined rows of the alert's data source | 404, the whole request fails |
| `delete_row` | quarantined rows of the alert's data source carrying the alert | 404, the whole request fails |
| `reapply_cell_override` | composite table: rows with a live cell override; any other table: quarantined rows carrying the conflict | composite: 404, the whole request fails; otherwise skipped, and 400 when no id qualifies |
| `discard_cell_override` | the same | composite: skipped silently, the alert still resolves; otherwise as `reapply_cell_override` |

Read them from the rows the alert holds; each row's `id` is what `ids` takes,
and `initial_signature_` is what `initial_signatures` takes:

    qctl get data orders --is-bad-data --alert-item-id 9 -o json

For a warning, `qctl get data orders --alert-item-id 55` lists its clean rows;
add `--is-bad-data` for its quarantined ones.

### Delete a quarantined row

On a row-level blocker, `delete_row` deletes the rows `--row-id` names, and
with them every live quarantine row of the alert's cloud source with the same
initial signature. It adds nothing to the table's or source's exclusion list,
so a later file carrying the row loads it again. A protected context needs
`--context`.

The alert resolves only once no live row carries it, so it can stay open after
a delete. List its rows again before deleting more: naming a row an earlier
delete already took is refused with 409 `ROW_DELETED`.

    qctl get data orders --is-bad-data --alert-item-id 9
    qctl alert resolve 9 --action delete_row --row-id 1042 --reason "sent twice" --yes
    qctl describe alert 9

### Actions that reach further

Value mappings, datetime formats, `accept_gtin_prefix` and some parameterless
actions also resolve matching issues on the table's other data sources and
store settings for future data. External users resolve matching issues only
within the named issue's cloud source. These actions do not prompt; the footer
marks their reach. `apply_migration` prompts before applying the table's whole
draft. With `--yes`, pending suggestions require `--suggestions accept`,
`--suggestions dismiss`, or suggestion IDs in the resolution manifest. On a
mirror or append table's first migration it
also needs `--key-columns <a,b>` or `--no-key-columns`, and `qctl describe
table-schema <table>` shows the key step and key candidates.

### Data an ignore entry dropped

A `dropped_column_data` alert says a file had data in a column kept out of the
load by an ignore entry, by the column's deletion from the table or by a blank
header. `describe
alert` shows each column's dropped rows and files under `spec.body`, the entry
under `source`, and who added it, when and why under `provenance`. Its two
actions decide what the table does with that column from now on, so run one
only when the user asked for it:

    qctl alert resolve 40 --action stop_ignoring_column --yes   # later files load the column
    qctl alert resolve 40 --action keep_ignoring_column --yes   # keep dropping it, recorded as acknowledged

Neither loads the data already dropped. A resolved alert can still offer
`stop_ignoring_column`; its footer lists it. A blank header has no entry to
stop ignoring, so only `keep_ignoring_column` is offered: ask the sender to
name the column. `qctl get dropped-columns
<file-id>` lists every column one file dropped, what dropped each and its
alert; `qctl get ignore-entries <table>` lists every entry of the table and
its cloud sources, with who added each and why.

## Act on a warning

A warning is resolved with `qctl alert resolve`, like a blocker. A
`rule_validation` warning's footer, for one whose rule writes `region`:

    qctl describe alert 55

    # NEXT ACTIONS
    #   qctl alert resolve 55 --action ignore_rule_for_row --row-id <id> [--reason "<text>"]
    #     Ignores the warning's rule for the rows in ids and removes the warning
    #     from them without changing cell values; quarantined rows among them are
    #     reprocessed and the warning resolves once no row carries it.
    #     scope: rows; modifies data: yes; reversible: yes
    #     follow-on: reprocesses_quarantined_rows
    #   qctl alert resolve 55 --action overwrite_rule_outputs --row-id <id> --set <column>=<value> [--reason "<text>"]
    #     --set takes the rule's output columns: region
    #     Ignores the warning's rule for the rows in ids, moves clean ones among
    #     them to quarantine, writes field_name_to_value into the rule's output
    #     columns of those rows in one overwrite and reprocesses them; the warning
    #     resolves once no row carries it.
    #     scope: rows; modifies data: yes; reversible: yes
    #     follow-on: reprocesses_quarantined_rows
    # resolving republishes this warning's quarantined rows: qctl get data 42 --is-bad-data --alert-item-id 55

    qctl alert resolve 55 --action ignore_rule_for_row --row-id 1042 --reason "checked by hand" --yes

`--row-id` is repeatable; read the ids as "Where `ids` comes from" says. Both
actions act on the named rows only: the warning stays open while another row
still carries it. Resolving a warning republishes its quarantined rows, so
some may leave quarantine; nothing in the response says which.

## When the policy says propose

A table's change review policy can let your role resolve an action, only
propose it, or neither, and the server reports which for each offered action.
The footer follows it: a `propose` command where you may only propose, and the
action's name with `not open to you` where you may do neither.

    # NEXT ACTIONS
    #   qctl alert propose 55 --action ignore_rule_for_row --dry-run
    #     needs extra input (ids) that --action alone cannot supply, so the
    #     runnable form is the generator above — edit what it writes, then:
    #       qctl alert propose -f <file>
    #     the table's change review policy lets you propose this, not resolve it;
    #     an approver applies it
    #     Ignores the warning's rule for the rows in ids and removes the warning
    #     from them without changing cell values; quarantined rows among them are
    #     reprocessed and the warning resolves once no row carries it.
    #     scope: rows; modifies data: yes; reversible: yes
    #     follow-on: reprocesses_quarantined_rows
    #   overwrite_rule_outputs: not open to you
    #     the table's change review policy lets you neither resolve nor propose it
    #     Ignores the warning's rule for the rows in ids, moves clean ones among
    #     them to quarantine, writes field_name_to_value into the rule's output
    #     columns of those rows in one overwrite and reprocesses them; the warning
    #     resolves once no row carries it.
    #     scope: rows; modifies data: yes; reversible: yes
    #     follow-on: reprocesses_quarantined_rows
    # resolving republishes this warning's quarantined rows: qctl get data 42 --is-bad-data --alert-item-id 55

- Propose what the footer says to propose, then stop: a human approves it
  (`qctl describe change-proposal <id>` shows where it stands). Do not retry
  it as a resolve. `resolve` there is refused with 403
  `CHANGE_PROPOSAL_REQUIRED`, and an action not open to you with 403
  `CHANGE_REVIEW_POLICY_DENIED` (both exit 4).
- Use `propose --dry-run` and `propose -f` for a row action that needs
  review. Put the row selection and any other inputs in the manifest.
  Proposals are submitted without a confirmation prompt.
- While a live change proposal holds the issue, or some of its rows,
  `describe` names it under HELD BY CHANGE PROPOSAL, a row holder with the
  rows it holds. Another proposal for a held issue or row is refused with 409
  `CHANGE_PROPOSAL_ACTIVE`; follow that proposal instead.
- An action that is not open to you is a decision for someone else: say so
  and name the action rather than looking for another way to run it.

## Flag a cell yourself

`qctl alert submit` flags a cell of a QUARANTINED row and holds the row there.
With `--severity warning` it adds an advisory note that holds nothing. Either
way, to flag a clean row, park it in quarantine first, wait for it to settle,
then flag it:

    qctl rows send-to-quarantine orders --row-id 1042 --yes
    qctl get data orders --is-bad-data --awaiting-processing=false --filter-by-field-name id --filter-by-field-value 1042
    qctl alert submit --table orders --row 1042 --field amount --comment "wrong FX rate" --yes

The row keeps its id across the move. Until the second command returns the
row, a submit answers `row_not_found`; retry once it settles.

To put the row back, clear the flag, then release the row:

    qctl alert retract 8817 --row 1042 --yes      # the flag was wrong
    qctl rows set-cell orders --row-id 1042 --field amount --value 1420.00 --yes   # or: the value was wrong
    qctl rows release orders --row-id 1042 --yes

`send-to-quarantine` puts a manual hold on the row, and neither retracting the
flag nor fixing the value lifts it: `release` does. Release last, because an
edit after a release revokes it. When the table's data review policy requires
review or its `quarantine_rows_until_approved` is on, `release` records your
approval instead and skips a row you edited, so after a `set-cell` someone else releases it. `reset-hold` is not the same:
on a table that holds rows for approval it leaves the row in quarantine.

The `--comment` also opens a comment thread on the flagged cells, and submit
prints its id with a `qctl describe comment-thread` line to read it. A
`[@label](mention:<uuid>)` link in the comment notifies that person; a bare
`@name` does not. `qctl describe alert <id>` names who flagged its rows, with each
flag's thread.

Retract means "I flagged the wrong cell"; resolve means "the value is fixed".
Editing the thread's first comment changes the discussion, not the flag: to
reword the flag, retract and submit again. Per-row outcomes, `row_not_found`
and `--severity warning`: `qctl explain alert --grep row_not_found`.

## Wait for the next one

    qctl get latest-alert --table orders --watch --exit-on-change --timeout 10m

Exits 0 with the change on stdout, or 124 with stdout empty when nothing
changed in time. Never run `--watch` without `--timeout`: it does not end on
its own. Full walkthrough: `qctl guide unblock-table`.

## The rows behind it, and the rule

    qctl get data orders --is-bad-data --include-dataset-rule-ids   # quarantined rows, with the rule that tripped
    qctl describe table-rule r-1                                    # an r-* alias from that column
    qctl get table-rules orders                                     # every rule, with its Severity policy
    qctl download alert-report orders                               # a workbook of the backlog, for a person

Fix the values themselves with `qctl guide edit-data`.

## Turn a noisy rule down

Patch the table rule's `spec.severity` (`warning`, `blocker` or
`as_declared`). Both ids come from `qctl describe table-rule <id> --table orders`:

    # table-rule.yaml
    apiVersion: qluster.ai/v1
    kind: TableRule
    metadata:
      id: <table-rule-id>
    spec:
      dataset_id: <table-id>
      severity: warning

    qctl diff -f table-rule.yaml
    qctl apply -f table-rule.yaml --yes

Change a rule's severity only when the user asked for it.

## See also

- `qctl explain alert --gotchas` — every field and gotcha
- `qctl guide edit-data` — fix the values in quarantined rows
- `qctl guide inspect-data` — read the rows
- `qctl guide unblock-table` — a table that stopped ingesting
