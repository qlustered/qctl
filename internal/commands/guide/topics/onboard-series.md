# Onboard a table series with one intake per sender

    qctl apply -f claims.yaml --yes              # the template table
    qctl apply -f claims-series.yaml --yes       # the series
    qctl apply -f claims-broker-a.yaml --yes     # one intake per sender

A **table series** holds one table per reporting period: `monthly`,
`quarterly` or `semiannual`. Each sender delivers through its own **series
cloud source** (an intake), which routes every file to a period of the
series. This guide sets one up end to end: a template table, the series, one
intake per sender, the first file and its schema review, the history periods,
the live period, locks, held replacements and the submission board. Every
field and edge case: `qctl explain table-series` and `qctl explain
cloud-source`.

The order matters. Each new period's table is copied from the table of the
series' latest period, configuration only (schema, rules, settings, never rows
or files), so finish the first schema review, and attach the rules, before any
other period's table exists. A copy of a table with no schema yet learns its
own schema from its own first file, which means another review. Load history
before the live period: the pre-load key check and the cross-period rules
compare a sender's file with its earlier periods.

## Before you start

    qctl auth me

`Role:` decides which steps you can run. A refusal exits 4.

| Step | Needs |
|---|---|
| Create the template table | `dataset:create`: ops, admin, member, agent |
| Look up destination and backup-settings IDs | `destination:list`, `backup:list`: not agent or external |
| Create the series, add tables, lock periods | `deliverable:admin`: ops, admin, member, editor, agent |
| Create a sender's intake | `source:create`, and grants on the series' tables (`qctl explain cloud-source --grep "Creating a series source"`) |
| Upload into a history period | `dataset:ingest:upload`, any role but external |
| Copy a table into a new period | `dataset:create` and `deliverable:admin` |
| Change a draft schema with a TableSchema apply | `migration:execute`: ops, admin, agent |

An agent cannot read destinations or backup settings: copy both IDs from an
existing table's `qctl get table <table> -o yaml`, or ask a person. An agent
can create the series. The creator of a table gets an owner grant on it, so an
intake created while the template table is the series' only table needs no
other grant.

## 1. Create the template table

```yaml
# claims.yaml
apiVersion: qluster.ai/v1
kind: Table
metadata:
  name: Claims
spec:
  destination_id: 3
  database_name: analytics
  table_name: claims
  backup_settings_id: 1
  data_loading_process: mirror   # optional; keeps the quick create
```

    qctl apply -f claims.yaml --yes
    qctl describe table Claims

This short form takes the **quick create**, the web app's new-table create.
Any other `spec` key, `settings_model.key_columns` included, takes the full
create, whose settings start from other defaults, month-first date formats
only among them (`qctl guide onboard-table --section "Write a Table
manifest"`). Leave key columns to the first schema
review below. Note the table's ID: the series renames the table, and every
step below names it by ID.

## 2. Create the series

```yaml
# claims-series.yaml
apiVersion: qluster.ai/v1
kind: TableSeries
metadata:
  name: Claims
spec:
  frequency: semiannual          # monthly (default), quarterly or semiannual
  first_period_key: 2026-H1      # first period files are expected for
  members:
    - table: 42                  # the template table's ID
      period_key: 2024-H2
```

    qctl diff -f claims-series.yaml
    qctl apply -f claims-series.yaml --yes
    qctl get table-series Claims -o name

A period key is `YYYY-MM` monthly, `YYYY-QN` quarterly or `YYYY-HN`
semiannual (`2026-H1` is January to June). The server derives the dates from
the key and renames each member table `<series> · <label>`, here
`Claims · 2024-H2`, so name members by table ID.

Give the template table the key of the period whose files you will review
first. With history to load, make that the oldest history period, so the
review and every load run oldest first. `first_period_key`
is the first period any intake is expected for; leave it out and each intake's
own `start_period_key` decides. The frequency cannot change once the series
has a table. `-o name` prints `table-series/<uuid>`: the UUID is what each
intake's `table_series_id` takes.

## 3. One intake per sender

```yaml
# claims-broker-a.yaml
apiVersion: qluster.ai/v1
kind: CloudSource
metadata:
  name: claims-broker-a
spec:
  dataset_id: 42                         # the template table
  data_source_type: qluster_ui           # a portal intake: files are uploaded
  table_series_id: 6f1c2b4e-0d3a-4c5b-9e8f-7a6b5c4d3e2f
  routing_mode: uploader_chooses         # the uploader names the period
  start_period_key: 2026-H1              # first period this sender delivers live
  settings_overrides:
    date_formats: ["%d/%m/%y"]           # writes 31/12/24, a form the quick list lacks
```

    qctl apply -f claims-broker-a.yaml --yes
    qctl describe cloud-source <id>

