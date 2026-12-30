---
description: "Knowledge and memory in the portal: search, pages, the catalog, the graph, insights and their review, changesets, and memory."
---

# Knowledge and Memory

Everything the platform learns is a **memory**. A memory that others would benefit from becomes an **insight**, a proposal that waits for a review. Whoever holds the `apply_knowledge` tool reviews insights, and an approved one is written into **knowledge**: business and domain facts into pages, technical facts into the data catalog.

**Knowledge** has one row of tabs, each with an address of its own:

| Tab | Address | Shown to |
|-----|---------|----------|
| Search all | `/portal/knowledge` | whoever may search |
| Pages | `/portal/knowledge/pages` | whoever may read pages |
| Catalog | `/portal/knowledge/catalog` | whoever's persona grants `fetch` |
| Insights | `/portal/knowledge/insights` | whoever's persona keeps memories |
| Memory | `/portal/knowledge/memory` | whoever's persona keeps memories |
| Changesets | `/portal/knowledge/changes` | holders of `apply_knowledge` |

Addresses of earlier releases (`/portal/knowledge#review`, `/portal/knowledge/catalog#tags`, `/portal/my-knowledge`) open the same thing at its new address.

Knowledge pages are facts to be searched and combined into new answers. A file you wrote and want reproduced verbatim belongs in [Resources](resources.md), where its bytes and formatting survive.

## Search all

