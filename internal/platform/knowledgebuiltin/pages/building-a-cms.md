# Building a CMS

People write in an editor, and what they publish is a page of the site, with no
release. This page builds one end to end, the way to replace WordPress or any
site that staff edit every day. If no one needs an editor, stop at a content
site: mcp:knowledge_page:platform-building-a-website.

```mermaid
flowchart LR
  E["Staff, in the editor<br/>a private site"] -- "/endpoints/harbor-cms" --> A["harbor-cms<br/>an endpoint"]
  A --> D[("items, revisions<br/>drafts in tables")]
  A -- "every save" --> P["sites/harbor/preview"]
  A -- "Publish" --> L["sites/harbor/live"]
  P -- "rendered" --> PV["preview environment<br/>private"]
  L -- "rendered" --> W["prod<br/>public"]
  V["Visitor"] --> W
```

- **Drafts are rows** in a schema only the editor's endpoint reads.
- **Publishing writes one file** to the live folder. The platform renders it with
  the site's templates, and the listing, the feed and the sitemap with it, usually
  within a few seconds.
- **Publishing at a time writes the same file now**, with `visible_from` set. Until
  that time the site has no page, listing entry or address for it, and nothing
  runs to publish it.
- **Visitors get files.** The endpoint serves the editor and nothing else.
- **A release changes templates.** Rolling one back keeps every post.

Anyone who can write to the live folder can publish, so the folder's permissions
are the site's. What a record holds never runs as code: scripts are removed from
its HTML, and its text is escaped wherever a template puts it.

## 1. The folders and the site

Three folders: `live` (what is published), `preview` (every draft) and `media`
(photos). Make the first record, then the site, and give `preview` its own folder:

```
manage_resource action=create scope=global path=sites/harbor/live/menus filename=main.json
  display_name="Main menu" description="The site's menu" content_type=application/json index=none
  content='{"title":"Main menu","links":[{"title":"About","url":"/about/"}]}'
manage_resource action=copy reference=mcp:resource:<id> scope=global path=sites/harbor/preview/menus
manage_resource action=create scope=global path=sites/harbor/media filename=readme.txt ...

manage_site command=create name=harbor
manage_site command=update site=harbor media=[
  {"prefix":"/content/","scope":"global","folder":"sites/harbor/live","content":true},
  {"prefix":"/media/","scope":"global","folder":"sites/harbor/media"}]
manage_site command=set_environment site=harbor environment=preview
manage_site command=set_environment site=harbor environment=preview
  media=[{"prefix":"/content/","scope":"global","folder":"sites/harbor/preview"}]
```

`content: true` makes each folder inside it a collection of records
(`posts/hello.json` is a post), and its records are never served as files.
`preview` stands between `dev` and `prod`, so it shows the drafts in the templates
about to be promoted, to the people it is shared with. Its address is private;
never add a public domain to it.

## 2. The templates

Publish these into `dev`, then promote. They change only when the design does.

```html _layouts/base.html
{% assign origin = "https://www.example.com" -%}
{% assign title = item.title | default: page.title -%}
<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{ title }}</title>
<meta name="description" content="{{ item.summary | default: page.summary }}">
<link rel="canonical" href="{{ origin }}{{ page.url }}">
<meta property="og:title" content="{{ title }}">
<meta property="og:description" content="{{ item.summary | default: page.summary }}">
{% if item.image %}<meta property="og:image" content="{{ origin }}{{ item.image.src }}">
{% endif -%}
<link rel="alternate" type="application/rss+xml" href="/feed.xml">
<link rel="stylesheet" href="/site.css">
</head>
<body>
<header><a href="/">Harbor News</a>
{% assign menu = site.data.menus | where: "slug", "main" | first -%}
<nav>{% for link in menu.links %}<a href="{{ link.url }}">{{ link.title }}</a> {% endfor %}<a href="/search/">Search</a></nav></header>
<main>{{ content }}</main>
</body>
</html>
```

```html _includes/photo.html
{% if image -%}
<picture>
{% for format in image.formats -%}
<source type="image/{{ format.name }}" sizes="(min-width: 48rem) 48rem, 100vw" srcset="{% for f in format.files %}{{ f.src }} {{ f.width }}w{% unless forloop.last %}, {% endunless %}{% endfor %}">
{% endfor -%}
<img src="{{ image.src }}" width="{{ image.width }}" height="{{ image.height }}" alt="{{ image.alt }}" decoding="async">
</picture>
{% endif -%}
```

