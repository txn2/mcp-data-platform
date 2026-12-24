---
description: "Managed resources in the portal: the file manager, folders, uploads, revisions, and registering a CSV as a table."
---

# Resources

Resources are human-uploaded inputs an agent uses as-is: report templates, brand files, data dictionaries, sample payloads, and reference documents. Assets are AI-generated outputs. Knowledge pages are curated facts to search and synthesize. Memory is per-user recall. If it existed before the conversation and the agent should use it verbatim, it is a resource.

That is the whole test for which surface a file belongs on, and [Content Model](../concepts/content-model.md) covers the four layers in full, including the operator rule that makes an approved template mandatory. The page states the same split in its empty state and its upload dialog, so the choice is in front of you at the moment you make it. Agents reach a resource during a session through the MCP `resources/read` protocol method.

An uploaded resource is also **discoverable through `search`**, the front door agents are steered to. A background indexer embeds each resource's metadata and a bounded prefix of its readable contents -- a text file's, a PDF's, an Office document's -- so a data dictionary is found by a column name that appears only inside the file, and a deck by a phrase on one of its slides. How much of a file search reads is the file's **Search** setting (#2111): **Contents** (its details and a prefix of its contents), **Details only** (its name, description, folder, filename and tags, with no content read or kept) or **Not indexed** (not in search one by one; still listed in its folder, readable by its URI, and found through its folder, below). The upload dialogs, **Edit details** and **Replace** offer it, and the preview pane shows it. **Default** leaves it to the deployment's `resources.index` rules, which decide by folder, file type, size, library and where the write came from ([Search indexing](../server/configuration.md#search-indexing)); with no rules a table of values (CSV, TSV, newline-delimited JSON) is indexed on its details alone and everything else on its contents. A pipeline writes such files in bulk, and their contents are the densest text an embedding model reads. Search results carry an `mcp:resource:<id>` reference that `fetch` reads in full: text inline, a PDF as its extracted text, an Office document as its XML parts, an image as the picture itself, an archive (zip, tar, tar.gz) as its first 200 members and how many it holds, and anything else as its record with the `manage_resource` calls that download it (`download_link`) or write an archive's files out (`extract`); none of an archive's or another binary file's bytes are returned (#3092). Only a file over 1 MB comes back as metadata plus its URI. Search results also carry a resource link a client with native resource support can attach directly. Visibility is the same as everywhere else: global resources reach every caller, persona resources only their members, and personal resources only their owner. Indexing runs off the request path, but the upload enqueues its own indexing job rather than waiting for a periodic sweep, so a just-uploaded file is findable by its name and description immediately and by its contents seconds later, once the indexer has read it. A replacement upload and a metadata edit enqueue the same way. Content indexing needs the background index queue, which requires a database and a configured embedding provider; without one, resources are still searchable by their metadata. Files larger than 8 MB are indexed on metadata alone.

![Resources](../images/screenshots/light/user-resources-light.webp#only-light)![Resources](../images/screenshots/dark/user-resources-dark.webp#only-dark)

The page is a file manager (#1872): a folder tree on the left, one listing of the folder you are in, and a preview pane on the right. It behaves like the file managers people already know (Finder, Explorer, the list view of Google Drive or the S3 console), and the rest of this page describes what it does.

The tree's top-level folders are **My Resources**, **Shared with me**, **Global**, and one folder per persona you can read: the personas you belong to and the ones you administer, or, for a platform administrator, every persona the deployment defines. A platform administrator also has a **People** folder holding one folder per person whose resources exist, named by their address and read when it is opened, which is how an administrator browses somebody else's resources. Every folder beneath a top-level folder expands with a chevron and shows how many files it holds at every depth; the folder you are in is highlighted and its ancestors are open. The tree follows the WAI-ARIA tree pattern: Up and Down move between folders, Right opens one or steps into it, Left closes one or steps out, and Enter opens the folder. A location is written as a path from its top-level folder, `/Global/data/weekly`, in the path bar, the preview pane, the move dialog, the upload destination and each search hit. Internally each top-level folder is a scope (a person, a persona, or global); the page never calls it anything but a folder.

**Shared with me** lists the files other people have shared with you, directly or through your persona (#2258): each with who shared it, when, and whether you can view or edit it. A row opens the file. It has no folders and takes no upload. A person of an [external persona](../personas/overview.md#external-personas) has no Global folder.

The page opens on My Resources. The All view the page used to open on had no place in a tree and was retired; a search across a top-level folder replaces it, and a link to the old All view opens My Resources.

The folder you are in is where an upload lands, and the dialog states that destination and who will be able to see the file before you choose one. **Upload** and **New folder** are offered wherever you may add to something: My Resources when your persona's Resources setting lets you upload to your own folder (Own folder, or Own and persona folders, for people of the organization, Read and upload to their own folder for an [external persona](../personas/overview.md#uploads-by-external-people)), a persona's folder when you belong to that persona and its Resources setting is Own and persona folders, and every top-level folder including Global when you are a platform administrator. That is the same rule the server applies to the request, read from who you are rather than from which page you are on, so a control is never offered where the upload would be refused and never withheld where it would be accepted. An empty folder you may not add to says who publishes there instead, so a read-only folder reads as read-only rather than as an empty page. When your own folder takes no upload, the path bar says so where Upload would be: "Uploads are not turned on for you. An administrator turns them on in your persona." (#2744). For a person of an external persona, the upload dialog says that staff who look after files from outside the organization, and administrators, can see what they upload.

A persona's folder is where its people share files. When the persona's Resources setting is **Own and persona folders**, everyone in the persona adds files to its folder, replaces them, renames and moves them within it, and deletes them, whoever uploaded them, and the folder's line says everyone in the persona shares it. At **Read only** its people read the folder and add nothing; at **Own folder** they do not see it. Membership counts however a person holds the persona: through their identity provider's roles, the role mapping, or an assignment in [Admin > Users](../personas/people.md). Platform administrators write every folder. No role grants a persona's folder on its own; the `persona-admin:<name>` role earlier releases read is no longer recognized (#2899).

![The Global folder on the Resources page](../images/screenshots/light/user-resources-global-light.webp#only-light)![The Global folder on the Resources page](../images/screenshots/dark/user-resources-global-dark.webp#only-dark)

Uploading opens a modal for the file plus its folder, display name, description, and tags. The folder is a dropdown carrying the folders the top-level folder already has, and it defaults to the one you are standing in, so a file is never filed somewhere you did not expect and the folders that exist are on screen at the moment you file into one. Its last entry, **New folder...**, swaps the control for a text field and accepts any path you type; a link beside it leads back to the list. A folder that does not exist yet stays typeable, and filing a file into it creates it; **New folder** on the page creates one empty. Six folder names are suggested for the first level and each is spelled out as you pick it: `data` are records to read as fact rather than as an example (rosters, mappings, rate tables), `visual` are logos, photographs, diagrams, and design elements meant to be displayed, `templates` are layouts a deliverable must be produced in, `playbooks` are procedures to follow rather than summarize, `samples` are examples to pattern-match against, and `references` are documents to consult. `data` and `samples` are the pair most easily confused: the same CSV is a sample when the agent should copy its shape and data when the agent should read its rows. They are suggestions and not a closed set — any path you type is accepted. The file itself may be any format — documents, spreadsheets, images, media, archives, CAD exports — apart from executables, which are refused by both extension and MIME type ([Accepted types](../server/content-viewers.md#accepted-types)).

![Upload resource](../images/screenshots/light/user-resource-upload-light.webp#only-light)![Upload resource](../images/screenshots/dark/user-resource-upload-dark.webp#only-dark)

### Uploading many files at once

**Upload** > **Many files or a folder...** loads a set of files in one action: several picked at once, a whole folder, files and folders dropped onto the dialog, or a `.zip` archive, which is unpacked in the browser. A picked folder's subfolders, and an archive's, become folders beneath the one you choose, so a brand kit that arrives as `logos/color/` and `logos/reversed/` is filed the same way. System files (`.DS_Store`, `__MACOSX/`, `Thumbs.db` and other dotfiles) are left out.

Files dropped from the desktop onto the listing, onto a folder row or onto a tree node open this dialog with the dropped files in it and that folder as the base folder. What is shared is set once for the whole batch: the top-level folder, the base folder, the tags, and a description with `{name}` standing for each file's display name. Each file's display name defaults to its file name without the extension and can be changed in the list before the upload starts. The list shows where each file will be filed and marks the ones a generated document can reference directly as an image (PNG, JPEG, GIF, WebP, AVIF and SVG); source art such as EPS and PDF is stored as uploaded and is not converted.

A batch holds at most 5,000 files, each within the deployment's upload limit (1 GiB unless an administrator sets another under **Admin > Settings > Resources** or in the configuration file, #3572), and an archive at most 1 GiB. A file over a limit, a blocked type, or two files that would land at the same folder and name are listed as not sent before anything is uploaded. Files are sent four at a time, each as its own upload, so a file that fails leaves the ones already stored in place; the list shows each file's progress and result, and **Retry failed** sends the failures again.

Sending a folder a second time does not file a second copy of it. A file whose folder and name already hold a resource is compared with it by content: the same bytes are reported **Unchanged** and nothing is written, and different bytes become that resource's next version, keeping its id, address, name, description and tags. A resource uploaded before content hashes were recorded has nothing to compare against, so its first re-upload is recorded as a new version.

The portal does this through the create route every upload uses, `POST /api/v1/resources`, with the form field `if_exists=skip_unchanged` ahead of the file part. The answer carries `outcome`: `created` (201), `revised` or `unchanged` (200). Without the field, or with `if_exists=fail`, an address that is taken is refused with 409 as before. Each version records the SHA-256 of its bytes as `content_sha256` in the version history.

## Upload links

An upload link lets something without a session put files into a folder: an
agent's shell, for a file too large for a tool call (#2639), or an external
service that delivers its output by URL (#2844). `manage_resource
action=upload_link`, or **Upload > Upload link...** on the Resources page (and
**Upload link here...** on empty space), makes one for a folder you can write,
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
`if_exists: replace` (the tool's parameter, or the dialog's choice) records a
PUT to an address that already holds a file as that file's next version, with
its id, URI and filename kept; a link issued without it never overwrites a
file, and such a PUT is refused (422) (#2854). A PUT that files
nothing (a body past the size answers 413, a refused type 422) gives its place
back, so the service can send it again. A full, revoked, expired or unknown
link answers 404, told apart to no one.

The link needs no session or key: it is the credential. It is shown once, in
the tool's answer or the portal's **Upload link ready** dialog. Only the
token's SHA-256 is stored (`resource_upload_links`), with every file the link
filed and the last failure. **Upload > Upload links** lists the links you made
(from the portal or through an agent) that can still take a file, with their
folder, type, files filed and expiry, and **Revoke** ends one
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
list its **Addresses on sites**, each site and environment that serves it, for the sites
you can open, and say when it also answers where you cannot.

## When sites show a file

A file's **On sites** times (#3253) say when a site that makes a page from it, or
serves it as it is, shows it: **Show from** and **Show until** in the file's Edit
dialog, or `visible_from` and `visible_until` on `manage_resource` create and update and
on the resource routes. Each is an ISO 8601 time with its zone, an empty string clears
one, and `visible_until` must be after `visible_from`. A new file with a time is never
on a site before it.

The times change nothing in Resources: whoever could open the file still can. The
listing gets an **On sites** column when a file in it is waiting, ends at a time or has
ended, and the file's details name the sites it is on. Changing a time needs the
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
link** on a file (its right-click menu, or the button beside Copy URI in the
preview pane), makes one for a file you can read, on the platform's public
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

With two or more items selected, **Download** in the selection bar and in the
preview pane saves one zip of them (#3089), named after the folder you are in
(`2026-q3.zip`). With one folder selected, the preview pane shows how many files
it holds and their size, and offers **Download** and **Copy link** for a zip of
the folder named after it (`raw.zip`), its files at their paths inside it
(#3153). A selected folder is included with everything in it, each file
keeping its path below the folder you are in. A card in the
corner of the page says **Preparing the file…** while the zip is made and then
how far the download has got, and one download runs at a time. A file you can view but not download is left out, and a notice
names each one and says how many are in the zip. A folder's zip holds every
file beneath it, up to 100,000 files and the size an administrator sets under
**Admin > Settings > Resources** (10 GiB unless set): a larger one is refused
with the folder's size and the limit, and Download stays disabled with that
reason until the selection changes. Files picked one by one are up to 1,000: a
larger selection disables Download, its tooltip says how many the selection
has, and nothing is fetched. The zip is streamed as it is read, a few files at
a time, so its size does not use server memory. **Copy link** in the preview pane makes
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

A resource is filed under a **folder path** inside its library: a slash-separated chain like `data/media-manager/shows`. Each folder name is lowercase letters, digits and hyphens starting with a letter or digit (so a dated folder like `2026-09-26` is legal), a path is at most 8 folders deep and 200 characters, and a refusal names the rule you broke rather than restating the whole grammar.

A folder exists once it is created or once a file is filed under it, and it stays when its last file moves out or is deleted: folders are stored, one row per folder (`resource_folders`), so **New folder** creates one empty and a folder you emptied is still there to file into. Every write that files a resource records its folder and each folder above it in the same transaction, and the folders in use when this shipped were recorded by the migration that added the table. A folder is removed by deleting it (below).

A folder holding files that are not indexed one by one is found by `search` as one entry: its path, how many files it holds and of which types, a few of their names, and its description. **Describe...** on a folder's menu writes that description, what the folder holds in a sentence (`PUT /api/v1/resources/folders/description`, or `manage_resource` `action: update` with `path` and `description`), and takes the authority to add files there. The entry is matched by meaning and by the words it holds, as a file is, so a folder is found by a word of its description. A new description reaches search when the folder's entry is next embedded, at most one index sweep later (5 minutes). A thousand archive files under one folder are one search entry and one embedding, and an agent that finds the folder lists its files.

![An empty folder](../images/screenshots/light/user-resources-empty-folder-light.webp#only-light)![An empty folder](../images/screenshots/dark/user-resources-empty-folder-dark.webp#only-dark)


![The Resources file manager](../images/screenshots/light/admin-resource-tree-light.webp#only-light)![The Resources file manager](../images/screenshots/dark/admin-resource-tree-dark.webp#only-dark)

The listing shows the folder you are in as one table: its folders first, then its files, a folder row and a file row being the same row. **Name**, **Modified** and **Size** sort when their header is clicked (a second click reverses the order), and the sort is asked of the server (`sort=name`, `name_desc`, `updated`, `updated_asc`, `size`, `size_desc`), because a folder is paged and a sort in the browser would order only the files that had arrived. The administrator's page adds a **Last read** column. A tile view shows the same entries with each file's thumbnail, and the choice between rows and tiles is remembered.

A folder's counts are exact and come from the server, with when anything beneath the folder last changed. The tree and the listing read one level at a time (`GET /api/v1/resources/facets?parent=<folder>`, #2837): the folders directly inside the folder opened, each with its count at every depth and how many folders it holds, so a library of tens of thousands of folders (an imap source's per-message attachment folders) opens a folder in tens of milliseconds where reading the whole tree took seconds and megabytes. A folder holding thousands of folders draws its first 200 rows, in the tree and in the listing, and the rest as you scroll. The Move and upload dialogs, which offer every folder of the library, read the whole tree when they open. The listing asks the server for one level (`GET /api/v1/resources?path=<folder>&direct=true`), so the status line at the foot of the listing (the folders and files at this level, and the selection's count and size) counts what the folder holds, and a longer folder loads as you scroll. A top-level folder's root lists no files, because every resource is filed under a folder. Each location is an address of its own, `/resources/lib/global/data/media-manager` (`/resources/lib/person:<id>/...` for a person under People), so a folder survives a reload, can be linked to, and the browser's Back steps out one level. The path bar has its own **Back**, **Forward** and **Enclosing folder** buttons, and each segment of the path opens that folder.

![A folder two levels in](../images/screenshots/light/admin-resource-folder-light.webp#only-light)![A folder two levels in](../images/screenshots/dark/admin-resource-folder-dark.webp#only-dark)

Search looks in **every folder you can open** -- My Resources, Global and each persona's -- from wherever the file manager is open, because search is how you find a file you cannot place (#2293). It matches a file's name, description, folder, filename and tags, so a pipeline's files are found by the pipeline name their folder or tags carry. Each hit shows its folder from the top, with **Show in folder**, which opens that folder in the tree with the hit selected. **This folder only**, beside the box, keeps a search in the open folder and the folders beneath it; it is off until you turn it on. `GET /api/v1/resources?q=<word>` with no `scope` searches every library the caller can read.

![A search across a top-level folder, each hit naming where it is](../images/screenshots/light/admin-resource-search-light.webp#only-light)![A search across a top-level folder, each hit naming where it is](../images/screenshots/dark/admin-resource-search-dark.webp#only-dark)

Clicking a file selects it and shows it in the **preview pane**: its thumbnail, description, location, size, when it changed, who uploaded it, its URI and its tags, with **Open**, **Download** and **Copy URI**. Download shows the download running, and a failure says why, as on the asset page ([Download progress](assets.md), #2614); one download runs at a time. Clicking one of its tags lists every file in the top-level folder carrying it. Selecting several shows their count, their total size and the actions over them; with nothing selected the pane describes the folder you are in. The pane can be hidden, and is off below 1280 pixels of width. A file opens on a double-click or Enter. Every other list in the portal opens its row on a click; Resources is the stated exception, because a file manager selects a file on a click and previews it, and opening ten files one at a time to find the right one is ten round trips.

![A file in the preview pane](../images/screenshots/light/user-resources-preview-light.webp#only-light)![A file in the preview pane](../images/screenshots/dark/user-resources-preview-dark.webp#only-dark)


### Filtering by project and by attributes

**Project** and **Attributes** above the file manager list the files and folders linked to a project, holding an attribute value, or both, from every library you can open (#3157). **Project: In no project** keeps you in the folder and shows only what is in no project. See [Attributes](attributes.md#in-lists).

### Attributes

A file and a folder each hold [attributes](../server/attributes.md), such as a billing code, set by anyone who can change the file or write in the folder (#3157). An agent sets them with `manage_resource action=update`: on a file by its `reference`, on a folder by its `scope` and `path`. A folder's attributes are its own and not those of the files in it. Moving or renaming a folder keeps its attributes and those of the folders under it, and deleting it deletes them.

### Thumbnails

A resource's tile is a **PNG the platform draws**, in the headless Chrome that runs beside it (see [Thumbnail renderer](../server/configuration.md#thumbnails)), and stores beside the resource's own object. The browser paints the file through the same renderers the viewer uses, so the tile is what the viewer shows. Nobody has to open the library for a file to get one: a new or replaced file is drawn within seconds. Portal assets are drawn the same way.

**Anything the viewer renders as a document gets a tile**: markdown, CSV, TSV, JSON, NDJSON, plain text, HTML, JSX, SVG, and the code families the viewer lays out — YAML, XML, SQL, Python, JavaScript and CSS. A raster image is **scaled to cover** the tile rather than displayed at full size, for the formats a browser can decode: PNG, JPEG, GIF, WebP, AVIF, BMP and ICO. A TIFF, HEIC or PSD is never tried, because no browser decodes it. A type is matched whole, by its media type with any parameters removed, or by a `+json` or `+xml` structured suffix, and any other `text/` type is drawn as plain text. An Excel workbook, a Word document, a presentation, an OpenDocument file and an archive keep their content-type icon: each is a zip container, and before #1882 the Office types were matched on the "xml" inside their names and drawn as the text of their zip bytes. Tiles drawn that way were removed when the platform upgraded. Files are drawn twice so the library looks right in both colour schemes, and the tile shows the one matching the colour scheme you are in: everything drawn onto the platform's own page is drawn on its light and dark background, and HTML and JSX are drawn with the renderer set to each colour scheme, so a document's own `prefers-color-scheme` styles decide how its dark tile looks. SVG, a PDF page and a raster image are drawn as stored and keep a single image, used in both. **An SVG or an image keeps its transparency** (#1991). Its transparent areas stay transparent in the tile, and the listing, the preview pane and every card show it on the same checkerboard the image viewer uses, so a white logo made for a dark background is visible in both colour schemes rather than a blank white rectangle. Tiles drawn before this were drawn again when the platform upgraded. Tiles are stored at 800×600, twice the size a card shows them at.

**A PDF shows its first page.** The tile page rasterizes page one with pdf.js and scales it to cover the tile. Since #1783 the viewer draws a PDF with that same library rather than handing it to the browser's plugin, so the tile and the page a reader opens are rendered by one engine. A PDF is held to a **32 MB** bound rather than the 1 MB one most families have, because only its first page is decoded and a single letter page scanned at 300dpi already measures about 2 MB; past that it keeps its content-type icon. A document that is password-protected, or whose bytes are not a PDF, records the reason and keeps its icon.

**A CSV or TSV shows its first rows**, and is held to the same **32 MB** bound a PDF has. A table's tile is its header row and the ten rows under it, so the platform hands the renderer the head of the file and nothing else -- cut at a record boundary, so a cell holding a line break is never torn. The tile is the one it has always been; what changed is that the file no longer has to be small to get it, which is why a 5 MB export now tiles beside the 7 KB one (#1802).

Anything larger than 1 MB keeps its content-type icon, apart from those three families, as do audio and video, which have no page to draw.

That list is the same one portal assets are drawn under, and it is the same table the viewer decides how to present a file with: if a browser can render it in the viewer, it can have a tile. It is written once per language — one Go definition and one browser definition, held to each other by a test — because it used to be written out four times and the four had stopped agreeing.

Before this the tile *was* the file: an image was fetched at full size and scaled down by the browser, anything past a size cutoff drew nothing at all, and a library of documents — PDFs above all — was a wall of identical icons. Reading a stored tile costs a few kilobytes instead of a few megabytes.

A tile records the moment of the file it was drawn from. When a resource's content is replaced the tile is older than the file, and the platform draws it again; the old tile keeps showing until the new one lands, because one revision behind is worth more than no image.

A tile that is wrong can be replaced. The **Thumbnail** panel in a resource's sidebar shows the stored image and offers **Recapture**: it discards both variants and the platform draws the file again. It is there for whoever may change the file — its uploader, and anyone who may add to the library it is in — and for a type something draws; there is no tile for anyone else to be wrong about.

A file the renderer could not draw says so on the panel, with the reason the renderer gave, and offers **Try again**. The panel says which part failed: the light tile is drawn first and kept when the dark one fails, so a file can show its light tile beside a note that the dark-mode picture could not be drawn. The platform does not try the same content again on its own, so one file that cannot be drawn does not hold up the rest; replacing the content tries again. While a tile is being drawn, **Recapture** is unavailable.

![The Thumbnail panel on a resource, with its Recapture control](../images/screenshots/light/admin-resource-thumbnail-light.webp#only-light)![The Thumbnail panel on a resource, with its Recapture control](../images/screenshots/dark/admin-resource-thumbnail-dark.webp#only-dark)

Drawing an image tile is a real read of the bytes, and it is audited as one — under its own `portal_preview` surface, the only one that does not stamp the resource's last-read time. Browsing a library of photographs therefore cannot clear the never-read flag on every image in it or reorder the *Recently read* sort ([Resource reads](../server/audit.md#resource-reads)).

## Acting on several files, and on a folder

Selection works the way it does in a file manager: a click selects one row, Shift-click selects the range from the last row clicked, Cmd- or Ctrl-click adds or removes one, Cmd- or Ctrl-A selects everything in the folder, and Escape clears. The checkbox column does the same thing with the mouse alone. A bar above the listing offers **Download** (for two or more items, [below](#downloading-a-selection)), **Move to**, **Tag** and **Delete** over the selection. Each file is its own request, so the ones that could move do, the ones that were refused stay where they were, and the report names what happened to each. **Move to** picks the destination from the top-level folder's tree and states it as a path; on a single folder it also moves the folder to another library ([Moving a folder to another library](#moving-a-folder-to-another-library)). **Tag** adds to whatever each file already carries rather than replacing it, and a selected folder stands for every file inside it. Re-filing forty resources used to mean opening forty Edit dialogs.

![Several files selected](../images/screenshots/light/user-resources-multi-select-light.webp#only-light)![Several files selected](../images/screenshots/dark/user-resources-multi-select-dark.webp#only-dark)


![Moving several files at once](../images/screenshots/light/admin-resource-multi-select-move-light.webp#only-light)![Moving several files at once](../images/screenshots/dark/admin-resource-multi-select-move-dark.webp#only-dark)

Rows dragged onto a folder row, a tree node or a segment of the path move there, within the same top-level folder. The move happens on the drop and the notice it leaves has **Undo**, which puts every moved file and folder back where it was. Files dropped from the desktop upload into the folder they were dropped on.

Right-clicking a row opens a menu with **Open**, **Rename**, **Move to**, **Tag**, **Copy URI** and **Delete**; right-clicking empty space offers **New folder** and **Upload here**. **F2** renames the selected row in place: a file's name, or a folder's last segment. A folder's name is lowercase letters, digits and hyphens, starting with a letter or digit, at most 31 characters. Type it as you like: under the field, for a new folder and a renamed one, the page shows the name it will be saved as, so `Spring Photos` reads "Saved as spring-photos" before you save it (#3544). The keyboard follows the same model: Up and Down move through the rows, Shift extends the selection, Enter opens, Backspace goes to the enclosing folder, and Cmd- or Ctrl-Backspace (or Delete) deletes.

![The context menu on a row](../images/screenshots/light/user-resources-context-menu-light.webp#only-light)![The context menu on a row](../images/screenshots/dark/user-resources-context-menu-dark.webp#only-dark)


**Delete** on a selection that includes a folder names everything that will go before anything does. The dialog opens at once and counts the files inside the folder itself, showing *Counting files...* with its Delete button held until the count is in, and a count that fails is shown in the dialog with **Retry**. It then deletes each file inside the folder through the same route a single delete takes (its stored content and versions go with it), and finally the folder, which the server removes only once nothing is filed in it (`DELETE /api/v1/resources/folders`). A folder whose files could not all be deleted stays, with the reason in the report. **New folder** records an empty folder (`POST /api/v1/resources/folders`), and needs the same authority an upload into that top-level folder does.

Renaming a folder, or nesting it under another, rewrites the path of every resource beneath it, and of every stored folder beneath it, at every depth, in one transaction: a half-renamed folder is not a state anyone can observe. Each of those resources records the address it left, so a citation written against the old address keeps resolving. The whole move is refused if any destination address is already taken, if you cannot change one of the files beneath the folder, or if it would put a folder inside itself — and a refusal moves nothing. One move covers up to 20,000 files. A folder a site serves is moved only after you confirm it, and a folder moves to another library the same way ([Moving a folder to another library](#moving-a-folder-to-another-library)).

The Resources page provides:

- **Folder tree**: My Resources, Global, each persona you can read, and, for a platform administrator, People; counts, the current folder highlighted, keyboard navigation
- **Path bar**: Back, Forward and Enclosing folder, the location as clickable segments that also take a drop, search, the rows/tiles switch, the preview pane toggle, **New folder** and **Upload**
- **Listing**: folders then files in one table with sortable Name, Modified and Size columns (and Last read for an administrator), or as tiles
- **Preview pane**: the selected file, folder or selection, with its actions
- **Selection**: click, Shift-click, Cmd/Ctrl-click, Cmd/Ctrl-A and the checkbox column, with Move to, Tag and Delete over what is picked
- **Drag and drop**: rows onto a folder, a tree node or the path to move them, with Undo; files from the desktop to upload them
- **Context menu and keyboard**: Open, Rename (F2), Move to, Tag, Copy URI, Delete; New folder and Upload here on empty space
- **Status line**: the folders and files at this level, and the selection's count and size
- **Top-level folder** on the Edit dialog: moves a resource to another top-level folder you may put it in ([Moving a resource to another library](#moving-a-resource-to-another-library))

Administrators can open, edit, and delete any resource by id, including persona material they do not belong to — otherwise an admin could upload a persona resource and then be unable to manage or remove it. Listing follows the same rule: a library an administrator may write is a library they may list, and their unnarrowed listing spans every library in the deployment. Anything less made the material they had just uploaded unfindable. What `search` ranks stays membership-scoped whoever asks: an administrator's discovery is not widened to every persona's library, because a search hands a caller material they did not ask for by name. Dereferencing a file the caller did name is a different question, and `fetch` answers an `mcp:resource:` reference on the same rule the by-id routes use, so an administrator is not told a file does not exist while the same session can download and replace it. `resources/read` answers on that rule too (#3191): it reads an address for every caller `manage_resource get` and `fetch` answer, which is a member of the library, a person the file or its folder is shared with, and an administrator who may write there. An address the caller may not read gets the answer an address with nothing at it gets. `resources/list` still lists by membership, so a file a caller may open this way is not in their list for it. Every other caller's listing is unchanged: their own library, the personas they belong to, and the global one.

Opening a resource shows which prompts attach it as reference material. Deleting a resource that prompts depend on does not break them: they keep serving and report the material as missing, and the prompt viewer flags the broken link so its author can repair it.

**Used by** lists the assets whose content [references](../server/asset-references.md) the resource, and flags any of them carrying a public share link — a reference gives the file that asset's audience, so an asset anyone can open makes the file readable by anyone holding the link. Referencing assets you cannot open are counted but not named. Deleting a resource assets reference warns and names them first; the assets keep rendering, with that one file missing.

![Assets referencing a resource](../images/screenshots/light/admin-resource-used-by-assets-light.webp#only-light)![Assets referencing a resource](../images/screenshots/dark/admin-resource-used-by-assets-dark.webp#only-dark)

**Written by** lists what has written the file: every managed script, agent session and person that created or modified it, most recent writer first, each marked as having **created** the file or having only **modified** it. A script and a session open on their own page.

Until this existed a resource recorded only its uploader, and for a managed-script run that was the script's *name* — so renaming the script severed the link, and a script that replaced the content of a file somebody else uploaded left no trace at all. Both are now recorded: a script is identified by its id, so a rename changes only what the row displays, and a file with two writers lists two.

![What produced a resource](../images/screenshots/light/admin-resource-producers-light.webp#only-light)![What produced a resource](../images/screenshots/dark/admin-resource-producers-dark.webp#only-dark)

A file uploaded before this shipped shows no panel rather than a guessed writer. The one case the platform can derive without guessing is a resource a managed script uploaded, where exactly one script bears the name it was filed under.

Opening a file (double-click, Enter, or **Open** in the preview pane) shows the resource at `/resources/{id}` — `/admin/resources/{id}` in the administrator's section — so a resource can be linked to, bookmarked, reloaded and opened in a second tab, and Back returns to the folder and the search it was left on. The page takes the same shape a portal asset takes, because a resource is the same kind of object: the content at the full width of the page, and what the resource is beside it — its library, its folder path as a clickable trail back into the library, metadata, canonical URI, tags, read activity, revision trail, table registration, and the prompts that attach it. Download, Edit and Delete are in the page header, so a long document or a deep revision trail never pushes them off the screen. Editing and deleting are still dialogs; they are bounded forms.

![Resource detail](../images/screenshots/light/admin-resource-detail-light.webp#only-light)![Resource detail](../images/screenshots/dark/admin-resource-detail-dark.webp#only-dark)

## Sharing a file

A file is shared the way an asset is (#2258), in the same dialog (#2291). **Share** on a file's page shares it with a person by address or with a group, as **Can view** or **Can edit**, and lists who it is already shared with, each changeable in place. A file has no general link:

![Sharing a file](../images/screenshots/light/admin-resource-share-light.webp#only-light)![Sharing a file](../images/screenshots/dark/admin-resource-share-dark.webp#only-dark)

- A viewer opens the file at its own page and reads its content; an editor also renames it, edits its details and writes new versions, and may register a scratch table over it. Neither moves nor deletes it: that stays with whoever uploaded it and whoever may add to its folder.
- A person of an external persona opens a file shared with them as a viewer, whatever the share says.
- Sharing takes the same things sharing an asset does: someone who can change the file, and a persona that allows sharing. The recipient is told by the share email, unless you turn it off. A file has no public link.
- **Post to a channel** posts the file's page to one of the deployment's notification channels with an optional message. **Anyone who can sign in** shares the file with every signed-in person of an internal persona, as viewer, listed under **Posted to channels**; **Only people with access** posts the link and shares nothing.
- **Upload and share...**, under **Upload**, uploads one file to your own folder and opens the share dialog on it.
- A person who opens a file they cannot read is offered **Request access**, which asks the file's uploader, as for an asset.
- Deleting a file removes its shares.

`GET /api/v1/resources/{id}/shares`, `POST /api/v1/resources/{id}/shares` (`shared_with_email` or `shared_with_persona`, `permission`, `message`, `notify`), `PATCH /api/v1/resources/{id}/shares/{shareID}` (`permission`), `DELETE /api/v1/resources/{id}/shares/{shareID}`, `GET /api/v1/resources/shared-with-me` and `POST /api/v1/resources/{id}/channel-shares` (`channel`, `target`, `access_mode` `authenticated` or `existing`, `message`) are the routes behind it.

An external persona can be set to let its people upload: each upload lands in the uploader's own folder and is shared on arrival with the people and personas the persona names. See [Uploads by external people](../personas/overview.md#uploads-by-external-people).

## Letting people write a Global folder

Everyone signed in reads Global, and only administrators write it. An administrator can let a person or a persona write one Global folder and everything beneath it, at any depth, including folders made later (#2684): **Permissions** on the folder's menu lists who can write there, the grants on folders above it marked inherited, and adds or removes a person (by address) or a persona. When the folder, or one above it, is a site's [media](../server/sites.md#media-folders), the dialog names the sites, since a write there changes what they serve.

Inside a folder they can write, a grantee uploads files (one at a time or in bulk), makes folders, writes new versions, renames, changes descriptions and tags, moves files and folders as long as the source and the destination are both folders they can write, deletes, and shares files the way [Sharing a file](#sharing-a-file) does. The granted folder itself is renamed, moved and deleted by administrators only, since that changes what the grant covers. Their Resources page shows Upload, New folder, Rename, Move and Delete inside those folders and nowhere else in Global, and marks each one "You can edit".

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

A resource's library used to be chosen once, on the upload form, and never again. The only route from a personal library to a shared one was to upload the file a second time, which mints a second id, a second URI and a second blob, leaves the original in place, and gives the two copies separate version trails, while every asset and prompt that already referenced the first one keeps referencing it.

**Top-level folder** on the Edit dialog moves the file instead. It offers the libraries you may put it in and nothing else, and it is absent when there are none:

- Your own library, always.
- A persona whose folder you write: one you belong to whose Resources setting is Own and persona folders. Moving a file into a library and uploading one there are the same permission (#2899).
- A Global folder a write grant lets you write (#2684), and only those.
- Every persona, the global library, and a named person's library, for a platform administrator. These are offered wherever the dialog is opened from, on your own Resources page and in [Admin > Resources](admin-content.md#resources-admin) alike: the authority is the administrator's, not the page's, and the server grants every one of these targets whichever route the request arrives on.

![Moving a resource to another library](../images/screenshots/light/admin-resource-move-light.webp#only-light)![Moving a resource to another library](../images/screenshots/dark/admin-resource-move-dark.webp#only-dark)

The move rewrites the resource's row, not its content: the id, the stored file, the version trail, the table registration and the read history are all unchanged, and the blob is not copied. What does change is who can see the file and what it is called. The canonical `mcp://` URI names the library the file lives in, so it is rewritten to match — a file published to everyone whose URI still read `mcp://user/<sub>/...` would be a URI that lies.

Nothing that already points at the file breaks, and nothing that writes it stops. An asset that [references](../server/asset-references.md) it and a prompt that attaches it both record the resource's id, and the reference keeps the URI exactly as its author wrote it, so both keep rendering. A scheduled script that refreshes the file goes on refreshing it: the move rewrites where the file is filed and never who uploaded it, so whoever may replace its content before the move may after it, and so may their scripts ([Managed scripts](../scripts/security.md)). Text that hard-codes the old URI — a knowledge page, a script, a prompt's prose — resolves it by address rather than by id, and that keeps working too: every address a resource has answered to stays resolvable, and a live address always wins over a vacated one, so a file uploaded into the address you left is reached by its own URI and not by the alias.

A move into a library that already holds a file at that folder and name is refused, naming the file it collides with, and changes nothing. The move is recorded in the audit trail with who moved what, out of which library and folder and into which ([Resource moves](../server/audit.md#resource-moves)).

Changing the **folder** works the same way and is the other half of the same address. Editing it rewrites the URI's path exactly as a library move rewrites its prefix, records the address vacated, and refuses a collision by name; a library and a folder changed in the same save produce one URI carrying both, one alias for the one address left, and one audit event. Before this, editing the folder changed where the portal filed the file and left the URI alone, so a resource's own page printed two different paths for it — the breadcrumb from one column and the Details panel from the other.

Agents move files and folders too, with `manage_resource action=move`, under the authority of the person they work for.

### Moving a folder to another library

**Move to** on one folder moves the folder and everything in it, empty folders included, to another folder of its library or to another library, in one step or not at all (#3570). The dialog has the **Library**, which lists the ones you can write to with your projects under their own heading, the **Folder** in it, and the **Folder name** it takes there. Every file keeps its id, versions, tags, tables and references, and its old address keeps answering for people who may open the file where it now is. Someone who could open the folder before and cannot after is answered at the old address as for a file that does not exist.

Before you move it, the dialog says:

- how many files move, their size and how many folders;
- who can open the files now and who can after the move;
- the names already taken there. One is enough to refuse the whole move, and a folder of that name already in the other library is one: two libraries' folders are never merged;
- the sites that serve the folder, a folder in it or a folder holding it. A site keeps the library and path it was given, so its pages stop serving the files. The move waits for **Move it anyway**. A site you cannot open is counted and not named.

You need to be able to change every file in the folder and to write where it goes, and both are checked before anything changes. A folder that leaves Global loses its write grants; a file shared with someone on its own stays shared with them. An upload link issued for the old folder keeps filing into the old folder and never writes to a file that moved. One move covers up to 20,000 files. The audit trail has one `resource_folder_move` row naming both libraries, the folder and the number of files, beside the row each file has.

Renaming a folder a site serves, or dropping it on another folder, opens the same dialog, because it stops the site serving it in the same way. An agent does all of this with `manage_resource action=move` and `folder` ([manage_resource](../server/tools.md#manage_resource)).

## Revising a resource's content

Scrolling the sidebar reaches the rest of the lifecycle surfaces: the read-activity rollup, the version history described below, the prompts attaching the resource, and the assets referencing it.

![Resource lifecycle surfaces](../images/screenshots/light/admin-resource-lifecycle-light.webp#only-light)![Resource lifecycle surfaces](../images/screenshots/dark/admin-resource-lifecycle-dark.webp#only-dark)

**Editing the file in place.** A text resource — CSV, JSON, Markdown, YAML, SQL, anything the viewer can show as source — carries a **Preview / Source** switch above its content for whoever may change it. Source opens the same editor the asset viewer uses, and **Save** writes what you have typed as the next version of the file. Nothing else about the resource moves: the id, the canonical `mcp://` URI and the file name are what they were, so every citation and prompt attachment pointing at it keeps resolving. The version it writes says *edited in the portal*, which is how Version history tells an edit apart from a file somebody picked off disk. The switch is absent for a reader who may not change the file, for a family that is not text (an image, a PDF), and for a file past the inline preview limit, which is too large to load into an editor; those are replaced rather than edited.

The button beside Download is **Edit details** — the display name, description, library, folder and tags. It has always edited the record rather than the file, and was called *Edit* until #1775, where somebody looking at their own CSV pressed the only control by that name and could not touch the contents.

**Replace content** on the resource page uploads a new file for an existing resource. The resource keeps its id, its canonical `mcp://` URI, and its file name, so every `mcp:resource:<id>` citation and prompt attachment pointing at it keeps resolving — which delete-plus-re-upload does not, since that mints a new id and breaks them all. The uploaded file's own name is ignored for that reason; only the bytes, type, and size change. Agents connected at the time are told the resource list changed, so a client re-reads the new content rather than serving the old.

Every revision is recorded in **Version history** with its number, who uploaded it, when, and how large it was. Any version can be downloaded, and any prior version can be **restored** — which re-promotes that version's exact bytes as a new head revision rather than rewinding, so the trail stays append-only and the restored content is itself restorable. A restored revision is labeled with the version it came from. A revision the platform wrote on your behalf — a [table registration](../server/registered-tables.md) that had to correct the file before it could read it — carries a line beneath it saying what changed, so a revision nobody uploaded is not mistaken for one somebody did.

A version an automation needs approved before it reads it shows **Waiting for approval**, **Approved** or **Declined** beside it, with who decided, or a link to the request while it waits (#2439); an asset's version list shows the same. An approval covers that version alone. See [Reading only an approved version](../scripts/running.md#reading-only-an-approved-version).

History is bounded: a resource keeps its most recent 10 revisions by default ([`resources.managed.max_versions`](../server/configuration.md#managed-resources)), and a revision past the cap deletes the oldest version's stored file. The live content is never pruned, nor is a version an automation's run waits on or was approved to read, until that run ends.

An agent revises through the same path, without the portal step. `manage_resource action=replace_content` writes new bytes over an existing resource under your own permissions, and the result lands in this Version history like any other revision — same number, same author, same restore — with its `change_summary` shown beneath it. `manage_resource action=create` files a new resource the same way. A [managed script](../scripts/running.md) reaches both, which is what lets a scheduled run refresh the file a dashboard reads without anybody uploading it again. See [manage_resource](../server/tools.md#manage_resource).

An agent that lands the same file every run passes `if_exists: replace` on the create instead of choosing between the two actions. The first call creates the file and every call after it revises that same file, so the run needs no memory of the id it wrote last time — which matters because a script's state is the thing that gets cleared and rewritten, and a create at an address that is already taken is refused.

## Deleting a resource

**Delete** on the resource page removes the file, its stored bytes and its whole version trail. The **Used by** panel beside it is the reason to look first: it lists the assets whose content references the file and flags any carrying a public link, so what a delete would break is visible before it happens.

An agent deletes with `manage_resource action=delete`, naming either the file's reference or the address it is filed at, under the same authority a replacement takes: its uploader, or an administrator of its library. That door is the one that asks first. Two kinds of record point at a resource and neither is a foreign key — an asset's content references it, and a prompt attaches it — because deleting the file must leave the thing that depended on it reporting the material as missing rather than losing the evidence it ever had any. Nothing in the database therefore stops a delete, so the tool refuses one while either of them, or a table registered over the file, still points at it, and says how many of each. `force: true` deletes anyway, leaving each of those pointing at a file that is not there and dropping any table over it. See [manage_resource](../server/tools.md#manage_resource).

### A file an export keeps current

The export tools land here too, which is how a file gets refreshed without its bytes passing through anybody. `api_export`, `trino_export` and `graphql_export` each take a `resource` destination naming a folder and a filename, and `platform.export` in a managed script takes `destination="resources"` with the path as its `key`. The first call creates the file; every call after it records the next version of that same file, because the path is the identity.

```
api_export  connection=acme operation_id=listOrders name="ACME orders"
            resource={"path": "datasets/acme", "filename": "orders.csv"}
```

The response goes from the upstream into storage without being held anywhere whole, so the size a file can be here is the library's own ceiling rather than anything a model or a script could carry. What the write did appears in this Version history like every other revision, and a table registered over the file follows the new version and says so in the result. An upstream that answered with an error is refused rather than landed: the file keeps serving the version it had. See [Landing a response in a managed resource](../server/api-gateway.md#landing-a-response-in-a-managed-resource).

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

A CSV, JSON-lines or Parquet resource carries the same **Query as a table** panel the asset viewer does. A JSON-lines or Parquet file brings every value back exactly, including the line breaks a CSV cell cannot carry, and its columns carry their types, with unsigned 32- and 64-bit integers read through a converted copy that widens them; see [CSV, JSON lines or Parquet](../server/registered-tables.md#csv-json-lines-or-parquet). Registering asks for two things: the connection the table is created on, and what to call it. The name is optional and defaults to a slug of the file name; either way your persona is added as a prefix, because the schema it lands in is shared with everyone else who has that connection.

![Registering a resource as a table](../images/screenshots/light/admin-resource-table-register-light.webp#only-light)![Registering a resource as a table](../images/screenshots/dark/admin-resource-table-register-dark.webp#only-dark)

Registering a resource is the uploader's call, the same way registering an asset is the owner's — or an administrator's, including the administrator of the persona a persona-scoped resource belongs to. An agent you are working with can do it for you without the portal step, with `manage_table`, under the same rule.

Uploading a new revision moves the file, and the table keeps serving the revision it was registered against. The panel says so, and registering again moves the table to the current revision.

![A registration the file has moved on from](../images/screenshots/light/admin-resource-table-light.webp#only-light)![A registration the file has moved on from](../images/screenshots/dark/admin-resource-table-dark.webp#only-dark)

A spreadsheet export often has a line break inside a cell — a multi-line address in one column. A query engine splits records on newlines before it looks at the quotes, so each of those rows would come back torn into fragments with every later field in the wrong column. Registering such a file is refused, and the refusal says how many rows are affected and which columns they are in. A file whose lines end in a carriage return rather than a newline is refused for the same reason: the engine does not split on one, so the records that end in one are run together into a single row.

![A CSV that has to be corrected first](../images/screenshots/light/admin-resource-table-repair-offer-light.webp#only-light)![A CSV that has to be corrected first](../images/screenshots/dark/admin-resource-table-repair-offer-dark.webp#only-dark)

A registration that is refused opens a dialog rather than writing into the
sidebar. The reason is several sentences and names the rows and columns it
found, which in a 320px column was small red type below the fold; in a dialog it
has room to be read, and the action that resolves it is an ordinary button
beside Cancel. A refusal with no next step reads the same way, with only a
dismiss.

**Save a corrected copy and register that** does the correction for you: every record gets its own line, every cell goes back onto one line, and the text is converted to UTF-8 if it was not already. The result is a new version of the file itself, so the bytes you uploaded stay as the version before it and the correction can be undone from Version history like any other. The panel then says what changed, and so does the new version's row in Version history.

![What the correction changed](../images/screenshots/light/admin-resource-table-repaired-light.webp#only-light)![What the correction changed](../images/screenshots/dark/admin-resource-table-repaired-dark.webp#only-dark)

The same description is recorded on the version the correction wrote, so Version history still says why the file changed after this answer is gone. The version below it has none: those are the bytes you uploaded.

A table registered this way goes on correcting the file. If the next revision you upload has the same problem — the same weekly export from the same spreadsheet — the correction is made again, as a new version above the one you uploaded, and the table moves onto it. The revision you uploaded is still there and still restorable, and the reply to the upload says both what happened to the table and what the correction changed. The panel labels such a table *Corrects the file*. Registering the same name again without asking for the correction turns it off.

![The corrected version in Version history](../images/screenshots/light/admin-resource-corrected-version-light.webp#only-light)![The corrected version in Version history](../images/screenshots/dark/admin-resource-corrected-version-dark.webp#only-dark)

See [Registered Tables](../server/registered-tables.md).

## Seeing what is actually used

The detail view shows **Usage**: reads over the last 30 and 90 days, broken down by which door served the content — an agent's `resources/read`, a `search` fetch, or a portal download — plus when it was last read. The admin resources table adds a **Last read** column and a *Recently read* sort, so a curator can order the library by recency and find material nothing has touched; a resource never read since it was uploaded over 30 days ago is flagged.

These counts come from the read audit trail, so they are bounded by the deployment's audit retention window, and a deployment with `audit.enabled: false` records no reads and shows no usage (reads themselves are unaffected). Listing resources is not a read: only content actually served counts.

## Attaching resources to a prompt

A prompt is a procedure, and a procedure usually depends on material: the template it fills, the checklist it follows, the brand header it embeds. The prompt viewer has an **Attached materials** panel where the prompt's owner (or an admin, for shared prompts) attaches resources from a searchable picker, orders them, and detaches them. The order is authored, not incidental, because it is the order the agent receives them in.

Every agent that runs the prompt receives the attached material as authoritative: text files inline, larger or binary files as links it can read on demand.

An attachment must be at least as widely visible as the prompt. A private resource belongs only on your own personal prompts, and a persona resource only on prompts for that same persona. Attaching something narrower is refused with a message naming the resource, and so is requesting promotion of a prompt that still carries it, because a shared prompt whose materials most readers cannot open is worse than one with no materials at all.

