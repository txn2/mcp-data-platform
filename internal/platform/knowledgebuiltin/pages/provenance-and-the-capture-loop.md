# Provenance, call references, and the capture loop

Every data-access call you make through this platform mints a record, every
asset you save says which calls produced it, and knowledge worth keeping can be
captured, reviewed, and promoted into the catalog. This page is how those three
fit together and what you should do at each step.

## Name your sources

Every data call's result carries its own identifier:

```json
{"call_reference": {"call_id": "8kQ2f1uVQ2S1p0aT4Hn2Zw", "reference": "mcp:call:8kQ2f1uVQ2S1p0aT4Hn2Zw"}}
```

Passing those ids as `sources` on `save_asset`, on a `manage_asset` content
edit, or on `memory_capture` records exactly the calls that produced the
content. Without them, the asset's capture defaults to every data call the
session made since its previous capture — a record of what the session did, not
a claim about what produced the asset. Naming is the only evidence the platform
has that a call answered anything: a named call reads as `satisfied` in the
call catalog and lists the asset as its artifact; a call the default window
swept up merely reads `ran`.

A cited id resolves only among your own calls, and `trino_export` /
`api_export` name their own statement automatically — the statement is the
content, so those need no `sources`.

## What a capture holds

A capture stores both references (the audit event ids) and a snapshot of the
calls as they stood at write time: kind, tool, connection, statement or request
line, stated purpose, outcome, and timing. For an API call the request is the
path it addressed with the values it passed substituted in, the query string it
sent, and its request body, so two calls to one operation read differently. Failed calls are captured too, with
their error — a query that failed is part of how an answer was reached. The
snapshot outlives audit retention, so an old asset can still answer "what fed
this?" after its audit rows aged out.

The **purpose** on each call is the one sentence you state when making it. It
is why an asset can say not only what ran but what it was for; write it for the
person who will read the provenance panel, not for the tool.

## What a capture holds and what it must not

A capture records a fact about the data, never the data itself. Knowledge is
read by every persona, including those that cannot query the source a fact came
from, so a result copied into a capture escapes that source's access control,
and it goes stale the moment the source changes. Record the method (source,
join, filter, unit, trap) with the `mcp:call:<id>` that proves it, and a reader
with access re-runs it at the source. Totals, counts, averages, shares,
rankings, comparisons, per-entity figures and row values do not belong in a
capture; a number belongs only when it is a stable definition, such as a
divisor, a code or a threshold.

Before: "Q3 revenue in the west region was $4.2M, up 12% on Q2."

After: "Regional revenue comes from `sales.orders` joined to `stores` on
`store_id`; `amount` is in cents and excludes returns, so divide by 100 and
subtract `returns.amount` for net revenue."

The same rule holds at review: `apply_knowledge` shares what it applies with
every persona, so a reviewer strips figures and row values before applying and
rejects an insight that is only figures.

## The capture loop: from conversation to catalog

Domain knowledge shared during a session — what a column actually means, which
table is reliable, how a metric is calculated — evaporates when the session
ends unless it is captured:

```mermaid
flowchart LR
  S["session: a query answers,<br/>a colleague explains a column"] --> C["memory_capture<br/>insight status: pending"]
  C --> R{"admin review"}
  R -- rejected --> X["nothing mutates<br/>the catalog"]
  R -- approved --> P["apply_knowledge"]
  P --> D["catalog curation,<br/>recorded as a changeset<br/>that can be rolled back"]
  P --> K["a knowledge page,<br/>found-or-created by slug"]
  D --> F["search and fetch<br/>find it next time"]
  K --> F
```

1. **Capture** it with `memory_capture` when it surfaces. Reviewed classes
   (`business_knowledge`, `schema_entity`, `operational_rule`) create insights
   with status `pending`; nothing mutates catalog state yet.
2. **Review**: an admin approves or rejects pending insights, via
   `apply_knowledge` or the portal. `bulk_review itemize=true` lists each
   insight with `candidate_pages`, the knowledge pages it is closest to, and
   `sections`, the part of each page it would change. An insight that updates
   an existing page is applied to that page: an edit with `replace_section`,
   the section's `heading`, and the candidate's `version` as `base_version`.
   The list counts what an insight suggests; `insight_ids` returns the insights
   named with their `suggested_actions`, which `fetch` gives only for your own
   and for applied ones. Send the insight's `version` with a decision on it: one
   that was corrected or decided since you read it is then left as it is, and the
   answer names who changed it.
3. **Promote**: `apply_knowledge` applies approved insights — to the catalog as
   curation changes (recorded as changesets, so they can be rolled back), or to
   a knowledge page (find-or-create by slug, so a topic consolidates onto one
   living page instead of accumulating near-duplicates).
   To change part of a page that exists, send `page` with its `id` and `edits`; what you
   do not send stays as it is.
   When one fact changes several places, send them together as `targets`: each
   a catalog entity with its `changes` or a `page`. All are written or none is,
   the error names every target it refused, and one changeset rolls all of them
   back. A page in the list can cite another the same call creates.

Promoted knowledge is then found the way everything is found: `search` fans
across knowledge pages, memory, insights, the technical catalog, assets, and
more, and `fetch` dereferences any result. Capture what you learned when a
query failed and a later one worked — the platform also mints some of those
corrections automatically, but only for a narrow class of errors, and a stated
correction with its reasoning is better evidence than a mined one.

What is worth capturing: a definition, a convention, how an official figure is
computed, who owns a dataset, a trap that cost a retry. What is not: a column
name you just corrected in your own query, or anything the table's schema
already says. When a memory you relied on turns out wrong or outdated, correct
it with `memory_manage` command `update`, or retire it with `forget`, so the
next session is not misled by it. You change the memories of the person you
work for; an administrator changes anybody's, and the author sees who did. The
text of an insight that is approved or applied is not changed that way: capture
the correction, and it is reviewed as the first one was.
