# Running Managed Scripts

A managed script is authored interactively and executed unattended. This page
covers the second half: what runs a script, what a run produces, and how long
the record of it is kept. The authoring half —
writing, validating, and dry-running a script — is reached through
`manage_script`, and the security model behind everything here is
[Managed Scripts: Security Model](security.md).

## A saved script runs

The platform executes the script's latest saved version: saving a version makes
it the version that runs. A script that is part of a released
[application](../server/applications.md) is the exception: every run of it
executes the version the application's current release pins, until the next
release. `run_script`, the portal's run action, and a schedule
all execute it, and the run gate refuses only a script taken out of service —
disabled, deprecated, or superseded — in its own words on every surface
(`pkg/script/run.go`, `RefuseRun`). There is no approval step and no state in
which a script exists but nothing may execute it; `manage_script run_draft`
remains the way to execute an edit as yourself before saving it.

### The authority a run carries

A run executes as the script's own principal (`script:<name>`), presenting the
roles its author held when they saved the executing version. Those roles are
captured on the immutable version row at the save and cannot be set any other
way, so a script can never do unattended what the person who wrote it could not
do themselves. The middleware resolves them to a persona at every call, exactly
as it does for a person, and the persona filter decides which connections the
run may reach — at run time, with no script-side allowlist. Narrowing a
persona's rules takes effect on the script's next run.

Who may save is the edit rule: a script is one person's, so its owner saves it
and so does an administrator. Deleting it is the same rule, and it takes the
script's handlers and history with it — nobody else could see it, run it, or
notice it go.

A delete is made from the script's page in the portal
(`DELETE /api/v1/portal/scripts/{id}`) or with `manage_script command=delete`.
Both call the same store, so the two surfaces remove exactly the same rows: the
script, its saved versions, its [handlers](handlers.md) (its schedules,
endpoints and webhook handlers), its run history and the state it carried. Both also answer with the same account of the removal, composed once
in `script.DeleteMessage` and naming only what the script actually had, so a
script that was never scheduled and carried no state is not reported as having
lost either:

```json
{
  "name": "daily-sales-report",
  "status": "deleted",
  "message": "daily-sales-report is gone, with its saved versions, its schedule, its run history and the state it carried. The assets and resources it wrote remain, and they still record that it wrote them."
}
```

An agent deleting a script on a person's behalf relays that sentence rather than
inventing one. What a delete does NOT remove is the work: the portal assets and
managed resources the script wrote stay where they are, owned by whoever owns
them, and the producer records naming the script as their writer stay with them
(see [what wrote a file](../server/content-producers.md)) — a deleted script is
still the answer to "what wrote this report". A delete from the portal is
recorded in the audit log as a `script_delete` event of kind `admin`, naming
the script and the owner who lost it; one made through the tool is already in
the log as the `manage_script` call it was.

An administrator can move a script to another owner, from the script's page in
the portal (`PUT /api/v1/portal/scripts/{id}/owner`), choosing the new owner
from the people who have signed in to this deployment at least once: an address
nobody has ever authenticated with cannot open the portal, so a script handed to
one would be visible to administrators alone. Ownership is the whole of
what a script is, so the transfer hands over what its owner sees, edits, runs,
and schedules, all at once — including its history: the new owner reads the run
records and dry-run accounts the previous owner produced, whose logs are free
text those runs printed. That is the reason a transfer is an administrator's
action and not an owner's to give away.

The move is recorded as a new version authored by the administrator making it,
and from then on a run presents THAT administrator's roles: moving a script to
an administrator is how it comes to run with an administrator's reach. It is
refused when the receiving owner already keeps a script of the same name, and
it is recorded in the audit log like any other administrative write.

