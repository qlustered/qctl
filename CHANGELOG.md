# Changelog

User-facing changes in each qctl release. A release `X.Y.Z` supports the
Qluster server minor `X.Y`.

## 2.149.0

For Qluster server 2.149.

- Atlas 520435a58: signatures-only overwrite_value map, SQL log erasure, held-file re-check
- sender notes: print the overwrite_value fix as alert resolve flags
- describe alert: NEXT ACTIONS on every resolved alert whose live list offers actions
- release_held_file: ship atlas's corrected description and drop the alert page's caveat; clear the gotchas sweep
- enable deliverable: a moved stale run shows its reason and its loss of download
- Change review policy help: an unlisted delete_row alert key follows the rows_delete entry
- delete standard-field: print the report measure and grouping dimension counts of a still-referenced refusal
- Business units: list, create, rename, apply; a cloud source's unit by code
- apply/diff -f table-rule: send a produced_fields drop or retype and say what the draft migration does to the column and the rule
- deleted-column records: get deleted-columns, describe deleted-column, deleted-column edit
- Table-schema delete warnings and composite 409 guidance: describe rule fates after atlas 82ce486fe
- get sql-statements: read the SQL statement log by answer and page through it
- Allow overwrite_value with a column map in place of new_value
- add the four release-veto notification types
- cloud_sources tests: classify the regenerated business_unit_id field
- Support delete_row in alert resolve and propose
- describe file: show the caller's routing remedy
- get file-changes: show a keyed mirror file's change preview or recorded load
- CloudSource header_cells round trip and header cell alert detail
- Send column_deletions decisions on a TableSchema apply that deletes a column
- Send a reason when dropping a column; show the dropped_column_data alert; list a file's dropped columns and a table's ignore entries
- Remove the retired non_string_fields_are_all_nullable setting from the settings tests
- Resolve drop_columns_no_longer_sent with columns, a reason and a future-files policy
- Re-verify the backend gotchas against Atlas 2.148.0 and refresh the baseline
- get submission-statuses: show the loaded file behind each issues report
- Handle Atlas 2.148.0 column findings separately from actionable alerts
- Classify the eight Atlas 2.148.0 error codes and require --context for veto_held_file_release and drop_columns_no_longer_sent on a protected context

## 2.145.0

For Qluster server 2.145.

- Demo-terms gate: accept the terms at login, explain the 401 after a version change
- alert resolve --action upload_file_again --upload-file: upload and publish the missing file
- get sender-notes lists the senders' notes awaiting your review; alert resolve records the answer on the note's thread
- Regen at atlas 3484636d9: Submissions-redesign board fields, alert/file progress fields, gotcha re-verification
- Send alert item IDs through generated data parameters
- Explain legacy marked-valid values in Table manifests
- Document external file visibility in history periods
- Show placeholder-only quarantines in describe
- List a file’s skipped total lines
- Show and filter dry-run job metadata
- Document numeric mapping output normalization
- Support TableRule unmapped fields and predecessor name status
- qctl-w0z8: Require a change review gotcha for every gated route a command calls
- qctl-80l2: Explain when row rule ignores expire
- Clarify rule file submission permissions in the qctl skill
- Allow adding existing email senders without names
- Document the superseded file recovery refusal
- get/describe alert: show row-scoped change-proposal holders
- Report local rule file status against the catalog
- Document source date format replacement
- diff -f: support kind CloudSource and multi-document files
- Show blocker row flags in alert next actions
- Require explicit choices for pending migration suggestions

## 2.142.0

For Qluster server 2.142.

- TableSchema apply: a type change sends no args the block does not state
- get rule-suggestions: print the List envelope under -o json|yaml
- describe table-schema: show headers left out for having no values and fields with no inferred type
- Skill and guides: teach agents the Cosmosview workflows (series, per-sender intakes, first schema review); diff/apply name the Table create path

## 2.141.0

For Qluster server 2.141.

- Regen at atlas 6a8ebd76b: decimal separator, placeholder rows, gotchas sweep
- get rule-runs / describe rule-run: surface the rule runs atlas records
- Mark placeholder rows in get data Markdown
- table-rule validate --wait: follow a requested validation run to its verdict
- Add table-series rule approval requests and review
- Regenerate the capped key-column preview description
- Preview key-column counts for a table-series period
- Run oapi-codegen at the go.mod version (v2.9.0) and regenerate the client
- TableRuleTemplate entries take unmapped_fields
- let a TableRule upgrade keep its predecessor's instance_name
- snapshot masking and the edit_source mask guard
- Drop table/3838's vestigial anomaly-action dependency
- Escape unprintables in inbound-email JSON; refuse leftover quarantine data before download
- Show newer releases in table-rule reads
- Regen at atlas 4b272d8cc (2.140.0): cross-period rules, key_drop pre-load check, placeholder rows
- queue a table rule's validation dry run without an edit
- upload file --period: internal users on any series source, its history periods included
- get change-proposals --series; the series board's proposal hint uses it
- Spec regen at atlas 1952e8314: re-verify 45 flagged backend claims, fix the change-proposal JSON fixture
- send the lineage-only template apply only for a kept entry whose base_snapshot is null
- Inbound emails for ops: get, describe, quarantined download
- Document placeholder row handling
- Allow whole-row problem groups in get data
- Support deliverable due days in qctl
- get submission-statuses: waiting_on, sender and issues-report columns; files needing you, proposals and deliverables
- kept edited_on_table entry no longer skips the template lineage apply
- --sender marks deleted copies and offers only sources with an undeleted copy
- rule-approval counts only enabled rules
- Issue merge: fold warning commands into alert --severity; get alerts --addressable
- Semiannual table series frequency
- Launcher: show a release-compatibility warning at most once a day per server

## 2.140.0

For Qluster server 2.140.

- make release accepts an SSH-cloned mirror
- make release drafts a missing changelog section instead of refusing
- TableRuleTemplate: declarative diff/apply of a report's rules on a table
- TableRule create relies on server auto-mapping and prints resolved bindings
- Refresh Go dependencies and security fixes
- apply -f TableSeries: refuse a plan that touches a locked member before any write

## 2.136.0

First public release of qctl, the Qluster command-line interface.

- Manage tables, rules, files, cloud sources, jobs, alerts, reviews and
  deliverables with kubectl-style verbs: `get`, `describe`, `apply -f`,
  `create`, `delete`, and `-o json|yaml|name` output.
- `qctl guide`, `qctl api-resources` and `qctl explain` document
  workflows and resources from the command line.
- qctl runs the release built for your server's version, building it from
  this repository's tag on first use.
- `qctl skill install claude-code|codex` installs an operating skill for
  coding agents.
