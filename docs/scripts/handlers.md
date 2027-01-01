# Handlers

A script's handlers are what start it, besides someone running it (#2441,
#2434, #2435, #2439, #3740). There are five kinds, and three more an administrator binds to
a connection so the script runs for other people's calls on it: a `policy`
decides whether a call runs, a `transform` changes what it returns, and a
`watch` runs the script after it ([Tool-call handlers](call-handlers.md), #2436,
#2634, #2635). A ninth, `integration`, is the script an administrator
chooses for an operation in Admin > Settings > Integrations
([Integrations](integrations.md), #2659): it is listed among the script's
handlers and held to its function by the save gate, and it is chosen, changed
and cleared on the settings page, not with the handler commands:

| Kind | Starts the script | The script defines | Settings | Who adds one |
|---|---|---|---|---|
| `endpoint` | Each request to `/endpoints/<endpoint>/...` ([Endpoints](endpoints.md)) | `handle(req)`, or `form_spec(req)` and `form_submit(req, values)` on a form | `endpoint`, `methods`, `path`, `auth_mode` and the rest of the [endpoint settings](endpoints.md#binding-a-script); a form adds `connection` and `decrypt_personas` | An administrator; a form's owner on their own form; the owner of an application on their own script in it, for signed-in people, while only its first environment runs it ([Endpoints](endpoints.md#binding-a-script)) |
| `schedule` | Each fire of a cadence ([Running one on a schedule](running.md#running-one-on-a-schedule)) | `main()` | `cron`, `timezone`, `args`, `ends_on` | The script's owner or an administrator |
| `webhook` | Each event a webhook source stores ([Running one for each event](running.md#running-one-for-each-event-a-webhook-source-stores)) | `main()`, reading `run.event` | `event_source` | The script's owner or an administrator; anyone but an administrator only for the source of a form whose script they own |
| `data` | Each new version of a resource or an asset ([Running one for each version of a file](running.md#running-one-for-each-version-of-a-file)) | `main()`, reading `run.data` | `file`, `approvers` | The file's owner, on a script they own, or an administrator |
| `project` | Each call that changes something in a project ([Running one for what happens in a project](running.md#running-one-for-what-happens-in-a-project)) | `main()`, reading `run.project_event` | `project`, `sub_projects`, `events`, `only_when` | A Lead of the project, on a script they own, or an administrator, who also adds one for every project |

A form is not a kind of its own. An endpoint whose script defines `form_spec`
and `form_submit` is a form, and every list reports its type as `form` rather
than `endpoint`.

```mermaid
flowchart LR
    R["request to /endpoints/name"] --> E["endpoint handler"]
    C["cron fire"] --> S["schedule handler"]
    V["event a webhook source stores"] --> W["webhook handler"]
    F["new version of a file"] --> D["data event handler"]
    J["a change in a project"] --> P["project handler"]
    E --> X["the script's latest saved version"]
    S --> X
    W --> X
    D --> X
    P --> X
```

A script may hold several handlers of each kind, at most 20 of a kind
(`internal/platform/scripthandler`, `MaxPerKind`): two schedules fire on two
cadences, two endpoint handlers answer on two names, and one script may run for
several webhook sources while several scripts run for one. Every handler starts
the script's latest saved version (in a released application, the version the
release pins; a public form serves a caller with no session its approved
version) under the roles its author held at the save; a handler carries no
authority of its own.

Each kind keeps its own table: `script_endpoints`, `script_schedules`,
`script_webhook_handlers`, `script_data_handlers` (migration `000331`) and
`script_project_handlers` (migration `000439`). Migration `000247` dropped the one-per-script
constraint on the first two, moved each script's `scripts.event_source` into a
webhook handler and dropped the column, and added the read-only view
`script_handlers` every handler list reads.

## The commands

| `manage_script` command | Does |
|---|---|
| `handler_set` | Adds a handler of `kind` with that kind's settings, or changes the one `handler` names |
| `handler_list` | One script's handlers (`name`), each described as `handler_get` describes it; with no `name`, the handlers of the caller's scripts (every script's for an administrator); `kind` narrows to one kind |
| `handler_get` | One handler, by its id (`handler`). A webhook handler whose latest events started no run says so in `events_not_run` ([An event that starts no run](running.md#running-one-for-each-event-a-webhook-source-stores)) |
| `handler_enable`, `handler_disable` | Turns one handler on or off, by its id; a disabled endpoint answers 404 and a disabled schedule, webhook, data event or project handler starts nothing |
| `handler_delete` | Removes one handler, by its id |
| `form_preview` | Opens a preview of the script's form ([Publishing a form](endpoints.md#publishing-a-form)) |

```json
{"command": "handler_set", "name": "daily-sales", "kind": "schedule",
 "cron": "0 7 * * 1-5", "timezone": "America/Los_Angeles", "args": {"report_date": "${fire_date}"}}
```

`cron` takes a standard five-field expression or a descriptor (`@daily`,
`@hourly`, `@every 30m`). `L` as the day of the month is its last day, whichever
that is: `0 7 L * *` is 07:00 on the last day of every month, and the day of the
week is then `*`. `ends_on` is the last day the schedule fires, `2026-12-31`,
read in its timezone: a fire on that day still happens. An empty text removes
it, and leaving it out keeps it. `args` may hold the
[days that follow the fire](running.md#days-that-follow-the-run), such as
`${fire_date}`.

`handler_set` answers with the handler it set, its id in `handler`. What it
does with no `handler` depends on the kind:

- **endpoint**: it changes the script's endpoint handler with the name sent in
  `endpoint`, or the script's only one when no name is sent, and otherwise adds
  one. A script with several endpoint handlers and no name sent is refused,
  naming them. A name another script holds is refused, naming the handler that
  holds it and its script.
- **schedule**: it adds a schedule. One that would fire with a schedule the
  script already holds is refused, naming that one, its expression and its
  environment, since a repeated call would otherwise double the runs. Two
  schedules fire together when they fire in the same minutes, in the same
  timezone and environment, with the same args, however each cadence is written
  (#3223): with `@daily` held, `0 0 * * *`, `0 0 */1 * *` and `0 0 * * 0-6` are
  refused. The expression a schedule keeps is the one it was given. The same
  cadence in another environment is another schedule: `*/5 * * * *` in `dev` and
  in `prod` are two handlers, each running in its own environment (#3030). With
  `handler`, it replaces that schedule's cadence in place, and the runs it
  produced keep pointing at it; changing one into the cadence of another is
  refused the same way, and it keeps the cadence it had. A script that held two
  such schedules before v1.193.0 keeps both.
- **webhook**: it runs the script for the source. A script an application
  holds has one handler for each source and environment (#3255): `orders` in
  `dev` and `orders` in `prod` are two handlers, and one event starts a run in
  each, each run reading its own environment's version, variables and schema.
  Adding a source the script already runs for in that environment keeps its
  handler and turns it on. With no `environment`, the one handler for the
  source is meant when there is exactly one, else the last environment's. A
  script no application holds has one handler per source. With `handler`, a
  handler's source does not change, and saving a handler that is off leaves it
  off (`handler_enable` turns it on); naming another `environment` moves it
  there, keeping its id, unless the script already has a handler for that
  source there: then the handler was not moved, and the answer names the
  environment and source ("Delete or move that one first"). `handler_environment`
  is refused the same way. To move a script to another source, add a handler
  for the new source and delete the old one. A script that needs a value an
  event does not give, a required parameter with no default, is refused, naming
  the parameter (#3193).
- **data**: it runs the script for the file. Adding a file the script already
  runs for keeps its handler, turns it on and takes the `approvers` sent. With
  `handler`, `approvers` replaces who a version is put to, and an empty list
  puts it to the administrators; the file does not change. The script's owner
  named among them is left out, and the answer says so. The versions a file has
  when the handler is added start nothing.
- **project**: it adds a handler for what happens in `project`, a project's id
  or `all` for every one, which only an administrator may name. `events` is a
  list of `created`, `state`, `assigned`, `due`, `moved`, `archived`, `late`,
  `attribute`, `entry`, `budget`, `comment`, `member` and `linked`, and at least
  one is needed. `sub_projects: true` adds the projects below. `only_when` is a
  list of `{"what": "State", "is": "Blocked"}`, about `State`, `Assignee`,
  `Epic`, `Logbook` or `Priority`, each at most once, and a change has to meet
  them all. With `handler`, what is sent replaces what the handler has, and the
  handler is then of whoever sent it: whether they may have it is asked again
  before each run. What happened before the handler was added starts nothing.

`handler_list` with `kind=endpoint` includes forms. Its rows without `name`
carry each handler's `id`, `kind`, `type`, `script_id`, `script_name`,
`owner_email`, `target` (an endpoint's name, a schedule's cron and timezone, a
webhook handler's source, a data event handler's file, a project handler's project), `enabled`, `created_by` and `created_at`, and
for a schedule, webhook, data event or project handler of an application's script the `environment` it runs in
(absent for the last), with `count` and `total`.

`handler_set` takes `enabled`. A new handler is on unless `enabled` is `false`:
one set off is stored off and starts nothing until it is turned on. On a handler
that is there, `enabled` turns it on or off in the same write as the settings
sent with it, or alone when `handler` and `enabled` are all that is sent.
Without `enabled` a handler stays on or off as it is, also when a webhook source
or a file is added a second time.

An argument that the command of a call does not read is refused, naming the
argument and the commands that take it, and nothing is done:

```text
handler_set does not take dry_run, which is for patch, run_draft, test and validate. Nothing was done: send the call again without it.
```

`handler_delete` removes an endpoint handler with its failed and refused
requests; `/endpoints/<name>` answers nothing from then on, and a form's webhook
source and the submissions in it stay. A webhook, data event or project handler's deletion leaves
the runs it started. A schedule that produced runs is not deleted, because
its runs name it: the refusal says to disable it with `handler_disable`.

Who may add or change a handler is the kind's rule in the table above, on every
surface. The handler commands and routes act on a script's handlers for its
owner and administrators only; anyone else reads a script's schedules and
endpoints where the listing and its contract show them. A script run may read
handlers (`handler_list`, `handler_get`) and is
refused `handler_set`, `handler_enable`, `handler_disable` and
`handler_delete`, as it is refused every command that writes a script.

### The commands they replaced

`endpoint_set`, `endpoint_list`, `endpoint_enable`, `endpoint_disable`,
`schedule_set`, `schedule_list`, `schedule_enable` and `schedule_disable` were
removed with no alias. A call to one is refused, naming its replacement:

```text
schedule_set was removed: use handler_set with kind=schedule (#2441)
```

`manage_script update` with `event_source` is refused the same way, naming
`handler_set kind=webhook event_source=<source>`. A kind's settings keep the
parameter names the old commands took.

A schedule, webhook, data event or project handler of a script an application holds runs in an environment (#2696): `handler_environment` with `handler` and `environment` sets it, and its runs execute the version that environment's release pins and read its variables. A new handler runs in the last environment, which a handler keeps as the empty environment however it is named; an environment the application lacks is refused, and so is moving a schedule into an environment where the script already holds the same one, or a webhook handler into one where the script already has a handler for its source (#3255). Removing an environment from the application removes the webhook handlers of its scripts that run in it, and only those. The portal's schedule and webhook forms show an Environment field for such a script, and `GET /portal/scripts/{id}/handlers` lists the choices as `environments`.

## What a save checks

A save is refused when the new version could not serve a handler the script
holds, naming the handler: an endpoint handler needs `handle(req)`, and a form
needs `form_spec(req)` and `form_submit(req, values)`. A form script stays a
form while it holds an endpoint handler; to make it something else, delete the
handler first. The check runs on every save, from `manage_script` and from the
portal's editor alike.

## In the portal

An automation's page has a **Handlers** tab. It lists them in groups: at fixed
times, from outside, when a file changes, when something happens in a project,
on calls to a connection, and tasks of the portal. Each row says what it answers to (an endpoint's path, a schedule in
words, "Each event of" a webhook handler's source, "Each new version of" a data
event handler's file, a tool-call handler's operations and connection) and has a
switch. It opens in its place to show the settings, how it was used and its
failures, with the controls to change and to delete it. **Add handler…** offers
each kind, and shows the reason beside a kind the viewer may not add. See
[Automations in the portal](../portal/scripts.md#handlers).

The Automations list says what starts each automation and filters by it: a
schedule, a form, an endpoint, a webhook, a data event, a project, a policy, a
transform, a watch, a task of the portal, or nothing. An automation with a form and a
schedule is found under both.

**Admin > Automations > Handlers** (`/portal/admin/automations/handlers`) lists
every handler of every script, a page at a time. The search looks through what
starts the automation, its name, its owner and the reason of a problem; the
filters are the type, the owner, the state, the source, file or connection, and
the automation. **Need attention** holds the handlers that are on and cannot
start their automation, and those of which some events started nothing, each
with the reason. Several handlers are turned on or off at once.

A policy, a transform or a watch can be tried on past calls before it is saved.
A policy's code runs on the newest five calls of the last 7 days that the choice
fits, and a transform's on an answer sent along; for a watch no code runs, and
each call says whether it would start a run. Nothing is sent, counted or stored.
What the code reads it does read, with the rights of the administrator who asks,
and the audit log records the try.

## Routes

| Route | Does |
|---|---|
| `GET /api/v1/portal/scripts/{id}/handlers` | The script's handlers, each as its kind describes it with `type`; `add`, each kind with whether the caller may add one and why not; `endpoint`, where a page would answer and a form's connections; `sources`, the webhook sources the caller may name; `max_per_kind` |
| `POST /api/v1/portal/scripts/{id}/handlers` | Adds a handler: `kind` and that kind's settings, named as `manage_script` names them (201) |
| `GET`, `PUT`, `DELETE /api/v1/portal/handlers/{id}` | Reads, changes or deletes one handler. A `PUT` with the handler's `version` in `If-Match` is answered 409 when somebody changed the handler since |
| `POST /api/v1/portal/handlers/{id}/enable`, `.../disable` | Turns one handler on or off |
| `POST /api/v1/portal/handlers/bulk` | Turns up to 500 handlers on or off by id (`action` is `enable` or `disable`); each is allowed or refused as its own route does |
| `GET /api/v1/portal/projects/{id}/handlers` | What a project starts, for everybody who opens it (#3740): the handlers of the project, those of the projects above it that include sub-projects, and those of every project. Each has `events`, `only_when`, `automation`, `owner`, `runs` (how many of the runs that are kept it started), `last`, `not_run` (what started no run in the last day, and why) and `stopped`. It is changed on the automation, with the routes above |
| `GET /api/v1/admin/handlers/list` | The administrators' list, a page at a time: `q`, `f.show` (`attention`, `off`), `f.type`, `f.owner`, `f.state`, `f.source`, `f.automation`, `sort`, `page`, `per_page` |
| `POST /api/v1/admin/scripts/{id}/call-try` | Tries a policy, a transform or a watch on past calls, administrators only |
| `GET /api/v1/admin/handlers` | Every handler, administrators only; `type` (repeatable), `search`, `owner`, `enabled`, `limit` (default and most 500) and `offset`; answers `data` and `total` |

A handler carries `version`, what a change of it is based on, `created_at` and
`created_by`. One that starts runs has `runs` (how many, and the last one), an
endpoint, a policy and a transform have `calls`, a webhook handler has its
`source` with the events that wait or were skipped, and a data event handler has
`file_now` unless its file was deleted.

The portal routes are the script's owner's and an administrator's. A refusal by
a kind's rule answers 403, a handler or script that does not exist 404, and a
request that names something wrongly 400.

`GET /api/v1/portal/scripts` takes `type`, repeatable: the scripts holding a
handler of any of the types named (`endpoint`, `form`, `schedule`, `webhook`,
`data`, `project`, `policy`, `transform`, `watch`),
and `none` for the scripts holding none. Each row carries `handler_types`,
`schedules` and `endpoints`, each `[]` when empty. `endpoint=` was removed and
is answered 400. A script's contract (what `fetch` on its reference returns)
lists its cadences under `schedules`.

These routes were removed, and the handler routes above replace them: `GET` and `PUT
/api/v1/portal/scripts/{id}/endpoint` and `.../endpoint/enable|disable`, `GET`
and `PUT /api/v1/portal/scripts/{id}/schedule` and `.../schedule/enable|disable`,
`PUT /api/v1/portal/scripts/{id}/event-source`, `GET
/api/v1/admin/scripts/schedules`, and `GET` and `PUT
/api/v1/admin/scripts/{id}/schedule` and `.../schedule/enable|disable`.

## In an application bundle

An application bundle at `format_version` 2 lists each script's handlers under
`handlers`: `endpoints`, `schedules` and `webhooks` (each source by name, mapped
on import like every other name, with the environment it runs in, #3255). A data event handler names a file of the
deployment it was added on, and a project handler a project, so a bundle leaves
both out: add them again after an import. Import reads versions 1 and 2; a version 1
bundle's one endpoint, one schedule and one `event_source` per script become one
handler each. An import gives each script its handlers as `handler_set` does,
with the importing administrator's authority: a handler the script already holds
(an endpoint by name, a schedule by environment, args and when it fires, however
its cadence is written, a webhook handler by source and environment) is changed in place, one it holds that the bundle does not name is left,
and each is turned on or off as the bundle holds it. See
[Applications](../server/applications.md#export-and-import).