```html _includes/list.html
<ul>
{% for post in posts -%}
<li><a href="/posts/{{ post.slug }}/">{{ post.title }}</a> <time>{{ post.date }}</time> {{ post.summary }}</li>
{% endfor -%}
</ul>
```

```html post.html
---
layout: base
for_each: posts
permalink: /posts/{{ item.slug }}/
---
<article>
<h1>{{ item.title }}</h1>
<p><time>{{ item.date }}</time> by <a href="/authors/{{ item.author }}/">{{ item.author }}</a> in <a href="/sections/{{ item.section }}/">{{ item.section }}</a></p>
{% render "photo.html", image: item.image %}
{{ item.body }}
</article>
```

```html page.html
---
layout: base
for_each: pages
permalink: /{{ item.slug }}/
---
<h1>{{ item.title }}</h1>
{% render "photo.html", image: item.image %}
{{ item.body }}
```

```html section.html
---
layout: base
for_each: sections
permalink: /sections/{{ item.slug }}/
---
<h1>{{ item.title }}</h1>
{% assign posts = site.data.posts | where: "section", item.slug | sort: "date" | reverse -%}
{% render "list.html", posts: posts %}
```

```html author.html
---
layout: base
for_each: authors
permalink: /authors/{{ item.slug }}/
---
<h1>{{ item.title }}</h1>
{{ item.body }}
{% assign posts = site.data.posts | where: "author", item.slug | sort: "date" | reverse -%}
{% render "list.html", posts: posts %}
```

```html index.html
---
layout: base
title: Harbor News
summary: News from the harbor
---
<h1>Latest</h1>
{% assign posts = site.data.posts | sort: "date" | reverse -%}
{% render "list.html", posts: posts %}
```

```xml feed.xml
---
---
<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Harbor News</title><link>https://www.example.com/</link><description>News from the harbor</description>
{% assign posts = site.data.posts | sort: "date" | reverse -%}
{% for post in posts limit: 20 -%}
<item><title>{{ post.title }}</title><link>https://www.example.com/posts/{{ post.slug }}/</link><description>{{ post.summary }}</description></item>
{% endfor -%}
</channel></rss>
```

```xml sitemap.xml
---
---
<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
<url><loc>https://www.example.com/</loc></url>
{% for post in site.data.posts %}<url><loc>https://www.example.com/posts/{{ post.slug }}/</loc></url>
{% endfor %}{% for p in site.data.pages %}<url><loc>https://www.example.com/{{ p.slug }}/</loc></url>
{% endfor -%}
</urlset>
```

Search is a file the page reads, not an endpoint:

```json search.json
---
---
[{% for post in site.data.posts %}{"title":"{{ post.title | strip_newlines }}","summary":"{{ post.summary | strip_newlines }}","url":"/posts/{{ post.slug }}/"}{% unless forloop.last %},{% endunless %}{% endfor %}]
```

```html search/index.html
---
layout: base
title: Search
---
<h1>Search</h1>
<input id="q" type="search" aria-label="Search">
<ul id="found"></ul>
<script type="module">
const all = await (await fetch("/search.json")).json();
document.getElementById("q").oninput = (e) => {
  const q = e.target.value.trim().toLowerCase();
  const hits = q ? all.filter((p) => (p.title + " " + p.summary).toLowerCase().includes(q)) : [];
  document.getElementById("found").replaceChildren(...hits.slice(0, 30).map((p) => {
    const li = document.createElement("li");
    const a = Object.assign(document.createElement("a"), { href: p.url, textContent: p.title });
    li.append(a);
    return li;
  }));
};
</script>
```

```css site.css
body { font: 1.0625rem/1.6 system-ui, sans-serif; max-width: 48rem; margin: 0 auto; padding: 1rem; }
img { max-width: 100%; height: auto; }
```

`{{ origin }}` and the sitemap name the public address: set it once, here. The
icons, share image, structured data, consent and the rest a public site needs
before its first promote are on mcp:knowledge_page:platform-site-launch-checklist.

**Templates must work with an empty collection.** A publish checks a release
without reading any content records, because the same release is later served
with each environment's own records, so every content collection is empty while
a publish is checked. A template that reads a field of a record it assumes is
there, such as `{{ posts.first.date | date: "%Y" }}`, fails the publish with a
message naming the collection. Guard it: `{% if posts.first %}...{% endif %}`.
A loop over an empty collection already renders nothing.

## 3. The tables

