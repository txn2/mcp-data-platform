# Projects and attributes

A project gathers everything made for one piece of work: a page about it,
knowledge pages, a Resources folder, a team, and links to the sites,
applications, automations, assets and other items that serve it. Attributes are the facts
recorded about that work, such as a billing code, a client contact or a launch
date. An administrator defines them in groups; new names cannot be entered elsewhere.

```mermaid
flowchart LR
  V["a value<br/>billing code ACME-2041"] --> P["the projects<br/>that hold it"]
  V --> I["the items<br/>that hold it"]
  P --> S["their sub-projects"]
  P --> L["the work linked<br/>to them"]
  S --> L
```

## Start from the project

1. `manage_project command=list` gives the projects you are on. Narrow it with
   `query`, or with `attributes` when you were given a code or a client rather
   than a name.
2. `manage_project command=get project=<id>` gives the team, the linked
   work by kind, the attributes and `brief`: the page about the project, such as
   "About Harbor Street". Read that page before making anything. `secrets` names
   the stored secrets the work uses that you may see, with why each is there,
   and counts the rest. It never holds a value.
3. Link what you make: `command=link` with its `kind` and `item`. A link opens
   the item to no one; each reader sees the linked items their own access
   allows.

File the project's work in its Resources folder, so the team finds it in one
place. `get` answers the folder as `resources_folder`: pass its `scope`
(`project`) and `scope_id` as they are to `manage_resource`, to an export or to
a site's media mount, with a `path` for the folder inside it.

```json
{"action": "create", "scope": "project", "scope_id": "prj_7c1f",
 "path": "reports", "filename": "survey.csv", "content_type": "text/csv",
 "display_name": "Survey results", "description": "Answers by store",
 "content": "store,score\nAustin,4.6\n"}
```

Work that has to live somewhere else, such as an asset, a site or a resource in
a shared library, is linked instead with `command=link`.

## Say what happened

`manage_project command=timeline project=<id>` lists what happened, newest
first: changes to the project, its work and its pages, releases, new versions
and each day's runs of the linked work. Use it for a status update or to find
when something changed.

```json
{"command": "timeline", "project": "prj_7c1f", "from": "2026-12-01",
 "to": "2026-12-19", "kinds": ["site", "application"]}
```

Narrow it with `actions`, with `actor` (an email, which also finds what an agent
did for them), or with `include_sub_projects`. While there is a `next_cursor`,
pass it back as `cursor` with the same arguments. It lists only what you can
open, so never say that nothing else happened: say what you can see.

## Keep the work

A project's work is its epics and their work items, each named by the
project's key and a number, as `WEB-42`. Every project has the ongoing epic
"Ongoing work", which has no due date and is never closed; an item goes there
when you name no epic.

1. `command=standing project=<id>` says how the project stands in one call:
   what is late, blocked and lately closed, and each epic's progress. Use it
   for a status update, not a list of every item.
2. `command=my_work` is what is assigned to the person you work for, across
   their projects. `command=work_list assignee=me late=true` is their late work.
   Without `project`, `work_list` answers the work of every project they can
   open, a page at a time: read `total`, and the next page from `offset`.
   `command=work_counts` says how many items each person has in each state, or
   each project with `by=project`: use it for "who has what", not a list.
3. `command=work_create` adds work; `work_items` adds several in one call.
   `command=work_update ref=WEB-42 state=todo` changes one.

```json
{"command": "work_create", "project": "prj_7c1f", "work_items": [
  {"title": "Write the questions", "epic": "WEB-3"},
  {"title": "Send the survey", "epic": "WEB-3", "due": "2027-02-15",
   "assignee": "sam@example.com"}]}
```

- The states are `backlog`, `todo`, `blocked` and `closed`. An item in `todo`
  with an assignee is work that person has taken on. Blocked
  needs `blocked_reason` or `blocked_by` (another item, as `WEB-41`); closed
  needs `outcome`, `done` or `dropped`. Late follows from the due date: never
  set it.
- Assign only people on the project's team. Viewers read; Members and Leads
  change work.
- Comment on an epic or a work item with `manage_feedback action=create
  knowledge_page_id=<id>`, in Markdown. `OPS-42` in the text links to that
  item. `attachments` takes files as `mcp:resource:<id>`: one of the project's
  library is attached as it is, one from elsewhere is copied into the
  discussion's folder. Everyone who follows the item is told.
- Send `base_version`, the `version` you read, when a person is changing the
  same work: a change made since is refused, saying who made it and what.
  Read the item again before you retry.
- Epics and work items have attributes when their project has a group on for
  them. `work_get`, `work_list` and `epics` return each one's `attributes` with
  the groups it has; set values with `attributes` on `epic_create`,
  `epic_update`, `work_create` and `work_update`, or in an entry of
  `work_items`. A Lead turns a group on in the portal, on the project's Details
  page: `add_group` is for the project itself.
- An epic made with `ongoing=true` has no due date and is never closed.
- `work_archive` takes closed and backlog items off the board, by `ref` or
  several in `work_items`, and `work_restore` brings them back. Only a Lead
  does either, and only when asked: work in `todo` or `blocked` is refused. An
  archived item is read, not changed, until it is restored.
