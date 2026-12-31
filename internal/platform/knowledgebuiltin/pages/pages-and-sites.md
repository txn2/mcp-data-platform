# Pages and sites the platform serves

This is the reference. To choose how to build a site, start at
mcp:knowledge_page:platform-building-a-website.

The platform answers two kinds of browser traffic on hostnames of their own,
outside the portal: an application's **pages** and a **static site**. Neither
origin ever sees a portal session, which is what makes it safe to run a page's
script.

```mermaid
flowchart LR
  B["Browser"] -- "Host" --> G{"Serving layer"}
  G -- "application.pages_domain" --> P["Page origin<br/>pages, static files, endpoints"]
  G -- "site.pages_domain, site--env.pages_domain<br/>or an added domain" --> R["The release an<br/>environment points at,<br/>signed in when private"]
  G -- "any other host" --> M["The platform's routes"]
  S["manage_site publish"] --> R
  A["manage_application release"] -. "pins" .-> P & R
```

## A page on an application's origin

An endpoint is a page when it is bound with `response_mode: "page"`. The script
must be a part of an application, and the deployment needs `sites.pages_domain`.

```
manage_script command=handler_set kind=endpoint endpoint=shop response_mode=page
  methods=["GET"] path="/{route...}" auth_mode=public page_cdns=["https://cdn.jsdelivr.net"]
```

The application answers at `https://<application>.<pages_domain>/`:

| Path | What answers |
|---|---|
| `/` | the page endpoint named after the application |
| any other path | that endpoint too, when its path ends in a catch-all `{route...}`; otherwise 404 |
| `/endpoints/<name>/...` | any endpoint of this application |
| `/_static/<asset name>` | an asset that is a part from before, at the version the release pins; no asset can be added now |
| `/_viewer` | who is signed in on this origin, as JSON |

Renaming the application moves this address: the old one stops working at
once, and `/` then serves the endpoint named after the new name.

A path template's last segment may be a catch-all, `{name...}`: it matches the
rest of the path at any depth, including none, and the handler reads it as
`req["params"]["name"]`, with no leading slash (`/products/shoe` is
`"products/shoe"`, `/` is `""`). The handler routes it and chooses each status,
so `robots.txt` can answer `text/plain` and an unknown path its own 404 page. A
segment that is empty, `.` or `..`, or holds a backslash or a control character,
matches nothing and answers 404 without the handler running, here and on the
platform's own address alike, so `route` is always a clean relative path. Only the last
segment may be a catch-all. `/endpoints/`, `/_static/`, `/_viewer` and `/_auth`
keep their meaning whatever the root endpoint catches.

A page's content policy allows its own origin and the listed CDNs. An inline
script runs only with this response's nonce, which the handler reads as
`req["csp_nonce"]`:

```python
def handle(req):
    """Answers the storefront page."""
    body = "<script nonce=" + req["csp_nonce"] + ">start()</script>"
    return {"headers": {"Content-Type": "text/html; charset=utf-8"}, "body": body}
```

A script with no nonce does not run, and the browser's console says so. Give it
the nonce, or make the page a file of a site that is a part of the application,
with its script beside it. Inline
style is allowed. Requests go to the page's own origin (`connect-src 'self'`),
so a page calls its application's endpoints at `/endpoints/<name>`.

Three more lists open the policy for a page that needs another site, such as a
payment processor's hosted card fields. Each takes https origins with no path,
at most 20, and one leading `*.` label with two labels after it
(`https://*.js.stripe.com`, never `https://*` or `https://*.com`); `page_cdns`
takes the same shapes:

| Field | Adds to | For |
|---|---|---|
| `page_frame_origins` | `frame-src` | a site the page shows in a frame (`https://js.stripe.com`) |
| `page_connect_origins` | `connect-src 'self'` | a site the page's script calls (`https://api.stripe.com`) |
| `page_form_origins` | `form-action 'self'` | a site a form posts to, or is redirected to after a post |

A page that sets none answers the policy it always did. The same endpoint on
the portal's own origin stays sandboxed and runs nothing.

### Application cookies

A handler on the application's own address reads its cookies as
`req["cookies"]` and sets them by returning `"cookies"`:

```python
def handle(req):
    """Remembers the visitor's theme."""
    chosen = req["query"].get("theme")
    theme = chosen if chosen in ("light", "dark") else req["cookies"].get("theme", "light")
    return {"json": {"theme": theme}, "cookies": [{"name": "theme", "value": theme, "max_age": 31536000}]}
```

Each is written as `__Host-app-<name>` over https (`app-<name>` over http),
`HttpOnly`, `Path=/`, `Secure` over https and with no `Domain`, so the platform's
own cookies are never among them. `same_site` is `Lax` by default or `Strict`,
never `None`. `max_age` is seconds, at most 400 days; `0` deletes the cookie and
leaving it out makes a session cookie. A name is 1 to 32 letters, digits, `_`
and `-`; a value is at most 1024 bytes with no spaces, quotes, commas,
semicolons or backslashes (encode JSON as base64); a response sets at most 10
and a request carries at most 20, the first in name order. A response that sets
a cookie is `Cache-Control: private`.

The same cookies reach the application's endpoints when a site environment
that is a part of the application calls them at `/endpoints/<name>` on the
site's own address, so a static site or a single-page application calling its
application's JSON endpoints keeps a session too (#2558).

A request other than GET or HEAD reaches the handler with no cookies unless the
browser says it came from this origin, so a form on another site cannot act
with a visitor's session. It is not refused: a payment processor's server calls
the same endpoint. On the portal's own address a handler reads and sets none.
A cookie value never reaches an audit row (the request's own, and each platform
call the handler makes with it is written with `[REDACTED:cookie]`) or a kept
failure. A value minted during a request, before it is a cookie, is written as
any argument is.

### The client's address

`req["client_ip"]` is the address the request came from, and `ip_rate_limit`
limits each address to that many requests a minute on each replica; an IPv6
client is counted by its /64. Behind a load balancer or an ingress the address
is right only when `server.trusted_proxies` names the proxy's range: the
platform reads `X-Forwarded-For` from a trusted proxy alone, so a forged header
moves nothing. `handler_set` warns when the limit is set and no proxy is
trusted. The address is not written to an audit row or a log.

### Who is viewing

An `authenticated` page sends a browser with no viewer through a one-time
sign-in at the portal, and the origin then holds a cookie of its own, scoped to
this application for 12 hours. The handler reads `req["caller"]`, the page's
script reads `/_viewer`, and calls to the application's endpoints run as that
person. API keys are not honored on a page origin. A `POST` the page's own
script makes carries the proof a browser adds by itself; one from anywhere else
is refused.

### Releases

