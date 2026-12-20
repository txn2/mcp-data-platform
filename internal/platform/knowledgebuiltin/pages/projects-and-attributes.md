# Projects and attributes

A project gathers everything made for one piece of work: a brief, knowledge
pages, a Resources folder, a team, and links to the sites, applications,
automations, assets and other items that serve it. Attributes are the facts
recorded about that work, such as a billing code, a client contact or a launch
date. An administrator defines them in groups; nobody types a new one in.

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
2. `manage_project command=get project=<id>` gives the brief, the team, the
   linked work by kind and the attributes. Read the brief before making
   anything. `secrets` names the stored secrets the work uses that you may see,
   with why each is there, and counts the rest. It never holds a value.
3. Link what you make: `command=link` with its `kind` and `item`. A link opens
   the item to nobody; each reader sees the linked items their own access
   allows.

## Say what happened

`manage_project command=timeline project=<id>` lists what happened, newest
first: changes to the project, releases, new versions and each day's runs of the
linked work. Use it for a status update or to find when something changed.

```json
{"command": "timeline", "project": "prj_7c1f", "from": "2026-12-01",
 "to": "2026-12-19", "kinds": ["site", "application"]}
```

Narrow it with `actions`, with `actor` (an email, which also finds what an agent
did for them), or with `include_sub_projects`. While there is a `next_cursor`,
pass it back as `cursor` with the same arguments. It lists only what you can
open, so never say that nothing else happened: say what you can see.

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
tool above takes the same filter.

An attribute you are not shown is one you may not see, or one that does not
exist: the answer is the same for both. Say that you found no such attribute,
and leave it there.
