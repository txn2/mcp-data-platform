---
description: "The platform's built-in web portal: what it is, how to enable and brand it, and a guided tour of every screen it serves."
---

# The Portal

The portal is the platform's built-in web interface, and the only surface where
a person rather than an agent reads what the platform holds. It is served at
`/portal/` and is one application with two halves: **User** pages, which are
your own work, and **Admin** pages, which are the deployment.

The user half is the day-to-day interface for analysts, engineers, and other
data consumers: the assets an agent produced for them, curated collections,
managed resources, shared work, captured knowledge, prompt templates, managed
scripts, and their own activity.

![Assets, the page the portal opens on](../images/screenshots/light/user-my-assets-light.webp#only-light)![Assets, the page the portal opens on](../images/screenshots/dark/user-my-assets-dark.webp#only-dark)

The admin half is the deployment: its connections, personas, keys, tools and
catalogs, and the activity of everyone using it.

![The admin Dashboard](../images/screenshots/light/admin-admin-dashboard-light.webp#only-light)![The admin Dashboard](../images/screenshots/dark/admin-admin-dashboard-dark.webp#only-dark)

## Password managers

1Password does not open over the portal's forms: the page tells it to skip every
field (`data-1p-ignore`, #3718). Many forms ask for a person or an email address,
and it took them for a sign-in. It does not fill or save the portal's secret
fields either, such as a connection's password: paste those. Signing in with an
identity provider happens on the provider's own page, where it works as usual.

## The tour

Every screen the portal serves is covered here.

**Your work**

| Page | What it covers |
|---|---|
| [Home](home.md) | The landing page: widgets you arrange, with what waits for you, your calendar and work, and what you opened, starred and were given; and the Unused, Possible duplicates and Trash tabs |
| [Assets](assets.md) | The asset viewer, provenance, references, version history, and sharing |
| [Collections](collections.md) | Grouping assets, and sharing a group as one |
| [Shared With Me](shared.md) | Work other people shared with you |
| [Resources](resources.md) | Libraries, folders, uploads, revisions, and registering a CSV as a table |
| [Activity](activity.md) | Your sessions, the calls they made, and what each one was for |
| [APIs](apis.md) | The operations a caller may invoke, and the gateway call each one produces |
| [Attributes](attributes.md) | Billing codes, contacts and other details on projects and other work: filling them in, filtering lists by them, and all work with one value |
| [Automations](scripts.md) | Work that runs on a schedule or on request, built as scripts: a script's schedule, source, versions, runs, and state |
| [Inbox](feedback.md) | Everything addressed to you: what is waiting on you, the feedback you take part in, and every notification, emailed or not |
| [Logbooks and reports](logs.md) | Recording time, expenses or anything else on projects, epics and work items, budgets, and reports with CSV |
| [Work](projects-work.md) | The work items of a project, and of every project by person, by project and as a list |
| [Knowledge and Memory](knowledge.md) | Promoted pages, the catalog, the graph, insights, and captured memory |
| [Prompts](prompts.md) | The prompt library, collections, authoring, versions, and diffs |
| [Scratch tables](scratch-tables.md) | The files that can be queried, whether each is up to date, and what to do when one is not |
| [Settings](settings.md) | Notification delivery, category toggles, and what has been sent to you |

**Administration**

| Page | What it covers |
|---|---|
| [Dashboard](admin-dashboard.md) | Current problems, and the MCP, API Gateway, Health, Indexing, Events and Delivery history tabs |
| [Tools](admin-tools.md) | Every tool, what assistants are told about it, a way to try it, its activity, and who may use it |
| [Sessions and Calls](admin-sessions.md) | Who was working, what they ran, and what came of it |
| [Knowledge Review](admin-knowledge.md) | Reviewing and promoting captured knowledge |
| [Content](admin-content.md) | Assets, collections, resources, prompts and scripts across every owner |
| [Connections and Catalogs](admin-connections.md) | The deployment's downstream systems and its OpenAPI catalogs |
| [Personas](admin-personas.md) | Roles, priority, tool and connection patterns, and the access test |
| [Keys and Users](admin-access.md) | The keys programmatic callers present, and the people the platform knows |
| [Settings and Change Log](admin-settings.md) | Deployment settings, agent instructions, the description, and the record of changes |

Every page the portal serves is above. Surfaces it shares with the rest of the
platform are documented alongside them:
[Content Types and Viewers](../server/content-viewers.md),
[Asset References](../server/asset-references.md),
[Provenance](../server/provenance.md) and
[Registered Tables](../server/registered-tables.md).

## Finding your way

The bar on the left holds the sections you use most, each an icon with its name, and the number of things waiting where there are any. It starts with Home, Inbox, Chat, Work, Projects, Assets and Resources (#3641, #3709, #3602). The numbers count what waits on you: at Inbox what is assigned to you, at Chat the messages you have not read, and at Work your work items that are overdue or due today. When one of them is not in the bar, its number is on **More**. **More** opens **All sections**: every section of the portal by subject (Your work, Projects and content, Knowledge and data), each with a sentence that says what it is for. A pin beside a section puts it in the bar or takes it out, and the bar is the same after a reload. **Favorites** lists what you starred: projects, knowledge pages, prompts, automations, applications and sites as well as assets, collections and views (#3654). The star stands beside the name on the page of each and in each row of its list. A file has none. Administrators also have **Admin**, which opens the administration pages by subject.

Beside the bar, a section with more than one page has a panel that lists them. It can be hidden, stays hidden, and comes back with the button at the top of the page. On a narrower window it opens over the page instead.

The search field at the top, also opened with ⌘K or Ctrl K, finds every page of the portal that you can open, and your things by what they are called or say. Pages stand first, under **Portal** (#3640): a section, a tab such as Memory in Knowledge, a section of Settings or a single setting, also by another word for it, as smtp finds Email. Enter opens the full results at `/search`, and Back returns to them. What is named for your words comes before what only mentions them, whatever each is, and what is close in meaning comes last (#3589). A memory, a recorded call or a session has no name, so it is among the **Best matches** only when nothing better matches. An agent's `search` answers in the same order.

A list has a search of its own. It finds a thing by its own words and by its owner: the name, or the address before the @. When you type an @, the whole address is compared, so the name of a company does not find everything its people own. While something is typed and no column is chosen for the order, what has exactly that name is first, then the names that start with it, then the names that hold it, then the rest. Runs, calls, approvals and other lists in the order of time stay in that order (#3734).

It finds projects, sites, applications, collections, epics and work items too (#3588), by the beginning of any word of the name, a project's key, a site's domain or a work item's number. You find only what you can open. What matches your words is listed first, in about a second, and what is close in meaning is added below it, so the line you are about to open stays where it is (#3698). When some types did not answer, the list says which, and **Try again** asks once more; "No results" means that everything was searched (#3699).

The first time you open a section, a line under its name says what it is for. Close it and it stays closed; the question mark at the top opens it again.

Your picture at the top right opens the account menu: who you are signed in as, **Profile**, **Settings**, the look (as on this device, light or dark), the version and what is new in it, and **Sign out**.

On a phone the bar at the bottom has Home, Chat, Assets and **More**, which opens every other section and has the number of what waits in them. Search is beside the help at the top.

Leaving a page with unsaved changes asks first. When the connection is lost, a line says so over the page, which stays as it is, and when the platform was updated, a line offers to load the new version.

What a section tells a person and what
[`platform_info` tells an agent](../concepts/content-model.md#what-the-agent-is-told)
are separate strings with separate registers. They agree because both are drawn
from the content model, not because one renders the other: the agent's
statement is `instructions.ResourcePositioning`.

## Addresses

Every page is addressable, so a link to one can be bookmarked or handed to a
colleague. An address that names a page which has moved, or that carries a
stray trailing slash, lands on the page it meant. An address with no page
behind it says so and offers the way back rather than rendering an empty
section, which would be indistinguishable from being told you have none of
whatever you asked for.

## Enabling and branding

Enable it with `portal.enabled: true`:

```yaml
portal:
  enabled: true
  brand_name: "ACME"
  brand_url: "https://acme.example.com"
  logo: https://example.com/logo.svg
  logo_light: https://example.com/logo-for-light-bg.svg
  logo_dark: https://example.com/logo-for-dark-bg.svg

admin:
  enabled: true
  persona: admin
```

The portal is served at `/portal/`. Authentication is required — use the same credentials as the [Admin API](../server/admin-api.md).

### Branding

Name the deployment once with `portal.brand_name` and the portal follows it everywhere: the top bar and browser tab read **`<brand_name>` Portal** ("ACME" gives "ACME Portal"), and the same brand names the public viewer header, the branded denial pages, and the built-in MCP Apps. A brand that already ends in "Portal" is used as-is rather than doubled. `portal.title` overrides the composed title outright, for a deployment whose portal is called something other than its brand.

`portal.brand_name` and `portal.brand_url` fall back to `brand_name` / `brand_url` in the `mcpapps.apps.platform-info.config` block, so a deployment that branded its MCP App keeps that brand without repeating it — and it keeps its current title, because only a brand named in the `portal` block composes the title. The `portal` block wins when both are set, and is the one to use: it needs no MCP Apps configuration at all, and its brand is written into the built-in apps that name none of their own. An `mcpapps` block the operator has disabled contributes nothing.

With `portal.brand_url` set, the account menu links to the brand's own site, which opens in a new tab. The logo and name in the top bar lead to Home.

Customize the logo via `portal.logo`, `portal.logo_light`, and `portal.logo_dark`. The portal picks the theme-appropriate logo automatically:

- **Light theme**: `logo_light` → `logo` → built-in default
- **Dark theme**: `logo_dark` → `logo` → built-in default

The resolved logo is also used as the browser favicon. A built-in activity icon is used when no logo is configured. Any image format works, including PNG; a square SVG scales best across the sizes the portal renders it at. `/favicon.ico` answers without a session: it redirects to `logo_light`, else `logo`, and serves the built-in icon when neither is set. The portal shell and the public share pages name it as their icon, so a tab shows the deployment's mark before the portal's script runs and on a share link read signed out; once signed in, the portal switches the tab to the logo for the current theme.

`portal.logo` also supplies the platform brand mark on the public viewer header, the guest share pages and the branded denial page. Those are served from the platform's own origin: each page links the logo with an `<img>` element at the URL you configured, and the browser caches it across page loads. The guest and denial pages send a narrow Content-Security-Policy, so a configured logo adds exactly what it needs to their `img-src`: its own scheme and host when you host it elsewhere, `'self'` when the URL is a path this server already serves. Configure no logo and those policies load no image at all.

The one surface that cannot link a logo is a built-in MCP App: it runs in a sandboxed iframe on a host that blocks external loads, so the platform fetches the logo once at startup and writes it into the app's config inline — an SVG as `logo_svg`, any other image format as a `data:` URI under `logo_url`. That fetch is the only one, and a logo it cannot resolve (unreachable, larger than 1 MB, or not an image) logs one warning naming the URL and the reason; the app then falls back to the URL and, failing that, its built-in mark.

#### Version link

The portal header shows the running server version. Point `portal.version_url` at release notes, a changelog, or an internal wiki page and the version becomes a link there:

```yaml
portal:
  version_url: "https://acme.example.com/changelog"
```

Unset, the version stays plain text — no reader is offered a link the operator never pointed anywhere.

#### Email logo

Notification emails need a separate asset. Mail clients strip inline SVG, so `portal.logo` cannot be reused; set `portal.logo_email` to a raster **PNG** URL:

```yaml
portal:
  logo_email: https://example.com/logo-email.png   # PNG only, max 1 MB
```

The PNG is fetched once at startup and attached to each message as an inline part, so it renders even in the clients that block remote images by default. Recipients never request the URL themselves, which means it only has to be reachable from the server, not from the public internet.

The logo is additive: the brand wordmark still renders beneath it, and doubles as the image's `alt` text. Leave `logo_email` unset and emails render the wordmark alone. A URL that is unreachable or does not serve `image/png` logs a warning at startup and falls back to the wordmark; it never blocks notification delivery.

### Public Viewer Branding

Shared asset links (the public viewer at `/portal/view/{token}`) display a two-zone header. The **right zone** shows the platform brand (`portal.brand_name` and `portal.logo`, linked to `portal.brand_url`). The **left zone** is an optional implementor brand for the organization deploying the platform:

```yaml
portal:
  implementor:
    name: "ACME Corp"                    # Display name (left zone of public viewer header)
    logo: "https://acme.com/logo.png"    # URL to a logo image (fetched once at startup, max 1 MB)
    url: "https://acme.com"              # Clickable link wrapping name + logo
```

All three fields are optional. When omitted, the left zone is hidden and only the platform brand appears. The logo may be any image format; the viewer links it with an `<img>` element rather than embedding it, so nothing is fetched server-side and a logo that fails to load leaves a configured implementor name rendering on its own.

### Public Viewer Features

The public viewer includes:

- **Light/dark mode** — Defaults to the system `prefers-color-scheme` setting. A toggle button in the header allows switching; the choice is persisted to `localStorage`. Once you pick light or dark, everything in the portal follows your pick rather than the operating system: an HTML or JSX asset that has its own `prefers-color-scheme` styles opens in your chosen scheme in the viewer and on a share page, and its preview matches. **System** returns to following the operating system.
- **Expiration notice** — When the share has an expiration, a notice bar shows the relative time remaining (e.g., "This page expires in 6 hours"). Only a public link is created with one, so the notice is what an older share created under the previous rule may still show as well. Hidden when the share has no expiry, or when its creator set `hide_expiration`.
- **Notice text** — Configurable per-share via `notice_text`. Defaults to "Proprietary & Confidential. Only share with authorized viewers." Set to `""` to hide the notice entirely.

These fields are set per-share when creating a share via `POST /api/v1/portal/assets/{id}/shares`:

```json
{"access_mode": "public", "expires_in": "24h", "hide_expiration": true, "notice_text": "Internal use only."}
```

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `expires_in` | string | - | Positive duration string (e.g., `"24h"`, `"72h"`). Required for `access_mode: public` and rejected for every other share: a public link is a bearer credential and must expire, while a share that resolves against who the viewer is ends on revocation. |
| `shared_with_user_id` | string | - | Target user ID for private shares |
| `shared_with_email` | string | - | Target email for private shares |
| `hide_expiration` | bool | `false` | Leave out, on the page people open, the day the link ends |
| `notice_text` | string\|null | `"Proprietary & Confidential. Only share with authorized viewers."` | Custom notice text for the public viewer. Omit or `null` for the default. Set to `""` to hide the notice entirely. Max 500 characters. |
| `access_mode` | string | `restricted` with a recipient, `authenticated` without | Who the token opens for: `restricted` (named recipient and the creator), `authenticated` (any signed-in user), or `public` (anyone with the link). `public` is never implied; `restricted` without a recipient is rejected with 400. |

Anonymous access is opt-in. Every route under `/portal/view/` (the page, the
raw content, both thumbnail routes, and the three collection-item routes)
resolves the share's access mode before serving anything, and refuses with 403
when the caller is not admitted.

A refused browser navigation renders a branded landing page instead of bare
text: sign-in with a return path for account holders, and, on shares naming an
email address, a request button for a single-use, 15-minute view link emailed
only to that stored address. A claimed link opens a view-only guest session
scoped to that one share (a signed cookie derived from the browser-session
signing key); guests never reach the portal or its API, and revoking the share
ends their access immediately. A person who is signed in with another account can
change it there, or ask the owner for access. A link can be asked for five times
an hour for one share, and issuance is also rate-limited per IP; it and requires the notification substrate (SMTP), a database, browser
sessions, and `portal.public_base_url`. Subresource fetches and API-style
callers keep plain-status refusals.
