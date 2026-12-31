---
description: "Logbooks, budgets and reports: recording time, expenses, sign-offs or anything else on a project, an epic or a work item, comparing it with a budget or a goal, closing the days of a month, and adding it up in a report."
---

# Logbooks and reports

A **logbook** holds what people record again and again on a project, an epic or a work item, such as hours worked, expenses, a client's sign-off, or visits to a site. An administrator defines each logbook and the fields its entries have. Every entry also has a day, a person and an optional note.

Without a logbook there is no button to add an entry and no My entries in the portal, and Reports are of the work items alone.

The agent commands, the routes and who sees what are in [Projects](../server/projects.md#logbooks).

## Recording an entry

Press **Add** and the name of the logbook, such as **Add Time**, on a work item, an epic or a project. Where several logbooks can be used, the button is **Add entry** and the form asks for the logbook first. The menu of a work item in a list or on the board, and the **Work** page, have **Add entry** too; there you also choose what the entry is on.

The day is today and the person is you until you change them. A length of time is typed as `1h 30m`, `1.5h`, `90m` or `1:30`; a number without a unit is refused, since `2` can be two hours or two minutes. An entry is for today or an earlier day.

An entry equal to one that is there, on the same item, by the same person, on the same day and with the same values, asks **Record it again?** first.

A Member records their own entries. For somebody else, a Lead records them, or every Member where the logbook allows it. An archived project or item takes no entries.

## What is recorded

A work item and an epic have a card for each logbook with entries there, under the logbook's own name. It lists the entries, the newest day first, with their totals. An epic's has the entries of its work items too, and a project's totals those of its epics, its work items and the sub-projects you can open.

Change or delete your own entries with the buttons at the end of their row; a Lead changes and deletes anyone's. In a logbook with a field for Leads only, a Lead moves an entry to another project. The history of an item says who recorded, changed or deleted an entry, and a change has the values before and after. **Undo** brings back a deleted entry for 10 minutes. The project's Timeline says what each entry holds now and its note, and leaves out a field for Leads only for everyone else (#3735).

**Work > My entries** has your own entries of every project, a week at a time, with the totals of the week.

## Closed days

A Lead closes the days of a logbook on a project once they are billed or handed in, so that nothing changes there afterwards (#3737). In the project's **Details > Logbooks**, press **Close days…** beside the logbook and choose the last day. The question says how many entries there are up to that day and what they add up to, in the project, its epics, its work items and its sub-projects. When somebody adds or changes one of them before you confirm, the question comes back with the new number.

Nobody can add, change, delete or put back an entry of a closed day, and no entry can be moved to one. That holds for assistants, automations and imports too. The message names the day and who closed it. Everybody who opens the project sees up to which day a logbook is closed, and a report says whether the days it shows are closed.

**Change…** closes up to another day, and **Open all days** opens the logbook again. Both are for a Lead, and the project's Timeline shows each with who did it. A project follows the one above it when that one is closed up to a later day; a sub-project that moves to another project keeps the days that were closed for it.

## Budgets

An administrator can connect a field of a logbook with an attribute, such as Hours with Budget. A project, an epic or a work item that has the attribute filled in then shows what is used of it, and what is left or by how much it is over, on its page, on the board's cards and in the lists. An epic also shows what the budgets of its work items add up to.

A budget is a guide. Entries past it are recorded like any other. What is used is worked out from the entries each time, so an item moved to another epic counts there at once. An amount of money is compared with entries in the budget's own currency, and entries in another are left out.

Where the attribute is for Leads only, nobody else is shown the budget, what is used of it or that it is over.

### Notifications about a budget or goal

When what is recorded reaches 80% and 100% of a budget, the Leads of the project and the assignee of the work item, or the owner of the epic, are told in their Inbox and by email (#3738): “WEB-12 has used 80% of its hours budget. 32h of 40h, 8h left.” An attribute with *goal* or *target* in its name is told as a goal: “Customer survey has reached 100% of its goal for answers.” The epic, the project and the projects above it that have a budget of their own are told of too, each to its own people.

Each percentage is told once. One entry that passes both tells of the higher one. A higher budget, or fewer hours, starts again: when the percentage is reached the next time, it is told again. A notification comes some seconds after the last change, so that an import of many entries tells once.

Each person is told only what they can open and read, with their own figures. **Settings > Emails > Budgets and goals** decides whether you also get an email. An administrator chooses the percentages with the budget.

## Reports

**Reports** in a project adds up its entries, or its work items, and those of its sub-projects. **Reports** on the Work page takes every project you can open. Choose:

- **What**: the work items or one of the logbooks, and **Show**: a field that adds up, or how many there are;
- **Rows** and **Columns**: the person, project, epic, work item or month, a choice or yes or no field of the logbook, or a choice, yes or no, text or person attribute of what the entries are on. An attribute the work item does not have filled in is taken from its epic, and then from its project;
- **Dates**: this week, this month, last month or all time;
- **Project**, on the Work page.

Select a figure to read the entries it counts. Amounts in several currencies are never added up: one currency is shown at a time.

**Copy link** gives someone the same report. They see their own figures: only what they can open is counted. A field for Leads only can be shown by those who lead every project in the report.

**Download CSV** has one line for each entry, with the day, the person, the project, the item, each field and the note. A length of time has two columns, as it is written and in minutes, and an amount one for the number and one for the currency, so a spreadsheet can add them up. A text that begins with `=`, `+`, `-` or `@` is written as text and not run as a formula.

### Reports over work items (#3739)

With **Work items** under **What**, a report counts work items or adds up a number, an amount or a length of time they have. **State** takes the open ones, the closed ones or both. **Rows** and **Columns** are the person, project, epic or state, the week or month an item was created or closed, or a choice or yes or no attribute of the item or of its project. **Created** or, for closed items, **Closed** narrows by date. A figure is what the list of **All work** shows with the same filters, and selecting it lists those items. Archived items are left out, as they are there. **Download CSV** then has one line for each item, with its number, title, project, epic, state, assignee and days, and its attributes.

### Saved reports (#3739)

**Save report…** keeps the choices under a name. The figures are not kept: they are worked out each time for whoever opens the report. Saved reports stand above the choices, in a project those over that project.

- **Who can open it**: only you, the team of a project you are a Member or Lead of, or everyone. Everyone who opens it sees the figures of the projects they have access to, and is not told that there are others. Someone who leaves the project no longer has a report shared with its team. A persona that cannot share items saves reports for itself alone.
- **Changed, not saved** shows when the choices are no longer those that were saved. **Save changes** keeps them and **Discard changes** goes back.
- Only the person who saved a report renames, changes, shares or deletes it. Others use **Save a copy…**. An administrator can delete one that is shared. **Undo** brings back a deleted report for 10 minutes.
- When a report's owner leaves the project it is shared with, the team keeps it. The owner can stop sharing it, share it with somebody else or delete it.
- When a logbook, field, attribute or project of a report is deleted, or you do not have access to it, the report says which of its choices is missing, without its name, and offers the report without it.

The widget **Report** on [Home](home.md) shows a saved report as bars or as a table.

## Logbooks of a project

A logbook is on **All projects** or **Selected by a Lead**. For the second, a Lead turns it on under **Details > Logbooks**, and sub-projects follow unless a Lead there changes it. Turning a logbook off stops new entries. What was recorded stays, is shown and is counted.

Deleting a project deletes its entries. The question before it says what is recorded there and has **Download CSV**.

## Defining logbooks

Administrators define logbooks in **Admin > Settings > Logbooks**. **New logbook** asks for a name, the fields, what it is recorded on, the projects it is in and who can record for others. A field has a type, such as a length of time, an amount, a number, a choice or yes or no, and can be required, or visible to Leads only. Lengths of time, amounts and numbers add up. The entry form is shown beside the settings as they change.

The type of a field cannot change once an entry holds a value. **Remove**, in the menu of a field, stops it being filled in: entries keep what they hold, and **Use again** brings the field back. A field that no entry holds is deleted. A logbook is deleted only while it has no entries.

**Budget** names the field and the attribute it is compared with. Both have to be of the same kind, such as a length of time with a length of time. An attribute that is in use already is connected as it is, with the values it holds. **Send a notification at** chooses the percentages at which people are told, 80% and 100% to begin with, or none.