One file per sender, applied one at a time: `qctl diff -f` takes neither a
`CloudSource` nor a file of several documents. A create asks nothing. For an
update, start from `qctl get cloud-source <id> -o yaml` and run `qctl apply
-f` without `--yes` first: it lists the changes and asks, and off a terminal
it exits 2 without writing, which is the preview.

- `dataset_id` is a table of the series, and only a create sets
  `table_series_id`.
- `routing_mode` picks each file's period. `uploader_chooses` lets the
  uploader name it (a portal picker, or `upload file --period`); `file_name`
  needs a `routing_pattern`, `column` a `routing_column`, and
  `latest_unlocked` takes the newest unlocked period.
- The intake is expected for the periods from the later of the series'
  `first_period_key` and its own `start_period_key` through its
  `end_period_key` (null: no end) or the period holding today. Periods before
  that start are the sender's **history periods**. With neither key set, the
  intake is expected for no period, but an intake created active, or enabled,
  with no `start_period_key` gets one from the server: the first period whose
  broker due date is today or later. The web app never sets it.
- Set `start_period_key` yourself and keep it in every manifest you
  re-apply: an update clears a `start_period_key`, `end_period_key` or
  `settings_overrides` key the manifest leaves out, and the server does not
  set the start again on an intake that stays active.
- `describe cloud-source` shows the stored keys on its `Intake:` line.

### Dates

ISO 8601 dates always parse. Other text in a `Date` column is read with the
formats the column learned when files were profiled, which
`qctl get table-schema 42 -v` lists, and the table's `date_formats`, which a
Table manifest cannot set. An intake's `settings_overrides.date_formats`
changes the order for that intake's files only: a format it names that the
table's list lacks is tried first, a format the list already holds gains
nothing, and naming any reorders the rest of the list (`qctl explain
cloud-source --grep date_formats`).

On the quick create of section 1, the list holds both `%m/%d/%Y` and
`%d/%m/%Y`, so an intake cannot make an ambiguous `03/04/2025` read day
first: whichever of the two the column learned (the last listed, if both)
decides it for every sender, and an intake's `date_formats` can only turn it
month first. Give an intake `date_formats` only for a form the list lacks,
such as `%d/%m/%y` for a sender writing `31/12/24`, which the list would read
as 2031-12-24.

On a full create, the list is month first. A sender writing dates day first
needs `%d/%m/%Y` (or its own form) in its intake's `date_formats`; its files
are then read day first, and those of intakes without `date_formats` month
first. Set it before the sender's first file arrives: profiling reads the
intake's formats too, and without them a value such as `31/12/2024` matches
no format, so the column can come out `String`. Leave month-first intakes
without `date_formats`.

