# Content Types and Viewers

Every asset and managed resource is stored under a media type, and that type
decides how the portal renders it. This page covers where the type comes from,
which viewer each family gets, and how raw content is served.

## Content-type detection

The platform does not take a declared content type on faith. An upstream API
that answers a JSON endpoint with `Content-Type: text/plain`, a browser that
sends `application/octet-stream` for an extension it does not recognize, and an
agent that saves a payload under a catch-all type would all otherwise produce an
asset the viewer can only show as raw text.

Detection runs on every write path that accepts outside content:

| Write path | Declared type comes from |
|---|---|
| `save_asset` | the tool's `content_type` argument |
| `manage_asset action=update` | the tool's `content_type`, or the asset's existing type |
| `manage_resource action=create` | the tool's `content_type`, which is required |
| `manage_resource action=replace_content` | the tool's `content_type`, or the resource's existing type |
| `api_export` | the upstream response's `Content-Type` header |
| Resource upload | the multipart part's `Content-Type` header |

`trino_export` sets an exact type from its own formatter and is not sniffed.

### Rules

- **A specific declaration wins.** Detection only runs when the declaration is
  absent, `application/octet-stream`, or `text/plain`.
- **Except where the filename and the content both contradict it.** A resource
  upload carries a filename, and a declaration that disagrees with both the
  extension and the bytes is wrong about what it labels: a `.csv` whose content
  parses as CSV is stored as `text/csv` even when the uploading machine declared
  `application/vnd.ms-excel`, which is what Windows sends for `.csv` when Excel
  is installed. Neither signal counts alone -- a `.csv` holding a PNG keeps its
  declaration, because the bytes do not back the name -- and an extension whose
  family renders as executing markup (`.html`, `.js`, `.svg`) never wins,
  because a filename is not a declaration. The other write paths carry no
  filename and are unaffected.
- **And where nothing else has an answer.** When the declaration is generic or
  absent and the bytes turn out to be unstructured text, the extension is taken
  on its own: a `notes.md` uploaded as `text/plain`, `application/octet-stream`
  or nothing at all is stored as `text/markdown`. Markdown has no content
  signature, so without this nothing could ever recover it, and the file opened
  in the plain-text viewer and got no thumbnail. It is the last signal there is,
  and it is trusted only where it cannot do harm: a mislabeled binary never
  reaches this rule, because the bytes were already recognized, and a name whose
  family a browser renders as a document (`.html`, `.js`, `.svg`, `.xml`) is
  still refused, for the same reason content may not talk itself into executing.
- **Binary families come from magic bytes.** Images, audio, video, PDF and
  archives are recognized from the first 512 bytes, and Parquet from the `PAR1`
  its file begins with. Where the whole payload is in hand, a Parquet file is
  held to its full signature, `PAR1` at the end as well as the start; a caller
  holding only the head of a stream -- the resource upload, which never
  assembles the file -- has the start alone and trusts it.
- **Structured text is layered on top.** JSON, NDJSON, XML, YAML, CSV and TSV
  all look like plain text to a byte sniffer, so each has its own heuristic over
  a bounded prefix (8 KB). They are tried before the Parquet magic, so a CSV
  whose first header is literally `PAR1` is the text it looks like.
- **Detection reads a prefix, never the whole payload.** A streaming export
  stays streaming: the prefix is replayed ahead of the untouched remainder.
- **Aliases are normalized.** `text/json` and `application/json` both store as
  `application/json`, `text/xml` and `application/xml` as `application/xml`, and
  so on, so one family means one type string everywhere downstream.
- **The stored object key follows the detected type**, so a bucket listing shows
  `.json` rather than `.bin`.

When detection replaces a declaration, the original is recorded in the asset's
provenance as `declared_content_type`, so a stored type that disagrees with its
source is explainable after the fact.

### Where a declaration is required

Detection is a repair for a declaration that is missing or wrong, not a
substitute for making one. Two families it cannot name are exactly the families
an agent writes: content that renders as executing markup (SVG, HTML, JSX,
JavaScript), which the active-type rule below forbids it from naming, and
unstructured text (Markdown, plain text, SQL, Python, CSS), which nothing in the
bytes distinguishes. Both land on `text/plain`, and raw content is served under
`nosniff`, so `text/plain` is final: an `<img>` naming an SVG stored that way is
a broken image on every surface, with nothing reporting a problem.

On the two write paths that carry a filename the extension covers the second of
those families -- a `notes.md` is stored as `text/markdown` however it was
declared -- but not the first, which is refused there for the same reason it is
refused everywhere else. A door with no filename has neither.

`save_asset` and `manage_resource action=create` therefore require
`content_type`. Creating the file is the one moment the type is known for
certain, because the writer chose the bytes. `manage_resource
action=replace_content` requires nothing: it keeps the type the resource
already carries unless the caller declares a new one, so refreshing an SVG or a
CSV cannot reclassify the file under every reference to it. A resource whose
stored type is generic (`application/octet-stream` or `text/plain`) is still
re-detected on a replacement, which is the way back for a file written before
the declaration was required.

The list of types an agent can choose between is shipped as a built-in
knowledge page, `mcp:knowledge_page:platform-content-types-for-stored-files`,
whose tables are generated from the same code that decides them. Nothing
rewrites a file already stored under the wrong type; replacing its content with
an explicit `content_type` corrects it while keeping the id, the `mcp://` URI
and the filename.

### Drawn sources

