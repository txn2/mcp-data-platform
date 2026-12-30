---
description: "Logs, budgets and reports: recording time, expenses or anything else on a project, an epic or a work item, comparing it with a budget, and adding it up in a report."
---

# Logs and reports

A **log** holds what people record again and again on a project, an epic or a work item, such as hours worked, expenses, or visits to a site. An administrator defines each log and the fields its entries have. Every entry also has a day, a person and an optional note.

Without a log there is nothing of this in the portal: no Log button, no Reports and no My entries.

The agent commands, the routes and who sees what are in [Projects](../server/projects.md#logs).

## Recording an entry

Press **Log** on a work item, an epic or a project, in the menu of a work item in a list or on the board, or on the **Work** page, where you also choose what the entry is on. When several logs can be used there, choose one first.

The day is today and the person is you until you change them. A length of time is typed as `1h 30m`, `1.5h`, `90m` or `1:30`; a number without a unit is refused, since `2` can be two hours or two minutes. An entry is for today or an earlier day.

An entry equal to one that is there, on the same item, by the same person, on the same day and with the same values, asks **Record it again?** first.

A Member records their own entries. For somebody else, a Lead records them, or every Member where the log allows it. An archived project or item takes no entries.

## What is recorded

**Logged**, on a work item and an epic, lists the entries with the newest day first and their totals. An epic's holds the entries of its work items too, and a project's totals those of its epics, its work items and the sub-projects you can open.

Change or delete your own entries with the buttons at the end of their row; a Lead changes and deletes anyone's. In a log with a field for Leads only, a Lead moves an entry to another project. The history of an item says who recorded, changed or deleted an entry, and a change has the values before and after. **Undo** brings back a deleted entry for 10 minutes. The project's Timeline names the log and the item, and never a value or a note.

**Work > My entries** has your own entries of every project, a week at a time, with the totals of the week.

## Budgets

An administrator can connect a field of a log with an attribute, such as Hours with Budget. A project, an epic or a work item that has the attribute filled in then shows what is used of it, and what is left or by how much it is over, on its page, on the board's cards and in the lists. An epic also shows what the budgets of its work items add up to.

A budget is a guide. Entries past it are recorded like any other. What is used is worked out from the entries each time, so an item moved to another epic counts there at once. An amount of money is compared with entries in the budget's own currency, and entries in another are left out.

Where the attribute is for Leads only, nobody else is shown the budget, what is used of it or that it is over.

## Reports

**Reports** in a project adds up its entries and those of its sub-projects. **Reports** on the Work page takes every project you can open. Choose:

- **Log**, and **Show**: a field that adds up, or the number of entries;
- **Rows** and **Columns**: the person, project, epic, work item or month, a choice or yes or no field of the log, or a choice, yes or no, text or person attribute of what the entries are on. An attribute the work item does not have filled in is taken from its epic, and then from its project;
- **Dates**: this week, this month, last month or all time;
- **Project**, on the Work page.

Select a figure to read the entries it counts. Amounts in several currencies are never added up: one currency is shown at a time.

**Copy link** gives someone the same report. They see their own figures: only what they can open is counted. A field for Leads only can be shown by those who lead every project in the report.

**Download CSV** has one line for each entry, with the day, the person, the project, the item, each field and the note. A length of time has two columns, as it is written and in minutes, and an amount one for the number and one for the currency, so a spreadsheet can add them up. A text that begins with `=`, `+`, `-` or `@` is written as text and not run as a formula.

## Logs of a project

A log is on **All projects** or **Selected by a Lead**. For the second, a Lead turns it on under **Details > Logs**, and sub-projects follow unless a Lead there changes it. Turning a log off stops new entries. What was recorded stays, is shown and is counted.

Deleting a project deletes its entries. The question before it says what is recorded there and has **Download CSV**.

## Defining logs

Administrators define logs in **Admin > Settings > Logs**. **New log** asks for a name, the fields, what it is recorded on, the projects it is in and who can record for others. A field has a type, such as a length of time, an amount, a number, a choice or yes or no, and can be required, or visible to Leads only. Lengths of time, amounts and numbers add up. The entry form is shown beside the settings as they change.

The type of a field cannot change once an entry holds a value. **Remove**, in the menu of a field, stops it being filled in: entries keep what they hold, and **Use again** brings the field back. A field that no entry holds is deleted. A log is deleted only while it has no entries.

**Budget** names the field and the attribute it is compared with. Both have to be of the same kind, such as a length of time with a length of time. An attribute that is in use already is connected as it is, with the values it holds.