Create the application and its schema (`manage_application create name=harbor-cms`,
`add_part kind=schema`; mcp:knowledge_page:platform-applications), then add this
migration with `manage_schema add`, `plan` and `apply`:

```sql
CREATE TABLE items (
    kind              text NOT NULL CHECK (kind IN ('posts', 'pages', 'sections', 'authors', 'menus')),
    slug              text NOT NULL CHECK (slug ~ '^[a-z0-9][a-z0-9-]{0,79}$'),
    record            jsonb NOT NULL,
    version           integer NOT NULL DEFAULT 1,
    published_version integer,
    publish_at        timestamptz,
    edited_by         text NOT NULL,
    edited_at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (kind, slug)
);

CREATE TABLE revisions (
    kind       text NOT NULL,
    slug       text NOT NULL,
    version    integer NOT NULL,
    record     jsonb NOT NULL,
    edited_by  text NOT NULL,
    edited_at  timestamptz NOT NULL,
    PRIMARY KEY (kind, slug, version),
    FOREIGN KEY (kind, slug) REFERENCES items (kind, slug)
);
```

`version` is what two people editing at once are told apart by. An item whose
`published_version` is behind its `version` has changes nobody has published.

## 4. The editor's endpoint

Save it as `harbor-cms`, and add it to the application (`add_part kind=script`).