A page, its assets and its endpoints follow the application's releases: saving
changes nothing live until `manage_application release`, and `rollback` restores
all of them together.

## A static site

**Publish makes a release; promote moves one.** `publish` turns files into a new
release and puts it in `dev`: it is the only way a release is made. `promote` makes
no new release: no files are sent and nothing is rebuilt, and the next environment
serves, unchanged, the release the environment before it serves, so what reaches
`prod` is exactly what was checked in `dev` and `stage`. `rollback` returns an
environment to a release it served before. Explain it to a person in those words.

**Agents work in dev, people use what was promoted.** `dev` is a site's working
copy: every publish, patch and in-place edit lands there and nowhere else, and
nothing people rely on is served from it. Change `dev`, let a person review it, and
`promote` the exact release to an environment people use (`stage`, `prod`). Those
environments are read-only: they move only by `promote` and `rollback`, and a
publish, overlay or patch aimed at one is refused, naming `dev` and `promote`. Never
try to change `prod` directly.

**You stop at dev; the person moves what people use.** `promote`, `rollback`, and
`add_domain` or `set_domain` with `public: true`, on any environment but `dev`,
wait on the person you work for, whatever their role. Their client asks them,
naming the release and the address to look at; when it cannot, the call answers
`APPROVAL_REQUIRED`, says why it was not asked, and files a request a person decides
in the portal, with the address that opens it: give them that address. You cannot
decide it (`manage_approval decide` refuses it). So finish your change on
`dev`, give the person the dev address, and stop. Call again only once they
accepted or approved. If the person promotes the release themselves instead,
or accepts your promote in their client, the request you filed for it is
withdrawn, since nobody is left to decide it. Promote and rollback go ahead at
once only where the environment's `who_may_release` is `anyone`, which an
administrator sets in the portal.

**One hostname wins.** When a site answers at both `example.com` and
`www.example.com`, make one the environment's primary (`set_domain primary:
true`) and the other a redirect (`set_domain mode: redirect`): the platform
answers it with a permanent redirect to the primary, path and query kept. Do not
build a second site holding a `_redirects` file for this. A redirect needs a
primary on its environment: a primary others redirect to is given up only by
making another domain primary, and when it is removed the others serve the site.

```
manage_site command=create name=marketing          # dev and prod; prod holds the main address
manage_site command=publish site=marketing files=[{"path":"index.html","content":"<h1>Hello</h1>"}]
manage_site command=promote site=marketing to=prod # from dev; waits on the person (see below)
```

**Environments are in order, and a release moves one step at a time.** `dev` is
always first and `prod` always last, and a site has at most 10. An environment
you add goes between them: `set_environment site=marketing environment=stage`
when there is one place, and `after=dev` or `after=stage` when there are more,
naming the environment it follows (left out, the call is refused naming them;
nothing goes after `prod`). The same call with `after` moves an existing one.
`promote` names the target: it takes only the release the environment before it
serves, and `from`, when you give it, must be that environment. With `dev`,
`stage`, `prod`, promote to `stage` first, then to `prod`. A refusal names the
environment the release must come from.

`publish` takes `files` inline, an `archive` (a zip or gzipped tar managed
resource), or a `folder` of managed resources, which is how a script's build
output reaches a site. It always lands in `dev`. `promote` and `rollback` only move
an environment's pointer: no file is copied and the change shows at once.
`rollback` returns to a release that environment served before.

A file of `files` takes `content_ref` in place of `content`: a managed resource,
`mcp:resource:<id>` or its `mcp://` URI, whose bytes become the file, a binary file
included, so a built file never passes through your context. With `base` it changes
that one file and leaves the rest:

```
manage_site command=publish site=marketing base=4 files=[{"path":"app.js","content_ref":"mcp:resource:res_123"}]
```

It is read as you, only once you may publish, under the per-file limit; a resource
you cannot read is refused as a missing one is. Send `content` or `content_ref`,
never both. The answer's `served_note` says dev now serves those files to everyone
who can open dev; nothing is written to your library.

### Addresses

| Address | What answers |
|---|---|
| `https://<site>.<pages_domain>/` | The main address: one environment the owner chooses (`prod` on a new site), or none, when it answers "Nothing is published here". Private |
| `https://<site>--<env>.<pages_domain>/` | That environment. Private |
| A domain added to an environment | That environment: private, or public when set public |

Where an administrator chose a Site routing script (Admin > Settings >
Integrations), the platform hands it every one of these hostnames to route
through the deployment's ingress. `get`, `domains` and `add_domain` then carry
`routing` on each domain (`pages_routing` by environment for the pages
addresses): `pending` until the script answers, then `ready` or `failed` with
its message. A domain you add is saved at once and reads `pending`; tell the
person it routes once it reads `ready`, and pass on a `failed` message as it is.
A script may also answer `pending` itself, for a certificate that is still being
issued: `routing` then has its message and `pending_since`, the platform asks it
again by itself, and there is nothing to do but wait. `overdue: true` is one that
has waited for more than an hour: pass its message on, as for a `failed` one.
With no script chosen there is no `routing`, and a person adds the ingress.

`set_environment ... main=true` gives an environment the main address, and
`update main_environment=""` gives it to none; both are the owner's or an
administrator's. Every environment keeps its `<site>--<env>` address. A site or
environment whose address would be longer than 63 characters is refused with the
reason, and so is a site name of two characters: `ab--prod` has `--` as its 3rd
and 4th characters, a form DNS reserves and certificate authorities refuse.

`get` answers `addresses`, where people reach each environment (its public
domain first, then its other domains, otherwise its address on the pages domain),
`production_address`, the address of the environment holding the main address,
and `pages_addresses`, each
environment's `<site>--<env>` or main address, which answers only where the
deployment's ingress routes it. Give people the address in `addresses`. A site
named with two characters before that rule has no pages address for its
environments other than the main one, and `get` says so in `address_note`: give
those environments a domain. Of a site the person can open nothing of, `get`
answers its name and its owner, whom they can ask, and every other command
answers that there is no such site.

`list` holds the sites the person can open, and takes `query`,
`limit` (at most 200) and `offset`. A site matches when every word of `query` is
in its name, its description or a domain of its own, or in its owner's address
before the @; a word with an @ is compared with the whole address. `list`
answers the page of `sites`, `total`, how many sites match, and
`production_addresses`, each listed site's production address by name. An
endpoint's answer on a site's or an application's address is sent compressed
when the client accepts it, unless it may hold one of the platform's tokens.

### Private and public