- Archived items are left out unless you ask: `work_list archived=true` lists
  only them, and `search` with `sources: ["work"]` and `archived: true` adds
  them, each marked `archived`.
- `search` finds a project by its name, a word of it or its key, and `fetch` of
  `mcp:project:<id>` reads its purpose, status and your role on it.
- `search` finds work only with `sources: ["work"]`, by title, text,
  reference or what was said in an item's discussion.
- A reference you cannot open answers as one that does not exist. Say you
  found no such item, and leave it there.

## Record time, expenses and other entries

An administrator may have defined logs: what people record on a project, an
epic or a work item, such as time or expenses. `manage_project command=logs`
lists them with their fields. An empty list means that this deployment records
nothing, so say so and do not write the figures elsewhere.

1. `command=logs ref=WEB-42` (or `project=<id>`) says what is recorded there,
   what is left of a budget, and which logs you may record in.
2. `command=log_add` records an entry, or several in `entries`. It answers the
   day it used and the new totals: tell the person both.
3. `command=log_list person=me` lists entries. `log_update` and `log_remove`
   take the `entry`'s id and change your own, or any as a Lead.
4. `command=report` adds up a field, or counts entries, by `rows` and `columns`
   between two days. Read its `choices` for what it can show.

```json
{"command": "log_add", "project": "prj_7c1f", "log": "time", "entries": [
  {"ref": "WEB-42", "values": {"hours": "1h 30m"}, "note": "Questions"},
  {"ref": "WEB-43", "values": {"hours": "45m"}, "day": "2026-12-18"}]}
{"command": "report", "log": "time", "rows": "person", "columns": "month",
 "from": "2026-10-01", "to": "2026-12-31"}
```

- An entry is of the person you work for. Give `person` only when they ask to
  record for somebody else: that takes a Lead, or a log that lets Members.
- An entry equal to one there is not recorded: it comes back in `existing`. Ask
  whether it happened twice before you send it again with `again=true`.
- When you copy entries from another system, give each its `key` there. Sent
  again, it is recorded once.
- One wrong entry refuses the whole list, and the message says which.
- A budget is a guide: an entry past it is recorded, and the answer says by how
  much it is over. Tell the person.
- A report covers the projects you can open. Say so when you give a total.
  Amounts in several currencies are not added up: choose one with `currency`.

## Read and set attributes

`manage_project command=attributes` lists the groups, with each attribute's
key, type and options. Use those keys.

```json
{"command": "update", "project": "prj_7c1f", "add_group": "client-project",
 "attributes": {"client-project": {
   "billing-code": "ACME-2041",
   "phone-numbers": [{"value": "+1 415 555 0134", "label": "Mobile"},
                     {"value": "+1 415 555 0100", "label": "Office"}],
   "rate": {"amount": "185.00", "currency": "USD"}}}}
```

- One value is written as itself, several as an array, and an entry with a
  label as an object of `value` and `label`. `null` clears an attribute.
- A length of time is `1h 30m`, `1.5h`, `90m` or `1:30`. Always write the unit:
  `2` is refused, since it may be hours or minutes. Ask when you were not told.
- A date is `YYYY-MM-DD`, a phone number is in international form, a choice is
  one of the listed options or an alias of one.
- One bad value refuses the whole change, and the message names the attribute.
  Correct that one and send the change again.
- A project shows a group only when it uses it. `add_group` adds one and
  `remove_group` takes it off and keeps its values, unless `clear_values` is
  true.
- Never put a credential in an attribute. It is refused. Name a stored secret
  by its placeholder.

`manage_site`, `manage_application`, `manage_script`, `manage_asset`,
`manage_resource` and `manage_prompt` take the same parameters on their update.
For `manage_asset` that is `update` (with `asset_ids` for several) and
`update_collection`. For `manage_resource` it is `update`: with `reference` for
a file, or with `scope` and `path` and no `reference` for a folder. The update
may hold nothing but attributes, and a refused value leaves the rest of it
unsaved too.
Give an item a value of its own when it differs from its project's. Otherwise
link the item to the project, and the project's values find it.

A value that a person fills in when they use a prompt is no attribute: it is
written `{{name}}` in the prompt's `content` and declared in its `arguments`.

## Find work by a value

`search` with `attributes` finds every project and item with a value, and the
work linked to those projects:

```json
{"attributes": {"client-project.billing-code": "ACME-2041"}}
{"attributes": {"client-project.start": {"op": "after", "value": "2026-01-01"}},
 "intent": "launch checklist"}
```

Each result's `matched` says which attribute matched and, when it came through
a project, which project. The tests are `is`, `contains`, `before`, `after`,
`between` (with `from` and `to`), `set` and `not_set`. The list command of each
tool above takes the same filter, and so do `work_list` and `epics`: a work item
is found by its own attributes and by those of its epic.

An attribute you are not shown is one you may not see, or one that does not
exist: the answer is the same for both. Say that you found no such attribute,
and leave it there.
