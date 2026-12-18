# Projects

A project is where a team keeps one piece of work: a brief, its own knowledge pages, its own Resources folder, a team with roles, and links to the sites, applications, automations, assets, collections, knowledge pages, resource folders, connections, prompts, webhook sources and catalog tables made for it (#2892, #2905, #2996). People work with projects in the portal's **Projects** section. Agents use the `manage_project` tool. Both go through one service, so the two surfaces follow the same rules.

Projects need a database and nothing else. No configuration turns them on.

## The record

A project has a name, a description, a status (`active` or `archived`), and optionally a parent. Its fields are the ones an administrator defines for the deployment. When a project is created, the person who creates it becomes its first Lead, and a **Brief** knowledge page is made with three headings (Goal, Where we are, Decisions).

Projects can sit inside other projects, at most three levels deep. A move that would put a project inside itself is refused. A project that still has sub-projects cannot be deleted. Projects can also be marked as related to each other, with an optional note on how they relate.

## The team and roles

A team is made of people (by email) and personas. Each one has a role:

| Role | Can |
|------|-----|
| Lead | Everything a Member can, plus rename, archive, delete or move the project, change the team, relate projects, and set fields only Leads may see |
| Member | Change the description and team fields, link and unlink work, add knowledge pages, and add to the project's Resources |
| Viewer | Read the project, its pages, its Resources, and the linked work they can open |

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

In the portal, work is linked by searching for it by name (#2988): the picker searches every kind the reader can open at once, marks what is already in the project, and links several items in one go. No identifier is typed or shown.

The Overview tab shows the brief first. Below it is one section per kind, each with that kind's own columns and the icon the portal's left navigation uses for that kind. Every column sorts, and one search box filters all the sections at once. A section with nothing in it is not shown.

On the Overview (#3000):

- **Show all** and **Show less** on the brief open it to its full length or shrink it to about 200 pixels, faded at the bottom, so a long brief does not push the linked work out of sight. The page keeps the choice for each project in that browser.
- Each section's chevron collapses it to its header. The page keeps which sections are collapsed for each project and each reader, in that browser.
- A link in the brief, or in a page opened from it, to a knowledge page, an asset or a resource opens in place of the brief. **Back** returns to the page before, **Brief** returns to the brief, the trail lists the pages opened, and **Open in Knowledge** (or Assets, or Resources) opens the item's own page. Each page opened is one browser history entry, so the browser's Back does what **Back** does. A link to any other portal page opens that page, and its Back returns to the project; a link to another site opens in a new tab.
- On **Team**, an added member's row appears at once, marked **Saving…**, and **Add** is unavailable until the save is answered; a removed member's row goes at once, with a line saying they are being removed; a role change is held with **Saving…** beside it. A row being saved cannot be changed or removed, and a refused change puts the row back and shows why.
- Removing linked work from a project asks first, naming the item and the project; a site's dialog also says what access the team loses. Once confirmed, the row leaves the page at once, and a refusal puts it back with the reason.

Switching tabs on any page with tabs (a project, a site, an application, an automation) replaces the browser history entry instead of adding one, so the browser's Back and the page's own back arrow leave the page for the one the reader came from (#3000). Assets has its Project filter in its filter bar, and **Automations > Schedule** has the same Project filter as the automation list, with **Include sub-projects**.

A resource folder is linked as `<scope>/<scope id>/<path>`, or `global/<path>` for Global, for example `persona/analyst/reports`. A single file is linked by its resource id (kind `resource`).

### Used by this project's work

On the Overview this is a table like the sections above it (#3047), one row for each thing used, with three columns: **Name**, **Type** and **Used by**. A connection's type carries its kind (**Connection · Trino**, **Connection · S3**), so two connections of one name are told apart. It is sorted by type until a heading is chosen, and choosing the same heading again reverses it. A name opens that item's page, and each name under **Used by** opens that work. **Find in this project** narrows it by name, type or the work using it, and its chevron collapses it for that project and reader, as with the other sections. What the reader cannot open is a count at the foot, **3 more you cannot open**, with no names.

A project's work uses things the project may not link: the webhook source an automation's webhook handler names, the connection a call handler watches or a script calls, the tables an automation's runs read, an application's webhook source parts and its database connection, and what its scripts use. The platform works this out from what it records (#2996); a site declares nothing it uses. Each connection the work uses is named by its kind and name (#2999): a `platform.query` reaches a Trino connection or an application database, a call handler or a `platform.call` the kind of the tool it names, so a Trino `warehouse` is never listed as an S3 connection of the same name; a connection reached by a computed tool name is listed under every kind of that name. `manage_project get` and `GET /api/v1/portal/projects/{id}/uses` return it as `uses`: `unlinked`, each dependency the project does not link with the work using it, and `hidden`, how many more the reader cannot open. A dependency the reader cannot open is counted and never named, on the dependency list and on each work item (`uses`, `uses_hidden`). The project read itself, `GET /api/v1/portal/projects/{id}`, leaves `uses` out (#3000): the page shows its header, tabs, brief and linked work from that read, and **Used by this project's work** arrives from its own request, saying it is being worked out until then.

The project read answers in one pass per kind (#3000): each kind's links are read at once, assets, collections, Resources files and automations each in one statement, and every kind at the same time; the reader's connections are listed once per read however many connections it looks up; and the sub-projects and related projects are read from the project's own children and relations. A linked asset or collection that has been deleted is counted as one the reader cannot open, as the portal reads it as gone.

### Sub-projects

A parent project's Overview opens with a table of its sub-projects (#2987): name, status, Leads, team size, the number of linked items the reader can open, each sub-project's own sub-projects, and the fields an administrator marked **Show in lists**. A Member or Lead adds a sub-project from it. The page's breadcrumb walks every ancestor; an ancestor the reader is not on reads as a project they are not on, without its name.

**Include sub-projects** on the Overview lists the work linked to the project and to every sub-project in one table, each item under the nearest project that links it. `manage_project command=items include_sub_projects=true` and `GET .../items?include_sub_projects=true` answer the same list.

### Every list, by project

Every list in the portal (Assets, Collections, Sites, Applications, Automations, Knowledge, Prompts) can be filtered to a project, its sub-projects included unless switched off, or to the items in no project, and the address carries the filter (`?project=<id>`, `&sub=0`, `?project=none`) (#2990). Each row names the projects it is in, and Applications, Sites and Automations can be grouped by project. Each item's own page lists its projects and offers **Add to project**, which also takes it out of one; the Assets bulk bar and the asset viewer's **Add to…** menu do the same. Each section of a project's Overview links to its list filtered to the project. The Project filter shows, beside each project, how many of the page's items the person can open in it, its sub-projects' included unless switched off (`GET /api/v1/portal/project-counts?kind=`).

An agent filters the same lists with `project` (a project id) and `include_sub_projects` (a boolean, default false) on `manage_asset` (list, list_collections), `manage_script list`, `manage_application list`, `manage_site list` and `manage_prompt list`. The list keeps its own read rule, so only items the caller can open are listed, and a project the caller is not on the team of is refused as `manage_project get` refuses it. A project's own Resources folder is `manage_resource list scope=project scope_id=<id>`, and its pages are `manage_project command=knowledge`.

The filter for items in no project, and a list grouped by project, act on the rows a list has loaded; filtered to a project, a list shows the project's linked items of that kind.

## Knowledge and Resources

A project's knowledge pages are ordinary knowledge pages that also carry the project's id. Only people who can open the project can read them, including through search.

The **Knowledge** tab lists the pages beside the one being read (#3048):

- The brief is first, and the project's other pages follow, each under the page it was placed in. A page with pages under it has a chevron that folds them away.
- **Linked pages** are the knowledge pages linked to the project that are not its own. Only those the reader can open are listed. They are listed A–Z, or in an order a Lead sets: a Lead's **Order** control switches between **A–Z** and **By the order set**, and the menu on a linked page offers **Pin to the top**, **Move up**, **Move down** and **Unlink**. The pinned page and the order are the same for every member of the team (#3145).
- Titles wrap onto as many lines as they need, so pages whose titles share a beginning read apart.
- **Find a page** narrows both lists by title and description. A page found by its description shows the matching words under its title, and a search that finds nothing says it looks in titles and descriptions.
- On a phone the list folds into one button that names the page being read.

A link in a page to a knowledge page, an asset or a resource opens where the page was, with the project's header, tabs and page list still there. It works as it does in the brief on the Overview: **Back** and the browser's Back return one page at a time, the trail lists the pages opened, and its first entry is the page the reader started from, whichever page that was. Reloading, or sending someone the address, shows the same page and trail. A link to any other portal page opens that page, and its Back returns to the page being read. A Member or Lead can **Edit** one of the project's own pages wherever they reached it, and saving returns to it with the trail as it was.

A reference in a page reads as the item's name, on the Knowledge tab, in the Overview's brief and in a page opened from either. One the reader cannot open keeps the words its author gave the link, or reads **an item you cannot open**, and never shows a name or an id. Opening its address says **You cannot open this page, or it no longer exists.**

Each project has a Resources folder of scope `project` (#2989). It is in Resources like any library: **Resources › Projects** lists a folder for each project the reader is on, where folders, preview, upload, move, rename and delete work as in any library, Leads and Members writing and Viewers reading. The project's **Resources** tab is the same Resources browser, opened at that folder, with **Open in Resources** beside it. Below it, **From other libraries** lists the files and folders linked to the project from anywhere, each where it lives; **Add from my libraries** links more. In Resources, **Add to project...** on a file's menu or the selection bar links files to projects without copying them, and a file's details list its projects.

New pages from a project's Knowledge tab ask for a title and, under **Under**, the project page to place it beneath (none places it at the top level), and open in the platform's knowledge editor, inside the project; **Edit** on a project page opens the same editor in place, and saving returns to reading the page (#2991). A project page is changed and deleted only by the project's Leads and Members (and administrators): a Viewer, who reads it, is refused a save or delete through every knowledge page route, with "this page belongs to a project, whose pages are changed by its Leads and Members". Knowledge filtered to a project lists the project's own pages first. A change to a project or its team takes effect at once on every replica: each replica holds who reaches which project for a few seconds, and a change is announced on the `projects_changed` channel so every replica drops what it held. Its resources have addresses of the form `mcp://project/<project id>/<path>`. When a project is deleted, its pages are soft-deleted. Its Resources stay, and administrators can move them.

## Site access for the team

A site linked to a project can be opened to the project's team (#2910). Someone who manages the site grants it with `manage_site command=grant site=<site> project=<id>`, with `level` `view` (the default) or `manage`, and for a view grant optionally `environments`. The grant follows the team as it stands: a person added to the team reaches the site on their next request, and a person removed loses it. A view grant reaches everyone on the team, Viewers included. A manage grant reaches only the Leads and Members the team names by email; everyone else on the team gets view. A manage grant covers the whole site, so it takes no environments, and only the site's owner (or an administrator) gives one or changes one. External people are never on a team, so a grant never reaches them.

The site must be linked to the project first, and the person granting must be able to open the project. Unlinking the site from the project removes the grant, and deleting the project removes it too. Each grant, change and removal is audited on the site (`manage_site`, `site_access_grant`/`site_access_revoke`) and noted on the project. `manage_site command=revoke site=<site> project=<id>` removes it: any manager of the site removes a view grant, and a manage grant only the owner or an administrator. `manage_site command=get` lists a site's team grants for those who manage it; the team's people are named only to a reader who can open the project.

The portal routes are `GET /api/v1/portal/sites/{site}/team-grants` (the grants and the projects the site is linked to that the caller could grant), `PUT .../team-grants/{project}` with `{level, environments}`, and `DELETE .../team-grants/{project}`.

## Fields

An administrator defines the fields every project carries in **Admin > Settings > Projects** (`PUT` and `DELETE /api/v1/admin/project-fields`). Nothing is built in: a client, a billing code, a phase or a due date are all fields an administrator adds.

- **Types:** text, paragraph, choice, date (`YYYY-MM-DD`), person (an email), link (http or https) and connection.
- **Visibility:** `team` or `leads`. Only Leads see and set a Leads-only field.
- **Required:** a required field must be set when a project is created.
- **Show in lists:** the field is a column of a parent's sub-projects table.

The fields table in **Admin > Settings > Projects** shows, for each field, how many projects hold a value for it (**Projects**, #3097). Deleting a field always asks first and says what it removes: "12 projects have a value for Region. Deleting it removes those values." or "No project has a value for Launch date." An administrator's `GET /api/v1/portal/project-fields` carries the count as `uses` on each field, read with one grouped count for the whole list; anyone else's answer has no `uses`. A project that clears its value is no longer counted.

Once a field has values, its type cannot change, and a choice field keeps every option that some project uses. A connection field that names a connection the reader cannot see shows as set, without the name.

A field value that holds a credential is refused, naming the field: a PEM key, a token, a password assignment, or one of the deployment's own stored secret values written as is or base64-, hex-, URL- or JSON-encoded. The value is never stored, logged or audited.

## The tool

`manage_project` takes a `command`. Its answers carry `portal_url`, the address on the deployment's portal (`portal.public_base_url`) a person opens the project or page at: `create`, `get` and `update` give the project's, `add_page`, `read_page`, `update_page` and `knowledge` each page's, which opens inside its project (`/portal/projects/<id>/knowledge/<page>`). `fetch` of a knowledge page and a knowledge page's search hit answer the same `portal_url` (#3143). With no `public_base_url` the field is left out.

| Command | Does |
|---------|------|
| `list` | The projects you are on the team of (`query`, `status`: `active`, `archived` or `any` for both; `update` takes only `active` or `archived`, #3144) |
| `get` | One project with its role, fields, team, sub-projects, related projects, brief, linked work and `uses` |
| `create` | `name`, `description`, `parent`, `fields` |
| `update` | `name`, `description`, `status`, `parent` (empty moves it to the top), `fields` |
| `delete` | Deletes a project with no sub-projects |
| `set_member`, `remove_member` | `email` or `persona`, with `role` |
| `items` | Linked work, narrowed by `kind` and `query`; `include_sub_projects` adds the sub-projects' work, each item under the nearest project linking it |
| `link`, `unlink` | `kind` and `item`, or `items`, a list of `{kind, item}` (at most 200) applied in one call that answers `applied` and `skipped`, each skipped item with its reason (#3002); kinds include `webhook_source` (administrators only) and `dataset`. An automation may be named by its id, its `mcp:script:` reference or its exact name (a name two owners share is refused naming them); a resource folder by `<scope>/<scope id>/<path>`, or by its plain path with `scope` and `scope_id` |
| `relate`, `unrelate` | `other`, with an optional `label` |
| `knowledge`, `read_page`, `add_page` | The project's pages (`page`, `title`, `body`). For `add_page`, `page` is the page to place the new one under, which has to be one of the project's own (#3048) |
| `update_page` | Writes the next version of one of the project's pages, the brief when `page` is omitted (#3128): the whole `body`, or `edits` anchored in the current text in the grammar `manage_asset` `patch` takes (every edit resolves or nothing is written), with an optional `base_version` from `read_page` that refuses a page saved since. Whoever may add a page may edit one (Members and Leads); the answer is the page with its new version, and the portal's Knowledge tab shows the version and who wrote it |
| `fields` | The fields an administrator defined |
| `projects_of` | The projects that link one `kind` and `item` |

## Portal routes

| Route | Does |
|-------|------|
| `GET`, `POST /api/v1/portal/projects` | List or create projects |
| `GET`, `PATCH`, `DELETE /api/v1/portal/projects/{id}` | Read, change or delete one project |
| `PUT`, `DELETE /api/v1/portal/projects/{id}/members` | Add or change a team member, or remove one |
| `GET /api/v1/portal/projects/{id}/items` | Linked work; `include_sub_projects=true` adds the sub-projects' work |
| `GET /api/v1/portal/projects/{id}/uses` | What the project's work uses that it does not link, read apart from the project (#3000) |
| `POST`, `DELETE /api/v1/portal/projects/{id}/links` | Link or unlink an item |
| `POST /api/v1/portal/projects/{id}/relations`, `DELETE .../relations/{other}` | Relate or unrelate a project |
| `GET`, `POST /api/v1/portal/projects/{id}/knowledge`, `GET .../knowledge/{page}` | The project's pages. A `POST` with `parent_page_id` places the page under another of the project's own; any other id is refused (#3048) |
| `PUT /api/v1/portal/projects/{id}/page-arrangement` | A Lead's order of the linked pages and the one pinned to the top, `{order, pinned}`; an empty `order` lists them A–Z, and the pinned page is one linked to the project (#3145). The project answers them as `page_order` and `pinned_page` |
| `GET /api/v1/portal/project-fields` | The defined fields; to an administrator each with `uses`, the projects holding a value |
| `GET /api/v1/portal/item-projects?kind=&item=` | The projects that link one item; `items=a,b,c` (at most 500) answers each item's projects at once, for list rows |
| `GET /api/v1/portal/project-counts?kind=&sub=` | For each active project the caller is on, how many items of the kind they can open in it; `sub=0` leaves out sub-projects' items (#2990) |
| `GET /api/v1/portal/project-connections` | The connections the reader can link, by name |
| `GET /api/v1/portal/project-webhook-sources` | The webhook sources an administrator can link, with input and status; an empty list for anyone else (#2996) |

Every change made in the portal writes an audit row with tool name `manage_project` and source `portal`. The row records the action and the project, never field values. Calls an agent makes are audited like any other tool call.

## Tables

Migration 000300 creates `projects`, `project_members`, `project_fields`, `project_field_values`, `project_links` and `project_relations`. It adds `project_id` and `parent_page_id` to `portal_knowledge_pages`. Migration 000301 adds `show_in_lists` to `project_fields`: a field shown as a column in the sub-projects table (#2987). Migration 000303 admits the `webhook_source` and `dataset` link kinds (#2996). Migration 000304 creates `site_project_grants`, a site's grant to a project's team, removed with the site or the project (#2910).
