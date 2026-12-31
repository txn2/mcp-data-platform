# Attributes

Attributes are the facts a deployment records about its work: a billing code, a client contact, a rate, a launch date. An administrator defines them in groups, and an item holds the groups that fit it (#3156, #3157). Epics and work items hold them too (#3711). Work is then found by what it holds: one billing code lists every project with it and everything linked to those projects.

Attributes need a database and nothing else. No configuration turns them on, and nothing is built in.

## Groups and attributes

An administrator defines groups in **Admin > Settings > Attributes**, or with the routes below.

A **group** is a named, ordered set of attributes, such as Client project. It has a description, the kinds of item that can carry it, and a default visibility. A group can be on every project, every epic or every work item, chosen for each (`on_every_project`, `on_every_epic`, `on_every_work_item`). Otherwise it is added to the projects and other items it fits, one by one, and an epic or a work item has it where its project turned it on, below.

An **attribute** belongs to one group. It has a key made from its name when it is created, which never changes; renaming changes only the label. It is addressed as `<group>.<attribute>`, for example `client-project.billing-code`.

| Setting | Means |
|---------|-------|
| Type | What its values are, below. It cannot change once an item holds a value |
| Several | Holds a list of entries. Text, choice, email, phone, link and person attributes can |
| Required | Flagged on an item that has none. Saving is never refused for it, so a group can be added before its values are known |
| Visibility | `readers` or `managers`, below |
| Show in lists | A column of the item lists, of a parent project's sub-project table and of a project's Work list, and a line on the board's cards |
| Retired | Offered nowhere new. Items that hold a value keep it. An attribute or option is retired, never deleted; a group nothing uses can be deleted with all of its own, below |

Before an attribute, a group or an option is created or a group or an attribute is renamed, names that look like one in use are answered with a 409 that lists them. Sending the request again with `new` set saves it.

### Deleting a group

**Delete group** in a group's panel, or `DELETE /api/v1/admin/attribute-groups/{group}`, deletes a group nothing uses with its attributes and their options (#3206). It is gone from the settings page, from **Add attribute group**, from the filters and from `manage_project command=attributes`.

A group is used by every item that has it and every item that holds a value of one of its attributes: a retired attribute's value counts, and so does one an item kept when the group was removed from it. A group marked **On every project** is used only by the projects that hold a value. A delete of a group in use is answered 409 with how many items use it, and changes nothing: "15 items use it: 14 projects have the group, and 1 site it was removed from still holds a value." To clear a value an item kept, add the group to the item again, then remove it and clear its values.

The count and the delete are one transaction. A value being set when the group is deleted is waited for and counted, and one sent after the delete is refused because the group is gone. A project's history keeps the entries that name a deleted group and shows them to the people who manage the project, as an attribute group since deleted. The audit row names the group and holds no value.

### Types

| Type | Accepts |
|------|---------|
| `text` | One line, up to 500 characters |
| `long_text` | Markdown, up to 10,000 characters |
| `whole_number`, `number` | A number, with an optional unit word shown after it |
| `money` | `{"amount": "185.00", "currency": "USD"}` or `"185.00 USD"` |
| `duration` | A length of time as `1h 30m`, `1.5h`, `90m` or `1:30`, up to 999,999 hours. It is kept in whole minutes and shown as `1h 30m`. A number without a unit is refused, and the message names both readings: `2` is 2h or 2m (#3711) |
| `yes_no` | `true` or `false` |
| `date` | `YYYY-MM-DD` |
| `choice` | An option's name, key or one of its aliases |
| `email` | An address |
| `phone` | A number in international form, `+1 415 555 0134`. It is shown as it was typed and matched by its digits |
| `link` | An `https` address |
| `person` | The email address of someone the platform knows |
| `connection` | A connection's name |

Options have **aliases**, other spellings that mean the same one. Merging option A into option B moves every value to B and keeps A's spellings as aliases of B.

A value that holds a credential is refused, naming the attribute: a PEM key, a token, a password assignment, or one of the deployment's stored secret values written as it is or base64-, hex-, URL- or JSON-encoded. Text that names a secret by its placeholder, `{{secret:weather-api}}`, is accepted. A refused value is stored nowhere.

## Who sees and sets values

A `readers` attribute is shown to everyone who can open the item. A `managers` attribute is shown only to the people who manage it. For anyone else it is absent: from the item, from lists and their columns, from the filter menu and from search. A filter on it is refused in the words used for an attribute that does not exist.

| Item | Readers | Set values | Managers |
|------|---------|------------|----------|
| Project | Its team | Members and Leads; managers-only values and the groups themselves, Leads | Leads and administrators |
| Site | The people, personas and project teams it is shared with | Its managers | Its owner, its managers and administrators |
| Application | Everyone signed in | Its owner and administrators | Its owner and administrators |
| Automation | Everyone signed in | Its owner and administrators | Its owner and administrators |
| Asset, collection | Everyone it is shared with | Its owner, its editors and administrators | Its owner, its editors and administrators |
| Resource, resource folder | Everyone who can open it | Everyone who can change it | Everyone who can change it |
| Prompt | Everyone who can open it | The owner of a personal prompt, and administrators | The owner of a personal prompt, and administrators |
| Knowledge page | Everyone who can open it | Everyone who can edit it | Everyone who can edit it |
| Epic, work item | The project's team | Members and Leads; managers-only values, Leads | Leads and administrators |
| Connection, webhook source | Administrators | Administrators | Administrators |

A site's public environment shows its visitors no attributes. Neither does a public link to an asset, and a person of an external persona sees none anywhere. Adding a group or a value opens the item to nobody.

Removing a group from an item keeps its values, and adding the group again shows them. Clearing the values while removing it deletes them.

### Epics and work items

An epic or a work item takes no group of its own (#3711). It has the groups that are on every one of its kind, and those its project turned on for its epics or for its work items. A Lead turns a group on for each of the two under **Details**, or with `PUT /api/v1/portal/projects/{id}/attribute-groups/{group}` and `{"kind": "work_item", "on": true}`. Sub-projects follow the project above them until a Lead there chooses otherwise, and follow it again when that choice is put back to what the one above has. A group that is on every one of its kind cannot be turned off in a project. Turning a group off hides its values there, from every list, filter and search too, and keeps them.

Values are written with the item: in its page, in the forms for a new one, and with `attributes` on the epic and work commands of `manage_project`. A change of a value raises the item's version and is an entry in its history that names the attribute and not the value.

The state, assignee, owner and dates of epics and work items are kept in two built-in groups, **Work item** and **Epic**, that no administrator changes. Epics and work items are knowledge pages underneath, but a group for knowledge pages is on none of them.

### Attributes connected with a logbook

A logbook's fields are attributes too, of the item kind `log_entry`, and are defined with the logbook under **Admin > Settings > Logbooks**, not here (#3712). An administrator can connect a length of time, an amount or a number of projects, epics or work items with a field of a logbook, as its budget: see [Budgets](projects.md#budgets) (#3713). Connecting changes no value. From then on a change of it is recorded in the item's history with its value before and after, shown to those who see the attribute.

## Finding work by a value

Every attribute can be filtered on, except the body of a long text, which is matched by its words. Filters combine: an item matches when it matches all of them, at most 10.

| Test | For |
|------|-----|
| `is` | Every type but long text. Case is ignored, an alias means its option, and a phone number matches however it was typed |
| `contains` | Text, long text, email and link |
| `before`, `after`, `between` | Numbers, money, durations and dates |
| `set`, `not_set` | Every type |

An item matches by the values it holds and by those of a project it is linked to, and a project's values reach its sub-projects' work. A match through a project needs both rules: the reader has to be able to open the item and the project. Each result says which attribute matched and, when it came through a project, which one.

- **All work with a value.** Selecting a value in the portal opens `/attributes/<group>/<attribute>/<value>`: every project and item that holds it, everything linked to those projects, and their epics and work items, by kind.
- **Lists.** The list of every kind takes attribute filters. They are kept in the address. Work items are filtered by their own attributes and by those of their epic, in a project's Work, in its archive and across projects, and the count is of what the list shows.
- **Search.** The portal's search and the `search` tool take the same filters, alone or beside words. Words find attribute values too: searching for `ACME-2041` finds the project with that billing code and its work. Values are matched by words and exact text in the database and are not embedded. Managers-only values are found by a filter and never by words.

An address, a log line and an audit row never spell out an email address, a phone number or a managers-only value. An address names one of those by the id of the stored value.

## For agents

`manage_project command=attributes` lists the groups, their attributes and options. The update command of `manage_project`, `manage_site`, `manage_application`, `manage_script`, `manage_asset`, `manage_resource` and `manage_prompt` takes:

| Parameter | Form |
|-----------|------|
| `attributes` | `{"<group>": {"<attribute>": <value>}}`, as an object or a string of JSON. A value is one entry or an array of them; an entry is the value itself or `{"value": "+1 415 555 0134", "label": "Mobile"}`. `null`, an empty string or an empty array clears it |
| `add_group`, `remove_group` | A group's key |
| `clear_values` | With `remove_group`, deletes the values too |

A change with one bad value changes nothing, whatever else the update carries, and the message names the attribute. Reading an item returns its `attributes`: each group in order with the values the caller can see.

`manage_asset` sets them on an asset (`update`), on up to 500 at once (`asset_ids`) and on a collection (`update_collection`). `manage_resource action=update` sets them on the file `reference` names, or with no `reference` on the folder at `scope` and `path`, and `action=list` of that folder returns them. A folder keeps its attributes when it is moved or renamed, as an application does when it is renamed. An asset, a collection and a file keep their values while they are in Trash, where no list, search or filter shows them. Deleting an item for good deletes its values.

`manage_project` sets them on an epic or a work item with `attributes` in `epic_create`, `epic_update`, `work_create`, `work_update` and each entry of `work_items`, returns them in `work_get`, `work_list` and `epics`, and filters `work_list` and `epics` by them (#3711). It has no `add_group` for these: a Lead turns a group on for the project in the portal.

Knowledge pages, connections and webhook sources have no tool that sets attributes: they are set in the portal and through the routes below. Reading a connection's or a webhook source's attributes reads nothing of its configuration.

List commands and `search` take `attributes` as a filter: `{"client-project.billing-code": "ACME-2041"}`, or a test such as `{"client-project.initial-engagement-date": {"op": "after", "value": "2026-01-01"}}` and `{"op": "between", "from": "2026-01-01", "to": "2026-03-31"}`.

## Routes

| Route | Does |
|-------|------|
| `GET /api/v1/portal/attribute-groups?kind=` | The groups the caller can fill in or filter by |
| `GET`, `PATCH /api/v1/portal/item-attributes?kind=&id=` | One item's attributes; `PATCH` takes `attributes`, `add_group`, `remove_group` and `clear_values`. Sent with the `version` it was read with in `If-Match`, it answers 409 with who saved before when somebody changed the item's attributes since |
| `GET /api/v1/portal/projects/{id}/attribute-groups`, `PUT .../attribute-groups/{group}` | The groups for a project's epics and work items, each with whether it is on, or whether it is on in every project; `PUT` turns one on or off for one `kind`; Lead |
| `POST /api/v1/portal/attribute-values` | The values of up to 500 items of one kind, for list columns |
| `GET /api/v1/portal/attribute-matches?kind=&attr=` | The items of a kind that match and the caller can open, each with how, and how many more there are |
| `GET /api/v1/portal/attribute-work?attr=` | All work with a value; `sub_projects=false` leaves sub-projects out |
| `GET /api/v1/portal/attribute-work/list?attr=` | The same as one list, a page at a time, with epics and work items, the owner of each and the day it changed; `q`, `f.kind`, `sort`, and `each=<n>` for the first of every kind |
| `GET /api/v1/portal/attribute-values-in-use?attribute=` | The values of an attribute that something the caller opens holds, the most used first, each with how many |
| `GET /api/v1/portal/attribute-labels-in-use?attribute=` | The words people wrote beside the entries of an attribute that takes several, such as Mobile, at most 50 |
| `POST /api/v1/portal/attribute-value-id` | The id that names an email address, a phone number or a managers-only value in an address |
| `GET`, `POST /api/v1/admin/attribute-groups`, `PUT`, `DELETE .../{group}` | List, create and change groups, and delete one nothing uses |
| `PUT /api/v1/admin/attribute-groups-order`, `PUT .../{group}/attribute-order` | Set the order of groups, or of a group's attributes |
| `POST .../{group}/attributes`, `PUT .../{group}/attributes/{attribute}` | Create and change an attribute and its options |
| `POST .../{group}/attributes/{attribute}/merge` | Merge one option into another |

`attr` is repeated, one for each filter, as `<group>.<attribute>:<test>:<value>`: `client-project.billing-code:is:ACME-2041`, `client-project.start:between:2026-01-01..2026-03-31`. `GET /api/v1/portal/search` takes it too.

An email address, a phone number or a managers-only value is named by its id, `client-project.email:id:atv_91b2`, or tested only for being `set` or `not_set`. Any other test of one is refused, a range included: its ends would say the value.

Every change is audited with the names of the groups and attributes and never a value.

## Upgrading

Groups that were on every project stay so, and every group and value is as it was. A group for knowledge pages that an earlier release let someone put on the page beneath an epic or a work item is no longer shown there; the stored value stays. The release before this one keeps working beside it, and reads and writes the fields of epics and work items as before. It refuses to save a group or an attribute with a kind or type it does not know.

A client that saves a group with `PUT` sends `on_every_epic` and `on_every_work_item` as it sends `on_every_project`: a flag left out is off.

### From project fields

Migration 000323 turns the project fields of an earlier release into one group, Project details, marked On every project. Each field keeps its name, type, help, options, order, visibility and place in lists, and every project keeps its values. `manage_project` no longer has the `fields` command or argument, and `/api/v1/admin/project-fields` and `/api/v1/portal/project-fields` are gone.