```python
CONNECTION = "content"
FOLDER = "sites/harbor"
IMAGES = "images"
WIDTHS = [480, 960, 1600]
FORMATS = ["avif", "webp"]

ITEMS = """
    SELECT kind, slug, record ->> 'title' AS title, version, published_version, coalesce(publish_at > now(), false) AS waiting, edited_by
      FROM items ORDER BY edited_at DESC LIMIT 500
"""
ITEM = """
    SELECT record, version, published_version, publish_at, coalesce(publish_at > now(), false) AS waiting
      FROM items WHERE kind = :kind AND slug = :slug
"""
HISTORY = """
    SELECT version, record, edited_by, edited_at FROM revisions
     WHERE kind = :kind AND slug = :slug ORDER BY version DESC LIMIT 50
"""
ADD = """
    INSERT INTO items (kind, slug, record, edited_by) VALUES (:kind, :slug, :record, :who)
    ON CONFLICT (kind, slug) DO NOTHING RETURNING version
"""
CHANGE = """
    UPDATE items SET record = :record, version = version + 1, edited_by = :who, edited_at = now()
     WHERE kind = :kind AND slug = :slug AND version = :version RETURNING version
"""
KEEP = """
    INSERT INTO revisions (kind, slug, version, record, edited_by, edited_at)
    SELECT kind, slug, version, record, edited_by, edited_at FROM items WHERE kind = :kind AND slug = :slug
"""
MARK = """
    UPDATE items SET published_version = :version, publish_at = CAST(:at AS timestamptz)
     WHERE kind = :kind AND slug = :slug
"""

def answer(body, status = 200):
    """A JSON answer."""
    return {"status": status, "json": body}

def write(stage, key, record, times = {}):
    """Writes a record's file into the preview or live folder, replacing the one there."""
    args = {
        "action": "create",
        "if_exists": "replace",
        "scope": "global",
        "path": FOLDER + "/" + stage + "/" + key["kind"],
        "filename": key["slug"] + ".json",
        "display_name": record["title"],
        "description": "A page of the site, written by its editor",
        "content_type": "application/json",
        "index": "none",
        "content": json.encode(record),
    }
    args.update(times)
    platform.call("manage_resource", args)

def read(key):
    """One item, or None."""
    rows = platform.query(ITEM, connection = CONNECTION, params = key)["rows"]
    return rows[0] if rows else None

def publish(key, at = None):
    """Makes an item's latest version live, now or from a time. An empty visible_from clears the time it had."""
    item = read(key)
    if not item:
        return answer({"error": "not found"}, 404)
    if at and item["published_version"] and not item["waiting"]:
        return answer({"error": "This page is already published. Scheduling it would unpublish it until then. Unpublish it first or publish the change later."}, 409)
    write("live", key, item["record"], {"visible_from": at or ""})
    platform.execute(MARK, connection = CONNECTION, params = dict(key, version = item["version"], at = at))
    return answer({"published_version": item["version"], "publish_at": at})

def unpublish(key):
    """Takes an item off the site and keeps its draft."""
    platform.call("manage_resource", {
        "action": "delete",
        "scope": "global",
        "path": FOLDER + "/live/" + key["kind"],
        "filename": key["slug"] + ".json",
        "force": True,
    })
    platform.execute(MARK, connection = CONNECTION, params = dict(key, version = None, at = None))
    return answer({"published_version": None})

def save(key, body, who):
    """Saves a draft over the version it was edited from, and shows it in preview."""
    record = body["record"]
    values = dict(key, record = record, who = who)

    def work(tx):
        """Writes the new version and keeps it in the history."""
        if body.get("version"):
            rows = tx.execute(CHANGE, params = dict(values, version = int(body["version"])))["rows"]
        else:
            rows = tx.execute(ADD, params = values)["rows"]
        if rows:
            tx.execute(KEEP, params = key)
        return rows

    saved = platform.transaction(CONNECTION, work)
    if not saved:
        return answer({"error": "Someone else saved this while you were editing. Copy your text and open it again."}, 409)
    write("preview", key, record)
    return answer({"version": saved[0]["version"]})

def open_item(key):
    """An item with its history."""
    item = read(key)
    if not item:
        return answer({"error": "not found"}, 404)
    history = platform.query(HISTORY, connection = CONNECTION, params = key)["rows"]
    return answer({"item": item, "history": history})

def upload_link(folder, name, kind, size, files):
    """A link that takes files into a folder, so no photo passes through this script."""
    args = {
        "action": "upload_link",
        "scope": "global",
        "path": FOLDER + "/" + folder,
        "display_name": "Photo",
        "description": "A photo for the site",
        "content_type": kind,
        "size_bytes": size,
        "max_files": files,
        "index": "none",
    }
    if name:
        args["filename"] = name
    return platform.call("manage_resource", args)["upload_url"]

def resize(body):
    """Has the image service make every size of a photo, and returns what the record keeps."""
    photo = body["reference"]
    name = "a" + photo.split(":")[-1][:12]  # a letter and digits read as a hash, so a browser keeps the file for good
    source = platform.call("manage_resource", {"action": "download_link", "reference": photo, "expires": "6h"})["url"]
    made = [make(source, name, f) for f in FORMATS]
    largest = made[-1]["files"][-1]
    return answer({
        "alt": body["alt"],
        "src": largest["src"],
        "width": largest["width"],
        "height": largest["height"],
        "formats": made,
    })

def make(source, name, image_format):
    """One format of a photo at every width, smallest first. Write this for the image service you have."""
    kind = "image/" + image_format
    res = platform.call("api_invoke_endpoint", {
        "connection": IMAGES,
        "method": "POST",
        "path": "/resize",
        "purpose": "Makes the sizes of a photo for the site.",
        "body": {
            "source": source,
            "deliver_to": upload_link("media", None, kind, 20000000, len(WIDTHS)),
            "name": name,
            "format": image_format,
            "widths": WIDTHS,
        },
    })
    files = [{"src": "/media/" + f["name"], "width": f["width"], "height": f["height"]} for f in res["body"]["files"]]
    return {"name": image_format, "files": files}

def photo(req, rest):
    """photo/link takes the original; photo/sizes makes the sizes of it."""
    body = req["json"]
    if rest == "link":
        return answer({"upload_url": upload_link("originals", body["name"], body["type"], int(body["size"]), 1)})
    return resize(body)

def items(req, rest):
    """Lists the items; or reads, saves, publishes, now or at a time, or takes down one."""
    kind, _, rest = rest.partition("/")
    slug, _, action = rest.partition("/")
    if not kind:
        return answer(platform.query(ITEMS, connection = CONNECTION)["rows"])
    key = {"kind": kind, "slug": slug}
    if req["method"] == "GET":
        return open_item(key)
    if action == "publish":
        return publish(key, (req["json"] or {}).get("at"))
    if action == "unpublish":
        return unpublish(key)
    return save(key, req["json"], req["caller"]["email"])

def handle(req):
    """Routes the editor's requests."""
    first, _, rest = req["params"]["route"].partition("/")
    if first == "items":
        return items(req, rest)
    if first == "photo" and req["method"] == "POST":
        return photo(req, rest)
    return answer({"error": "not found"}, 404)

def ask(method, route, body = None):
    """A request from a signed-in editor."""
    return handle({"method": method, "params": {"route": route}, "json": body, "caller": {"email": "ann@example.com"}})["json"]

def files_written():
    """The folder and the title of each file this run wrote."""
    calls = [c.args for c in testing.outputs().calls if c.tool == "manage_resource" and c.args["action"] == "create"]
    return [(a["path"], json.decode(a["content"])["title"]) for a in calls]

def test_a_draft_stays_in_preview_until_it_is_published():
    """A save writes the preview file, publishing writes the live one, and a save over an older version is refused."""
    testing.database(CONNECTION, schemas = ["harbor"])
    testing.answer("manage_resource", {}, {"reference": "mcp:resource:1"}, times = 9)
    assert.eq(ask("POST", "items/posts/hello", {"record": {"title": "Hello"}}), {"version": 1})
    assert.eq(files_written(), [("sites/harbor/preview/posts", "Hello")])
    assert.eq(ask("POST", "items/posts/hello", {"version": 1, "record": {"title": "Hello again"}}), {"version": 2})
    assert.true("error" in ask("POST", "items/posts/hello", {"version": 1, "record": {"title": "Mine"}}))
    ask("POST", "items/posts/hello/publish")
    assert.eq(files_written()[-1], ("sites/harbor/live/posts", "Hello again"))
    listed = ask("GET", "items")
    assert.eq([(i["slug"], i["version"], i["published_version"]) for i in listed], [("hello", 2, 2)])
    assert.eq([r["version"] for r in ask("GET", "items/posts/hello")["history"]], [2, 1])
    ask("POST", "items/posts/hello/unpublish")
    assert.eq(ask("GET", "items/posts/hello")["item"]["published_version"], None)
    assert.true("error" in ask("GET", "items/posts/none"))
    assert.true("error" in ask("GET", "nowhere"))

def test_a_time_is_written_on_the_live_file():
    """Publishing at a time writes the file with that time, publishing now clears it, and a page on the site is not given one."""
    testing.database(CONNECTION, schemas = ["harbor"])
    testing.answer("manage_resource", {}, {"reference": "mcp:resource:1"}, times = 9)
    ask("POST", "items/posts/fair", {"record": {"title": "Fair"}})
    ask("POST", "items/posts/fair/publish", {"at": "2100-01-01T08:00:00Z"})
    ask("POST", "items/posts/fair/publish", {"at": "2100-02-01T08:00:00Z"})
    assert.eq([i["waiting"] for i in ask("GET", "items")], [True])
    ask("POST", "items/posts/fair/publish")
    assert.eq([i["waiting"] for i in ask("GET", "items")], [False])
    assert.true("error" in ask("POST", "items/posts/fair/publish", {"at": "2100-01-01T08:00:00Z"}))
    assert.true("error" in ask("POST", "items/posts/none/publish"))
    live = [c.args for c in testing.outputs().calls if c.tool == "manage_resource" and "visible_from" in c.args]
    assert.eq([a["visible_from"] for a in live], ["2100-01-01T08:00:00Z", "2100-02-01T08:00:00Z", ""])

def test_a_photo_is_made_in_every_size():
    """Each format is asked for once, and the record keeps every file."""
    testing.answer("manage_resource", {"action": "download_link"}, {"url": "https://platform.example/d/1"})
    testing.answer("manage_resource", {"action": "upload_link"}, {"upload_url": "https://platform.example/u/1"}, times = 3)
    made = {"files": [{"name": "a.480.webp", "width": 480, "height": 320}, {"name": "a.960.webp", "width": 960, "height": 640}]}
    testing.answer("api_invoke_endpoint", {"connection": IMAGES}, {"status": 200, "body": made}, times = 2)
    assert.eq(ask("POST", "photo/link", {"name": "pier.jpg", "type": "image/jpeg", "size": 5})["upload_url"], "https://platform.example/u/1")
    image = ask("POST", "photo/sizes", {"reference": "mcp:resource:abc", "alt": "The pier"})
    assert.eq((image["src"], image["width"], image["alt"]), ("/media/a.960.webp", 960, "The pier"))
    assert.eq([f["name"] for f in image["formats"]], FORMATS)
    calls = [c for c in testing.outputs().calls if c.tool == "api_invoke_endpoint"]
    assert.eq([c.args["body"]["format"] for c in calls], FORMATS)
```

