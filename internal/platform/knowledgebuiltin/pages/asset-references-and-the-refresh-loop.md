# Asset references and the refresh loop

An asset's content can NAME a file instead of carrying it. A report that needs
a logo does not embed the SVG; a dashboard that needs numbers does not carry
them in its markup. It writes the reference where the file belongs, declares
that reference on the save, and the platform serves the file to whoever opens
the asset.

Two things follow that a copy cannot do. The bytes are stored once instead of
once per saved version, and the file can be replaced without the asset being
re-saved — so a scheduled script refreshes the data and every document naming
it shows the new numbers.

```mermaid
flowchart LR
  subgraph write["Write the file"]
    R["manage_resource create<br/>or a script's platform.export"]
    F["managed resource<br/>or another asset"]
    R --> F
  end
  subgraph declare["Declare it on the asset"]
    S["save_asset / manage_asset<br/>references: [...]"]
    A["asset content holds<br/>the reference itself"]
    S --> A
  end
  subgraph serve["Every viewing surface"]
    V["portal, public share,<br/>admin console"]
    U["rewritten to<br/>/portal/refs/{asset}/{token}"]
    V --> U
  end
  F -- "mcp:// uri or mcp:asset:id" --> S
  A --> V
  U -- "serves current bytes" --> F
```

## Declaring one

`save_asset` and `manage_asset` (`update` and `patch`) take a `references`
list. Three forms go in it, and they are not interchangeable:

- **A managed resource by its `mcp://` URI**: `mcp://global/brand/logo.png`,
  `mcp://user/<id>/data/orders.csv`. This is the form `manage_resource create`
  reports and the form a resource's search hit carries in its `link.uri`. The
  `mcp:resource:<id>` reference that `fetch` takes is NOT accepted here, and a
  declaration that uses it is refused naming both forms.
- **Another saved asset by its `mcp:asset:<id>` reference**, exactly as a
  search hit or a fetch document carries it.

  A video or audio file named this way, `<video controls src="mcp://...">`,
  is served by byte range, so it plays and seeks at any size without being
  read whole.
- **An endpoint by `mcp:endpoint:<name>`**: fetch it from the asset's own
  script, `fetch(new URL("mcp:endpoint:log-search"))`, building sub-paths and
  query parameters with the URL API. Every viewing surface rewrites it to the
  endpoint's address with a signed marker that lets the asset's sandboxed frame
  call it, as the signed-in reader on an `authenticated` endpoint, and read the
  answer. The endpoint needs no `allowed_origins` for this: the frame's origin
  is `null`, which `allowed_origins` refuses, because every sandboxed frame on
  any site sends it. Only the endpoint's owner or an administrator may declare
  an authenticated endpoint.
- **A form by `mcp:form:<endpoint>`**: an endpoint whose script defines
  `form_spec` and `form_submit`. Frame it where it shows,
  `<iframe src="mcp:form:contact" style="width:100%;height:640px;border:0"></iframe>`;
  the platform renders the form in that frame, hands it the query string of
  the page the asset is opened at, and stores each accepted submission in the
  form's webhook source. Anyone may embed a public or bot_check form; an
  authenticated one only its owner or an administrator. One asset may embed
  several. Whoever may edit an asset that embeds an authenticated form, or
  calls an authenticated endpoint, decides what its script sends as each
  reader: give edit access to it as you would to that form's or endpoint's
  developer.

The list is the whole declaration. Omitting it leaves the asset's references
alone, sending a list replaces them, and sending an empty list removes them
all. A write that changes the content and the list together grants the newly
listed files before the new version exists, so the version's tile and its
first reader see them, and drops the ones no longer listed once the content is
stored; a write whose content cannot be stored leaves the references as they
were. At most 20 per asset unless the deployment sets its own cap; the
`references` field's `maxItems` in the save_asset and manage_asset schemas
states this deployment's number. A save above it is refused with the number
you declared.

Write the reference itself into the content, at the place the content loads
the file, and list the same string in `references`. Only a declared reference
is rewritten: an `mcp://` URI that appears in the content and was never
declared is served exactly as written and resolves to nothing. The write
reports those back: `save_asset` and `manage_asset` `update` and `patch` return
`undeclared_references`, every reference the content names that the asset does
not declare once the call is done (the `references` you passed, or the asset's
existing declaration when you passed none).

## A reference loads a file; a link opens an asset

