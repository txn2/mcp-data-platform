# Projects

A project is where a team keeps one piece of work: a page about it, its own knowledge pages, its own Resources folder, a team with roles, and links to the sites, applications, automations, assets, collections, knowledge pages, resource folders, connections, prompts, webhook sources and catalog tables made for it (#2892, #2905, #2996). People work with projects in the portal's **Projects** section. Agents use the `manage_project` tool. Both go through one service, so the two surfaces follow the same rules.

Projects need a database and nothing else. No configuration turns them on.

## The record

A project has a name, a description, a status (`active` or `archived`), and optionally a parent. It also holds the [attributes](attributes.md) an administrator defined for the deployment. When a project is created, the person who creates it becomes its first Lead, and its first knowledge page is made, titled **About** and the project's name, such as "About Harbor Street", with headings to fill in: Goal, Who it is for, Where we are and Decisions (#3590). The title follows when the project is renamed, until a person gives the page a title of their own. `manage_project` and the API call this page `brief`.

Projects can sit inside other projects, at most three levels deep. A move that would put a project inside itself is refused. A project that still has sub-projects cannot be deleted. Projects can also be marked as related to each other, with an optional text for each side that says how it relates to the other, such as Needs and Is needed by, of up to 100 characters. A project's name has at most 120 characters.

## The team and roles

A team is made of people (by email) and personas. Each one has a role:

| Role | Can |
|------|-----|
| Lead | Everything a Member can, plus rename, archive, delete or move the project, change the team, add and remove attribute groups, and set managers-only attributes. Take a page kept elsewhere in Knowledge out of the project |
| Member | Change the description and the attributes every reader sees, link and unlink work (a webhook source only an administrator takes out), relate the project to others, add knowledge pages, and add to the project's Resources |
| Viewer | Read the project, its pages, its Resources, and the linked work they can open. Comment on its pages, epics and work items, and start and answer [topics](../portal/discussions.md), with files that go into the folder of discussions and nowhere else |

The team of a project also covers its sub-projects. For each person, the role comes from the nearest project that names them, so a sub-project can give someone a narrower role than its parent does. A project always keeps at least one Lead the platform can name. Administrators can do everything on every project.

People and personas are added by search in the portal (#2988): the picker lists the people the platform knows and the deployment's personas, marks an external persona as one whose people cannot be on a project, and takes a full email address for someone who has not signed in yet. A persona name the platform does not have is refused when it is added, and a team entry naming a persona that was later removed reads as an unknown persona.

A person of an external persona is never on a project. The service refuses to add an external person to a team, and the project routes, the project knowledge scope and the project Resources folder all refuse an external caller. Being named on a team, including before that person first signs in, gives them no access.

If you are not on a project's team, reading it gets the same answer as reading a project that does not exist: `no project "<id>" that you are on the team of`.

## Linked work

Linking does not copy anything and does not grant access. A Member can link an item only if they can open it themselves, and every reader sees only the linked items they can open. Each kind is checked by its own read rule:

- Assets, collections and prompts: the portal's sharing rules. A prompt is linked by its id, which tells two people's personal prompts of one name apart; a shared prompt linked by its name before personal prompts could be linked still resolves.
- Knowledge pages: the knowledge page store's own scope.
- Applications: readable by everyone signed in.
- Automations: the managed-script store.
- Sites: the owner, administrators, an environment open to anyone, or a share naming the reader's email or persona.
- Connections: the reader's persona. A connection is named by its kind and name, `<kind>/<name>` such as `trino/warehouse` (#2999), since two connections of different kinds may share a name; a link made by the name alone still resolves, to every connection of that name the reader reaches.
- Resources (single files): the file's own library access, checked against the reader's claims.
- Resource folders: the library's visibility.
- Webhook sources (kind `webhook_source`, by name): only an administrator links one (#2996). Once linked, the project's team sees the source's summary (its name, input, whether it is on, the requests it accepted in the last 24 hours, when it last wrote events, and how many compaction windows are failing) and nothing it authenticates with: the summary is read without the source's auth column, so no secret is selected, decrypted or returned. Anyone else, linked or not, sees nothing of a source. `GET /api/v1/portal/project-webhook-sources` lists the sources an administrator can link, and answers an empty list to anyone else.
- Catalog tables (kind `dataset`, by `mcp:dataset:` reference): the catalog's own read rule, the reader's persona reaching the table's connection.
- Secrets (kind `secret`, by the name a placeholder writes, see [Secrets](#secrets)): only an administrator links, unlinks or lists one (#3158). Anyone else is refused in the same words whether or not a secret of that name is stored, and is told of a linked one only as part of the count.

In the portal, work is linked by searching for it by name (#2988): the picker searches every kind the reader can open at once, marks what is already in the project, and links several items in one go. It opens with the items you used last. Each kind is shown as soon as it answers, and a kind that is slow or could not be loaded is named below the list. No identifier is typed or shown.

The Overview shows how the work goes (what is late, blocked and lately closed), **About this project**, and **What belongs to it**: one list of everything linked to the project, under a heading for each kind (#3317). A box finds an item by name, **Kind** shows one kind, and **Include sub-projects** adds what is linked to them. Beside it are the sub-projects, what the work uses, and the secrets.

A link in **About this project**, or in a page opened from it, to a knowledge page, an asset or a resource opens inside the project, with its header and tabs still there. **Back** returns to the page before, and what was opened stands in order above it. A file or an asset opened this way can take the whole screen: choose **Full screen** in its **More** menu. Each page opened is one browser history entry, so the browser's Back does the same. A link to any other portal page opens that page, and its Back returns to the project; a link to another site opens in a new tab.

Taking linked work out of a project asks first, naming the item; for a site it also says what access the team loses. Adding, taking out, and a change of the team can be undone.

Switching tabs on any page with tabs (a project, a site, an application, an automation) replaces the browser history entry instead of adding one, so the browser's Back and the page's own back arrow leave the page for the one the reader came from (#3000). Assets has its Project filter in its filter bar, and **Automations > Schedule** has the same Project filter as the automation list, with **Include sub-projects**.

A resource folder is linked as `<scope>/<scope id>/<path>`, or `global/<path>` for Global, for example `persona/analyst/reports`. A single file is linked by its resource id (kind `resource`).

### Used by this project's work

On the Overview this is the card **Used here but not added** (#3047): each thing the work uses and the project does not link, with what uses it and, for a Member or Lead, **Add**. What the reader cannot open is a count at the foot, with no names.

A project's work uses things the project may not link: the webhook source an automation's webhook handler names, the connection a call handler watches or a script calls, the tables an automation's runs read, an application's webhook source parts and its database connection, and what its scripts use. The platform works this out from what it records (#2996); a site declares nothing it uses. Each connection the work uses is named by its kind and name (#2999): a `platform.query` reaches a Trino connection or an application database, a call handler or a `platform.call` the kind of the tool it names, so a Trino `warehouse` is never listed as an S3 connection of the same name; a connection reached by a computed tool name is listed under every kind of that name. `manage_project get` and `GET /api/v1/portal/projects/{id}/uses` return it as `uses`: `unlinked`, each dependency the project does not link with the work using it, and `hidden`, how many more the reader cannot open. A dependency the reader cannot open is counted and never named, on the dependency list and on each work item (`uses`, `uses_hidden`). The project read itself, `GET /api/v1/portal/projects/{id}`, leaves `uses` out (#3000): the page reads them on their own, so its other parts do not wait for them.

The project read answers in one pass per kind (#3000): each kind's links are read at once, assets, collections, Resources files and automations each in one statement, and every kind at the same time; the reader's connections are listed once per read however many connections it looks up; and the sub-projects and related projects are read from the project's own children and relations. A linked asset or collection that has been deleted is counted as one the reader cannot open, as the portal reads it as gone.

### Secrets

The Overview's **Secrets its work uses** shows the stored secrets the project's work uses, each with why it is there (#3158). Nothing is recorded for this: it is worked out from the links and settings as they stand when it is read.

| Why | Reads as |
|-----|----------|
| A linked application stores it for itself | Stored by the application booking |
| A linked application's variable names it | Used as MAIL_TOKEN in booking/prod |
| It is the client secret of a linked application's sign-in | Client secret of the sign-in for booking/prod |
| The configuration of a connection the project links, or its work uses, names it | Sent by connection warehouse |
| It is allowed on such a connection, and the configuration does not name it | Allowed on connection warehouse |
| An administrator linked it to the project | Linked by an administrator |

What a reader is told depends on who they are:

- An administrator sees every secret by name, with its kind, its reasons, who changed it and when. **Open Secrets** opens **Admin > Secrets** filtered to the project. Only a linked secret can be removed; the others go when the work stops using them.
- The owner of a linked application, and anyone else who may change it, sees that application's own secrets by name, as its Secrets card lists them, and the rest as a count.
- Everyone else on the team sees the count alone.

An application secret that each person stores their own value of is one row, with how many people have stored theirs. Who they are stays on the application's own Secrets card. **Include sub-projects** adds the sub-projects' secrets, each reason saying the sub-project it comes through. A project whose work uses no secret has no section.

No value is read to answer this, so none can be returned. Being related to a project grants nothing: a secret is still sent only where its own allowed connections and personas let it be, and opens only for an administrator, or on the application it belongs to.

**Admin > Secrets** has the **Project** filter, kept in the address. Filtered to a project it lists that project's secrets with the reason beside each, an application's own marked with its application. **No project** lists the stored secrets no active project's work uses. A secret's own page lists the projects it is linked to, with **Add to project**.

`manage_project get` returns the section as `secrets`: `named`, the secrets the caller may see by name with their `reasons`, and `hidden`, how many more there are. `GET /api/v1/portal/projects/{id}/secrets` answers the same.

### Sub-projects

A parent project's Overview lists its sub-projects beside **About this project** (#2987), each with its Leads, when it last changed and how much of its work is late; archived ones are shown on request. A Member or Lead adds a sub-project there. The page's breadcrumb walks every ancestor; an ancestor the reader is not on reads as a project they cannot open, without its name.

**Include sub-projects** on the Overview lists the work linked to the project and to every sub-project, each item with the nearest project that links it. `manage_project command=items include_sub_projects=true` and `GET .../items?include_sub_projects=true` answer the same list.

### Every list, by project

Every list in the portal (Assets, Collections, Sites, Applications, Automations, Knowledge, Prompts, Resources, and the administrator's Connections and Webhooks) can be filtered to a project, its sub-projects included unless switched off, or to the items in no project, and the address carries the filter (`?project=<id>`, `&sub=0`, `?project=none`) (#2990). Each row names the projects it is in, and Applications, Sites and Automations can be grouped by project. Each item's own page lists its projects and offers **Add to project**, which also takes it out of one; the Assets bulk bar and the asset viewer's **Add to…** menu do the same. Each section of a project's Overview links to its list filtered to the project. The Project filter shows, beside each project, how many of the page's items the person can open in it, its sub-projects' included unless switched off (`GET /api/v1/portal/project-counts?kind=`).

An agent filters the same lists with `project` (a project id) and `include_sub_projects` (a boolean, default false) on `manage_asset` (list, list_collections), `manage_script list`, `manage_application list`, `manage_site list` and `manage_prompt list`. The list keeps its own read rule, so only items the caller can open are listed, and a project the caller is not on the team of is refused as `manage_project get` refuses it. A project's own Resources folder is `manage_resource list scope=project scope_id=<id>`, and its pages are `manage_project command=knowledge`.

The filter for items in no project, and a list grouped by project, act on the rows a list has loaded; filtered to a project, a list shows the project's linked items of that kind.

## Knowledge and Resources

A project's knowledge pages are ordinary knowledge pages that also carry the project's id. Only people who can open the project can read them, including through search.

The **Knowledge** tab lists the pages beside the one being read (#3048):

- The page about the project is first, and the project's other pages follow, each under the page it was placed in. A page with pages under it has a chevron that folds them away.
- **From Knowledge** are the knowledge pages linked to the project that are not its own. Only those the reader can open are listed. A Lead sorts them **A to Z** for everyone, or moves and pins one from its menu, and takes one out of the project; whoever added one can take it out again for ten minutes. Each says which pages of Knowledge it stands under, or which other project keeps it. The order is the same for every member of the team (#3145).
- Titles wrap onto as many lines as they need, so pages whose titles share a beginning read apart.
- **Search pages** looks in the titles and the text of both.
- On a phone the list folds into one button that names the page being read.

A link in a page to a knowledge page, an asset or a resource opens where the page was, with the project's header, tabs and page list still there. It works as it does in **About this project** on the Overview. Reloading, or sending someone the address, shows the same page. A Member or Lead can **Edit** one of the project's own pages wherever they reached it, and saving returns to it.

A reference in a page reads as the item's name, on the Knowledge tab, in the Overview's **About this project** and in a page opened from either. One the reader cannot open keeps the words its author gave the link, or reads **an item without access**, and never shows a name or an id. Opening its address says **You cannot open this page, or it no longer exists.**

Each project has a Resources folder of scope `project` (#2989). It is in Resources like any library: **Resources › Projects** lists a folder for each project the reader is on, where folders, preview, upload, move, rename and delete work as in any library, Leads and Members writing and Viewers reading. The project's **Resources** tab is the same Resources browser, opened at that folder. Below it, **Linked files** lists the files and folders linked to the project from other libraries; **Link a file or folder** adds more. **Webhook files** lists the project's webhook sources, and says of each what it keeps, how often, how many files there are and when the last one came. In Resources, **Add to project...** on a file's menu or the selection bar links files to projects without copying them, and a file's details list its projects.

An agent files a project's work there too (#3567). `manage_project get` returns the folder as `resources_folder`, `{"scope": "project", "scope_id": "<project id>", "files": <how many>}`, and both values go as they are into every tool that takes a library: each `manage_resource` action, the `resource` destination of an export, `manage_asset export` and `capture`, a script's `platform.export`, and a site's media or content folder. The person's team role on the project decides, read on every call: Leads and Members write, Viewers read, a role inherited from a parent project counts, and leaving the team stops the next call and any upload link the person issued. Having uploaded a file gives nobody a say in it once their role does not. A project a person cannot open is refused in the words an id that names no project is.

New pages from a project's Knowledge tab ask for a title and, under **Under**, the project page to place it beneath (none places it at the top level), and open in the editor, inside the project; **Edit** on a project page opens the same editor (#2991). When someone else saved the page meanwhile, the writer sees both texts and chooses. **Picture** in the editor adds one to the text: a new file, which is saved in the **pictures** folder of the project's Resources, or one that is there already. Only people who can open the library of a picture see it. Under a page stand the work items and epics that name it in their text. Versions are listed from the page, and going back to one makes a new version from it. A project page is changed and deleted only by the project's Leads and Members (and administrators): a Viewer, who reads it, is refused a save or delete through every knowledge page route, with "this page belongs to a project, whose pages are changed by its Leads and Members". Knowledge filtered to a project lists the project's own pages first. A change to a project or its team takes effect at once on every replica: each replica holds who reaches which project for a few seconds, and a change is announced on the `projects_changed` channel so every replica drops what it held. Its resources have addresses of the form `mcp://project/<project id>/<path>`. When a project is deleted, its pages are soft-deleted. Its Resources stay, and administrators can move them.

## Site access for the team

A site linked to a project can be opened to the project's team (#2910). Someone who manages the site grants it with `manage_site command=grant site=<site> project=<id>`, with `level` `view` (the default) or `manage`, and for a view grant optionally `environments`. The grant follows the team as it stands: a person added to the team reaches the site on their next request, and a person removed loses it. A view grant reaches everyone on the team, Viewers included. A manage grant reaches only the Leads and Members the team names by email; everyone else on the team gets view. A manage grant covers the whole site, so it takes no environments, and only the site's owner (or an administrator) gives one or changes one. External people are never on a team, so a grant never reaches them.

The site must be linked to the project first, and the person granting must be able to open the project. Unlinking the site from the project removes the grant, and deleting the project removes it too. Each grant, change and removal is audited on the site (`manage_site`, `site_access_grant`/`site_access_revoke`) and noted on the project. `manage_site command=revoke site=<site> project=<id>` removes it: any manager of the site removes a view grant, and a manage grant only the owner or an administrator. `manage_site command=get` lists a site's team grants for those who manage it; the team's people are named only to a reader who can open the project.

The portal routes are `GET /api/v1/portal/sites/{site}/team-grants` (the grants and the projects the site is linked to that the caller could grant), `PUT .../team-grants/{project}` with `{level, environments}`, and `DELETE .../team-grants/{project}`.

## Dates

A project's **Dates**, on its Details tab, are the days and ranges its work is planned around, such as a launch, an audit or the weeks an office is closed (#3592). A date has a name of at most 120 characters and a day, or a first and a last day, and can have a note of at most 500 characters and what it is about: an epic, a work item or a page of the project. A last day before the first is refused, naming both. A project holds at most 500 dates.

Members and Leads add, change and delete dates, and everyone on the team reads them. A project also shows the dates of the projects above it, each with the name of the project it is of, to a reader who can open that project. To anyone else there is no sign of them. A date is changed only in its own project.

When the epic, work item or page a date is about is deleted, the date stays without it. Each change of a date is an entry of the project's history and Timeline with its days before and after. Whoever made the change can take it back for ten minutes with **Undo**, while nobody has changed the date again. A name or a note that holds a credential is refused.

An agent reads them with `manage_project command=dates`, and the coming ones in `get`:

```json
{"command": "date_set", "project": "prj_7c1f", "name": "Supplier closed",
 "first": "2027-02-10", "last": "2027-02-20", "link": "WEB-42"}
```

## Timeline

The **Timeline** tab shows what happened in a project and when (#3159): changes to the project itself, comments, and the releases, versions and runs of the work linked to it. It has two views, **Timeline** and **List**, and the page's address keeps the view, the time and the filters, so a reload or a shared link shows the same thing.

**Timeline** is a table with one row for each kind and one column for each day, week or month, or for six hours when a week is shown and there is room. A cell holds how many changes there were and marks failed runs and rollbacks; selecting it lists them below, each with who did it, when, the note written with it and a link to where it happened. Selecting a date looks closer at it, and **Back** goes out again. **7 days**, **30 days**, **90 days**, **All time** and **Custom range** set the time, and the arrows go earlier and later. The arrow keys move between cells.

**List** has the same entries newest first, under the day each happened. An automation's runs are one row a day, which opens to the runs themselves; a run that failed says why when it gave a reason. The versions of one thing that an automation, or one person's assistant, saved on one day are one row with their number, which opens to the versions, the newest 200 of them (#3735). A day starts at midnight where the reader is. A version a person saved themselves is a row of its own. **Copy list** copies the entries as text with links.

Both can be narrowed by kind, person, a word, and to failed runs and rollbacks only. A word is looked for in the whole of a comment. The sub-projects are included, and their entries carry their project's name; **Include sub-projects** turns them off, and the address keeps that (#3735).

| Shown | Where it comes from |
|-------|---------------------|
| Created, renamed, described, archived, moved, related; team changes; work linked and unlinked; attribute groups added and removed, attributes changed | The project's own history, written with the change itself |
| Epics and work items: created, their state, person, epic, day, title and text changed, archived and restored | The history of each |
| Comments and replies on epics, work items and the project's own pages: how each begins, and the pictures and files that came with it | The discussion, read when the entry is shown (#3735) |
| Entries of logbooks: recorded, changed and deleted, with what each holds now | The project's own history and the logbook |
| The project's own pages moved, deleted and restored | The project's own history |
| The project's dates added, changed, deleted and put back | The project's own history (#3592) |
| Site and application releases published, promoted, rolled back, approved and imported | The site's and application's release history |
| Versions of automations, assets, knowledge pages, resources and prompts | Each item's version history |
| Runs, by automation and day | The automation's runs |

An action an agent took names the person it acted for: **agent for dana@example.com**.

How far back it goes:

- A project's own changes are recorded from the upgrade to this version. Before that only its creation shows, taken from the project itself. The project's history is kept for as long as the project is, and does not expire with the audit log.
- Linked work shows all the history it has, including from before it was linked, and the entry says so.
- Runs go back as far as runs are kept (`scripts.run_retention_days`, 365 days by default), which the page says.

### What is planned

While the time shown has planned work or dates in it, the drawing has rows under **Planned** above those under **Activity**, in the same columns (#3594). Each epic and work item is a bar from its start to its due date, and a point when it has a due date alone. Open work that has a start and no due date goes on, and so does an ongoing epic. Closed work without a due date is on the day it started alone. An epic is filled as far as its work is closed, and folds. With more than 40 rows the epics start folded. The project's dates are rows too, and are drawn across the others. Overdue work is red and says **Overdue**, blocked work is amber, and a line marks today. Selecting a bar opens the item, where its dates are changed.

**7 days**, **30 days** and **90 days** go as many days ahead as back while something is planned ahead, and **Custom range** takes days ahead. A project with nothing planned looks as it did.

**Coming up**, above the drawing and the list, has each day from today on which something starts, is due or takes place, the soonest first. It says how many open work items have no dates, of the project and of the sub-projects while they are included, with a link that lists them.

The search looks in references, titles and the names of dates. A person keeps the work they do and the epics they own, and leaves the dates out. A kind other than work leaves everything planned out. A date of a project above is shown, and counted in how far the time goes ahead, only to a reader who can open that project.

### Who sees what

Each entry is checked when it is read, with the same rule that decides whether the reader can open the item.

- Work the reader cannot open adds nothing: no entry, no number in a circle, no run bar, and no choice in a filter.
- Unlinking an item, or deleting it, takes its own entries away. The project keeps **Unlinked acme-preview**, with the name only for a reader who can still open the item; anyone else reads **Unlinked a site**. A linked secret's name shows only to an administrator.
- A site's or application's environments show to the readers who can open them, as on its own page. An item's earlier versions show to those who can open its version history.
- A change to a managers-only attribute shows to Leads and administrators. An attribute entry names the attribute and never its value.
- A run row counts runs and says whether they failed. It never holds a run's input, parameters or output.
- A comment shows to those who read the discussion it is in: somebody without **Feedback** in the portal gets no entry, no number and no choice in a filter for any, and a person of an external persona those of shared discussions only. It is how the comment begins now, so an edit changes the entry and a deleted comment has none. A file that came with it is named to those who can open the file.
- What an entry of a logbook holds is what the logbook shows the reader: a field for Leads only is left out for everyone else, by their role in the entry's own project, and a search does not find it. A deleted entry's rows say no values.
- An automation is named, with a link, to those who can open it, and is **An automation** to anyone else.

An agent reads the same entries with `manage_project command=timeline`:

```json
{"command": "timeline", "project": "prj_7c1f", "from": "2026-12-01",
 "kinds": ["site", "application"], "limit": 50}
```

The answer holds `entries`, newest first, and `next_cursor` while there are more. A comment is in `comment`, with its `id`, who wrote it (`by`), how it begins (`text`), whether it is a `reply`, and the `files` the caller can open; its `summary` says only where it is, so what somebody wrote is never part of the platform's own words. An entry of a logbook has its values in `summary` and its note in `note`. Every version is an entry of its own here, with `automation` when one saved it. Sub-projects are left out unless `include_sub_projects` is set. Pass it back as `cursor` with the same arguments. Entries made while reading do not shift the pages. `runs_kept_days` says how long runs are kept.

With a `to` after today the answer starts with what is planned: the open work and the dates that start, are due or end from today up to `to`, the furthest first, each with `planned: true`, its days in `summary` and, in `at`, the first of its days in that time. What began before and ends after it has no such day and is left out. Narrowing by an action, or by kinds without `project`, leaves them out. An overdue item is not among them; `work_list late=true` answers those.

## Attributes

A project holds attribute groups an administrator defined, such as Client project with its billing code, contact and rate (#3156). A group marked On every project is on all of them. A Lead adds the others to the projects they fit, on the Details tab or with `manage_project command=update add_group=<group>`, and removes them again. Members set the values every reader sees. Managers-only values are set by Leads and administrators, and only they see them.

The Projects list and a parent's sub-project table show the attributes marked Show in lists as columns, and filter and sort on them. Selecting a value lists all work with it: every project that holds it and everything linked to those projects.

Epics and work items have attributes too (#3711): the groups an administrator put on every one, and those a Lead turned on for this project under **Details**. Sub-projects follow unless a Lead there changes it.

[Attributes](attributes.md) covers the types, who sees what, filters, search and the routes.

## Work

A project holds its work as epics and work items (#3259). An epic belongs to one project and holds work items; there is no third level, and a checklist in an item's text covers smaller steps.

- **An epic** has a title, a text, an owner and a discussion. It is dated, with a due date and an optional start date, open or closed, or ongoing, active or archived and never closed. A dated epic closes only when no open work is left in it, or when the same change moves its open work to another epic, and it is at risk while it holds an open item due after it. An epic can name the sub-project it led to, whose work does not count in its progress.
- **A work item** has a title, a text, a state, one assignee, an optional start and due date and a discussion. The states are Backlog, To Do (`todo`), Blocked and Closed in every project; `doing`, a state before #3575, is refused naming the four, and items that were in it are at the top of To Do. Blocked needs a reason, a line of text or another work item of the project; Closed needs an outcome, done or dropped. Late is worked out from the due date and never set.
- **The start date** (#3591) is the day work is planned to begin. It is set by a person or an assistant, never worked out from anything else, and it is on or before the due date: a change of either that breaks this is refused naming both. It is checked against the dates the item has at that moment, not those it was read with. A server of an earlier release, which knows no start date, can still set a due date before the start; such an item can be closed, renamed and assigned, and either date changed to a right pair. It can be set without a due date, and an ongoing epic has a start alone. `start` and `due` sent together are one change, one entry of the history (`work_dates` or `epic_dates`, each value as `start/due`) and one Undo. Late is decided by the due date alone. Work of an earlier release has no start date.
- **Every project starts with "Ongoing work"**, an ongoing epic. Existing projects got one on upgrade, and a project always keeps one active ongoing epic. A new item goes in it when no epic is named. A Member adds more ongoing epics with `ongoing` on the Work page or `epic_create`; each has no due date and is never closed.
- **References.** A project has a short key, suggested from its name, that a Lead changes on the Details tab or with `set_key`; each epic and work item has a number in it, as `WEB-42`. Two projects may share a key, since refusing a taken one would tell someone that a project they cannot see exists; a reference that fits items in two projects the reader opens lists both and asks for the project.

Each epic and work item is a knowledge page the project owns, so its text keeps versions and its discussion is the page's threads. A picture of Resources stands in the text as an image whose address is `mcp:resource:<id>`, as in a comment (#3755): a reference and never an address, so it is given only to a reader who may open the file, and anyone else reads the name. State, assignee, owner and dates are values in two built-in attribute groups, Work item and Epic, which no administrator can rename, change, reorder or delete; they change only through the epic or the item. Work pages are left out of the Knowledge lists, of knowledge search and of the pages offered for an insight.

**The board.** Its columns are the states, and a card keeps its place in its column: a new item goes to the end, a card dropped before or after another (`before`, `after`) or given a `rank` stays there, and a card moved to another column goes to its end. Closed shows the items closed in the last 14 days; the board says how many older closed items there are (`closed_hidden`), shown with `closed=all`, and how many of its items the filters leave out (`hidden`).

**The archive** (#3575). A Lead archives work items that are Closed or in Backlog, one, several, or every one closed before a date, and restores them. A To Do or Blocked item is refused by name, since it is still work in hand; in a list of several the others are archived. Archived is a mark and not a state: the item keeps its state, outcome, epic, reference, text, discussion and history, with `archived_at` and `archived_by`. It is out of the board, the lists, My work, the open counts and searches that do not ask for it, and its reference still opens it. Until it is restored its text, properties and discussion are only read, and a change is refused (409 on the routes) saying to restore it first. A closed item still counts in its dated epic's progress; one archived from Backlog counts nowhere and does not keep an epic from closing. An item blocked by an archived one still names it, with `archived` on `blocked_by`. A restored item goes to the end of the column it was in; one archived from Backlog is refused while its epic is closed or archived. Everyone who opens the project reads and searches the archive. Archiving and restoring are entries in the item's `history` and on the Timeline.

**Changes made at once.** Every change to an item or epic raises its `version`. A change sent with `base_version` older than the current one is refused, on the route with 409, saying who changed it since and how: "The item has changed since you opened the board: sam@example.com moved it to Blocked." A change sent without `base_version` is not checked.

A change of state, assignee, owner, start or due date, epic, title or description is recorded with its value before and after, who made it and whether an agent did. A change of an attribute is recorded with the attribute's name and without its value, and someone who may not see the attribute is not shown the entry. An item answers its changes as `history`, which its discussion shows between the replies, and each is an entry on the Timeline.

Viewers read the board, the items and their discussion and write in it; Members and Leads change work. Everyone who opens an item resolves and reopens a comment on it, its author changes it, and its author, a Lead and an administrator delete it (#3596). Only a person who can open the project is assigned an item or owns an epic, judged as that person, and the refusal is the same for an address with no account. Whoever is given a work item by somebody else is [told so](notifications.md#work-given-to-a-person) (#3756). A title, text or reason holding a credential is refused. An item assigned to someone since taken off the team stays on the board, marked, and the project's standing lists it for its Leads.

**Files in a discussion** (#3595). A comment on an epic, a work item or another page of a project carries files as references to resources, never as a link that works without the reader's own access. They are in the project's Resources under `discussions/<reference>` (`discussions/web-42`; for another page its title), and each is read by the project library's rule on every read, so a person who left the project gets nothing by the file's id, its reference, the discussion or search. The upload is `POST /api/v1/resources` with `discussion=<page id>` before the file, under the limits and type rules of every upload; the [file scanner](file-scanning.md) checks it when one is set, and one it refuses answers 422 and is not kept. A file no comment was posted with is removed by the daily sweep once it is a day old. `GET /api/v1/portal/threads/of-page/files?knowledge_page_id=<id>` lists what is attached to an item, and `GET` and `PUT .../of-page/following` read who follows it and set the caller's own choice.

**Work across projects** (#3709). The portal's Work page has the work of every project the reader opens: My work, what is assigned to them; Summary, the counts by person and by project; and All work, filtered and grouped, where several items of different projects are changed in one step, each allowed by the role in its own project. The number in the bar is the reader's items that are late or due today. **Standing** says how a project or one epic stands in one answer: the totals, what is late, blocked and lately closed, each epic with its progress, and the work due after its epic.

**Search.** `search` finds a project the caller can open by its name, its purpose or its key (#3588), and an archived one is left out. The portal's search finds epics and work items with everything else. For an agent, `search` with `sources: ["work"]` finds epics and work items of the projects the caller is on by title, text, reference and what was said in their discussion, each hit showing its state, assignee and project. A search that does not name the source leaves work out. Archived work items are left out unless `archived` is true, and then each says `archived: true` (#3575).

Every list, count and search is limited in its query to the projects the reader opens now, and a reference to work the reader cannot open answers the same as one that does not exist.

## Logbooks

A logbook holds what people record repeatedly on a project, an epic or a work item, such as time or expenses (#3712). An administrator defines it under **Admin > Settings > Logbooks** or with the routes below: a name, the fields of an entry, whether it is on every project or where a Lead turns it on, and who records for somebody else (`others`, `leads` or `members`). A field is an attribute with the types, options, required flag, visibility and retiring of [Attributes](attributes.md), kept under the item kind `log_entry`. A deployment that defines no logbook shows nothing of this. [Logbooks and reports](../portal/logs.md) describes the pages. The commands, fields, routes and tables keep the name `log`.

An **entry** has a day, a person, a note and the values of the logbook's fields. The day is today in `portal.timezone` when none is given, and at most tomorrow. An entry on an epic or a work item also counts in the epic, the project and the projects above it, worked out on every read.

- **Who writes.** Members record for themselves, and for others where the logbook lets them; Leads record for anyone on the team. A person changes and deletes their own entries, and a Lead anyone's. Nobody does in an archived project or on an archived item. A Viewer reads.
- **Who reads.** Whoever opens the project now. A field for Leads only is absent for anyone else, and is in a total or a report only for someone who leads every project whose entries are in it. An item in a project the reader cannot open answers as one that does not exist, and a total says nothing of it.
- **The same entry twice.** An entry equal to one there (logbook, item, person, day and values) is not recorded unless `again` is set, and comes back in `existing`. An entry with a `key`, its name in the system it comes from, is recorded once in its logbook however often it is sent, on any replica, and comes back in `existing` after the first time.
- **All or none.** A call records up to 50 entries, and one that is refused refuses all of them, naming its place in the list.
- **History.** A change and a delete keep the values before and after (`/log-entries/{id}/history`), and the project's history and Timeline say that an entry was added, changed or removed. The Timeline says with it what the entry holds now, as far as its reader may read it. An entry moved to another item is removed from the one and added to the other. A deleted entry can be put back for 10 minutes.
- **A credential** in a note or a value is refused. Notes and values are in no log line and no audit row; an audit row names the logbook and the fields that were filled in.

Turning a logbook off in a project stops new entries there. What was recorded stays visible and counted.

### Closed days

A Lead closes the days of a logbook on a project up to and with one (#3737), under **Details > Logbooks**, with `log_close` or with `PUT /api/v1/portal/projects/{id}/logs/{log}/closed`. It covers the project, its epics and work items, and every project below it: the latest day of the project and the ones above it counts. No entry of a closed day is added, changed, deleted or put back, and none is moved there, from the portal, a tool, a script or an import by `key`. The refusal is a 400 that names the day and who closed it.

`GET .../closed?up_to=` answers what a close would cover: `entries`, their `totals`, and `more` when there are entries in sub-projects the Lead cannot open, without saying how many. The close sends that number back as `expected`. When the number is another by then, nothing is closed and the 409 has the new number in `entries`. Closing up to an earlier day than before opens the days after it. A close and an entry saved at the same moment wait for each other, so an entry is either counted in the number or refused.

A project that moves out of one whose days are closed keeps them as its own, when the project it goes to is not closed as far. Work keeps its project, so its entries stay closed. A Lead opens the days again with `log_open` or `DELETE .../closed`. The project's history and Timeline record both.

`closed` says up to which day and by whom: in `logs`, `/logged` and `/projects/{id}/logs`. An entry of a closed day has `closed: true` and no `can_change`. A report has `closed` with its `period`: the `whole` of the days it shows is closed, a `part` of them or `none`, and `up_to`, the last day that is closed in every project of it.

### Budgets

A logbook's `budget` connects one of its fields that adds up with an attribute of the same kind, a length of time, money or a number: `{"field": "hours", "attribute": "planning.budget"}` (#3713). A project, an epic or a work item with a value in that attribute then answers `budget` with what there is, `used`, `left` or `over`, and `percent`; an epic also has `given_out`, the budgets of its work items added up. It is compared with everything recorded at or below the item. Entries in another currency than the budget's are left out. Nothing is refused for being over. Someone who may not see the attribute is given none of it, and a project's budget is left out for someone who may not read the entries of one of its sub-projects. A change of a connected attribute is in the item's history with its value before and after, for those who see the attribute.

`tell` in the logbook's `budget` is the percentages at which people are told (#3738), `[80, 100]` for a new one and for each that was there before; `[]` tells nobody. An entry added, changed, deleted or put back, another value of the budget, and work or a project that moves are written to `project_budget_changes` by a trigger, in the transaction of the change, so a platform that stops loses none. A loop on every replica looks at each item, its epic, its project and the projects above it about ten seconds after the last change, or ten minutes after the first when changes go on, and tells the people of each budget: the Leads of the project, or of the nearest project above that names one, with the assignee of the work item or the owner of the epic. The notice, and in `project_budget_told` the percentage each person was told of, are written in one transaction, so two replicas tell once. Another budget, or a total below the percentage, takes it back.

A notice is made from what its reader opens and reads: somebody who does not open the item, or may not read the attribute or the field, gets none. The same is asked again when an email goes out, and whenever the Inbox is listed, counted or searched. The audit log has `tell_budget` with the logbook, the attribute, the item, the percentage and how many people were told, and no figure. The notice calls it a goal where the attribute's name has the word goal or target.

### What a project starts

A Lead adds an automation that runs for what happens in the project: an item becomes Blocked, a date changes, an entry is added, a budget reaches its percentage (#3740). See [Running one for what happens in a project](../scripts/running.md#running-one-for-what-happens-in-a-project). It is added on the automation, or with `manage_script command=handler_set kind=project`. The project's **Details** list what it starts for everybody who opens it: the automation, whose it is, what it runs for, its last run, what started no run and why, and why a handler stopped. `GET /api/v1/portal/projects/{id}/handlers` answers the same.

What changed is written to `project_handler_events` in the statement that writes it to the project's history, for each handler that runs for it, and taken from there by a loop on every replica, which starts one run for a call. A project no automation runs for costs a change one look at the handlers.

### Reports

A report adds up one field of a logbook, or counts its entries, by rows and columns (#3714): `person`, `project`, `epic`, `work_item`, `month`, `field:<key>` for a choice or yes or no field of the logbook, or `attribute:<group>.<key>` for a choice, yes or no, text or person attribute of the item, else of its epic, else of its project. It covers the entries of the projects the reader opens, or of one project and those below it, between two days. Every figure has its `count`, and the entries behind it are listed by its `row` and `column`. Amounts in more than one currency are answered 400 with the `currencies`, and `currency` picks one; the entries in others are then left out of the figures, the lists and the file. A report of more than 2,000 rows or 200 columns is refused. A field, an attribute or a project the reader may not see is refused in the words for one that does not exist, with 404 and `missing`, which of the choices it is: `log`, `show`, `rows`, `columns` or `project`.

The CSV has a line for each entry, the first day first, with the values as text and, for a length of time, the minutes in a column of their own. Text that a spreadsheet would run as a formula is written as text.

`log=work_items` reports over work items in place of a log (#3739); no log has a key with an underscore. `states` is `open` (when left out), `closed` or `any`, and `from` and `to` are days of creation, or of closing with `states=closed`, in the time zone `tz`. `show` is `count` or `<group>.<key>`, a number, an amount or a length of time of the item. Rows and columns are `person`, `project`, `epic`, `state`, `created_week`, `created_month`, `closed_week`, `closed_month`, `attribute:<group>.<key>` of the item or `project:<group>.<key>` of its project, for a choice or a yes or no. The statement is that of `/work/list`, so a figure is the total of the list with the same filters, and `/log-report/entries` answers the `items` behind it. A report over 50,000 work items is held to 2 seconds by a test.

A saved report (#3739) holds a `name` and its `look`: `log`, `show`, `rows`, `columns`, `dates` (`week`, `month`, `last` or `all`), `project`, `currency` and `states`. Any other key is refused, so no figure is stored; each reader's are worked out on each read. `shared` is empty for nobody else, `project` or `everyone`. Sharing follows the rules of dashboards and of linked items: the caller's persona may share (`allow_sharing`), and sharing with a project takes Member or Lead on it. A reader has their own reports, those shared with everyone and those shared with a project they are on the team of now. `shared_with` names the project to them alone. Only its owner changes or deletes a report, and an administrator deletes a shared one; anybody else is answered 404 for a report they do not have and 403 for one they do. A name is unique per person, one line of at most 100 characters, and refused when it holds a credential. A person has at most 50.

## The tool

`manage_project` does everything with a project that the portal does (#3742), 64 commands in one tool. A command that writes a comment, deletes a page or turns a logbook on sends the request a person's browser sends, as the caller, so who may do it, who is told and the words of a refusal are the portal's. `command=help` lists the areas with their commands, and with `about`, a command or an area, answers that one alone: its arguments, who may use it and an example. Every route of the portal under projects, work, logbooks and reports is in `test/structure/testdata/project_routes.tsv` with the command that does the same or the reason there is none, and a route that is in neither fails `make verify`.

Its answers carry `portal_url`, the address on the deployment's portal (`portal.public_base_url`) a person opens the project or page at: `create`, `get` and `update` give the project's, `add_page`, `read_page`, `update_page` and `knowledge` each page's, which opens inside its project (`/portal/projects/<id>/knowledge/<page>`). `fetch` of a knowledge page and a knowledge page's search hit answer the same `portal_url` (#3143). With no `public_base_url` the field is left out.

| Command | Does |
|---------|------|
| `help` | The areas with their commands, or with `about` one command or area: arguments, who may use it, an example (#3742) |
| `list` | The projects you are on the team of (`query`, `status`: `active`, `archived` or `any` for both; `update` takes only `active` or `archived`, #3144), narrowed by `attributes` such as `{"client-project.billing-code": "ACME-2041"}` |
| `get` | One project with its role, attributes, team, sub-projects, related projects, `brief` (its first page), linked work, `uses` and `secrets` (`named`, the stored secrets the caller may see by name with why each is there, and `hidden`, how many more), and `resources_folder`, the `scope` and `scope_id` its files go in and how many `files` are there |
| `create` | `name`, `description`, `parent`, `attributes` |
| `update` | `name`, `description`, `status`, `parent` (empty moves it to the top), `attributes`, `add_group`, `remove_group` with `clear_values` |
| `delete` | Deletes a project with no sub-projects |
| `set_member`, `remove_member` | `email` or `persona`, with `role` |
| `items` | Linked work, narrowed by `kind` and `query`; `include_sub_projects` adds the sub-projects' work, each item under the nearest project linking it |
| `link`, `unlink` | `kind` and `item`, or `items`, a list of `{kind, item}` (at most 200) applied in one call that answers `applied` and `skipped`, each skipped item with its reason (#3002); kinds include `webhook_source` and `secret` (administrators only) and `dataset`. An automation may be named by its id, its `mcp:script:` reference or its exact name (a name two owners share is refused naming them); a resource folder by `<scope>/<scope id>/<path>`, or by its plain path with `scope` and `scope_id` |
| `relate`, `unrelate` | `other`, with an optional `label`, and `label_other`, the text on the other project's side |
| `knowledge`, `read_page`, `add_page` | The project's pages (`page`, `title`, `body`). For `add_page`, `page` is the page to place the new one under, which has to be one of the project's own (#3048) |
| `update_page` | Writes the next version of one of the project's pages, the first page when `page` is omitted (#3128): the whole `body`, or `edits` anchored in the current text in the grammar `manage_asset` `patch` takes (every edit resolves or nothing is written), with an optional `base_version` from `read_page` that refuses a page saved since. Whoever may add a page may edit one (Members and Leads); the answer is the page with its new version, and the portal's Knowledge tab shows the version and who wrote it |
| `page_move` | Puts a page, with the pages under it, under `parent` or at the top with an empty `parent`; `before` names the page it stands before (#3742); Members and Leads |
| `page_remove` | Deletes a page (#3742). The pages under it move one level up, or are deleted too with `with_below`; Members and Leads |
| `page_versions` | Who saved each version of a page and when, or with `version` the text of one (#3742) |
| `attributes` | The attribute groups an administrator defined, with their attributes and options |
| `group_on`, `group_off` | Puts the attribute group `group` on every work item or every epic (`kind`: `work_item` or `epic`) of a project, and of the projects below it that did not choose, or takes it off and keeps the values (#3742); Lead |
| `projects_of` | The projects that link one `kind` and `item` |
| `dates` | The project's days and ranges by day, with those of the projects above it that the caller opens (#3592). `get` answers the coming ones in `dates` |
| `date_set` | Adds a date (`name`, `first`, and optionally `last`, `note`, `link`), or with `date` changes one: what is left out stays, and an empty `last`, `note` or `link` clears it. `base_version` refuses a date changed since. A date the caller deleted in the last ten minutes is put back with the change, and stays deleted when the change is refused; Members and Leads |
| `date_remove` | Deletes a date; Members and Leads |
| `timeline` | What happened in the project, newest first, a page at a time: `from` and `to` (days in UTC, or times), `kinds` and `actions` (a list, or the list as a string of JSON), `actor` (a person's email, which also finds what an agent did for them), `include_sub_projects`, `limit` (50, at most 200) and `cursor` (#3159). The action `commented` finds comments (#3735). A `to` ahead adds what is planned, with `planned: true` (#3594) |
| `epics` | A project's epics with how their work stands and their attributes; `open` leaves out closed and archived ones (#3259), and `attributes` is a filter (#3711) |
| `epic_create`, `epic_update` | `title`, `text` in Markdown, where a picture is an image whose address is `mcp:resource:<id>` (#3755), `owner`, `start`, `due`, `attributes`; `epic_create` takes `ongoing` for an epic with no due date that is never closed; `epic_update` takes `ref`, `base_version`, `epic_status` (`open`, `closed`, `active`, `archived`) and `sub_project` |
| `work_list` | Work items of `project`, or of every project you can open when none is named (#3709), a page of `limit` from `offset` with the `total`: 200 in a project, 50 across projects, at most 200. Narrowed by `projects` in place of `project`, `include_sub_projects`, `epic`, `states`, `assignee` (an email, `me` or `none`) or `assignees`, `late`, `due_when` (`late`, `today`, `7d`, `30d`, `none`, or `undated` for open work with no start date either), `attributes` (a filter by the item's attributes and its epic's, #3711) and `query` (title, text, discussion, reference, or the name of the project or epic). `states`, `assignees` and `projects` are each a list, the list as a string of JSON, or one. `archived=true` lists archived items only, newest archived first |
| `work_counts` | How many work items each person has, with one row for unassigned work, or with `by=project` each project (#3709): `open` (`backlog`, `todo` and `blocked` together), each state, `late`, and `closed` in the last `closed_days` (14), with the `total` of all rows. Takes the filters of `work_list` |
| `work_get` | One epic or work item by `ref` (`WEB-42` or its id), with its `history` and `comments`: how many it has, how many are open, and what the last three say (#3742). A `ref` that fits items in two projects is answered with both |
| `work_create`, `work_update` | `title`, `text`, `epic`, `state`, `assignee`, `start`, `due`, `blocked_reason`, `blocked_by`, `outcome`, `attributes`; `work_update` takes `ref`, `base_version` (a change made since is refused, naming who made it), `rank`, or `before` or `after` another item, and `epic` moves the item to another epic of its project. `work_items` (a list, or the list as a string of JSON, at most 50) creates or changes several in one call and answers each result or its reason |
| `work_archive`, `work_restore` | Archive Closed or Backlog items, or return archived ones to the end of their column (#3575): `ref`, or `work_items`, a list of `{"ref"}` (at most 50) that answers each item or why it was refused; Lead. `work_archive` with `project` and `closed_before`, a day, archives every item closed before it (#3742) |
| `standing` | How a project, or the epic `ref` or `epic` names, stands (#3261) |
| `my_work` | The open work assigned to you across your projects, in groups: late, due this week, blocked, to do and backlog, and `mentions`, the comments that name you and that you have not answered; `mentions.unread` says that they could not be read (#3742) |
| `comments` | The comments on `ref`, or on the page `page` of `project`, the one written in last first, each with its replies, reactions, attachments and whether it is resolved; `open` leaves out the resolved ones. 20 a call, at most 50, from `offset`, with `total` and how many are `open` (#3742) |
| `comment_add` | Writes a comment on `ref` or a page, or with `reply_to` a reply: `body` in Markdown, at most 20,000 characters, and `attachments`, a list of `mcp:resource:<id>`. `@omar@example.com` in the text names a person, who is told once. The answer is the comment with its replies; when it was saved and only reading it again failed, it is `saved` and `unread` with the id, here and for `comment_resolve` and `comment_reopen`, and the call is not to be repeated (#3742) |
| `comment_update`, `comment_remove` | Changes the text of your own `comment`, with `base_version` refusing a change made since, or deletes it; a Lead deletes anyone's (#3742) |
| `comment_resolve`, `comment_reopen` | Marks a `comment` with its replies resolved, or opens it again; whoever opens the project (#3742) |
| `follow`, `unfollow` | Whether you are told of new comments on `ref` or a page (#3742) |
| `set_key` | The project's work key (`key`, 1 to 10 capital letters and digits); Lead |
| `logs` | The logbooks with their fields (#3712), and with `ref` or `project` what is recorded there, the budget it is compared with, and what you may record |
| `log_add` | Records an entry: `log`, `ref` or `project`, `values` by the field's key (an object, or the object as a string of JSON), and optionally `day`, `person`, `note`, `key` and `again`. `entries` (a list, or the list as a string of JSON, at most 50) records several, all or none; what an entry leaves out is the call's own. Answers the entries and the new totals |
| `log_update`, `log_remove` | Changes or deletes the entry `entry`. `log_update` keeps what is left out, `null` clears a value, and `base_version` refuses a change made since. `ref` moves the entry to that epic or work item, or with the project's id to the project itself; `project` alone moves only an entry of another project |
| `log_restore` | Puts back an entry you deleted, for ten minutes (#3742) |
| `log_history` | What was changed on `entry`, or on the entries of a project, by whom and when (#3742) |
| `log_on`, `log_off` | Turns the logbook `log` on for a project and the ones below it that did not choose, or off: it takes no more entries there, and those it has stay and count (#3742); Lead |
| `log_close`, `log_open` | A Lead closes the days of `log` on `project` up to and with `day`, or opens them all again (#3737). `log_close` without `expected` closes nothing: it answers how many entries it covers and what they add up to. Sent again with that number as `expected`, it closes |
| `log_list` | Entries with their totals: of `ref`, `project`, or every project you can open, narrowed by `log`, `person` (`me` for yours), `from` and `to`, a page of `limit` from `offset` |
| `report` | Adds up a logbook (#3714), or work items with `log=work_items` and `report_states` (#3739): `log`, `show` (a field, or `count`), `rows`, `columns`, `from`, `to`, `project` and `currency`. With `row` or `column` it lists the entries or items a figure counts. `saved`, a name or an id, opens a saved report; what the call names takes the place of what it holds, and `none` leaves a choice out |
| `reports` | The saved reports you can open, with who saved each, who else can open it and its address (#3739) |
| `report_save` | Saves a report: `name`, the choices of `report`, `dates`, and `shared` (`nobody`, `project` with `shared_with`, or `everyone`). With `saved` it changes, renames or shares your own, and what the call leaves out stays. When two reports have the name, yours is taken, and otherwise the refusal lists their ids |
| `report_remove` | Deletes the report `saved`: your own, or as an administrator a shared one |

## Portal routes

| Route | Does |
|-------|------|
| `GET`, `POST /api/v1/portal/projects` | List or create projects |
| `GET`, `PATCH`, `DELETE /api/v1/portal/projects/{id}` | Read, change or delete one project |
| `PUT`, `DELETE /api/v1/portal/projects/{id}/members` | Add or change a team member, or remove one |
| `GET /api/v1/portal/projects/{id}/items` | Linked work; `include_sub_projects=true` adds the sub-projects' work |
| `GET /api/v1/portal/projects/{id}/uses` | What the project's work uses that it does not link, read apart from the project (#3000) |
| `GET /api/v1/portal/projects/{id}/secrets` | The stored secrets the project's work uses, `named` and `hidden`, with no value; `include_sub_projects=true` adds the sub-projects' (#3158) |
| `GET`, `POST /api/v1/portal/projects/{id}/dates` | The project's dates with those of the projects above it that the caller opens (`dates`, `can_write`), and adding one from `name`, `first`, `last`, `note` and `link` (#3592) |
| `PATCH`, `DELETE /api/v1/portal/projects/{id}/dates/{date}` | Changes what the body holds of a date, refused with 409 when `base_version` is older than the date, and deletes one. Both answer an `undo` |
| `GET /api/v1/portal/projects/{id}/timeline` | A page of the project's timeline (#3159): `from`, `to`, `kinds` and `actions` (separated by commas), `actor`, `include_sub_projects`, `limit`, `cursor`, and `tz`, the time zone days are cut in |
| `GET /api/v1/portal/projects/{id}/timeline/marks` | What the Timeline view draws of a range: how many changes of each kind stand where, each day's runs, and when runs failed |
| `GET /api/v1/portal/projects/{id}/timeline/runs` | One automation's runs between `from` and `to` (`automation`), at most 500 |
| `GET /api/v1/portal/projects/{id}/timeline/filters` | The kinds, actions and people of the entries the caller sees |
| `GET /api/v1/portal/projects/{id}/timeline/table`, `.../lines`, `.../offered` | What the Timeline tab shows: how many changes of each kind there were in each piece of time, the entries as sentences, and what the filters offer. `include_sub_projects` is off unless it is `true` |
| `GET /api/v1/portal/projects/{id}/timeline/planned` | The epics and work items with a start or a due date between `from` and `to`, the project's dates and those of the projects above it, and how many open work items have no dates (#3594). It takes the filters of `.../lines` |
| `GET /api/v1/portal/projects/list`, `.../projects/{id}/work/list`, `/api/v1/portal/work/list` | The projects, a project's work items and those of every project, a page at a time with search, filters and counts. The lists of work items take `attr`, as [Attributes](attributes.md#routes) writes it (#3711). `/work/list` also takes `group` (`person`, `project`, `state` or `due`), which answers each heading with its count in `groups`, `sub_projects=true` for the projects below the chosen ones, and `closed_in`, which leaves out what was closed longer ago (#3709). `sort=-opened` on the list of projects puts the ones the caller opened last first and the ones they never opened after them |
| `POST /api/v1/portal/projects/{id}/items/take-out` | Takes an item out of the project; its `undo` puts it back for 10 minutes |
| `POST /api/v1/portal/projects/{id}/work/bulk` | Changes the state, person, epic or day of several epics and work items |
| `GET`, `POST /api/v1/portal/projects/{id}/pages...` | The project's pages with their order and versions: list, add, save, move, delete |
| `GET`, `POST /api/v1/portal/projects/{id}/work` | The Work tab's board (`epic`, `state` repeated, `assignee`, `late`, `q`, `attr` repeated, `closed=all`), polled every 15 seconds, with open work in column order and what closed in the last 14 days, `closed_hidden` and `hidden`; or a new work item (#3259) |
| `GET`, `PATCH /api/v1/portal/projects/{id}/work/{ref}` | One epic or work item with its history, or a change to it (`rank`, `before`, `after`; a `base_version` that is no longer current answers 409 saying who changed it) |
| `GET`, `POST /api/v1/portal/projects/{id}/epics` | The project's epics (`open=true` for open ones), or a new epic, dated or `ongoing` |
| `GET`, `POST /api/v1/portal/projects/{id}/work-archive` | A page of the project's archived work items (#3575), with `total` and `can_archive`: `q`, `epic`, `assignee`, `outcome` (`done`, `dropped` or `backlog`), `closed_from`, `closed_to`, `archived_from`, `archived_to` (days in UTC, both ends in), `attr`, `sort` (`archived`, `closed`, `reference` or `title`), `order` (`desc` when left out), `limit` (50, at most 200) and `offset`; or archives `{"refs": [...]}` (at most 200) and answers the `items` archived and the ones `refused`, each with its reason; Lead |
| `POST /api/v1/portal/projects/{id}/work-restore` | Restores archived work items, with the same body and answer; Lead |
| `GET`, `POST /api/v1/portal/projects/{id}/work-archive/closed-before` | How many work items were closed before `date` (a day in UTC) and are not archived, or archives them in one change: `{"date", "count"}`, where a `count` that is no longer the number there are archives nothing and answers 409 with the new one; Lead |
| `GET /api/v1/portal/projects/{id}/standing` | How the project, or one `epic`, stands (#3261) |
| `PUT /api/v1/portal/projects/{id}/work-key` | The project's work key; Lead |
| `GET /api/v1/portal/projects/{id}/topics/list`, `.../topics/tags` | A page of the project's topics (#3597), pinned ones first, with search (`q`, every word, in titles, tags and messages), `f.show` (`open`, `new`, `mine`, `closed`; every topic when it is left out) and `f.tag`; and the tags in use, with how many topics have each |
| `POST /api/v1/portal/projects/{id}/topics` | Starts a topic: `title` (at most 200 characters), `body` or `attachments`, `tags` (at most 10); whoever opens the project |
| `GET`, `PATCH`, `DELETE /api/v1/portal/projects/{id}/topics/{topic}` | One topic with its messages; a change to `title`, `tags`, `pinned`, `closed` or `answer` (the id of a reply, `null` for none), by a Lead, an administrator or whoever started it, who does not pin; or its delete. The `undo` of the answer takes it back for 10 minutes. Replies are written through `/api/v1/portal/threads/{topic}/events` |
| `PUT /api/v1/portal/projects/{id}/topics/{topic}/work/{ref}` | Names a work item as made from a message (`event`); Lead or Member |
| `GET`, `PUT /api/v1/portal/projects/{id}/topics/following` | Which new topics the caller is told of: `{"news": "all"}`, or `mine` for the ones they take part in |
| `GET /api/v1/portal/work/{ref}` | A reference from the address bar or a discussion, in any project the reader opens; 409 lists the matches when two share it |
| `GET /api/v1/portal/my-work`, `GET /api/v1/portal/my-work/count` | What is assigned to the caller, and its counts (`open`, `late`, `due`): the number at Work in the bar is `due` |
| `GET /api/v1/portal/work/summary` | How many work items each person or, with `by=project`, each project has (#3709), with the search and filters of `/work/list` and `closed_in` (such as `14d`) for how far back closed items count. Each number is the total of the list with that person or project and that state |
| `POST /api/v1/portal/work/bulk` | Changes up to 200 work items of any projects, `{"items": [{"ref", "base_version", ...}]}` with the fields a work item's `PATCH` takes. Answers the `items` changed and the ones `refused`, each with its reason (#3709) |
| `GET /api/v1/portal/logs` | The logbooks in use in the projects the caller opens, with their fields (#3712) |
| `GET /api/v1/portal/projects/{id}/logs`, `PUT .../logs/{log}` | The logbooks of a project and whether each is on; a Lead turns one on or off with `{"on": true}` |
| `GET`, `PUT`, `DELETE /api/v1/portal/projects/{id}/logs/{log}/closed` | What closing its days up to `?up_to=` would cover; closes them with `{"up_to", "expected"}`; opens them all again (#3737) |
| `GET /api/v1/portal/logged?kind=&id=` | What is recorded on a `project`, an `epic` or a `work_item` and below it: each logbook's `count`, `totals` and `budget`, and what the caller may record |
| `GET`, `POST /api/v1/portal/log-entries` | Entries with `total` and `totals`: `kind` and `id` with `under=true` for what is below it, `log`, `person`, `from`, `to`, `limit` (50, at most 1000) and `offset`; or records `{"entries": [...], "again"}`, answering the ones recorded in `entries` and the ones that were there in `existing` |
| `PATCH`, `DELETE /api/v1/portal/log-entries/{id}`, `GET .../{id}/history` | Changes or deletes an entry, or its changes with the values before and after |
| `GET /api/v1/portal/my-entries` | The caller's entries `from` a day `to` another, with their totals |
| `GET /api/v1/portal/log-report`, `.../log-report/entries`, `/api/v1/portal/log-report.csv` | A report over a logbook, or over work items with `log=work_items`, `states` and `tz` (#3739), the entries or items behind a figure, and all of them as CSV (#3714): `log`, `show`, `rows`, `columns`, `from`, `to`, `project`, `currency`, and `row` and `column` for the entries |
| `GET`, `POST /api/v1/portal/reports`, `PATCH`, `DELETE .../reports/{id}` | The saved reports the caller can open, and saving one: `{name, look, shared, project}`. A `PATCH` changes what it names. A `DELETE` answers the `undo` that brings it back (#3739) |
| `GET`, `POST /api/v1/admin/logs`, `PUT`, `DELETE .../logs/{logbook}` | The definitions of logbooks, with the attributes a budget can be connected with; a logbook is deleted only while it has no entries |
| `POST`, `DELETE /api/v1/portal/projects/{id}/links` | Link or unlink an item. A linked knowledge page is unlinked by a Lead, a webhook source by an administrator |
| `POST /api/v1/portal/projects/{id}/relations`, `DELETE .../relations/{other}` | Relate a project (`other`, `label`, `label_other`) or change the texts, or unrelate it |
| `GET`, `POST /api/v1/portal/projects/{id}/knowledge`, `GET .../knowledge/{page}` | The project's pages. A `POST` with `parent_page_id` places the page under another of the project's own; any other id is refused (#3048) |
| `PUT /api/v1/portal/projects/{id}/page-arrangement` | A Lead's order of the linked pages and the one pinned to the top, `{order, pinned}`; an empty `order` lists them A–Z, and the pinned page is one linked to the project (#3145). The project answers them as `page_order` and `pinned_page` |
| `GET /api/v1/portal/item-projects?kind=&item=` | The projects that link one item; `items=a,b,c` (at most 500) answers each item's projects at once, for list rows. With `kind=secret`, answered to administrators only, `items` gives the projects whose work uses each secret and `item` the ones it is linked to (#3158) |
| `GET /api/v1/portal/project-counts?kind=&sub=` | For each active project the caller is on, how many items of the kind they can open in it; `sub=0` leaves out sub-projects' items (#2990). `kind=secret`, answered to administrators only, counts the secrets each project's work uses (#3158) |
| `GET /api/v1/portal/project-connections` | The connections the reader can link, by name |
| `GET /api/v1/portal/project-webhook-sources` | The webhook sources an administrator can link, with input and status; an empty list for anyone else (#2996) |

Every change made in the portal writes an audit row with tool name `manage_project` and source `portal`. The row records the action and the project, never an attribute's value. Calls an agent makes are audited like any other tool call.

## Tables

Migration 000300 creates `projects`, `project_members`, `project_fields`, `project_field_values`, `project_links` and `project_relations`. It adds `project_id` and `parent_page_id` to `portal_knowledge_pages`. Migration 000301 adds `show_in_lists` to `project_fields`: a field shown as a column in the sub-projects table (#2987). Migration 000303 admits the `webhook_source` and `dataset` link kinds (#2996). Migration 000304 creates `site_project_grants`, a site's grant to a project's team, removed with the site or the project (#2910). Migration 000323 moves `project_fields` and `project_field_values` into `attribute_groups`, `attributes`, `attribute_options`, `item_attribute_groups` and `item_attribute_values` (#3156). Migration 000327 admits the `secret` link kind (#3158). Migration 000325 creates `project_events`, a project's own history, and `application_moves`, an application's releases to each environment, and marks the versions and releases an agent made (#3159). Migration 000335 creates `project_work`, the number, epic and kind of each epic and work item, adds `work_key` and `work_next` to `projects`, `work_kind` to `portal_knowledge_pages` and `builtin` to `attribute_groups`, adds the built-in Work item and Epic groups, and gives every project its key and its Ongoing work epic (#3259). Migration 000341 adds who archived a work item and when to `project_work`, and moves items in Doing to the top of To Do, with no history entry (#3575). Migration 000434 creates `project_logs`, `project_log_entries` and `project_log_entry_versions`, adds `is_log` to `attribute_groups` for the group that holds a logbook's fields, and adds a value before and after to `project_events` (#3712). Migration 000436 creates `project_log_closed`, up to which day a logbook is closed on a project (#3737), adds `tell` to `project_logs`, and creates `project_budget_changes`, `project_budget_due` and `project_budget_told`, filled by triggers and by the loop that tells people of a budget (#3738). Migration 000437 creates `project_reports`, the saved reports (#3739). A project that is deleted leaves the report to its owner, shared with nobody. Migration 000439 creates `script_project_handlers`, `project_handler_events`, `project_work_late` (which date of an item was said to have passed) and `script_project_runs`, adds `project_event` to `script_runs`, and has the budget tables name the run that made a change (#3740). The handlers of a project are deleted with it. Migration 000441 creates `project_dates`: a deleted date keeps its row, so that the history still names it. Migration 000443 adds `project_id`, `tags`, `pinned` and `answer_event_id` to `portal_threads`, creates `portal_thread_work`, the work items made from a topic, and `project_topic_news`, which new topics each person is told of, and lets a file of a discussion belong to a project in place of a page (#3597).