`make` is the one function to change. Find the deployment's image service with
`list_connections`, read its API with `api_discover`, and keep the shape: it is
given a download link for the original and an upload link for the sizes, so no
image passes through the script, and nothing is resized when a visitor asks for
it. File names start with the photo's own id, so a browser keeps each file for
good and a new photo is a new name. **Where there is no image service, say so**,
leave `photo` out, and ask for photos sized before they are uploaded.

Bind it for the people who edit. Nothing publishes on a schedule: a page with a
time appears by itself, within a minute of it.

```
manage_script command=handler_set name=harbor-cms kind=endpoint endpoint=harbor-cms
  methods=["GET","POST"] path="/{route...}" auth_mode=authenticated callers=["persona:editors"] timeout_seconds=60
```

## 5. The editor

The editor is a site of its own whose environments stay private. Its `prod` is a
part of the application, so its pages call the endpoint as the signed-in person:
`manage_site create name=harbor-editor`, publish these two files, `manage_application
add_part kind=site part_id=harbor-editor/prod`, share it
(`manage_site grant site=harbor-editor persona=editors`) and promote it.

```html editor/index.html
<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Harbor editor</title>
<style>
body { font: 1rem/1.5 system-ui, sans-serif; display: grid; grid-template-columns: minmax(12rem, 1fr) 3fr; gap: 2rem; margin: 1rem; }
label, input, textarea, select { display: block; width: 100%; box-sizing: border-box; margin-bottom: .75rem; font: inherit; }
textarea { min-height: 20rem; }
@media (max-width: 40rem) { body { grid-template-columns: 1fr; } }
</style>
</head>
<body>
<aside><button id="new" type="button">New</button><ul id="list"></ul></aside>
<form id="form">
<p id="said" role="status"></p>
<label>Kind <select name="kind"><option>posts</option><option>pages</option><option>sections</option><option>authors</option></select></label>
<label>Address <input name="slug" required pattern="[a-z0-9][a-z0-9-]{0,79}"></label>
<label>Title <input name="title" required></label>
<label>Date <input name="date" type="date"></label>
<label>Section <input name="section"></label>
<label>Author <input name="author"></label>
<label>Summary <input name="summary"></label>
<label>Photo <input name="photo" type="file" accept="image/*"></label>
<label>Photo description <input name="alt"></label>
<label>Text, as HTML <textarea name="body"></textarea></label>
<button>Save</button>
<button type="button" id="publish">Publish</button>
<button type="button" id="unpublish">Unpublish</button>
<label>Publish at <input name="at" type="datetime-local"></label>
<button type="button" id="schedule">Schedule</button>
<label>Earlier versions <select id="history"></select></label>
</form>
<script type="module" src="/editor.js"></script>
</body>
</html>
```

