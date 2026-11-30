---
summary: a table's settings model and ingestion configuration
aliases: []
kind:
schema: openapi:SettingsSchema
guide: onboard-table
signature: 2394bea
---

## USAGE

    qctl get table-config [table]

## EXAMPLES

    # the settings model and everything around it
    qctl get table-config orders

    # address the table by the flag pair instead of positionally
    qctl get table-config --table orders

    # machine-readable, for diffing two tables' ingestion settings
    qctl get table-config orders -o yaml

## GOTCHAS

- `table-config` is a qctl view, not a backend resource: it re-projects the same `GET /datasets/{id}` response that `qctl get table -o yaml` turns into a manifest, so their shared settings fields never disagree and neither costs an extra request.
- it is read-only — there is no `apply table-config`. To change any of it, edit the `spec` of `qctl get table <table> -o yaml` and run `qctl apply table -f <file>`; the settings model lives under `spec.settings_model` there.
- `qctl describe table` deliberately does not show this. It showed the settings model and no column names until 2026-08-03, which is the reason this command exists.

## SEE ALSO

- `qctl explain table`
- `qctl get table-schema <table>`
- `qctl guide onboard-table`
