---
description: "Home in the portal: what you opened, what you starred, your drafts and what is waiting on you, and the Unused, Possible duplicates and Trash views you tidy your assets from."
---

# Home

Home is the portal's landing page, at `/`. It shows what waits for you, and brings back what you were working on: the assets and collections you opened last, the ones you starred, and your drafts. The Assets gallery is at `/assets`.

Home has up to five parts, one column on a phone. Each is read on its own: one that could not be loaded says so and offers **Try again**, and the others stay.

- **Sites shared with you** — The site environments shared with you, by your address or your persona, each with its address and an **Open** link that opens it in a new tab, where the site signs you in. An environment its managers took offline is marked **Offline** with their message and no link. Only what a share opens for you is listed: not a site's other environments and not who else it is shared with. With nothing shared, the section is not shown. It is how an external person, who has no Sites area, finds a site they were given (#2718).
- **Recently opened** — The assets and collections you opened in the portal, newest first. Opening an asset or collection page records it; an open is counted once even if the page reports it twice while it loads.
- **Favorites** — What you added to your favorites. The same list opens from **Favorites** in the bar, and from **More** on a phone.
- **Drafts** — Your assets whose status is Draft, with a link to all of them in Assets. A person who owns no assets (an external person, whose assets are the ones shared with them) does not get this section (#2724).
- **Waiting for you** — The newest of what needs you to act (approval and access requests, feedback, mentions, validations, insights to review), with the Inbox's count, read from the same list as the tab of the same name in the Inbox (#2907). Each says why it waits for you and since when, and opens where it can be answered; the link beside the title opens the rest in the Inbox.

Each part says what belongs in it when it is empty. A person with nothing in any of them is told how the page fills, with a way to Assets and to Projects.

In **Recently opened** and **Favorites**, a line under each name says who owns the item (#2734), and in Recently opened when you opened it.

## Favorites

The star is the same control everywhere an asset or collection is shown: the round button on an asset card, and **Add to favorites** in the header of an asset or collection. A filled amber star means the item is in your favorites; select it again to remove it. The Assets table has the star as its first column, and **Favorites** in the Assets filters shows only your favorites (#3073).

Favorites and Recently opened are yours alone and grant nothing, and an external person has both for what is shared with them (#2724). Every read is made under your own access, so an item you can no longer open, because its share was revoked or it was deleted, is simply left out: no title, no placeholder, no count. If the share comes back, so does the entry. You cannot star or record an item you cannot open; the portal answers as if it did not exist.

## Unused, Possible duplicates and Trash

These three pages stand beside Assets, Collections and Views and help you tidy what you made. Each lists only your own things; an administrator can switch from **Mine** to **Everyone's**, which adds the owner. Anyone else who asks for everyone's is refused.

### Unused

Your assets nobody has opened in the portal in the last 30, 90 or 180 days (90 at first), or never. The list shows when each was opened last, how often, its size and its status, never who opened it. Opening an asset takes it off the list. Tick assets to mark them as outdated or to move them to Trash. Opens are counted from the day the list names, so an asset that reads "Never" has not been opened since then. Low use can also mean an asset is hard to find.

### Possible duplicates

Groups of your assets whose name, description and tags are nearly the same, read from the embedding search already stores for each asset, by the same closeness `save_asset` reports as `similar_assets`. Each group says how alike its assets are, and each asset when it changed and how often it was opened. Choose the one to keep; choosing changes nothing yet.

- **Compare** shows two of them side by side.
- **Mark the others as outdated** gives them the status Outdated with a note that names the one you keep.
- **Move the others to Trash…** says first who can open them and not the one you keep.
- **Not duplicates** hides the group until one of its assets gets a new version, or the group gains or loses a member. A hidden group can be shown again.

A group with one asset left disappears.

### Trash

The assets, collections, files and views you deleted, with how much time each has left: its deletion plus `portal.deleted_retention_days` (30 by default). What has 7 days or less is marked.

- **Restore** brings a thing back as it was, with its versions, shares and collection memberships, so the people it was shared with open it again.
- **Delete permanently…** asks first and names what is lost, then removes the thing now, with its versions, stored files, shares and comments, as happens after the time is over. It cannot be undone. **Empty Trash…** does the same for everything of yours in it.

Only the owner or an administrator can restore a thing or delete it for good; to anyone else it does not exist. A deleted collection is in Trash on its own: the assets in it are not deleted.

## For agents

`manage_asset` reads the same library as the person calling it:

| Action | What it returns |
|---|---|
| `list_recents` | What the caller opened in the portal, newest first (`limit`) |
| `list_favorites` | What the caller starred |
| `list_trash` | What the caller deleted, with each item's purge date and the retention in days |
| `restore` | Takes `asset_id` or `collection_id` out of the caller's trash, with its shares and collection places |

An item the caller can no longer open is never listed, and a restore of an item that is not in the caller's trash reads as not found.

## REST routes

All under `/api/v1/portal`, behind portal sign-in:

| Route | Purpose |
|---|---|
| `GET /recents`, `POST /recents` | List what you opened; record an open (`{kind, id}`) |
| `GET /favorites`, `PUT` and `DELETE /favorites/{kind}/{id}` | List, star and remove a favorite |
| `GET /trash` | Your trash (`everyone=true` for an administrator) |
| `POST /trash/{kind}/{id}/restore`, `DELETE /trash/{kind}/{id}` | Restore; delete permanently |
| `GET /unused?days=` | Your unused assets (30, 90 or 180) |
| `GET /duplicates` | Your possible-duplicates groups |
| `POST /duplicates/dismissals`, `DELETE /duplicates/dismissals/{digest}` | Dismiss a group; undo |