```javascript editor/editor.js
// editor.js: the site's editor. It saves drafts, publishes them, and goes back to an earlier version.
const form = document.getElementById("form");
const said = document.getElementById("said");
const fields = ["title", "date", "section", "author", "summary", "body"];
let open = { version: 0, record: {} };

async function api(path, body) {
  const init = body === undefined ? {} : { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
  const res = await fetch("/endpoints/harbor-cms/" + path, init);
  const got = await res.json();
  if (!res.ok) throw new Error(got.error || "The action could not be completed (" + res.status + ").");
  return got;
}

const key = () => "items/" + form.kind.value + "/" + form.slug.value;

function show(kind, slug, item, history = []) {
  open = item;
  form.reset();
  form.kind.value = kind;
  form.slug.value = slug;
  form.kind.disabled = form.slug.readOnly = Boolean(item.version);
  for (const f of fields) form[f].value = item.record[f] || "";
  form.alt.value = (item.record.image || {}).alt || "";
  document.getElementById("history").replaceChildren(new Option("", ""), ...history.map((h) => new Option("Version " + h.version + ", " + h.edited_by, JSON.stringify(h.record))));
}

async function list() {
  const rows = await api("items");
  document.getElementById("list").replaceChildren(...rows.map((i) => {
    const b = Object.assign(document.createElement("button"), { type: "button", textContent: i.title });
    b.onclick = () => read(i.kind, i.slug);
    const li = document.createElement("li");
    li.append(b, i.published_version === null ? " Draft" : i.waiting ? " Scheduled" : i.published_version < i.version ? " Changed" : " Published");
    return li;
  }));
}

async function read(kind, slug) {
  const got = await api("items/" + kind + "/" + slug);
  show(kind, slug, got.item, got.history);
}

async function photo(file) {
  const link = await api("photo/link", { name: file.name, type: file.type, size: file.size });
  const put = await fetch(link.upload_url, { method: "PUT", headers: { "Content-Type": file.type }, body: file });
  if (!put.ok) throw new Error("The photo was not uploaded.");
  return api("photo/sizes", { reference: (await put.json()).reference, alt: form.alt.value });
}

async function save() {
  const record = { ...open.record };
  for (const f of fields) record[f] = form[f].value;
  if (form.photo.files[0]) record.image = await photo(form.photo.files[0]);
  else if (record.image) record.image = { ...record.image, alt: form.alt.value };
  await api(key(), { version: open.version, record });
}

function act(work, done) {
  return async (event) => {
    event.preventDefault();
    said.textContent = "Working...";
    try {
      await work();
      const [kind, slug] = [form.kind.value, form.slug.value];
      await list();
      await read(kind, slug);
      said.textContent = done;
    } catch (err) {
      said.textContent = err.message;
    }
  };
}

form.onsubmit = act(save, "Saved. It is on the preview site, and not yet published.");
document.getElementById("publish").onclick = act(async () => { await save(); await api(key() + "/publish", {}); }, "Published.");
document.getElementById("unpublish").onclick = act(() => api(key() + "/unpublish", {}), "Unpublished.");
document.getElementById("schedule").onclick = act(async () => { await save(); await api(key() + "/publish", { at: new Date(form.at.value).toISOString() }); }, "Scheduled.");
document.getElementById("history").onchange = (e) => {
  if (e.target.value) show(form.kind.value, form.slug.value, { ...open, record: JSON.parse(e.target.value) });
};
document.getElementById("new").onclick = () => show("posts", "", { version: 0, record: {} });
show("posts", "", { version: 0, record: {} });
list();
```