Access is per address. **Every address on the pages domain** (the main address and
each `<site>--<env>`) is private: it asks for the platform's sign-in and opens only
for administrators, the owner, the people who manage the site and whoever the
environment is shared with. A site linked to a project can be shared with the
project's team as one grant (`manage_site command=grant site=... project=<id>`,
`level=view` or `manage`, `revoke` with `project=` to remove it): it follows the
team as people join and leave, manage reaches only the Leads and Members named by
address while everyone else on the team views, a view grant may name
`environments`, and the grant goes when the project unlinks the site. **Only an added domain can be public**, opening for
anyone at that hostname; the site builds any sign-in it wants itself. No domain is
needed for people who sign in. A domain is added private unless `public=true` is
asked for, and `set_domain hostname=... public=true` (or `false`) changes it later.
`set_environment` with `public` is refused: public is a setting of a domain. Only
the owner or an administrator makes a domain public; where the environment
requires approval, the request waits in `manage_approval`, and the same request
after approval makes it public. Anyone who manages the site makes one private.

Each environment says who may release into it: `who_may_release` on
`set_environment` is `people` (the default past dev) or `anyone`. An environment
may also still require approval, which only older ones do. It is then reached
only by `promote`: an administrator's
promote records its own approval, and anyone else's files a request in
`manage_approval` and goes through when they promote again after it is approved.

`default`, the old name of `dev`, is read as `dev` for one minor release, and the
answer carries a `note`.

### Changing a site

Do not resend a site to change it. `manage_site` reads and edits its files in place.
`path` names what to work on, in `environment` (`dev` when left out):

| `path` | What it names |
|---|---|
| `pricing/index.html` | one file, by its path from the site's root |
| `docs/` | the files in a folder |
| left out | every file of the site |

```
manage_site command=outline site=marketing
manage_site command=locate  site=marketing find="From $99"
manage_site command=patch   site=marketing path=pricing/index.html
            base_version=41 note="Fix the pricing headline"
            edits=[{"find":"From $99","replace":"From $89"}]
manage_site command=promote site=marketing from=dev to=prod
```

| Argument | What it is |
|---|---|
| `base_version` | patch: the release you read; a moved one is refused and nothing is written |
| `note` | patch: what the release is for |
| `dry_run` | patch: reports the diff and creates no release |
| `from_version`, `to_version` | diff: two release numbers |
| `release` | locate, get_content: with `offset`, the release the answer before named |

`outline` on a folder or the whole site lists its files, with `limit` and `offset`; on
a file, its headings. `locate` on one searches every text file, those `path_pattern`
matches when it is given, and reports `files_scanned` and `files_skipped`; its first
page names every file with a match and how many it has, in `matching_files`. `diff` on
one names the files changed, added and removed; on a file it is a unified diff.

Edits land only on `dev`, and `promote` moves the result to any other environment.
So a change spread over several patches reaches people in one step. Every other
environment can be read here and not changed. Patching and earlier releases need manage access.

One `patch` edits several files and makes one release, or none. The same edits
across a folder, or the whole site, narrowed with `path_pattern`; or different
edits for named files:

```
manage_site command=patch site=marketing path_pattern=*.html dry_run=true
  edits=[{"find":"</head>","replace":"<meta name=\"robots\" content=\"all\"></head>"}]
manage_site command=patch site=marketing
  file_edits=[{"path":"index.html","edits":[...]},{"path":"css/site.css","edits":[...]}]
```

Across a folder a file with no match is left alone and counted; a file you name
must match. An ambiguous match in any file refuses the whole call, naming each.

`publish` answers how many redirect and header rules the release has and which were
added or removed since the one before; `verbose=true` lists them all. `patch` covers
text. For new files, binaries and deletions, `publish` with `base` overlays that release, which must be
the one `dev` serves now:

```
manage_site command=publish site=marketing base=42 note="New pricing page"
  files=[{"path":"pricing/index.html","content":"..."},{"path":"old.html","delete":true}]
```

Everything you do not send carries over and is not stored again, so a change costs
what the change costs. The `_redirects` file reads and patches as the rules it
became, without any comments the original held.

### Maps on a site

A site's page that draws a map loads the map runtime and basemap from the
platform's address, which serves them only to the sites an administrator lists
in Admin > Settings > Maps. mcp:knowledge_page:platform-maps#maps-in-hosted-sites
says how, and what the refusal looks like.

### Layouts and generated pages

A site with a `_layouts/` folder is rendered when it is published, with no build
tool. A site without one is served exactly as published.

| In the source | What it is |
|---|---|
| `_layouts/<name>.html` | A Liquid layout. `{{ content }}` is what it wraps; its own front matter can name a parent `layout`. |
| `_includes/<file>` | `{% include "nav.html", title: page.title %}` shares the page's variables; `render` sees only its arguments. |
| `_data/<collection>/<file>` | One record per file: JSON, YAML, or Markdown with front matter. `slug` defaults to the file name. `site.data.<collection>` is the list. Only folders are read: a file directly under `_data` is ignored. Publish `warnings` name it, and any `site.data.<name>` with no folder. |
| Any `.html`, `.md`, `.xml`, `.json` or `.txt` with front matter | A page. Without front matter a file is copied as it is. |

Front matter keys: `layout`, `title`, `permalink`, `date`, `tags`, `categories`,
`draft` (not published), `for_each`, `per_page`, and `liquid: false` to leave a body
containing `{{` alone, such as a page using another template syntax.

```yaml
---
layout: base
for_each: products
permalink: /products/{{ item.slug }}/
---
<h1>{{ item.name }}</h1>
```

That is one page per record, with the record as `item`. `for_each: tags` or
`categories` makes one page per value, where `item` has `name`, `slug` and `pages`;
when the site has a collection of that name (a `_data` or content folder), the
collection wins, and a publish whose pages also carry the field warns of the clash.
Add `per_page: 20` for paged lists: `paginator` has `items`, `page`, `per_page`,
`total_pages`, `total_items`, `previous_page` and `next_page`, and the permalink
uses `{{ paginator.page }}`. A sitemap or feed is an ordinary `.xml` or `.json` page
looping over `site.data.<collection>`, `site.pages` or `site.tags`.

The source is what you edit: `path` names `_layouts/`, records and
page templates, and the output follows in the same release. A patch re-renders only
what read the file you changed, and `dry_run` reports the output paths it would add,
change and remove (`outputs`, with the total in `outputs_changed`) and any
template error without writing anything. To read a generated page, pass
`rendered=true` to `get_content`, `outline`, `locate` or `stats`, which reads every
page of the release, the ones made from a content collection included; `diff` with it is
one page's change between two releases as they serve it. It is read-only, and
you edit its source. Everyone who manages the site reads source;
someone with view reads what is served. Source is never served, because the site is
served from the rendered output alone.

