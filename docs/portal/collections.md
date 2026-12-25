---
description: "Collections in the portal: grouping assets and sharing a group as one."
---

# Collections

Collections let you organize related assets into curated, shareable groups with rich descriptions and ordered sections.

![Collections](../images/screenshots/light/user-collections-light.webp#only-light)![Collections](../images/screenshots/dark/user-collections-dark.webp#only-dark)

The tab lists your own collections and those shared with you, with **All**, **Mine** and **Shared with me** over it. Search by name, description and tags, filter, sort by a column, and show the list as rows or as pictures. The picture of a collection is a mosaic of the first four assets that have a preview, in a light and a dark version, and the platform composes it again when those change. **New collection** asks for a name and what the collection is for, and opens the editor.

## The page of a collection

Click a collection to open it: its introduction, and its assets in their sections. Beside them stand the sections to jump to, the owner, who can open it, when it changed, its projects and the [knowledge pages](knowledge.md) that link to it. A collection with many assets has a search of its own, and **Preview** on an asset goes through the collection without leaving the page.

![Collection Viewer](../images/screenshots/light/user-collection-view-light.webp#only-light)![Collection Viewer](../images/screenshots/dark/user-collection-view-dark.webp#only-dark)

**Edit** opens the editor: the name, the introduction in Markdown, the size of the pictures, and the sections with their assets. Assets and sections are moved by dragging, with the keyboard, or from their menus.

![Collection editor](../images/screenshots/light/user-collection-edit-light.webp#only-light)![Collection editor](../images/screenshots/dark/user-collection-edit-dark.webp#only-dark)

The editor saves the name, description, sections and thumbnail size in one request, all of it or none of it (#3552): `PUT /api/v1/portal/collections/{id}` takes `name`, `description`, `config` and `sections`, a part left out is unchanged, and `sections` replaces every section. A save that fails says nothing was stored and keeps your changes in the editor, so saving again finishes it. When somebody else saved the collection meanwhile, nothing is stored until you choose **Save my version** or their version. Leaving with unsaved changes, by a link, Back or closing the tab, asks first, and **Discard changes** can be undone.

Deleting a collection moves it to [Trash](home.md), where it can be restored for 30 days. The assets in it stay in Assets.

What you may do with a collection depends on your access (see [Sharing Collections](#sharing-collections)): what you may not do is not offered.

Click an asset to open it. Its page keeps the way back to the collection, and goes on to the next asset in it:

![Collection Asset](../images/screenshots/light/user-collection-asset-light.webp#only-light)![Collection Asset](../images/screenshots/dark/user-collection-asset-dark.webp#only-dark)

## Sharing Collections

Collections use the same sharing system as individual assets:

- **Links**: time-limited token URL, opening for signed-in users or, by explicit choice, for anyone
- **People and personas**: each opens it as themselves, and can view or edit. The box suggests personas and known teammates as you type, and says which of them have not signed in yet; an email address that is not in the directory can be invited as a guest
- **Who can open it now** is listed under it, where each can be changed or removed

Each person or persona holds one share of a collection (#3187). Sharing again with somebody who has access changes what they can do instead of adding a second share, and they are told only when it lets them edit. Removing somebody says what still lets them open the collection: a persona they are in, or a link.

An agent does the same with `manage_asset`: `share`, `list_shares` and `revoke_share` take a `collection_id`. See [Sharing an asset from the session](../server/tools.md#sharing-an-asset-from-the-session).

An **Editor** share on a collection grants the collection itself, not only the assets in it: the recipient can rename it, rewrite its description, add and reorder sections, and change the size of the pictures. What an Editor never gets is owner authority — deleting the collection, sharing it onward, and reading its list of shares stay with the owner, so a person you trusted to edit cannot hand your collection to someone else or destroy it. A **Viewer** share reads and nothing more; somebody who can only view is offered no edit control at all.

Platform administrators hold owner authority over every asset, collection, and personal prompt, including sharing one they do not own. That is not an extra power: an admin can already read, edit, and delete any asset from the admin portal, so sharing is the weaker right of the two. Every share still records who created it, so an admin-created share is attributed to the admin rather than to the owner.

## Attributes

A collection holds [attributes](../server/attributes.md) of its own, set in the **Attributes** card on its page or with `manage_asset update_collection` (#3157). They belong to the collection and not to the assets in it.

## Filing assets from an agent

`manage_asset` files assets into one section without resending the collection (#3017). `add_to_collection` takes `collection_id`, `section_title` and `asset_ids`, and adds the assets at the end of the section with that title (matched without regard to case), making the section at the end of the collection when there is none. `remove_from_collection` takes the same and takes the assets out of that section. Every other section and item stays as it was, and the answer lists what was `applied` and what was `skipped`, each with why: an asset already in the section, one not in it, or one the caller cannot open, since a collection's share opens every asset it holds. Both are the owner's or an administrator's, as `set_sections` is, and both keep the limits a section has. `list_collections` reports each collection's sections with how many items each holds, and `item_count` for the whole, so a collection holding items never reads as empty; `get_collection` returns the items themselves.