The files the script's runs have already written do not move on their own
(#1588). An output records the owner's address when it is first written, and
the move rewrites nothing about it by itself, so a transfer that said nothing
about them would leave the new owner with a script whose every run refreshes
files they cannot open. When the script has created live assets or
collections, the request states what happens to them:

```json
{"owner_email": "jane@example.com", "outputs": "move"}
```

`outputs: move` hands every asset and collection the script created to the
new owner, in the same transaction as the script, so a refused transfer moves
no file and a failed file update moves no script. `outputs: keep` leaves them
with whoever owns them now. A request that says neither is refused with a 400
naming how many files there are to decide about; a script that has created
none accepts either value or neither and moves exactly as it always has. The
portal's confirmation counts the files and offers to move them, on by default.
Only files the script CREATED are its to move: a file it wrote a version over
is somebody else's, a managed resource is filed by library rather than by
address, and a deleted file is gone either way.

The response states what became of them. Moved, it counts what moved; kept,
it lists each file the new owner cannot open, share or delete, by name and by
whose it is, and the script's page marks the same files under Files written.
The audit event records the disposition and, for a move, how many rows it
touched.

### Who owns it and who wrote it

These are two facts about a script, and after a transfer they name two
different people. `owner_email` — on `manage_script command=get` and on each
row of `command=list` — is the person the script is filed under NOW: who sees
it, edits it, runs it, schedules it. The move above changes it.

The author does not move. Every version records the person who saved it and the
roles they held at that save, and `manage_script command=versions
name=<script>` reads that history, newest first:

```json
{
  "name": "daily-sales-report",
  "owner_email": "sam@example.com",
  "count": 3,
  "versions": [
    {"version": 3, "author": "admin@example.com", "author_roles": ["admin"], "status": "applied", "created_at": "2026-08-20T09:12:00Z", "display_name": "Daily Sales", "description": "…", "category": "reporting", "tags": ["sales"]},
    {"version": 2, "author": "jane@example.com", "author_roles": ["analyst"], "status": "applied", "created_at": "2026-08-14T16:04:00Z", "display_name": "Daily Sales", "description": "…", "category": "reporting", "tags": ["sales"]},
    {"version": 1, "author": "jane@example.com", "author_roles": ["analyst"], "status": "applied", "created_at": "2026-08-13T14:30:00Z", "display_name": "Daily sales", "description": "…", "category": "reporting", "tags": []}
  ]
}
```

The oldest entry names whoever created the script, so "who wrote this?" survives
a transfer that made `owner_email` somebody else. The roles on an entry are the
authority a run of that version presents, which is why the transfer's own
version carries the administrator's roles. The same history is on the script's
page in the portal.

It carries no source. A version holds the whole body, and returning every
version's would turn one call into the complete edit history of the file; read
an earlier version's code with `command=diff`. Who may read the history is who
may read the script: its owner, and an administrator on any script. A
deployment whose store keeps no versions refuses the command rather than
answering with an empty history.

### What a run may call

A script calls the tools its author can call. `platform.query`,
`platform.execute`, `platform.export` and `platform.publish_data` are named
helpers for what a report usually does; `platform.call(tool, args)` invokes any
other platform tool by name and hands the script its structured result:

```python
def main():
    """Refreshes the forecast data in the dashboard asset."""
    resp = platform.call("api_invoke_endpoint", {
        "connection": "util",
        "operation_id": "fetch_forecast",
        "body": {"office": "PSR"},
    })
    periods = resp["body"]["properties"]["periods"]

    platform.call("manage_asset", {
        "action": "patch",
        "asset_id": "5affca99a698be1b31dd25d0f76cb398",
        "change_summary": "Hourly forecast refresh",
        "edits": [{
            "op": "replace_content",
            "selector": "#data",
            "text": json.encode({"as_of": run.fire_time, "periods": periods}),
        }],
    })
```

A collection an API serves in pages is one call, not a loop. Pass `paginate`
to `api_export` (or `api_invoke_endpoint`) and the gateway walks the pages
inside that call, pacing on the upstream's `Retry-After`, streaming the merged
array into one asset, and returning the asset's metadata with `pages_fetched`
and `stopped_by`. A 160-page changelog is one `platform.call`, one rate-limit
token, one audit row, and no page bodies held in the script:

```python
def main():
    """Saves the vendor's whole changelog as one asset."""
    asset = platform.call("api_export", {
        "connection": "vendor",
        "operation_id": "listChangelog",
        "query_params": {"per_page": 100},
        "paginate": {"items": "data", "cursor_param": "cursor", "max_pages": 500},
        "name": "changelog.json",
    })
    print(asset["pages_fetched"], asset["stopped_by"])
```

An API that pages by a field of its request body, as a POST search does, is
walked the same way with `"in": "body"` in the block. One that keeps its cursor
in a field of its own is told which: `"cursor_field": "paging.next.after"`. Read
`pagination_note` when it is there: it says the walk ended where more pages may
follow, and what to pass.

`"select"` keeps a script from holding what it does not read: a JMESPath
expression such as `"data[].{id: id, name: name}"`, applied on the server to
the response, or to each page of a walk. See [Selecting fields from a
response](../server/api-gateway.md#selecting-fields-from-a-response).

See [Walking a paginated
operation](../server/api-gateway.md#walking-a-paginated-operation) for how the
next page is found and where the walk stops.

Some calls are refused to every run, whoever wrote the script: starting or changing a
script, deciding an approval, reading or writing a [chat](../portal/chat.md)
(`manage_chat`; to tell somebody what a run did, call `platform.notify`), and moving what
a site or an application serves
(`promote`, `rollback`, `release`, its domains and environments). A run may read a site,
publish to and patch its `dev`, and [export a
release](../server/sites.md#exporting-a-release) into a library its author may write to
(#3744). The refusal of any other command of `manage_site`, `manage_application` or
`manage_approval` names the commands a run may use.

**SQL goes through `platform.query` and `platform.execute`.** Both take `:name`
placeholders and render each value as a typed SQL literal: `platform.query`
for a read, `platform.execute` for a statement that changes state (#1950).
`trino_query` and `trino_execute` take no parameters, so a
`platform.call("trino_execute", …)` has no safe way to put a value that came
from outside into its statement: one apostrophe in an upstream field breaks
it, and an upstream field can append statements of its own. A save is refused
(`sql-built-from-values`) when the SQL passed to any of the four is built with
`+`, `%` or `.format()` from values. On an [application database](../server/appdb.md)
the values are bound natively instead, statements that commit together go
through `platform.transaction` (`tx.query`, `tx.execute`, `tx.batch`,
`tx.query_iter`), `platform.batch` pipelines statements in one round trip,
and `platform.query_iter` and `platform.copy_out` read a result larger than
`max_rows`; the same save check covers the SQL of each.

```python
def main():
    """Closes one ticket."""
    platform.execute(
        "UPDATE lake.support.tickets SET status = 'closed' WHERE id = :id AND note = :note",
        connection = "warehouse",
        params = {"id": run.params["id"], "note": run.params["note"]},
    )
```

`platform.execute` is a `trino_execute` call: it is authorized, audited and
counted as a write exactly as that call is, and a draft stops at it unless the
draft was run with `allow_writes`.

Every one of those, the helpers included, is one ordinary MCP tool call over
the run's own session. It is authorized by the persona filter at the moment it
is made, presenting the roles the version's author held at the save, so a
script reaches exactly what its author reaches and a tool the persona does not
allow is refused in the persona filter's own words. There is no script-side
allowlist, and nothing to keep in step with the persona configuration it would
duplicate. A deployment that does not want scheduled writes withholds
`trino_execute` from the persona, which is where that decision already lives
for interactive callers. See the security model's [tool-surface
section](security.md#the-tool-surface-is-the-personas-not-the-script-layers).

Name the tool with a string literal, and write the args dict out in the call:
`validate` reads the literal tool names into the report's `tools` list and a
connection named literally inside the args dict into its `connections` list,
which is how a reader learns what a script reaches without reading the
Starlark. A name the module binds once to a literal counts as that literal
(#1906): `WAREHOUSE = "acme"` and then `connection=WAREHOUSE` names the `acme`
connection, and so does string building over literals and such names
(`"prod-" + REGION`, `"{}-drop".format(ACME)`). A name bound more than once, or
bound under an `if`, or a function parameter that shares the name, is not one.
What cannot be read is reported as `dynamic_tools` or `dynamic_connections`
rather than quietly left out.

Two things a generic call does not get, which is why the helpers are still the
way to do the three things they do. A query issued by tool call is not counted in the run's query
total, and most writes made by tool call are not one of the run's OUTPUTS: the run row's output list and the per-run output cap cover
`platform.export` and `platform.publish_data`, so an object written by
`platform.call("s3_object", {"action": "put", ...})` appears in the audit log rather than on
the run detail page. The exception is the export tools, the right tools once a result is past the row cap (#1854):
a file `trino_export`, `api_export` or `graphql_export` writes inside a run is listed under the
run's outputs with its name, asset (or managed resource) and version, format, rows and bytes,
marked with the tool that wrote it. An export a row or page limit cut fails the `platform.call`,
and with it the run, unless the call passed `on_truncation: "warn"`; then the output is written
and the run's page marks it Incomplete (see [Exports cut at a limit](../server/export-truncation.md)). A named export inside a run takes `platform.export`'s
identity: the first run creates the script's asset for that name, and every later run writes
its next version, so a nightly export is one asset with a version history rather than a new
asset each night. Passing `resource` writes the next version of one managed file instead, and
passing your own `idempotency_key` keeps that key's meaning (the same key returns the asset it
first wrote). Outside a run each export tool call still creates a new asset. And a query issued by tool call is handed the tool's own
result, truncation flag included, without the row cap `platform.query` pushes
down into the statement.

A tool that answers with plain text rather than a structured object arrives as
`{"text": "..."}`, so a call always returns something the script can read.

A run acts on what its author owns. It authenticates as `script:<name>`, which
is what audit records and what it stamps on the assets it writes, and it carries
the address of the version's author so ownership checks recognize it: a script
can refresh a dashboard its author owns, patch a document they own, or share
one. (What its outputs belong to is a separate question, answered in [Who the
output belongs to](#who-the-output-belongs-to): the script's owner, on the
address the write records beside the principal.)
The author, not the script's owner, because the run presents the author's roles
and the two halves have to be the same person — so after an administrator
transfers or edits a script, its runs act for that administrator while the owner
is who may trigger them. A share addressed to the author
is not inherited, and `list` still shows the script's own outputs rather than
its author's library.
Requests for approval are the exception: they are filed for the script's owner,
and a run reads the owner's.

Two calls are refused from inside a run: `run_script` and `manage_script
run_draft`. That is a runaway-work guard rather than an authorization rule — a
run waiting on a run it started holds a worker slot while it waits, and runs
waiting on each other can hold every slot a replica admits, leaving nothing to
execute the runs they wait on. Give the second script its own schedule.

### Where output may go

A script writes to the portal by default. Delivering output to a bucket needs
the deployment to declare the destination, by name and complete address, in
configuration:

```yaml
scripts:
  destinations:
    - name: acme-drop
      connection: acme-s3
      bucket: acme-exports
      prefix: weekly
```

A run resolves the destination name a script writes against this list at run
time, so repointing a destination — changing its connection, bucket, or prefix
— is a configuration change that takes effect on the next run. A name nothing
declares is refused inside the interpreter, naming the configured set, and a
draft run resolves through the same list, so a destination a real run would
refuse fails while the author is iterating. The write itself is authorized by
the persona filter like every other call. See the security model's
[delivery section](security.md#delivery-leaving-the-platform).

## Running one

```json
{
  "name": "daily-sales",
  "args": { "day": "2026-08-12" },
  "wait_seconds": 120
}
```

`run_script` validates the arguments against the script's parameter contract —
the latest saved version's — puts a run on the queue, and waits for it. The
run executes the version it was queued against, so a save landing while a run
waits in the queue does not swap code underneath it; the next request executes
the new save.

The call waits up to two minutes by default and at most five. A run that
outlives its window keeps going: the response carries its `run_id` with a
`pending` status, and `manage_script command=get_run run_id=…` reads it when it
finishes. Passing a negative `wait_seconds` queues the run and returns
immediately.

Runs execute on the platform itself, on whichever replica claims them, so a
long report does not hold an agent's connection open and a restart does not lose
a queued run.

### Typed parameters, and the ones the platform can offer

A parameter is typed `string`, `int`, `float`, `bool`, `date`, `enum`, `list`,
`date_range` or
`connection`. Every surface that asks for a value renders the control the type
deserves: a choice where the value comes from a set somebody already knows, and
a box only for a value the platform genuinely cannot enumerate.

`connection` is the type for a parameter naming a platform connection. It binds
as a string, and it is a type of its own because the platform holds the whole
set of values it can take:

- The surfaces that ask for one OFFER the set instead of asking an author to
  remember the spelling: the connections the caller's own persona reaches. The
  run itself is authorized at each query against the roles captured at the
  script's last save, so a connection outside them is refused at the query.
- The set holds only connections a script can query. A connection is
  identified by kind and name together, and a deployment may legitimately carry
  one name across kinds — a Trino cluster, an API and a bucket all
  called `acme`. The value bound here is passed to `platform.query`, which
  reaches the Trino connection, so that is the connection the name resolves to
  and the one the surface describes. `platform.export` names a configured
  destination rather than a connection, so it does not widen the set.

An `enum` carries its own values and renders the same way. An optional
`connection`, like an optional `enum`, `date` or `date_range`, must declare a
default: there is no meaningful empty connection.

A `list` (#1844) names its element type in `items` (`string`, `int`, `float`,
`date` or `enum`; a list of enum lists its `values`), and optionally
`min_items` and `max_items`. It binds a JSON array with every element checked,
so a typo in one id among twenty is refused naming the element rather than
silently matching nothing, and it reaches the script as a list that
`platform.query` binds as a parenthesized list:

```{ .python .fragment }
rows = platform.query(connection="warehouse",
    sql="SELECT * FROM stores WHERE id IN :ids", params={"ids": run.params["ids"]})["rows"]
```

A `date_range` binds `{"from": "YYYY-MM-DD", "to": "YYYY-MM-DD"}` and refuses
one whose `from` is after its `to`; the script reads `run.params["period"]["from"]`.

Every parameter may also carry form metadata, stored with the contract and
returned by `GET /api/v1/portal/scripts/{id}` so a client builds a form without
reading the source: `label` (the field's name; `description` becomes its help
text), `order` and `group` (how the form is laid out), `min` and `max` (for a
number or a date, and for each end of a range or each element of a list),
`pattern` (a regular expression a string must match in full; on a deployment
with its own [reference scheme](../server/configuration.md#reference-scheme) a
reference matches when either of its forms does), `pattern_help` (what the
pattern asks for in words, at most 200 characters, shown at the field and in the
refusal), and `ui`, an opaque object
the platform stores and returns and never interprets, for an embedding
application's own widgets (`{"widget": "location-picker"}`). The portal's run
form renders a list as comma-separated values (checkboxes for a
list of enum), a range as two dates, and lays fields out by group and order.

### Running one from the portal

The owner of a script runs it from the script's own page. The form is built
from the script's parameter contract, and pressing Run queues exactly what
`run_script` queues: `POST /api/v1/portal/scripts/{id}/runs`, restricted to the
script's owner and to administrators, binds the values against the latest saved
version, puts a run on the queue, and answers with its id. A worker executes it
under the script principal, so a run asked for here and a run asked for by an
agent are the same run in every respect except the label recording who asked.

The run appears on the page at once, and **Follow the run** opens it, with its
latest progress and the log it has printed so far. The page does not wait for
the run; the automation's **Runs** tab is where it is followed.

**Run again…** on an earlier run opens the form with that run's values
(`GET` and `POST /api/v1/portal/scripts/{id}/runs/{runID}/again`). It starts the
version that runs now, and with `with_event` the event that started the earlier
run is given again. A value that holds a secret is named, never shown, and is
never taken from the earlier run: without a new one the request is refused.

![A script's own page: what starts it, its steps, and what they read and write](../images/screenshots/light/user-script-detail-light.webp#only-light)![A script's own page: what starts it, its steps, and what they read and write](../images/screenshots/dark/user-script-detail-dark.webp#only-dark)

Two things it cannot do:

- It cannot run what the platform would refuse. Whether a run would be admitted
  is `script.RefuseRun`'s answer, the same one the contract document reports
  and `run_script` obeys, so a disabled or retired script says so instead of
  offering a control that cannot work.
- It cannot widen anything. The run is authorized at every call against the
  roles captured at the script's last save.

A run's trigger records which of the three producers created it: `tool` for
`run_script`, `schedule` for a fire, and `portal` for one an owner asked for on
the page. They execute identically.

### Letting others run it

A script's owner, or an administrator, can grant its runs to a persona, a role,
or an API key by name, from the **Access** tab of the script's page or over
the API:

```
GET    /api/v1/portal/scripts/{id}/grants
POST   /api/v1/portal/scripts/{id}/grants   {"principal_kind": "api_key", "principal": "reporting-app"}
DELETE /api/v1/portal/scripts/{id}/grants/{kind}/{principal}
```

A grantee may call `POST /api/v1/portal/scripts/{id}/runs` and read the runs it
started, with their outputs and results. It reads the script's definition (the
source and the version history), as everyone signed in does, but not its state,
and it cannot change the script; on a script it was not granted it gets 404. The run still executes as the script with its author's
roles, so a grant decides who may ask for a run, never what the run may reach.
Every grant and withdrawal is audited (`script_grant`, `script_revoke`).

A name that no persona, role or API key has is refused, and so is a key that
acts as a person. The access of a key belongs to that key and not to its name:
it ends when the key is deleted, and a new key with the same name starts without
any. The entry stays in the list, as `deleted_key`, until somebody removes it. A
key declared in the configuration file has its access for as long as a running
replica has the key in its file. When a key of the file and a key made in the
portal have the same name, access given to that name goes to the one made in the
portal.

`GET /api/v1/portal/scripts?scope=granted` lists the scripts granted to the
caller, each with its parameter contract and `granted: true`, which is the
catalog an application builds its own screens from.

### Parameters the caller supplies

A parameter declared with `bind: "caller.<claim>"` takes its value from the
authenticated caller rather than from the request. For an API key the claim is
one of the key's attributes, set when the key is created:

```yaml
auth:
  api_keys:
    keys:
      - key: "${REPORTING_APP_KEY}"
        name: reporting-app
        roles: ["dp_service"]
        attributes:
          tenant: acme
```

A key created through the admin API takes the same `attributes` object. With a
parameter `{"name": "tenant", "type": "string", "bind": "caller.tenant"}`, a run
requested by that key binds `tenant` to `acme`, and the run record stores it. A
request that sends a value for `tenant` is refused with 400 rather than
overridden, and a caller that does not carry the claim is refused with 403. A
dotted claim (`caller.org.id`) reads a nested claim. A bound parameter is a
string, int, float, enum or date, takes no default, and has no field in the
portal's run form. A schedule has no caller, so a script with a bound parameter
cannot be scheduled.

### Handing an answer back

A script that computes a small answer (the numbers a dashboard tile needs, the
ids that failed a check) hands it back with `platform.result(value)` instead of
writing a file nobody needs kept (#1845):

```python
def main():
    """Hands back the net total and the number of regions."""
    rows = platform.query(connection = "warehouse", sql = "SELECT region, SUM(net) AS net FROM sales GROUP BY region")["rows"]
    platform.result({"total": sum([r["net"] for r in rows]), "regions": len(rows)})
```

The value is any JSON value, set once per run, and capped at
`scripts.worker.result_max_bytes` (1 MiB by default). A second call, a value
JSON cannot hold, or one over the cap fails the run with the reason rather than
being cut short. It is kept on the run record and nowhere else, so it follows
run retention and is never an asset; anything larger, or anything worth keeping,
is an output. The binding is `result`, not `return`: `return` is a Starlark
keyword and `platform.return(...)` does not parse.

A value other than `None` that `main()` returns is the run's result too, under
the same cap and the same JSON rule (#3012), so `return {"total": total}` and
`platform.result({"total": total})` hand back the same thing. When the run has
already set a result with `platform.result`, the returned value is ignored and
the run's log ends with a line saying so: a run hands back one value. A test's
return and an endpoint handler's return are not the run's result. A test that
calls `main()` reads what it returned in `testing.outputs().result`, as the run
would hand it back, and a test asserting on `main()`'s return has read that
result.

`run_script`, `manage_script command=get_run`, a draft, and the portal's run
routes all carry it as `result`. Over HTTP the run route can wait for it:

```
POST /api/v1/portal/scripts/{id}/runs?wait=30
{"params": {"day": "2026-09-22"}}
```

A run that finishes within the wait answers `200` with the run itself: its
`status`, `result`, `outputs` and `error`. One still going when the wait ends,
and every request without `wait`, answers `202` with the run id, followed with
`GET /api/v1/portal/scripts/{id}/runs/{runID}`. The wait is capped at 300
seconds, the same cap `run_script` applies to `wait_seconds`. A proxy in front
of the platform with a shorter read timeout ends the request first, so a caller
behind one waits no longer than it allows.

### Following a run while it executes

`platform.progress(message, done=None, total=None)` reports how far a run has
got (#1847):

```{ .python .fragment }
for i, entity in enumerate(entities):
    platform.progress("entities", done=i, total=len(entities))
    # ... work on entity ...
```

Only the latest report is kept, and the worker writes it to the run every two
seconds together with the log printed so far, so a script can report on every
iteration without costing a write each time. A running run then shows
`120 of 500 · entities` and its log in `get_run`, on
`GET /api/v1/portal/scripts/{id}/runs/{runID}`, and on the run's page, instead
of only `running`. The last report stays on the run after it ends.

### Stopping a run

`manage_script command=cancel_run run_id=…` and
`POST /api/v1/portal/scripts/{id}/runs/{runID}/cancel` stop a run (#1847), and
the page offers the same as a Cancel or Stop control on a run still in flight:

- A queued run is canceled outright and never starts.
- A running run ends `canceled` within seconds: its worker reads the request
  when it next writes the run's progress, stops the interpreter at its next
  step, and records the run with the outputs it had already written. A run that
  reported success as the request landed stays succeeded.
- A running run whose worker has stopped reporting (#1860) is canceled at
  once, with outcome `canceled_orphaned`: no worker will ever read the request,
  so the store ends the run itself and clears its lease, which fences out a
  worker that was only slow. A worker is "stopped reporting" when its lease has
  expired or it has not written the run for 30 seconds; a live worker writes
  every two seconds whatever the script is doing.
- A finished run is left as it is, and the answer says so.

Whoever may read a run may stop it: the script's owner, an administrator, and
whoever requested that run. A canceled run is not a failure: it is not
retried, and a scheduled one does not mail its owner.

### Following a run as an MCP task

A client that declares the MCP Tasks extension (`io.modelcontextprotocol/tasks`,
protocol revision 2026-07-28) on its `tools/call` is answered by `run_script` at
once with a task instead of waiting (#2009). The task is the run:

- Its `taskId` is the run id (`dpx_…`), so `manage_script get_run` reads the
  same run. Nothing is stored beside it, and it is kept as long as
  `scripts.run_retention_days` keeps the run.
- `tasks/get` reports it `working` while the run is queued or executing, with the
  run's latest `platform.progress` message as the task's `statusMessage`.
- When the run ends the task is `completed`, and `tasks/get` inlines the answer
  `run_script` would have given: status, `result` (what `platform.result` set),
  the outputs, and for a failed run its `error`, `cause` and `retryable`. A
  failed run is a tool result that says it failed, not a protocol error.
- `tasks/cancel` is `cancel_run`: a queued run never starts, a running one ends
  canceled within seconds, and the task then reports `cancelled`.
- Whoever may read the run may follow the task: the script's owner, an
  administrator, and whoever requested the run. Everyone else is told the task
  does not exist.
- `wait_seconds` does not apply: the client polls `tasks/get` at the
  `pollIntervalMs` it was handed.

A client that does not declare the extension gets exactly the answer described
above, waiting up to `wait_seconds`. The export tools (`trino_export`,
`api_export`, `graphql_export`) are tasks to the same client: see
[MCP tasks](../server/tasks.md).

## Running one on a schedule

A schedule is what turns a script into an automation: a cadence, a timezone,
and the parameter values every fire binds. Every fire executes the latest saved
version. A schedule is one kind of a script's [handlers](handlers.md) (#2434).

![A script's schedule, paused](../images/screenshots/light/user-script-schedule-paused-light.webp#only-light)![A script's schedule, paused](../images/screenshots/dark/user-script-schedule-paused-dark.webp#only-dark)

The portal shows the cadence, the timezone, the next fire, and whether the
schedule is running or paused. When a fire was due during a pause, it asks before
the schedule goes on, because the automation then runs once at once.

```json
{
  "command": "handler_set",
  "kind": "schedule",
  "name": "daily-sales",
  "cron": "0 7 * * 1-5",
  "timezone": "America/Los_Angeles",
  "args": { "report_date": "${fire_date}" }
}
```

That reads "07:00 on weekdays, Los Angeles time, reporting on the day it fires".
The cadence is a standard five-field cron expression or a descriptor (`@daily`,
`@hourly`, `@every 30m`), read in the timezone named beside it — so a report
stays on its wall clock across a daylight-saving change instead of drifting by
an hour. The floor is one fire a minute. `L` as the day of the month is its last
day: `0 7 L * *` is 07:00 on the last day of every month. `ends_on`
(`2026-12-31`, in the schedule's timezone) is the last day it fires; after it
nothing starts.

A script may hold several schedules, at most 20, and each fires on its own
cadence; its runs record which schedule fired them. A schedule that would fire
with one the script already holds (in the same minutes, however the expression is
written, in the same timezone and environment, with the same args) is refused,
naming it: beside `@daily`, `0 0 * * *` and `0 0 */1 * *` are the same schedule.
An `@every` interval is the same as another of its length. Sending `handler` with a schedule's id replaces that schedule's cadence in
place, keeping the run history that points at it.

| Command | Does |
|---|---|
| `manage_script command=handler_set kind=schedule name=… cron=… timezone=… args=… ends_on=…` | Add a schedule, or replace the one `handler` names |
| `manage_script command=handler_list kind=schedule` | The schedules of your scripts (every script's for an administrator); with `name`, one script's |
| `manage_script command=handler_disable handler=…` | Stop it firing |
| `manage_script command=handler_enable handler=…` | Start it again |
| `manage_script command=handler_delete handler=…` | Delete a schedule that never fired a run |

The portal carries the same actions on the script's **Handlers** tab,
through `POST /api/v1/portal/scripts/{id}/handlers`, `PUT
/api/v1/portal/handlers/{id}` and `POST /api/v1/portal/handlers/{id}/enable`
and `.../disable` (see [Handlers](handlers.md#routes)). Pausing is its own
action rather than a field of the cadence, because re-sending a schedule to
turn it off would re-base the fire it resumes on.

A schedule that produced runs cannot be deleted: its runs name it, and
`handler_delete` refuses it, saying to disable it instead. Disabling one stops
it and leaves the row that explains the runs it produced. `schedule_set`,
`schedule_list`, `schedule_enable` and `schedule_disable` were removed and are
refused naming their replacements.

### Editing from the portal

The owner of a script edits its source on the script's page, in the portal's
own editor, and the edit crosses the same gate a `manage_script update` crosses
(`script.ApplyEdit`): it lands on the live row, is captured as a version, and
is the version that runs from then on. The save says so, and says instead when
the script is disabled or retired and nothing will execute it. The route is
`PUT /api/v1/portal/scripts/{id}/source`, restricted to the script's owner and
to administrators, and it edits the SOURCE only — the status and the parameter
contract are structured decisions the tool owns, and the owner is the
administrator's transfer.

The source is parsed before anything is stored, so code that cannot run is
refused at the keyboard rather than at the next fire. If somebody saved another
version while the editor was open, nothing is overwritten: the page names whose
version it is, and the author chooses which text becomes the next one.

Editing here, and creating a script, renaming it and changing its owner or
handlers, needs `manage_script` in the person's persona, as it does through an
assistant. Reading, running and describing do not.

![Editing a script's source in the portal](../images/screenshots/light/user-script-source-light.webp#only-light)![Editing a script's source in the portal](../images/screenshots/dark/user-script-source-dark.webp#only-dark)

### Documenting a script

A managed script is complex logic that outlives the conversation that produced
it, so its description is a document rather than a caption: markdown, at
whatever length the automation needs explaining at, rendered on the script's
page the way an asset's description and a knowledge page are rendered elsewhere
in the portal. Write what the script produces, what each parameter means in the
reader's terms, what it assumes about the data, and anything somebody re-reading
it in six months would need.

Four fields say what a script is, and the owner writes all four on the page that
shows them (`PUT /api/v1/portal/scripts/{id}/metadata`), or an agent writes them
with `manage_script update`:

| Field | What it is |
|---|---|
| `display_name` | The label every listing, page header and search result prints. At most 200 characters. |
| `description` | The document, in markdown. |
| `category` | One lowercase slug the script is filed under (`^[a-z][a-z0-9-]{0,30}$`), which the listings filter on. |
| `tags` | Free-form labels, up to 20. |

All four apply immediately and are captured as a version, because what a
script claimed to do is part of explaining what one of its runs did.

The portal form sends all four fields on every save, so clearing a box clears
the field. Through the tool, a field left out of an `update` is left alone: send
`category: ""` or `tags: []` to unset those, and note that `display_name` and
`description` follow the tool's older convention in which an empty string means
"not sent" and cannot clear the field.

All four are matched by search — `script_fts` is composed from the title, the
description, the category, the tags and the parameter contract, weighted above
the source, and the semantic index embeds the same card ahead of the source — so
how a script is described and filed decides whether anybody finds it.

**Length.** A description is refused only above 64 KiB, which is a structural
limit rather than an editorial one: the full-text expression is built into a
GIN index, so PostgreSQL runs `to_tsvector` on every write and refuses an input
over 1 MiB, which would make the row unwritable rather than merely unfindable.
Well below that, at about 16 KiB, the write still succeeds and the response
carries a suggestion that the background might belong in a knowledge page the
description links to. It is advice, never a refusal.

**Filing.** A category is one value written one way, which is what makes it a
filter: reuse an existing category rather than coining a near-duplicate, and let
tags carry everything a single axis cannot. `manage_script command=list` accepts
both (`category`, `tags`), and the portal listing has a filter for each beside a
search over the name, display name and description. All three narrow the listing
on the server.

### What a save checks

Every save of a script's source, from `manage_script` (`create`, `update`,
`patch`) or from the portal editor, goes through the same checks. They are for
the agent writing the script: a person who asks for an automation never reads
the code and never sees a finding. There is nothing to configure; the limits
are the platform's, the same on every deployment and for every script.

**One format.** The source is stored in one canonical layout (keyword
arguments as `key = value`, double-quoted strings, the items of a multi-line
list or dict one per line, every comment kept), so what `get` returns is what
runs and a diff between two versions shows only what changed. A save of source
already in that format stores it byte for byte. `validate` with
`verbose=true` returns the formatted source beside its findings, and a save's
response says when it reformatted what was sent.

**`main()`.** A script's work is in `def main():`, which the platform calls
after the script loads. The top level holds functions, constants written as
literals, and docstrings. Work at the top level cannot be called on its own,
and keeping it out is what makes a script's parts testable.

```python
QUERY = "SELECT region, SUM(net) AS net FROM sales WHERE day = DATE :day GROUP BY region"

def main():
    """Exports yesterday's net sales by region."""
    day = date.add_days(date.of(run.fire_time), -1)
    rows = platform.query(QUERY, connection = "warehouse", params = {"day": day})["rows"]
    platform.export(name = "net-by-region", rows = rows, format = "csv")
```

**The rules.** A save is refused while any of these holds. Each finding names
its rule, its line in the formatted source, and the fix, in the shape
`validate` already returns.

| Rule | Refused when |
|---|---|
| `entry-point`, `top-level-work` | a `main()` with parameters, or work at the top level (a source with no `main()` is a [library](#libraries)) |
| `library-effect` | a library names `platform` or `run` |
| `cyclomatic-complexity` | a function has more than 10 paths through it |
| `cognitive-complexity` | a function scores more than 15 (nesting costs more the deeper it sits) |
| `function-length` | a function has more than 40 statements |
| `nesting-depth` | blocks nest more than 4 deep |
| `unused-variable`, `unused-parameter` | a local or a parameter is never read (a name starting with `_` is exempt) |
| `shadowed-name` | a name hides `platform`, `json`, `xml`, `date`, `run`, `sum`, `fail`, `testing` or `assert` |
| `missing-docstring` | a function's body does not open with a docstring |
| `sql-built-from-values` | the SQL passed to `platform.query`, `platform.execute`, or a `platform.call` to `trino_query` or `trino_execute` is built with `+`, `%` or `.format()` from values rather than bound with `params=` |
| `call-in-loop` | `platform.query`, `platform.execute`, `platform.call` or `platform.export` runs once per element of a collection; a loop over `range()` that fetches one page per pass is not counted |
| `call-a-run-may-not-make` | a `platform.call` whose tool and command are written in the source is one no run may make: starting another run, changing scripts or handlers, releasing, deciding an approval (#2961). A test may declare its error, never a success. To start another script, write a row to an outbox table a webhook source reads |
| `save-state-without-read` | `platform.save_state` is called and `run.state` is never read |
| `test-called` | the script calls one of its `test_*` functions, which only the test runner calls |
| `test-module-outside-test` | `testing` or `assert` is used outside a `test_*` function, where a run can reach it; the finding names the function that reaches a helper |
| `constant-assertion` | an assertion compares only values written into the test |

The docstring rule is also what labels the [flow diagram](#documenting-a-script):
a step carries the first sentence of its function's docstring when no comment
above the `def` gives one, so every step of a script saved under these rules
says in plain words what that step does.

**Scripts saved before these rules** keep running exactly as they did,
including work at their top level, and keep their schedules: the rules are
checked when a script is saved, never when it runs. A new version of one is
held to every rule, like any other script's.

### Tests, and what a save runs

Every draft run and every run records each host call it makes and the answer
it was given, with the parameters, state and fire time it started from. A run
cannot read a clock or a random number and every effect goes through a host
binding, so a recording replays exactly. `run_draft` returns its recording's id
as `recording`; the portal's dry run returns it too.

A script carries its tests beside `main()`, versioned with its source: a
top-level `def` whose name starts with `test_`. A test names a recording once,
as a string literal, calls `main()` or any other function, and asserts on what
the execution produced. Every host call is answered from the recording, so a
test never reaches an upstream, and a write binding keeps what it would have
written.

```python
QUERY = "SELECT region, SUM(net) AS net FROM sales WHERE day = DATE :day GROUP BY region"

def main():
    """Exports yesterday's net sales by region."""
    day = date.add_days(date.of(run.fire_time), -1)
    rows = platform.query(QUERY, connection = "warehouse", params = {"day": day})["rows"]
    platform.export(name = "net-by-region", rows = rows, format = "csv")

def test_net_by_region():
    """The recorded run exports each region's net sales."""
    testing.replay("dpx_recording_of_a_draft")
    main()
    out = testing.outputs().exports[0]
    assert.eq([r["region"] for r in out.rows], ["east", "west"])
    assert.eq(out.rows[0]["net"], 1200)
```

The other scripts on this page show one feature each and leave their tests
out; a script saved today carries them. A whole script written the way a saved
one is, with a pure-function test, a test for each recorded path and a test of
its failure, is the built-in example `example-weekly-revenue`
(`manage_script get`), which the built-in knowledge page
`mcp:knowledge_page:platform-reference-script` shows with how each of its
tests was recorded and written. The instruction baseline names the page, and
the gates hold the example to every rule a save applies.

| `testing` | |
|---|---|
| `testing.replay("<run id>")` | the recording every host call in the test is answered from |
| `testing.answer(tool, args, answer)` | the answer a call gets, declared by the test: a call to `tool` whose arguments include every key and value in `args` is answered with `answer`, or with `error="..."` fails instead |
| `testing.answer(tool, args, answer, times=n)` | the same answer for `n` matching calls (1 to 1000), so a flow that makes nine alike declares it once (#2116) |
| `testing.answers(tool, args, [a1, a2, ...])` | successive matching calls answered in order, one each: how a test polls a job until its third answer says done |
| `testing.sample(tool, action)` | an answer the tool's contract already holds, every field the tool always answers set to the empty value of its type, so a test changes only the fields it reads and passes it to `testing.answer`; an unknown tool or action is refused naming the ones that declare an answer (#3115) |
| `testing.set_run(state=, params=, variables=, environment=)` | what `run.state`, `run.params`, `platform.env()` and `platform.environment()` read for the rest of the test, in place of the recording's. `params` binds as a run's values do; `variables` is the whole set of variables, each value a string; `environment` is a name, as `"prod"` (#3077) |
| `testing.steps()` | the interpreter steps the test has spent so far, the coverage instrumentation's own left out (#3010): `assert.lt(testing.steps(), 50000)` fails a test whose function's cost grows past its bound |
| `testing.outputs()` | what the execution produced so far, written nowhere (an appended output as one output, page by page as it is written): `exports` (each with `name`, `format`, `destination`, `key`, `columns`, `rows`, `row_count`, `body`), `publishes`, `notifies` (each notify call's arguments), `calls` (every tool call, with `declared` true when a declared answer answered it), `state`, `result`, `log` |

A row of an export reads as a dict (`row["region"]`, `row.get("n")`, `items`,
`keys`, `values`) but is its own type, which is how the save knows which
columns a test read. Compare rows with `assert.eq`, which compares their
contents; `==` between a row and a dict is `False`.

`assert.eq`, `assert.ne`, `assert.true`, `assert.contains` and `assert.lt`
(less than) fail the test at their line, saying what they got; `assert.fails(fn, *args)` returns the message
`fn` failed with. Neither module exists in a run, and a schedule never runs a
test. A call the recording holds no answer for fails the test naming the call,
for example `the recording holds no answer for platform.query("select 1")`. A
test that fails on a refusal the recording holds says the refusal was recorded,
in which run, and that `testing.answer` or a new draft replaces it: the test made
no call (#3185). A test that names no recording answers only what it declares, and its exports
are previewed.

A function no run can reach, one that neither a function the platform calls
(`main()`, `handle(req)`, a form's two functions) nor anything those refer to
uses, may use `testing` and `assert`, so the tests of one flow share a helper
such as `fake_login()` that declares the answers they have in common. A
function is reached when it is called or passed as a value; a local variable,
a parameter, an attribute or a keyword argument of the same name is not it. A test
still names its own recording: `testing.replay` in a helper is refused.

#### Declaring the answer a call gets

A recording holds only the calls a draft made. A draft stops at a write (a
`platform.call` that creates a resource, registers a table, posts to an API,
runs `trino_execute`, or a notification): its recording holds every call
before the write and none after. A branch that runs only when saved state is
present, or only when an upstream fails, is one no draft of a new script
takes. A test reaches all of these by declaring the answers:

```python
QUERY = "SELECT region, n FROM daily"

def main():
    """Files the day's extract and reports the resource it became."""
    rows = platform.query(QUERY, connection = "warehouse")["rows"]
    content = "region,n\n" + "".join(["%s,%d\n" % (r["region"], r["n"]) for r in rows])
    made = platform.call("manage_resource", {
        "action": "create",
        "filename": "daily.csv",
        "content_type": "text/csv",
        "content": content,
    })
    platform.result({"resource": made["resource_id"], "rows": len(rows)})

def test_files_the_extract():
    """The recorded draft's rows are filed as one resource."""
    testing.replay("dpx_recording_of_a_draft")
    testing.answer("manage_resource", {"action": "create", "filename": "daily.csv"}, {
        "resource_id": "r1",
        "reference": "mcp:resource:r1",
        "uri": "mcp://resources/r1/daily.csv",
        "filename": "daily.csv",
        "display_name": "daily.csv",
        "scope": "user",
        "path": "",
        "content_type": "text/csv",
        "size_bytes": 24,
        "message": "Created.",
    })
    main()
    out = testing.outputs()
    assert.eq(out.calls[1].args["content"], "region,n\neast,1\nwest,2\n")
    assert.eq(out.result, {"resource": "r1", "rows": 2})

def test_a_refused_create_fails_the_run():
    """A create the platform refuses fails the run with its reason."""
    testing.replay("dpx_recording_of_a_draft")
    testing.answer("manage_resource", {"action": "create"}, error = "quota exceeded")
    assert.contains(assert.fails(main), "quota exceeded")
```

Neither the draft nor the save created a resource: the draft stopped at the
create, and the tests answered it. `testing.outputs().calls` is how a test
asserts on what would have been written.

- The name is the one the call is recorded under: a tool (`manage_resource`), an
  `appdb.*` call, a tool an MCP gateway connection serves (`crm__create_invoice`),
  or, for a platform member that is no tool call, its whole name
  (`platform.mint_token`, `platform.verify_token`, `platform.decrypt`,
  `platform.secret_put`, `platform.secret_exists`, `platform.secret_delete`,
  `platform.scan`). `testing.answer`, `testing.answers` and `testing.sample`
  refuse any other at that line, naming the closest one, so `mint_token` is told
  `platform.mint_token`, and `platform.query` is told `trino_query` or
  `appdb.query` (#3185).
- Declared answers are matched in the order they were declared, before the
  recording, and each answers one call. A call nothing answers fails the test
  naming it.
- A declared answer is held to what the tool always answers, where the tool
  declares that: `manage_resource`, `manage_table`, `manage_asset`,
  `save_asset`, `trino_execute` and `notify` (which `platform.notify` and
  `platform.publish` call) do. An answer lacking a field the tool always
  returns, carrying a field of another type, or carrying a key a nested object
  never has fails the test naming every such field in one message, so a test
  cannot rely on a shape the tool never returns. The message names
  `testing.sample` and the `error=` form. The top level admits keys the answer
  does not name, because the platform adds its own there. A tool that declares
  nothing is not checked, and the test's result says so in its `notes`.
- `testing.sample("manage_asset", "get")` is an answer that check already
  passes (#3115): every field the tool always answers, each empty. Change the
  fields the script reads and declare it:
  `a = testing.sample("manage_asset", "get")`, `a["name"] = "Q3 revenue"`,
  `testing.answer("manage_asset", {"action": "get"}, a)`. The second argument
  is the value the tool's calls are told apart by (`action` for the `manage_*`
  tools, `format` for `trino_execute`); a tool with one answer for every call
  (`save_asset`) takes none.
- An answer carrying `rows` is altered by the check below the way a recorded
  query result is, so a test whose only data is a declared answer is still
  held to reading it.
- `testing.set_run(state = {"last": 5})` before `main()` reaches the branch a
  run with saved state takes; the calls that branch makes are declared.
- `testing.set_run(params = {"store": "north"})` binds against the parameters
  the script declares, as a run given the same values does (#3067): defaults
  applied, each value checked against its type, and an optional parameter left
  out reading as its type's empty value (`0`, `0.0`, `False`, `[]`, else `""`).
  A name the script does not declare fails the test with the message a run
  gives. A required parameter left out stays missing, so a test sets only what
  its branch reads. A test of source that is not saved yet sends its `params`.
- `testing.set_run(variables = {"MUTED": "yes"})` takes the branch a run
  takes with that variable set, and `testing.set_run(environment = "prod")`
  the one it takes in prod, whatever the recording was made with (#3077).
  `variables` replaces the whole set, so a name left out reads as not set; a
  value that is not a string fails the test naming the variable. What one test
  sets, the next does not read.
- A read the script makes more times than its recording holds -- a query, a
  resource read, an application database query -- is answered again with its
  last recorded answer, and the test's `notes` name the call and how often
  (#3078). Two recorded answers answer first, second, then second again. A
  write is never repeated: a create made once more than recorded fails as it
  always has. The replay a save runs over earlier runs stays strict, so a
  script changed to read twice is still reported as making a new call.
- A `platform.publish` answered by a declared answer, for a name the test wrote
  no output under, passes with a line in the test's `notes` saying the name was
  not checked: a run publishes only an output the script has written, or an
  asset's id.

#### Calls recorded without their arguments

A recording leaves out what was sent to an API connection whose
[`keep_call_arguments`](../server/api-gateway.md#keep-call-arguments) is off
(#3183). The run's page names those connections. A test that replays the run
matches a call on one by its order among the calls recorded to the same tool,
connection and operation, so a test can change what a call sends and still be
answered, and cannot check what was sent by replaying it: assert on
`testing.outputs().calls` instead. A call past the last one recorded fails the
test saying so:

```text
api_invoke_endpoint on translate: the recording has 1 call to this connection
and the test made 2. Its arguments are not kept, so calls are matched by their
order.
```

A recorded answer is kept when the call succeeded. A recorded failure is its
status and class, without the upstream's message.

`manage_script command=test` runs the tests of the source sent, or of the saved
script, and reports each test's result, the failing assertion and its line, and
statement coverage: how many of the script's statements the tests reached and
the lines of the ones they did not. Coverage counts statements; the branches
inside one expression (`a if c else b`, `and`, `or`, a comprehension's `if`)
are not measured. `ok` says whether the tests would let the source be saved:
it is false when one fails, when they reach too little of the script and when
they leave an output unread, and `save_refusal` is then the sentence a save
refuses with (#3194). `passed` and `failed` count the tests alone.
`command=recording` with `run_id` reads a recording.

A save runs the tests:

- A script is saved only with at least one test, every test passing, and at
  least 80% of its statements reached; the refusal names the lines no test
  reached.
- A test that makes no assertion is refused.
- A test that still passes when the query rows it replays or declares are
  altered (the last row of each result dropped, and the first row's values
  changed) is refused: its assertions do not read what the script made of the
  data. A test that the run fails, with `assert.fails(main)`, is not altered:
  a failure that holds whatever the rows were is what it checks. Nor is a test
  whose execution produced no output at all (nothing exported, refreshed,
  staged, returned, or sent through a tool other than the query tool): nothing
  came of the rows for an assertion to read.
- The tests together read every output their executions produced: each
  column of each export's rows, the staged state, each notification, each
  published data region and `platform.result`. A column is read by reading it
  from a row, or by handing a row or the rows to an assertion; `.row_count`
  and `.columns` read no column. One test may read what another produced. A
  save that leaves one unread is refused naming it, for example
  `output "weekly" column "region" is never asserted on`, and `command=test`
  lists them under `unread`. Only outputs the tests' executions produced
  count: an output behind a branch no test takes is the coverage rule's to
  report.
- A script saved before tests were required keeps running as it is. Its next
  version is saved with tests that meet every rule above, like any other
  script's.

### What a new version changes

A new version of a script that has run replays the script's five most recent
recorded runs through both the saved version and the new one, and compares
what they produced: an output's rows, columns and their types, the state it
would save, the notifications it posts, `platform.result`, and any host call
the recordings do not hold. It also compares what each version reaches: the
tools, connections, destinations and host bindings. A recorded run the saved
version itself cannot replay (it was recorded under an older version) is not
compared.

No difference and no new reach: the save goes through, which is how a refactor
is shown to be safe. Otherwise the save is refused, naming each difference,
until it carries `change_summary`, what the automation will now do
differently in plain words for the person it runs for, in at most 500
characters, and `user_agreed=true`,
once that person has agreed. Both are kept on the version with who saved it
and when. A person approves behavior, never code; there is no second approver.
`validate` reports the same differences without saving, so the change can be
described before it is asked for. In the portal editor, a save refused this way
lists the differences and asks for the summary. The script's page lists every
version's summary under **What changed**, with who saved it and when it was
agreed, for anyone reading the automation: no code, diff, lint output or test
result is shown there. The newest three are shown and the rest open with
**Show N more**, which the browser remembers (#2185); every version, with the
code it changed, is listed under Source.

![What changed](../images/screenshots/light/user-script-changes-light.webp#only-light)![What changed](../images/screenshots/dark/user-script-changes-dark.webp#only-dark)

### Libraries

A library is a script that defines no function the platform calls: no
`main()`, endpoint `handle(req)`, form functions, policy `decide(call)` or
transform `transform(call, result)` (#2852). It is pure code other scripts
load, so the pagination, date windows, response handling and table shaping many
scripts repeat is written once (#1941). It is created with `manage_script
create` like any script, and a source defining none of those is saved as a
library. It is held to
the same checks as a script: one format, the rules above, and tests reaching
80% of its statements. Its tests call its functions directly:

```python
def last_week(day):
    """The seven days before day."""
    return {"from": date.add_days(day, -7), "to": date.add_days(day, -1)}

def test_last_week():
    """Checks a Monday's week."""
    week = last_week("2026-09-28")
    assert.eq(week["from"], "2026-09-21")
    assert.eq(week["to"], "2026-09-27")
```

A library names neither `platform` nor `run`, and a save naming either is
refused on the line that does (`library-effect`). A library shapes data; the
script that loads it makes the calls, so `validate` on that script still
reports everything it reaches.

A script loads one version of a library at its top level:

```python
load("lib:date-windows@2", "last_week")

def main():
    """Exports last week's net sales."""
    week = last_week(date.of(run.fire_time))
    rows = platform.query(
        "SELECT region, SUM(net) AS net FROM sales WHERE day BETWEEN DATE :from AND DATE :to GROUP BY region",
        connection = "warehouse",
        params = week,
    )["rows"]
    platform.export(name = "weekly-net", rows = rows, format = "csv")
```

- **The version is required.** Every save of a library is a new version, and a
  saved version never changes, so a new version of a library changes no
  script until that script names it. A run, a draft, a test and the replay a
  save compares versions with all run the version named.
- **A library may load another library** the same way. A load of a library or
  a version that does not exist is refused on save, and so is a load cycle.
  Since a load can only name a version already saved, two libraries cannot
  come to load each other.
- **Anyone may load any library.** A library reaches nothing, so loading one
  grants nothing, and a library's name is unique across the platform, whoever
  owns it. A library and another person's script may share a name: a load
  resolves among libraries only.
- **A save names what already exists elsewhere.** `shared_code` lists each
  function the save adds that a library or another script already defines, with
  the load line or the scripts, and refuses nothing (#2273). The ones the saved
  version already had are counted in `shared_code_count`; a first save, and
  `verbose: true`, list every one (#3198).
- **A library is never run or scheduled.** `run_script`, `run_draft` and a
  schedule refuse it. It cannot be deleted while a script's current source
  loads it; the refusal names those scripts.
- **A script does not turn into a library.** A script keeps its `main()` (or
  the function its handler calls). A library whose new version defines one of
  those functions is saved as a script, unless another script's current source
  loads it, when it stays a library so that script keeps running (#2852). A
  library saved before `decide` and `transform` made a source a script becomes
  one on its next save the same way, and a handler set on it before then is
  refused saying so.

`validate` reports `library: true` for a library and `libraries` for the
library versions a script loads. The script's contract, the document a
`mcp:script:` reference resolves to, says the same, and for a library lists the
scripts using it. In the portal, **Automations** says **Library** in a library's row, and its
filter by what starts an automation has **Not started: library**
(`GET /api/v1/portal/scripts` takes `kind=script` or `kind=library`; any other
kind is refused with 400). A library's page shows how it is loaded and the automations that use it, under **Used by**, in
place of running and scheduling it. It has no **Flow** tab, since a
library makes no platform calls: **Functions**, under **Code**, lists each function a script can load, with
its parameters as written and the first sentence of its docstring, and the
`load("lib:<name>@<version>", ...)` line that loads them all from the version
shown. A function whose name begins with an underscore is private to the
library, and a `test_` function is its test; neither is listed.

A script keeps the library version it pins: a newer save of the library does
not move it, and being behind is never an error (#3252). `manage_script get`
and `validate` answer `libraries`, one entry for each library the script loads,
with the `version` it pins, the `latest` saved, `behind`, and `changes`: each
version after the pinned one up to the newest, oldest first, with its
`change_summary`, author and date. `get` of a library marks each script under
`used_by` with the library's `latest` and whether it is `behind`, and
`manage_script list behind_on=<library>` lists only the scripts loading it at
an older version (`GET /api/v1/portal/scripts?behind_on=<library>`, the total
counted the same way). In the portal a script's page lists its **Libraries**:
each library's pinned and latest version, and the newer versions with their
summaries. **Use a newer version…** shows which functions are new, changed or
gone and which of them the script uses, and saves the change as a new version;
the tests run first. A vendor library
(`lib:<catalog>/<name>`) reads its latest version from its API catalog, and
when the reader cannot see that catalog its row shows the pinned version only
and says the change summaries are not shown. A library's **Used by** marks each
automation that is behind and links to **Automations** showing only them, which
says so above the list and leads back to all.

### Loading a file's text

A page script, a SQL file, an HTML template or a GraphQL document is kept as a
managed resource of its own, edited and reviewed as itself, and loaded by the
script that uses it instead of being escaped into one Starlark string (#2113):

```python
load("res:global/flows/sync/page.js", PAGE_JS = "text")
```

The module is `res:` followed by the file's `mcp://` address after the scheme
(`res:global/...`, `res:persona/<name>/...`, `res:user/<you>/...`). It binds the
file's text, and `NAME = "text"` is the only binding it takes. A save reads each
such file under the saver's access and pins the version it read: every run of
that script version reads that file version, whatever the file holds now. Edit
the file with `manage_resource`, then save the script again to pin the new
version. `run_draft` reads the file as it is now. A run's and a draft's
recording keeps the version each load read, so a test replaying an older run
reads the text that run read, and a test naming no recording reads the file as
it is now. `validate` reports the files a script loads as `resources`.

A pinned version is kept however often the file is replaced, past
`resources.managed.max_versions`, and `manage_resource delete` refuses a file a
script's current version loads unless given `force`; the file's details say how
many managed scripts load it. A library loads no file.

### Sending source by reference

`manage_script create`, `update`, `run_draft`, `validate` and `test` (#2942) take
`source_ref` in place of `source`: a
managed resource holding the source, as `mcp:resource:<id>` or its `mcp://`
URI, written once with `manage_resource` (#2114). A long script is then sent
once rather than in every call that revises it.

A create the gates refuse is kept as a pending create of its name. Fix it with
`command=patch name=<name>` rather than sending the whole source again; the
patch that passes every gate saves the script, and `get` reads the pending
source meanwhile.

A `patch` or `update` of a saved script the gates refuse is kept for 24 hours as
its author's pending change (#2919): no run executes it, nobody else reads it, and
`get` shows it as `pending_change`. The next `patch` edits it, so it carries only
the fix, with `change_summary` and `user_agreed` once the person agrees to what
the script will do differently. The agreement is to the source that call saves
(#3167): a patch carrying edits, the summary and the agreement saves in that one
call when its tests pass, whether or not a change was pending. A
save passes every gate again, a change made to a version that is no longer the
saved one is dropped, and `discard_pending=true` drops it. A refusal lists every
gate that could be checked, not only the first.

### Drafting with edits

`validate`, `test` and `run_draft` take `edits`, the list `patch` takes, in
place of `source` (#3168). The edits are made to the caller's pending change of
the script, or to its saved source when there is none, and the result is kept as
the pending change. A call that sends neither `source` nor `edits` acts on the
pending change when there is one, and otherwise on the saved version;
`source_used` in the answer says which it was (`sent`, `pending_change`,
`pending_create` or `saved_version`). A round of work on one function then sends
that function:

```json
{"command": "test", "name": "nightly-orders", "edits": [
  {"op": "replace", "find": "assert.eq(len(rows), 2)", "replace": "assert.eq(len(rows), 3)"}]}
{"command": "run_draft", "name": "nightly-orders"}
{"command": "patch", "name": "nightly-orders", "change_summary": "Includes returns.", "user_agreed": true}
```

The second call drafts the source the first one tested, and the third saves it.
An edit that does not resolve is refused naming it, and nothing is run or kept.
A pending create is edited the same way. `dry_run=true` on any of the three acts
on the edited source without keeping it.

`patch` with `dry_run=true` also runs the save gate on the edited source: the
tests, the replay of recent runs and the reach. The answer carries `ok`,
`save_refusal` when a save would be refused, `findings`, `tests`,
`differences`, `replayed`, and `change_needed` when only the summary and the
agreement are missing. It saves nothing and leaves the pending change as it was.

A refusal, and `validate`, leave the formatted source out unless
`verbose=true` (#3106); findings' line numbers refer to that formatted source.

A `diff`, and the diff a `patch` answers with, show a changed line longer than
400 characters as the span that changed with its surroundings elided, and a
behavior comparison elides a long result or state difference the same way
(#2115). `verbose=true` shows each line whole.

### Changing several scripts in one call

A change that reaches several scripts, such as a table that moved, is found and
made in two calls (#3200).

`locate` takes `names` or `application` in place of `name` and searches every
script they hold, at most 20. The answer lists each script that holds the text
with its `version`, `count` and `matches`, and the `total` across them. `limit`
holds over the whole call; `truncated` says it cut the matches.

```json
{"command": "locate", "application": "orders", "find": "sales.orders"}
{"command": "patch", "names": ["orders-rollup", "orders-export", "orders-alerts"],
 "edits": [{"op": "replace", "find": "sales.orders", "replace": "sales.orders_v2", "occurrence": "all"}],
 "change_summary": "Reads orders from the new table.", "user_agreed": true}
```

`patch` with `names` makes the same `edits` to each script. `scripts` gives each
its own, as a list of `{"name", "edits"}` with an optional `owner_email` and
`base_version`. Either list may be sent as a string of JSON. A name may be a
`mcp:script:<id>` reference. The call changes source alone: a script's other
fields are changed by an `update` or a `patch` of that script.

Every script passes the gates of its own patch: its owner or an administrator
sends it, its source parses and lints, its tests pass, and a behavior change
carries `change_summary` and `user_agreed`, which the call sends once for all of
them. The scripts are then saved in one transaction. When one is refused, or one
changed after the call read it, none is saved:

- A script that is not found, or not the caller's to change, refuses the call
  with an error naming it.
- A script the gates refuse answers `status: "invalid"`, with `ok` and
  `save_refusal` for each script. Unlike a refused patch of one script, nothing
  is kept as a pending change: send the whole call again.
- A script with a pending change of the caller's is refused until that change is
  saved or `discard_pending=true` drops it.

`dry_run=true` saves nothing and answers each script's diff, tests and whether it
would be saved.

Each version the call wrote carries the summary, and its `saved_together` in
`command=versions` lists the scripts of the change with the version each was
saved as. **Versions** on a script's page shows the same line and links
the others. A script deleted since is counted, not named.

### Checking an edit before saving it

The editor offers the same two checks `manage_script` offers an agent, on the
page the author is already looking at — worth doing before every save, since
the save is the version that runs.

**Check** in the portal, `validate` for an agent (`POST
/api/v1/portal/scripts/{id}/validate`), parses the edited
source and reports the capabilities, connections and destinations it would
reach, with a correction for every finding. It executes nothing and stores
nothing; **Check** then runs the tests too. Where a list is known to be incomplete — a `platform.query` call that
computes its connection rather than naming one — the report says so, because a
list that silently omitted a computed name would be a false statement.

![A draft run of an unsaved edit](../images/screenshots/light/user-script-dry-run-light.webp#only-light)![A draft run of an unsaved edit](../images/screenshots/dark/user-script-dry-run-dark.webp#only-dark)

Validate also checks each destination the source names literally against the
set this deployment declares, and reports the ones it cannot serve in the
words the run itself would use. Destinations are resolved by name at run time,
so the declared set changes underneath a stored script with no script edit;
validate is where an operator finds the affected scripts without running each
one. A destination the source computes is not readable from the source and is
reported by `dynamic_destinations` instead. A save is deliberately not checked
this way: refusing it would take away the edit that fixes the script.

**Try…** in the portal, `run_draft` for an agent (`POST
/api/v1/portal/scripts/{id}/dry-run`), executes the edit
under the author's own identity and persona, with the draft limits, persisting
nothing: `platform.export` reports the shape and size of each output instead of
writing it, no asset is versioned, and no object is delivered. A write reached
through `platform.call` is refused rather than made, and the response names the
call that ended the run in `refused_write` — the point of a draft is to
exercise a landing pipeline without landing (#1664). It is the same execution
`manage_script command=run_draft` performs, through one implementation
(`internal/platform/scriptdraft`), so neither surface can drift from the other.

**What was written.** Each export in a `run_draft` answer of a text format
(CSV, JSON, Markdown, HTML and the other document formats) carries `body`, its
first 2 KB, and `truncated`, true when the output holds more (#3169). The
bodies of one answer are held to 8 KB together, so a later export may show less
or nothing, with `truncated` true. A binary format, an Excel workbook, reports
its shape alone. A file an export tool writes through `platform.call` is listed
under `writes` with no body. A
body is what the draft wrote as its caller: a form's sensitive field the script
did not decrypt is the ciphertext it read, and a stored secret is the
`{{secret:<name>}}` the script wrote, or the redaction an answer holds in its
place. It is in the answer only: the recording, the audit row and the dict the
script receives do not carry it.

**Writing for real.** A pipeline whose next step reads what the last one
created cannot be rehearsed without the create, so both surfaces take
`allow_writes`: `manage_script command=run_draft allow_writes=true`, and the
editor's **Really write** in **Try…**. The run then
writes as the caller — the authority it already had — and the response lists
what persisted under `writes`: one entry for each distinct tool and call, in
the order first made, with `count`, and `writes_total` for all of them (#3198).
A draft that files 50 resources and deletes 2 answers two entries and a total of
52. A POST that only searches does not
need it once an administrator marked that operation as only reading on its
connection, and the refusal names the connection, method and path to mark
([API gateway](../server/api-gateway.md#operations-that-only-read)).
`platform.export` writes too, through
the same writer a platform run uses (#1822): the record comes back with
`preview` false and the reference, uri and version of what it wrote, and a
`register=` argument makes its table, so an export-then-register-then-query
pipeline runs end to end in a draft. A library output lands in the caller's
library, and a portal output becomes a version of the script's own asset, with
the version's change summary naming it a draft. `platform.save_state` still
reports the state rather than saving it. The control clears itself after each
run, because writing for real is a decision about one run.

**Which functions spent the steps.** A draft reports, under
`steps_by_function`, the ten functions that spent the most of its steps, most
first: each with `function`, `file` (for a library's function), `line`,
`calls` and `steps` (#3010). A function's steps are its own, not those of the
functions it calls, so `main` reads small when the work is in what it calls.
A draft stopped at its step limit names them in its error too, for example
`... the functions that spent the most steps: slow_join (1840211 steps, 1
calls), main (1204 steps, 1 calls); simplify the script or move the work into
SQL`; a library's function is named with its file, `lib/util:helper`. `command=test` returns the same list
summed over every test, the tests themselves left out, and each test's own
`steps`. Only a draft and a test count steps per function; a platform run does
not, so it runs no slower for it. A call a built-in makes over and over, such
as a `key=` function `sorted` calls for each element, counts as one call.

**A draft in an application.** A draft of an application's script, or of one
given `application`, runs its SQL in the application's first environment, and
`platform.environment()` and `platform.env(...)` read that environment's name
and variables, as a run there does (#3068). The answer names it as
`environment`. A value holding `{{secret:<name>}}` is handed over as written.
A draft outside any application reads `None` and the fallback.

**A script that is not saved yet.** `manage_script command=run_draft` also
runs source sent under a name the caller has no script by, as the script it
would be saved as: `params` declares its contract, `args` binds values against
it, it reads the empty state a script that has never run reads, and nothing is
saved. The response carries `saved: false`. With `allow_writes` it can write to
`resources` and to a bucket destination; a `portal` output belongs to a saved
script's own asset, so it is refused until the script is saved. The editor's
dry run always runs a saved script, because the editor edits one.

**A long draft.** A draft stops after 60 seconds. A flow a short draft cannot
get through, such as driving a slow web application or waiting on a long
export, is drafted by an administrator with `timeout_seconds` up to the
deployment's `scripts.draft.max_seconds` (#2117):

```yaml
scripts:
  draft:
    max_seconds: 900   # the longest an administrator's draft may run; 60 to 3600 (default 60)
```

An administrator's draft asking for more than 60 seconds runs in the
background, and `run_draft` answers its `run_id` at once. It does so even when
the deployment's `max_seconds` lowers the ask to 60 (#3003): a model client
gives up on a call after about a minute, so a draft answered inline at that
length would arrive after the caller had gone. `manage_script command=runs
name=<name>` for a name no saved script has lists the caller's background drafts
run under that name, newest first; a draft that was never saved and ran inline
has no run history, and its answer is its whole record. `manage_script command=get_run run_id=<id>` reads its log
and progress as it goes, and once it ends returns what `run_draft` would have
answered, its recording among it, so a test can be written from it without
saving first. It is the same draft in every other respect: it runs as the
caller, writes only with `allow_writes`, and is recorded. A background draft is
kept in `script_draft_runs` for seven days after it ends, so `get_run` answers
it on any replica; one whose replica stopped reads as failed once its deadline
has passed or, sooner, once its replica has not written it for a minute. One
replica runs at most four background drafts at once; a fifth is refused until
one ends. Anyone else asking for more than 60 seconds is held to 60, and the
answer says so (#2942); `help` reports the cap as
`draft_max_seconds`.

**Draft limits by persona.** An administrator can let other people run longer
drafts under **Admin > Settings > Draft limits** (#3246): each persona
listed there may run a draft for up to its own number of seconds, more than 60
and at most `scripts.draft.max_seconds`. Somebody who holds several personas has
the longest limit among them. A member's draft past 60 seconds runs
in the background exactly as an administrator's does, and an ask past their
limit is lowered to it, the `timeout_note` naming the persona. Without the
setting, nothing changes. The limits are kept in the `draft_limits` platform
setting and set with `GET`/`PUT /api/v1/admin/settings/draft-limits`; a call
made by a tool, an agent's through the platform-admin connection among them, is
refused with 403, so an agent cannot raise its own limit. The platform knows a
call is a tool's when it arrives through a self-dispatch connection or the
platform-admin connection; an api connection an administrator points at the
platform's own address without self-dispatch, holding an administrator's
credential, is not marked, so give no such connection to a persona whose limit
it should not set. `help` reports the
caller's own limit as `draft_max_seconds`. One person has at most two
background drafts running at once, on all replicas together; a third is
refused naming the bound. A person reads their background drafts with
`get_run` and stops one with `cancel_run run_id=<id>`, which marks it
`canceled` (migration 000337 admits the status) and stops it at its next
report; someone else's draft is not found.

Which calls count is decided by a declared table (`internal/toolwrite`), and it
is deny-by-default: a tool no rule names is treated as one that persists.
`api_invoke_endpoint` is classified by the HTTP method it sends, resolving an
`operation_id` through the api gateway's catalog; `graphql_query` by whether the
operation that will execute is a mutation; and a tool the platform did not
define, such as anything an MCP gateway connection proxies, by the upstream's
own `readOnlyHint`.

A verb whose class depends on a second argument is classified by both:
`manage_script command=state` reads unless its `state_action` is `set` or
`clear`, so a watchdog that reports another script's state can be dry-run
without `allow_writes` (#1821), and `manage_resource` `get` and `list` read
while its `create`, `replace_content` and `delete` write. Every verb an action
tool's schema admits is named as a read or a write, and a structural test fails
on one that is named as neither (#1827), so a verb added to a tool cannot be
refused in a draft without somebody deciding that it writes. The built-in `util`
connection's `fetch_url` (`POST /util/fetch`, by path or by `operation_id`) is a
read in a draft (#2976): it reads a public URL through the egress guard and
writes nothing, so no administrator has to mark it. A POST on any other api
connection that is not marked read-only is still refused with `refused_write`.

Both surfaces execute the source sent with the call, which is the whole point:
a save is immediately the version `run_script` executes and a schedule fires,
so a dry run is the only way to try a change without making it live. Sending no
source runs the saved version, which is how a script nobody has edited is
dry-run. The static read runs first either way, so a source that cannot parse,
one carrying an inline credential, or one naming an undeclared destination is
refused before the interpreter starts.

Neither introduces authority. A dry run is the caller's own session: it is
authenticated, authorized, rate limited and audited exactly as the same calls
typed by that person directly would be, and there is nothing reachable through
it that its caller could not already reach. Values bind against the live
record's contract, which is what the code beside them was written against.

A replica runs a small fixed number of drafts at once, because an interpreter's
heap cannot be capped and how many are running is what bounds it. A request that
cannot get a slot within a few seconds is answered as busy — a `503` saying to
try again — rather than held open.

**The account kept.** Each dry run is recorded as an account of itself: who
ran it, when, how it ended, what it printed, and the shape of the outputs it
would have written. The account is keyed by the SOURCE that executed, so it
attaches to whichever version later carries that exact code — which is the
order authors work in, since an edit is dry-run before it is saved. A version
with no account is code that first executes unattended, and the version detail
states that plainly.

An author's accounts are trimmed to the most recent handful per script, so the
table is bounded by the authoring loop rather than by how many times somebody
pressed the button.

### Who sets a cadence

The owner of a script sets its cadence, and so does an administrator: it is the
same rule reading and editing answer to. A cadence carries no authority of its
own — the run gate and the persona filter are re-read at every fire — so
re-timing a script reaches nothing the script could not already reach.

The portal asks for a cadence in the terms a person has it in: hourly, daily,
weekdays, chosen days, a day of the month or its last one, a time, a zone. It
says the schedule in words, shows the next five runs before it is saved, and
names the other automations that start at the same minute
(`GET /api/v1/portal/schedules/preview`). An expression it cannot express is
still settable, through **Cron**, and an expression an agent wrote through
`manage_script` opens there as itself.

The same actions are on the portal, in the **Handlers** tab of the page the
owner already reads their script on: `POST /api/v1/portal/scripts/{id}/handlers`
adds a schedule, `PUT /api/v1/portal/handlers/{id}` changes one, and `POST
/api/v1/portal/handlers/{id}/enable` and `.../disable` resume and pause it, all
restricted to the script's owner and to administrators. See
[Automations in the portal](../portal/scripts.md#handlers).

A cadence on a disabled or retired script saves and stays inert — which both
the tool and the page say plainly rather than leaving an owner waiting on an
automation that was never going to run.

Every run the platform executes is also measured: `script_runs_total`,
`script_run_duration_seconds`, `script_runs_running`, and
`script_missed_fires_total`, labeled by script and trigger. See
[Observability](../server/observability.md). A missed fire is a run that does
not exist, so the platform also counts them by the hour for 400 days, and
**Runs** shows an administrator the planned runs that did not start.

### Days that follow the run

A schedule's bound values may contain these tokens. Each expands, at the moment
the fire is materialized, to a day (`2026-03-31`) in the schedule's own timezone,
and the expanded value is what the run row stores:

| Token | Is |
|---|---|
| `${fire_date}` | The day of the fire |
| `${fire_date-7}` | A number of days before it, 1 to 999 |
| `${last_month_first}`, `${last_month_last}` | The first and the last day of the month before |

They stand in a text, or as the ends of a `date_range`:

```json
{"period": {"from": "${last_month_first}", "to": "${last_month_last}"}}
```

Any other token is refused, naming these.

A script that computed today's date itself would produce a different answer every
time it ran, and a run nobody can reproduce is not a governed run. With the date
pinned onto the run, re-running it later with the same parameters asks the same
question. Anything else a date needs is arithmetic the script does on these
values through the date module, where a reader can see it.

`date.of(run.fire_time)` is the fire's date in UTC, which for part of every day is
not the schedule's. Name the schedule's timezone to get the same date as the
token: `date.of(run.fire_time, zone="America/Los_Angeles")`. See
[Dates and times in a time zone](text.md#dates-and-times-in-a-time-zone).

The bound values are checked against the script's parameter contract when the
schedule is set, not at the first fire: a schedule that could never bind is
refused while somebody is still looking at it.

### Seeing every schedule at once

**Automations > Schedules** draws when every scheduled script runs. It answers
questions that otherwise mean opening each script: whether ten hourly jobs all
land on the same minute, or what runs overnight.

![When every schedule fires](../images/screenshots/light/user-scripts-schedules-light.webp#only-light)![When every schedule fires](../images/screenshots/dark/user-scripts-schedules-dark.webp#only-dark)

The timeline covers a day, a week from Monday to Sunday, or 13 weeks. Each
schedule is one row, labeled with its script's name and how often it runs in
words, with the number a day for a frequent one; a script with several schedules
has a row for each. The rows are in three parts: **At set times**, in the order of
the first run, **Every few hours** and **Every few minutes**. Runs that started are
drawn with their result and planned ones without. Runs too close together to draw
one by one are a bar, on which failed runs are still marked.

When five or more scripts with a set time start at the same minute, a line above
the timeline of a day or a week names the most crowded minute, and its button
shows only those schedules. Scripts that start then because they run every few
minutes or hours are not among them; their number is given beside it.

The same schedules are also a list,
with the last and the next run of each, searched and filtered by owner, project,
state, how often they run, category and tag. Everyone signed in sees every
schedule.

Every fire is expanded by the server with the same parser the scheduler fires
from, and in the schedule's own timezone. The axis is the viewer's, so a 7 AM
New York job and a 7 AM Los Angeles job are drawn three hours apart.

The timeline reads `GET /api/v1/portal/schedules/timeline` (`by` is `day`, `week`
or `quarter`, `from` a day, `tz` an IANA zone; `busy` is that minute) and the list `GET
/api/v1/portal/schedules/list`. `GET /api/v1/portal/scripts/fires?tz=<IANA zone>`
still answers the fires of today, of this week and of three months, each row's
capped at 500 with `fire_count` and `truncated`, and lists a schedule the server
cannot parse under `unreadable` with the reason.

The automations themselves are listed by `GET /api/v1/portal/scripts/list`. With
`sort=next_run` those without a planned run are last. `first=attention` puts the
ones that cannot run, or whose last run failed and nobody has looked at, before
the others in any order, before the page is cut.

### Overlap, misfires, and what a schedule guarantees

**One fire, one run, however many replicas.** Every worker replica materializes
due schedules, with no leader and no election. Several notice the same fire at
the same moment, they all try to write the run, and a unique index on
(schedule, fire time) means exactly one of those writes survives. Due
schedules are looked for every 30 seconds, so a fire becomes a run within that
of its time; `MCP_PLATFORM_SCRIPT_SCHEDULER_INTERVAL` (a duration such as `2s`)
overrides it, for a local stack proved against in seconds. Cron still fires at
most once a minute.

**Overlap policy: skip if the previous run is still going.** A fire arriving
while the schedule's previous run is still pending or running does not queue
behind it. It is recorded as a `skipped_overlap` run — a terminal row nothing
ever claims — so the skip appears in the run history rather than as silence.
Its reason names the open run it waited on, what started it and since when.

**One run at a time, whatever starts it.** The overlap policy above is per
schedule. A run started with `run_script` or from the portal has no schedule,
so by default runs of one script may overlap: a `run_script` run can execute
beside a scheduled one, and two `run_script` runs beside each other. The state
check at save time (below) is then the only guard, and it acts after the fact:
the later run's side effects stand, it fails with `state_conflict`, its cursor
is not saved, and the next run repeats its work.

A script whose runs must not overlap sets `exclusive` (`manage_script update`
with `exclusive="refuse"`, shown by `get`; in the portal, **The new run is
skipped** under the script's **Runs**). `exclusive` is `off` (the default), `refuse`
or `queue`; `true` and `false` are read as `refuse` and `off`, which is what the
setting was before it had a third value. Under `refuse`, while any run of it is
pending or running:

- a scheduled fire is recorded as `skipped_overlap`, naming the open run;
- `run_script` and a portal run are refused before anything is queued, naming
  the open run (id, what started it, since when) so the caller can wait for it
  or cancel it. The portal answers `409`.

It is enforced by the database, not checked first: a partial unique index holds
an exclusive script to one open run (migration `000176`), so two replicas
inserting at the same instant cannot both succeed. A run reclaimed after its
worker died is the same row, so it never counts twice. Turning the setting on
while more than one run is open is refused until at most one is.

Under `queue` (**The new run waits**) a second run is accepted rather
than refused, and stays pending until no other run of the script is running,
then runs; runs are taken in the order they were started (#2209). It is for an
author starting several runs by hand against an upstream that takes one
request at a time. A second partial unique index holds a queued script to one
running run (migration `000205`), so two replicas claiming at once cannot both
start one, and turning `queue` on while more than one run is running is
refused. A connection that takes a limited number of calls is better served by
its own `max_concurrent_calls`, which holds every caller to it, not only one
script's runs ([GraphQL gateway](../server/graphql-gateway.md#upstreams-that-take-one-call-at-a-time)).

**Misfire policy: fire once, for the latest.** After a gap the platform was not
materializing through — a stopped worker deployment, a restored database — one
run materializes, for the most recent fire that has come due, and the fires
before it are counted on the schedule's `missed_fires`.

**A fire that cannot run is recorded** (#2936). When a fire comes due and is
refused (an environment that runs released versions only whose release holds no
version of the script, for one), the first of an unbroken stretch is a run ended
with cause `refused` and the reason, which counts as a failing automation and
alerts like any failed run. The handler shows the reason and since when until a
fire runs. `handler_set` takes `environment` for a schedule or webhook handler of
a script in an application, and its answer says which environment and version it
will run, or that nothing will run yet and why (#2943).

A catch-up burst the
moment the platform recovers is worse than a visible gap: each of those runs
would compute a date nobody is waiting on any more, all at once, against the
warehouse.

What that gap costs depends on how the script finds its window. A job that
computes its window from `run.fire_time` (the previous day, the previous hour)
leaves the missed fires uncovered, and a backfill is a `run_script` call per
missing window with the parameters that name it. A job written against its own
[state](#state-what-a-run-carries-to-the-next) needs none of that: it reads
`run.state["synced_through"]`, pulls from there to the fire time, and saves the
new mark, so the fire after downtime covers everything the missed fires would
have. Backfill still exists for a job that wants a specific window.

A script that reads events an external system posts to an
[inbound webhook source](../server/webhooks.md) reads the source's table like
any other, on its own schedule; the patterns for a daily read and for a
`landed_at` watermark are in
[Reading the data](../server/webhooks.md#reading-the-data).

**A failed scheduled run is mailed to the person accountable for it** — the
script's owner — carrying the run id, the failure, and the tail of what the
script printed. Failures of runs
requested through `run_script` are not mailed: that failure is already in the
response its caller is reading. Like every other notification, it needs the
email substrate configured, and a recipient can turn their own mail off.

A schedule that is paused resumes on the fire it was parked on, which the
misfire policy then collapses to one run — a pause is downtime, and gets the
same treatment. While it is paused it reports no next run: the stored due time
is what it will resume on, not a fire anything is going to produce.

## Running one for each event a webhook source stores

A script runs for a [webhook source](../server/webhooks.md) through a webhook
[handler](handlers.md) (#2332, #2434): a form's source (`form-<endpoint>`), a
source an external system posts to, an imap source or an application database's
outbox. Several scripts may run for one source and one script for several, each
pair a handler of its own. Each event the source stores enqueues one run of each
script with an enabled handler for it, with trigger `event`, once the event is
durable: the enqueue is one
database transaction before the sender is answered, and the run itself never
executes inside the sender's request, so a slow or failing automation cannot
slow the sender, and a failure to enqueue is logged without refusing an event
that is already stored. The run executes through the run queue and its workers under
the script's saved author roles, as a scheduled run does, and reads the event
as `run.event`:

| Key | What it holds |
|-----|---------------|
| `id` | The event id the source stores, the one the run is made once for |
| `type`, `key` | The event's type and key, as the source read them |
| `received_at` | When the source received it, RFC 3339 in UTC |
| `source` | The source's name |
| `payload` | The event's JSON; a form submission's holds `values`, `fields` and `submitter` |

```python
def main():
    """Tells the sales team about each contact form submission."""
    values = run.event["payload"]["values"]
    platform.notify(channel = "sales", title = "New request from " + values["email"])
```

`run.event` is `None` on every other run. A run binds each parameter's
default, since an event passes none, so `handler_set` refuses a script with a
required parameter and no default, naming it.

Add one with `manage_script command=handler_set kind=webhook
event_source=<source>`, or on the automation's page with **Add handler** >
Webhook; `handler_disable` pauses it and `handler_delete` removes it, leaving
the runs it started. The owner and an administrator add one, as they add a
schedule. Naming a source is reading every event it stores, so an administrator
may name any source and anyone else only the source of a form whose script they
own. `manage_script update` with `event_source` was removed and is refused,
naming `handler_set kind=webhook`; migration `000247` moved each script's
`event_source` into a webhook handler.

**One event, one run per handler.** A run is made once per handler and event
id: a retried delivery, or a second replica noticing the same event, makes no
second run. A script with a handler for the source in two environments runs
once in each (#3255), each run naming its environment and the version it ran;
`run.event["id"]` and the run's `event_id` are the event's own id in both. A run that fails is recorded with its cause like any run, the owner is
mailed as for a failed scheduled run, and the platform does not run it again on
its own; the next event still runs.

**An event that starts no run is said on the handler.** A handler that was good
when it was set can stop being so: a later version adds a required parameter,
its environment has no release that holds the script, the script is turned off.
An event that arrives then is still stored in its source and starts no run, and
the handler keeps why (#3193). `handler_get` and `handler_list` answer it as
`events_not_run`, and the handler's row on the script's page shows it:

```json
"events_not_run": {
  "count": 3,
  "event_id": "0d9e4c1a7b52",
  "received_at": "2026-12-19T16:20:00Z",
  "reason": "the script needs a value for `region`, and an event gives it none; give `region` a default in the script"
}
```

`count` is the events since the last run the handler started, and the other
fields are the latest one's. It is one record on the handler's own row
(`script_webhook_handlers`, migration 000326), so a flood of events adds no
rows, and the next run the handler starts clears it. The reason is one of the
platform's own sentences: it never repeats the event, a secret or a database
error, which are in the server log. The sender's answer is the same either way.

**A burst is bounded.** Each webhook handler holds at most
`scripts.events.max_queued` pending event runs (default 100), counted for its
script and its source. An event past it is recorded as a run with status
`skipped_backlog`, the reason saying the queue was full and that the event is in
its source, and never executed; a webhook handler's row on the script's page
counts the skips of the last seven days
(`GET /api/v1/portal/scripts/{id}/events`). A
script set to run one at a time (`exclusive` `refuse` or `queue`) runs its
event runs one at a time, in the order they arrived: an event run is never
refused for an open run, it waits.

**A source with no automation costs a delivery nothing.** Which scripts run for
each source is kept in memory on every replica (#2480): read whole from the
enabled webhook handlers, at most every 5 seconds, and again at once when any
replica adds, changes or deletes a webhook handler (a trigger on
`script_webhook_handlers` notifies `script_event_sources`, migration 000247). A
delivery to a source no script runs for makes no database query, so a sender's burst does not hold the shared pool; a source with
automations still enqueues its runs in the delivery's request, as before. A
script bound in the few milliseconds before the notification arrives can miss
an event delivered in that window.

```yaml
scripts:
  events:
    max_queued: 100   # pending event runs one webhook handler may hold
```

## Running one for each version of a file

A data event [handler](handlers.md) runs a script once for each new version of a
managed resource or a portal asset (#2439), however the version was saved: an
upload, an edit in the portal, an agent, another script.

```json
{"command": "handler_set", "name": "store-locations", "kind": "data",
 "file": "mcp:resource:<id>", "approvers": ["dana@example.com", "operations"]}
```

`file` is the resource's or the asset's reference; a resource's `mcp://` address
works too. The file's owner adds one to a script they own, and an administrator
to any script for any file. Somebody else's file is refused in the words of one
that is not there. `approvers`, email addresses and personas, is who a version is
put to when the script [asks for one to be approved](#reading-only-an-approved-version);
with none it is the administrators.

The run has `trigger` `data` and reads what it was started for as `run.data`,
which is `None` on every other run:

| Key | What it holds |
|-----|---------------|
| `reference`, `kind`, `name` | The file: its reference, `resource` or `asset`, and what it is called |
| `version` | The version that started the run |
| `approvers` | The handler's approvers, `[]` for the administrators |
| `handler` | The handler's id |

A run started for a version is not held to it: until it asks for an approval,
`platform.read_resource(ref)` reads the newest one, and
`platform.read_resource(ref, version = run.data["version"])` reads that one.

**One version, one run.** The worker looks for new versions every 3 seconds, and
several saved in between start a run each, in order. The versions the file has
when the handler is added start nothing. A run binds each parameter's default,
so `handler_set` refuses a script with a required parameter and none.

**A script does not start itself.** A version saved by a run the handler led to
does not start that handler again: a run it started, the run that goes on after
an approval, or a run another handler started from what those saved. Another
handler on the same file still runs. A version saved while a handler is off
starts nothing when it is turned on.

**A version that starts no run is said on the handler.** `handler_get`,
`handler_list` and the script's page answer `versions_not_run` with `count` and
the latest one's `version`, `at` and `reason`: the script needs a value a new
version gives none for, 100 of the script's data event runs were already waiting to start,
or the version was no longer kept when its run could start. The next run the
handler starts clears it.

Deleting the file leaves the handler, which reads "A deleted file" and starts
nothing.

## Running one for what happens in a project

A project [handler](handlers.md) runs a script for what people, agents and other
automations change in a [project](../server/projects.md) (#3740):

```json
{"command": "handler_set", "name": "tell-about-blocked-work", "kind": "project",
 "project": "<project id>", "sub_projects": true, "events": ["state"],
 "only_when": [{"what": "State", "is": "Blocked"}]}
```

A Lead adds one for a project they lead, on a script they own. An administrator
adds one to any script, for any project or for `all` of them.

| Event | Happens when |
|-------|--------------|
| `created` | An epic or a work item is created |
| `state` | An epic or a work item gets another state |
| `assigned` | An epic or a work item is given to somebody |
| `due` | The date of an epic or a work item changes |
| `moved` | A work item goes to another epic |
| `archived` | An epic or a work item is archived or put back. For an epic this is a `state` too, and a handler that runs for both is told of it once |
| `late` | The due date of an open epic or work item has passed |
| `attribute` | An attribute of the project, an epic or a work item gets another value; the priority is one |
| `entry` | An entry of a logbook is added, changed or removed |
| `budget` | A budget or a goal reaches one of the percentages at which people are told |
| `comment` | A comment is added to an epic, a work item or a page of the project |
| `member` | Somebody joins or leaves the team |
| `linked` | Something is linked to the project |

The run has `trigger` `project` and reads what it was started for as
`run.project_event`, which is `None` on every other run:

```python
def main():
    """Lists the work that became blocked."""
    event = run.project_event or {"changes": []}
    platform.result([c["item"]["reference"] for c in event["changes"]])
```

`run.project_event` holds `handler`, the handler's id, and `changes`. Each change
has:

| Key | What it holds |
|-----|---------------|
| `event`, `action`, `at` | One of the events above, what was done (`created`, `changed`, `moved`, `archived`, `restored`, `added`, `removed` or `reached`), and when |
| `by` | `email` and `name` of who did it, both empty for `late` and `budget`, and `assistant`: whether an agent did it for them |
| `project` | `id` and `name` |
| `item` | The epic or work item as it is when the run starts: `kind`, `id`, `reference`, `title`, `state`, `assignee`, `due`, `epic` and `url`, without those it has no value for; for a comment also a page; `None` for what is about the project itself |
| `before`, `after` | The value it had and has, `None` where there is none |
| `attribute`, `entry`, `budget`, `comment`, `member`, `linked` | What the event was about, on the events that have one. An entry's `before` and `after` are its `values`, `day`, `person` and `note` |
| `left_out` | What is not there because the script's author may not read it: `attribute`, `values` or `budget`. `comment` is the rest of a text over 20,000 characters. `[]` when nothing is missing |

**The run has its author's access and no more.** The event is read as whoever
saved the version that runs. An item, an entry or a project they do not open
starts nothing for them, and an attribute they may not read is named in
`left_out` without its key or its values.

**What people wrote is data.** A title, a note or a comment reaches the script in
`run.project_event` as text somebody else chose. It is no part of the code, and
the platform writes none of it to the run's log, to the server's log or to the
audit log. A script that puts one into a query binds it as a parameter.

**One call, one run.** Everything one call changed is one run with a change for
each, so 50 entries added together start one. What happened is written in the
transaction that changed it: a change that is refused or rolled back starts
nothing, and a platform that stops before the run starts it when it is back. The
worker looks every 2 seconds and waits until nothing more of the call has come for
2 seconds. The change itself waits for none of it. One call that changes more than
1,000 things starts a run for each 1,000.

**A script does not start itself.** What a script's run changed starts none of that
script's own handlers. Two scripts may start each other: after five steps the
chain stops.

**A project starts at most 300 runs in an hour.** What happens beyond that starts
none.

**What starts no run is said** on the project's **Details**, on the handler in
the automation, and by `handler_get` under `events_not_run` with `count`, `at`
and `reason`: the chain stopped, the hour was full, the script cannot run, or
its author no longer opens the project. A chain that stopped and a full hour are
shown for a day.

**Whether the handler may be there is asked again before each run.** When whoever
set it no longer leads this project, or is no longer an administrator, it is
turned off and says so under `stopped`. A Lead who may have it turns it on again
with `handler_enable`, and it is theirs from then on.

A budget or a goal is looked at about ten seconds after the last entry
([Budgets](../server/projects.md#budgets)), and work that became late once a
minute. While a replica still runs a release before v1.201.1, what is changed
through it starts nothing: add the first handler when every replica runs this
one.

A test sets the event with `testing.set_run(project_event = {...})`.

## Reading only an approved version

`platform.require_approved(ref)` has a script wait until a person approves the
version of the file it is about to read (#2439):

```python
def main():
    """Reports the rate a settings file sets, once somebody has approved it."""
    ref = "mcp:resource:<id>"
    version = platform.require_approved(ref, approvers = ["dana@example.com"])
    settings = json.decode(platform.read_resource(ref).text)
    platform.result({"rate": settings["rate"], "version": version})
```

With the version approved, it answers the version's number and the run goes on.
Without, the run ends [`waiting`](#a-run-that-waits-for-approval), having written
nothing, and a request is filed for that version. The request is on the
**Approvals** page and in `manage_approval` (`kind` `file`). Every run that asks
the same people about the version waits on that one request, whichever script it
is of, so its approvers are told once.

```mermaid
flowchart TD
    A["the script asks about a file"] --> B{"is the version approved?"}
    B -->|yes| C["the run reads that version"]
    B -->|declined| D["the run fails, naming who declined it"]
    B -->|nobody has decided| E["the run waits; one request is filed"]
    E -->|approved| F["another run starts in its place and reads that version"]
    E -->|declined, or 7 days pass| G["the run ends declined or expired"]
```

**Which version.** A run started for a version asks about that one, and any other
run about the newest. From then on the run reads that version and none newer,
whatever is uploaded meanwhile and however it reads: `platform.read_resource`,
`manage_resource`, `manage_asset`, a file a call sends by reference
(`body_ref`, `content_ref`), and a download link it hands out. `version` names an
older one; a newer one is refused.

**What an approval covers** is one version. The next one is asked about again. A
version somebody declined is not asked about again: the run that asks fails,
naming who declined it.

**Who approves.** `approvers` on the call; with none, those of the data event
handler that started the run; with none there, the administrators, who may
always decide. The script's owner is not an approver of their own script,
named or not, unless they are an administrator. Being asked gives nobody access:
an approver who cannot open the file sees its name, version, size and who saved
it, and never its contents, and a script asks only about a file its own run may
read.

**Ask before the first write.** An approval runs the script again from its start.
A script that asks after it has written anything (a call that writes, an output,
a message, saved state) would write it twice, so the call fails, whether or not
the version is approved, telling the author to ask first.

**What is kept.** A version a run waits on, or was approved to read, is not pruned
from the file's history until that run ends.

**Tables** have no version to approve, and asking about one fails. Ask about the
file the table was made from, and read that file: a query of the table reads the
rows it holds when it runs.

A draft does not wait: it goes on with the version there is and its log says that
a saved run would stop, and for whom. A test sets `run.data` with
`testing.set_run(data = {...})` and answers the question with
`testing.answer("approval.require", {}, {"version": 3})`; a replayed draft
answers it itself.

## Where runs execute

Every replica runs the queue worker by default, so the single-binary deployment
executes what it enqueues and needs no configuration at all. One switch changes
that:

```yaml
scripts:
  worker:
    # Claim and execute queued runs on this replica. Defaults to true.
    enabled: false
```

A replica with the worker off still serves MCP and portal traffic, still
registers `run_script`, still validates and enqueues a run, and still waits for
the result. It simply never claims: the run is executed by a separate deployment
of the same binary with the worker on, reading the same queue, and the waiting
call picks the result up on its next poll of the run row.

The same switch decides where schedules are materialized. A worker-off replica
serves the handler commands and routes — setting a cadence is a write to a
table — but never turns a due schedule into a run, because a replica that
will not claim gains nothing by producing rows for one that will. A deployment
whose workers are all off therefore stores schedules that nothing fires, which
is the same shape as a deployment whose workers are all off storing runs that
nothing executes.

Splitting them is worth doing when script execution starts to matter. The
interpreter has no hard memory cap (see the [security model](security.md)), so
a pathological script pushes on the memory of whatever pod runs it;
keeping that pod out of the serving path means the worst case is a restarted
worker rather than a degraded agent session. It also lets the two scale on their
own axes — serving on connections, execution on queue depth.

The two deployments are the same image and the same configuration bar that one
key; the [deployment guide](../server/deployment.md#split-deployment-portal-and-script-workers)
has the manifests.

A worker shutting down stops claiming the moment SIGTERM arrives, and the runs
it is executing keep going, their tool calls answered, for as long as the HTTP
server's drain lasts (`server.shutdown.grace_period`, 25s by default), so a run
claimed seconds before a rolling update finishes with its result recorded
(#2058). What is still executing after that gets a few more seconds and is then
released back onto the queue rather than failed: a shutdown decides nothing
about a run. A released run is claimable immediately, so a rolling
deploy costs a run at most the time it had already spent, not a wait for its
lease to expire.

### How many runs a replica executes at once

A run spends most of its life waiting on a query engine or an upstream API, so
what limits a replica is its free memory and CPU rather than a count. By
default the worker is **adaptive** (#1843): before each claim it reads the
process's memory against the container's memory limit (or `GOMEMLIMIT`) and
its CPU time over the last second against the container's CPU quota, and it
claims another run only while both are under their thresholds. When either is
over, it stops claiming. Nothing is refused and nothing fails: the runs stay
queued, and this replica or another one claims them when there is headroom.
The worker checks again when a run finishes and at every poll.

Two bounds keep that honest. It always admits at least `min_concurrency` runs,
whatever the load, so a replica never stops making progress, and never more
than `max_concurrency`, whatever headroom it reports. A measurement the
platform cannot take never refuses: with no container memory limit and no
`GOMEMLIMIT`, memory is not measured, and on Windows CPU is not measured, so
the ceiling is the only bound there.

Admission only decides new claims. A run admitted when memory was low can grow
afterwards, and the interpreter cannot attribute heap to one run. The gap
between `max_memory_percent` and `shed_memory_percent` is the headroom for
that. Past `shed_memory_percent`, the worker stops the most recently started
run (it has the least work to lose) and puts it back on the queue with "the
worker was under memory pressure". That is a platform fault, not a script
failure, so it spends the platform's retry budget, never the script's.

The last run is different (#1861). With one run executing and memory still past
`shed_memory_percent`, requeueing it would rebuild the same heap wherever it ran
next, and leaving it would let the kernel kill the container with every session
on it. The worker stops it and fails it with cause `memory` instead; it is not
retried. This applies under a fixed `concurrency` as well as adaptive
admission, and never where memory cannot be measured.

```yaml
scripts:
  worker:
    concurrency: adaptive     # the default; a whole number fixes it, and 1 is one run at a time
    max_concurrency: 16       # adaptive: never more than this
    min_concurrency: 1        # adaptive: always at least this many, whatever the load
    max_memory_percent: 70    # of the container memory limit; no new claims above it
    max_cpu_percent: 75       # of the container CPU quota; no new claims above it
    shed_memory_percent: 90   # stop and requeue the newest run above it
    run_timeout: 15m          # wall-clock cap for one platform run
    max_steps: 20000000       # interpreter steps for one platform run
    max_query_rows: 20000     # rows one platform.query may return
    max_run_memory: 50%       # what one run may hold: a share of the memory limit, a size, or unlimited
    max_reclaims: 2           # take-overs from a dead worker before the run is failed
```

Every value is optional; zero or a negative number takes the default, and a
`concurrency` that is neither `adaptive` nor a whole number fails at startup.
A fixed number claims exactly that many at once and ignores the load; `1` is
the one-run-at-a-time worker of earlier releases, for an operator who wants
that memory guarantee.

`run_timeout`, `max_steps` and `max_query_rows` are a platform run's ceilings,
and `manage_script help` reports the values in force under `limits`. Drafts
keep their own tighter limits. A tool a run calls keeps its own ceiling as
well: a `trino_export` or `api_export` inside a run is bounded by that tool's
timeout, so a larger result than `max_query_rows` allows goes through
`trino_export`. The claim lease is derived from the timeout (`run_timeout` plus
five minutes), so a longer run is never claimed a second time while it is still
executing.

### How much memory one run may hold

A run is measured, not trusted (#1861). At every host call (`platform.query`,
`platform.call`, `platform.export` and the rest) the platform checks what the
run holds against its budget, and adds the result the call is about to hand
back. Sizing the Starlark values the script can still reach, from its frames and
its globals, is a walk of everything it holds, so it is done at most once a
second, and between walks the estimate is the last walk plus the results
handed since. What the script builds itself between calls is not in that
estimate, so the platform also reads how much the process has allocated since
the last walk: a script cannot have come to hold more than was allocated, so
while the last walk plus that growth fits the budget the run is inside it, and
once it does not the platform walks at that call, however fast the run grew
(#1867). A run holding more than `scripts.worker.max_run_memory` fails there,
not retried, with cause `memory` and an error naming the budget, what it held,
and the tool results it had been handed:

```text
in platform.call: the run exceeded its 256 MiB memory budget, holding about 301 MiB
of values after 7 api_invoke_endpoint results. ...
```

`max_run_memory` is a size (`300MiB`, `1GiB`, `500MB`), a share of the
container's memory limit (`40%`), or `unlimited`. Left unset it is half the
limit the replica runs under (the smaller of the cgroup limit and `GOMEMLIMIT`);
a replica with neither sets no budget.

That default is only safe with a soft memory limit in force. Without one the Go
collector lets the heap grow to about twice what is live before it collects, so
a run holding half the container's limit could take the process past all of it
and the kernel would kill the replica with every run on it (#1871). When
`GOMEMLIMIT` is not set and a container memory limit is found, the platform
therefore sets the runtime's soft limit to 90% of the container's limit at
startup and logs it (`GOMEMLIMIT is not set; set the runtime soft memory limit
to 90% of the container memory limit`, with `soft_limit_bytes`). A `GOMEMLIMIT`
the deployment sets is left alone, and the default budget becomes half of the
soft limit. A draft on the same replica meets the
same budget. Every run is measured whether or not there is a budget, and the
peak is recorded as `metrics.peak_memory_bytes` on the run and as
`peak_memory_bytes` on a `run_draft` answer, so an author sees how close a
draft came before a scheduled run does. The peak is only ever a measurement --
a walk, the pages an appended output holds, or what the script ended holding --
never the running estimate between walks, which can only overstate.

A run is measured once more when it ends: what its globals hold after its last
host call. A run that ends over its budget fails with cause `memory`, in the
same words, naming `the code after its last host call` as where it was
measured, rather than succeeding with a peak above the budget. Its appended
outputs are not written and its state is not saved, as for any failed run;
what it exported at an earlier call stays written.

The measure is an estimate of the interpreter's heap, calibrated against the
Go runtime: it matches the live heap of values a script builds, and a page of
rows decoded from a tool result measured about 1.65 times its live heap, which
errs toward stopping a run early.

A run is also measured between host calls (#2745): every 10,000 interpreter
steps the platform makes the same check, walking what the run holds when the
process has allocated enough since the last walk to put it over its budget. A
loop that builds a list and calls nothing fails with cause `memory`, naming
`the code between host calls` as where it was measured. A value a
comprehension is still building is not reachable by a walk until it is
assigned, so it is measured at the next host call or when the run ends.

An operation that can build a large value in one step asks first. Before it
allocates, each of these sizes the value it is about to build and is refused
when what the run holds plus that value would be over its budget: a repeat
(`"x" * n`, `[0] * n`), a concatenation (`a + b`, `a += b`, `x[k] += b`, and
the same with `*`), `list.extend`, `str.replace`, `str.join`, `str.split`,
`str.rsplit` and `str.splitlines`, the builtins that turn an iterable into a
value (`list`, `tuple`, `sorted`, `reversed`, `set`, `enumerate`, `zip`, so
`list(range(n))` is sized before it is built), and `re.sub`, `re.split`,
`re.findall` and `re.finditer`, whose matches are found only up to what the
budget can hold. The refusal names the operation:

```text
a repeat (*): building a value of about 8 MiB would take the run past its 128 MiB
memory budget (it holds about 124 MiB); build it in pieces and export each one, ...
```

A value under 64 KiB is not sized when it is built; many of them add up at
the step checks. The steps a run is held to count the code as written: routing
an operator through its check adds no step.

What the budget exists to catch is holding a whole dataset at once. A page of
JSON rows costs several times its wire size once decoded: measured, a 9 MB page
allocates about 14 times its size while it is decoded and holds about 4.5 times
it afterwards. Page the work and write each page as it arrives with
[`platform.export(..., append=True)`](#paging-into-one-output), keeping only
what the next page needs.

### A worker that dies

A worker killed mid-run (an out-of-memory kill, a lost node) leaves its run
marked `running` under a lease nobody renews. When the lease expires the next
claim takes the run over and executes it again from the top; the outputs the
dead attempt already recorded are not written twice. A run that killed its
worker usually kills the next one the same way, so take-overs are capped
(#1860): once a run has been taken over `scripts.worker.max_reclaims` times
(default 2) and its lease expires again, no claim takes it, and any worker's
loop fails it with cause `worker_lost` and an error naming the last holder:

```text
the worker executing this run stopped without reporting a result 3 times (last held by
worker-7f3a91c2d4e5b608 until 2026-09-23T10:14:00Z); it is not run again, ...
```

Failing to write a finished run's result is not a dead worker (#3177). A worker
whose result write meets a database that is restarting, out of connections or
dropping them writes it again, waiting 0.1s and up to 2s between tries and
keeping the run's heartbeat and lease, until it is written or the lease runs out.
The run ends once, at the attempt that did the work, with its outputs recorded
once. A worker that has lost the run to another never writes, and a replica that
is stopping stops trying in time to release the run for another.

Until then the run never reads as plainly running. `get_run`, `runs`, the
portal's run detail and `manage_script get` report its `liveness`
(`executing`, `unresponsive` when its worker has not reported for 30 seconds,
`lease_expired`), the holder (`locked_by`), `locked_until`, `heartbeat_at`,
`attempt`, `reclaims`, and `attempts`: how each ended attempt ended
(`finished`, `retried`, `released` at shutdown, `shed`, `lease_expired`,
`unresponsive`). `manage_script get` and the script's page list the runs that
have not ended (`live_runs`, and **Runs** on its page), so a run whose
worker died is visible without knowing its id, and stopping it ends it at once.

Four series show whether capacity or load is what holds work back:
`script_runs_running` (runs executing on each replica),
`script_run_admission_refusals_total` by `reason` (`ceiling`, `memory`, `cpu`,
counted when the queue held work the replica declined),
`script_run_queue_wait_seconds` (how long a run waited between becoming due and
being claimed), and `script_run_reclaims_total` by `outcome` (`reexecuted` when
another worker took a dead worker's run over, `failed` when its take-overs were
spent). A rising `failed` count is a run that kills its worker.

## What a run produces

`platform.export` writes an output to the destination it names, resolved
against the deployment's configuration at run time.

By default that destination is the **portal**, and output identity there is
stable: the pair of (script, output name) maps to **one** asset, and each run
writes a new version of it. A daily report therefore keeps its identity, its
shares, and its history instead of producing a new asset every morning, and a
year of runs leaves one asset with a year of versions.

### Who the output belongs to

The asset belongs to the person who owns the script. It sits in their Assets
page and in their `manage_asset action=list` beside the ones they saved
themselves, `search` finds it, `fetch` resolves its `mcp:asset:` reference, and
they open, rename, retag, share, register a table over and delete it with no
administrator. A second person reaches it only through a share, as with any
other asset of theirs.

The row itself records two identifiers, and both are the truth about it. Its
`owner_id` is the run's principal (`script:<name>`) — that is what keeps one
asset per (script, output) and what the stored object key is built from — and
its `owner_email` is the script owner's address at the moment the row was
inserted. A PERSON is judged on either, which is why the principal on the row is
not a fact anybody has to work around; a person's own saved asset carries their
address in the same column, so the same rule answers for both.

A RUN is judged on the address alone, because `script:<name>` names a script
only within its owner and two people who each keep a `daily-sales` present the
same principal: judged on it, a run of one person's script would own the outputs
of the other's (#1579). Nothing is lost by dropping it, since a run's own writes
record the address beside the principal.

What a run ENUMERATES is neither identifier. `manage_asset action=list`,
`search` over assets and the collection listing scope a run by the PRODUCER the
platform recorded for its writes (`content_producers`), which names the script
by id: unique, unaffected by a rename, and unaffected by a transfer. The owner
columns are none of those. A transfer rewrites the address on the assets and
collections the script created only when it is asked to (`outputs: move`,
above); asked to keep them, it leaves those rows with the previous owner's
address, and they stay that person's while the new owner's runs go on writing
new versions into them, since an output keeps its identity across a transfer.
Either way the inventory is unchanged: what the script produced is recorded by
the producer relation, not by the owner columns.

A table registered over an output, or over a managed resource the script
refreshes with `manage_resource replace_content`, follows the file unless it
was registered with `follow=false`: the version the run writes moves the table
onto it before the write returns, so a query against the table reads the new
contents from then on with no second call. What the write did to each table is
reported on the export record (`table_changes`) and on the tool result, and
printed into the run log as `table_changes: <output>: <sentence>`, so a run
that left a pinned table behind says so in its history. Each version of an
output is stored as `content.<ext>` in a directory of its own run,
`scripts/<script>/<asset>/<run>/`, so a table pinned with `follow=false` keeps
returning the version it was registered over after later runs, and an output
with any number of versions can be registered (#1851). See
[Registered Tables](../server/registered-tables.md#following-the-file).

### Finding an output again

`platform.export` takes two optional arguments that identify an output beyond
its name:

```{ .python .fragment }
platform.export("sales", rows, format="csv",
    tags=["report:sales", "tenant:" + run.params["tenant"]],
    metadata={"region": "west", "period": run.params["period"]})
```

The tags are added to the asset's own (`script` and the script's name). The
metadata is a small JSON object stored on the version the run writes, beside
what the platform records itself: `run_id`, `script`, `script_version` and
`requested_by`. The asset carries the metadata of its latest version that set
any.

Three ways to find outputs again:

- `GET /api/v1/portal/assets?tag=report:sales&tag=tenant:x&metadata.region=west`
  lists the caller's assets carrying every named tag and every named metadata
  value.
- `GET /api/v1/portal/scripts/runs/outputs` lists the outputs of the runs the
  caller requested, across scripts, newest first, whoever owns the scripts: a
  key granted a script (see [Letting others run it](#letting-others-run-it))
  reads back what its runs wrote. It takes `script_id`, repeated `tag` and
  `metadata.<key>=<value>`, and each output carries the run's parameters and a
  signed download link.
- `GET /api/v1/portal/assets/{id}/content-url?ttl=300` mints an expiring,
  signed URL for one version (the current one, or `version=N`) for a caller who
  can view the asset. Anybody holding it downloads that exact version without a
  session until it expires (at most 24 hours), and gets 403 afterwards. The
  links are signed with a key derived from `auth.browser_session.signing_key`;
  a deployment without one serves neither route.

### Tables and documents

`rows` carries the output's content in one of three shapes, and the declared
format decides which are valid:

- **A list of dicts**, serialized in the declared format. `csv`, `json`,
  `jsonl` and `parquet` accept only this shape, so a data feed another system
  parses stays well-formed by construction.
- **A string body, written verbatim**, so a script can compose a document: an
  HTML or JSX dashboard, a prose report, a hand-assembled markdown page, a
  Vega-Lite spec (`vegalite`) or a Graphviz graph (`dot`). `html`, `jsx`,
  `vegalite` and `dot` accept only this shape — they have no tabular
  serialization — and `markdown` and `text` accept either. A `vegalite` spec
  must describe a view and load data only from inline values or a declared
  reference, and a `dot` source must parse; the run fails naming the output
  otherwise, before anything is written. The body lands byte for byte, under the
  content type the portal already stores and renders for that kind of saved
  asset, so a script-published dashboard is patchable and shareable like any
  other document asset.
- **A dict of sheets**, for `xlsx`, which accepts only this shape: an Excel
  workbook described as data. See [Excel workbooks](#excel-workbooks).

```python
def main():
    """Writes the revenue dashboard as an HTML document."""
    platform.export(
        name = "revenue-dashboard",
        rows = "<html><body><h1>Revenue</h1>...</body></html>",
        format = "html",
    )
```

A document keeps everything a table gets: the same name-to-asset identity and
versioning, the same destinations, the same draft-run preview (the body is
measured, nothing is persisted), the same size ceiling, and the same provenance
capture. An empty body is refused rather than published, so a conditionally
assembled document that ends up blank fails the run loudly instead of silently
replacing the current version of a shared dashboard. Object keys carry the
extension the platform assigns the document's content type — `.md`, `.txt`,
`.html`, and `.html` for `jsx` too, the platform-wide key spelling for
`text/jsx` objects; `.vl.json` for `vegalite` and `.dot` for `dot`.

### Excel workbooks

`format="xlsx"` writes an Excel workbook with several sheets, typed cells, a
bold header row, column widths, frozen panes and an optional title row (#1849).
The body describes the workbook as data; it is not a styling API.

```{ .python .fragment }
platform.export("sales", {
    "sheets": [
        {"name": "Summary", "title": "Sales by region",
         "columns": ["region", "sales", "net"],
         "rows": rows,
         "column_types": {"net": "currency", "sales": "integer"},
         "freeze": "A3", "widths": {"region": 30}},
        {"name": "By day", "rows": daily},
    ],
}, format="xlsx")
```

- **Sheets.** `name` is required: 1 to 31 characters, none of `[]:*?/\`, not
  beginning or ending with an apostrophe, and unique ignoring case. A workbook
  holds at most 255 sheets and 2,000,000 cells.
- **Columns and rows.** A row is a dict, projected onto `columns` (a key the
  columns do not name is not written), or a list, positional against them.
  `columns` defaults to the rows' keys in the order the script wrote them. A
  `None` value is an empty cell.
- **Column types.** `column_types` maps a column to `string`, `integer`,
  `decimal`, `currency`, `date`, `datetime` or `percent`. A column with no
  declared type is written as its values are: text as text, a number as a
  number, a bool as a bool, a list or dict as its JSON text.

  | Type | Accepts | Shown as |
  |------|---------|----------|
  | `string` | any value, written as its text | as written |
  | `integer` | an integer, a whole float, or its text | `#,##0` |
  | `decimal` | a number or its exact decimal text | as written |
  | `currency` | the exact decimal text (`"1234.50"`) or integer cents (`123450`) | `#,##0.00` |
  | `percent` | the fraction, as a number or decimal text (`0.125`) | `0.00%` |
  | `date` | `"YYYY-MM-DD"` | `yyyy-mm-dd` |
  | `datetime` | `"YYYY-MM-DDTHH:MM:SS"` (a space for the `T`, a fraction and a zone accepted) | `yyyy-mm-dd hh:mm:ss` |

- **Currency is exact.** The decimal text the script computed is written into
  the cell's value as it is, so the file holds `1234.50`, not the float nearest
  to it; integer cents are turned into that text in integer arithmetic. A
  float is refused for a currency column, because it is already not the amount
  the script meant. A number with more than 15 significant digits is refused
  in a number column, because Excel keeps 15 and would change it on opening;
  declare the column `string` to keep every digit.
- **Dates.** A date is the day the script wrote; a datetime's zone is read and
  dropped, since a cell has none, so the cell shows the clock time written.
  Dates before 1900-03-01 are refused: Excel's 1900 date system counts a
  February 29 that never was, and an earlier serial does not name the same day
  in every reader.
- **Presentation.** The header row is bold. `title` adds a larger bold row
  above it, across the columns. `freeze` names the first cell that scrolls
  (`"A2"` keeps the header row in view, `"B3"` also the first column and a
  title row). `widths` maps a column to a width in Excel's character units,
  above 0 and at most 255.
- **Limits.** A control character other than tab, line feed and carriage
  return in any text (a value, a column name, a title, a sheet name), text
  longer than the 32,767 characters a cell holds, or a workbook over the
  output ceiling fails the export, naming the sheet, row and column, rather
  than writing a file Excel would repair or refuse. An unknown key in the body
  or a sheet is refused, so a misspelled `column_type` is not ignored.

The export record carries `sheets`, each sheet's `name` and data `rows`, and
`row_count` is the data rows across every sheet; a draft reports the same with
the `bytes` a platform run would write. The file is stored as
`application/vnd.openxmlformats-officedocument.spreadsheetml.sheet` with an
`.xlsx` key, and the portal offers it for download. An `xlsx` output cannot be
registered as a table (`register=` takes `jsonl`, `parquet` or `csv`). A logo
in the header through an `mcp://` reference is not supported.

### Refreshing a dashboard's data region

A semi-dynamic dashboard is a presentation that stays put while its data tracks
a schedule: one portal asset at one URL, authored once as an HTML, JSX, or
markdown document with real visualizations, whose numbers a script refreshes on
a cadence.

A script produces a document in one of two shapes, and the choice is made
before the first line of it is written. Compose the whole document in the
script when each run is its own kept document (a dated archive series), when
the structure varies with the data (a section that appears only if a threshold
trips), or when nobody will hand-edit the presentation; the cost is that every
fire overwrites the current version wholesale, so a layout edit made in the
portal is destroyed by the next scheduled run, and changing a chart color or a
heading means editing the script. Publish the document once and refresh only
its data region when there is one stable-named asset at one URL whose layout a
person may edit and whose numbers alone move per run; the cost is that the
structure is fixed by the document's author, so a report whose sections have to
appear and disappear with the data leaves a data region the markup cannot
render.

The second shape is the semi-dynamic dashboard: the template stays in the
asset, where a layout change is an ordinary document edit that survives the
schedule, and the data stays in the script. `platform.publish_data` is that
split:

```python
def main():
    """Refreshes the data region of the revenue dashboard."""
    data = {"regions": platform.query(connection = "warehouse", sql = "SELECT ...")["rows"]}
    platform.publish_data("revenue-dashboard", data)
```

- `name` resolves through the same output identity `platform.export` uses: one
  (script, output name) pair is one asset. The asset must already exist and be
  an `html`, `jsx`, or `markdown` document — this call refreshes a region of a
  presentation and can never create one. Publish the dashboard once with
  `platform.export(name, body, format="html")` (or `"jsx"`, or `"markdown"`),
  then let the schedule refresh only the numbers.
- The document marks its **data region**: exactly one element with `id="data"`,
  conventionally `<script type="application/json" id="data">...</script>`, whose
  text content is the JSON the dashboard's own code reads and renders. The
  platform serializes `data` (a dict or a list) as JSON and structurally
  replaces that element's interior — through the same anchored-editing engine
  `manage_asset` patch uses — leaving every other byte of the document exactly
  as its author wrote it. In a JSX document the payload is spliced as a
  template-literal expression child, so the module still compiles and the
  element's rendered text is still the JSON. A markdown document carries the
  island as a raw-HTML block, which is legal markdown; an `id="data"` occurrence
  quoted inside a fenced code block is example text, and a refresh that would
  land there is refused rather than spliced into the fence.
- The write is an ordinary new version of the asset, with the same provenance an
  export gets, so each version is a faithful as-of snapshot: a public share
  works with no auth or view-time fetch, and an old version still shows exactly
  the data it showed.
- A document without the marked region — or with more than one — fails the run
  with a message naming what is missing, rather than writing anywhere else. A
  document of the wrong kind (a CSV, a plain-text page) is refused the same way.
- The zero-rows case is yours, as with any export: publish the empty structure
  or `fail("why")`.
- In a draft run nothing is written; the call reports the payload size it would
  splice. Whether the target asset carries the region is checked by the run
  that writes, because the asset's content changes independently of the script.

The dashboard reads its own island at view time:

```html
<script type="application/json" id="data">{"regions": []}</script>
<script>
  const data = JSON.parse(document.getElementById("data").textContent);
  // render from data
</script>
```

### Delivering to an external system

Some output exists to be consumed elsewhere — the weekly CSV another system
picks up. A **bucket destination** the deployment declares in
`scripts.destinations` receives the same bytes instead:

```python
def main():
    """Refreshes the weekly sales asset and delivers the same file to a bucket."""
    rows = platform.query(connection = "warehouse", sql = "SELECT ...")["rows"]

    # The dashboard's asset, refreshed: a new version of one asset.
    platform.export(name = "weekly-sales", rows = rows, format = "csv")

    # The same result, delivered for another system to read.
    platform.export(
        name = "weekly-sales",
        rows = rows,
        format = "csv",
        destination = "acme-drop",
        key = "2026/08/sales.csv",
    )
```

The script names a destination and nothing else. The connection, the bucket,
and the prefix come from the deployment's `scripts.destinations` declaration,
so a script supplies no endpoint, no credential, and no bucket of its own — see
the security model's
[delivery section](security.md#delivery-leaving-the-platform).

- `destination` defaults to `portal`. A destination the configuration does not
  declare is refused inside the interpreter, before anything is issued.
- `key` is the object key beneath the destination's configured prefix. It defaults
  to the output name plus the format's extension (`weekly-sales.csv`), and a key
  that could climb out of the prefix is refused rather than cleaned up. The
  portal takes no key: it stores its own objects, and the output name is the
  identity there.
- `destination` and `key` must be passed **by name**; only `name`, `rows`, and
  `format` may be positional. A destination passed by position would be
  invisible to the static read that reports where a script writes, and a report
  that is quietly wrong is worse than one that is refused.
- Two outputs may not land on one object. Distinct names can produce one key —
  and one key can simply be named twice — and the second write would replace the
  first in a bucket the platform cannot read back, so it fails instead.
- One output name may be written **once per destination** in a run, which is
  what lets the example above send one result to both places. A second write to
  the *same* destination fails rather than silently keeping one of the two.
- A run reclaimed after a worker died does not deliver twice: each output is
  recorded as it lands, and a reclaimed run skips what it already wrote.

Each delivery is recorded on the run — destination, bucket, key, and bytes — and
audited under the script's own principal like every other capability call.

### Signing in with a password and a one-time code

A script that signs in to a vendor portal as a person, through a WebDriver
connection, types the password and the code from the account's authenticator
app. Neither is written in the script: the password is a stored secret, named
as `{{secret:<name>}}`, and the authenticator's seed is a stored secret of kind
`totp`, whose current code is named as `{{totp:<name>}}` (see the api gateway's
[one-time code section](../server/api-gateway.md#a-one-time-code-in-the-request)):

```python
def main():
    """Signs in to the supplier portal with its password and one-time code."""
    session = "4b1c"

    def type_into(element, text):
        """Types text into one field of the portal's sign-in form."""
        platform.call("api_invoke_endpoint", {
            "connection": "selenium-grid",
            "method": "POST",
            "path": "/session/%s/element/%s/value" % (session, element),
            "body": {"text": text},
            "purpose": "Signing in to the supplier portal for the invoice download.",
        })

    type_into("password-field", "{{secret:portal_password}}")
    type_into("code-field", "{{totp:portal_mfa}}")
```

Both are filled as each request is sent, so the script's source, its run
recording and the audit rows hold only the placeholders. A provider refuses a
code it already accepted in the same period, so a second sign-in inside one
period waits for the next code rather than sending the same one twice.

### Keeping a file in the resource library current

The portal destination gives an output an identity only the script can name. When
the output is a data **file** other things read — a table registered over it, an
asset that references it, a second script — the destination is `resources`, the
platform's [managed-resource library](../portal/resources.md), and the file's
identity is its **path**:

```python
def main():
    """Writes the orders file to its path in the resource library."""
    rows = platform.query(connection = "warehouse", sql = "SELECT ...")["rows"]

    out = platform.export(
        name = "ACME orders",
        rows = rows,
        format = "csv",
        destination = "resources",
        key = "datasets/acme/orders.csv",
    )
    print(out["reference"], out["uri"], out["version"])
```

- `resources` is built in, like `portal`: the platform owns where its own library
  is, so it is never declared in `scripts.destinations` and needs no
  configuration.
- The `key` is **required** here and is the file's path: a folder chain and a
  filename, or a filename alone for the top level of the library (#3637). It is the identity across runs, so the same key next run records the
  next version of that same file rather than making a second one, and everything
  referencing the file follows without being re-pointed.
- The record the call returns carries `resource_id`, `reference`, `uri` and
  `version`, so a run can cite the file it just wrote. The first three are the
  same every run.
- The file lands in the library of the person the run acts for — the version's
  author — and `name` is its display name there. It is the same library the
  session that saved the version files in: a user library is keyed by the
  subject a session authenticates as, a version records the subject its saving
  session authenticated as, and a run of it files there (#2450), so a script
  saved from a configured API key's session files where that key's `search`
  and `manage_resource` find it, even once the same address has signed in
  through the browser. A version saved before that was recorded resolves the
  author's address to the subject they sign in as, which the platform records
  whenever they authenticate (#1677). A file a run filed under the address before the platform had
  seen the author's subject is folded into the subject-keyed library the next
  time either the author authenticates or a run of theirs executes, keeping its
  id and leaving its old address resolving, so a scheduled script keeps its
  rolling file. `scope` and `scope_id` file it in another library instead;
  see below.
- What the write did to the tables registered over the file is printed into the
  run log, one line per table, whether or not the script prints the result.
- A draft run previews it like every other output: the content is serialized to
  measure it and nothing is written, and the record names the library it would
  go in. A draft run with `allow_writes` writes it, under the drafting person's
  own authority: into their library, or the one `scope` names.

#### Filing it in a persona or the global library

`scope` and `scope_id` name the library the file goes in (#2080), read the way
`manage_resource` reads them:

```python
def main():
    """Writes the shared orders file every analyst reads."""
    rows = platform.query(connection = "warehouse", sql = "SELECT ...")["rows"]
    out = platform.export(
        "Daily orders",
        rows,
        format = "csv",
        destination = "resources",
        key = "reports/orders/daily.csv",
        scope = "persona",
        scope_id = "finance",
    )
    print(out["scope"], out["scope_id"], out["uri"])
```

| `scope` | `scope_id` | Library | Who may write it |
|---|---|---|---|
| absent, or `user` | absent | the person the run acts for | always |
| `user` | another person's address | that person's | a platform administrator |
| `persona` | the persona's name | the persona's | that persona's admin, or a platform administrator |
| `project` | the project's id | the project's Resources folder | the project's Leads and Members, or a platform administrator |
| `global` | absent | the platform's | a platform administrator |

- The check is `resource.CanWriteScope`, against the identity the run presents:
  the roles its author held at save, resolved to a persona the way the run's own
  session resolves them. It is the check `platform.call("manage_resource",
  {"action": "create", "scope": ...})` passes through from the same run, so a
  script reaches with `platform.export` exactly the libraries it already reaches
  with `manage_resource`, and never one its author cannot write.
- It is made when the script is saved: a save naming a library its author cannot
  write is refused, naming the library. It is made again when the file is
  written: a run whose author has since lost the role fails naming the library,
  and nothing is written.
- `scope` and `scope_id` are passed by name and written out as strings (directly
  or through a module constant), like `destination` and `key`, so where a script
  writes stays readable from its source. `validate` lists every library the
  exports write to under `resource_libraries`.
- `key` is the path inside the named library, so the same key and scope on the
  next run record the next version of the same file (same id and URI), with
  `append=True` and `register=` as without.
- The record carries `scope` and `scope_id`: where the file is. A file another
  library's file was moved from still answers at its old address, and an export
  to that address writes the next version of the moved file, wherever it now is;
  the record names the library it is in.
- With `append=True` the first call fixes the scope with the key; a later page
  naming another library is refused.
- `testing.outputs()` carries each export's `scope` and `scope_id`, so a test
  asserts on where the script writes.

### Paging into one output

`platform.export(..., append=True)` adds a page of rows to an output the run
builds across calls (#1861), so a paged API or a large query becomes one file,
and one registered table, without the script holding every page:

```python
def main():
    """Pages through the invoices API into one registered file."""
    cursor = None
    for _ in range(200):
        page = platform.call("api_invoke_endpoint", {
            "connection": "billing",
            "method": "GET",
            "path": "/v1/invoices",
            "query_params": {"limit": 5000, "cursor": cursor},
        })
        if page["status"] != 200:
            platform.progress("stopped at HTTP %d" % page["status"])
            break
        platform.export(
            name = "Invoices",
            rows = page["body"]["data"],
            format = "jsonl",
            destination = "resources",
            key = "billing/invoices.jsonl",
            register = {"connection": "scratch", "table_name": "invoices"},
            append = True,
        )
        cursor = page["body"].get("next_cursor")
        if not cursor:
            break
```

The run records the output where its first page was written, so a run's
outputs, a draft's and `testing.outputs()` list it in the order the script
made it.

Each page is serialized when it arrives and only the bytes are kept, so the
Starlark values of a page are the script's to drop before the next one. The
first call to a name and destination starts the output and fixes its key,
`register=`, `tags=` and `metadata=`; every later call passes `append=True` and
adds rows. It takes `csv` or `jsonl`: a CSV keeps its first page's header, and a
later page with a column the header lacks fails the call. Each call returns the
rows and bytes the output holds so far, with `appending: True`.

The output is written once, when the script finishes, as one version and one
recorded output, and its table is registered then. A run that fails part-way
writes none of it, because a partial file under a registered table is a
dataset that silently lost its tail. The output ceiling applies to the whole
file, and a draft measures it as it measures any output.

### From rows to a table a query can read

A script that loads API results into a warehouse table writes the rows to a
file, registers the file as a table, and runs `INSERT ... SELECT` from it with
`platform.execute`, binding the table by the record the export returned. One
call does the first two steps:

```{ .python .fragment }
out = platform.export(
    name="ACME tickets staging",
    rows=tickets,
    format="jsonl",
    destination="resources",
    key="staging/acme/tickets.jsonl",
    register={"connection": "warehouse", "table_name": "acme_tickets_stage"},
)
platform.execute(
    "INSERT INTO lake.support.tickets SELECT id, subject, body FROM :stage",
    connection="warehouse",
    params={"stage": out["table"]},
)
```

- `format="jsonl"` brings values back exactly. Every string survives the table
  as it was written, including line breaks (LF, CR and CRLF), backslashes,
  quotes, a leading `=`, `+`, `-` or `@`, tabs, emoji and private-use
  characters, and a null reads back as NULL rather than an empty string. The
  table types each column from its values: all integers `BIGINT`, any number
  with a fraction `DOUBLE`, all booleans `BOOLEAN`, anything else `VARCHAR`
  ([the rules](../server/registered-tables.md#json-lines)). A list or dict
  value is written as its JSON text, which `json_parse` reads back in SQL. A
  string that is not valid UTF-8 fails the export rather than being altered.
- `format="parquet"` writes a typed, compressed Parquet file, each column's
  type inferred from its values by the same rules, with a dict written as a
  `ROW` and a list as an `ARRAY`, so the registered table reads every value
  back as its type with no `CAST`. A key holding a dict in one row and a list
  or a number in another fails the export, naming the key.
- `format="csv"` also registers, with two losses: a value holding a line break
  is refused unless the registration repairs the file, and repair joins the
  value's lines with single spaces; a null reads back as an empty string. No
  other character is altered.
- `register` takes `connection` (required), `table_name` (defaults to a slug of
  the file's name; either way the persona prefix is added) and `follow`
  (defaults to true, so the next run's export moves the table onto its new
  version). It needs `jsonl`, `parquet` or `csv` and the `resources` or `portal`
  destination, and is refused before anything is written otherwise.
- Before anything is written, the export asks `manage_table check` whether the
  connection can take the table: granted, with a scratch catalog and schema,
  accepting writes, and a `table_name` that is valid and nobody else's (#2213).
  A connection that cannot fails the export with nothing written, naming the
  connections that can, in a platform run and a draft alike; it used to write
  the file first and fail the run after, and a rerun wrote it again. A test
  replays the check from the recording, so a refusal the draft met fails the
  test the same way; a recording made before the check holds none, and its
  test goes on as that run did. `validate`
  flags a literal `register` connection that cannot hold a table, so the
  mistake shows before a save.
- It is `manage_table register` over the file the export just wrote, made over
  the run's own session, so it is authorized and audited as that call is and
  `validate` reports `manage_table` and the connection it names. The record the
  export returns carries `table`, with the `query_table` to select from, its
  `columns`, and each column's declared type in `column_types`, a list of
  `{"name": ..., "type": ...}` entries -- the same shape `manage_table`, a
  search hit and a fetched document carry under that key. A registration that
  fails after the file was written (a race, the query engine down) fails the
  run, naming the output, because the next step would query a table that is not
  there; the result lists the written output beside the failure, so the caller
  knows the file exists.
- In a draft without `allow_writes` nothing is written, so `table` reports the
  registration it would make, with `preview` true and no `query_table`.

A later step reads the table back by binding that record in `params` (#1948).
It binds as the table's name, each part of `catalog.schema.table` quoted, so the
SQL is never built by concatenation, which a save refuses
(`sql-built-from-values`):

```python
COUNT_SQL = "SELECT count(*) AS n FROM :orders"

def main():
    """Registers the day's orders as a table and reports how many it holds."""
    out = platform.export(
        name = "orders",
        rows = [{"id": 1}, {"id": 2}],
        format = "jsonl",
        destination = "resources",
        key = "daily/orders.jsonl",
        register = {"connection": "scratch", "table_name": "orders"},
    )
    counted = platform.query(COUNT_SQL, connection = "scratch", params = {"orders": out["table"]})
    platform.result({"orders": counted["rows"][0]["n"]})
```

A dict binds only as such a record. One with no `query_table` (the preview a
draft reports) is refused, naming why.

### A report that shows a logo

A document names a managed resource or another asset by its reference, and the
viewing surfaces rewrite a reference into a working URL only when the asset
declares it ([Asset References](../server/asset-references.md)). The export
that writes the document declares it:

```python
LOGO = "mcp://global/brand/logo.svg"

def main():
    """Writes the weekly sales report with the brand logo."""
    html = "<html><body><img src='" + LOGO + "' alt='ACME'><h1>Weekly sales</h1>...</body></html>"
    platform.export(name = "weekly-sales", rows = html, format = "html", references = [LOGO])
```

- `references` takes each managed resource's `mcp://` URI and each asset's
  `mcp:asset:<id>` reference. It is `manage_asset update` on the asset the
  export wrote, made over the run's own session, so only something the
  script's author can read may be declared, and declaring it lets everyone the
  asset is shared with load it, including anyone holding a public link.
  `validate` reports `manage_asset` in `tools`.
- An empty list removes the asset's references, and leaving the argument out
  leaves whatever the asset already declares alone.
- It takes a string body in `html`, `jsx`, `markdown` or `text` written to
  `portal`, and is refused before anything is written otherwise. A refusal of
  the declaration itself (a URI naming nothing, or a file the author cannot
  read) fails the run naming the output; the version was already written.
- Every export of a portal document reports the references its body names that
  `references` did not list, as `undeclared_references` on the record and as an
  `undeclared_references:` line in the run log, whether or not `references` was
  passed. `validate` warns about each literal reference string in the source
  that no export declares. Both read the default `mcp` resource scheme only.
- In a draft without `allow_writes` nothing is written, so the record reports
  `references` as the declaration it would make, unchecked.

Each run records what it did — status, timings, interpreter steps, the queries
it issued, the outputs it wrote, and the log the script printed — and that
record is readable through the tool:

| Command | Answers |
|---|---|
| `manage_script command=runs name=daily-sales` | What has this script done lately? |
| `manage_script command=get_run run_id=…` | What did this run do, and what did it print? |
| `manage_script command=state name=daily-sales` | What will the next run read as `run.state`, and who wrote it? |
| `manage_script command=versions name=daily-sales` | Who wrote each version of this script, and with what authority? |

## State: what a run carries to the next

A script has one JSON object of state, kept by the platform. A run reads it as
`run.state` and writes it with `platform.save_state(obj)`; nothing in the
platform knows or cares what the keys mean. A watermark is
`state["synced_through"]`, a cursor is `state["cursor"]`, a set of ids already
handled is a list, a count of consecutive empty pulls is a number. It is bounded
at 64 KiB because state is a cursor or a summary, not a dataset: a script that
wants to keep a table keeps a resource.

```python
def main():
    """Exports the orders changed since the last run and moves the watermark."""
    since = run.state.get("synced_through", "1970-01-01T00:00:00Z")
    until = run.fire_time
    rows = platform.query(connection = "primary", sql = """
        SELECT order_id, region, amount, updated_at
          FROM sales.orders
         WHERE updated_at > from_iso8601_timestamp(:since)
           AND updated_at <= from_iso8601_timestamp(:until)
    """, params = {"since": since, "until": until})["rows"]
    if rows:
        platform.export(name = "orders-delta-" + until, rows = rows, format = "csv")
    platform.save_state({"synced_through": until, "last_delta_rows": len(rows)})
```

`manage_script get name=example-incremental-sync` returns this as a worked
example.

**What a run reads.** `run.state` is the state as it stood when the run was
*created*, a frozen dict, `{}` for a script that has never saved any. A run of a
script set to `exclusive="queue"` reads it when a worker starts the run, so a run
that waited sees what the run ahead of it saved (#2913). It is read once, with the
state's revision, and both are recorded on the run row beside `params`
(`state_revision`, `state_read`). `run_script` and `get_run` answer with the
revisions and each state's size (`state_read_bytes`, `state_written_bytes`);
`include_state="full"` returns the objects (#2918). The state read
is an input of the run exactly as the parameters are, so the determinism
contract reads:

> same script version + same parameters + same state read + same underlying
> data => same output

**When the write lands.** `save_state` replaces the whole object, and calling
it twice stages the last value: the run's write is one write. It is applied
when the run **succeeds**, in the same transaction that marks it succeeded,
with a compare-and-set on the revision the run read. A failed run leaves the
state where it was, so a watermark never moves past work that did not happen.
On success the run row records the state as written and the revision that
produced (`state_written`, `state_revision_written`), so `get_run` explains
the run from its own row.

**Progress that survives a failure: `platform.checkpoint`.** An incremental
pipeline that makes durable progress partway through -- rows merged into a
warehouse, files written -- loses its watermark for all of that work when one
late upstream page will not answer, or when the run reaches its time limit,
because `save_state` is applied only on success. `platform.checkpoint(obj)`
stages state the platform commits **however the run ends** (#2003):

- the last checkpoint is committed when the run fails or is halted at its
  deadline;
- on a successful run a `save_state` replaces it, and a successful run with no
  `save_state` commits its checkpoint;
- it is the same object, the same 64 KiB limit and the same compare-and-set as
  `save_state`. A failed run whose checkpoint loses the compare-and-set stays
  failed for its own reason, the refusal said beside it.

```python
def main():
    """Mirrors invoices past the watermark, checkpointing each page."""
    cursor = run.state.get("cursor")
    for _ in range(200):
        if platform.remaining_ms() < 60000:
            break
        page = platform.call("api_invoke_endpoint", {
            "connection": "billing",
            "method": "GET",
            "path": "/v1/invoices",
            "query_params": {"limit": 5000, "cursor": cursor},
        })
        if page["status"] != 200:
            fail("invoices answered HTTP %d" % page["status"])
        platform.export(
            name = "Invoices",
            rows = page["body"]["data"],
            format = "jsonl",
            destination = "resources",
            key = "billing/invoices.jsonl",
            append = True,
        )
        cursor = page["body"].get("next_cursor")
        platform.checkpoint({"cursor": cursor})
        if not cursor:
            break
    platform.save_state({"cursor": cursor})
```

`get_run` reports `state_checkpoint: true` when the state a run saved is its
checkpoint, the run page labels it **Checkpoint saved**, and a failing
automation's notice carries the checkpoint the failed run got through
(`checkpoint`).

**A failed run's `save_state` is discarded, and the tools say so** (#2002).
`run_draft` and the portal's dry run report a failed draft's `save_state` as
`state_discarded`, not `state`. In a test, `testing.outputs().state` is `None`
after `assert.fails(main)`, with the staged value under `state_discarded`, so
a test cannot assert a state no real run ever writes, and
`testing.outputs().checkpoint` is the last checkpoint. The save gate warns,
without refusing the save, where a function reaches `fail()` after
`platform.save_state` (`save-state-before-fail`).

**Budgeting a long run: `platform.remaining_ms()`.** A run is halted at its
`run_timeout`. A script has no clock, and adding up `duration_ms` from tool
answers leaves out exports, table registrations, the host's retry waits and
interpreter time. `platform.remaining_ms()` returns the milliseconds left
before the deadline (#2004). Each value is recorded with the run the way a tool
answer is, so a test replays exactly what the run read, and
`testing.set_run(remaining_ms=10)` takes a test down the out-of-time branch.

**Waiting on something slow: `platform.sleep(seconds)`.** A script that polls a
job, a report or a page an upstream is building waits between short calls
instead of holding one call open until the upstream answers (#2112). One call
waits at most 60 seconds, fractions allowed, and a wait that would pass the
run's deadline is refused before it starts, so a polling loop checks
`platform.remaining_ms()` first and is bounded by `range()`:

```python
def main():
    """Waits for the report to be built, then reads it."""
    for _ in range(30):
        report = platform.call("api_invoke_endpoint", {
            "connection": "reports",
            "method": "GET",
            "path": "/v1/reports/weekly",
        })
        if report["body"]["state"] == "ready":
            break
        if platform.remaining_ms() < 15000:
            fail("the report was not ready in time")
        platform.sleep(10)
```

A test and a replay do not wait: the call returns at once and is not recorded,
so a test of a polling script runs in no time. `help` reports the bound as
`sleep_max_seconds`.

**Two runs, one revision.** The schedule overlap policy already keeps two fires
of one schedule from running at once. Two schedules of one script firing
together, a `run_script` call during a scheduled run, or a reclaimed run whose
predecessor is still winding down, can both read revision N (a script set to run one at a time, above, never has two runs open). One of them writes N+1; the other fails at its write with a message
naming the run that wrote, and its outputs stand, since they were produced
from the state it read. The failure is what makes the interleaving visible
instead of silently losing one of the two writes. It holds across replicas
because it is a row predicate, not a lock.

**Resetting it.** A wrong watermark is otherwise stuck, and "clear it and let
the next run start over" is the recovery. The owner and an administrator read,
replace and clear the state with `manage_script command=state` and
`state_action` `get`, `set` (with `state`, the whole object) or `clear`, and
on the script's portal page under **State**. A reset moves the revision and is
recorded with who did it, and a run in flight that read the old revision fails
at its write, which is correct: the reset was after its premise. Neither
`set` nor `clear` is admitted from inside a run, whose one way to write state
is `save_state` under the compare-and-set.

**What a draft does with it.** A draft run reads the live state and previews
the write: `run_draft` and the portal's dry run report the state the source
would have saved (`state`) beside the outputs it would have written, and
persist neither. The dry-run account keeps it, so a reviewer reads what the
code would have carried forward.

**What a reader learns.** `validate` reports `reads_state` and `saves_state`
from the source, and the contract every reference resolves to carries a `state`
block: whether the script reads or saves state, the revision, and when it last
changed. A script that never calls `save_state` has run rows with no state
written and a contract that says it keeps none.

State belongs to the script, not to a version of it: it survives a version
save, a disable and an ownership transfer, and it is deleted with the script.

## Failures

A failed run carries its `cause` and whether it is `retryable`, meaning whether
running it again unchanged is expected to succeed (#1859). The owner's failure
email says the same thing in words.

A script needs no code to tell anyone that it failed (#3762): the platform alerts
its owner about a run that nobody waited for, and the people, personas and
channels chosen in Admin > Settings > Failed runs
([Scheduled run failures](../server/notifications.md#scheduled-run-failures)).

| Cause | What failed | Retryable |
|---|---|---|
| `script` | The script: an evaluation error, `fail()`, an argument a binding refused, a step or time limit | no |
| `upstream` | A service the script called: it timed out, dropped the connection, could not be reached, answered the script's last call with a 5xx or 429 just before the script failed, or failed the call for a reason its tool reports as temporary (a Trino failure outside the statement, #2032) | yes |
| `transient` | The script declared its own failure temporary with `fail(msg, retryable=True)` | yes |
| `memory` | The run held more than its budget, or more than its replica had with it the only run executing | no |
| `worker_lost` | Its workers kept stopping without a result until its take-overs were spent | no |
| `platform` | The run's session or its script could not be opened or read, past the attempt budget, or a call met the platform before it had finished starting, such as "stored secrets are not available here" (#2982) | yes |
| `state_conflict` | Another run of the script saved its state first; the outputs stand | yes |
| `refused` | Nothing: the platform did not run it, because the script was disabled, deprecated, superseded or made a library after the run was queued (#2876) | no |

A replica's run worker and scheduler start only once the platform has finished
wiring what a run's calls go through (#2982): a run queued before a restart is
claimed after the start logs `platform: runtime wiring finished`, then
`scripts: the run worker is claiming runs`, so its first call through an api
connection whose key is a stored secret finds the secret store attached.
Each graphql connection's schema is read after that line, so a slow endpoint
does not hold every run back; a run that calls a connection whose schema is
still being read waits for it (#2707).

The platform never re-executes a failed run on its own, whatever the cause: a
run that already queried or wrote must not be replayed on the chance that its
last call was a transient fault. A retryable failure is one the next scheduled
fire, or whoever runs it again, is expected to get past.

A `script` failure names where the failure was raised, not that it will repeat.
A script reads the outside world, so the same version on the same inputs can
fail once and succeed on its next run (#1935). Two rules keep a failure that
was outside the script from reading as the script's:

- **A failure straight after an upstream failure is the upstream's.** The api
  gateway hands a script a 5xx as data. A script that checks the status and
  calls `fail()`, or that fails reading a body that is not there, fails because
  of that answer. When the script's most recent tool call was answered with a
  5xx or a 429 (after the host's own retries), the run is recorded as
  `upstream`, and its log says so:

  ```text
  the script failed straight after api_invoke_endpoint answered 500 Internal Server Error; recorded as an upstream failure
  ```

  A call that got through after the failed one clears it: the rule is the call
  made last, so a script that handled a 500 earlier and later fails on its own
  mistake is recorded as `script`.
- **A script can say its failure is temporary.** `fail(msg, retryable=True)`
  records the run as `transient`, for a condition outside the script that the
  next run may not meet, such as a feed that has not published yet. Without
  `retryable=`, `fail` is Starlark's own.

### A failed Trino query

A Trino failure says whose problem it is (#2032). `trino_query` and
`trino_execute` classify each failure from what Trino and the connection
reported, and a script's run reads that classification rather than the
message:

| What Trino reported | Run cause | Retryable |
|---|---|---|
| No answer: a timeout before the coordinator accepted the statement, a refused or reset connection, a DNS failure, a 502, 503 or 504 | `upstream` | yes |
| A statement the coordinator accepted and stopped at its timeout (see [How long one statement may run](#how-long-one-statement-may-run)) | `script` | no |
| `INSUFFICIENT_RESOURCES`, or `INTERNAL_ERROR` naming a node or transport fault | `upstream` | yes |
| `EXTERNAL` with a SQLSTATE `08` connection error from the source | `upstream` | yes |
| `USER_ERROR` (syntax, a missing table or column, a type mismatch, a permission) | `script` | no |
| `EXTERNAL` with a data or constraint SQLSTATE (`22`, `23`, `42`) | `script` | no |
| `EXTERNAL` the classifier does not recognize, any other `INTERNAL_ERROR` | `script` | no |

The run's error keeps Trino's own text and adds one line saying which it was:

```text
Error in platform.execute: in platform.execute: Execution failed: query failed: trino: query failed (200 OK): "EXTERNAL: The connection attempt failed."
Trino failed for a reason outside the script (EXTERNAL / JDBC_ERROR, SQLSTATE 08001); expected to pass on its next run.
```

The owner's email, the `failing_automations` briefing and the run on the
portal all show that error, so each says whether the next run is expected to
pass.

A read that Trino itself fails for a temporary reason (`platform.query`, or
`platform.call` of a tool that writes nothing) is issued again by the host
after 1s, 2s, then 4s, at most three times and never past the run's deadline,
each wait written to the log:

```text
trino_query failed for a temporary reason (EXTERNAL / JDBC_ERROR, SQLSTATE 08001); waited 1s and retried (1 of 3)
```

`retry = False` turns that off for one call. A read that never reached Trino (a
timeout, a refused or reset connection) is not issued again: the Trino client
has already retried the connection, for up to two minutes, before it reports
the failure. A statement (`platform.execute`, or a `platform.call` that may
write) is never issued again by the host: it cannot know the statement is safe
to repeat.

A script that wants to decide for itself passes `on_error = "return"` to
`platform.query`, `platform.execute` or `platform.call`. A failed call then
comes back as `{"error": {...}}` instead of ending the run: `code`, `category`
(`upstream_unavailable`, `client_input`, `internal`), `retryable`, `message`,
and from Trino `trino` (`error_type`, `error_name`, `error_code`, `sql_state`)
or `transport` (`kind`, `http_status`, `detail`). The dict holds only `error`,
so a script that reads `rows` without checking fails at that read. The run's
deadline and its memory budget end the run however the script asked.

```python
MERGE_SQL = "INSERT INTO warehouse.public.orders SELECT * FROM warehouse.staging.orders WHERE day = :day"

def main():
    """Moves the day's staged orders into the warehouse."""
    res = platform.execute(
        MERGE_SQL,
        connection = "warehouse",
        params = {"day": run.params["day"]},
        on_error = "return",
    )
    if "error" in res:
        e = res["error"]
        if e["retryable"]:
            fail("warehouse unreachable (%s); the next run retries" % e["trino"]["error_name"], retryable = True)
        fail("the insert failed: %s" % e["message"])
```

A test reaches that branch by declaring the failure:
`testing.answer("trino_execute", {"connection": "warehouse"}, error = {"retryable": True, "category": "upstream_unavailable", "message": "...", "trino": {"error_type": "EXTERNAL", "sql_state": "08001"}})`.
A recorded run keeps the classification of every call that failed, so a replay
fails the way the run did.

### How long one statement may run

A statement runs under a timeout (#2073). `platform.query`, `platform.execute`
and a `platform.call` to `trino_query` or `trino_execute` take
`timeout_seconds`; left out, the statement has the tools' default of 120
seconds.

```python
REBUILD_SQL = "CREATE TABLE warehouse.public.daily_totals AS SELECT day, sum(total) AS total FROM warehouse.public.orders GROUP BY day"

def main():
    """Rebuilds the daily totals, which takes longer than the default limit."""
    platform.execute(REBUILD_SQL, connection = "warehouse", timeout_seconds = 300)
```

- The most a statement may ask for is `scripts.sql.max_timeout_seconds`, 300
  unless the deployment lowers it. A request above it fails the run and names
  the ceiling and the key; it is never cut to fit. A ceiling under 120 lowers
  the default as well.
- A version saved before the ceiling was enforced (every version that existed
  when the platform was upgraded past v1.143.x) runs a request above it at the
  ceiling instead of failing, as mcp-trino did when the version was saved. The
  run's log has a `WARN statement timeout:` line naming the tool and the
  seconds asked for, and `slowest_statement.limit_source` is `clamped`. A
  version whose description or owner changed keeps this; a new source is held
  to the ceiling.
- A statement never runs past the time left in the run: the host gives it the
  run's remaining time less five seconds when that is shorter, so the statement
  is stopped, and its cancel confirmed, before the run is. A draft's 60 seconds
  is always shorter than the default, so a draft's statements run under the
  draft's remaining time.
- A statement the coordinator accepted and then stopped at its timeout is
  canceled, and fails the run with cause `script`, not retryable: the same
  statement over the same data runs as long again. The run's error names the
  limit, how long the statement ran, the query id and what became of the
  query:

```text
Trino stopped the statement at its 120s limit after 121.4s (statement timeout, query 20261009_120000_00001_abcde); the query was canceled. The next run fails the same way until the statement does less work, is split, or is given a longer timeout_seconds.
```

  When the cancel was sent and not confirmed it says the query may still be
  running. A timeout before the coordinator accepted the statement is still a
  failure to reach Trino, `upstream` and retryable.
- With `on_error = "return"` the envelope carries `statement_timeout`
  (`elapsed_ms`, `limit_ms`, `limit_source`, `cancel_requested`,
  `cancel_confirmed`) and `query_id`.
- `get_run` and a `run_draft` answer report `slowest_statement`: the tool, its
  `elapsed_ms`, the `limit_ms` it ran under and where that came from
  (`limit_source`: `default`, `requested`, `run_remaining` or `clamped`), its
  `share_of_limit`, and `timed_out`. A statement whose share is close to 1 is
  close to failing the run.

```yaml
scripts:
  sql:
    max_timeout_seconds: 300   # the most timeout_seconds may be; 1 to 300
```

A statement on an application database runs under its connection's
`statement_timeout` instead, which `timeout_seconds` only lowers; a request above
it runs at the ceiling and its answer says `timeout_capped_by`
([Application databases](../server/appdb.md#how-long-a-statement-may-run)).

`manage_script help` reports `statement_default_timeout_seconds`,
`statement_max_timeout_seconds` and `statement_max_timeout_key`, and
`platform_info`'s `limits.query` reports `script_max_timeout_seconds`.

### How large a tool result may be

One tool call hands a script at most 8 MiB of result (#3166), counted as the
JSON the script receives: the structured result, or the text of a tool that
returns none. `manage_script help` reports it as `tool_result_max_bytes`. A
result over it fails that call, with code `result_too_large` and an error naming
the result's size and the limit; with `on_error = "return"` the envelope carries
`result_bytes` and `tool_result_max_bytes`. The tool did run: only its answer is
withheld, so a call that wrote something has written it.

The size is checked before the result is sent, so the run's session stays open
and the next call works. Ask for less at a time:

```python
def main():
    """Reads large pages of text a few rows at a time."""
    last = 0
    for _ in range(100):
        page = platform.query(
            "SELECT id, body FROM docs.pages WHERE id > :last ORDER BY id LIMIT 10",
            connection = "lake",
            params = {"last": last},
        )
        if page["row_count"] == 0:
            break
        last = page["rows"][-1]["id"]
        platform.export("pages", page["rows"], format = "jsonl", append = True)
```

A query on an application database is answered without a tool call. It is
bounded by the connection's `max_rows`, by 32 MiB of JSON in a run and 8 MiB in
a draft, and by the run's memory budget.

### Marking a failed run as looked at

Once you know why a run failed, record it on the run (#3170): **Mark as looked
at…** on the failed run in the portal (or on several at once in the list of
runs, with one note), or

```json
{"command": "mark_looked_at", "run_id": "dpx_…", "note": "The statement timed out on the full table. Split it by warehouse."}
```

The note is required, plain text, at most 2000 characters. The script's owner
and administrators may record one; anyone else is refused. The run keeps its
status and its error, and gains who looked at it, when, and the note, which
`get_run` and `runs` answer as `looked_at`, `looked_by` and `looked_note`.
Everyone who can open the whole run reads the note, so leave out passwords and
keys. Where a run is withheld from a reader (a watch's run, from an owner who is
not an administrator), it shows who looked and when, and not the note. Marking a run again
replaces all three.

The script then stops counting as failing: it leaves the portal's failing count
and filter, the `failing_automations` briefing and the streak its owner is mailed
about. Its next failed run is a new failure, counted from one, and alerts as a
first failure does. Marking an older run while a newer one has failed leaves the
newer failure standing.

### The owner's email

The owner's failure email follows the same reading. One `script` failure says
the next scheduled run may succeed; when three or more runs in a row
have failed ending on the same error line, it says the script needs
correcting.

An upstream's own refusals are handled before they fail anything. When
`api_invoke_endpoint` or `api_export` is answered with a 429, or with a 502, 503
or 504 to a GET or HEAD, the result carries `upstream_retryable: true` and the interval the
upstream asked for in `retry_after_seconds`. Inside a run the host waits that
interval (1s, 2s, then 4s when the upstream named none) and issues the call
again, at most three times and never past the run's deadline, writing each wait
to the log:

```text
upstream answered 429 Too Many Requests to api_export; waited 1s and retried (1 of 3)
```

After that the script has the upstream's last answer as data and decides what
to do with it. `api_export` into a managed resource answers a non-2xx upstream
with the status, the upstream's headers and `resource_unchanged: true` rather
than an error: the resource keeps its previous version, and a script can record
a bad day and carry on with the next item. Only an upstream that did not answer
at all fails the call, and the run, with cause `upstream`.

The rate limit is not a script failure either. Every call a script makes
crosses the [tool-call rate limiter](../server/configuration.md#tool-call-rate-limiting),
and a loop that issues calls faster than the limiter admits them runs into it.
What happens then depends on who the run is.

A platform run calls as the script principal, and the limiter queues it rather
than refusing it: a call over the rate is held until the sustained rate refills
a token, then admitted. The script sees the admitted call's result and nothing
else, the run's log carries no line for it, and the sustained rate governs the
run's throughput, which is why a run's duration can exceed what its calls
account for. Each held call counts in `mcp_rate_limit_queued_total` and is
logged under the run id, so an operator can see that a deployment's scripts are
running against the limit and raise it. A run canceled or reaching its
deadline while a call is held ends then, not at the next refill.

A draft run calls as its author and shares their bucket, so a loop past the
burst is refused with `rate_limited` as the author's own calls would be. The
script has no clock and no way to catch an error, both by design; the host has
a clock. When a call is refused with that code, the host waits the interval the
refusal's `retry_after_seconds` names, bounded by the run's deadline, and issues
the same call again. The script sees the result of the admitted call and
nothing else, and the interpreter's step count does not advance while the host
waits, so a paced run consumes the steps an unlimited one would. Each wait is
written to the run's log as a line naming the tool and the seconds waited. A
run whose deadline arrives while it is waiting fails as a timeout, exactly as
one whose query took too long, and is not re-queued. No other refusal is
retried.

Platform faults are different: a run whose session could not be opened, or whose
script could not be read, goes back on the queue with an exponential backoff and
a small attempt budget. The boundary is deliberately drawn by *where* the
failure happened rather than by reading error text — see the security model's
note on retry classification.

A worker that dies mid-run does not strand it. Each claim carries a lease; when
the lease expires the run becomes claimable again, and the worker that lost it
can no longer write to it. An output the lost run had already written is not
written twice: the run records each output as it lands, and a reclaimed run
skips what it already produced. How many times a run is taken over is capped;
see [a worker that dies](#a-worker-that-dies).

## A run that waits for approval

A run waits for one of two things. A script may need
[a version of a file approved](#reading-only-an-approved-version) (#2439), or an
administrator's policy may plan the run (#2438): its reads go out, and its
writes are recorded instead of made. Under every policy's limit they are then
sent, in the same run. Over one, or without the version's approval, the run ends
`waiting`:

| Status | What it says |
|---|---|
| `waiting` | The run wrote nothing, and waits on the request `request_id` names |
| `approved` | The request was approved, and another run went on in its place |
| `declined`, `withdrawn`, `expired` | The request ended without an approval. Nothing was written |

The run an approval starts has `trigger` `approval` and `continues_run_id`, and
the same schedule, event and arguments as the run it continues. After a plan's
approval it sends the recorded calls in order, and is the run that writes the
files, saves the state and hands back the result. After a version's approval it
runs the script again from its start, reading the version approved, and
`get_run` lists that version in `files`. A policy plans it as it would any run,
so a script that needs both waits twice, on two requests.

Runs that wait for one version wait on one request, and its approval starts one
in place of each. Canceling one leaves the others waiting.

A waiting run holds no worker and is still open: its schedule's next fires are
skipped as overlapping and an exclusive script starts no other run, so one
unanswered request does not become one per fire. Nobody deciding for 7 days ends
it `expired`.

A script that reads what its writes answer sets `NEEDS_ANSWERS = True`; the
rest is in [planning a whole run](call-handlers.md#planning-a-whole-run).

## Seeing what happened

The portal's **Automations** page is the human view of all of this: every script,
its owner, what starts it, and how its last run went.

![Scripts: every script you can see](../images/screenshots/light/user-scripts-light.webp#only-light)![Scripts: every script you can see](../images/screenshots/dark/user-scripts-dark.webp#only-dark) Opening one shows its contract, and — for a script you own — its version
history with each version's author and the roles a run of it presents, and its
run history with each run's trigger, duration, outputs, the result it handed
back, and the log it printed, and, for a run still in flight, how far it has got
and a control to stop it. A failed run says whether it is expected to succeed
when run again; a running run whose worker stopped reporting reads **Not
responding** rather than running, and opening it shows the last report and how
each earlier attempt ended. See the [portal guide](../portal/scripts.md).

A run is the owner's and the administrator's to read, plus whoever requested
that particular run. An agent reads the same scripts and runs as data through
`manage_script` (`list`, `get`, `runs`, `get_run`), which renders nothing.

![A script's run history](../images/screenshots/light/user-script-runs-light.webp#only-light)![A script's run history](../images/screenshots/dark/user-script-runs-dark.webp#only-dark)

![One run's log](../images/screenshots/light/user-script-run-log-light.webp#only-light)![One run's log](../images/screenshots/dark/user-script-run-log-dark.webp#only-dark)

## A run's calls are audited, not cataloged

Every data call a run makes is written to the audit log under the run's own
principal, with `source: script` and the run id as its session, so the run and
its calls join on one key and an operator can see exactly what a schedule
reached.

None of them are written to the [call catalog](../server/configuration.md#call-catalog-configuration).
The catalog answers "is this call worth running again", and a scheduled run is
by construction the re-run: its statement is the script's source, its outputs
are on the run and in the provenance of the assets it wrote, and nobody fetches
one of its calls to run it again. On one deployment 76% of the catalog was the
six calls a single hourly schedule made, every one embedded, every one with a
reuse count of zero.

There is no setting for this. `calls.exclude_personas` names personas that are
machinery, and a run has no persona of its own -- it presents the roles and the
persona of the person who wrote the script -- so the calls a schedule makes
every hour are indistinguishable by persona from that person's own. The rule is
keyed on how the call arrived instead. A deployment that wants a run's calls
cataloged has no such case: the run record and the produced asset already hold
them.

What this changes for an author:

- A tool result inside a run carries no `call_reference`. The reference names a
  catalog record, and there is none to name.
- An asset a run writes still records the calls that fed it. Provenance capture
  reads audit rows, not catalog rows, so `save_asset` from inside a run captures
  the run's own calls through its session window.
- A person's call in the same persona, made in an ordinary session, is
  cataloged and searchable exactly as before.

## Run history retention

Run rows are history as much as queue bookkeeping — a scheduled report's run
history is its refresh history — so they are kept far longer than a delivery
queue's rows and the retention is configurable:

```yaml
scripts:
  # How long a finished run is kept. Defaults to 365 days; a run still pending
  # or running is never swept, however old it is.
  run_retention_days: 365
```

The sweep deletes only terminal rows (`succeeded`, `failed`, `skipped_overlap`)
whose `finished_at` is older than the window, and it runs at most hourly, on the
replicas that run a worker (`internal/platform/scriptstore/runs.go`,
`PurgeRuns`).

Recordings (`script_recordings`) are swept in the same pass at the same
retention, except a recording a test in the script's latest version names: the
test needs it, so it is kept until a later version stops naming it. A recording
holds upstream rows and responses, so it is read under the rules run history
is, by the script's current owner and administrators, and a draft's also by
the person who ran it. One run's recording holds at most
8 MiB compressed; a run past that keeps its history and no recording, and says
why.

**What is kept is not what a page shows.** The store caps a run listing that has
no pages at 50 rows (`defaultRunListLimit`), and each surface asks for what it can display and
states the cap when the answer fills it:

| Surface | Shows |
|---|---|
| A script's runs in the portal | Every run kept, a page at a time (`GET /api/v1/portal/scripts/{id}/runs/list`) |
| **Automations > Runs** in the portal | Every run kept across every script, a page at a time, with search and filters (`GET /api/v1/portal/scripts/runs/list`) |
| `GET /api/v1/portal/scripts/runs` | The 50 most recent runs across every script; `scope=mine` narrows it to the scripts the caller owns and `script_id` to one script |
| `GET /api/v1/admin/scripts/runs` | The same listing for an administrator, with `status` and `per_page` |
| `manage_script runs` | The limit the call names, 20 when it names none, clamped to 50 |
| A script's contract (`fetch`, a prompt reference, the detail page) | One run: the last SUCCESSFUL one |
| The script listing | One run per script: the most recent, whatever its state |

Each row of a listing across scripts carries the script's `script_id`,
`script_name` (its display name, or its name when it has none) and `owner_email`,
read with the runs in one query, so "what failed overnight" is one call. A run
whose script no longer exists keeps its `script_id`, and both are empty.
`manage_script command=list` returns each script's `id`, with `brief=true` as
well, which is what joins a list of scripts to a list of runs.

Older history is still in the table until retention sweeps it, reachable by
narrowing the listing (by status, or one script at a time). The metric series
are the other way to read the same period — they are aggregates rather than
rows, so they answer rates and percentiles over the whole window and cannot
name a particular run.

## What a deployment needs

| Capability | Requirement |
|---|---|
| Authoring (`manage_script`) | A database |
| Reading and editing scripts in the portal | A database and the portal |
| Running (`run_script`) | The above; the tool is not registered where there is no run queue |
| Executing what was queued | At least one replica with `scripts.worker.enabled` left on, which is the default |
| Firing schedules | The same replicas; scheduling needs no configuration of its own |
| Mailing a failed scheduled run | The email substrate (`notifications`, and an admin-configured mail server) |
| Writing portal outputs | A configured portal asset store and object storage; without them an export to the portal fails the run, which is the honest report for a scheduled asset that never appeared |
| Delivering to a bucket | A destination declared in `scripts.destinations`, over an S3 connection the platform is configured with, not read-only, reachable by the persona the run's roles resolve to. It needs no portal: a run that only delivers writes nothing the platform keeps |
| Calling any other tool (`platform.call`) | Nothing of its own. The tool has to be registered on the deployment and allowed by the persona the run's roles resolve to, which is the same requirement an interactive caller has |