**After changing a layout or an include, compare what is served.** `compare` lists which
pages came out different, with the first differing lines of each side, which differ in
whitespace alone, and how many are identical, so a footer that vanished from one page is
seen without reading every page:

```
manage_site command=compare site=marketing
manage_site command=compare site=marketing from=prod to=dev change=different
manage_site command=compare site=marketing from=prod to=marketing-redesign/dev path_pattern=blog/**/*.html
```

`to` is dev and `from` the release dev's was made from when left out; each takes a release
number, an environment, or a branch's as `<branch>/dev`. Pages made from content records
are compared between two environments only. Run it before asking a person to promote, and
tell them what it found.

A template error refuses the release, names every file and line that failed, and the
environment does not move. A render is a function of the source tree alone, with no
network or clock, so `{{ "now" | date }}` is refused: use a date from a page or
record. A range such as `(1..n)` works only in a `for` tag. Its bounds, and a loop's
`limit`, `offset` and `cols`, are whole numbers: a literal, a `size`, integer arithmetic
(`plus`, `minus`, `times`, `divided_by`, `modulo`) or a whole number in a record. A float
such as `6 | divided_by: 2.0` is refused as a bound; `| floor` makes it one. Each render
has limits on loop iterations, include depth and bytes; going past one fails that page.

### TypeScript, TSX and JSX

A site written in TypeScript or JSX keeps its source in the site: a `_build.json` at
the release root compiles it when it is published, with no Node, npm or build tool.
A release without `_build.json` is published exactly as before.

```json
{
  "entries": ["app.tsx", "admin/admin.tsx"],
  "imports": {
    "react": "https://esm.sh/react@18.3.1",
    "react-dom/client": "https://esm.sh/react-dom@18.3.1/client?deps=react@18.3.1",
    "react-router-dom": "https://esm.sh/react-router-dom@6.28.0?deps=react@18.3.1,react-dom@18.3.1",
    "@/": "/src/"
  },
  "define": { "import.meta.env.DEV": false, "import.meta.env.VITE_API_BASE_URL": "/api" },
  "remote": "external",
  "sourcemap": "private"
}
```

| Key | What it does |
|---|---|
| `entries` | The files compiled. Each, with the local modules it imports, becomes an ES module at the same path ending `.js`: `app.tsx` is served as `/app.js`, so the page loads `<script type="module" src="/app.js">`. An entry may be TypeScript, JSX or JavaScript (`.ts`, `.tsx`, `.jsx`, `.mts`, `.cts`, `.js`, `.mjs`). An item may instead be an object naming the file it compiles to, `{"entry": "src/app.js", "output": "/app.js"}`; a `.js` entry must name one, since its default output is its own path, and a publish without it is refused, naming the file. Two entries with one output are refused, naming both. A CSS file an entry imports becomes `app.css` beside its output (name the imported stylesheet something else, such as `styles.css`, or it collides with that output); its `url()` references are left as written. |
| `imports` | Where each library comes from: a package name, or a prefix ending `/`, mapped to an `https` URL at an exact version (`@18.3.1`; `@18` or `@^18` is refused). A path inside a mapped package follows its URL: with `react` mapped, `react/jsx-runtime` is `https://esm.sh/react@18.3.1/jsx-runtime`. A prefix may instead map to a folder of the site, written from its root: `"@/": "/src/"` makes `@/components/Button` the local file `/src/components/Button.tsx`, as `tsconfig` paths do. `"@/": "/../"` and `"@/": "src/"` are refused. An import of a name not mapped refuses the publish, naming it. There is no npm install and no `node_modules`. |
| `imports_from` | `"package.json"` generates the imports map at every publish from `package.json` and the lockfile (`package-lock.json`, `pnpm-lock.yaml` or `yarn.lock`), as `manage_site imports` proposes it; an entry you write in `imports` wins, and a library written there publishes though the lockfile does not lock it. |
| `define` | Replaces `import.meta.env.X` or `process.env.X` with a JSON value (a string, number, `true`, `false` or `null`). A read of an `import.meta.env.X` that `define` does not set refuses the publish, naming the file, line and key, rather than compiling into a page that throws. The values are the same in every environment: a release is promoted unchanged, so a value that differs per environment comes from an application endpoint read when the page starts. |
| `remote` | `external` (the default) leaves URL imports as URLs, which the browser loads from the CDN; the compile reads nothing from the network. `bundle` fetches them at publish and bundles them into the output, so the site loads nothing from a CDN. |
| `splitting` | `true` (the default) puts what an entry loads by `import()` (`React.lazy(() => import("./pages/Reports"))`) in chunks of its own under `/_chunks/`, named by a hash of their content, loaded when first used. An entry with no dynamic import is one file, as before. `false` compiles each entry into one file. |
| `sourcemap` | `true` writes `app.js.map` beside each output, holding the source text, served to anyone. `"private"` writes the same maps and serves them only to the people who manage the site, on the environment's own address while signed in there (`/_signin`); anyone else gets 404. `false` writes none. |
| `minify` | `true` shortens the output. |
| `tailwind` | An exact Tailwind CSS 4 version (`"4.1.13"`): the stylesheet holding `@import "tailwindcss"` is compiled by Tailwind at publish, in the platform, and its output takes its place. `tailwind_input` names that stylesheet when it is not an entry's own. Configure in CSS with `@theme`, `@custom-variant` and `@utility`; `@plugin` and `@config` refuse the publish, since no code from the site runs. |
| `budgets` | `{"app.tsx": {"js_gzip": "300KB"}}`: a publish whose entry is larger than its budget (`js`, `js_gzip`, `css`, `css_gzip`, a size such as `"300KB"` at 1024 bytes to the KB, or a number of bytes) warns in its result; it is not refused. `js` and `js_gzip` measure what loads at start: the entry's script and the chunks it imports statically. |
| `singletons` | Packages only one copy of which may load, beside `react` and `react-dom`. |
| `exclude` | Globs of files kept as source and never served: `["e2e/**", "docs/**"]`. |
| `typecheck` | `{"tsconfig": "tsconfig.json"}` type-checks each release after it publishes, with that project file (a `.json` path in the site; `tsconfig.json` when left out). See Type checks below. |

Local imports start `./`, `../` or `/` and resolve inside the site, trying the path,
then `.tsx`, `.ts`, `.jsx`, `.js`, `.mjs`, `.json` and `.css`, then the folder's `index`
file. A `.js` file may hold JSX. An import that leaves the site is refused. Source is
never served: the `.ts`, `.tsx`, `.jsx` files, every entry (a `.js` entry too), `_build.json`, a project's package and
tooling files at the root (`package.json`, the lockfiles, `tsconfig*.json`,
`*.config.{js,ts,mjs,cjs,mts,cts}`, `.nvmrc`, `.eslintrc*`, `.prettierrc*`) and what
`exclude` names. They read and patch like any source file.
`.npmrc` is refused at publish: it often holds a registry token. A file in the release
at an output's path (an `app.js` beside `app.tsx`, or anything under `_chunks/`)
refuses the publish, naming both, including when a publish with `base` adds the file
and the entry itself is unchanged.