One search covers every source you can open: the catalog with its glossary, tags and domains, knowledge pages, your memories, insights, assets, resources, prompts, scripts, API endpoints and connections. It is the federation behind the `search` tool, served at `GET /api/v1/portal/search`. It ranks by meaning when an embedding provider is configured; otherwise it compares words, and the page says so. When the embedding server did not answer, the page says that results close in meaning are missing and offers **Try again** (#3716). What is far from the words in meaning is not a result, so a made-up word finds nothing (#3717).

Results stand under their kind, and one kind can be shown alone. The page says how much is hidden from you and which sources did not answer, so that an empty result is not mistaken for "nobody wrote about it". The filter for [attributes](attributes.md#in-search) finds work by what it holds, with words or without any.

![Search in Knowledge](../images/screenshots/light/user-knowledge-knowledge-light.webp#only-light)![Search in Knowledge](../images/screenshots/dark/user-knowledge-knowledge-dark.webp#only-dark)

## Pages

The list shows every page you can read, with where it comes from, its tags, its open feedback and who changed it last. It is searched, filtered and sorted, and a page opens at `/portal/knowledge/pages/<id>`; the page's slug works there as well. **Knowledge** on [Home](home.md) shows the pages that changed last (#3669). It leaves out built-in pages and those of vendors unless you include them, because an update changes many of them at once.

A page says where its text comes from, who changed it and when, and who confirmed since that it is still right. A page that nobody changed or confirmed for a long time says so, and whoever may write can confirm it with one button. Beside the text stand its tags, its projects, its attributes, what it refers to, the pages that mention it and the insights it was written from.

With `apply_knowledge` you write and change pages. A new page warns while you type its title when there is one of nearly the same name. When a page says nearly the same, creating it is refused first: the other pages are named with who changed them, your text can be added to one that you may change, or yours is created all the same. Saving a page that somebody else saved meanwhile is refused, with both texts kept. Text that was typed and not saved is offered again. **Versions** shows what each version changed and goes back to an older one. Deleting asks first, and a deleted page stays in **Trash** until it is restored.

### Built-in pages

The platform ships a set of its own knowledge pages — the rationale behind the advanced features that is not readable from tool schemas: writing managed scripts (the Starlark dialect's deliberate absences, DECIMAL columns arriving as strings, the save being the version that runs), script outputs and export identity (a stable name is a refresh, a dated name is an archive), the semi-dynamic dashboard pattern (`platform.publish_data` and the data region), asset references and the refresh loop (naming a file from an asset's content instead of carrying it, and refreshing that file without re-saving the document), provenance, call references, and the capture loop, the media type every stored file carries, and writing a document that fits the reader's screen (the viewport declaration an HTML asset owes, rows that wrap, and the one place a wide table may scroll). Each page states its mechanism as a mermaid diagram as well as in prose, rendered in the portal and read as a labeled graph by an agent that fetches the page. They are embedded in the binary and reconciled into the knowledge-page store at startup, so a release that changes them updates every deployment on its next start. Once reconciled they are ordinary pages: `search` ranks them, `fetch` dereferences them (by the page's slug as well as by its id, which is how the platform's own instruction baseline and `manage_script help` can name a page whose row id differs on every deployment), the portal renders them, and feedback threads work on them.

The pages cite one another, and **What the platform documents about itself** (`platform-index`) lists every one with a one-line summary, generated from the shipped set so it cannot leave one out. Each page ends with the pages a reader goes to next. A citation by slug is stored as a reference to that page's id on the deployment, so the portal links it and shows it as an edge in the graph and in the cited page's backlinks, in both directions; the references are derived on every start, after every page is written, so a deployment upgraded from a release that dropped them gains them with no page changed. The same holds for a deployment's own page citing a built-in one by slug.

Each says that it comes with the platform and is read-only where people edit: the portal offers no Edit, and the update paths refuse a change that the next start would overwrite anyway. A deployment that wants its own version of a topic hides the built-in page (**Hide**, the same action Remove is on an ordinary page) and writes its own — the startup reconcile respects the hide instead of resurrecting the page, and a deployment page holding the topic's slug is left alone. Hiding is not a one-way door: the pages list offers whoever holds `apply_knowledge` to bring them back (also `POST /api/v1/portal/knowledge-pages/restore-builtin`) brings hidden built-in pages back, refreshed to the running release; a hidden page whose topic a deployment page has since taken stays hidden, since that page owns the slug. An edited page reaches a deployment on its next start with nothing to restore, and an unchanged release writes no page, so a page's version history records exactly the releases that changed it, and a page a release stops shipping is retired everywhere — which, unlike a hide, does not survive the page being shipped again later.

### Graph

The **Graph** tab (`/portal/knowledge/graph`) shows how pages, tables, glossary terms, assets, automations and the other items of the platform are linked. It opens on the whole network: every knowledge page, and everything that pages, automations, assets and collections link to. Items with more links are larger, and items that link to each other are close together.

- **Network** draws the items in topics. A topic is a group of items that mostly link to each other. It is worked out from the links and named after its most linked knowledge item, or after its most linked item where that one has more than twice as many links. The same links always give the same picture.
- **By type** has one column for each type and one row for each topic.
- **Table** lists the same items with their type, topic and number of links, in the order of any column.

Select an item to see its links, with arrows from the item that mentions, reads or creates another one. The panel beside the drawing lists them by kind: Mentions and Mentioned in, Reads and Read by, Creates and Created by, Built from and Used to build, Uses and Used by, Contains and In collection. **Show only links of this item** leaves the rest out and goes up to three steps from the item. **Find a connection** shows the shortest connection between two items and says each step in words. **Needs attention** lists pages without links, and deleted items that others still link to.

Select a type above the drawing to hide it. The view, the selected item and the hidden types are in the address, so a link opens the same picture. Drag to move the drawing and scroll to zoom, or use the arrow keys, plus and minus.

The graph shows only items you can open. Where an item is linked with others that you cannot open, the panel says how many. It shows up to 1,500 items; where there are more, the ones with the most links are shown and the panel says so. A link to an item that is not among them loads the network around that item.

![The links of one page](../images/screenshots/light/user-knowledge-graph-light.webp#only-light)![The links of one page](../images/screenshots/dark/user-knowledge-graph-dark.webp#only-dark)

![The whole network](../images/screenshots/light/user-knowledge-graph-corpus-light.webp#only-light)![The whole network](../images/screenshots/dark/user-knowledge-graph-corpus-dark.webp#only-dark)

### What a page links to

**It refers to** lists the assets, collections, pages, prompts, tables, terms, tags and domains a page is about, found in its text or added by hand. Whoever may write adds and removes them; the catalog's kinds are offered only to a reader of the catalog. Everything is found by its name.

A page can also cite a **managed script** (`mcp:script:<id>`). A script's definition is readable by everyone signed in (#2027), so every reader sees the citation. Scripts are cited through `apply_knowledge` (`page.references`, or the reference written in the body).

The link runs both ways: a table, a term, a tag or a domain lists the pages that refer to it. References you cannot open are left out in both directions.

## Catalog

The **Catalog** tab is the platform's own [data catalog](../server/catalog.md). Reading takes `fetch` on your persona and changing takes `apply_knowledge`; an administrator reaches everything. Its lists are **Tables** (`/portal/knowledge/catalog`), **Glossary** (`/glossary`), **Tags** (`/tags`), **Domains** (`/domains`) and **Data products** (`/data-products`). One table or definition is addressed by its reference, `/portal/knowledge/catalog?ref=...`, which is what a reference to the catalog opens from anywhere in the portal.

![Catalog](../images/screenshots/light/user-knowledge-catalog-light.webp#only-light)![Catalog](../images/screenshots/dark/user-knowledge-catalog-dark.webp#only-dark)

### Tables

The list covers the tables and operations of every connection your persona reaches. It says of each what it holds, where it is, how many of its columns are described, and which have no description. A search looks in the names and descriptions of the columns too, and names the columns it found.

A table's page shows its description, tags, terms, owners, domain and further facts; its columns; its notes; what it is made from and what is made from it; the schema of an operation; the pages that refer to it; and its history. A column is described in its row, one after the other, or opened in full with its tags and terms. Every change can be undone at once, and the history puts an older value back. When somebody else changed the same text meanwhile, both are shown and you choose.

The catalog scan finds tables; people describe them here. There is no creating or deleting of a table.

### Glossary, tags, domains and data products

Each list shows the names from A to Z with their meanings. A definition's page says what it means, which tables and columns use it (those on connections you do not reach are counted, not named), which pages refer to it, and its history. With `apply_knowledge` you create, describe and rename definitions, put them on tables and columns, take them off, and put one tag into another where a name was misspelt. A tag cannot be renamed to a name that tables already carry: put the two together instead. Terms can stand in groups.

A definition that is still used says so in the question before it is deleted: it is taken off every table and column that has it, and what stood in a group moves up; the question names what would then be there twice. Deleting can be undone. Where it is on tables you do not reach, an administrator has to delete it.

### Catalog endpoints

These pages use the portal catalog API at `/api/v1/portal/catalog`, listed on [Platform Catalog](../server/catalog.md#portal-catalog-api). The permissions above are enforced by the server whatever the portal shows, and every write is recorded in the audit log as an `apply_knowledge` call from the portal.

## Insights

**Mine** is what you and your assistant found: what waits for a review, what was approved, and what was declined with the reason. An insight that was declined can be corrected and sent again; one that waits can be taken back. Until it is written into knowledge, only you and the reviewers can read it.

![Insights](../images/screenshots/light/user-knowledge-insights-light.webp#only-light)![Insights](../images/screenshots/dark/user-knowledge-insights-dark.webp#only-dark)

With `apply_knowledge`, **To review** shows what waits, **Everyone's** shows all insights, and the number waiting stands on the tab and on Knowledge in the bar. See [Knowledge Review](admin-knowledge.md).

## Changesets

What approved insights changed in pages, tables and terms, with the values before and after. An apply that wrote several places is one entry. **Undo this change** takes a reason and restores all of its places or none. The list is shown to holders of `apply_knowledge`.

## Memory

Information your assistant remembers about you and your work. Each memory says who can read it: you, you and your assistant, the reviewers while it waits as an insight, or everyone once it is written into knowledge. Administrators can always read it.

A memory says what kind it is, when and in which session it was recorded, and why it may be out of date. You can say that it is still right, correct it, or let the assistant forget it, one or several at a time. A forgotten memory can be remembered again or deleted for good.

![Memory](../images/screenshots/light/user-knowledge-memory-light.webp#only-light)![Memory](../images/screenshots/dark/user-knowledge-memory-dark.webp#only-dark)

See [Knowledge Capture](../knowledge/overview.md) and [Memory Layer](../memory/overview.md) for how these are recorded during sessions.
