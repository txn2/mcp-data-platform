---
description: "Collections in the portal: grouping assets and sharing a group as one."
---

# Collections

Collections let you organize related assets into curated, shareable groups with rich descriptions and ordered sections.

![Collections](../images/screenshots/light/user-collections-light.webp#only-light)![Collections](../images/screenshots/dark/user-collections-dark.webp#only-dark)

The collections list shows:

- **Search** — Filter collections by name or description
- **New Collection** button — Creates a collection and opens the editor
- **Sort** — The same control as Assets, minus size, which a collection does not have. Collections also open on most recently updated.
- **View toggle** — Grid or table view
- **Grid cards** — Thumbnail mosaic of contained assets, collection name, description, tags, sharing indicators, and the ordering date. The platform composes the mosaic from the first four assets that have a preview, in both a light and a dark version (the dark one from each asset's dark preview), and composes it again when those change

## Viewing a Collection

Click a collection to open the viewer, which renders the full collection with sections, markdown descriptions, and asset cards.

![Collection Viewer](../images/screenshots/light/user-collection-view-light.webp#only-light)![Collection Viewer](../images/screenshots/dark/user-collection-view-dark.webp#only-dark)

The editor arranges a collection into drag-and-drop sections of assets, with a markdown description and thumbnail-size settings.

![Collection editor](../images/screenshots/light/user-collection-edit-light.webp#only-light)![Collection editor](../images/screenshots/dark/user-collection-edit-dark.webp#only-dark)

The editor saves the name, description, sections and thumbnail size in one request, all of it or none of it (#3552): `PUT /api/v1/portal/collections/{id}` takes `name`, `description`, `config` and `sections`, a part left out is unchanged, and `sections` replaces every section. A save that fails says nothing was stored and keeps your changes in the editor, so saving again finishes it. Leaving with unsaved changes, by a link, Back, **Cancel** or closing the tab, asks first.

Deleting a collection moves it to [Trash](home.md), and the question says for how many days it can be restored from there. The assets in it stay in Assets.

- **Section navigation** — Each section has a title, markdown description, and ordered asset list
- **Asset cards** — Thumbnail previews with name, description, content type badge, and file size. The preview follows your theme, the same way it does in the assets grid.
- **Thumbnail size** — Configurable per collection (Large, Medium, Small, None) via Settings
- **Actions** — Back, Edit, Share, and Delete, offered according to what you may actually do with this collection (see [Sharing Collections](#sharing-collections)). A collection you did not create carries a badge naming your access, the same way a shared asset does.
- **Referenced by** — When a [knowledge page](knowledge.md) references the collection, a button to the left of **Feedback** carries the number of pages that do and opens a list of them.

Click any asset card to open it in the asset viewer:

![Collection Asset](../images/screenshots/light/user-collection-asset-light.webp#only-light)![Collection Asset](../images/screenshots/dark/user-collection-asset-dark.webp#only-dark)

## Sharing Collections

Collections use the same sharing system as individual assets:

- **Links**: time-limited token URL, opening for signed-in users or, by explicit choice, for anyone
- **User shares**: share with specific email addresses, restricted to that recipient, with Viewer or Editor permission. The email field suggests known teammates as you type (name + email, with an "Invited" badge for people an admin pre-added who have not signed in yet); you can still type any email that is not in the directory
- **Share management**: view active shares with their access mode, copy links, revoke access

Each person or persona holds one share of a collection (#3187). Sharing again with somebody who has access changes what they can do instead of adding a second share, and they are told only when it lets them edit. Removing somebody says what still lets them open the collection: a persona they are in, or a link.

An agent does the same with `manage_asset`: `share`, `list_shares` and `revoke_share` take a `collection_id`. See [Sharing an asset from the session](../server/tools.md#sharing-an-asset-from-the-session).

An **Editor** share on a collection grants the collection itself, not only the assets in it: the recipient can rename it, rewrite its description, add and reorder sections, and change the thumbnail size. What an Editor never gets is owner authority — deleting the collection, sharing it onward, and reading its list of shares stay with the owner, so a person you trusted to edit cannot hand your collection to someone else or destroy it. A **Viewer** share reads and nothing more; the viewer is offered no edit control at all rather than one that fails on save.

Platform administrators hold owner authority over every asset, collection, and personal prompt, including sharing one they do not own. That is not an extra power: an admin can already read, edit, and delete any asset from the admin portal, so sharing is the weaker right of the two. Every share still records who created it, so an admin-created share is attributed to the admin rather than to the owner.


## Attributes

A collection holds [attributes](../server/attributes.md) of its own, set in the **Attributes** card on its page or with `manage_asset update_collection` (#3157). They belong to the collection and not to the assets in it.

## Filing assets from an agent

`manage_asset` files assets into one section without resending the collection (#3017). `add_to_collection` takes `collection_id`, `section_title` and `asset_ids`, and adds the assets at the end of the section with that title (matched without regard to case), making the section at the end of the collection when there is none. `remove_from_collection` takes the same and takes the assets out of that section. Every other section and item stays as it was, and the answer lists what was `applied` and what was `skipped`, each with why: an asset already in the section, one not in it, or one the caller cannot open, since a collection's share opens every asset it holds. Both are the owner's or an administrator's, as `set_sections` is, and both keep the limits a section has. `list_collections` reports each collection's sections with how many items each holds, and `item_count` for the whole, so a collection holding items never reads as empty; `get_collection` returns the items themselves.
