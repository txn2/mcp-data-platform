---
description: "Home in the portal: a page of widgets that each person arranges, with what waits for them, their calendar and work, what they opened, starred and were given, and the Unused, Possible duplicates and Trash views they tidy their assets from."
---

# Home

Home is the portal's landing page, at `/`. It is made of widgets: what waits for you, your calendar and work, what you opened last, what was shared with you, and any section of the portal you work in. You choose which widgets are there, where each stands and what it shows (#3650). The Assets gallery is at `/assets`.

Until you change something you see the default: Waiting for you, Recently opened, Shared with you and Favorites on the left, and Calendar, My work, Projects, Drafts and Sites shared with you on the right. A person from outside starts with Shared with you, Recently opened, Sites shared with you and Favorites. Someone who has nothing in any widget yet reads a welcome with a way to Assets and to Projects.

Your arrangement is saved on the server, so it is the same in every browser. Only what differs from the default is kept: a later release that improves the default improves it for everyone who did not change it.

## Arrange it

**Edit**, at the top right, turns on editing (#3651). Nothing is kept until **Done**.

- **Move a widget**: drag it anywhere on it. A dashed place shows where it will stand. From the keyboard, focus the grip at its top left and use the arrow keys. On a phone, use **Move up** and **Move down** in its settings.
- **Change the width**: drag the right edge, or choose Third, Half, Two thirds or Full in its settings.
- **Add widget** lists every widget you can have, with a preview that shows your own content (#3653). The same widget can be added more than once, for example Projects once for all and once for those you lead. Home holds 24 at most.
- **Reset to default** shows the default at once. **Undo** takes back one step at a time, a reset included.
- **Done** saves, and the message after it offers Undo. **Cancel** leaves Home as it was.

If Home was changed in another window in the meantime, nothing is overwritten: the page shows the other arrangement and offers to go on with yours.

On a page narrower than 1000 pixels there are two columns, and on a phone one, in the same order.

## Settings of a widget

The three dots at the top left of a widget open its settings, in Edit and without it (#3652). Without Edit a change is saved at once. All but the calendar have:

- **Number of items**: 3, 5, 8, 10, 15 or 20.
- **Hide while empty**: the widget is not on Home while it has nothing, and comes back by itself.

Below them are the width, **Move up**, **Move down**, **Reset this widget**, which brings back its default settings and width, and **Remove from Home**. The title says when a widget shows something other than its default, such as "Projects · You lead".

## Widgets

A widget is offered where your persona opens its section. One whose section you lose is left out, and comes back with the access. Each reads what you can open at that moment, by the same rules as its section, and grants nothing. One that could not be loaded says so and offers **Try again**, and the others stay.

| Widget | What it shows | Settings of its own | For whom |
|---|---|---|---|
| **Waiting for you** | Requests, mentions and feedback that need your answer. | Kinds (Approvals, Access requests, Feedback, Mentions, Fixes to confirm) | Everyone |
| **My work** | Work items assigned to you in all projects, the most urgent first. | Show (Overdue and today, Overdue and next 7 days, All open work); Project | Projects |
| **Calendar** | Due dates and planned runs, by month, week or as a list. | View (Month, Week, Next 14 days); Kinds (Your work, Work of your teams, Epics, Automation runs); Project; Week starts on (Monday, Sunday) | Projects |
| **Recently opened** | What you opened last, so you can continue where you stopped. | Kinds (Projects, Assets, Collections, Views, Knowledge pages, Files, Prompts, Automations, Applications, Sites) | Everyone |
| **Favorites** | Everything you marked with a star. | Kinds (Projects, Assets, Collections, Views, Knowledge pages, Prompts, Automations, Applications, Sites); Order (Last added, Name) | Everyone |
| **Drafts** | Your assets that are still a draft. | Order (Last changed, Oldest change first, Name) | Assets |
| **Shared with you** | Assets, collections, files and prompts other people shared with you, the newest first. | Kinds (Assets, Collections, Files, Prompts); Only what you have not opened | Everyone |
| **Sites shared with you** | Websites you can open because someone shared them with you. | Show sites that are offline | Everyone |
| **Projects** | Your projects with their open and late work. | Show (Projects you are on, Projects you lead, All projects you can open); Order (Last opened by you, Last changed, Most late work, Name); Open and late work | Projects |
| **Assets** | Reports, charts and pages, as a list or as pictures. | Show (Your assets, Shared with you, Yours and shared with you); Status (Any status, Published, Draft, Outdated); Project; Order (Last changed, Newest, Most opened, Name); Show as (List, Pictures) | Assets |
| **Prompts** | Saved instructions for your assistant, the most used first. | Show (Yours and the library, Yours and shared with you, Library); Order (Most used, Last changed, Name); What each prompt does | Prompts |
| **Automations** | How the last run went, and when the next one is. | Show (Your automations, All automations, Need attention); Order (Next to run, Last run, Name); Failed ones first; Button to run it now | Automations |
| **Applications** | Your applications, the release each environment has, and what needs attention. | Show (Your applications, All applications, Need attention); Order (Last changed, Name); Release of each environment | Automations |
| **Sites** | Your websites with their address, status and requests. | Show (Your sites, All sites you can open, Need attention); Order (Most requests, Name); Requests in the last 24 hours; Show as (List, Pictures) | Sites |
| **Knowledge** | Pages that are new or were changed, so you know what your organization now says. | Show (All pages, Pages you changed last); Project; Order (Last changed, Newest, Name); Include built-in pages | Knowledge |
| **Report** | One of your saved reports, or one that is shared with you (#3739). It keeps which report it is and reads the figures as you each time; a report that was deleted or is no longer shared leaves the widget saying so. | Report; Show as (Bars, Table) | Projects |
| **Resources** | The newest files in your libraries and projects. | Show (All files you can open, My Resources, Shared with you); Project; Type (Any type, Documents, Tables, Pictures); Order (Last changed, Name, Largest) | Resources |

"Everyone" includes people from outside the organization, for the kinds they can be given.

## Favorites

You can star a project, an asset, a collection, a view, a knowledge page, a prompt, an automation, an application and a site (#3654). A file cannot be starred, but it is in Recently opened. The star is the same control everywhere: beside the name on the item's own page, in its row of the list, and on an asset card. A filled amber star means the item is in your favorites; select it again to remove it, here, in the list or in the **Favorites** panel of the bar. The Assets table has the star as its first column, and **Favorites** in the Assets filters shows only your favorites (#3073).

Favorites and Recently opened are yours alone and grant nothing, and an external person has both for what is shared with them (#2724). Every read is made under your own access, so an item you can no longer open, because its share was revoked, you left its project or it was deleted, is simply left out: no title, no placeholder, no count. If the share comes back, so does the entry. You cannot star or record an item you cannot open; the portal answers as if it did not exist.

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
| `GET /me/home`, `PUT /me/home`, `DELETE /me/home?version=` | Your arrangement of Home; version 0 and no widgets while you have none. A save names the `version` it is based on and is refused with 409 when Home was changed since; deleting goes back to the default |
| `GET /recents`, `POST /recents` | List what you opened; record an open (`{kind, id}`) |
| `GET /favorites`, `PUT` and `DELETE /favorites/{kind}/{id}` | List, star and remove a favorite |
| `GET /favorites/ids?kind=` | The ids of every item of one kind you starred |
| `GET /trash` | Your trash (`everyone=true` for an administrator) |
| `POST /trash/{kind}/{id}/restore`, `DELETE /trash/{kind}/{id}` | Restore; delete permanently |
| `GET /unused?days=` | Your unused assets (30, 90 or 180) |
| `GET /duplicates` | Your possible-duplicates groups |
| `POST /duplicates/dismissals`, `DELETE /duplicates/dismissals/{digest}` | Dismiss a group; undo |
