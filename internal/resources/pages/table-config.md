---
summary: a table's settings model and ingestion configuration
aliases: []
kind:
schema: openapi:SettingsSchema
guide: onboard-table
signature: 5541af8
---

## USAGE

    qctl get ignore-entries [table-id-or-name]
    qctl get table-config [table]

## EXAMPLES

    # the settings model and everything around it
    qctl get table-config orders

    # address the table by the flag pair instead of positionally
    qctl get table-config --table orders

    # machine-readable, for diffing two tables' ingestion settings
    qctl get table-config orders -o yaml

    # the column names and words the table and its cloud sources ignore, with who added each and why
    qctl get ignore-entries orders

    # same, with when and by what each was added, addressing the table by ID
    qctl get ignore-entries --table-id 42 -v

    # every entry as an unpaged List of raw records, provenance null where unknown
    qctl get ignore-entries orders -o yaml

## GOTCHAS

- `table-config` is a qctl view, not a backend resource: it re-projects the same `GET /datasets/{id}` response that `qctl get table -o yaml` turns into a manifest, so their shared settings fields never disagree and neither costs an extra request.
- it is read-only — there is no `apply table-config`. To change any of it, edit the `spec` of `qctl get table <table> -o yaml` and run `qctl apply table -f <file>`; the settings model lives under `spec.settings_model` there.
- `qctl describe table` deliberately does not show this. It showed the settings model and no column names until 2026-08-03, which is the reason this command exists.
- `get ignore-entries [table]` lists the table's ignored column names, then its ignore words, each in list order, then, by cloud source ID, each cloud source's ignored column names and then its ignored column ids, which are KIND `position` (`GET /datasets/{id}/ignore-entries`, which needs `dataset:read` and access to the table; an external user is refused with a 403, exit 4, and a table of another organization is a 404, exit 3). A file's own ignored names are not listed. HIDDEN-COLUMN is true only for a table name entry that names a column the table's schema marks deleted. Each entry's provenance says who added it, when, why and by what (`origin`), and is null when unknown, shown as `-`. [backend]
- `get ignore-entries` takes the table positionally or by `--table`/`--table-id`, never both; a missing or conflicting selector exits 2 before authentication. There is no paging: every entry comes back at once, and an empty list prints "No ignore entries" on stderr or an empty List under `-o json|yaml`.

## SEE ALSO

- `qctl explain table`
- `qctl get table-schema <table>`
- `qctl get dropped-columns <file-id>`
- `qctl guide onboard-table`
