---
summary: one execution of a table's rules — which pipeline run it was, the rule set it executed, and how many rows it found clean or bad
aliases:
kind:
schema:
guide:
signature: 8987763
---

## USAGE

    qctl describe rule-run <id>
    qctl get rule-runs [table-id-or-name]

## EXAMPLES

    # a table's rule runs, newest first
    qctl get rule-runs orders

    # only the missing-record passes of the last day
    qctl get rule-runs orders --run-kind missing_record --since 24h

    # the runs of one ingestion job, as the wire records
    qctl get rule-runs --table orders --ingestion-job-id 311 -o yaml

    # oldest first, by start time, two pages in
    qctl get rule-runs orders --order-by started_at --reverse --page 2

    # one run: its job, the manifest it executed, its counts and skip reason
    qctl describe rule-run 4711

    # the same with each rule's params, code digest and row filter
    qctl describe rule-run 4711 -v

    # the view as JSON
    qctl describe rule-run 4711 -o json

    # the runs as references, one per line
    qctl get rule-runs orders -o name

    # a reference goes straight back in: replay that run over its evidence rows
    qctl run rule-run-replay rule-run/4711

## GOTCHAS

- `get rule-runs` lists newest first by id and `--reverse` makes it oldest first; the route filters by run kind, ingestion job, composite run job and start time only, so there is no state, dry-run-job or skip-reason filter — filter `-o json` yourself. [backend]
- `--since` and `--until` bound the run's start time and are both inclusive; a run that started before `--since` and is still running is not listed. [backend]
- a `running` run shows 0 in every row count: the counts are written once, when the run finishes or fails, so a running run's zeros are not a result. [backend]
- `skip_reason` is set only on a `missing_record` run of a file released past a pre-load key-drop (`key_drop_released`) or no-data-rows (`no_data_rows_released`) hold; that run finishes with every count 0, expects no missing record, and deletes the cloud source's live placeholder rows in the table. Every other run's `skip_reason` is empty. [backend]
- JOB names the dry-run job, composite run job or ingestion job the run belonged to as a `kind/<id>` reference, which `qctl describe` takes; a run with none of the three shows `-`.
- `-o name` prints `rule-run/<id>`, which both `describe rule-run` and `run rule-run-replay` take; `run rule-run-replay` refuses a `rule-run-replay/<id>` reference with exit 2, because a replay id is not a rule-run id.
- `describe rule-run` lists the manifest's rules by position with their table-rule and rule-revision ids; `-v` adds each rule's `code_sha256`, `params`, `column_mapping` and `row_filter`, and the manifest's `environment`.
- `describe rule-run` of another organization's run is a 404 (exit 3), the same as a run that does not exist; reading either command needs `dataset:data:read` on the run's table. [backend]

## SEE ALSO

- `qctl explain rule-run-replay`
- `qctl explain data`
- `qctl explain ingestion-job`