Publish them at the site's root (`index.html`, `editor.js`). A richer text box is a
library the page loads; the platform cleans whatever HTML it produces.

## Showing an editor a draft

An editor wants to see a draft before it goes live. There are two ways, and
they cost different things. This page builds the first one completely; the
second is described here with what to change.

| | A preview environment | A preview in the editor |
|---|---|---|
| What the editor sees | The whole page, exactly as the site renders it: layout, menus, listings, feed | The record alone, drawn beside the form with the site's stylesheet and the record's main template |
| When it updates | After each save, once the platform renders the preview folder | While the editor types, before any save |
| What it costs | An environment in the site's promotion line: every release is promoted through `preview` on its way to `prod`, or an environment you use for something else is taken over | No environment. It is not the whole page, and its markup is a copy of the template that can drift from the site |
| Choose it when | Editors must check the page in its real surroundings, or a few seconds after a save is quick enough | Editors want to see what they write as they write it, and checking the whole page on the live site after publishing is acceptable |

**The cost of a preview environment.** A site's environments form one line,
`dev` then `preview` then `prod`, and a release reaches `prod` only through each
one before it. A preview environment therefore adds a promote to every release,
including releases that change nothing an editor sees. Using an environment that
already has another purpose (a `stage` for testers) mixes drafts into it. A draft
also appears there only once it is saved.

**The cost of a preview in the editor.** It draws one record, not the page around
it, so a listing, a menu or the feed is not shown. Its markup is a copy of the
record's template, so a release that changes `post.html` needs the same change in
the editor. Load the stylesheet from the site rather than keeping a copy, so the
styles at least can never drift.

### A preview in the editor, in place of the preview environment

Change three things in the example above:

1. **Section 1:** create no `preview` folder and no `preview` environment. The site
   keeps `dev` and `prod`.
2. **Section 4:** in `save`, remove the line `write("preview", key, record)`. A save
   only stores the draft.
3. **Section 5:** add the preview pane to the editor. In `editor/index.html`, after
   the form, add
   `<iframe id="preview" title="Preview of the open record" sandbox=""></iframe>`
   and `<script type="module" src="/preview.js"></script>`, change the body's
   `grid-template-columns` to `minmax(12rem, 1fr) 2fr 2fr`, change the save message
   to "Saved. It is not yet published.", and publish this file beside the others:

```javascript editor/preview.js
// preview.js: draws the open record beside the form while it is typed, with the site's own stylesheet.
// The stylesheet comes from the site, never from a copy, so the preview cannot drift from the site's styles.
const SITE = "https://www.example.com";
const form = document.getElementById("form");
const frame = document.getElementById("preview");

// Text an editor typed, made safe to put inside HTML.
function text(value) {
  return String(value || "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
}

// The record's main template, post.html, written out for the preview. Keep it in step with post.html.
function page(r) {
  return '<!doctype html><html lang="en"><head><meta charset="utf-8">' +
    '<link rel="stylesheet" href="' + SITE + '/site.css"></head><body><main><article>' +
    "<h1>" + text(r.title) + "</h1>" +
    "<p><time>" + text(r.date) + "</time> by " + text(r.author) + " in " + text(r.section) + "</p>" +
    r.body +
    "</article></main></body></html>";
}

function draw() {
  const record = {};
  for (const f of ["title", "date", "section", "author", "body"]) record[f] = form[f].value;
  frame.srcdoc = page(record);
}

form.addEventListener("input", draw);
form.addEventListener("reset", () => setTimeout(draw));
draw();
```

