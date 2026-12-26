# Content types for stored files

Every file the platform stores carries a media type. That type is what a
browser is told the bytes are when the file is served, and it is what decides
which viewer opens it. A file stored under the wrong type does not fail
anywhere: it is saved, it is listed, and it silently does not render.

You declare the type when you write the file. `manage_resource action=create`
requires `content_type`, and so does `save_asset`. Creating the file is the one
moment the type is known for certain, because you chose the bytes.

## Why the platform does not work it out for you

It does try. When a declaration is missing or generic, detection reads the
first bytes and names the family. That works for JSON, NDJSON, CSV, TSV, XML
and YAML, and for every binary family with magic bytes at the front: images,
audio, video, PDF, archives, and Parquet, whose file begins (and ends) with
`PAR1`.

Two groups cannot be named that way.

- **Content that renders as executing markup**: SVG, HTML, JSX, JavaScript.
  Detection never promotes content into one of these families from its bytes,
  deliberately, so that a mislabeled upload cannot turn itself into
  script-bearing content. They are stored only where an author declared them.
- **Unstructured text**: Markdown, plain text, SQL, Python, CSS, a Graphviz
  DOT source and a D2 source. Nothing in the bytes tells them apart, though an
  upload named `.dot` or `.d2` is named by its extension.
- **A Vega-Lite spec and an Excalidraw scene** are JSON, and detection names
  them JSON: stored that way they open as a JSON tree, not a chart or a
  drawing. Declare `application/vnd.vegalite+json` or
  `application/vnd.excalidraw+json`. A Lottie animation uploaded as JSON is
  recognized by its top-level keys, and a zip uploaded under a `.lottie` name
  as a dotLottie archive.

Both groups land on `text/plain` when nothing is declared. Raw content is
served with `X-Content-Type-Options: nosniff`, so `text/plain` is final: a
browser will not render it as an image or as a document. An `<img>` pointing at
an SVG stored that way is a broken image on every surface it appears on, and
nothing reports a problem.

```mermaid
flowchart TD
  W["Content reaches a write path"] --> D{"A specific type<br/>declared?"}
  D -- "yes" --> K["Stored under the declared type"]
  D -- "no, or text/plain<br/>or application/octet-stream" --> S{"Do the bytes name<br/>a family?"}
  S -- "JSON, NDJSON, CSV, TSV, XML, YAML,<br/>image, audio, video, PDF, archive, Parquet" --> N["Stored under the sniffed type"]
  S -- "SVG, HTML, JSX, JavaScript:<br/>never named from bytes" --> P["Stored text/plain"]
  S -- "Markdown, plain text, SQL,<br/>Python, CSS, DOT: nothing to name" --> P
  P --> B["Served text/plain under nosniff,<br/>so it does not render"]
```

`manage_resource action=create` takes the left branch by requiring the
declaration, and so does `manage_resource action=upload_link`: the type is
declared when the link is issued and the file sent to it is stored under that
declaration, read against its first bytes as any declaration is; the `PUT`'s own
`Content-Type` header does not change it. A link for files of several types is
issued with `content_types` in place of `content_type`, such as
`["image/png", "application/json"]`: each `PUT` then states its own type in its
`Content-Type` header, which must be on the link's list and match the file's
name and bytes, and a type off the list is refused with 415 naming the list. A
file handed out through `manage_resource action=download_link` is always
served as a download, whatever its type, so an HTML or SVG file reached by that
link never renders. The upload form takes it too, because a browser declares the type
of the file a person picked. `manage_resource action=extract` with
`from_bucket` declares each object as the bucket stored it: an object put
there under its real type keeps it, and one put there as
`application/octet-stream` or `text/plain` goes down the right branch, so an
SVG or an HTML page uploaded to the bucket without its type is stored
`text/plain`. Put such files in the bucket under their types first.

## What to declare

Declare what the bytes ARE, not what you want done with them. The extension
column below is the extension the stored object carries for that type, which is
usually the fastest way to find the row you want.

### Content that travels as text

These are the types the platform names for content that arrives as a string.
`save_asset`, `manage_asset action=update` and the portal's inline-create
endpoint accept exactly this list and refuse everything else, because their
content travels inside a JSON document and a binary family has no way through
in the first place. Aliases normalize, so declaring `text/xml` stores
`application/xml`; membership is exact, so an invented `text/x-*` type is
refused rather than admitted by a wildcard.

