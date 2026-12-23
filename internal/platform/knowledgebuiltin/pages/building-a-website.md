# Building a website

Start here for any request for a website, a page, a blog or an online tool.
Choose the simplest of the five kinds below that does the job, and grow into the
next when the need is real.

## Two rules

**1. What can be a file is never an endpoint.** Use the first of these that works:

| | For | What a visit costs |
|---|---|---|
| 1. A page in a release | Pages that change with the design | A cached file |
| 2. A page rendered from a content folder | Posts, products, listings, events, people, banners, sitemaps, feeds | A cached file |
| 3. A data file the page loads | Search, finders, calculators, prices, status | A cached file |
| 4. An application endpoint | A write, a sign-in, anything private or different for each visitor, data that must be right to the second | A script run |

A blog post does not come from an endpoint, or from JavaScript that loads it after
the page opens: it is in the HTML, where a search engine, a link preview and a
slow phone find it.

**2. Content never releases.** A release changes the site's design or code, and a
person decides when it goes live. Saving a post, a price or a photo, by hand or by
an automation, writes a file and never calls `publish` or `promote`. Otherwise
every edit rebuilds the site, ships whatever code is half done, and is lost when
the code is rolled back. A small site that changes a few times a year may keep its
content in the release.

## Which kind

```mermaid
flowchart TD
  Q1{"Does anyone edit it<br/>more than a few times a year?"} -- no --> Q2{"More than a handful<br/>of pages?"}
  Q2 -- no --> K1["1. Static"]
  Q2 -- yes --> K2["2. Static with layouts"]
  Q1 -- yes --> Q3{"Do staff need an editor<br/>with drafts?"}
  Q3 -- no --> K3["3. Content site"]
  Q3 -- yes --> K4["4. CMS"]
  K1 & K2 & K3 & K4 -. "visitors buy, vote,<br/>sign in or send something" .-> K5["5. Add an application"]
```

## 1. Static

An event, a landing page, a few pages that rarely change. No application, no
database.

```
manage_site command=create name=gala description="The spring gala"
manage_site command=publish site=gala note="First version" files=[
  {"path":"index.html","content":"<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"><title>Spring gala</title></head><body><h1>Spring gala</h1><a href=\"/tickets\">Tickets</a></body></html>"},
  {"path":"tickets.html","content":"..."}]
```

Give the person dev's address and stop: they promote it. To change a page, patch it
(`manage_asset action=patch asset_id=mcp:site:gala/dev/index.html`).

**Grow** when the same header is in every file: move it into a layout.

## 2. Static with layouts

One header and footer, many pages. A `_layouts` folder makes the platform render
the site as it is published.

```
_layouts/base.html   <!doctype html><html lang="en"><head><title>{{ page.title }}</title></head><body>{{ content }}</body></html>
index.html           ---
                     layout: base
                     title: Harbor Dental
                     ---
                     <h1>Harbor Dental</h1>
```

**Grow** when someone asks to add or change something every week: move that
content out of the release.

## 3. Content site

A blog, news, events, staff, a catalog, a menu of the day. Each record is a file in a
managed-resource folder; the site's templates turn it into a page. Adding the file
publishes the page, and the listing, feed and sitemap with it, within seconds.

```mermaid
flowchart LR
  F["Content folder<br/>posts/opening.json"] --> R["Rendered with the<br/>site's templates"]
  T["Release<br/>templates and styles"] --> R
  R --> W["/posts/opening/<br/>a cached page"]
```

```
manage_resource action=create scope=global path=sites/harbor/live/posts filename=opening.json
  display_name="We are open" description="A post" content_type=application/json index=none
  content='{"title":"We are open","date":"2026-12-08","body":"<p>Come in.</p>"}'
manage_site command=update site=harbor
  media=[{"prefix":"/content/","scope":"global","folder":"sites/harbor/live","content":true}]
```

`post.html`, in the release beside a `_layouts/base.html`:

```html
---
layout: base
for_each: posts
permalink: /posts/{{ item.slug }}/
---
<h1>{{ item.title }}</h1>
{{ item.body }}
```

and a listing on any page:

```html
{% assign posts = site.data.posts | sort: "date" | reverse -%}
{% for post in posts limit: 10 %}<a href="/posts/{{ post.slug }}/">{{ post.title }}</a>{% endfor %}
```

Every front matter value of a `for_each` page is rendered for each output, so
`title: "{{ item.title }} | Gala"` reaches the layout's `{{ page.title }}` as the
post's own title, and `page.permalink` is the output's address. A value that does
not render fails the publish naming the page and the key; an output that still
holds `{{ ... }}` is listed in the publish's `warnings`.