The rewrite turns a reference into a URL serving the target's bytes. An `img`,
a stylesheet, a `fetch` or a CSS `url()` can use that. A reader cannot follow
it: the frame an HTML or JSX asset renders in blocks navigation, and a file's
raw bytes are not a page.

A link to another asset is written with `mcp:asset:<id>` as the link target:
an `<a href="mcp:asset:...">` (or `<area>`, or an SVG `xlink:href` on an
`<a>`) in HTML, JSX, SVG or markdown, and a markdown `[text](mcp:asset:...)`
link or `<mcp:asset:...>` autolink. A link is not a reference: do not list it
in `references`, it takes no reference slot, and nothing about the target is
checked when the asset is saved. The portal opens the target's page when the
reader clicks it, and that page decides what the reader sees: the asset if
they can open it, a request for access otherwise. A link grants no access, and
in a public share it leads to the target's portal address, which asks for
sign-in. The target lists the assets linking to it ("Linked from"), only the
ones its reader can open. A markdown image, `![alt](mcp:asset:...)`, loads the
file and is a reference.

A write that uses a managed resource or a form as a link target
(`<a href="mcp://...">`, `[text](mcp://...)`) is refused, naming each one, and
nothing is written: its reference serves a file's bytes, which a reader cannot
follow.

## Offering a file for download

A page can let its reader take its data away. An anchor with a `download`
attribute saves the file it names rather than following it, so it is not a
link and is accepted: declare the file in `references` and write
`<a href="mcp://global/sales/orders.csv" download>Download the data</a>` (or
`mcp:asset:<id>`). Every viewing surface rewrites it to a URL that serves the
file as an attachment, and the reader gets the file. A page can also build a
file in script, a CSV of the table it renders through a `Blob` and an
`<a download>` it clicks, and the download goes ahead when the reader starts
it. A plain `<a href>` to a managed resource, with no `download`, is still refused.

## What this looks like in the assets you actually write

The rewrite applies to any textual asset — `html`, `jsx`, `markdown`, `csv`,
`json`, `text` — and it rewrites a reference inside a `<script>` block exactly
as it rewrites one in an `img` `src`.

**An HTML report with the company logo.** The reference is the `src`. Do not
inline the SVG and do not emit a data URI.

```html
<img src="mcp://global/brand/logo.svg" alt="ACME" height="32">
```

```json
{"references": ["mcp://global/brand/logo.svg"]}
```

**A JSX dashboard that loads its data at render time.** The document holds the
presentation; the numbers live in a file something else refreshes. `fetch`
works from inside the sandboxed frame an HTML or JSX asset renders in.

Import what you use: the frame resolves bare specifiers (`react`,
`react-dom`, `recharts`, `lucide-react`) through an import map, and there is no
global `React` to reach through.

```jsx
import { useEffect, useState } from "react";

export default function Dashboard() {
  const [rows, setRows] = useState([]);
  useEffect(() => {
    fetch("mcp:asset:5affca99a698be1b31dd25d0f76cb398")
      .then((r) => r.json())
      .then(setRows);
  }, []);
  return <table>{/* render from rows */}</table>;
}
```

```json
{"references": ["mcp:asset:5affca99a698be1b31dd25d0f76cb398", "mcp://global/brand/logo.svg"]}
```

**A markdown report with a chart image.** Ordinary markdown image syntax:

```markdown
![Revenue by region](mcp://user/u_42/charts/revenue-2026-08.png)
```

## Which target: a resource or an asset

```mermaid
flowchart TD
  Q{"What is the file?"}
  Q -- "brand mark, photograph,<br/>design element, reference data" --> RES["managed resource<br/>reference by mcp:// uri"]
  Q -- "something the platform produced:<br/>a script export, a saved document" --> AST["asset<br/>reference by mcp:asset:id"]
  RES --> W{"Who refreshes it?"}
  AST --> W
  W -- "a person, or an agent<br/>writing a file" --> MR["manage_resource replace_content"]
  W -- "a scheduled script" --> EX["platform.export to a STABLE<br/>output name, or manage_asset update"]
```

A resource keeps its id, its `mcp://` URI and its filename across a
`replace_content`, so the reference survives the refresh. An asset reference
resolves to that asset's current content, which is what makes a script's
stable-named export a live data file. An asset that is part of a released
application is the exception: every viewing surface serves the version its
application's release pins until the next release. Both are read-only through the
reference: a referenced asset is served as its stored content, not as a page
with its own controls.