Five of them are drawn rather than shown as text, and are checked before they
are stored:

- a Graphviz source (`text/vnd.graphviz`) must parse, and a refusal names the
  line and column;
- a Vega-Lite spec (`application/vnd.vegalite+json`) must describe a view, and
  loads data only from inline values or a declared reference (`mcp://...` or
  `mcp:asset:...`), never from another URL;
- a D2 diagram (`text/vnd.d2`) must compile, may not import another file, and
  names an icon or image only as a managed resource by its `mcp://` URI or an
  inline `data:image/` URI; the platform renders it, laid out automatically;
- an Excalidraw scene (`application/vnd.excalidraw+json`) carries its images in
  its `files` as `data:image/` URLs, links only to a reference, and frames no
  web page; a person with edit access keeps working on it in the portal;
- a Lottie animation (`application/vnd.lottie+json`) carries no expressions and
  embeds its images; bake expressions into keyframes before saving.

A JSON one (a spec, a scene, an animation) may be sent to `save_asset` as the
JSON object itself rather than a string.

`manage_resource` takes these declarations in `content` too, and is not limited
to them: the resource library keeps a denylist rather than a list of accepted
types, which the section below covers.

{{TEXT_CONTENT_TYPES}}

### Content that travels as bytes

A binary file reaches a tool as base64 in `manage_resource`'s `content_base64`,
or as an upload through the portal's resource library. These are the families
the platform names and stores an object key for. Images, audio, video, PDF,
Parquet and Excel workbooks (`.xlsx`, and `.xlsm`, whose macros never run) have a
viewer; the rest are offered as a download. A workbook is also read by its sheets:
`fetch` with `sheet` (and `row` to start further down) reads one sheet, and the
search index holds its cells.

{{BINARY_CONTENT_TYPES}}

A managed resource may hold a type on neither list. The library exists to hold
reference material of every shape -- report templates, brand files, CAD
exports -- so it keeps a denylist rather than a list of accepted types: what it
refuses is `application/xhtml+xml`, which a browser renders natively along with
the script inside it, and the executable MIME types and file extensions. Every
other declaration is stored, which is also why declaring the right one matters
here: nothing downstream will catch a type that was merely plausible.

## Replacing a file

`manage_resource action=replace_content` keeps the type the resource already
carries when you omit `content_type`. A refreshed CSV stays `text/csv` and a
refreshed SVG stays `image/svg+xml`, so every asset referencing the file keeps
rendering it the same way.

Send `content_type` on a replacement only to change what family the file is.
That is a real change: it moves the file to a different viewer everywhere it is
referenced, and it changes what a browser is told when the bytes are served.

To correct a type without sending the bytes again, `manage_resource
action=update` with `content_type` changes it in place, with no new version. It
is checked against the stored bytes and the file's name as a declaration is: an
SVG filed as `text/plain` can become `image/svg+xml`, and the same on a PNG is
refused. Only the file's owner or an administrator can change its type.

`manage_resource action=delete` moves a file to Trash with its versions, for 30
days unless the deployment sets another time (`purge_at` says until when). A
person restores it in the portal; you cannot. `permanent=true` removes it and
every version at once, also when it is in Trash already: use it only for content
that must not stay stored. A managed script's delete is permanent unless it
passes `permanent = False`.

## Where a wrong type shows up

- A public share and the private viewer both serve the raw bytes under the
  stored type, so an SVG stored `text/plain` is not rendered as an image.
- A thumbnail is captured by rendering the asset a second time in the browser,
  so a document whose referenced file does not render is captured with it
  missing.
- `manage_table` decides whether a file is a CSV, JSON lines or Parquet from
  its stored type, falling back to the `.csv`, `.jsonl` or `.parquet` in the
  object key when that type is generic. A file stored under a specific type
  that is none of these is refused registration.

Nothing rewrites a file that was already stored under the wrong type. Write the
content again with the right declaration: `replace_content` with an explicit
`content_type` keeps the id, the `mcp://` uri and the filename, so every
reference to the file survives the correction.