To add an include and use it in the same change, send one patch with a `files`
entry that creates it (`{"path": "_includes/banner.html", "create": true,
"content": "..."}`) beside the edits of the pages that include it: one release.
A `locate` across the whole site that answers `truncated` gives a `next_offset`;
call it again with that `offset` and the `version` it answered.

A record is JSON, YAML or Markdown with front matter; `slug` is its file name. To
change a post, replace its file (`manage_resource replace_content`); to take it down,
delete it (`force=true`). A person does the same on the portal's Resources page, and
an automation does it with `platform.call("manage_resource", ...)`. Anyone who can
write to the folder publishes, so set the folder's permissions first.

To publish at a time, write the file now with `visible_from`, and `visible_until` to take
it down: `visible_from="2026-12-24T09:00:00-08:00"` on `create` or `update`, always with
the zone. Until then no page, listing, feed or address on the site shows it, and an
image or a file served from a folder waits the same way. Nothing needs a schedule.

**Grow** when several people write, want drafts, or want a form rather than a file.

## 4. CMS

Staff write in an editor with drafts, preview, scheduling and history, and
publishing writes the same kind of file. This is how to replace WordPress:
mcp:knowledge_page:platform-building-a-cms is a complete one.

## 5. Add an application

Any kind above, plus something only a server can do. The pages stay files; a script
on the page calls an endpoint for the one thing that needs it.

```mermaid
flowchart LR
  V["Visitor"] --> P["The page, a file"]
  P -- "POST a vote" --> E["An endpoint"]
  E --> D[("The application's tables")]
  S["A schedule, or the vote"] -- "writes results.json" --> M["A mounted folder"]
  M --> P
```

A poll: the page is a file, one endpoint takes a vote, and the results are a file
the vote's script replaces (or the endpoint's answer to the voter, when they must be
right to the second). mcp:knowledge_page:platform-public-applications builds a shop
for anyone, mcp:knowledge_page:platform-applications one for signed-in people.

**A vote, a sign-up or a comment from anyone takes a bot check.** Bind its
endpoint with `auth_mode: "bot_check"` and load the solver from the site's own
address. On a site that is part of the application, both the solver and the
challenge are answered there, in the application environment of the site
environment's name, the one its `/endpoints/` calls run in: a page on the `dev`
site is checked against `dev` before anything is released to `prod`.

```html
<script src="/botcheck/solver.js"></script>
<script>
  async function vote(choice) {
    const answer = await PlatformBotCheck.answer("poll-vote");
    await fetch("/endpoints/poll-vote", {
      method: "POST",
      headers: {"Content-Type": "application/json", [PlatformBotCheck.header]: answer},
      body: JSON.stringify({choice}),
    });
  }
</script>
```

Every call is to the site's own origin, so `allowed_origins` lists nothing for
it: the application's sites are answered without being listed. List an origin
only for a page that is NOT one of the application's sites, and that page asks
the platform's address for the environment by name,
`PlatformBotCheck.answer("poll-vote", {base: "https://<platform address>", environment: "dev"})`.
An answer is good for one request, in the environment it was issued for.

## What people ask for

| Asked for | Build |
|---|---|
| An event site, a landing page, a brochure | Static |
| A blog, news, "our staff can post" | Content site; a CMS when they need an editor |
| "Move our WordPress site here" | CMS |
| Products, listings, jobs, people, recipes | Content site, one record each |
| Opening hours, prices, a banner, a menu | A record the layout reads |
| Data that updates every hour | Content site: an automation replaces a record's file. For a chart or a table the reader filters, a JSON file the page loads |
| Search, a store finder, a filterable list | A JSON page the templates make, filtered in the browser |
| A contact or sign-up form | A platform form: mcp:knowledge_page:platform-applications |
| Voting, polls, ratings | Static page, one endpoint for the vote |
| "Redesign our site while we keep updating it" | A branch of the site, released into it when it is ready |
| Comments | An endpoint that takes one; approved ones are content records |
| Members only | A private site environment, shared with people or a persona |
| A customer's own account | An application, with the pages still files |
| A shop | Content site for the products; endpoints for cart and checkout |
| An internal tool or dashboard | A private site and an application |
| Photos that load fast | mcp:knowledge_page:platform-fast-sites |

Before you finish any site, read mcp:knowledge_page:platform-fast-sites. Before
the person promotes it to a public domain, work through
mcp:knowledge_page:platform-site-launch-checklist: icons, share tags, sitemap,
accessibility, consent and what they still have to supply. The
reference for everything a site can do is mcp:knowledge_page:platform-pages-and-sites.