## The refresh loop

```mermaid
sequenceDiagram
  participant S as scheduled script
  participant P as platform
  participant V as viewer
  S->>P: manage_resource replace_content
  P-->>S: same id, same uri, same filename,<br/>new version recorded
  Note over P: the dashboard asset is<br/>not re-saved and not touched
  V->>P: open the dashboard
  P-->>V: content served with each declared reference<br/>rewritten to /portal/refs/{asset}/{token}
  V->>P: GET /portal/refs/{asset}/{token}
  P-->>V: the bytes written by THIS run
```

The document is written once. After that the only thing that moves is the
file, and nothing re-saves the document — which is the point: no output tokens
spent re-emitting content, no new version of the report per refresh, and a
layout edit a person makes in the portal is not overwritten by the next run.

## A referencing document is not an as-of snapshot

References belong to the ASSET, not to a version of it. A read of version 3 is
rewritten against the references the asset holds now, and each one resolves to
its target's current content. Open a six-month-old version of a referencing
dashboard and you get today's numbers in it.

Choose accordingly:

- **Live is what you want**: reference the data. One document, always current.
- **A frozen record is what you want**: put the data IN the version. A script
  does that with `platform.publish_data`, which splices the numbers into the
  document's `id="data"` region as an ordinary new version — see
  mcp:knowledge_page:platform-semi-dynamic-dashboards for the whole choice.

The two combine in the ordinary case: reference the logo, splice the numbers.

## Reading a referencing document back

`manage_asset get_content` returns the content as STORED, with the `mcp://`
URIs intact. That is deliberate, and it is the one thing to get right when you
edit:

- The `/portal/refs/...` URL you see when VIEWING an asset is a serving detail.
  It is minted per (asset, reference) pair and it is not content.
- Never write one back into an asset. A patch that replaces the `mcp://` URI
  with the rewritten URL destroys the reference: the declaration no longer
  matches anything in the markup, and the next reader gets a path that is not
  theirs to resolve.

A patch round trip through `get_content` leaves references intact. Re-declare
`references` only when the set of files the content names actually changes.

## Who can then load the file

```mermaid
flowchart LR
  A["author declares<br/>the reference"] --> C{"can the AUTHOR<br/>read the target?"}
  C -- no --> X["save refused,<br/>naming the uri written"]
  C -- yes --> G["reference recorded<br/>with its own token"]
  G --> S["from here on it carries<br/>the ASSET's audience"]
  S --> P1["anyone the asset is shared with"]
  S --> P2["anyone holding a public link,<br/>with no account at all"]
```

The author's own read is checked once, at declaration, against every URI in
the list before any of them is accepted. After that the reference carries the
referencing asset's audience rather than the target's own shares — the route
answers with no session, because a public link's reader has no identity to
resolve shares against. Declare accordingly: referencing a file into a
publicly shared report publishes that file to everyone holding the link.

Copying an asset re-runs that check as the copier. References they can read
for themselves carry over, each under a fresh token; ones they cannot are
dropped rather than refusing the copy, so the copy renders with that one file
missing.

## When a reference does not resolve

- **The target was deleted**: the route answers 404 and the document renders
  with that one file missing. The reference row survives, so the record that
  the report is now incomplete is not erased.
- **The URI was never declared**: served exactly as written, resolves to
  nothing. The grant is always the declaration, never a string that happens to
  appear in the body.
- **The target does not exist**: refused, naming the URI or reference you
  wrote. A resource and an asset answer the same way, in the terms you wrote
  them in, so a typo reads as a typo rather than as a fault below the platform.
  Every one that is wrong is named at once, with the closest file name in its
  folder. Keep a long document as a managed resource and save it with
  `content_ref`, and a retry does not send it again.
- **The file loads and nothing renders it**: the reference resolved and the
  stored media type is wrong. An SVG written with no declared type is stored
  `text/plain`, served under `nosniff`, and shows as a broken image on every
  surface. Declare the type when you write the file; see
  mcp:knowledge_page:platform-content-types-for-stored-files.
- **More than the cap** (`references.maxItems`, 20 by default): refused, with the number you declared.
- **No managed-resource layer, no asset store, or nowhere to record
  references**: refused with that reason. A deployment that cannot record a
  reference says so rather than reporting one the asset does not have.
