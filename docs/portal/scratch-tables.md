---
description: "Scratch tables in the portal: what is registered, whether it is current, and what to do when a follow fails."
---

# Scratch tables

A scratch table is a file that can be queried. Everyone who has its connection can read it. **Scratch tables** lists each one you may see, whichever kind of file it was made from.

![Scratch tables](../images/screenshots/light/user-scratch-tables-light.webp#only-light)![Scratch tables](../images/screenshots/dark/user-scratch-tables-dark.webp#only-dark)

Each row has the name to write in a query, the file behind the table, its state, its connection, its columns and who made it. The search finds a table by its own name, by its connection and by the name of its file. **Copy full name** and **Copy query** are in the menu of a row.

What you see follows the **connection**, which is the same boundary the query engine applies: the tables on connections your persona is granted, and every one of them if you are an administrator. A table on a connection that has since been made read-only stays in the list. The file behind a table can be one that you may not open: its name is then shown without a link.

| State | What it means |
|---|---|
| **Up to date** | The table shows the newest version of its file, and is updated with each new one. |
| **Live** | The table reads what a webhook receives. |
| **Fixed version** | The table stays on the version selected for it. |
| **Outdated** | The file has a newer version. **Update to version …** moves the table onto it. |
| **Update failed** | A new version could not be used. The table still shows the version before, and its page says why. |
| **Creating**, **Updating** | The file is being copied. The progress is shown. |
| **Creation failed** | The page of the table says why, with **Try again**. |
| **Source file deleted** | The file is no longer on the platform. |

**Needs attention** shows the tables that are older than their file, could not be updated, could not be made, or lost their file. **Created by me** shows yours.

## Making a table

**New table** asks for a file from Resources or Assets and for a connection, proposes a name, and shows the columns before anything is made. Names and types can be changed there. The same step is on the page of a file.

## One table

![One scratch table](../images/screenshots/light/user-scratch-table-detail-light.webp#only-light)![One scratch table](../images/screenshots/dark/user-scratch-table-detail-dark.webp#only-dark)

The page of a table has its first rows, a query to start with, its columns with their types, what it was made from, and the automations and prompts that use it. Those that you cannot open are only counted. A table that reads a converted copy of its file says so and why. See [Unsigned integers](../server/registered-tables.md#unsigned-integers). **Change what happens when the file changes** chooses between always having the newest version and keeping this one, and whether a new version that cannot be read is corrected first. See [Correcting the file as it follows](../server/registered-tables.md#correcting-the-file-as-it-follows).

![A table that is older than its file](../images/screenshots/light/user-scratch-table-stale-light.webp#only-light)![A table that is older than its file](../images/screenshots/dark/user-scratch-table-stale-dark.webp#only-dark)

![A table that could not be updated](../images/screenshots/light/user-scratch-table-follow-failed-light.webp#only-light)![A table that could not be updated](../images/screenshots/dark/user-scratch-table-follow-failed-dark.webp#only-dark)

**Remove table…** is there for the person who made the table and for administrators. The file stays as it is. For anyone else, the menu says who can do it.

## Leftover tables

Administrators have a second tab, **Reconcile**, which compares the list of tables with the tables that exist on a connection. See [Reconciling the scratch schema](../server/registered-tables.md#reconciling-the-scratch-schema).

See [Registered Tables](../server/registered-tables.md).