One copy of React across CDN libraries: on esm.sh every library that uses React is
built against its own copy unless its URL pins the same versions with `?deps=`, and two
copies make hooks fail when the page runs ("Invalid hook call"). Give each library that
uses React `?deps=react@18.3.1,react-dom@18.3.1`, and `react-dom/client`
`?deps=react@18.3.1`. A URL with a query does not pass its path on to subpaths, so
`react-dom/client` and `@hookform/resolvers/zod` need keys of their own. A publish in
`external` mode refuses a map that would load two copies: two URLs naming React at
different versions, a `deps` pin of another version, or an esm.sh URL for a package that
peers on React without pinning it (peers read from the lockfile, else from the npm
registry), naming the URL and the package. `manage_site imports` writes such a map for
you.

A library stylesheet a component imports (`import "some-editor/style.css"`), mapped to a
URL in `external` mode, becomes an `@import` of that URL at the top of the entry's
stylesheet, since a browser refuses a stylesheet loaded as a module. The page links the
entry's `.css` output (`app.css`), which is written when the entry had no stylesheet of
its own. In `bundle` mode the fetched stylesheet is bundled into it.

The compile defines `import.meta.site` as `{ release, published_at, site }`: the
release's number, when it was published, and the site's name. It describes the release,
not the environment, so a release promoted elsewhere serves the same bytes. Show it as a
build number: `` `${config.version}+r${import.meta.site.release}` ``.

Chunks are served with `Cache-Control: public, max-age=31536000, immutable`; an entry
is revalidated, which is how a page picks up the chunk names of a new release. A page
still running release N after N+1 is published can load a chunk N has and N+1 does not:
it is served from one of the five releases before the current one, while they are kept.
After that, a lazy route can fail with "Failed to fetch dynamically imported module";
the usual remedy is to reload the page when a dynamic import fails.

A publish, a patch and a dry run report what each entry compiled to, in `builds`: each
output with its bytes and gzip bytes and, against the release before, its change
(`app.js 412 KB → 498 KB (+86 KB)`; a chunk is compared by its name without the hash),
and what loads when the page starts, the entry's script and the chunks it imports
statically: its size (`start_bytes`, `start_gzip_bytes`), the URLs it imports
(`start_imports`) and the inputs contributing most bytes to it (`largest_inputs`); a
chunk reached only through `import()` is left out of these, and `largest_inputs_lazy`
names what makes those chunks big. It also lists any budget the start exceeds. `manage_site build_report` reads a release's report later, and
`manage_site symbolicate` with `stack` maps a stack trace from the minified output to
original files, lines and columns through the release's maps.

A compile error refuses the release, naming every file, line and column, and the
environment does not move. A patch compiles again only the entries that read the file
you changed (an entry that reads `import.meta.site` compiles at every publish), and
`dry_run` reports `outputs_changed`, `builds` and any compile error without writing a
release; before an environment's first release it reports `release: null`. The render limits cover the compile: the modules and bytes one entry may read,
the bytes it may write, and the time; a Tailwind run has limits on time, candidates and
output of its own, and a refusal names the one it hit.

Types are removed at publish, not verified, so a type error publishes. A site that
sets `typecheck` in `_build.json` has each release type-checked after it publishes,
by TypeScript 7 in the platform:

- It is a check, not a gate. The release publishes and the environment moves
  whatever the check finds. `manage_site publish` reports the queued check as
  `typecheck: {id, status}`; checks run one at a time, so a result can take minutes on a busy
  deployment, or on a small one: a check holds as much of the platform's CPU as it gets,
  and preparing the compiler alone can take a minute or more where the deployment keeps no
  compilation cache. A finished check reports `duration_ms` and `compile_ms`, the part of
  it spent preparing the compiler.
- Dependency types come from the lockfile in the site (`package-lock.json`,
  `pnpm-lock.yaml` or a Yarn 1 `yarn.lock`): each package at its locked version,
  verified against the lockfile's SHA-256 or stronger integrity hash (a package
  locked with a SHA-1 hash alone is listed as `unverifiable` and not read), with only its `package.json` and
  declaration (`.d.ts`, `.d.mts`, `.d.cts`) files read. No install script runs. A Yarn 2+ lockfile cannot be verified
  and fails the check; use one of the others. A package the code imports that the
  lockfile does not lock is listed as `missing`; add it to `package.json` and the
  lockfile.
- `manage_site build_report` shows the release's newest check under `typecheck`:
  `clean`, `errors` with each error's file, line, column, code and message (an error
  about the project rather than a file has no file: TS18003 is an `include` that matches
  no file in the release, TS6053 an `extends` naming a file the release lacks, TS5110 an
  option the compiler refuses),
  `over_limit` (the compiler needed more memory than the deployment allows),
  `unsupported` or `failed` with the reason (a compiler that crashed is reported with
  its own panic message, one that exited without an error with what it wrote). `queued` or `running` means it has not finished; read it
  again later. A tsconfig's `include` may name files, directories or globs.
- `unsupported` is a tsconfig that is not in the release at the path `_build.json`
  names, or one that sets `compilerOptions.baseUrl`, which TypeScript 7 no longer
  reads: replace it with `paths` entries that start with `./`.
- `manage_site typecheck site=<site>` runs the check again (`release` defaults to the
  one `environment` serves, `dev` unless named). Fix the errors in the source, publish
  again, and read the new release's report.

PostCSS, Sass, Vue and Svelte single-file components need a JavaScript
toolchain and are not compiled; write the CSS, or import CSS files from an entry.


#### JavaScript without types

A site in plain JavaScript bundles its modules the same way: name the first file
as an entry with the output the page loads, and keep the modules it imports
unserved with `exclude`.

```json
{
  "entries": [{"entry": "src/app.js", "output": "/app.js"}],
  "exclude": ["src/**"]
}
```

```
index.html      <script type="module" src="/app.js"></script>
src/app.js      import { list } from "./list.js"; import { fmt } from "./format.js"; ...
src/list.js
src/format.js
```

The publish writes one bundle at `/app.js`; `/src/app.js` answers 404 because it is
an entry, and `exclude` keeps `/src/list.js` and `/src/format.js` from being served
as well. Without `exclude`, a `.js` file that is not an entry is served as written.

### Branches