A Graphviz source and a Vega-Lite spec are checked before any door stores them
(`internal/sourcecheck`): `save_asset`, `manage_asset` update and patch, the
portal's inline create and content update (`422`), and a script's
`platform.export` with `format = "dot"` or `"vegalite"`. A DOT source must
parse, and the refusal names the line and column the parser stopped at. A spec
must be a JSON object describing a view (a mark, a layer or a composition), and
every `url` in it, a lookup's and an image channel's included, must be a
managed-resource URI (`mcp://...`) or an asset reference (`mcp:asset:...`); the
refusal names each URL that is neither. A static `href` is refused too, since
the viewer follows no link. A spec's data that is a declared reference is
served through the same rewrite as any other reference, so replacing the
resource redraws the chart without a new version of the spec.

A D2 diagram, an Excalidraw scene and a Lottie animation are checked at the
same doors. A D2 source (`text/vnd.d2`) must compile with D2's own compiler,
and the refusal names the line; it may not import another file, and any URL in
it (an icon, a link, an image in a markdown label) must be a managed resource
by its `mcp://` URI or an inline `data:image/` URI (#2302). An Excalidraw scene
(`application/vnd.excalidraw+json`) must be an object with `"type":
"excalidraw"` and an `elements` array; an image in its `files` must be a
`data:image/` URL, an element's `link` must be an `mcp://` or `mcp:asset:`
reference, and an element that frames a web page (`embeddable`, `iframe`) is
refused (#2306). A Lottie animation (`application/vnd.lottie+json`) must carry
`fr`, `ip`, `op` and `layers`; an expression (a string under an animated
property's `x`) is refused, since the portal's player has no expression
support, and so is an image asset or font that names a file outside the
animation (#2308).

`save_asset` and `manage_asset` take a JSON content type's content as the JSON
object or array itself as well as a string; it is stored as its JSON text,
indented, keys in the order sent. An object under a type that is not JSON is
refused.

### Accepted types

Detection settles what a payload *is*. What the platform will *store* is a
separate question, and the answer differs by what the door carries.

**Doors that carry content as a string** — `POST /api/v1/portal/assets` (inline
create), `save_asset`, and `manage_asset action=update` — accept one list:
`text/markdown`, `text/plain`, `text/html`, `text/jsx`, `text/csv`,
`text/tab-separated-values`, `image/svg+xml`, `application/json`,
`application/x-ndjson`, `application/xml`, `application/yaml`,
`text/javascript`, `text/css`, `text/x-python`, `application/sql`,
`text/vnd.graphviz`, `application/vnd.vegalite+json`, `text/vnd.d2`,
`application/vnd.excalidraw+json`, `application/vnd.lottie+json` and
`application/octet-stream`. Aliases normalize first, so declaring `text/json` or
`text/xml` works, and membership is exact: `text/*` is not a wildcard, because
it would admit every `text/x-*` type a caller cares to invent. A refused write
names the accepted types rather than failing silently, and the tool schema
leaves the list to that refusal: `save_asset`'s `content_type` names a few
common types and says the refusal lists the rest, so a type added to the
platform grows the refusal, not every `tools/list`.

The list is textual because these doors are. Content reaches them inside a JSON
document, so a binary family has no way through in the first place; the list
costs no capability. `application/xhtml+xml` is deliberately absent — a browser
renders XHTML natively and runs the script inside it.

A content update may keep whatever type its asset already carries, including one
no door would accept today: an asset written by `api_export` from an upstream
response, or one that predates the list. Changing the type is a new declaration
and goes through the same check as a create.

**The resource upload door carries bytes and keeps a denylist**, refusing the
executable MIME types and `application/xhtml+xml`, alongside a denylist of
executable file extensions. A resource is human-uploaded reference material —
report templates, brand files, CAD exports, sample documents — so the long tail
of formats has to get through, and an allowlist there would refuse the library's
purpose to buy little: every stored byte is already served under the sandbox CSP
and disposition rules below, whatever its type.

`api_export` is not gated either: it stores the upstream response's own type,
which is neither caller-declared nor carried as a string. `trino_export` sets its
type from its own formatter.

### The active-type rule

Detection may reclassify content **into passive families only**: JSON, images,
audio, video, PDF, CSV, XML, YAML, plain text. It can never promote content to
`text/html`, `text/jsx`, `image/svg+xml` or JavaScript. Those types render as
executing markup, and they render only when an author declared them
deliberately.

A payload that sniffs as HTML but was declared `text/plain` is stored and
rendered as plain text. A payload with no declaration at all that sniffs as HTML
becomes `text/plain`. This keeps a mislabeled upload from turning itself into
script-bearing content.

### Existing assets

Assets stored before detection existed still carry whatever generic type they
were saved with. The portal applies the same rules on the client when it opens
one, so an older `application/octet-stream` asset holding JSON still reaches the
JSON viewer. No data migration is involved, and the client-side rules honor the
same active-type restriction.

## Viewers

One shared renderer registry drives every surface: the portal asset viewer, the
public and guest viewers, collection items, and the resources detail view. A
content type renders identically wherever it is opened.

| Family | Types | Viewer | Editor |
|---|---|---|---|
| JSON | `application/json` | An **Outline** that opens and closes, with a search across names and values, a match count and the way to each match, the path of the chosen value with **Copy path** and **Copy value**, and **As written** for the text itself. Virtualized. | CodeMirror with JSON mode and a parse-error gutter |
| JSON Lines | `application/x-ndjson` | A **Table \| Records** choice. Table reads the file as the table an export is: the union of the records' keys as columns, in the order first seen, sortable and searchable, a nested value shown as one-line JSON and read in full in the row dialog. Records is one expandable row per record, each opening into the JSON viewer, for an event log whose records differ in shape. The file opens on Table when every line is an object of scalars or flat values and the records carry most of the columns, and on Records otherwise | CodeMirror |
| Tabular | `text/csv`, `text/tab-separated-values` | Sortable table, 200 rows at a time, with a search over every row; a row opens its record in a dialog. Title rows above the column names are named and left out of the headings, and **First row is the header** switches the headings off | CodeMirror |
| Images | `image/png`, `image/jpeg`, `image/gif`, `image/webp`, `image/avif`, ... | Smaller and larger, **Fit** and **Actual size**, dragging to move, checkerboard backing for transparency, dimensions and size | None |
| SVG | `image/svg+xml` | Sanitized inline render, with the same size controls as an image | Source editor |
| Graphviz graph | `text/vnd.graphviz` (`.dot`) | Laid out in the browser by Graphviz compiled to WebAssembly, with the engine the source's `layout=` names (dot by default). The drawing is cleaned before it is placed: links are unwrapped to their content, `<image>`, `<script>` and `<foreignObject>` are removed, and no `href` or `on*` attribute survives, so a node's `URL="javascript:..."` draws as a plain node. Graphviz's default black ink and white page take the reader's scheme; a color the source chose is kept. A share page has a **View DOT** toggle (#2303) | Source editor |
| Vega-Lite chart | `application/vnd.vegalite+json` (`.vl.json`) | Drawn by Vega with expressions interpreted (`vega-interpreter`, `ast: true`), so the share page's policy needs no `'unsafe-eval'`. Every load goes through one gate: a link is never followed, and data or an image loads only from a declared reference, by its `/portal/refs/` path on the page's own origin; a spec that names anything else draws with a notice naming what was refused. Selections work, the embed's action menu is off, and the chart follows the reader's light or dark scheme. A share page has a **View Spec** toggle (#2296) | Source editor (JSON) |
| D2 diagram | `text/vnd.d2` (`.d2`) | Rendered to SVG by the platform with D2's Go library and its dagre layout (`internal/d2render`), on request from the content route (`?render=svg`, `&theme=dark` for the dark drawing), bounded by source size, a 10-second timeout and two renders at once, and cached by source. D2's browser build loads its layout engine with `new Function` in a `blob:` worker, which the share page's policy forbids, so the server renders for every surface: the asset page, both kinds of share link, the tile and the PDF. The SVG is cleaned before it is placed: links are unwrapped, nothing that runs survives, a stylesheet or attribute naming an outside address loses it, and an `<image>` stays only when it names the reference route, pointed at the page's own origin. D2's logs are discarded, so a source never reaches the platform's. The drawing is the saved source's; an edit is drawn once saved. A share page has a **View D2** toggle (#2302) | Source editor |
| Excalidraw scene | `application/vnd.excalidraw+json` (`.excalidraw`) | Drawn in the portal by Excalidraw (`@excalidraw/excalidraw`, lazy-loaded). A reader with edit access edits the scene where it is drawn, and the page's **Save** writes a new version through `PUT /api/v1/portal/assets/{id}/content`, held to the same save check, so history and diff read it like any asset; embedding a web page is refused in the editor. A viewer-only reader and every share see it read-only. The tile is the scene exported to SVG, light and dark. Excalidraw fetches its handwriting fonts from its CDN. A share page has a **View Scene** toggle (#2306) | Edited in place; source editor (JSON) |
| Lottie animation | `application/vnd.lottie+json` (`.lottie.json`), and a dotLottie archive `application/zip+dotlottie` (`.lottie`, uploaded as a managed resource) | Played by `lottie-web`'s light build, which has no expression support, so no part of an animation is evaluated as script, with play, pause and a position slider that says how many seconds in it is. An image is kept only when it is inline (a `data:` URL, or a file inside the archive turned into one); a font path is dropped. A dotLottie archive is unpacked in the browser (`fflate`), refused past 64 MiB expanded. The tile is the last frame. A Lottie JSON upload is detected by its top-level `fr`, `ip`, `op`, `layers` and `v`, and a zip uploaded under a `.lottie` name as a dotLottie archive (#2308) | Source editor (JSON); a dotLottie archive is not editable |
| Audio | `audio/mpeg`, `audio/wav`, `audio/ogg`, `audio/mp4`, `audio/flac` | Native player with seek | None |
| Video | `video/mp4`, `video/webm`, `video/ogg` | Native player with seek | None |
| Parquet | `application/vnd.apache.parquet` | Read by byte range from the content URL, never whole (#1833) -- and the platform answers each of those ranges by reading that range from the store, not the object: **Rows**, in the table the CSV viewer draws, read as they are reached, with a search over the whole file or, for a large one, over the first rows it names; and **Columns**, with the file's row count, row groups, size, compression and writer, and each column's kind, its Parquet type, whether it can be empty and the Trino type a registration declares it as (or why a registration refuses it). The download is beside both | None |
| PDF | `application/pdf` | PDF.js viewer over the content URL — a page number to type or step, zoom, find and text selection — with a download fallback. A document with a password asks for it; the password stays in the browser and is not saved. NOT the browser's plugin: that honoured the document's `/OpenAction`, so a file exported with "print on open" raised the print dialog at its reader (#1783) | None |
| Markup | `text/html`, `text/jsx`, `text/markdown` | Sandboxed / sanitized renderers; an HTML asset is framed as `srcdoc`, filling the page under the control row, with Present (fullscreen) and Export PDF (a download of the document printed by the platform's renderer in its own colors, one page per slide for a deck at each slide's last build step, from `GET .../pdf` beside the content route, #1983) on that row, and for a deck Previous slide, Next slide and All slides (a grid of every slide, asked of the runtime by message) in a row over the frame, which is how a slide deck on the served reveal.js runtime is presented (#1767, #1769) | Source editor |
| Structured text | `application/xml`, `application/yaml` | CodeMirror, read-only, with folding and a wrap toggle | CodeMirror |
| Code and logs | `application/sql`, `text/x-python`, `text/javascript`, `text/plain` | CodeMirror, read-only, with line numbers and a wrap toggle | CodeMirror |
| Excel workbook | `application/vnd.openxmlformats-officedocument.spreadsheetml.sheet` | Its sheets, read from the content route's `?sheets=1` answer and never fetched whole (#2952): a tab per sheet in workbook order with its row count, a hidden sheet listed last and marked Hidden (a picker in place of the tabs on a phone); the sheet's rows in the table the CSV viewer draws, with search, sorting and the row dialog, numbered as the sheet numbers them; values as Excel displays them; the header row the server guesses past title rows, which can be switched off for column letters; each cell comment in a Comments column of its row. An empty sheet says it holds no values, and a workbook that cannot be read (protected with a password, damaged, past a size limit) shows the reason. The download is always beside it | None |
| Anything else | | Metadata card naming the type and size, with a download action | None |

A workbook's sheets are read by the server, never handed to the browser whole
(#2952): every content route (a resource, an asset version, a share, a site file)
answers `?sheets=1` after its own access check with the workbook's sheets (each
sheet's name, row and column counts) and one page of one sheet as JSON. `sheet`
names the sheet (the first visible one by default), `row` the row to start from,
and `rows` the page size (200 by default, at most 1,000). A sheet the workbook does
not have answers 404 with the sheets it has; a workbook the reader cannot open
(encrypted, damaged, past a size limit) answers 422 with the reason.

Media types are never edited: the platform stores audio, video and images, it
does not transcode them.

The source editor has a **Wrap** toggle, on from the start when the longest line
is wider than the editor, and **Tidy up** for HTML, CSS, JSON, JSX and
JavaScript, YAML, Markdown and scripts (JSON Lines has none: reindenting it
would no longer be one record per line). For a script it only fixes spaces and
tabs; for the rest it runs Prettier in the browser. Its core and plugins are
chunks fetched on the first click, so they add nothing to the portal bundle or
to the editor's own chunk. The result replaces the buffer as an unsaved edit,
and nothing is stored until Save. HTML is formatted under Prettier's CSS
whitespace rules, so `<pre>` and `<textarea>` bodies and touching inline runs
are kept as written. Prettier cannot see a page's own stylesheet, though, so
before the result is accepted, both versions are laid out in an offscreen frame
with scripts disabled and their rendered text compared. When the text differs,
as it does for an element styled `white-space: pre`, Tidy up refuses and leaves
the buffer as it was. Input that does not parse is refused the same way, with
the parser's message and position.

The formats a report is usually written in, as the asset viewer renders them.
Markdown, HTML and JSX are one family in the table above -- Markup -- and each
gets its own renderer within it. Markdown, with mermaid, GFM tables and
highlighted code:

![The Markdown viewer](../images/screenshots/light/user-asset-markdown-light.webp#only-light)![The Markdown viewer](../images/screenshots/dark/user-asset-markdown-dark.webp#only-dark)

HTML, sandboxed, and a JSX artifact, which runs under a policy of its own
(see [The JSX artifact's own policy](#the-jsx-artifacts-own-policy)). The HTML
frame is an `srcdoc` document rather than a blob: URL, so a root-relative path
in the artifact resolves against the page that framed it; that is what lets a
deck load the slide runtime the platform serves at `/portal/vendor/reveal/`
(see [Presenting a slide deck](../portal/assets.md#presenting-a-slide-deck)):

![The HTML viewer](../images/screenshots/light/user-asset-html-light.webp#only-light)![The HTML viewer](../images/screenshots/dark/user-asset-html-dark.webp#only-dark)

![The JSX artifact viewer](../images/screenshots/light/user-asset-jsx-light.webp#only-light)![The JSX artifact viewer](../images/screenshots/dark/user-asset-jsx-dark.webp#only-dark)

### Links in an asset

A link the reader clicks in an HTML, JSX or Markdown asset opens if its address is `http:`, `https:` or `mailto:`, in a new tab, and the viewer page stays where it is (#2501). The rule is the same on the asset page and on both kinds of share link, since both draw an asset with the same renderers.

The HTML and JSX frame keeps its sandbox, `allow-scripts allow-downloads`: no `allow-popups`, no `allow-top-navigation`, no `allow-same-origin`. The document the viewer frames carries a small handler, placed before the asset's own scripts, that resolves a clicked link (and an address passed to `window.open`) against the document's base URL and, for one of the three schemes, posts it to the viewer page instead of navigating the frame. The viewer page opens it with `window.open(url, "_blank", "noopener,noreferrer")`, so the opened site has no `window.opener` and is sent no referrer. The viewer acts on such a message only when:

- it comes from the frame that viewer rendered (`event.source`), never another frame or window;
- the address parses as an absolute URL whose `protocol` is exactly `http:`, `https:` or `mailto:`, so `javascript:`, `data:`, `blob:`, `file:` and any other scheme, a relative or protocol-relative address, and a scheme disguised with case, whitespace or control characters are ignored;
- the reader's click is still a current user activation (`navigator.userActivation.isActive`, where the browser has it). A click in the frame activates the page around it, and `window.open` consumes the activation, so one click opens at most one tab, and a script that opens pages with no click opens none.

An in-page `#anchor` link moves the frame's own fragment rather than being left to the browser: an `srcdoc` document resolves `#name` against the page that framed it, which would load the viewer page into the frame. A link with a `download` attribute downloads as before (see [Asset References](asset-references.md)). A click an asset's own handler already cancelled is left alone.

A Markdown asset renders in the viewer page itself, so an `http:` or `https:` link to another site carries `target="_blank"` and `rel="noopener noreferrer"`; a link within the portal, an in-page anchor and a `mailto:` link are left as written, and an `mcp:` reference keeps its in-portal chip. Nothing in the public share viewer's Content-Security-Policy governs a navigation the page opens, and the handler is inline script, which that policy and the JSX frame's own already allow.

SVG, sanitized and rendered inline rather than framed:

![The SVG viewer](../images/screenshots/light/user-asset-svg-light.webp#only-light)![The SVG viewer](../images/screenshots/dark/user-asset-svg-dark.webp#only-dark)

### Reading what does not fit a cell

**A table cell is truncated, and the row opens the record.** A tabular cell is
capped so the table can be scanned; clicking a row - or focusing it and pressing
Enter or Space - opens that record in a dialog, one field per line, values
wrapping at a readable measure, selectable and copyable, with previous and next
so reading several records is not close-and-re-aim. It is the row-click every
other list in the portal answers to.

**This is the pattern for any dense table, not just this one.** Truncate in the
table, open the record in a dialog, and never leave something a person needs to
read reachable only through a `title` tooltip: a tooltip cannot be selected or
copied, does not wrap usefully for a paragraph, does not exist on touch, and
disappears when the pointer moves. The table's job is to find a row; the
dialog's job is to read it.

**A field that is absent says so.** A CSV record may end before the header does,
which is not the same as a field being present and empty, and a table registered
over such a file serves null for those columns. The dialog distinguishes the two
rather than drawing both as a blank.

**The parser's own complaints are shown.** A file holding records that do not
have the header's fields carries a note over the table saying how many end
early and how many carry extra, and the extra values are in the row dialog. The viewer used to read the parsed rows and
discard the parse errors, so such a file looked complete here while a
registration over it named the same records.

And a CSV, in the sortable, searchable table the tabular family gets:

![The tabular viewer over a CSV asset](../images/screenshots/light/user-asset-csv-light.webp#only-light)![The tabular viewer over a CSV asset](../images/screenshots/dark/user-asset-csv-dark.webp#only-dark)

### Size limits

The inline preview limit is per family, not global:

- Media and PDF stream from the content endpoint and have **no** limit.
- JSON and tabular viewers virtualize, so they hold a much higher limit
  (32 MB), so a multi-megabyte JSON document opens in the tree rather than being
  refused.
- HTML is shown up to 32 MB. The browser draws it in a frame of its own, and
  the steps before that (links to assets and files, video cards, form
  addresses, the embed policy) read the document once each.
- JSX and SVG are shown up to 8 MB. The portal works on the whole of either
  before the browser draws it: a component is compiled, a drawing is cleaned
  and becomes part of the page. In Chromium that held the page for about one
  second at 8 MB and two at 16 MB.
- Every other family shown inline (Markdown, plain text, the code families,
  diagrams, charts, sketches and animations) keeps a 2 MB cutoff.

Above its limit a file is offered as a download, and the page states the
file's size and the limit.

The **source** of HTML, JSX and SVG is shown as text up to 2 MB, whatever the
limit of the drawing: **Show HTML**, **Code** in an earlier version, and the
comparison of two versions.

**Editing** in the portal stops at 2 MB for every family. Past that the button
for it is not available and says so ("This file is 3 MB. Files up to 2 MB can
be edited here."); the file is changed by uploading a new version.

The asset page, the quick preview, an earlier version, the resource page, a
shared link, a shared collection and the admin console's asset viewer all read
these limits from the one renderer registry
(`ui/src/components/renderers/registry.ts`), and a file past its family's limit
is offered as a download without its content being requested.

A content read that ends without a body, an error status or a dropped
connection, shows **This file could not be loaded** with **Try again** and
**Download**, and the status under the technical details, rather than the
loading indicator.

![A CSV asset registered as a queryable table](../images/screenshots/light/user-asset-table-light.webp#only-light)![A CSV asset registered as a queryable table](../images/screenshots/dark/user-asset-table-dark.webp#only-dark)

A tabular asset can also be registered as a table and queried, rather than
only read — see [Registered Tables](registered-tables.md).

## Serving raw content

Every raw-content endpoint (portal assets, asset versions, thumbnails, public
share content, managed resources) writes through one shared code path, so the
guarantees below hold on all of them. The API gateway's raw passthrough route
answers under the same contract: it does not store the bytes it serves, but it
does reproduce an upstream's bytes on the platform's own origin, so the type,
disposition, `nosniff` and CSP decisions are made in the same place rather than
forwarded from the upstream. Byte-range support and the cache default are the
two items scoped differently there: the passthrough serves no ranges of its own
(it relays the upstream's partial response, `Content-Range` included, when the
caller asks the upstream for one), and an upstream that states its own
`Cache-Control` keeps it.

- **`Content-Security-Policy: default-src 'none'; sandbox`**, on every response
  regardless of type. `default-src 'none'` denies the document every fetch it
  could make and, because `script-src` falls back to it, kills inline script,
  event handler attributes and `javascript:` URLs; `sandbox` with no `allow-`
  tokens puts the document in an opaque origin with scripting off. The header is
  unconditional on purpose: stored content has no legitimate need for
  same-origin script here, and a conditional header would make the guarantee
  depend on the type classification below staying complete.
- **`X-Content-Type-Options: nosniff`**, so a browser cannot decide for itself
  that a `text/plain` response is really HTML and run it.
- **A parsed, parameter-free `Content-Type`**, so a stored value cannot smuggle
  anything into the header.
- **Binary content is read by range, with or without a `Range` header** (#2395):
  the resource, asset, version, signed-URL, public share and reference routes
  read a block at a time from object storage, so a `<video>` seeking through a
  referenced clip and a download of a file near the upload ceiling never hold
  the object in memory. Before any header is written, one ranged read learns
  the object's size from the store (the first block for a whole-object `GET`,
  one byte for a ranged `GET` or a `HEAD`), so a missing object still answers
  through the route's own error path rather than a `200` cut short, and an
  object replaced in place by a writer that never touched its record is served
  whole at the size the store reports. A streamed response carries a strong
  `ETag` over the object's bucket, key, size and modification time, and a
  conditional `GET` answers `304`. Textual content, which the serving rewrite
  derives from the stored bytes, is still read whole and keeps its `ETag` over
  the served body.
- **`Content-Disposition: attachment` for scriptable document types** (HTML,
  XHTML, JSX, SVG, JavaScript, XML and any `+xml` dialect), which never render
  inline on the platform's own origin, and `inline` for the passive families a
  viewer embeds.
- **Byte-range support**, so audio and video elements seek by requesting the
  range they need instead of downloading the whole object first.
- **`Cache-Control: private` by default**, so an endpoint that authorized its
  caller does not hand the bytes to a shared cache by saying nothing: a response
  carrying no directive at all is heuristically storable, and a CDN or ingress
  cache in front of the platform would then answer later requests for the same
  URL from one authorized fetch. This one is a default rather than an override —
  a fully public share's thumbnail is genuinely anonymous and sets `public,
  max-age=3600` deliberately. Asset content that
  [asset references](asset-references.md#when-things-change) are rewritten into
  is served `private, no-cache` with an `ETag` over the served bytes and no
  `Last-Modified`, because a references change alters that body without
  touching the stored object or its time.

The scriptable set is wider than the set of types the sniffer refuses to
promote. XML is safe to name from content, and a viewer shows it as inert text,
but a browser navigating to `application/xml` builds a document and honors an
`<?xml-stylesheet?>` processing instruction, so it is served as a download.
`nosniff` is no help for XHTML or XML: it enforces the declared type, and the
declared type genuinely is a document type.

The PDF viewer deliberately carries no iframe `sandbox`: Chrome refuses to
instantiate its PDF plugin inside any sandboxed frame, with or without
`allow-scripts`, so a sandboxed PDF frame shows a broken-plugin icon rather than
the document. The response-level sandbox CSP above is a different mechanism and
does not have that effect — a PDF served under it still renders in Chrome's
viewer through `<object>`. Containment for PDFs comes from the serving
guarantees above plus the `object-src 'self'` directive in the public viewer's
CSP.

Binary content is served from these endpoints rather than embedded in the
viewer page. The public viewer embeds text content in the page as a JSON string,
which cannot carry arbitrary bytes; images, audio, video and PDFs are handed a
content URL instead.

The public viewer's Content-Security-Policy carries `media-src` and `object-src`
for the audio, video and PDF sources. Active types keep their existing sandboxed
iframe and DOMPurify treatment.

### PDF export

An HTML document exports to PDF from a `.../pdf` route beside the route that
serves its content (#1983):

| PDF route | Prints |
|---|---|
| `GET /api/v1/portal/assets/{id}/pdf` | the asset |
| `GET /api/v1/portal/assets/{id}/versions/{version}/pdf` | one version of it |
| `GET /api/v1/admin/assets/{id}/pdf` | the asset, as an administrator reads it |
| `GET /api/v1/admin/assets/{id}/versions/{version}/pdf` | one version, as an administrator reads it |
| `GET /api/v1/resources/{id}/pdf` | a managed resource |
| `GET /api/v1/resources/{id}/versions/{version}/pdf` | one version of it |
| `GET /portal/view/{token}/pdf` | a shared asset |
| `GET /portal/view/{token}/items/{assetId}/pdf` | an asset in a shared collection |

The route reads the document through its content route with the caller's own
request, so it answers exactly who may read the document, and returns that
route's refusal status with its `Retry-After`, `WWW-Authenticate` and
`Location` headers, under a plain-text body of its own. Then it prints the document
in the headless renderer that draws thumbnails, with the document's
backgrounds and at the page size the document's `@page` rule declares. A deck on
the served slide runtime is printed in the runtime's print view with every
build step of a slide on one page, so the PDF has one page per slide, each at
its last step, in the deck's own colors. A deck that sets `view` or
`pdfSeparateFragments` in its own `Reveal.initialize` options keeps its own
setting. A slide prints laid out as on screen (#2343): the print view moves
each slide into a page wrapper and zeroes its padding, so the print step
repeats each of the document's own `.slides > section` rules for the slide in
its wrapper (its height, a background drawn in `::before`) and sets each
slide's screen padding back on it. The document loads only its declared references and the served
runtime from the platform, and public URLs through the same egress guard
thumbnails use.

A document that is not HTML is answered `415`, and one larger than 32 MiB
`413`, without the platform holding it. The route answers `503`, with the
reason in its body, when no renderer answers, when the document does not finish
laying itself out within 90 seconds, and when the renderer could not print it.
A replica prints two documents at a time and queues the rest; the two share
routes admit six prints a minute per client, burst three, attributed through
`portal.rate_limit.trusted_proxies`, and answer `429` with `Retry-After` past
that. The viewer offers Export PDF for the version on screen and not while the
source has unsaved edits. Nothing is printed in the reader's browser.

### What the public share page loads

The page carries the item's name, who shared it (a name, never an address), when
the link ends, a download link, the asset's content as JSON and its stylesheet
inline, so it can be read before its script runs. An asset of a shared collection
opens at `/portal/view/{token}/items/{assetId}/view`, inside the share, with the
way back and to the one before and after. The page does not carry the renderer.
The viewer is referenced as a module:

```html
<script type="module" src="/portal/view/_assets/content-viewer-entry-<hash>.js"></script>
```

and each family's viewer is a chunk the browser fetches only if the asset it is
showing needs it. A markdown document loads the markdown renderer; it does not
load CodeMirror, the JSX transformer, the CSV parser or the diagram engine, and
a document with no ```mermaid fence does not load the diagram engine either.

The chunks are served from `/portal/view/_assets/{file}` by the portal handler,
outside both the share access gate and the viewer rate limiter. The gate has
nothing to gate on: no token is in the path, no share is looked up, and the same
bytes are served to every viewer, so gating it would leave every public share
page blank. The limiter is wrong for a different reason — it is sized for share
page loads (60/min, burst 10), and one cold view of a markdown document with a
diagram in it legitimately fetches around thirty chunks at once, which that
bucket would answer 429. Nothing here justifies the bucket either: a request
costs a map lookup and a read from memory, the names are content hashes with
nothing to enumerate, and this matches how the portal's own SPA bundle is
already served. Filenames are content-hashed and served
`Cache-Control: public, max-age=31536000, immutable`, so the second share
someone opens costs no JavaScript at all.

A chunk that does not arrive — a tab left open across a deploy asks a replica
for a hash it does not have — is caught by an error boundary rather than
blanking the page: `<Suspense>` does not catch a rejected `import()`, and
React's own answer to one is to unmount the document. The share page keeps its
metadata and download link and says the preview could not be loaded; the portal
keeps its chrome and offers a reload, which is the fix when the cause is a
deploy that moved the chunk names.

The portal's own page load needs a second guard, because the files that fail
there are the ones that would run the error boundary. During a rolling update
the portal's `index.html` can come from a replica on the new build and ask a
replica on the old build for its entry script and preloaded modules
(`/portal/assets/index-<hash>.js`, `client-<hash>.js`, ...), which that replica
answers 404; the entry never runs, so nothing in the app can recover. A small
script written inline into `index.html` by the build, above the tags it injects,
watches for a failed module script, module preload or stylesheet under
`/portal/assets/`: on the first one it reloads the page, which usually lands on
a replica with the matching build, and if a reload already happened in the last
30 seconds it shows "The portal is being updated. Reload in a moment." with a
Reload button instead of a blank page. It shares the 30-second window and its
session storage key with the lazy chunk reload, so the two cannot reload each
other in a loop, and it does nothing once the app has drawn, where the error
boundary takes over (#2495).

The stylesheet is inline rather than a second request because it is small: it is
compiled against the viewer's own bundle (`ui/src/content-viewer.css` declares
the emitted chunks as its only Tailwind source), not copied from the portal SPA.
That ordering is why `make content-viewer-embed` builds the JavaScript before
the stylesheet.

### The public viewer's policy

One policy governs two documents, which is what bounds how narrow it can be: the
viewer page, and the untrusted HTML and JSX assets it renders in `blob:` URL
iframes, which inherit the creating document's policy. The page is served with:

```
default-src 'none'; script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval' blob: https:; style-src 'self' 'unsafe-inline' https:;
img-src * data: blob:; media-src 'self' blob: data:; object-src 'self';
font-src * data:; connect-src 'self' https:;
```

plus `frame-src blob: data: 'self'`. The page of an asset, of a collection and of
an item in one carry the same policy.

`frame-src` and `media-src` also carry the deployment's embed hosts (#2069):
the https video players and media hosts an HTML asset or slide deck may frame
or play from. The list is `portal.embeds.hosts` in the configuration file
(unset, the Wistia player and the YouTube and Vimeo hosts; empty, embeds off),
replaced by an administrator's list under **Admin > Settings > Embedded content**
(`GET`/`PUT /api/v1/admin/settings/embed-hosts`, read again by each replica
within fifteen seconds). Each entry is held to a policy host source (https, a
host or a leading `*.` label, an optional port) and anything else is refused
naming the entry, so the list cannot end a directive or widen the policy. The
portal's asset frame enforces the same list: the document is framed with a
`<meta>` policy limiting `frame-src` and `media-src` to the page's own origin
and the list, reported to the browser on `GET /api/v1/portal/me` as
`embed_hosts`, so an embed that plays in the portal plays on a share link and
one off the list is blocked on both.

The frame's sandbox (`allow-scripts allow-downloads`, no `allow-same-origin`)
carries into every frame the asset opens. Checked in Chrome: the Wistia player
and a `<video>` from a CDN play there; the YouTube and Vimeo players do not run
in an opaque origin (a black frame, a placeholder without controls). A YouTube
or Vimeo player iframe is therefore drawn as a card, the video's poster where
the provider serves one at a fixed address, whose button asks the viewer page
to open the video on the provider's site in a new tab. The page acts only on a
message from that asset's own frame and rebuilds the address from the video id,
so an asset can open a YouTube or Vimeo video and nothing else, and the frame
gains no sandbox token. The tile draws the same card. Inline YouTube and Vimeo
play needs the asset framed from an origin of its own (#2396).

- `script-src 'unsafe-inline'` is required by both documents: the page chooses
  its theme before it is drawn, inline, and a stored HTML asset's own
  `<script>` blocks are the artifact. A per-response nonce would cover the page
  and blank every HTML asset, since the inherited policy would reject script the
  server never saw. What isolates an artifact is the frame —
  `sandbox="allow-scripts allow-downloads"` without `allow-same-origin`, so
  artifact script runs in an opaque origin; `allow-downloads` (#2127) lets a
  download the reader starts go ahead.
- `script-src 'self'` is what lets the page load the viewer bundle from
  `/portal/view/_assets/` and fetch the rest of its chunks. On an https
  deployment `https:` already covered it; `'self'` is what makes a plaintext
  deployment work too. It grants the server's own origin, which is where the
  page came from, and resolves to nothing inside an artifact frame, whose origin
  is opaque.
- `script-src https:` is required because assets legitimately load third-party
  script: the JSX renderer resolves react, react-dom, recharts and lucide-react
  from esm.sh through an import map, and stored HTML artifacts reference CDN
  libraries directly. Plain `http:` is not permitted — an https page blocks it
  as mixed content anyway, so allowing it only widened the policy for plaintext
  deployments.
- `script-src blob:` stays because `worker-src` falls back through `child-src`
  to it, so dropping it would refuse an artifact its own web worker. It widens
  nothing: a blob URL can only be minted by script that is already running,
  which `'unsafe-inline'` has already permitted.
- `script-src 'wasm-unsafe-eval'` lets an HTML asset draw with a library built
  on WebAssembly, such as Graphviz or the dotLottie player (#2373). It compiles
  a WebAssembly module and nothing written as text, so script that is already
  allowed to run gains no API it lacked, inside a frame whose origin is opaque.
  A JSX artifact's own policy does not grant it.
- `'unsafe-eval'` is not granted. Sucrase transforms JSX in the parent page and
  the frame runs the result as a module, so no viewer path evaluates source at
  runtime. An artifact that calls `eval` or `new Function` is refused.
- `style-src`, `img-src` and `font-src` stay permissive for artifacts that style
  themselves inline and pull images and webfonts from arbitrary hosts. All three
  are passive. `style-src` also names `'self'`, for the reason `script-src`
  does: the slide runtime served under `/portal/vendor/reveal/` is stylesheets
  as well as script, and on a plaintext deployment `https:` covers neither.
- `connect-src` is there for artifacts. No viewer path issues a request it
  governs — content URLs are handed to elements, which answer to `img-src`,
  `media-src` and `object-src` instead.

### The JSX artifact's own policy

A JSX artifact is not served as a document. The renderer transforms the source with Sucrase in the parent page and builds an HTML document around the result, which the frame loads from a `blob:` URL — so that document carries a `<meta http-equiv="Content-Security-Policy">` of its own, tighter than the page policy it also inherits. It grants `'unsafe-inline'` script, the esm.sh import map, and Google Fonts, and nothing else; `default-src` is `'none'` and `'unsafe-eval'` is not granted.

That document also carries `<meta name="viewport" content="width=device-width, initial-scale=1">`, which the artifact itself cannot add: a JSX asset is a component, and this is the only document written around it. Without it a phone browser lays the frame out at a notional desktop width and scales the result down, so a component that reflows correctly is still read at a fraction of its type size. An `html` asset is its own document and declares its own; the rules for that are on the built-in knowledge page `mcp:knowledge_page:platform-documents-that-fit-any-screen`.

Three directives carry one platform source beyond that: `img-src`, `font-src` and `connect-src` name the reference route on the origin the viewer is being read from, written with its path (`https://host/portal/refs/`) rather than as a bare origin. That is what lets a JSX dashboard show a referenced logo, declare a referenced font in an `@font-face` rule (#2062), and load a referenced CSV or JSON at render time (see [asset references](asset-references.md)); the path keeps the grant to that route, so the frame still cannot reach the portal API, the admin API, or anything else on the host. The origin comes from the viewer's own location and never from the artifact's content: an origin read out of the content would let an artifact name any host it liked and be granted it.

A deployment whose `portal.public_base_url` names a different host than the one the reader is browsing is the case this does not cover — the rewritten URL is then cross-origin to the page and outside the source. That configuration already splits a share page from its own links, so the reference route follows the page rather than guessing a second host.

The policy is enforced by the browser and by nothing else, so a change to it is
verified by rendering each family under it rather than by reading the header.
`make frontend-e2e-public-viewer` drives HTML, JSX, markdown, SVG and a
collection item against a live stack and fails on any blocked resource, and
opens a portal asset page served by the binary. `make verify-release` runs it
against the stack its acceptance step uses (#2206). It is
not part of `make verify`: it needs the content-viewer bundle built
(`make frontend-build`, which the binary embeds at compile time), a running
server (`make dev`) and network egress to esm.sh, which the JSX family resolves
its imports from. The families served from a content URL — image, audio, video,
PDF, the ones `media-src` and `object-src` exist for — have no public share in
the dev seed and are covered by the Go tests instead.