What an editor types never runs. The title, date, author and section are escaped
by `text()`. The text is HTML by design, so it is drawn inside an iframe whose
`sandbox` attribute is empty: no script in it runs, it cannot reach the editor's
page or its sign-in, and a form in it cannot submit. A record holding
`<script>alert(1)</script>` shows nothing and runs nothing. The published page is
cleaned by the platform as before.

To keep the preview environment, do nothing: the example above is complete as
written.

## How the environments line up

Four sets of environments meet in a CMS: the editor site's, the application's,
the public site's, and the content folders. Line them up this way:

- **The editor site has exactly the environments of its application**, say `dev`
  and `prod`. Each editor environment calls the application environment of the
  same name for its `/endpoints/`, so an editor environment the application lacks
  (a `stage`) answers 404 on every call. `manage_site get` and the site's page in
  the portal warn of one, until the application has an environment of that name.
- **Each application environment writes its own content folder.** The editor's
  `prod` writes the live folder (and `preview` for drafts); its `dev` writes a
  draft folder of its own, so trying the editor never changes the public site. Set
  the folder as an application variable per environment
  (`manage_application set_variable variable=CONTENT_FOLDER value=sites/harbor-draft
  environment=dev`) and read it with `platform.env("CONTENT_FOLDER", FOLDER)`.
- **The public site's environments read those folders**: `prod` the live one,
  `preview` the preview one, and `dev` the draft one.
- **Content is written, never promoted.** A record reaches visitors when the
  editor writes it to the live folder. Templates, the editor's pages and the
  endpoint's code are what move, by release and promote, from `dev` to `prod`.

## How each job is done

| Job | How |
|---|---|
| Publish, edit or take down a page | The editor writes or deletes one file in `live` |
| See a draft in the real design | The `preview` address |
| Two people editing one page | The second save is refused and told so |
| Go back to an earlier version | `revisions`, in the editor |
| Publish at a time | The live file's `visible_from`; `visible_until` takes a page down at one |
| A menu, a banner, opening hours | A record the layout reads |
| A page that failed to render | The last good page stays; `manage_site get` and the site's page in the portal name the record and line |
| A new kind of page | A collection, a template for it and its name in the `items` check |
| Change the design | A release, checked in `preview` with real drafts, then promoted |
| An address that changed | `_redirects`, in a release |

## From WordPress

| WordPress | Here |
|---|---|
| Post, page, custom post type | A collection of records and a template |
| Category, tag, author archive | `sections` and `authors`, or any collection a template lists |
| Theme | `_layouts`, `_includes` and templates, in a release |
| Menu, widget, options page | A record |
| Media library and its sizes | The `media` folder, filled by the image service |
| Draft, preview, revisions | `items` and `revisions` |
| Scheduled post | `visible_from` on the live file |
| Roles | Who the editor is shared with, and the endpoint's `callers` |
| Contact form plugin | A platform form: mcp:knowledge_page:platform-applications |
| Search plugin | `search.json` |
| SEO plugin, sitemap, feed | The layout's tags, `sitemap.xml`, `feed.xml` |
| Comments | An endpoint that takes one, and a moderated record that shows it |
| Page cache, CDN plugin | Nothing: pages are files already |
| Shop | mcp:knowledge_page:platform-public-applications |

To move one over, keeping its addresses:

1. Export the posts and pages (WordPress's REST API, `/wp-json/wp/v2/posts?per_page=100`,
   page by page), and write one row of `items` and one file in `live` for each. Use the
   same slug, and set each template's `permalink` to the address the site already uses
   (`/{{ item.year }}/{{ item.slug }}/` when the year is in it; give each record its `year`).
2. Load the uploads at the paths they have now and mount the folder at
   `/wp-content/uploads/`: mcp:knowledge_page:platform-sites-from-source.
3. Write `_redirects` for the addresses that do change (`/feed/ /feed.xml 301`).
4. Prove that every address in the old sitemap answers, then move the domain.
