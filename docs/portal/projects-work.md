---
description: "A project's Work tab and My work: the board and list of epics and work items, moving work, its pages, and the work assigned to you across projects."
---

# Work and My work

A project holds its work as **epics** and **work items** (#3259). An epic is either **dated**, a piece of the project's work with a due date, open until it is closed, or **ongoing**, with no due date, active until it is archived. Every project starts with an ongoing epic, **Ongoing work**, for whatever does not fit another. A work item belongs to one epic and is in one of five states: **Backlog**, **Todo**, **Doing**, **Blocked** or **Closed**. Each has a reference made of the project's key and a number, such as `WEB-42`.

Everything here is shown only to people on the project's team. A project you cannot open is answered as one that does not exist, on its board, on an item's page and in My work alike.

## The Work tab

Open a project and choose **Work** (#3260). The tab shows the project's work in one of two views, picked with **Board** and **List** at the top left.

**Board.** Five columns, one per state, each with how many work items it holds. A card shows the item's reference, its title, who it is assigned to (a dashed ring when nobody), its epic and its due date. A card also says:

- what a Blocked item waits on: the reason given, or **Blocked by** and the other item's reference;
- how a Closed item ended: **Done** or **Dropped**;
- **Late, due …** when the due date has passed and the item is not closed;
- **Not on the team** when the person it is assigned to can no longer open the project.

Each column is in the order the team put its cards in. The Closed column holds the items closed in the last 14 days; when older ones match the filters, **N more closed, show all** at its foot shows every closed item, and **Only the last 14 days** goes back.

**List.** The project's epics as a table: each epic's kind (Dated or Ongoing), its progress (how many of its work items are closed, or for Ongoing work how many are open and how many closed in the last 14 days), its state, owner and due date. An epic with work due after the epic itself is marked **At risk**, naming the item. Open an epic's row with the arrow beside it to see its work items.

**Filters.** **Epic** (one or several), **Assignee** (anyone, you, nobody, or a person on the team) and **Due** (any time, late, this week) narrow either view. The filters are kept in the page's address, so **Copy link** gives someone else the same board. When nothing matches, the page says which filters are set and how many work items they hide, and offers **Clear filters**.

The board reads itself again every 15 seconds while the page is open, so a move someone else makes appears without reloading. A tab in the background does not read.

## Moving work

A Member or a Lead moves a work item in any of three ways:

- drag the card to another column, or onto another card to place it just before that one, in the same column or another;
- open the card's **⋯** menu and choose **Move to** and a state;
- with the keyboard: focus the card's title, press **Space** to pick it up, **←** and **→** to carry it to another column, **↑** and **↓** to move it up or down its column, and **Space** to drop it or **Esc** to put it back. A screen reader hears each step, such as "WEB-14 moved to Doing, position 2 of 4".

Two states ask a question first:

- **Blocked** asks what the item waits on: a reason in a sentence, or another work item of the project, found by its title or reference. **Move to Blocked** is offered once one is given.
- **Closed** asks how it ended: **Done** (the work is finished) or **Dropped** (it will not be done). An optional note is added to the item's discussion.

The card moves at once. Every move is made against the board as you read it: if someone changed the item since, the move is refused and the message says who changed it and what they did, such as "It changed since you opened the board: sam@example.com moved it to Doing." A move refused for any reason (that, you are now a Viewer, or the item was removed) puts the card back where it is saved, says it was not moved and why, and reads the board again; **Reload** reads it again too.

On a phone the board shows one column at a time; the row of states above it picks the column, and the card's menu moves it.

## Adding work

**New work item** asks for a title, and optionally an epic, an assignee, a due date and a description. It is added to Backlog, in Ongoing work unless another epic is picked, and its page opens.

**New epic** asks for a title and its kind, **Dated** (has a due date; open, then closed) or **Ongoing** (no due date; active or archived), and optionally an owner (you, unless you pick someone on the team), a due date for a dated epic, and a description.

## A work item's page

Open a card's title, or choose **Open** from its menu. The page shows the item's reference, title and description, with **Edit** to change them, and beside them its **Properties**: state, assignee, due date, epic, reference, and who created it and when. Each property is changed where it is shown; choosing Blocked or Closed asks the same questions as on the board.

Every change on the page, a property or the description, is made against the version you opened. If someone else changed the item meanwhile, nothing is saved and the page says who changed it and what they did; the page then shows what is saved, so you can read their change before making yours.

Below the description, **History** lists each change of state, assignee, due date and epic: who made it, whether an agent made it for them, the value before and after, and when. The item's discussion is the same as a Knowledge page's, so you can reply and mention people on the team.

**Open on the board** returns to the Work tab.

An epic's page shows its description, its work items with their states, the items due after the epic, its history, and its properties: status (Open or Closed for a dated epic, Active or Archived for an ongoing one), owner, due date, progress and reference. A project keeps at least one active ongoing epic: archiving its only one is refused, and the page says **Not archived** with the reason and offers **New ongoing epic**.

## Viewers

A Viewer sees the board, the list and every page, and joins discussions. The board says "You are a Viewer: you can read work items and join their discussions."; a card's menu offers only **Open**; and there is no New work item or New epic.

## My work

**My work** in the navigation lists the open work items assigned to you in every project you can open (#3261), under **Late**, **Due this week**, **Doing**, **Blocked** and **Everything else**. Each row shows the reference, the title, the project and epic, and the due date; choose a title to open its page. Change a state with the row's menu; Blocked and Closed ask the same questions as on the board.

The navigation item shows how many of your work items are late or due today, read again every 15 seconds while the page is open, and a screen reader hears it as "My work, 3 late or due today". It shows nothing when there are none. Nobody is sent a message when work is assigned or changes.

When nothing is assigned to you, the page says "Nothing is assigned to you."

People of an external persona do not have Projects or My work.
