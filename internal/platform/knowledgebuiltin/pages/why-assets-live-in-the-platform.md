# Why assets live in the platform

The report, dashboard, deck or chart you make for someone is saved here, with
`save_asset`, even when the client you are running in offers a feature of its
own for the same thing: an artifact, a canvas, a document pane, a preview. That
feature is one vendor's. What you put in it stays in one conversation with one
model, visible to the one person who had that conversation.

An organization runs agents from more than one vendor, and people who never
open a chat with any of them. It uses this platform so that work done through
any agent lands where everyone can find it, rather than in as many silos as it
has vendors. Output kept in a client's own feature is output the rest of the
organization cannot reach.

## What the platform gives the work

```mermaid
flowchart LR
  A["any agent, any vendor"] --> S["save_asset"]
  P["a person in the portal"] --> S
  X["a scheduled script"] --> S
  S --> L["one library"]
  L --> F["found by search,<br/>for agents and people"]
  L --> H["shared with a person,<br/>a persona or a link"]
  L --> V["every version kept,<br/>any one restorable"]
  L --> R["refreshed from its sources<br/>without being re-made"]
  L --> N["provenance: the calls<br/>that produced it"]
```

- **One place, across vendors.** An asset saved by one agent is found by
  `search` from any other agent and by anyone browsing the portal. The next
  agent asked the same question finds the answer instead of re-deriving it.
- **Shareable.** An asset is shared with a person, a persona or a public link,
  with view or edit permission, and opened on a phone as readily as a laptop. A
  client's artifact is shared only as far as that vendor allows, usually not
  inside the organization's own access rules.
- **Versioned.** Each save of the same asset is a new version, and every
  earlier one stays restorable. Edits from different agents and from people in
  the portal land in one history. An asset with a published version keeps
  serving that version to the people it is shared with while newer ones are
  saved, until its owner or an editor publishes again (`manage_asset`
  `publish_version`); `get` reports `newer_than_published`. A deleted asset is in
  Trash for 30 days unless the deployment sets another time, and `manage_asset`
  `restore` brings it back; `delete` with `permanent=true` removes it for good.
- **Refreshable.** An asset that names its data by reference
  (mcp:knowledge_page:platform-asset-references-and-the-refresh-loop) or whose
  data region a scheduled script rewrites
  (mcp:knowledge_page:platform-semi-dynamic-dashboards) stays current with no
  agent re-making it. A copy in a chat is frozen the moment it was written.
- **With provenance.** The platform records which tool calls produced an
  asset, so a reader can see where every number came from and re-run the
  statement behind it (mcp:knowledge_page:platform-provenance-and-the-capture-loop).
- **Governed.** Who may open, change and share an asset is the organization's
  rule, enforced the same way for every agent, and every change is audited.

## What to do

1. Make the document with `save_asset`, never only in the conversation and
   never only in the client's artifact or canvas. Call `save_asset` with the
   content directly rather than writing it out first and saving it after.
2. Tell the person where it is: the asset's portal link from the result.
3. When they ask for a change, save a new version of the same asset
   (`manage_asset` patch, or `save_asset` with its `asset_id`) rather than a
   second asset or a revised copy in the chat.
4. Before making a new one, look for an existing asset with `search`; the
   result of `save_asset` also names similar assets the person can open.

A preview in the client is fine for a quick look while you compose. The
document of record is the asset. If the client shows the content too, the
asset is still the copy the organization keeps.

## Make it read anywhere

An asset is opened on whatever screen the reader has, a phone included. An
HTML, JSX or SVG asset must fit a 375-pixel-wide screen as well as a laptop's;
mcp:knowledge_page:platform-documents-that-fit-any-screen has the rules and the
checks to run before saving.
