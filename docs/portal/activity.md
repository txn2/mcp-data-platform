---
description: "The portal's Activity section: your sessions, the calls they made, and what each one was for."
---

# Activity

Activity has three tabs: **Overview**, your calls in numbers; **Sessions**, the conversations and runs they belong to; and **Calls**, each query and API request. Each tab has an address of its own, and a number leads to the calls behind it.

## Overview

The Overview counts everything you and your assistants ran in a time: the last hour, 24 hours, 7 days (the time it opens on), 30 days, or dates of your own. Days are whole days in your time zone, and today counts up to now. Each time is compared with the same length of time before it, up to the same time of day, as far back as the platform keeps history.

![Activity](../images/screenshots/light/user-activity-light.webp#only-light)![Activity](../images/screenshots/dark/user-activity-dark.webp#only-dark)

- **Calls**, **Failed** and **Usual time**: how many, how many failed, and the time that half of them took less than, with the time that 19 of 20 took less than.
- **Calls** and **How long they took**: the same for each day or hour. Both charts can be read as a table.
- **Most used**: the tools with the most calls. One whose calls are in the Calls tab opens them.
- **Took longest**: the five slowest, each opening its call or its session.

Every tool call counts here, and the Calls tab lists queries and API requests only, so it can show fewer. It is read from `GET /api/v1/portal/activity/summary`.

## Sessions

The Sessions tab lists the sessions you ran, most recently active first. A session is every tool call sharing one session id, so it can be read back long after it ended, for as long as this platform keeps audit history, and after its own session record has expired.

![Sessions](../images/screenshots/light/user-my-sessions-light.webp#only-light)![Sessions](../images/screenshots/dark/user-my-sessions-dark.webp#only-dark)

Each row says what the session was about (the first reason an assistant gave, else the title of the tool that was used first), when it was last active, its kind, how many calls it made, how many failed, and what it saved. It can be searched by the words of that title or by session number, sorted by the columns beside it, and narrowed by time, kind (**With an assistant**, **From the portal**, **Automation**, **Other**), **With failures**, **Saved something** and persona. A set of filters can be saved as a view.

There is no filter for a person, and no column: this list is always your own. A session id belonging to someone else is answered as not found, the same answer an id that was never used gets. Administrators read every session in [Admin > Sessions](admin-sessions.md).

![A session](../images/screenshots/light/user-my-session-detail-light.webp#only-light)![A session](../images/screenshots/dark/user-my-session-detail-dark.webp#only-dark)

The session's page has what was done, in order: each step with the reason stated for it, the tool and connection, whether it worked, and how long it took. A step opens beside the list with what was sent and, when it failed, why; its call opens from there. **What it saved** lists the assets and the insights, each with how it stands. A session that is still running reads itself again.

The session detail is addressable, so you can bookmark it or hand it to a colleague — though a colleague who is not an administrator will get a not-found, since a session opens only for the person who ran it.

An agent recalls the same sessions the same way you read them: `search` finds them by what their calls said they were for, and `fetch mcp:session:<id>` opens one. The scope is the same one this list applies, so an agent recalls the sessions of the person it is acting for and no one else's. See [Recalling a session](../knowledge/overview.md#recalling-a-session).

## Calls

The Calls tab is the catalog of data-access calls you have made: every query against a query engine and every invocation through the API gateway, kept with the reason stated for it and what came of the result.

![Calls](../images/screenshots/light/user-my-calls-light.webp#only-light)![Calls](../images/screenshots/dark/user-my-calls-dark.webp#only-dark)

Each row leads with the reason for the call, or with what ran where none was given. **Result** is what the catalog exists for, and it is derived on every read rather than stored:

| Result | In the API | What it means |
|--------|------------|---------------|
| **Used** | `satisfied` | Something was built from the call and **named** it: an asset or a capture whose `sources` cite it, or an export citing the statement it streamed |
| **Failed** | `failed` | The call returned an error |
| **Replaced** | `superseded` | A later **read** in the same session addressed the same resource, and nothing was built from this one |
| **Ran** | `ran` | The call succeeded and nothing has come of it yet |

Deriving the outcome rather than storing it means it can never be stale with respect to the asset or the capture that gives it meaning: save an asset citing a query and the query reads satisfied on the next read, with no backfill and nothing to recompute.

Two limits on the rule are worth stating, because their absence produced wrong outcomes:

- **Naming, not proximity.** An asset saved without a `sources` argument still records every call the session made in its [provenance](../server/provenance.md), and that record is not a claim about any one of them. Those calls read `ran`. What makes a call `satisfied` is an artifact naming it.
- **Supersession is read-shaped, over a resolved resource.** A later read of the same thing is a better answer to the same question; a mutation is not a better version of an earlier mutation. And the resource a call addressed includes the values it resolved its path with, so a call against one script is never reported as having been replaced by the same call against another. A call whose target cannot tell it apart from a different call is never declared superseded.

A call to an API connection that [does not keep its call arguments](../server/api-gateway.md#keep-call-arguments) is listed with its operation, and its page says that the request was not recorded.

**Targets** are what a record is found by from a dataset. A SQL record's targets are the `mcp:dataset:(trino,...)` references of the tables its statement reads; a table named as `schema.table` or by its name alone is completed with the connection's configured catalog and schema, which is what the query engine resolves it against. An API record carries its resource target (`api:<connection>:<operation with its path values>`), which is what tells two calls apart, and the `mcp:dataset:(api,<connection>,<operation id>)` reference of the operation it addressed, found from the operation id it named or from its method and path, so a lookup by the operation's catalog reference finds it (`GET /api/v1/admin/calls?target=<reference>`).

**Used again in** is the other column worth reading. It counts the later sessions that found the record and then ran what it holds: the same statement, or the same API resource, over the same connection. A session running its own query again does not count, and neither does an identical query written independently: without the sighting, nothing says this record led to it. It is the one signal on a record that a stranger, and not its author, found it worth running.

`search` finds your successful calls by their words and by their meaning, scored as the other sources are: `0.6 * semantic + 0.4 * lexical`, the cosine mapped onto 0 to 1 and the lexical term 1 when the call's purpose, statement or request line matches the query. A call the embedding service has not reached yet is scored at a cosine of zero, so a word only it contains still ranks it above every call that matches none of the query's words, however near in meaning (#2251).

A call that nobody used is deleted after the number of days the page names. The list is searched by the reason and by what ran, and narrowed by time, connection, result, kind and tool. **Waiting for review** keeps the calls that answered something and have not been published or declined, and the view **Waiting for review, most used first** puts the ones others ran again on top. There is no filter for a person: this list is always your own, and another person's record id is answered as not found.

Click a row to open the call.

![A call](../images/screenshots/light/user-my-call-detail-light.webp#only-light)![A call](../images/screenshots/dark/user-my-call-detail-dark.webp#only-dark)

The call's page shows what ran, why it failed when it did, the results made from it, the tables it read (each opening its catalog page), the operation an API request called (opening it in APIs), the files it sent, the session it belongs to, and **Copy the reference** for the `mcp:call:<id>` reference an assistant uses it by.

A call that was used can be **published**, after a question that shows what ran. A query becomes a curated query on every catalog dataset it reads; an API call becomes a saved example on its endpoint, shown to whoever reads that endpoint's schema next. For an API call the question shows what the request sent, without credentials: everyone who can use the API sees these values with the example, unless you leave them out. Examples published before v1.200.0 have no values. Results are never published. **Decline** takes it off the list of what waits for review, with a reason if you give one. Both can be taken back at any time: **Take it back** on a published call, **Put it back for review** on a declined one, or **Undo** right after. What an administrator decided about your call, only an administrator takes back. A call that cannot be published says why. If somebody decided first, their answer is shown and yours changes nothing.
