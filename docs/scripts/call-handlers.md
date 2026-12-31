# Tool-call handlers

A tool-call handler is a managed script an administrator binds to a connection,
so that it runs for other people's calls on that connection (#2436, #2634,
#2635, #2437). There are three kinds, beside the [handlers](handlers.md) that
start a script (endpoint, schedule, webhook):

| Kind | Runs | The script defines | What it does |
|---|---|---|---|
| `policy` | Before each matched call, inline | `decide(call)` | Lets the call run, refuses it, or holds it for someone's approval |
| `transform` | After each matched call, inline, in the order an administrator sets | `transform(call, result)` | Changes what the caller gets: a tool's result, an export's file, a script's read of an application database |
| `watch` | After each matched call that succeeded, queued | `main()`, reading `run.call` | Runs the script once for the call, never delaying it |

```mermaid
flowchart LR
    C["a call on the connection"] --> A["authorization and the gates"]
    A --> P{"policies"}
    P -- deny --> D["POLICY_DENIED"]
    P -- require_approval --> H["held: the person is asked, or APPROVAL_REQUIRED"]
    P -- allow --> T["the tool"]
    T --> X["transforms, in order"]
    X --> R["the caller's result"]
    T -- succeeded --> W["watch runs queued"]
```

Only administrators add, change, turn on or off, or delete a tool-call handler,
and only administrators approve the version one runs. The script's owner, when
not an administrator, reads it on the script's page and changes nothing.

## Which calls it sees

The match is data the platform checks, never script:

- **connection**: the name a connection's calls carry, or a glob (`billing-*`).
  An MCP connection stored under one name whose `connection_name` its calls
  carry is named by its `connection_name`: a handler naming the stored name is
  refused, naming the one to use (#2649). The connection's page lists and tests
  its handlers under either name.
- **operations**: catalog operation ids (`addSubscribers`), tool names
  (`trino_query`), or `METHOD path` patterns (`POST /lists/*`, `PUT *`), each a
  glob; none matches every call on the connection. At most 50. A call is matched
  on the address it is sent to: `/lists/7`, `/%6Cists/7`, `/lists/7/` and the
  same path written as a whole URL are one operation.
- **who**: personas, people by address, or everyone (`everyone: true`); at most
  200. Everyone is a choice: a new handler with no personas, no people and no
  `everyone` is refused, and so is a change that empties both lists without it
  (#2650). A handler only ever sees calls the caller's persona already allows:
  authorization runs first.
- **conditions**: equality on a path parameter, a body field (a dotted path) or
  a query parameter, so a handler on one record does not run for every call on
  its operation; at most 10. A query parameter is read wherever the caller put
  it, in `query_params` or in the query of `path` (#3728), and one given more
  than once meets the condition when any of its values does.

Each replica keeps the enabled handlers in memory, read again on the
`call_handlers` notification a change sends, so a call on a connection no
handler names costs one lookup and nothing else: no database read and no script.
The handlers' layer reports its own time on every call, the call itself left
out, as `call_handlers_layer_seconds{matched}` in sub-millisecond buckets
(#2653): `matched="false"` is that lookup alone.

A script's application database statements bind straight to a pool and never
cross the `tools/call` chain, so the handlers are asked there too, on every path
a script has: `platform.query`, `platform.execute`, `platform.batch` (each
statement on its own SQL), everything inside `platform.transaction`,
`query_iter`, `copy_in`, `copy_out` and `platform.maintain`. A statement in a
transaction is matched under the operation the same statement has outside one:
`appdb.query` (`platform.query`, `tx.query`, `query_iter`), `appdb.execute`,
`appdb.batch`, `appdb.copy_in`, `appdb.copy_out` and `appdb.maintain`. Nobody can
be asked mid-run, so a statement a policy holds is refused, naming what holds it.

## The version it runs, and whose roles

A tool-call handler runs the highest version of its script approved for
handlers, with the roles of the administrator who approved it, recorded at the
decision. Adding or changing one checks that the version it will run (the latest
when `approve` is set or none is approved, else the approved one) defines its
kind's entry, `decide(call)`, `transform(call, result)` or `main()`, and refuses
it naming the version otherwise, the refusal a save of the script gives (#2650). An administrator's save of the script approves the version it saved
(recorded as self-approved), except when the script has code since the approved
version that somebody else saved and nobody approved. Then the save files a
request, and its answer (`handler_approval`) names the version and the person of
that code. An administrator who replaces the whole source with `update` and names
the version it is based on (`base_version`, or `If-Match` in the portal) has read
it, and approves the result. Anyone else's save files a request administrators
decide under **Approvals**. The approved version keeps running meanwhile. A
script nobody has approved runs nothing.

Its own tool calls go through the same chain as a person's, under those roles,
and are not evaluated by tool-call handlers. A policy or transform is read-only:
a write it attempts is refused and the run fails. Each has a time limit
(`timeout_ms`, default 2000, at most 60000).

## Policy

`decide(call)` returns one of:

- `platform.allow()`: the call may run.
- `platform.deny(reason)`: the call is refused, the caller told `reason`.
- `platform.require_approval(approvers, summary)`: the call waits for one of
  `approvers` (addresses or persona names; none, or `"administrators"`, is an
  administrator), the approver reading `summary` beside the platform's own
  rendering of the call.

`call` carries the tool, connection, operation, method, path, path parameters,
query (`query_params` and a query written in `path`, whose values are text), the
arguments as the caller sent them (a stored secret's
`{{secret:<name>}}` placeholder, never its value), the body read as the value it
holds whether sent as an object or a string of JSON, the item count, whether it
writes, the caller, the persona and the time.

- **Combining**: a deny beats a require-approval beats an allow; the approvals
  several policies ask for are merged into one request naming each.
- **Fails closed**: an error or a timeout holds the call for an administrator
  (`on_failure: hold`, the default), or refuses it (`deny`).
- **Writes**: POST, PUT, PATCH and DELETE are writes; `writes` overrides an
  operation (`{"getReport": true}`).
- **Items**: `items_path` names the body field whose length is the item count; a
  call with none carries one item.
- **Counting**: `platform.count(key, window, add=1)` adds this call under `key`
  and returns the total over `window` (`"90s"`, `"1h"`, `"7d"`, at most 31
  days), shared by every replica. Counts are the handler's own, and a call the
  handlers did not let run is not counted against anyone.
- **Messages**: `platform.notify` in a policy or transform queues the message (at
  most 5 per call) and the platform sends it once the call has been answered,
  held or refused, as the handler's run identity. A test or the test panel sends
  nothing. Since it is sent after the call, a message the platform refuses, such
  as one to `people` that names nobody, is reported in the server's log and not
  to the handler.

The built-in examples `policy-rate-limit` and `policy-business-hours` are worked
policies with typed parameters (`manage_script help`).

### Planning a whole run

A policy decides one call at a time, which suits a person or an agent. An
automation that sends a list in five calls of 500 is one decision, and by the
time the third call passes a limit two have been sent. With `plan: true` a policy
plans the automation runs it applies to instead (#2438):

1. The run starts as any run does. At the first write the policy matches, the
   run is **held**: that write and every one after it, on any connection, is
   recorded and answered with an empty success carrying `planned: true`. Reads
   go out as they are.
2. When the script ends, every policy has been asked about every recorded call,
   so a policy that counts has counted the whole run.
3. Under every policy's limit, what was recorded is sent at once, in the same
   run, and nobody is asked.
4. Over one, the run files a single request and ends `waiting`. Nothing it
   planned has been sent.
5. An approval starts another run (`trigger` `approval`, `continues_run_id`
   naming the first), which sends exactly the recorded calls, in order, as the
   script's owner. The connection grant, the persona's rules and every policy
   are checked again as each is sent; the approval answers the policies that
   asked, and one that did not ask then holds what is left in a request of its
   own.

What is recorded: calls that write, statements on an application database, files
(an export, a published dashboard payload), messages, and the state and result
the script ends with. A file's own reference is put into later calls once it is
written.

**A script that needs its writes' answers** (it creates a record and uses its id
in the next call) sets `NEEDS_ANSWERS = True` at its top level. Its run is
measured with nothing written, and an approval runs the script again for real, up
to the approved number of calls and items for each operation, raised by the
handler's `plan_margin` percent (0 to 100, rounded down). Past that it stops
before the next write, and the rest is filed as a new request. The same is done
where the recorded calls cannot be kept: a connection with
[`keep_call_arguments`](../server/api-gateway.md#keep-call-arguments) off, a
deployment with no encryption key, or writes over 32 MB together.

**What a held run cannot do**, and says so by failing with nothing sent, unless
the script sets `NEEDS_ANSWERS`: write inside a database transaction or open one
that may write, load a table from a file with `copy_in`, or change a stored
secret. A stored file a call names (`body_ref`, `content_ref`) is recorded by its
version, so a file saved again while the request waits does not change what is
sent.

A policy on an application database decides each statement as it is made, and
`plan` on it starts no plan. Once a policy on another connection has started one,
the run's statements are held with the rest.

**Where the recorded calls are kept**: encrypted, bound to their request, in
`script_plans` and nowhere else. A stored secret stays its `{{secret:<name>}}`
placeholder. They are deleted when the run has sent them, or when the request is
declined, withdrawn or expires, and are in no log, audit row, notification or
search index.

**If a send stops partway**, because the upstream refused a call or the worker
was lost, the run fails saying which call it was and how many were sent. The rest
are not sent, and nothing is sent again on its own.

## Transform

`transform(call, result)` returns the result the caller gets. Transforms on a
connection run in the order an administrator sets, each under its time limit.
They apply wherever the rows or the body reach the caller:

- a tool's result in the `tools/call` chain, before the result layers (budget,
  call reference, enrichment) see it;
- each page `api_export` writes, `trino_export`'s rows and `graphql_export`'s
  data, so a file holds what the caller may see;
- a script's reads of an application database: `platform.query`, a query in
  `platform.transaction`, each result of `platform.batch`, and every page
  `query_iter` reads. `copy_out` writes the database's own bytes, which no
  transform reads, so it is refused for a run a transform covers.

**Protected columns.** A transform names the columns (SQL) or JSON paths (API,
GraphQL) it protects: `catalog.schema.table.column` on Trino,
`schema.table.column` on an application database, `body.card.number` for a
body. For a caller it covers, a SQL statement may select a protected column as
it is; one that uses it anywhere else (an expression, a function argument,
`WHERE`, `JOIN`, `GROUP BY`, `ORDER BY`, `HAVING`, a rename, `DISTINCT`, a set
operation other than `UNION ALL`, a positional reference) is refused with
`PROTECTED_COLUMN`, naming the column and the handler, and so is a statement
that writes to the table. Names are followed through aliases, subqueries, CTEs
and views: a Trino view through its catalog's `information_schema.views`, an
application database view or materialized view through `pg_catalog`. A table
is the same table however its name is quoted (`"hive"."hr"."employees"`,
`hr."employees"`), and names are compared without case, so a quoted name in
another case is held to the protection too (#2849). A statement the platform
cannot read is refused when it names a protected column.

**Fails closed.** An error or a timeout fails the call or the export, naming the
handler (`on_failure: fail`, the default). A handler may return the original
result instead (`original`); one that protects a column cannot.

A transform reads with administrator authority, so what it adds can show a
caller data their persona cannot read. That is its purpose, and the reason only
administrators add one.

## Watch

After a matched call succeeds, the platform queues one run of the watch's
script, which reads the call as `run.call` (None in a draft or a test). The call
is never delayed: the runs are written on their own. A failed call queues
nothing. At most 100 runs of one watch wait at once; past that a call is
recorded as a skipped run (`skipped_backlog`). A watch's runs hold another
person's call, so their inputs, prints and recordings are administrators' only,
and they are not recorded for replay. On a connection whose
[`keep_call_arguments`](../server/api-gateway.md#keep-call-arguments) is off,
`run.call` holds the operation, the sizes and the outcome, and `[REDACTED]` for
what was sent, since a queued run is stored.

## Held calls and Approvals

A call a policy holds is answered by asking the person, where the client can be
asked, what the policy limits, who can approve, and for a reason:

- a 2026-07-28 client gets an input request (`resultType: "input_required"`,
  id `approval_request`) and retries with the answer;
- an older client that declares elicitation is asked during the call, which only
  a stateful deployment can do;
- otherwise the call answers `APPROVAL_REQUIRED` with the same sentence, and the
  agent offers `manage_approval submit` with `kind` `call`, the tool, its
  arguments, `calls` and a reason.

Accepting files the request (`approval_filed`) and returns its id; declining
files nothing (`user_declined`); no answer files nothing and the call is audited
`input_required` (`prompt_unanswered`). The request holds the call frozen as the
caller sent it (secret placeholders, never values), the platform's rendering of
it, the policies that held it with what each said, and the approvers. Its
arguments cannot be changed through any surface, and are deleted when it is
decided.

An approval is an **allowance**: that many more calls of the operation, by the
requester, on the connection, until a deadline (24 hours when the approver sets
none, at most 90 days, at most what was asked, at most 10,000). Each matching
call spends one; past the deadline, or once spent, the policy decides again. A
requester who lost the connection's grant is refused before any policy runs. A
call request is decided by the approvers its policies named or an administrator,
never by its requester unless an administrator (recorded as self-approved).
Approvers are told once at submission and the requester at the decision.

A planned run's request (type **Plans**) shows each operation with its calls and
items, every recorded call one at a time, what held it, and whether approving
sends exactly these calls or runs the automation again under a limit. It is
decided by the approvers its policies named or an administrator. The script's
owner may withdraw it, and one nobody decides expires after 7 days; either way
nothing is sent. Once sent, the request names the run and how much of it went
out, or the call it stopped at.

Who is emailed about any request in the queue (#2725):

- the people the request is assigned to (#3600): the people it names as
  approvers, else the requester when they can decide it, else the owner of what
  it is about when they can, else everyone who may decide it: the people of the
  persona it names, or the administrators. See
  [Who a request is assigned to](../portal/feedback.md#who-a-request-is-assigned-to);
- a requester who can decide the request is emailed when their agent filed it,
  since they may not know of it, and not when they filed it themselves in the
  portal. No other approver is emailed then; left waiting, it reaches them
  through the Approvals queue alert below, as any request left waiting does. A
  requester who cannot decide it is never emailed about their own request;
- a notification still waiting to be sent when its request is decided is not
  sent;
- each email links to its request, `/portal/approvals/<id>` (#2907), which
  its approver opens whatever their portal areas, and which opens that request
  whatever its status: one still pending with its Approve and Decline
  controls, one decided with who decided it and when ("Approved by
  sam@example.com on ...", or Declined) and nothing left to do. A request the
  reader may not read, or one deleted, reads "This request can't be shown."
  with **Open Inbox**. A link from an email sent before #2907,
  `/portal/approvals?request=<id>`, opens the same page. The same request is
  listed in its approver's Inbox under Waiting for you, decided there in place.

With nothing pending, the Approvals page says "Nothing is waiting for a
decision." and lists the requests decided in the last 7 days, each with who
asked, the decision, who made it and when, linking to the request. The list
reads `GET /api/v1/portal/approvals?decided_since=<RFC 3339 time>`, which
answers the requests decided at or after that time, most recently decided
first, under the same read rule as the rest of the queue.

The **Approvals queue alert** (Admin > Settings > Approvals,
`GET`/`PUT /api/v1/admin/settings/approval-queue-alert`) emails its recipients
and channels when requests wait past a count or an age (2 days by default), at
most once per cooldown, as the knowledge review-queue alert does.

## Run records

A tool-call handler's run that succeeds is recorded on the call's audit row
(`audit_logs.handlers`: each handler, its kind, outcome and time). One that
fails keeps what the script was given and printed for 7 days
(`call_handler_failures`), administrators' only. A policy and a transform read
the whole call while they decide it, whatever the connection's
[`keep_call_arguments`](../server/api-gateway.md#keep-call-arguments); with it
off, the stored failure holds neither what was sent nor the error's message. What
the script printed, the reason it gave and the result it wrote are stored as it
wrote them.

## The commands

`manage_script` `handler_set` with `kind` `policy`, `transform` or `watch` and
`connection`, `operations`, `personas`, `users`, `conditions` (`in` `path`,
`body` or `query`, `name`, `equals`), `args`, `timeout_ms`, `on_failure`,
`items_path`, `writes`, `plan`, `plan_margin`, `protected` and `order`; a change
sends only what it changes. `approve: true` approves `version`, the one whose
code you read, for handlers as the administrator. Without `version` it is refused
(400), and the refusal names the version to read. When a newer one was saved
since, nothing is approved or changed, and the answer names both. `handler_get`
adds the latest failures for an administrator.

`handler_test` is the test panel for an agent: every handler on `connection`
that would match a call (`tool`, `arguments`, `as_user` or `as_persona`, `at`,
and a `result` for a transform to change) in order, what each said, the ones
that do not apply, and the outcome, without calling the upstream and without
spending a counter or an allowance. A handler's own reads do run. Each entry of
`not_applying` has its reason in `why`, `watched_by` names the watches that would run
afterwards, `protected_column` the column a refused statement reads, and `persona` the
persona the call was judged with (`person_known` says whether the person was found).

`manage_approval` `submit` with `kind` `call` files a held call; `list` takes
`kind` (`call`, `plan`, `handler_version`, `form`, `site`) and `purpose`; `decide`
on a call request takes `calls` and `until` (RFC 3339). `get` with `call` returns
one recorded call of a planned run by its number, and `decide` with `decision`
`withdraw` takes back one's own.

A run says of its plan (`manage_script get_run`, `run_script`): `plan` with
`calls` and `items` planned, `approved`, and `sent` and `sent_items`; `request_id`
of the request it waits on; and `continues_run_id` of the run whose plan it
sends. A waiting run ends `approved`, `declined`, `withdrawn` or `expired`.

## In the portal

- A connection's page has a **Handlers** tab for administrators: its
  policies, its transforms in order (moved up and down there), and its watches,
  each with its script and the version it runs, who it applies to, what it
  matches, On or Off and its last 24 hours (matched, held, denied, errors, p50
  and p99). **Add handler** chooses the kind and the script; **Test a call** is
  the test panel.
- An automation's **Handlers** tab lists its policies, transforms and watches
  beside its other handlers. A newer version waiting for approval is said above
  them, with **Approve version N** for an administrator. Opening one shows what
  it matches, its version and, for an administrator, Edit, Turn on or off and
  its failures.
- A policy's form asks **In an automation**: decide each call as it is made, or
  plan the whole run first, with **Extra room on a second run (%)**.
- An automation's **Runs** tab shows a planned run's status (Waiting for
  approval, Approved, Declined, Withdrawn, Expired) and what it planned or sent.
  Opening one follows the plan, its request and the run that sent it.
- **Approvals** filters by type (Calls, Plans, Handler versions, Forms, Sites). A held
  call shows the platform's reading of it, what held it, who decides, and the
  requester's calls of the operation in the last 24 hours (when, how many items,
  whether each ran, ran on an allowance, failed, was held or was refused); an
  approver grants calls until a time.
- **Admin > Automations > Handlers** filters by the three types too, a row's
  target its connection and what it matches.

## Routes

| Route | Does |
|---|---|
| `GET /api/v1/portal/connections/{connection}/handlers` | Every tool-call handler on the connection: policies, transforms in order, watches, each with `stats` for the last 24 hours |
| `POST /api/v1/portal/connections/{connection}/handlers/test` | The test panel: `tool`, `arguments`, `as_user` or `as_persona`, `at`, `result` |
| `PUT /api/v1/portal/connections/{connection}/handlers/order` | The order transforms run in: `ids`, first to last |
| `GET /api/v1/portal/handlers/{id}/failures` | A tool-call handler's newest failures |
| `GET /api/v1/portal/approvals/{id}/calls` | A held call's requester's calls of its operation in the last 24 hours, never their arguments |

| `GET /api/v1/portal/approvals/{id}/plan/{n}` | One recorded call of a pending planned run, by its number |

The two approval routes answer whoever may read the request; the rest are an
administrator's. Adding, changing, enabling and deleting go through the
[handler routes](handlers.md#routes) with the kind's settings.

## Tables

Migration `000248` adds `call_handlers` (with a `pg_notify` trigger),
`call_handler_counts` and `call_handler_failures`; `audit_logs.handlers`;
`script_runs.call`, `run_as` and `call_handler_id` with the `watch` trigger;
the call request's columns on `approval_requests`, its subject `call` and the
purposes `call_allowance` and `call_handler`; and the three kinds in the
`script_handlers` view.

Migration `000330` adds `script_plans` (a planned run's recorded calls, sealed,
and its limits), `plan` and `plan_margin` on `call_handlers`, the request's
subject `plan`, its `run_id`, `plan`, `expires_at` and status `expired`, and
`request_id` and `continues_run_id` on `script_runs` with the statuses `waiting`,
`approved`, `declined`, `withdrawn` and `expired` and the trigger `approval`.