When a person wants to rework a site without touching it, a redesign or a campaign
that takes weeks, start a branch. It is a separate site with the original's files, its
own addresses and its own releases, and the original goes on being published to. For a
change you finish in one sitting, publish to the site's own `dev` instead.

```
manage_site command=create name=marketing-2026 branch_of=marketing from=prod
manage_site command=publish site=marketing-2026 base=1 files=[...]
manage_site command=branch_check site=marketing-2026
manage_site command=release_branch site=marketing-2026 note="The 2026 redesign"
```

- `branch_of` is the original, which the person must manage. `from` is `prod` (the
  default: what people see), `dev` or `empty`. Release 1 holds the same files. Grants,
  domains and application membership are not copied, so a page calling `/endpoints/` gets
  no answer on the branch until its environment is added to an application.
- **Run `branch_check` before you release.** `changes` are the files the original
  changed since the branch started. A release replaces them with the branch's and merges
  nothing, so for each one whose `here` is `changed`, `unchanged` or `missing`, copy the
  change into the branch or ask the person whether to drop it. `missing_pages` are pages
  people can open now that the branch has no page or redirect for: publish the suggested
  redirects in the branch's `_redirects`, keeping the rules it has, or ask which pages are
  meant to go.
- `release_branch` makes one release of the original with the branch's files and
  redirects. It lands in the original's `dev` and nowhere else, so give the person that
  address; they promote it as any release. It needs manage access to both sites. To undo it,
  roll the original back.
- `close_branch` ends a branch without releasing it. A released or closed branch is
  read-only for good: make later changes in the original, or start another branch.
- A branch cannot be branched, and deleting the original makes its branches
  ordinary sites.

### A new site from one that works

For a second site of the same kind (another event, brand or client), copy one the
person manages. The two are separate from then on; for a rework that goes back into the
original, use a branch.

```
manage_site command=create name=harbor-events copy_of=harbor from=prod
  files=[{"path":"_data/site.json","content":"{\"name\":\"Harbor Events\"}"}]
```

- `from` is `prod` (the default) or `dev`. The copy lands in the new site's `dev` and
  nothing is promoted. `files` and `delete` change it in the same call: send what must
  differ (name, contact, colors, analytics ids) there, so the original's never show.
- **Both sites read the same resource folders** until you mount others with
  `manage_site update media=[...]`. Do it before anyone edits, or a post written for one
  appears on both.
- `not_copied` names the original's domains, access and applications. Ask which the new
  site needs; a page that calls `/endpoints/` gets no answer until its environment is in
  an application.
- Search the copy for the original's name and address (`locate`) before you promote.

### A site's guide

`AGENTS.md` at a site's root is the site's guide for whoever works on it next: how it
is built, where its settings live, which libraries are pinned and why, what not to
touch. It is never served, whatever else the site holds, and it is versioned with the
release. `manage_site get` returns it, and the first `manage_site` read of its files, patch or
publish on a site in a session carries it in the result as
`site_guide`. Read it before you change the site, and keep it current when you change
how the site is built, what it loads or where its settings live.

### Who has access

`grant` names **who** and **which environments**:

```
manage_site command=grant site=intranet persona=management-team environments=["prod"]
manage_site command=grant site=cool-site email=client@example.com level=view environments=["stage"]
manage_site command=grant site=cool-site email=dev@example.com level=manage
manage_site command=revoke site=intranet persona=management-team
```

`view` opens the private environments it names (none named is every private
environment) and changes nothing, so a client
on an external persona can have it, and anyone who manages the site can give it. A
**persona** is always given view and is matched on every request against the
personas the viewer holds, so moving someone out of it applies on their next request.
`manage` is for a person, site-wide: it publishes and edits `dev`, promotes, rolls
back, adds domains and shares; it is for internal people, and only the owner or an
administrator adds it. `set_environment ... internal_view=true` opens one private
environment to everyone internal, for an intranet.

