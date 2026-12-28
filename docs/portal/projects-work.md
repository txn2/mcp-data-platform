---
description: "A project's Work page and My work: the board, the list and the archive, moving and writing work items, epics, and the work assigned to you across projects."
---

# Work and My work

A project holds its work as **epics** and **work items** (#3259). An epic groups related work items. It either **has an end date** and is closed when its work is finished, or is **ongoing** and is archived when it is no longer needed. Every project starts with an ongoing epic, **Ongoing work**, for whatever fits no other. A work item belongs to one epic and is in one of four states: **Backlog**, **To Do**, **Blocked** or **Closed**. Each epic and work item has a number made of the project's key and a count, such as `WEB-42`.

Everything here is shown only to people on the project's team. A project you cannot open is answered as one that does not exist, on its board, on an item's page and in My work alike.

## The Work page

Open a project and choose **Work** (#3260). It has three views, **Board**, **List** and **Archive**, picked at the top left. [The archive](#the-archive) holds what was taken off the board.

**Board.** Four columns, one per state, each with how many work items it holds. A card shows the number, the title, who does it, its epic and its day. A card also says:

- what a Blocked item waits for: the reason given, or the number of the other work item;
- how a Closed item ended: **Done** or **Dropped**;
- that its day has passed, such as **Was due yesterday**;
- **Not on the team** when the person who does it can no longer open the project.

Each column is in the order the team put its cards in. Closed holds what was closed in the last 14 days; **Show 3 closed earlier** at its foot shows the rest, and **Show only the last 14 days** goes back. On a phone the board shows one column at a time, and the buttons above it pick the column.

**List.** The epics, each with its progress and its work items below it. Epics that are closed or archived are shown with **Show closed and archived epics**.

**Finding work.** The box finds a word of a title or a number. **Mine** and **Overdue** are buttons beside it, and **Filters** holds the epic, the person, the day and the state. What you choose is kept in the page's address, so **Copy link** gives someone else the same view, and coming back from an item returns to it.

The page reads itself again every 15 seconds while it is in view, so what someone else moves appears without reloading.

## Moving work

A Member or a Lead moves a work item in any of these ways:

- drag the card to another place or another column;
- open the card's menu and choose **To Backlog**, **To Do**, **To Blocked** or **To Closed**, or **Move to top**, **One up**, **One down** or **Move to bottom** of its column;
- with the keyboard: press **Space** on the card's handle to pick it up, move it with the arrow keys, and press **Space** to drop it or **Esc** to put it back. A screen reader hears each step;
- in the list, in My work and on the item's page: press its state and choose another.

The same menu gives the item to someone, sets its day, copies its number and archives it.

Two states ask a question first:

- **Blocked** asks for the **Reason for blocking**: a sentence, or another work item of the project. **Cancel** changes nothing.
- **Closed** asks **Close work item**: **Done** or **Dropped**, with an optional note that goes into the item's discussion.

The card moves at once, and **Undo** takes the move back. If someone changed the item since you read it, the move is refused, the card goes back, and the message says who changed it and how.

## Adding work

**New work item** needs only a title. Who does it, the day (**Today**, **Tomorrow** or **Next Monday** in one press), the epic and a description can be given there or later. It goes to Backlog, and you stay on the board.

**New epic** asks for a name and whether it has an end date or is ongoing, which cannot be changed later. Who looks after it (you, unless you choose someone), its end date and a description are optional.

## A work item's page

Choose a card's title. The page shows the title, the state and the description, and beside them who does it, the day, the epic, and who made it and when. Each of these is changed where it stands. **Edit** changes the title and the description. **Picture** in the editor adds one to the text: a new file, which is saved in the **pictures** folder of the project's Resources, or one that is there already. The menu has **Duplicate…**, the number to copy, and **Archive…**.

If someone else saves the title or description while you are writing, your text stays. The page says who changed it and shows the differences, and you choose **Save mine** or **Use the new version**.

**Comments and history** is one list, by day: what people wrote and every change of the state, the person, the day, the epic and the text, with who made it and whether an assistant made it for them. An older title or description can be put back from there. Comments can be answered and can mention people on the team.

**Back to Work** returns to the view you came from.

## An epic's page

An epic's page shows its description, its work items, how much of it is closed, who looks after it and its end date. It says which items are late and which are due after the epic ends.

**Close…** ends an epic with an end date. When work in it is still open, the page asks which epic to move that work to, and moves and closes in one step. **Archive…** ends an ongoing one. **Reopen** and **Reactivate** take that back. A project keeps at least one ongoing epic, so the only one cannot be archived; the page says so.

## The archive

A Lead takes finished and abandoned work off the board by archiving it (#3575). Only items in **Closed** or **Backlog** can be archived; To Do and Blocked are still work in hand.

- **One item:** choose **Archive…** in its menu.
- **Everything closed before a day:** choose **Archive closed items…** at the foot of the Closed column and pick the day, 14 days ago to start with. It says how many work items that is, and its button archives exactly those. If the number changes before you press it, nothing is archived and the new number is shown. Items closed on the day itself (in UTC) stay.

An archived item leaves the board, the list and My work. It keeps its state, how it ended, its epic, number, text, discussion and history. A closed one still counts in its epic's progress; one archived from Backlog does not count, so it does not keep an epic from being closed.

The **Archive** view is a table of them, newest first. Search it by title, text, discussion or number, and filter it by epic, person, how it ended, and when it was closed or archived. Everyone who can open the project can read it.

A Lead chooses **Restore** on one item, or selects several. Each goes back to the end of the column it was in. An item archived from Backlog stays in the archive while its epic is closed or archived, and the page says so.

An archived item's page says so, and by whom and when. It can be read but not changed or discussed until a Lead restores it. Archiving and restoring show in the item's history and on the project's Timeline.

## Viewers

A Viewer sees the board, the list, the archive and every page, and joins discussions. The page says "You can view work items and comment. To make changes, ask a lead to make you a member." There is nothing to press that would be refused.

## My work

**My work** is a tab of the [Inbox](feedback.md) (#3639). It lists the open work items assigned to you in every project you can open (#3261), under **Overdue**, **Today**, **Next 7 days**, **Later** and **No due date**. On a wide screen, **Group** arranges them by project or by state instead. **Closed in the last 14 days** is at the foot.

**Due or overdue** and **Blocked** show only those, **Projects** keeps the projects you choose, and the box finds a title, a number, a project or an epic. Change the state or the day of an item in its row; Blocked and Closed ask the same questions as on the board.

The tab shows how many of your work items are overdue or due today, and the Inbox in the bar adds them to what waits for you. Both are read again every 15 seconds while the page is in view and show nothing when there are none. The old address `/portal/my-work`, with its filters, leads to the tab. Nobody is sent a message when work is assigned or changes.

People of an external persona do not have Projects or My work.

## My work and the Calendar on Home

Two widgets of Home show work across projects. What you choose for them in **Edit Home** decides what they hold.

**My work** (#3656) lists the open work items assigned to you by due date: overdue ones first, in red, those of today in bold, and those without a due date last. A blocked item says what it waits for. It shows **Overdue and today**, which holds the same items as the number at My work in the Inbox, **Overdue and next 7 days**, or **All open work**, of all your projects or of one.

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
