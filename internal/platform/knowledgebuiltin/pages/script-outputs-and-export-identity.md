# Script outputs: export identity, stable names, and dated series

`platform.export(name, rows, format=...)` is how a managed script produces an
OUTPUT: a thing the platform keeps, versions, and records on the run. Where it
lands and what identity it keeps are decided by two things you choose: the
destination and the name.

It is not the only way a script writes. A script calls the tools its author can
call, so `platform.call("s3_object", {"action": "put", ...})` or `platform.call("trino_execute",
...)` writes too — but what those produce is not an output in this sense: it is
not versioned, it does not appear on the run as an output, and it is recorded in
the audit log like any other tool call. Use `platform.export` for the thing the
report IS; use a tool call for a side effect somewhere else.

## Why your export is not a new asset every day

Output identity at the portal is stable: the pair of **(script, output name)**
maps to **one** asset, and each run writes a new version of it. Two patterns
follow, and both are legitimate — choose by what the output is for:

- **A stable name is a refresh.** `platform.export(name="weekly-sales", ...)`
  keeps one asset with its URL, its shares, and its whole version history; a
  year of runs leaves one asset with a year of versions. Use it for the living
  report or dashboard people bookmark and share.
- **A dated series is an archive.** Composing the period into the name —
  `"sales-{}".format(run.params["report_date"])` — produces one asset per
  period, each frozen as of its run. Use it when each period's output is a
  separate deliverable (a monthly close, a statement), not a newer copy of the
  same thing.

```mermaid
flowchart LR
  subgraph stable["stable name: a refresh"]
    S1["run Mon"] --> A1["asset weekly-sales"]
    S2["run Tue"] --> A1
    S3["run Wed"] --> A1
    A1 --> V["v1, v2, v3<br/>one URL, one set of shares"]
  end
  subgraph dated["dated name: an archive"]
    D1["run Mon"] --> B1["asset sales-2026-08-24"]
    D2["run Tue"] --> B2["asset sales-2026-08-25"]
    D3["run Wed"] --> B3["asset sales-2026-08-26"]
  end
```

If you see a new asset appearing every morning and expected one asset gaining
versions, the name is changing per run; make it a literal.

## rows: a table or a document, decided by format

`rows` carries the content in one of two shapes, and the declared format
decides which are valid:

- **A list of dicts**, serialized in the declared format. `csv` and `json`
  accept **only** this shape — passing a string body to `format="csv"` or
  `"json"` is refused, so a data feed another system parses stays well-formed
  by construction.
- **A string body, written verbatim**, so a script can compose a document: an
  HTML or JSX dashboard, a prose report, a hand-assembled markdown page, a
  Vega-Lite spec (`vegalite`) or a Graphviz graph (`dot`) the portal draws.
  `html`, `jsx`, `vegalite` and `dot` accept **only** a string body; `markdown`
  and `text` accept either.

So: tabular data goes out as `csv` or `json` from a list of dicts; a composed
document goes out as `html`, `jsx`, `markdown`, `text`, `vegalite` or `dot`
from a string. An
empty document body is refused rather than published, so a conditionally
assembled document that ends up blank fails the run loudly instead of silently
replacing the current version of a shared dashboard.

Composing the whole document is one of three shapes a document output takes;
the others leave the presentation where a person can edit it and move only the
data. Which one fits is decided before the script is written; see
mcp:knowledge_page:platform-semi-dynamic-dashboards for the discriminator.

## An exported asset is something other documents can reference

A stable output name gives the asset a durable identity, and that is what makes
it usable as a data file: another asset can name it with its
`mcp:asset:<id>` reference and load it at render time, and each load gets the
content the latest run wrote. So a script that exports `format="json"` under a
stable name is publishing a feed, not only a file people download — one
dashboard, or several, can read it with no run of their own and no re-save.

A dated series is the wrong target for that: each run makes a NEW asset with a
new id, so a reference to yesterday's stays pinned to yesterday's data. Point a
reference at a stable name, and use the dated series for the archive.

mcp:knowledge_page:platform-asset-references-and-the-refresh-loop covers
declaring the reference, and the same page covers the other direction: a script
writing a managed resource with `manage_resource replace_content`, which keeps
one file's id and URI across every refresh.

## The zero-data guard

The zero-rows case is yours to decide, and deciding it explicitly is the idiom:

```python
rows = platform.query(connection="warehouse", sql="SELECT ...")["rows"]
if not rows:
    fail("no rows for {}; refusing to overwrite the current version".format(run.params["day"]))
platform.export(name="weekly-sales", rows=rows, format="csv")
```

Publish the empty structure when empty is a true answer; `fail("why")` when it
means the upstream data is missing and the current version should stand. A
failed run is recorded with its reason; a silently empty publish is not.

## Destinations

`destination` defaults to `portal` (the versioned asset). A bucket destination
the deployment declares in configuration (`scripts.destinations`) receives the
same bytes instead; the script names only the destination — the connection,
bucket, and prefix come from the configuration. That declaration bounds where an
EXPORT may address, which is not the same as bounding the script: a persona
holding an S3 connection reaches `s3_object` directly. What the
configuration buys is that a named destination can be repointed without touching
the script. `destination`, `key`, `scope` and `scope_id` must be
passed **by name**, not positionally. One output name may be written once per destination
in a run, so sending one result to the portal and to a bucket is two calls with
one name.

`resources` writes the platform's managed-resource library instead, at the
path `key` names (`key="datasets/orders.csv"`, folder and filename; a filename alone is the top level). The path is
the file's identity: the same key next run records the next version of the same
file, and the export record carries its `resource_id`, `reference`, `uri`,
`version`, and the `scope` and `scope_id` of the library it is in.

Without `scope` the file lands in the library of the person the run acts for.
`scope` and `scope_id` file it in another library, read the way
`manage_resource` reads them:

```python
platform.export(
    "Daily orders",
    rows,
    format = "csv",
    destination = "resources",
    key = "reports/orders/daily.csv",
    scope = "global",          # user (default) | persona | project | global
    append = True,
)
```

`scope="persona"` takes `scope_id`, the persona whose library it is;
`scope="project"` takes the project's id, and `manage_project` get returns both
as `resources_folder`;
`scope="user"` with a `scope_id` is another person's library. A run writes only
where the person it acts for may (their roles at save time): a persona library
needs that persona's admin or a platform administrator, a project's folder a
Lead or Member of the project, the global library a platform administrator. A save that names a library its author cannot write is
refused, naming the library, and a run whose author has since lost the
authority fails naming it, writing nothing. `scope` and `scope_id` are passed by
name and written out as strings, so where a script writes is readable from its
source; `validate` lists them under `resource_libraries`. With `append=True`
the first call fixes the scope with the key.

`platform.copy_out(connection, name, sql, ...)` writes a query on an
application database as an output the same way: the same name, destination,
key, library and register= rules, every row of the result as CSV or COPY's
text format, streamed from the database without becoming the script's values.
It is the path for a result larger than a query's row cap.

In a draft run nothing is written anywhere: each export reports the shape and
size it would have, and a `resources` export the library it would go in.