A portal intake can also take its sender's files by email: `qctl explain
email-sender`.

## 4. First file and first schema review

Upload the first files into the template table's period, each through its
sender's intake:

    qctl upload file ./broker-a-claims-2024-H2.csv --cloud-source-id 41 --period 2024-H2 --yes
    qctl upload file ./broker-b-claims-2024-H2.csv --cloud-source-id 43 --period 2024-H2 --yes

The table has no schema yet. Until its first migration applies, profiling
reads each of the first three files the table receives, and the draft schema
and the rule suggestions come from those files. They wait on alerts,
`initial_fields` (map the column names) and `needs_review_migration` (approve
the draft) among them: `qctl guide manage-files --section "first upload"`
walks those. Files from two or three different senders let the draft see more
than one sender's columns and values. Here 2024-H2 is a history period of
every sender (section 5), so an internal user uploads them.

Before you approve, check four things.

**The draft's fields against the file headers.** A column that is empty or a
null marker in every row of every profiled file gets no field in the draft,
although `qctl describe alert <id>` on the `initial_fields` alert still shows
its header in `field_name`. By default a later file with a value there is
stopped by `unexpected_field_name`. Add the column to the draft as
`type: Text` with a TableSchema apply (`qctl guide inspect-schema --section
"Change the schema"`).

    qctl get table-schema 42

**Column types.** A TableSchema block that changes `type` keeps the column's
current `args`, and `args: null` counts as leaving them out: state `args` when
changing to `String` or `Decimal`, and read them in the `request body:` that
`qctl diff -f` prints. A manifest cannot cleanly turn a `String` column into a
`Date` one, so on a full create give a day-first intake its date formats
before its first file arrives (Dates, above) rather than retyping afterwards.

**Profiling suggestions.** Profiling proposes rules from the files it read, so
on a series they can hold only those senders' values (allowed values,
countries, currencies). `apply_migration` accepts every pending create
suggestion staged against the draft, so settle each one first: widen an
allowed-values rule to every sender's values, or dismiss it. A dismissal also
stops later profiles of the table from suggesting that rule revision for any
column, and `--source profiling` in place of an id dismisses them all.

    qctl get rule-suggestions 42 --source profiling --show-params
    qctl suggestion edit <suggestion-id> --table-id 42 --set-param allowed='["BR","AR","MX"]'
    qctl suggestion dismiss <suggestion-id> --table-id 42 --yes

**Key columns.** On a `mirror` or append table, `describe table-schema` shows
the key step and the key candidates, counted on the first profiled file.
Applying locks the key columns, and every period table copied from this one
gets them.

    qctl describe table-schema 42
    qctl alert resolve <alert-id> --action apply_migration --key-columns claim_id --yes

What each gotcha means for the table and its alerts: `qctl explain
table-schema` and `qctl explain alert`. Then attach the series' rules to this
table (`qctl guide instantiate-rule`), so every period copied from it carries
them.

## 5. History periods

A history period is one before the sender's first expected period. Load the
template period's remaining files, then each later history period, oldest
first, with `--period` through each sender's intake:

    qctl upload file ./broker-a-claims-2025-H1.csv --cloud-source-id 41 --period 2025-H1 --yes
    qctl upload file ./broker-b-claims-2025-H1.csv --cloud-source-id 43 --period 2025-H1 --yes

Only an internal user may name a history period; an external user gets a 400.
When the period has no table yet, the server creates it, copying the table of
the series' latest period, as long as the period starts no later than the
period holding today; you also need access to the table it copies. A copy
carries no files, so each period starts empty.

    qctl get table-series Claims

lists the periods and their tables.

## 6. The live period

An upload to a period the intake is expected for creates that period's table
the same way, so the first live file creates it:

    qctl upload file ./broker-a-claims-2026-H1.csv --cloud-source-id 41 --period 2026-H1 --yes

To create it before any file arrives, as the web app's "Prepare another
period" does, copy the latest period's table into the series:

    qctl copy table --table-id <latest-period-table-id> --series Claims --period-key 2026-H1 --yes

The series' intakes already cover the new period; do not copy them with
`--data-sources-file`. An intake is also expected for every later period up
to the one holding today; its `end_period_key` stops that, keeping later
periods off the submission board.

## 7. Lock a period

    qctl table-series lock Claims --period 2025-H1 --yes

A locked period refuses uploads, row edits, and rule and suggestion changes
(409 `PERIOD_LOCKED`), and no file is routed to it. Lock each history period
once its files have loaded, and the live period once it is complete. A lock is
refused while the period's jobs are running (409 `PERIOD_HAS_ACTIVE_JOBS`):
wait and retry. `qctl table-series unlock` reopens one.

## 8. Held replacements

A second file from the same intake for a period that has already loaded one
replaces it; on the two append processes only a file of the same name does.
Unless the upload confirms the replacement, ingestion holds the file on a
`preload_check_held` alert with a `replaces_loaded_file` finding. `upload
file` asks before it publishes such a file; `--yes` does not answer that
question, so a script names the loaded file it replaces:

    qctl upload file ./broker-a-claims-2026-H1-v2.csv --cloud-source-id 41 --period 2026-H1 --yes --replaces 812

Decide a held file once, with one of the actions its alert lists:

    qctl get alerts --series Claims --issue-type preload_check_held
    qctl describe alert <alert-id>
    qctl alert resolve <alert-id> --action release_held_file --yes
    qctl alert resolve <alert-id> --action reject_held_file --yes

`release_held_file` loads it in place of the loaded file. `reject_held_file`
never loads it, and on a protected context it also needs `--context <name>`.
`send_held_file_to_period` routes it to another period. It takes the period
key in `new_value`, so write its manifest, fill in `new_value`, then send it:

    qctl alert resolve <alert-id> --action send_held_file_to_period --dry-run > send.yaml
    qctl alert resolve -f send.yaml --yes

## 9. Submission statuses

    qctl get submission-statuses --series Claims
    qctl get submission-statuses --cloud-source-id 41

The series board lists one row per intake expected for the period being
collected (`--period` picks another); `--cloud-source-id` lists one intake
across the periods it is expected for, so history periods are not on either.
A status is `expected`, `late`, `received`, `clean`, `received_not_loaded`,
`on_hold`, `nil` or `waived`: `qctl explain submission-status`.

## See also

- `qctl explain table-series`
- `qctl explain cloud-source`
- `qctl explain table-copy`
- `qctl guide onboard-table`
- `qctl guide manage-files`
- `qctl guide inspect-schema`
- `qctl guide deliverables`
