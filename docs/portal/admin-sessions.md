---
description: "Sessions and calls in the admin portal: who was working, what they ran, and what came of it."
---

# Sessions and Calls

Two views over the same audit rows: grouped into the sessions that produced them, and listed as the individual calls.

## Sessions

The Sessions page is the platform's work, grouped by who was doing it. The Events tab answers "what happened on the platform"; this answers "what was this person working on".

![Sessions](../images/screenshots/light/admin-admin-sessions-light.webp#only-light)![Sessions](../images/screenshots/dark/admin-admin-sessions-dark.webp#only-dark)

A session is read back from the audit log rather than stored, so the list outlives the session record itself and reaches as far back as audit retention. Each row says what the session was about, when it was last active, the person, its kind (**With an assistant**, **From the portal**, **Automation**, **Other**; see [the kinds](../server/audit.md#sessions-read-back-from-the-log)), how many calls it made, how many failed, and what it saved. The person is the [principal](../server/audit.md#who-made-the-call), so an automation's session reads as that automation rather than as its owner. The list is searched, sorted and narrowed by time, person, kind, persona, **With failures** and **Saved something**.

Clicking a row opens the session.

![Session detail](../images/screenshots/light/admin-admin-session-detail-light.webp#only-light)![Session detail](../images/screenshots/dark/admin-admin-session-detail-dark.webp#only-dark)

The page says who ran it, when it began, how long it took and how many steps failed. Below:

- **Steps**: what was done, in order, with the [reason](../server/audit.md#why-a-call-happened) the assistant stated, the tool, the connection, the result and the time it took. A step opens beside the list with what was sent, why it failed, and the way to its call; **Run again in "Try it"** opens the tool with the same arguments.
- **What it saved**: the assets, and the insights with how each stands.

## Calls

The Calls page is every data-access call the platform recorded, across every caller: each query against a query engine and each invocation through the API gateway, with the reason its caller stated and what came of the result. Where Sessions answers "what was this person working on", this answers "which queries actually earned their keep".

![Calls](../images/screenshots/light/admin-admin-calls-light.webp#only-light)![Calls](../images/screenshots/dark/admin-admin-calls-dark.webp#only-dark)

A record is derived from the audit log and kept in its own table, because the two are kept for different reasons: audit retention is the deployment's history window, while a query worth reusing is worth keeping as long as it is worth running. What is not stored is the outcome. `satisfied`, `failed`, `superseded` and `ran` are computed on every read from the call's own result, from whatever later **named** it, and from what the same session read afterwards, so an outcome can never disagree with the asset or the capture that gives it meaning. The four, and the words the page uses for them, are in [the user portal's Calls](activity.md#calls).

The list is narrowed by time, person, connection, result, kind and tool, and searched by the reason and what ran. The Person column names the [principal](../server/audit.md#who-made-the-call) that made the call. **Waiting for review** is the review queue: the calls that answered something and carry no decision yet. The view **Waiting for review, most used first** orders them by how many later sessions used them again, because a query a stranger re-ran is better evidence than one its own author vouched for. A call can be published or declined from its row or from its page.

Clicking a row opens the record.

![Call detail](../images/screenshots/light/admin-admin-call-detail-light.webp#only-light)![Call detail](../images/screenshots/dark/admin-admin-call-detail-dark.webp#only-dark)

The page has the result, how often it was used again, what ran, what was made from it, what it read, and the session it belongs to. While a call waits for review, a bar above it says which one of how many it is, with **Previous** and **Next**, and after a decision **Next one waiting**.

A satisfied record can be **published**:

- A **SQL** record becomes a curated query on every dataset the statement reads in the [platform catalog](../server/catalog.md), rather than on one of them, through the same catalog write `apply_knowledge` uses. The name comes from the stated purpose; the description carries the purpose, the session it came from, and how many later sessions re-ran it.
- An **API** record becomes a saved example on its endpoint, keyed by connection, which the next agent sees when it reads that endpoint's schema. What the request sent goes with it only when the person who publishes says so (`with_values`), without credentials.

A record that is not worth publishing is **declined**, with a reason if one is given, and stops being offered. Both decisions can be taken back at any time (`POST .../calls/{id}/unpublish` and `.../put-back`): any of them by an administrator, and by the person whose call it is only those they made themselves; a second decision on the same call is refused with 409 and names the first. A deployment with no platform catalog refuses a SQL promotion rather than reporting one that persisted nothing, and so does a statement none of whose datasets the catalog holds.

The catalog is written from the audit pipeline, so it exists exactly where audit does: a deployment with no database, or with `audit.enabled: false`, records no calls and serves no call pages.

Records are swept by what they came to rather than by age alone. A record that answered something, was promoted, was declined, or was re-run by another session is kept for as long as the deployment runs; a query that ran and came to nothing ages out after `calls.retention_days` (90 by default).

A deployment can also declare that a persona is machinery, by checking **Service account** on the persona (or naming it in `calls.exclude_personas`): an automated system driving ingestion through the same tools people use writes a record per fetch that nobody re-runs, and those calls are then audited exactly as before and never cataloged, so they appear on no call page. The Indexing page's **Top callers** list shows which caller and persona hold most of the catalog. See [Call Catalog Configuration](../server/configuration.md#call-catalog-configuration).

