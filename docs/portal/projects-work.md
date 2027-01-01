---
description: "A project's work and the Work page: the board, the list and the archive, moving and writing work items, epics, and the work of every project by person, by project and as a list."
---

# Work

A project holds its work as **epics** and **work items** (#3259). An epic groups related work items. It either **has an end date** and is closed when its work is finished, or is **ongoing** and is archived when it is no longer needed. Every project starts with an ongoing epic, **Ongoing work**, for whatever fits no other. A work item belongs to one epic and is in one of four states: **Backlog**, **To Do**, **Blocked** or **Closed**. Each epic and work item has a number made of the project's key and a count, such as `WEB-42`.

Everything here is shown only to people on the project's team. A project you cannot open is answered as one that does not exist, on its board, on an item's page and on the Work page alike.

## A project's work

Open a project and choose **Work** (#3260). It has three views, **Board**, **List** and **Archive**, picked at the top left. [The archive](#the-archive) holds what was taken off the board.

**Board.** Four columns, one per state, each with how many work items it holds. A card shows the number, the title, who does it, its epic and its day. A card also says:

- what a Blocked item waits for: the reason given, or the number of the other work item;
- how a Closed item ended: **Done** or **Dropped**;
- that its day has passed, such as **Was due yesterday**;
- **Not on the team** when the person who does it can no longer open the project;
- the [attributes](attributes.md) marked Show in lists, such as **Priority: High** (#3711);
- how much of its [budget](logs.md#budgets) is used, when it has one (#3713).

Each column is in the order the team put its cards in. Closed holds what was closed in the last 14 days; **Show 3 closed earlier** at its foot shows the rest, and **Show only the last 14 days** goes back. On a phone the board shows one column at a time, and the buttons above it pick the column.

**List.** The epics, each with its progress and its work items below it. The attributes marked Show in lists are columns, up to three; more of them, and all of them on a narrow window, are under the item's title. Epics that are closed or archived are shown with **Show closed and archived epics**.

**Finding work.** The box finds a word of a title or a number. **Mine** and **Overdue** are buttons beside it, and **Filters** holds the epic, the person, the day and the state. **Attributes** filters by any attribute of the work items or of their epics that you can see. It is there when the project has one. What you choose is kept in the page's address, so **Copy link** gives someone else the same view, and coming back from an item returns to it.

The page reads itself again every 15 seconds while it is in view, so what someone else moves appears without reloading.

## Moving work

A Member or a Lead moves a work item in any of these ways:

- drag the card to another place or another column;
- open the card's menu and choose **To Backlog**, **To Do**, **To Blocked** or **To Closed**, or **Move to top**, **One up**, **One down** or **Move to bottom** of its column;
- with the keyboard: press **Space** on the card's handle to pick it up, move it with the arrow keys, and press **Space** to drop it or **Esc** to put it back. A screen reader hears each step;
- in the list, in My work and on the item's page: press its state and choose another.

The same menu gives the item to someone, sets its start and due date, copies its number and archives it.

Two states ask a question first:

- **Blocked** asks for the **Reason for blocking**: a sentence, or another work item of the project. **Cancel** changes nothing.
- **Closed** asks **Close work item**: **Done** or **Dropped**, with an optional note that goes into the item's discussion.

The card moves at once, and **Undo** takes the move back. If someone changed the item since you read it, the move is refused, the card goes back, and the message says who changed it and how.

## Adding work

**New work item** needs only a title. Who does it, the start date, the due date (**Today**, **Tomorrow** or **Next Monday** in one press), the epic, a description and the attributes can be given there or later. It goes to Backlog, and you stay on the board.

**New epic** asks for a name and whether it has an end date or is ongoing, which cannot be changed later. Who looks after it (you, unless you choose someone), its start date, its due date, a description and the attributes are optional.

## A work item's page

Choose a card's title. The page shows the title, the state and the description, and beside them who does it, the start date, the due date, the epic, its attributes, and who made it and when. Each of these is changed where it stands. **Edit** changes the title and the description. **Picture** in the editor adds one to the text: a new file, which is saved in the **pictures** folder of the project's Resources, or one that is there already. The text shows it at its place, and it opens large on a click; an assistant writes it as an image whose address is `mcp:resource:<id>` (#3755). A reader who may not open the file reads its name instead, and a picture on another site is not loaded until you press **Load the picture**. The menu has **Duplicate…**, the number to copy, and **Archive…**.

If someone else saves the title or description while you are writing, your text stays. The page says who changed it and shows the differences, and you choose **Save mine** or **Use the new version**.

**The discussion** is the same on an epic and a work item, and its parts are the ones every feedback thread has (#3596). **Comments** shows what people wrote, **History** every change of the state, the person, the day, the epic, the attributes and the text, with who made it and whether an assistant made it for them, and **All** both together, with several changes in a row on one line that opens. The newest is first; **Oldest first** turns it around and is remembered in your browser. An older title or description can be put back from the history.

- **Write** in the box beside the newest comment. It is open with its formatting tools, Preview, **Attach** and **Comment** before anything is typed (#3724). The text is Markdown, up to 20,000 characters, with the tools of the description: heading, bold, italic, quote, code, link, lists, task list, table, picture, diagram and divider (#3731). `@` names people on the team, `#` a work item of the project, and a pasted address of the portal becomes a link with the name of what it opens. What you did not post stays in your browser, for you and that item, when you close the page.
- **Reply** under a comment. Of more than three replies the last two are shown, with the others one press away. **Resolve** folds a comment to one line for everyone; a reply, or **Open again**, opens it. Everyone who can open the project resolves and opens comments again.
- **The menu of a comment** copies its link, quotes it, makes a work item from it, and lets its author change or delete it. A changed comment says **edited**, which shows what it said before. A Lead can delete anyone's. People react with one of six signs.
- **New comments by others** wait behind a button such as "2 new comments", so the page does not move while you read.
- **Following.** Whoever made the item, is assigned to it, owns it or wrote in it follows it and is told of new comments. **Follow** and **Stop following** are on the page, with who follows. A person who stopped is still told when a comment names them. Someone taken off the team is told nothing more, and what they were told before leaves their Inbox.
- **Older comments** are shown as they were typed: a comment from before this release is plain text with its line breaks, and a `*` or `<` in it is that character.

- **A picture** that is pasted, dropped or chosen goes where the cursor is, and stands there in Preview and in the comment. It opens large on a click. A picture on another site is not loaded until you press **Load the picture**, since loading it tells that site who read the comment.
- **Task lists.** Whoever may change a comment presses the boxes in it, and the same holds for the description of a work item and an epic. Only that box changes. When someone else changed the text since, you are told and nothing is overwritten.
- **Assistants** read and write the same comments with `manage_project` (#3742), as the person they work for: what they write stands there as that person's.

**Files in the discussion** (#3595). A comment takes up to 20 files: **Attach**, dropping them on the box, or pasting one. Uploading starts at once, and the comment can be posted when its files are there. A file that is not taken says why and the text stays. **From Resources** attaches a file the project already has, without a copy. A picture shows in the comment, by the type of the file and not by its name (#3755); any other file shows its name, type and size and opens in the viewer. **Files** beside the item lists everything attached to it.

The files are kept in the project's Resources, in **discussions** under the item's number (`discussions/web-42`), as ordinary files with versions, a place in search and the upload limit of Resources, and each is checked by the [file scanner](../server/file-scanning.md) when one is set. They stay there when the item moves to another epic, is archived, or the comment is deleted. A deleted file leaves "This file was deleted" in the comment. A file that was uploaded and never posted is deleted after a day. A Viewer attaches files here and nowhere else in the library, and changes or deletes only their own.

A card for each logbook, under its own name, lists what was recorded on the item, such as hours or expenses, and what is left of its budget is beside its attributes. See [Logbooks and reports](logs.md) (#3712).

**Back to Work** returns to the view you came from.

**The start and the due date** (#3591) are changed together: one change, one line in the history and one **Undo**. The start date is optional and is on or before the due date. It can stand without a due date, and an ongoing epic has a start date alone. What is overdue is decided by the due date.

## An epic's page

An epic's page shows its description, its work items, how much of it is closed, who looks after it, its start and due date and its attributes. It says which items are late and which are due after the epic ends.

**Close…** ends an epic with an end date. When work in it is still open, the page asks which epic to move that work to, and moves and closes in one step. **Archive…** ends an ongoing one. **Reopen** and **Reactivate** take that back. A project keeps at least one ongoing epic, so the only one cannot be archived; the page says so.

## The archive

A Lead takes finished and abandoned work off the board by archiving it (#3575). Only items in **Closed** or **Backlog** can be archived; To Do and Blocked are still work in hand.

- **One item:** choose **Archive…** in its menu.
- **Everything closed before a day:** choose **Archive closed items…** at the foot of the Closed column and pick the day, 14 days ago to start with. It says how many work items that is, and its button archives exactly those. If the number changes before you press it, nothing is archived and the new number is shown. Items closed on the day itself (in UTC) stay.

An archived item leaves the board, the list and My work. It keeps its state, how it ended, its epic, number, text, discussion and history. A closed one still counts in its epic's progress; one archived from Backlog does not count, so it does not keep an epic from being closed.

The **Archive** view is a table of them, newest first. Search it by title, text, discussion or number, and filter it by epic, person, how it ended, when it was closed or archived, and by attributes. Everyone who can open the project can read it.

A Lead chooses **Restore** on one item, or selects several. Each goes back to the end of the column it was in. An item archived from Backlog stays in the archive while its epic is closed or archived, and the page says so.

An archived item's page says so, and by whom and when. It can be read but not changed or discussed until a Lead restores it. Archiving and restoring show in the item's history and on the project's Timeline.

## Viewers

A Viewer sees the board, the list, the archive and every page, and joins discussions. The page says "You can view work items and comment. To make changes, ask a lead to make you a member." There is nothing to press that would be refused.

## The work of every project

**Work** in the bar shows the work of every project you can open (#3709), the ones below them and archived projects included. It has three views, and the address keeps the view, the filters, the grouping and the order, so **Copy link** sends someone what you see, limited to their own projects.

### My work

**My work** lists every open work item assigned to you, with or without a due date, under **Overdue**, **Today**, **Next 7 days**, **Later** and **No due date**, or by project or status. Its tab shows how many there are. The number on **Work** in the bar is those that are overdue or due today; it is read again every 15 seconds while the page is in view.

### Summary

**Summary** has a row for each person, and one for **Not assigned**, or a row for each project, with a project's sub-projects under it. Each row counts **Open**, **Backlog**, **To Do**, **Blocked**, **Overdue** and **Closed** in the last 14 days; 7, 30 and 90 days can be chosen. The last row counts everything. A number opens the items it counts in All work. Only people and projects that have work are listed.

### All work

**All work** lists the work items by person, project, status or due date, or without groups. Search looks in titles, numbers, descriptions, discussions, projects and epics. Filter by:

- **Person**, one or several, **Not assigned** among them;
- **Project**: choosing one chooses the projects below it, and each can be left out;
- **Epic**;
- the status, and the due date. Closed items are those of the chosen number of days.

A row shows the number and title, the project and epic, who does it, the status, the due date and when it last changed. A blocked item says what it waits for and for how long.

### My entries and Reports

When a logbook is in use in a project you can open, **My entries** has what you recorded and **Reports** adds up the entries of all your projects. See [Logbooks and reports](logs.md).

### Changing work items

Change the status, the person or the due date in the row; Blocked and Closed ask the same questions as on the board. Or select several, of any projects, and **Assign**, set the **Status** or set the **Due date** in one step, up to 200 at a time. Each is allowed by your role in its own project. The ones that could not be changed stay selected and are listed with the reason, and **Undo** takes back the others, except what someone changed since. A Viewer reads the work of the project and changes none of it.

The old addresses `/portal/my-work` and My work in the Inbox lead to My work here, with their filters. Nobody is sent a message when work is assigned or changes. People of an external persona do not have Projects or Work.

## My work and the Calendar on Home

Two widgets of Home show work across projects. What you choose for them in **Edit Home** decides what they hold.

**My work** (#3656) lists the open work items assigned to you by due date: overdue ones first, in red, those of today in bold, and those without a due date last. A blocked item says what it waits for. It shows **Overdue and today**, which holds the same items as the number at Work in the bar, **Overdue and next 7 days**, or **All open work**, of all your projects or of one.

**Calendar** (#3657) shows what has a day, by **Month**, by **Week** or as the **Next 14 days**:

| Kind | What it holds |
|---|---|
| Your work | Open work items assigned to you, on their due date |
| Work of your teams | The other open work items of your projects |
| Epics | Open epics with an end date |
| Automation runs | The runs to come of your own automations that run once a day or less. An automation that runs twice on a day, by one schedule or by several, is left out. This kind is offered to people with the Automations section |

It holds active projects whose team you are on, or the one project you choose. A due date is the same day in every time zone; a run is on the day it has in yours. A month and a week begin with today, and the days you go to are not kept. Choose a day to see below what it holds, and choose an item to open it. With the keyboard, the arrow keys go from day to day, also past the end of a month. In the next 14 days your late work is first, then only the days that hold something.

If you can no longer open the project you chose, the Calendar says that it is no longer available, without its name.

`GET /api/v1/portal/calendar` answers it: `from` and `to`, at most six weeks, and optionally `kind` (`work`, `team`, `epic`, `run`; repeated for several), `project`, `tz` and `late=true`, which adds your own work that was due before `from`. People of an external persona are refused.