A person finds the environments a grant opens for them on the portal's Home,
under **Sites shared with you**, each with its address, which opens it, an
external person included: the Sites area is for people who publish and manage
sites and stays closed to an external persona. Nothing else of the site is
listed there, not its other environments and not who else it is shared with
(`GET /api/v1/portal/shared-sites`, #2718).

A signed-in person without access to an environment sees a page that offers
to ask the owner for access, at most three times a day. The owner answers in the
portal's Inbox.

Most changes of a site made in the portal can be undone there for 10 minutes by
the person who made them, unless someone changed the same thing since. What you
change with `manage_site` has no such undo: `rollback` returns an environment to
an earlier release.

### Inside a private environment

The platform decides who may open an environment; anything finer is the site's.
A private environment answers `/_viewer` with the signed-in person (`email`,
`user_id`, `persona`, `name`), so the site's script knows who is there; at a public
domain it answers 401, nobody signed in. When the environment is a part of an
application (`manage_application add_part kind=site part_id="<site>/<environment>"`),
its hosts also serve that application's endpoints at `/endpoints/<name>/...`, run
as the signed-in person (`req["caller"]`) in the application environment of the
environment's name, so the site enforces its own rules on the server. Only requests the browser marks as coming from the site's own origin
carry the viewer.

An environment's tile in the portal is drawn as the site's owner sees it
(#2747): `/_viewer` names the owner and the page's GET and HEAD requests to
`/endpoints/` run as them, with `req["caller"]["auth_type"]` set to
`site_tile` and the run's audit row marked `tile_draw`. Any other method answers
405 while a tile is drawn, so keep a GET handler free of writes. An owner the
directory no longer holds draws the page for nobody (`/_viewer` and the
endpoints answer 401). A file the page loads is answered to the tile up to
16 MiB (#2721): a larger image is answered 413 and the tile is drawn without
it, a video gets its first 16 MiB as a range, and an `index.html` larger than
that cannot be drawn, so keep a first screen's images under the bound.

### What a release holds

| File | Meaning |
|---|---|
| `_redirects` | The redirect map, not served: `from to [status]`, with `/old/*` and `:splat`. Status 200 is a rewrite: the path is answered in place, with status 200, by the file of this site the target names, which is how a single-page application answers its routes (`/* /index.html 200`); a file the release holds still answers itself, and a rewrite to a file the release lacks is the 404 page |
| `_headers` | The headers each path is served with, not served: a path line (`/*`), then indented `Name: value` lines. Only `Content-Security-Policy`, `Content-Security-Policy-Report-Only`, `Permissions-Policy`, `Cross-Origin-Opener-Policy`, `Cross-Origin-Embedder-Policy`, `Cross-Origin-Resource-Policy`, `X-Frame-Options` and `Referrer-Policy` (a standard policy, or a comma-separated fallback list, replacing the default `strict-origin-when-cross-origin`); anything else refuses the publish naming the line. A release declaring no framing rule is served with `frame-ancestors 'self'`. `capture` draws the page under its `Content-Security-Policy` and lists in `blocked` what that stopped, with the hash that allows an inline script |
| `_build.json` | Compiles the release's TypeScript, TSX and JSX at publish, not served; see TypeScript, TSX and JSX above |
| `AGENTS.md` | The site's guide, never served; see A site's guide above |
| `_layouts/`, `_includes/`, `_data/` | The render's templates and records, never served, whether or not the site uses Liquid |
| `404.html` | Served with status 404 for a path nothing answers |
| `index.html` in a folder | The folder's address |
| `name.html` | Also answers at `/name` |

A file whose name carries a content hash (`site.3f2a9c1b.css`), and every file under
`/_chunks/`, is served as immutable. Dotted paths other than `.well-known` are refused, so a source tree's
`.env` or `.git` cannot become a public address. Text files are compressed with
gzip and brotli when published.

### Releases kept

Each environment keeps its last `keep_releases` distinct releases: the deployment's
default (50 unless an administrator changed it in Admin > Settings > Sites), or its
own, set with `set_environment keep_releases=N` (`0` keeps every release,
`"default"` returns to the default). Only the owner or an administrator changes it,
since lowering it removes rollback history. A daily cleanup removes every release no
environment keeps, and the files only those releases held; a release an application
release pins, one a pending approval names, or one an open branch started from always
stays. A removed release keeps
its record, marked `pruned`, and can no longer be served, compared, promoted or
rolled back to. `get` shows each environment's `keep_releases` and how many
releases it keeps now (`releases_kept`). A publish and the cleanup never work on one
site's stored files at once: the cleanup leaves a site alone while a publish writes
to it, and a publish that starts while the cleanup is deleting waits up to a minute,
then is refused, asking you to publish again in a few minutes. Nothing was published;
send the same publish again.

`releases` answers 20 at a time, newest first, with `total`; `limit` (at most 200)
and `offset` page it, and each release's `served_by` names the environments serving
it now. It gives each release's `changes` from the release numbered before it: the
files `added`, `changed` and `removed` and the `size_change` in bytes. To say what a
release changed, read those, and `compare` with the release before it for the
paths; a release with no `changes` came after a removed one, so there is nothing to
count it against.

`export` files a zip of a release in your library and answers its `reference` and a
`download_link`. Do it only when the person asks for a copy of a release: to change a
site, edit dev in place. Name the release by `environment` or by `release`:

```
manage_site command=export site=marketing environment=prod
manage_site command=export site=marketing release=12 rendered=false
```

`rendered` (default `true`) zips the pages as served; `false` zips the source, which
`publish archive=` takes back as the same release. It lands at
`exports/sites/<site>/<site>-<n>.zip` (`-source` for the source) unless you give
`path` and `filename`; a name already taken is refused. Only people who can edit the
site export it. Nobody else sees the zip until it is shared; the answer says when the
folder you named is one a site serves. A script run may export too, with its author's
access: the zip lands in the author's library, the answer has no `download_link`, and
because a name is never replaced the script gives a `filename` of its own, such as one with
the date. Pages made from a content folder are not in a
release: `left_out` names the folders the environment serves them from and, for served pages, the pages left out.

### Content folders

A mount with `content: true` is a folder of records the site's templates make pages
from, with no release (#2955). What to keep there, and why an automation or an
editor never releases, is on mcp:knowledge_page:platform-building-a-website; a whole
editor is on mcp:knowledge_page:platform-building-a-cms.

```
manage_site command=update site=harbor
  media=[{"prefix":"/content/","scope":"global","folder":"sites/harbor/live","content":true}]
```

- Each folder directly in it is a collection, and each `.json`, `.yaml`, `.yml` or
  `.md` file directly in that folder a record: `posts/opening.json` is one of
  `site.data.posts`, and `for_each: posts` makes a page of it. A collection that
  does not exist is empty. Other files (pictures) are served under the prefix;
  records never are.
- The release needs a `_layouts/` folder. A collection is in the release's `_data` or
  in a content folder, never both; moving one from `_data` changes no template.
- A record added, changed or deleted shows in a few seconds. An unchanged page is
  not rendered again.
- **A record is not code.** Its text is escaped wherever a template puts it. HTML in
  it keeps ordinary markup and loses scripts, event handlers, frames, forms and
  styles. A record cannot take an address that is in use, or one whose ending its
  template's `permalink` does not name.
- **A record that fails breaks nothing.** The last good page stays up, every other
  record is rendered, and `get` names the record, line and reason under the
  environment's `content.failures`, as the portal does.
- A publish, promote or rollback renders the release with the target's content
  first, and is refused, naming the record, when it does not render. So a release
  that breaks on real content never goes live. Rolling back keeps the content.
- A publish with `dry_run` renders the release with the target environment's
  records too, and stores nothing. The pages they make are listed under
  `outputs.from_content` (`pages`, `total`, `collections`, `templates`), never as
  removed; a page whose record is gone is in `outputs.removed` and
  `from_content.removed`.
- Anyone who can write to the folder can publish to the site, so its permissions
  are the site's.

### Each environment's folders

An environment may put a folder of its own behind one of the site's prefixes
(#2956), so `dev` or a `preview` shows drafts and `prod` what is live:

```
manage_site command=set_environment site=harbor environment=preview
  media=[{"prefix":"/content/","scope":"global","folder":"sites/harbor/preview"}]
```

Whether the folder's records are pages (`content`) is the environment's own: left out
it stays what it is at the prefix, and `{"prefix":"/content/","content":true}` changes
only that. `get` lists what each environment serves at every prefix in `folders`.
A prefix with neither goes back to the site's. Promote and rollback never change
it, a rename keeps it, and removing the environment removes it. It changes what
people see, so it is decided like a release: yours waits on a person anywhere but
`dev`.

### Media folders

Images, video and downloads that do not change with the pages belong in a
managed-resource folder mounted at a URL prefix, not in releases:

```
manage_site command=update site=marketing
  media=[{"prefix":"/media/","scope":"global","folder":"sites/marketing/media"}]
```

`media` is every mount, at most 20, replacing the list (`[]` removes them all).
A mounted file answers on every environment after the release's own files, so a
release file at the same path wins, JSON, CSV and other text is sent compressed,
a name carrying a content hash is kept by browsers, and it is public at a public
domain: mounting publishes the folder, so it needs manage access to the site and
read access to the folder. Publish, promote and rollback leave media alone, it
counts toward no release limit, and a file replaced with `manage_resource
replace_content` shows at once, and a file moved out of the folder stops
answering at its old address. HTML, SVG, JavaScript and XML in a mount are sent
as downloads. A file in a mounted folder cannot be deleted unless forced.

### Offline, redirect, rename, remove, traffic

An environment other than `dev` can be taken offline or redirected for a while
without a release, and brought back; the release it points at is untouched.

```
manage_site command=set_environment site=marketing environment=prod status=offline
            message="Back at 2pm" back_at=2026-11-14T14:00:00Z    # every address answers 503
manage_site command=set_environment site=marketing environment=prod status=redirect
            redirect_to=https://status.example.com keep_path=true # every address answers 302
manage_site command=set_environment site=marketing environment=prod status=online
```

A redirect target is an `https://` address on another site. On an environment that
requires approval, a redirect by someone who is not an administrator waits in
Approvals. `rename_to` renames an environment between `dev` and `prod` (every
reference moves, its tile included; `mcp:site:<site>/<old>` references stop
resolving), and `remove_environment` removes one with no domain, no main
address, no application part and no job running, and deletes its tile. `get` answers `traffic`: the last 24 hours of requests
and latency (p50, p95, p99) for the site and per environment, which answers "is
the site slow" without Prometheus.

### Domains

`add_domain` maps a hostname to an environment, creating the environment when it
does not exist (placed with `after`), or an administrator's `application` maps
it to an application's endpoints and pages. The domain is private unless the
owner or an administrator asks for `public=true`: a
private one signs people in on that domain and sends them back to it. It routes
as soon as it is added. The platform does not check DNS, certificates or who
owns the name; a system administrator adds the ingress, and whoever owns the
domain points its DNS at the deployment. A site has at most 50 domains, and `dev`
cannot have one: it is where changes are made.

Which DNS record to create is the deployment administrator's to say.
`add_domain` answers it as `dns_instructions` filled in for the domain it added
(its zone, record name and the addresses the deployment's domains point at), for
a site or an application, with `dns_prompt`: text the person can paste into
their DNS provider's assistant to make exactly that change. `get` answers the
text to someone who manages the site, so you can answer "what do I set my DNS
to?" before anything is added, and both per domain not yet served in
`domain_dns`. Give the person that text as it is written. When there is no `dns_instructions`, say that
an administrator has not provided any, and that one can add them under Admin >
Settings > Sites. Never invent a record or a target, and never work one out from
another site's address.

### Moving a site here

When you hold a site's source, bring it in from the source instead, following
`mcp:knowledge_page:platform-sites-from-source`: its templates, records and media
stay maintainable, and nothing large passes through a tool call. `crawl` is for a
site whose source you do not have.

`crawl` copies a site into a release in `dev`: each page keeps its address, an address
that redirected becomes a redirect rule, and the sitemap and robots file come
along. So do the files each page loads: stylesheets and scripts (one linked as
`/site.css?ver=1.2` is copied as `site.css`, asked for with its query only when the
address without it fails, and the page keeps its link; one that redirects, as to a CDN, is
followed and its bytes copied), every
`srcset` candidate and lazy-loaded image (`data-src`, `data-srcset`,
`data-lazy-src`), and the fonts, images and imports a stylesheet, a `<style>`
element or a `style` attribute names. Two addresses of one file (`/` and
`/index.html`) are copied once; an address whose content differs from the copy kept, and
a file that could not be fetched, is listed in `skipped` with the reason. A link to a page with a query string, such
as `/search?q=1`, is not followed. `form_map` names, for a page path, the platform form that replaces that
page's `<form>` elements.

```
manage_site command=crawl site=marketing url=https://www.example.com/
  form_map={"/contact":"contact-form"}
```

A URL holding a user name or password is refused, and a release records only the
address it was copied from, without a query string.

Before a domain moves, check the old site's addresses against the new one:
`check_paths` takes up to 5,000 paths (or a text resource of them, one per line,
as `paths_ref`) and says what each gets from an environment, page, redirect with
its status and target, or not found, without fetching any.

```
manage_site command=check_paths site=marketing environment=prod
  paths=["/","/about/","/old/pricing.html"]
```

A public or bot-checked endpoint answers the sites its application holds without
listing them in `allowed_origins`, and a public form may be framed by them.

### In an application

`manage_application add_part kind=site part_id="<site>/<environment>"` makes one
environment a part, which serves the application's `/endpoints/` with its
cookies and viewer on the site's own address. The endpoints run in the
application environment of the site environment's name (#2709): `shop-web/dev`
calls the application's `dev`, with dev's release, variables and schema, and
`shop-web/prod` calls `prod`. A site environment whose name the application
has no environment of is refused as a part, naming the environment to add; one
renamed out of a match answers `/endpoints/...` with 404 and a body naming the
environment the application lacks, never another environment's endpoints. An
application environment a site part calls cannot be removed until the part is.
A part is linked (the default: moved only by `promote` and `rollback` here, or
by a release naming it in `move_sites`) or coupled (`release_mode=coupled`: it
moves when a release reaches the environment it calls, to what the site
environment before it serves, `dev` at the site's newest release, and that
environment's rollback returns it). A release into the application's first
environment moves the coupled part calling it; a promote into prod moves the
one calling prod, to the site release the source ran with that release.

An `_application` file at a release's root declares the application it is a
front end of and the contract versions it works with,
`{"application": "store", "contract": ">=2 <4"}`. It is kept on the release, not
served, and reads back like `_redirects`. A promote into an
environment that is a part of that application is refused when the range
excludes the application's contract.

### An application's own identity provider

An environment that is a part of an application may open to the people that
application's own OpenID Connect provider signs in, rather than to platform
users (#2878). The application environment names the provider
(`manage_application command=set_identity_provider`, with the client secret as a
stored secret allowed for `application_identity`), and the site environment sets
`access=application` (`manage_site command=set_environment`, or People sign in,
in the environment's settings in the portal); `access=platform`, the default,
keeps the platform's sign-in. With `access=application` a visitor with no
session is sent to `/_auth/app/start`, the site's grants and personas no longer
apply, `/_viewer` answers `auth_type` `application` with `issuer`, `subject`,
`email`, `email_verified`, `name` and `claims`, and the application's endpoints
bound with `auth_mode: "application"` run as that person. A request to
`/endpoints/` is admitted by the endpoint's own access mode, so another front
end's bearer token reaches it. They are not platform users and cannot open the
portal or any other site. Opening an environment that requires approval this
way, or an agent doing so outside dev, waits on a person in Approvals. The whole
walk-through is in mcp:knowledge_page:platform-public-applications.

The rest of building an application is in mcp:knowledge_page:platform-applications,
and every built-in page is listed in mcp:knowledge_page:platform-index.
