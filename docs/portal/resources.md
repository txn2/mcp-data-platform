---
description: "Resources in the portal: libraries and folders, uploads, the page of a file, its versions, and making a table from a CSV."
---

# Resources

Resources are human-uploaded inputs an agent uses as-is: report templates, brand files, data dictionaries, sample payloads, and reference documents. Assets are AI-generated outputs. Knowledge pages are curated facts to search and synthesize. Memory is per-user recall. If it existed before the conversation and the agent should use it verbatim, it is a resource.

That is the whole test for which surface a file belongs on, and [Content Model](../concepts/content-model.md) covers the four layers in full, including the operator rule that makes an approved template mandatory. Agents reach a resource during a session through the MCP `resources/read` protocol method.

An uploaded resource is also **discoverable through `search`**, the front door agents are steered to. A background indexer embeds each resource's metadata and a bounded prefix of its readable contents -- a text file's, a PDF's, an Office document's -- so a data dictionary is found by a column name that appears only inside the file, and a deck by a phrase on one of its slides. How much of a file search reads is the file's **Include in search** setting (#2111): **File contents, name, description and tags** (a prefix of its contents), **Name, description and tags only** (no content read or kept) or **Folder only** (not in search one by one; still listed in its folder, readable by its URI, and found through its folder, below). The upload offers it for all files at once under **Default for this file type**, and the form for a file's name, description and tags for one file. The file's **Details** show it. The default setting leaves it to the deployment's `resources.index` rules, which decide by folder, file type, size, library and where the write came from ([Search indexing](../server/configuration.md#search-indexing)); with no rules a table of values (CSV, TSV, newline-delimited JSON) is indexed on its details alone and everything else on its contents. A pipeline writes such files in bulk, and their contents are the densest text an embedding model reads. Search results carry an `mcp:resource:<id>` reference that `fetch` reads in full: text inline, a PDF as its extracted text, an Office document as its XML parts, an image as the picture itself, an archive (zip, tar, tar.gz) as its first 200 members and how many it holds, and anything else as its record with the `manage_resource` calls that download it (`download_link`) or write an archive's files out (`extract`); none of an archive's or another binary file's bytes are returned (#3092). Only a file over 1 MB comes back as metadata plus its URI. Search results also carry a resource link a client with native resource support can attach directly. Visibility is the same as everywhere else: global resources reach every caller, persona resources only their members, and personal resources only their owner. Indexing runs off the request path, but the upload enqueues its own indexing job rather than waiting for a periodic sweep, so a just-uploaded file is findable by its name and description immediately and by its contents seconds later, once the indexer has read it. A replacement upload and a metadata edit enqueue the same way. Content indexing needs the background index queue, which requires a database and a configured embedding provider; without one, resources are still searchable by their metadata. Files larger than 8 MB are indexed on metadata alone.

![Resources](../images/screenshots/light/user-resources-light.webp#only-light)![Resources](../images/screenshots/dark/user-resources-dark.webp#only-dark)

The page shows the libraries you can open, with their folders beside the list. A library is **My Resources**, **Shared with me**, **Global**, one per persona whose files you can read, **Projects** (one folder per project you are on), and, for people who look after them, **External uploads**. A platform administrator also has **Personal libraries**, one folder per person. The folders open and close with the arrow beside them, and the one you are in is marked. A place is written as a path from its library, such as Global › data › weekly, over the list, in the form that moves files and on each search result. Over the list stand who can open what is in the folder, and what the folder is for. Internally each library is a scope (a person, a persona, a project or global).

**Shared with me** lists the files other people have shared with you, directly or through your persona (#2258): each with who shared it, when, and whether you can view or edit it. It has no folders and takes no upload. A person of an [external persona](../personas/overview.md#external-personas) has no Global folder.

An address from before still opens the same folder.

The folder you are in is where an upload lands, and the form says so before you choose a file. **Upload** and **New folder** are offered wherever you may add to something: My Resources when your persona's Resources setting lets you upload to your own folder (Upload to own folder, or Upload to persona folder, for people of the organization, Read and add files to own folder for an [external persona](../personas/overview.md#uploads-by-external-people)), a persona's folder when you belong to that persona and its Resources setting is Upload to persona folder, and every library including Global when you are a platform administrator. That is the same rule the server applies to the request, read from who you are rather than from which page you are on, so a control is never offered where the upload would be refused and never withheld where it would be accepted.

A persona's folder is where its people share files. When the persona's Resources setting is **Upload to persona folder**, everyone in the persona adds files to its folder, replaces them, renames and moves them within it, and deletes them, whoever uploaded them. At **View shared folders** its people read the folder and add nothing; at **Upload to own folder** they do not see it. Membership counts however a person holds the persona: through their identity provider's roles, the role mapping, or an assignment in [Admin > Users](../personas/people.md). Platform administrators write every folder. No role grants a persona's folder on its own; the `persona-admin:<name>` role earlier releases read is no longer recognized (#2899).

![The Global folder on the Resources page](../images/screenshots/light/user-resources-global-light.webp#only-light)![The Global folder on the Resources page](../images/screenshots/dark/user-resources-global-dark.webp#only-dark)

**Upload** puts files into the place that is open: a folder, or the top level of a library (#3637). The window names it, and **Change folder…** chooses another folder or library that exists; a new folder is made with **New folder**, beside **Upload**. Where no place is open, at the top of Resources or in **Shared with me**, and in a library where you may add to some folders only, the window asks where the files go and lists the places you may add to. Choose files or a folder, or drop them onto the window or onto the list. Each file is listed with its size before anything is sent, and tags, a description and the search setting can be given for all of them at once. When the files are there the window closes, and the list marks them as **New**. **New folder** asks for a name and what the folder is for. A folder may have any name; assistants are told to expect `data` (records to read as fact, such as rosters, mappings and rate tables), `visual` (logos, photographs, diagrams), `templates` (layouts a deliverable must be produced in), `playbooks` (procedures to follow rather than summarize), `samples` (examples to match) and `references` (documents to consult). The file itself may be any format, such as documents, spreadsheets, images, media, archives and CAD exports, apart from executables, which are refused by both extension and MIME type ([Accepted types](../server/content-viewers.md#accepted-types)).

![Upload resource](../images/screenshots/light/user-resource-upload-light.webp#only-light)![Upload resource](../images/screenshots/dark/user-resource-upload-dark.webp#only-dark)

### Uploading many files at once

One upload takes several files, a whole folder, or a `.zip` archive, which can be unpacked in the browser. A picked folder's subfolders, and an archive's, become folders beneath the one that is open, so a brand kit that arrives as `logos/color/` and `logos/reversed/` is filed the same way. System files (`.DS_Store`, `__MACOSX/`, `Thumbs.db` and other dotfiles) are left out.

Files dropped from the desktop onto the list open the same window for the place that is open, and onto a folder for that folder. Each file gets its file name without the ending as its name, which can be changed afterwards. Source art such as EPS and PDF is stored as uploaded and is not converted.

A batch holds at most 5,000 files, each within the deployment's upload limit (1 GiB unless an administrator sets another under **Admin > Settings > Resources** or in the configuration file, #3572), and an archive at most 1 GiB. A file over a limit, a blocked type, or two files that would land at the same folder and name are listed with the reason before anything is uploaded, and a file whose name is there already can be uploaded as a new version, beside it, or not at all. Files are sent several at a time, each as its own upload, so a file that fails leaves the ones already stored in place; the list shows each file's progress and result, and the ones that failed can be sent again. The upload goes on while you work on another page.

Sending a folder a second time does not file a second copy of it. A file whose folder and name already hold a resource is compared with it by content: the same bytes write nothing, and different bytes become that resource's next version, keeping its id, address, name, description and tags. A resource uploaded before content hashes were recorded has nothing to compare against, so its first re-upload is recorded as a new version.

The portal does this through the create route every upload uses, `POST /api/v1/resources`, with the form field `if_exists=skip_unchanged` ahead of the file part. The answer carries `outcome`: `created` (201), `revised` or `unchanged` (200). Without the field, or with `if_exists=fail`, an address that is taken is refused with 409 as before. Each version records the SHA-256 of its bytes as `content_sha256` in the version history.

## Upload links

An upload link lets something without a session put files into a library or a folder of it: an
agent's shell, for a file too large for a tool call (#2639), or an external
service that delivers its output by URL (#2844). `manage_resource
action=upload_link`, or **New upload link…** in the menu of the place
that is open, makes one for a place you can write to,
with `content_type` (the type of file it takes, or `content_types` for several,
see [A file's type](#a-files-type)), `size_bytes` (the most each
file may be, at most the upload limit), `max_files` (1 to 100, default 1) and
`ttl_seconds` (15 minutes by default, at most a day, long enough for a job that
waits in a queue). It answers `upload_url` on the platform's own origin
(`portal.public_base_url`).

- A link for one file can name it (`filename`); the file is then PUT to
  `upload_url` itself (`curl --fail -T site.zip -H 'Content-Type: application/zip' '<upload_url>'`).
- A link with no filename has the uploader name each file in the URL:
  `PUT <upload_url>/<filename>`. A link for several files always works this way.
  The file is stored under the name `manage_resource create` would give it
  (`Team-Photo.JPG` is filed as `team-photo.jpg`, #2945), which the answer
  carries. A name that is not one path segment, that nothing is left of, or
  whose extension is denied is refused, saying why.

Each file is filed in the folder as the person who made the link, with the
upload limit, the denied types and `if_exists` a portal upload has, and the
answer (201) carries its `reference` and `files_remaining`. A link issued with
`if_exists: replace` (the tool's parameter, or the form's choice) records a
PUT to an address that already holds a file as that file's next version, with
its id, URI and filename kept; a link issued without it never overwrites a
file, and such a PUT is refused (422) (#2854). A PUT that files
nothing (a body past the size answers 413, a refused type 422) gives its place
back, so the service can send it again. A full, revoked, expired or unknown
link answers 404, told apart to no one.

The link needs no session or key: it is the credential. It is shown once, in
the tool's answer or the portal's **Upload link created**. Only the
token's SHA-256 is stored (`resource_upload_links`), with every file the link
filed and the last failure. **Upload links**, in the same menu, lists the links you made
(from the portal or through an agent) that can still take a file, with their
folder, type, files filed and expiry, and **End it…** ends one
(`GET /api/v1/resources/upload-links`, `POST /api/v1/resources/upload-links`,
`POST /api/v1/resources/upload-links/{id}/revoke`; an administrator can revoke
anyone's). A saved script's run can ask for a link to hand to a service; its
recording keeps the link, and a recording is read only by the script's owner
and administrators.

## Copying and moving a file

`manage_resource action=copy` files a copy of a stored file (`reference`) in
another folder or library (`path`, `scope`, `scope_id`, optionally `filename`),
inside the platform, whatever its size (#2946). It needs read on the file and
write on the target; the copy is a resource of its own that records what it was
copied from, and `if_exists` decides about a file already there. Without
`index`, a copy is indexed as its source is (#3192): a file kept out of search
stays out of it wherever it is copied, and one whose policy came from a folder
rule takes the rule at the new folder when that rule allows less. `index` gives the
copy another policy, the deployment's rules still cap both, and a copy onto a
file already there with `if_exists: replace` keeps that file's own policy.
`action=move` is
the portal's move, keeping the file's id, history and references. Both are
audited with the source and the target, and the answer says when the target
folder is mounted on a site, where the file is then served.

## The name a file was given

A file's address is its name lowercased and cleaned (`SKILL.md` is filed at
`skill.md`), so two files never differ only by case. The name it was given is
recorded beside it as `original_filename` (#3026): by a portal upload, a
`manage_resource` create, a PUT to an upload link, an extract or a copy. It is
cleaned as the address is apart from lowercasing, so it never carries a path
(`../Evil.md` is recorded as `Evil.md`), and it is kept only when it differs
from the address by case alone. `get`, `list`, `fetch` and the Resources page's
routes report it, and every download offers the file under it: the portal's
Download, a download link and an old version's download. It reaches the
`Content-Disposition` header as a quoted ASCII `filename` and, when it is not
plain ASCII, an RFC 6266 `filename*` encoded value; it is never written there
raw. A site that serves the file's folder answers at the path it was given as well as at
its address (#3568, [Media folders](../server/sites.md#media-folders)): the file's details
list its **Website addresses**, each site and environment that serves it, for the sites
you can open, and say when it also answers where you cannot.

## When sites show a file

A file's **On sites** times (#3253) say when a site that makes a page from it, or
serves it as it is, shows it: **Visible from** and **Visible until** in the form for the file's
name, description and tags, or `visible_from` and `visible_until` on `manage_resource` create and update and
on the resource routes. Each is an ISO 8601 time with its zone, an empty string clears
one, and `visible_until` must be after `visible_from`. A new file with a time is never
on a site before it.

The times change nothing in Resources: whoever could open the file still can. The
file's details name the sites it is on and say whether it is waiting, ends at a time or
has ended, and a file that no site shows yet says so on its page. Changing a time needs the
authority to change the file. New content keeps the times, and so does a copy.
What a visitor gets outside them is in
[Content folders](../server/sites.md#content-folders).

## A file's type

A file is filed under one type, checked against its name and its bytes.

- **An upload link for several types** (#3025): `content_types` lists up to 20
  types in place of `content_type`. Each PUT states its type in `Content-Type`;
  a PUT that states none, or a generic one, is filed under the type its name and
  bytes are. A type that is not on the list is refused with 415 naming the list,
  and nothing is filed, so whoever holds the link chooses only among the types
  its issuer listed. A type a browser runs (HTML, SVG, JavaScript) is filed
  through a link only when the issuer listed it.
- **Extract by extension**: `manage_resource action=extract` takes
  `content_types_by_extension`, such as `{".svg": "image/svg+xml"}`, so the
  members with that extension are filed under that type. Each type must agree
  with its extension (`.png` cannot be `image/svg+xml`); an extension the
  platform does not know takes only a type a browser does not run.
- **Changing a type in place**: `manage_resource action=update` with
  `content_type`, or `PATCH /api/v1/resources/{id}` with `content_type`, changes
  a file's type without writing a new version of its bytes. The type is checked
  as a create's declaration is: an SVG filed as `text/plain` can become
  `image/svg+xml`, and the same on a PNG is refused, naming what the file is.
  Only someone who can modify the file (its owner, or an administrator) can
  change its type.

## Download links

A download link lets a connection or service that takes a file by URL fetch one
from Resources with no session or key (#2847). `manage_resource
action=download_link` with the file's `reference` (or its address), or **Copy
download link…** in the menu of a file, makes one for a file you can read, on the platform's public
address, ending in the file's name. It comes in two kinds (`expires`):

- `single_download` (the default): ends after its first full download, or after
  an hour if nobody downloads it. A `HEAD` request or a byte-range read does not
  count as the download, since fetchers often make one first.
- `6h`: anyone holding it can download the file for six hours.

The file is always served as a download (`Content-Disposition: attachment`,
`nosniff`), so HTML or SVG is never rendered from a link. An expired, used or
altered link answers 403, and a file since deleted 404. The link is signed with
a key derived from the browser-session signing key, so every replica checks
what any replica made; a used single download is recorded by its id
(`resource_download_uses`), so every replica refuses a second one. A deployment
with no `auth.browser_session.signing_key` or `portal.public_base_url` makes no
links and says so. The portal route is
`GET /api/v1/resources/{id}/download-link?expires=single_download|6h`.

### Downloading a selection

With several items selected, **Download** saves one zip of them (#3089), named
after the folder you are in (`2026-q3.zip`). A folder's menu has **Download as
ZIP** and **Copy download link…** for a zip of the folder named after it
(`raw.zip`), its files at their paths inside it (#3153). A selected folder is
included with everything in it, each file keeping its path below the folder you
are in. A card in the corner of the page says **Preparing the file…** while the
zip is made and then how far the download has got, and one download runs at a
time. A file you can view but not download is left out, and a notice names each
one. A folder's zip holds every file beneath it, up to 100,000 files and the
size an administrator sets under **Admin > Settings > Resources** (10 GiB unless
set): a larger one is refused with the folder's size and the limit. Files
picked one by one are up to 1,000 and 10 GB together: a larger selection cannot
be downloaded, and Download says why. The zip is streamed as it is read, a few files at
a time, so its size does not use server memory. **Copy download link…** makes
the same two kinds of link to the zip. The link holds the files as they are
when it is made: a file added to a folder later is not in it. The link is as
short for 25,000 files as for two, so it can be pasted anywhere a link to one
file can.

The portal route is `POST /api/v1/resources/zip-links` with the folder in view
(`scope`, `scope_id`, `path`), the selected files' `ids`, the selected
`folders` and `expires`; it answers the link, the zip's `name`, how many
`files` it holds and the selected files `left_out`. The size limit is
`GET`/`PUT /api/v1/admin/settings/resources`
([Admin API](../server/admin-api.md#resource-settings-endpoints)). An agent makes the same
link with `manage_resource action=download_link` and `references`, `filenames`
or a `folder` ([manage_resource](../server/tools.md#manage_resource)).

## Folders

A resource is at the top level of its library or in a folder of it. The top level lists the folders and the files that are there, not the files of the folders (#3636). A **folder path** is a slash-separated chain like `data/media-manager/shows`, and a file at the top level has none: its address is the library's followed by the file name, such as `mcp://global/prices.csv` (#3637). Each folder name is lowercase letters, digits and hyphens starting with a letter or digit (so a dated folder like `2026-09-26` is legal), a path is at most 8 folders deep and 200 characters, and a refusal names the rule you broke rather than restating the whole grammar.

A folder exists once it is created or once a file is filed under it, and it stays when its last file moves out or is deleted: folders are stored, one row per folder (`resource_folders`), so **New folder** creates one empty and a folder you emptied is still there to file into. Every write that files a resource records its folder and each folder above it in the same transaction, and the folders in use when this shipped were recorded by the migration that added the table. A folder is removed by deleting it (below).

A folder holding files that are not indexed one by one is found by `search` as one entry: its path, how many files it holds and of which types, a few of their names, and its description. **Name and description…** in a folder's menu writes that description, what the folder is for in a sentence (`PUT /api/v1/resources/folders/description`, or `manage_resource` `action: update` with `path` and `description`), and takes the authority to add files there. The entry is matched by meaning and by the words it holds, as a file is, so a folder is found by a word of its description. A new description reaches search when the folder's entry is next embedded, at most one index sweep later (5 minutes). A thousand archive files under one folder are one search entry and one embedding, and an agent that finds the folder lists its files.

![An empty folder](../images/screenshots/light/user-resources-empty-folder-light.webp#only-light)![An empty folder](../images/screenshots/dark/user-resources-empty-folder-dark.webp#only-dark)

![The libraries](../images/screenshots/light/admin-resource-tree-light.webp#only-light)![The libraries](../images/screenshots/dark/admin-resource-tree-dark.webp#only-dark)

The list shows the folder you are in: its folders first, then its files. Click a column heading to sort by it and again to turn the order around; the columns can be chosen and put in another order. Filters narrow it by kind, tag, person, project, attribute and when a file changed, and it can be shown as pictures. The server sorts (`sort=name`, `name_desc`, `updated`, `updated_asc`, `size`, `size_desc`), so the order covers the whole folder and not only the page that is shown. The files are shown first; when there are many, the numbers in the filters and the total follow a moment later. An administrator can add the column **Last opened**.

**Resources** on [Home](home.md) shows the newest files of every library you can open (#3670). The files that one person put into one folder within an hour are one line there, such as "42 files in photos", which opens the folder, so that a large upload leaves the other files in the list. The time counts from the newest of them, and a change to several files at once, such as moving them, counts in the same way. A file that is only shared with you has a line of its own, because its folder is not told. The route is `GET /api/v1/portal/resources/list?group=uploads&sort=-changed`; the newest file of an upload carries `upload.files`.

A folder's counts are exact and come from the server, with when anything beneath the folder last changed. The tree and the listing read one level at a time (`GET /api/v1/resources/facets?parent=<folder>`, #2837): the folders directly inside the folder opened, each with its count at every depth and how many folders it holds, so a library of tens of thousands of folders (an imap source's per-message attachment folders) opens a folder in tens of milliseconds where reading the whole tree took seconds and megabytes. The list comes in pages, and the foot of the list says how many folders and files there are. The top of a library lists no files, because every resource is filed under a folder. Each place is an address of its own, `/resources/lib/global/data/media-manager`, with the search, the filters, the order and the page in it, so it survives a reload, can be linked to, and Back returns to it. Each part of the path over the list opens that folder.

![A folder two levels in](../images/screenshots/light/admin-resource-folder-light.webp#only-light)![A folder two levels in](../images/screenshots/dark/admin-resource-folder-dark.webp#only-dark)

Search looks in **every folder you can open**, from wherever you are, because search is how you find a file you cannot place (#2293). It matches a file's name, description, folder, filename and tags, so a pipeline's files are found by the pipeline name their folder or tags carry. Each result says where it is, and **Show in folder** opens that folder. While you search, **All of Resources**, the library and **This folder** choose where to look. `GET /api/v1/resources?q=<word>` with no `scope` searches every library the caller can read.

![A search, each result naming where it is](../images/screenshots/light/admin-resource-search-light.webp#only-light)![A search, each result naming where it is](../images/screenshots/dark/admin-resource-search-dark.webp#only-dark)

A click on a file opens its page. **Details**, in its menu, opens beside the list instead: the picture, who can open it, where it is, its size, version and tags, when it changed, who uploaded it and what uses it, with **Previous** and **Next** to go through the list. Clicking one of its tags lists every file with that tag.

![The details of a file beside the list](../images/screenshots/light/user-resources-preview-light.webp#only-light)![The details of a file beside the list](../images/screenshots/dark/user-resources-preview-dark.webp#only-dark)

### Filtering by project and by attributes

**Project** and the attributes among the filters list the files of a project, holding an attribute value, or both (#3157). A project's files are those in its own library and those of other libraries that are linked to it (#3670). See [Attributes](attributes.md#in-lists).

### Attributes

A file and a folder each hold [attributes](../server/attributes.md), such as a billing code, set by anyone who can change the file or write in the folder (#3157). An agent sets them with `manage_resource action=update`: on a file by its `reference`, on a folder by its `scope` and `path`. A folder's attributes are its own and not those of the files in it. Moving or renaming a folder keeps its attributes and those of the folders under it, and deleting it deletes them.

### Thumbnails

A resource's tile is a **picture the platform draws**, in the headless Chrome that runs beside it (see [Thumbnail renderer](../server/configuration.md#thumbnails)), and stores beside the resource's own object. The browser paints the file through the same renderers the viewer uses, so the tile is what the viewer shows. Nobody has to open the library for a file to get one: a new or replaced file is drawn within seconds. Portal assets are drawn the same way. A tile is stored as WebP (PNG for HTML and JSX), and an image whose own file is smaller than its tile is its own tile, so an image's tile never takes more storage than the image (#3672).

**Anything the viewer renders as a document gets a tile**: markdown, CSV, TSV, JSON, NDJSON, plain text, HTML, JSX, SVG, and the code families the viewer lays out — YAML, XML, SQL, Python, JavaScript and CSS. A raster image is **scaled to cover** the tile rather than displayed at full size, for the formats a browser can decode: PNG, JPEG, GIF, WebP, AVIF, BMP and ICO. A TIFF, HEIC or PSD is never tried, because no browser decodes it. A type is matched whole, by its media type with any parameters removed, or by a `+json` or `+xml` structured suffix, and any other `text/` type is drawn as plain text. An Excel workbook, a Word document, a presentation, an OpenDocument file and an archive keep their content-type icon: each is a zip container, and before #1882 the Office types were matched on the "xml" inside their names and drawn as the text of their zip bytes. Tiles drawn that way were removed when the platform upgraded. Files are drawn twice so the library looks right in both colour schemes, and the tile shows the one matching the colour scheme you are in: everything drawn onto the platform's own page is drawn on its light and dark background, and HTML and JSX are drawn with the renderer set to each colour scheme, so a document's own `prefers-color-scheme` styles decide how its dark tile looks. SVG, a PDF page and a raster image are drawn as stored and keep a single image, used in both. **An SVG or an image keeps its transparency** (#1991). Its transparent areas stay transparent in the tile, and every list and card shows it on the same checkerboard the image viewer uses, so a white logo made for a dark background is visible in both colour schemes rather than a blank white rectangle. Tiles drawn before this were drawn again when the platform upgraded. Tiles are stored at 800×600, twice the size a card shows them at.

**A PDF shows its first page.** The tile page rasterizes page one with pdf.js and scales it to cover the tile. Since #1783 the viewer draws a PDF with that same library rather than handing it to the browser's plugin, so the tile and the page a reader opens are rendered by one engine. A PDF is held to a **32 MB** bound rather than the 1 MB one most families have, because only its first page is decoded and a single letter page scanned at 300dpi already measures about 2 MB; past that it keeps its content-type icon. A document that is password-protected, or whose bytes are not a PDF, records the reason and keeps its icon.

**A CSV or TSV shows its first rows**, and is held to the same **32 MB** bound a PDF has. A table's tile is its header row and the ten rows under it, so the platform hands the renderer the head of the file and nothing else -- cut at a record boundary, so a cell holding a line break is never torn. The tile is the one it has always been; what changed is that the file no longer has to be small to get it, which is why a 5 MB export now tiles beside the 7 KB one (#1802).

Anything larger than 1 MB keeps its content-type icon, apart from those three families, as do audio and video, which have no page to draw.

That list is the same one portal assets are drawn under, and it is the same table the viewer decides how to present a file with: if a browser can render it in the viewer, it can have a tile. It is written once per language — one Go definition and one browser definition, held to each other by a test — so that the two agree.

Reading a stored tile costs a few kilobytes, where the file itself may be megabytes.

A tile records the moment of the file it was drawn from. When a resource's content is replaced the tile is older than the file, and the platform draws it again; the old tile keeps showing until the new one lands, because one revision behind is worth more than no image.

A tile that is wrong can be replaced. **Preview image**, in a file's **Details**, shows the stored image and offers to make it again: it discards both variants and the platform draws the file again. It is there for whoever may change the file (its uploader, and anyone who may add to the library it is in) and for a type something draws.

A file the renderer could not draw says so in the same place, with the reason the renderer gave, and offers **Try again**. It says which part failed: the light tile is drawn first and kept when the dark one fails, so a file can show its light tile beside a note that the dark-mode picture could not be drawn. The platform does not try the same content again on its own, so one file that cannot be drawn does not hold up the rest; replacing the content tries again.

![Preview image, in the details of a file](../images/screenshots/light/admin-resource-thumbnail-light.webp#only-light)![Preview image, in the details of a file](../images/screenshots/dark/admin-resource-thumbnail-dark.webp#only-dark)

Drawing an image tile is a real read of the bytes, and it is audited as one — under its own `portal_preview` surface, the only one that does not stamp the resource's last-read time. Browsing a library of photographs therefore cannot clear the never-read flag on every image in it or change when it was last read ([Resource reads](../server/audit.md#resource-reads)).

## Acting on several files, and on a folder

Tick the box of a row to select it, Shift-click another box to take every row between the two, and the box in the heading for the whole page; one more press takes every file that matches. On a phone, **Select** starts it. The bar over the list then offers **Move…**, **Add tags…**, **Download** ([below](#downloading-a-selection)), removing tags and **Delete…**. Each file is its own request, so the ones that could move do, the ones that were refused stay where they were, and the result names what happened to each, with **Undo** for a few seconds. **Move…** asks for the library and the folder; folders move to another library the same way ([Moving a folder to another library](#moving-a-folder-to-another-library)). **Add tags…** adds to whatever each file already carries rather than replacing it.

![Several files selected](../images/screenshots/light/user-resources-multi-select-light.webp#only-light)![Several files selected](../images/screenshots/dark/user-resources-multi-select-dark.webp#only-dark)

![Moving several files at once](../images/screenshots/light/admin-resource-multi-select-move-light.webp#only-light)![Moving several files at once](../images/screenshots/dark/admin-resource-multi-select-move-dark.webp#only-dark)

Rows dragged onto a folder move there, and the notice has **Undo**. Files dropped from the desktop upload into the folder they were dropped on.

The menu of a row, also on a right-click, has **Show in folder**, **Details**, **Download**, **Name, description and tags…**, **Move to…**, **Upload a new version…**, **Copy reference** for assistants, **Copy download link…** and **Delete…**, as far as you may do each. A folder's name is lowercase letters, digits and hyphens, starting with a letter or digit, at most 31 characters. Type it as you like: under the field the form shows the name it will be saved as (#3544). With the keyboard, Enter opens a row, Backspace goes to the folder above, F2 opens the form for the name, and Delete asks to delete.

![The menu of a row](../images/screenshots/light/user-resources-context-menu-light.webp#only-light)![The menu of a row](../images/screenshots/dark/user-resources-context-menu-dark.webp#only-dark)

**Delete…** says how many files go before anything does, and names what uses them. The files go to [Trash](home.md), where each can be restored with all its versions for 30 days, and the folder is removed once nothing is filed in it (`DELETE /api/v1/resources/folders`). A file that a site shows stays unless you delete it by itself and say that the site may lose it. A folder whose files could not all be deleted stays, with the reason in the result. **New folder** records an empty folder (`POST /api/v1/resources/folders`), and needs the same authority an upload there does.

Renaming a folder, or nesting it under another, rewrites the path of every resource beneath it, and of every stored folder beneath it, at every depth, in one transaction: a half-renamed folder is not a state anyone can observe. Each of those resources records the address it left, so a citation written against the old address keeps resolving. The whole move is refused if any destination address is already taken, if you cannot change one of the files beneath the folder, or if it would put a folder inside itself — and a refusal moves nothing. One move covers up to 20,000 files. A folder a site serves is moved only after you confirm it, and a folder moves to another library the same way ([Moving a folder to another library](#moving-a-folder-to-another-library)).

Administrators can open, edit, and delete any resource by id, including persona material they do not belong to — otherwise an admin could upload a persona resource and then be unable to manage or remove it. Listing follows the same rule: a library an administrator may write is a library they may list, and their unnarrowed listing spans every library in the deployment. Anything less made the material they had just uploaded unfindable. What `search` ranks stays membership-scoped whoever asks: an administrator's discovery is not widened to every persona's library, because a search hands a caller material they did not ask for by name. Dereferencing a file the caller did name is a different question, and `fetch` answers an `mcp:resource:` reference on the same rule the by-id routes use, so an administrator is not told a file does not exist while the same session can download and replace it. `resources/read` answers on that rule too (#3191): it reads an address for every caller `manage_resource get` and `fetch` answer, which is a member of the library, a person the file or its folder is shared with, and an administrator who may write there. An address the caller may not read gets the answer an address with nothing at it gets. `resources/list` still lists by membership, so a file a caller may open this way is not in their list for it. Every other caller's listing is unchanged: their own library, the personas they belong to, and the global one.

The page of a file shows which prompts attach it, on **Used by**. Deleting a resource that prompts depend on does not break them: they keep serving and report the material as missing, so that its author can repair it.

**Used by** also lists the assets whose content [uses](../server/asset-references.md) the file, and marks any of them with a public link: a reference gives the file that asset's audience, so an asset anyone can open makes the file readable by anyone holding the link. Referencing assets you cannot open are counted but not named. Deleting a file that assets use names them first; the assets keep rendering, with that one file missing.

![Assets referencing a resource](../images/screenshots/light/admin-resource-used-by-assets-light.webp#only-light)![Assets referencing a resource](../images/screenshots/dark/admin-resource-used-by-assets-dark.webp#only-dark)

**Created by**, in the details, lists what has written the file: every automation, agent session and person that created or changed it, most recent first, with how many versions each saved. An automation and a session open on their own page. An automation is identified by its id, so a rename changes only what the row displays.

![What produced a resource](../images/screenshots/light/admin-resource-producers-light.webp#only-light)![What produced a resource](../images/screenshots/dark/admin-resource-producers-dark.webp#only-dark)

A file uploaded before writers were recorded names none rather than a guessed one. The one case the platform can derive without guessing is a resource a managed script uploaded, where exactly one script bears the name it was filed under.

A file opens at `/resources/{id}` (`/admin/resources/{id}` in the administrator's section), so it can be linked to, bookmarked, reloaded and opened in a second tab, and Back returns to the folder and the search it was left on. The page is built as the page of an [asset](assets.md#the-page-of-an-asset) is: the content fills it, and **Details**, **Versions** and **Used by** stand beside it. **Share** and **Download** are at the top, and the rest is in **More actions**. A note over the content says when the file is an older version, waits for approval, is not complete, or is not on any site yet.

![Resource detail](../images/screenshots/light/admin-resource-detail-light.webp#only-light)![Resource detail](../images/screenshots/dark/admin-resource-detail-dark.webp#only-dark)

## Sharing a file

A file is shared the way an asset is (#2258), in the same dialog (#2291). **Share** on a file's page shares it with a person by address or with a group, as **Can view** or **Can edit**, and lists who it is already shared with, each changeable in place. A file has no general link:

![Sharing a file](../images/screenshots/light/admin-resource-share-light.webp#only-light)![Sharing a file](../images/screenshots/dark/admin-resource-share-dark.webp#only-dark)

- A viewer opens the file at its own page and reads its content; an editor also renames it, edits its details and writes new versions, and may register a scratch table over it. Neither moves nor deletes it: that stays with whoever uploaded it and whoever may add to its folder.
- A person of an external persona opens a file shared with them as a viewer, whatever the share says.
- Sharing takes the same things sharing an asset does: someone who can change the file, and a persona that allows sharing. The recipient is told by the share email, unless you turn it off. A file has no public link.
- **Post to a channel** posts the file's page to one of the deployment's notification channels with an optional message. **Anyone who can sign in** shares the file with every signed-in person of an internal persona, as viewer, listed under **Posted to channels**; **Only people with access** posts the link and shares nothing.
- **Upload and share…**, in the menu of the folder that is open, uploads files and then asks whom to share them with.
- A person who opens a file they cannot read is offered **Request access**, which asks the file's uploader, as for an asset.
- Deleting a file takes access from everyone it is shared with; restoring it from Trash gives it back.

`GET /api/v1/resources/{id}/shares`, `POST /api/v1/resources/{id}/shares` (`shared_with_email` or `shared_with_persona`, `permission`, `message`, `notify`), `PATCH /api/v1/resources/{id}/shares/{shareID}` (`permission`), `DELETE /api/v1/resources/{id}/shares/{shareID}`, `GET /api/v1/resources/shared-with-me` and `POST /api/v1/resources/{id}/channel-shares` (`channel`, `target`, `access_mode` `authenticated` or `existing`, `message`) are the routes behind it.

An external persona can be set to let its people upload: each upload lands in the uploader's own folder and is shared on arrival with the people and personas the persona names. See [Uploads by external people](../personas/overview.md#uploads-by-external-people).

## Letting people write a Global folder

Everyone signed in reads Global, and only administrators write it. An administrator can let a person or a persona write one Global folder and everything beneath it, at any depth, including folders made later (#2684): **Edit access…** in the folder's menu lists who can write there and adds or removes a person or a persona. When the folder, or one above it, is a site's [media](../server/sites.md#media-folders), the form names the sites, since a write there changes what they serve.

Inside a folder they can write, a grantee uploads files (one at a time or in bulk), makes folders, writes new versions, renames, changes descriptions and tags, moves files and folders as long as the source and the destination are both folders they can write, deletes, and shares files the way [Sharing a file](#sharing-a-file) does. The granted folder itself is renamed, moved and deleted by administrators only, since that changes what the grant covers. Their Resources page offers Upload, New folder, moving and deleting inside those folders and nowhere else in Global.

- A folder covers its own path and what is beneath it by segment: a grant on `reports` covers `reports/q3` and never `reports2` or `reports-old`.
- A grant follows its folder: an administrator's rename or move of the folder rewrites its grants and the ones beneath it in the same change, and deleting the folder deletes them.
- A persona grant covers everyone whose roles reach that persona, including a person whose roles reach several personas.
- Grants are read on every request. A removed grant, or a person whose roles no longer reach a granted persona, is refused on their next write, on every replica. An [upload link](#upload-links) reads them again when its file arrives, so a grant removed after the link was issued refuses the upload.
- The persona's Resources level is a ceiling no grant overrides: a persona whose level allows no uploads writes no Global folder. A person of an external persona never sees Global, so a grant to an external person or persona is refused when it is saved, and one whose holder later becomes external grants nothing.
- A managed script writes where its author can write: a run acting for a grantee files under their folders, and a grant held by somebody else gives a run nothing.
- `manage_resource` upload, upload link, version, move and delete in `scope=global` follow the grants. A refusal names the Global folders the caller can write, or says they can write none.
- Only administrators see who holds grants. Adding and removing one is audited (`folder_grant_add`, `folder_grant_remove`).

`GET /api/v1/admin/resources/folder-grants?folder=<path>`, `POST /api/v1/admin/resources/folder-grants` (`folder`, and `email` or `persona`) and `DELETE /api/v1/admin/resources/folder-grants/{id}` are the administrator's routes; `GET /api/v1/resources/folder-grants/mine` answers the caller's own writable Global folders. Grants are stored as folder shares (`portal_shares.folder_path`, migration 000256).

## Moving a resource to another library

**Move to…** in the menu of a file moves it to another folder, or to another library. It offers the libraries you may put it in and nothing else:

- Your own library, always.
- A persona whose folder you write: one you belong to whose Resources setting is Upload to persona folder. Moving a file into a library and uploading one there are the same permission (#2899).
- A Global folder a write grant lets you write (#2684), and only those.
- Every persona, the global library, and a named person's library, for a platform administrator. These are offered wherever the form is opened from, on your own Resources page and in [Admin > Resources](admin-content.md#resources-admin) alike: the authority is the administrator's, not the page's, and the server grants every one of these targets whichever route the request arrives on.

![Moving a resource to another library](../images/screenshots/light/admin-resource-move-light.webp#only-light)![Moving a resource to another library](../images/screenshots/dark/admin-resource-move-dark.webp#only-dark)

The move rewrites the resource's row, not its content: the id, the stored file, the version trail, the table registration and the read history are all unchanged, and the blob is not copied. What does change is who can see the file and what it is called. The canonical `mcp://` URI names the library the file lives in, so it is rewritten to match — a file published to everyone whose URI still read `mcp://user/<sub>/...` would be a URI that lies.

Nothing that already points at the file breaks, and nothing that writes it stops. An asset that [references](../server/asset-references.md) it and a prompt that attaches it both record the resource's id, and the reference keeps the URI exactly as its author wrote it, so both keep rendering. A scheduled script that refreshes the file goes on refreshing it: the move rewrites where the file is filed and never who uploaded it, so whoever may replace its content before the move may after it, and so may their scripts ([Managed scripts](../scripts/security.md)). Text that hard-codes the old URI — a knowledge page, a script, a prompt's prose — resolves it by address rather than by id, and that keeps working too: every address a resource has answered to stays resolvable, and a live address always wins over a vacated one, so a file uploaded into the address you left is reached by its own URI and not by the alias.

A move into a library that already holds a file at that folder and name is refused, naming the file it collides with, and changes nothing. The move is recorded in the audit trail with who moved what, out of which library and folder and into which ([Resource moves](../server/audit.md#resource-moves)).

Moving to another **folder** works the same way: it rewrites the URI's path, records the address vacated, and refuses a collision by name; a library and a folder changed at once produce one URI carrying both, one alias for the one address left, and one audit event.

Agents move files and folders too, with `manage_resource action=move`, under the authority of the person they work for.

### Moving a folder to another library

**Move to…** on one folder moves the folder and everything in it, empty folders included, to another folder of its library or to another library, in one step or not at all (#3570). The form has the **Library**, which lists the ones you can write to, and the **Folder** in it. Every file keeps its id, versions, tags, tables and references, and its old address keeps answering for people who may open the file where it now is. Someone who could open the folder before and cannot after is answered at the old address as for a file that does not exist.

Before you move it, the form says:

- how many files move, their size and how many folders;
- who can open the files now and who can after the move;
- the names already taken there. One is enough to refuse the whole move, and a folder of that name already in the other library is one: two libraries' folders are never merged;
- the sites that serve the folder, a folder in it or a folder holding it. A site keeps the library and path it was given, so its pages stop serving the files. The move waits for **Move anyway**. A site you cannot open is counted and not named.

You need to be able to change every file in the folder and to write where it goes, and both are checked before anything changes. A folder that leaves Global loses its write grants; a file shared with someone on its own stays shared with them. An upload link issued for the old folder keeps filing into the old folder and never writes to a file that moved. One move covers up to 20,000 files. For a folder with more, the form names the first 20 of the folders in it with their number of files, to be moved one at a time, and says how many files are in none of them: open the folder, select those and move them, up to 500 at a time, or ask an assistant to move all of them (#3730). The 500 counts the files you select yourself; a folder is one item, whatever is in it. The audit trail has one `resource_folder_move` row naming both libraries, the folder and the number of files, beside the row each file has.

Renaming a folder a site serves, or dropping it on another folder, asks the same, because it stops the site serving it in the same way. An agent does all of this with `manage_resource action=move` and `folder` ([manage_resource](../server/tools.md#manage_resource)).

## Revising a resource's content

The **Versions** tab has every version with who made it, when and why.

![The versions of a file](../images/screenshots/light/admin-resource-lifecycle-light.webp#only-light)![The versions of a file](../images/screenshots/dark/admin-resource-lifecycle-dark.webp#only-dark)

**Changing the text of a file.** A text resource (CSV, JSON, Markdown, YAML, SQL, anything that can be shown as text) offers its text to whoever may change it, with **Edit** over the content. It opens the same editor an asset has, and **Save** writes what you have typed as the next version. Nothing else about the resource moves: the id, the canonical `mcp://` URI and the file name are what they were, so every citation and prompt attachment pointing at it keeps resolving. It is not offered for a family that is not text (an image, a PDF), nor for a file too large to load into an editor; those are replaced rather than edited.

**New version…** uploads a new file for an existing resource. The form shows the file there is now and the new one side by side, and refuses another kind of file. The resource keeps its id, its canonical `mcp://` URI, and its file name, so every `mcp:resource:<id>` citation and prompt attachment pointing at it keeps resolving, which deleting and uploading again does not. The uploaded file's own name is ignored for that reason; only the bytes, type, and size change. Agents connected at the time are told the resource list changed, so a client re-reads the new content rather than serving the old.

Every revision is recorded with its number, who uploaded it, when, and how large it was. Any version can be opened, compared and downloaded, and **Restore this version** makes a new version with that version's exact bytes rather than rewinding, so every version in between is kept. The new version says which one it came from. A revision the platform wrote on your behalf — a [table registration](../server/registered-tables.md) that had to correct the file before it could read it — carries a line beneath it saying what changed, so a revision nobody uploaded is not mistaken for one somebody did.

A version an automation needs approved before it reads it shows **Waiting for approval**, **Approved** or **Declined** beside it, with who decided, or a link to the request while it waits (#2439); an asset's version list shows the same. An approval covers that version alone. See [Reading only an approved version](../scripts/running.md#reading-only-an-approved-version).

History is bounded: a resource keeps its most recent 10 revisions by default ([`resources.managed.max_versions`](../server/configuration.md#managed-resources)), and a revision past the cap deletes the oldest version's stored file. The live content is never pruned, nor is a version an automation's run waits on or was approved to read, until that run ends.

An agent revises through the same path, without the portal step. `manage_resource action=replace_content` writes new bytes over an existing resource under your own permissions, and the result lands among the versions like any other revision, with its `change_summary` shown beneath it. `manage_resource action=create` files a new resource the same way. A [managed script](../scripts/running.md) reaches both, which is what lets a scheduled run refresh the file a dashboard reads without anybody uploading it again. See [manage_resource](../server/tools.md#manage_resource).

An agent that lands the same file every run passes `if_exists: replace` on the create instead of choosing between the two actions. The first call creates the file and every call after it revises that same file, so the run needs no memory of the id it wrote last time — which matters because a script's state is the thing that gets cleared and rewritten, and a create at an address that is already taken is refused.

## Deleting a resource

**Delete…** moves the file to [Trash](home.md) with all its versions. The question names what uses the file, and a file that a site shows needs a tick of its own. Links to the file stop working and the people it is shared with lose access until it is restored, which **Trash** offers for 30 days. Deleting it for good before that is a separate step in Trash.

An agent deletes with `manage_resource action=delete`, naming either the file's reference or the address it is filed at, under the same authority a replacement takes: its uploader, or an administrator of its library. That door is the one that asks first. Two kinds of record point at a resource and neither is a foreign key — an asset's content references it, and a prompt attaches it — because deleting the file must leave the thing that depended on it reporting the material as missing rather than losing the evidence it ever had any. Nothing in the database therefore stops a delete, so the tool refuses one while either of them, or a table registered over the file, still points at it, and says how many of each. `force: true` deletes anyway, leaving each of those pointing at a file that is not there and dropping any table over it. See [manage_resource](../server/tools.md#manage_resource).

### A file an export keeps current

The export tools land here too, which is how a file gets refreshed without its bytes passing through anybody. `api_export`, `trino_export` and `graphql_export` each take a `resource` destination naming a folder and a filename, and `platform.export` in a managed script takes `destination="resources"` with the path as its `key`. The first call creates the file; every call after it records the next version of that same file, because the path is the identity.

```
api_export  connection=acme operation_id=listOrders name="ACME orders"
            resource={"path": "datasets/acme", "filename": "orders.csv"}
```

The response goes from the upstream into storage without being held anywhere whole, so the size a file can be here is the library's own ceiling rather than anything a model or a script could carry. What the write did appears among its versions like every other revision, and a table registered over the file follows the new version and says so in the result. An upstream that answered with an error is refused rather than landed: the file keeps serving the version it had. See [Landing a response in a managed resource](../server/api-gateway.md#landing-a-response-in-a-managed-resource).

### Files delivered in an archive

An upstream that delivers a monthly `.zip` holding one CSV is loaded in three steps: land the archive, extract its CSV to a stable address, and register that address as a table once. `manage_resource action=extract` writes an archive's members out as managed resources, streaming, so the CSV can be as large as the extraction limits allow rather than anything a script could hold. In a managed script:

```python
exp = platform.call("api_export", {
    "connection": "files", "method": "GET", "path": "/deliveries/2026_10.zip",
    "name": "monthly delivery",
    "resource": {"path": "pipelines/feed/raw", "filename": "delivery.zip"},
})
ext = platform.call("manage_resource", {
    "action": "extract", "reference": exp["resource"]["reference"],
    "path": "pipelines/feed/staging", "members": "*.csv",
    "filename": "delivery.csv", "if_exists": "replace",
})
print(ext["members"][0]["uri"], "version", ext["members"][0]["version"])
```

The first run creates `pipelines/feed/staging/delivery.csv`. Register it once, with `follow` left on:

```
manage_table action=register reference=<ext["members"][0]["reference"]>
             connection=acme-scratch-resources table_name=feed_delivery
```

Every run after that records the next version of the same file, and the table follows it, which the extraction's `table_changes` reports. The warehouse load is then one statement against the table, `INSERT INTO warehouse.feed.deliveries SELECT ... FROM <the table's query name>`, run with `platform.call("trino_execute", ...)` on a connection that can read the scratch schema and write the warehouse. The statement names only tables, so nothing from the delivery is concatenated into it. The archive itself stays in `raw` with its own version history, so the delivery a load came from is still there to read. See [manage_resource](../server/tools.md#manage_resource) for what an extraction refuses and [Archive extraction limits](../server/configuration.md#archive-extraction-limits) for the limits.

## Querying a CSV resource as a table

A CSV, JSON-lines or Parquet resource has the same **Tables** card that an asset has, in its details. A JSON-lines or Parquet file brings every value back exactly, including the line breaks a CSV cell cannot carry, and its columns carry their types, with unsigned 32- and 64-bit integers read through a converted copy that widens them; see [CSV, JSON lines or Parquet](../server/registered-tables.md#csv-json-lines-or-parquet). **New table** asks for two things: the connection the table is created on, and what to call it. Your persona is added to the name as a prefix, because the schema it lands in is shared with everyone else who has that connection.

![Making a table from a file](../images/screenshots/light/admin-resource-table-register-light.webp#only-light)![Making a table from a file](../images/screenshots/dark/admin-resource-table-register-dark.webp#only-dark)

Whoever may change a file may make a table of it: its uploader, an editor it is shared with, whoever may add to its folder, and an administrator. An asset's table is made by its owner or an administrator. An agent you are working with can do it for you without the portal step, with `manage_table`, under the same rule.

Uploading a new revision moves the file, and the table keeps serving the revision it was registered against. The card says so, and making it again moves the table to the current version.

![A registration the file has moved on from](../images/screenshots/light/admin-resource-table-light.webp#only-light)![A registration the file has moved on from](../images/screenshots/dark/admin-resource-table-dark.webp#only-dark)

A spreadsheet export often has a line break inside a cell — a multi-line address in one column. A query engine splits records on newlines before it looks at the quotes, so each of those rows would come back torn into fragments with every later field in the wrong column. Registering such a file is refused, and the refusal says how many rows are affected and which columns they are in. A file whose lines end in a carriage return rather than a newline is refused for the same reason: the engine does not split on one, so the records that end in one are run together into a single row.

![A CSV that has to be corrected first](../images/screenshots/light/admin-resource-table-repair-offer-light.webp#only-light)![A CSV that has to be corrected first](../images/screenshots/dark/admin-resource-table-repair-offer-dark.webp#only-dark)

**Save a corrected version and create the table** does the correction for you: every record gets its own line, every cell goes back onto one line, and the text is converted to UTF-8 if it was not already. The result is a new version of the file itself, so the bytes you uploaded stay as the version before it and the correction can be taken back by going back to that version. The form then says what changed, and so does the new version in the list of versions.

![What the correction changed](../images/screenshots/light/admin-resource-table-repaired-light.webp#only-light)![What the correction changed](../images/screenshots/dark/admin-resource-table-repaired-dark.webp#only-dark)

The same description is recorded on the version the correction wrote, so the list of versions still says why the file changed. The version below it has none: those are the bytes you uploaded.

A table registered this way goes on correcting the file. If the next revision you upload has the same problem — the same weekly export from the same spreadsheet — the correction is made again, as a new version above the one you uploaded, and the table moves onto it. The revision you uploaded is still there and still restorable, and the reply to the upload says both what happened to the table and what the correction changed. The card labels such a table *Corrects the file*. Registering the same name again without asking for the correction turns it off.

![The corrected version among the versions](../images/screenshots/light/admin-resource-corrected-version-light.webp#only-light)![The corrected version among the versions](../images/screenshots/dark/admin-resource-corrected-version-dark.webp#only-dark)

See [Registered Tables](../server/registered-tables.md).

## Seeing what is actually used

A file's **Details** say how often it was read in the last 30 days and by which way: assistants, searches by assistants, or the portal and programs, and when it was last read. An administrator can add the column **Last opened** to the list.

These counts come from the read audit trail, so they are bounded by the deployment's audit retention window, and a deployment with `audit.enabled: false` records no reads and shows no usage (reads themselves are unaffected). Listing resources is not a read: only content actually served counts.

## Attaching resources to a prompt

A prompt is a procedure, and a procedure usually depends on material: the template it fills, the checklist it follows, the brand header it embeds. The page of a prompt has the card **Attached files**, where the prompt's owner (or an admin, for shared prompts) attaches resources from a searchable picker, orders them, and detaches them. The order is authored, not incidental, because it is the order the agent receives them in.

Every agent that runs the prompt receives the attached material as authoritative: text files inline, larger or binary files as links it can read on demand.

An attachment must be at least as widely visible as the prompt. A private resource belongs only on your own personal prompts, and a persona resource only on prompts for that same persona. Attaching something narrower is refused with a message naming the resource, and so is requesting promotion of a prompt that still carries it, because a shared prompt whose materials most readers cannot open is worse than one with no materials at all.

