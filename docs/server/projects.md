# Projects

A project is where a team keeps one piece of work: a brief, its own knowledge pages, its own Resources folder, a team with roles, and links to the sites, applications, automations, assets, collections, knowledge pages, resource folders, connections and prompts made for it (#2892, #2905). People work with projects in the portal's **Projects** section. Agents use the `manage_project` tool. Both go through one service, so the two surfaces follow the same rules.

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

A person of an external persona is never on a project. The service refuses to add an external person to a team, and the project routes, the project knowledge scope and the project Resources folder all refuse an external caller. Being named on a team, including before that person first signs in, gives them no access.

If you are not on a project's team, reading it gets the same answer as reading a project that does not exist: `no project "<id>" that you are on the team of`.

## Linked work

Linking does not copy anything and does not grant access. A Member can link an item only if they can open it themselves, and every reader sees only the linked items they can open. Each kind is checked by its own read rule:

- Assets, collections and prompts: the portal's sharing rules.
- Knowledge pages: the knowledge page store's own scope.
- Applications: readable by everyone signed in.
- Automations: the managed-script store.
- Sites: the owner, administrators, an environment open to anyone, or a share naming the reader's email or persona.
- Connections: the reader's persona.
- Resource folders: the library's visibility.

The Overview tab shows the brief first. Below it is one section per kind, each with that kind's own columns. Every column sorts, and one search box filters all the sections at once. A section with nothing in it is not shown.

A resource folder is linked as `<scope>/<scope id>/<path>`, or `global/<path>` for Global, for example `persona/analyst/reports`.

## Knowledge and Resources

A project's knowledge pages are ordinary knowledge pages that also carry the project's id. Only people who can open the project can read them, including through search. The Knowledge tab lists the brief first, then the project's other pages. Members and Leads add pages there.

Each project has a Resources folder of scope `project`. Everyone who can open the project reads it, and Leads and Members add to it through the same upload dialog every library uses, into a folder (`general` until the project has others). A change to a project or its team takes effect at once on every replica: each replica holds who reaches which project for a few seconds, and a change is announced on the `projects_changed` channel so every replica drops what it held. Its resources have addresses of the form `mcp://project/<project id>/<path>`. When a project is deleted, its pages are soft-deleted. Its Resources stay, and administrators can move them.

## Fields

An administrator defines the fields every project carries in **Admin > Settings > Projects** (`PUT` and `DELETE /api/v1/admin/project-fields`). Nothing is built in: a client, a billing code, a phase or a due date are all fields an administrator adds.

- **Types:** text, paragraph, choice, date (`YYYY-MM-DD`), person (an email), link (http or https) and connection.
- **Visibility:** `team` or `leads`. Only Leads see and set a Leads-only field.
- **Required:** a required field must be set when a project is created.

Once a field has values, its type cannot change, and a choice field keeps every option that some project uses. A connection field that names a connection the reader cannot see shows as set, without the name.

A field value that holds a credential is refused, naming the field: a PEM key, a token, a password assignment, or one of the deployment's own stored secret values written as is or base64-, hex-, URL- or JSON-encoded. The value is never stored, logged or audited.

## The tool

`manage_project` takes a `command`:

| Command | Does |
|---------|------|
| `list` | The projects you are on the team of (`query`, `status`: `active`, `archived` or `any`) |
| `get` | One project with its role, fields, team, sub-projects, related projects, brief and linked work |
| `create` | `name`, `description`, `parent`, `fields` |
| `update` | `name`, `description`, `status`, `parent` (empty moves it to the top), `fields` |
| `delete` | Deletes a project with no sub-projects |
| `set_member`, `remove_member` | `email` or `persona`, with `role` |
| `items` | Linked work, narrowed by `kind` and `query` |
| `link`, `unlink` | `kind` and `item` |
| `relate`, `unrelate` | `other`, with an optional `label` |
| `knowledge`, `read_page`, `add_page` | The project's pages (`page`, `title`, `body`) |
| `fields` | The fields an administrator defined |
| `projects_of` | The projects that link one `kind` and `item` |

## Portal routes

| Route | Does |
|-------|------|
| `GET`, `POST /api/v1/portal/projects` | List or create projects |
| `GET`, `PATCH`, `DELETE /api/v1/portal/projects/{id}` | Read, change or delete one project |
| `PUT`, `DELETE /api/v1/portal/projects/{id}/members` | Add or change a team member, or remove one |
| `GET /api/v1/portal/projects/{id}/items` | Linked work |
| `POST`, `DELETE /api/v1/portal/projects/{id}/links` | Link or unlink an item |
| `POST /api/v1/portal/projects/{id}/relations`, `DELETE .../relations/{other}` | Relate or unrelate a project |
| `GET`, `POST /api/v1/portal/projects/{id}/knowledge`, `GET .../knowledge/{page}` | The project's pages |
| `GET /api/v1/portal/project-fields` | The defined fields |
| `GET /api/v1/portal/item-projects?kind=&item=` | The projects that link one item |

Every change made in the portal writes an audit row with tool name `manage_project` and source `portal`. The row records the action and the project, never field values. Calls an agent makes are audited like any other tool call.

## Tables

Migration 000300 creates `projects`, `project_members`, `project_fields`, `project_field_values`, `project_links` and `project_relations`. It adds `project_id` and `parent_page_id` to `portal_knowledge_pages`.
