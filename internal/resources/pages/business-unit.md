---
summary: a named group of an organization's cloud sources, the ones one part of the business sends files through across table series
aliases:
kind: BusinessUnit
schema: openapi:BusinessUnitSchemaFull
guide:
signature: dd04d95
---

## USAGE

    qctl apply -f <file.yaml>   # kind: BusinessUnit
    qctl business-unit rename <code-or-id> <new-name>
    qctl create business-unit <code> --name <name>
    qctl diff -f <file.yaml>   # kind: BusinessUnit
    qctl get business-units [<code-or-id>...]

## EXAMPLES

    # list the organization's business units, ordered by code
    qctl get business-units

    # display two units, one named by code and one by id
    qctl get business-units MAR 0193c0de-1a2b-7c3d-8e4f-5a6b7c8d9e0f

    # create a unit (admin or ops)
    qctl create business-unit MAR --name Marine

    # give it a new name; its code never changes
    qctl business-unit rename MAR "Marine and Energy"

    # export one unit as an applyable manifest
    qctl get business-units MAR -o yaml > marine.yaml

    # preview, then apply a file of BusinessUnit documents
    qctl diff -f business-units.yaml
    qctl apply -f business-units.yaml

## GOTCHAS

- A business unit groups the cloud sources one part of the business sends files through, across table series. It grants no access and no permission: no role or grant is scoped to a unit. [backend]
- A code is unique within the organization and never changes: a rename takes only a name, and the server ignores a code sent beside it. Another organization may use the same code. Creating a code the organization already has answers 409 `ERR_DB_UNIQUE_VIOLATION` (exit 2), and qctl's hint names `qctl business-unit rename` and `qctl apply -f`. [backend]
- The server strips surrounding whitespace from a code and a name and refuses one that is then empty; it takes a code of at most 64 characters and a name of at most 255. qctl trims both itself and refuses an empty or longer one with exit 2 before any request. [backend]
- Creating a unit needs `business_unit:create` and renaming one `business_unit:edit`, which only admin and ops hold; any other role, agent included, is refused 403 (exit 4) and qctl names the permission and the roles that hold it. Listing needs `source:list`, but an external user is refused the list as well: 403 "Only users inside your organization can do this." [backend]
- The list is ordered by code, 50 units a page unless `--limit` says otherwise, with no maximum. There is no route that reads one unit and none that deletes one, so a unit stays once created. [backend]
- An argument shaped like a UUID names a unit by its id, and anything else by its code, so a code shaped like a UUID can only be named by its id. qctl finds a unit by reading the list a page of 1000 at a time until the unit appears; one the organization does not have exits 3, including another organization's id.
- A cloud source joins a unit through its CloudSource manifest: `spec.business_unit: <code>`, read as an argument here is read (a UUID-shaped value as the id), or `spec.business_unit_id: <id>`; a manifest with neither takes the source out of its unit. `qctl explain cloud-source` has the rules, and `qctl describe cloud-source` shows the unit.
- `qctl business-unit rename` to the unit's current name prints `business-unit/<code> unchanged` and sends nothing. `--page` and `--limit` beside named units in `get business-units` exit 2.
- A `kind: BusinessUnit` manifest names its unit by `metadata.code`, not `metadata.name`; the unit's name is `spec.name`, and `status` is read-only and ignored. `apply -f` creates the unit when the organization has no unit with that code, renames it when `spec.name` differs, and prints `business-unit/<code> created`, `renamed` or `unchanged`. `diff -f` prints each change and the request body, exit 1, or nothing, exit 0. Documents apply in file order.
- `get business-units -o yaml|json` prints one named unit as its manifest, which `apply -f` re-applies unchanged; a page or several named units print a `kind: List` of manifests, which `apply -f` does not take. `-o name` prints `business-unit/<id>`, which each business-unit argument takes.

## SEE ALSO

- `qctl explain cloud-source`
- `qctl create business-unit`
