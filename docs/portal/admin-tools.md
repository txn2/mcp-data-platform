---
description: "The admin Tools page: every tool, its description for assistants, a way to try it, its activity, and who can use it."
---

# Tools

Assistants use the tools of the platform and of the MCP servers connected to it to do their work. The list has all of them, hidden ones too, with their name for assistants, their status, their effect (**Read-only**, **Adds**, **Can change or delete**), the calls and failed calls of the last 24 hours, and how many personas can use them. **List**, **By type** and **By connection** arrange it. The filters are **Status**, **Effect**, **Type**, **Connection**, **Allowed persona** and **Calls**. Selected tools can be hidden or shown together.

A tool has a page of its own.

## Overview

![Tools Overview](../images/screenshots/light/admin-admin-tools-overview-light.webp#only-light)![Tools Overview](../images/screenshots/dark/admin-admin-tools-overview-dark.webp#only-dark)

**Description for assistants** is the description of the tool. **Edit** replaces it here, **View changes** compares it with the original, and **Restore original…** restores it. Assistants get the new text when they next request the list of tools; no restart is needed. **Arguments** lists the arguments of the tool, including those that the platform adds. **Access by persona** lists the personas with and without access.

## Try it

![Tools Try it](../images/screenshots/light/admin-admin-tools-tryit-light.webp#only-light)![Tools Try it](../images/screenshots/dark/admin-admin-tools-tryit-dark.webp#only-dark)

Runs the tool for real, with the values of a form made from its arguments, or written as JSON.

- **A tool that can change or delete data asks for confirmation**, and shows what is sent, where and with whose permissions. For a tool that adds data, or does not state what it does, a note is shown above the button.
- **Run as** selects a persona, to see the result with its permissions. The run then uses the tools and connections of that persona, without your administrator permissions, and the call is recorded with your name and the persona. Your projects, assets, memories, sign-ins to connections and your call limit still apply. Not available in this mode: connections that use the sign-in of the caller, the platform's own connection, and everything that runs with the permissions of its owner: running, drafting or changing an automation, changing an application, changing or capturing a site, and deciding on an approval. An automation that watches the connection, or waits for a file the call saves, still runs with the permissions of its owner; the result says so.
- **Result** shows whether the call was successful, failed, was rejected or is waiting for approval, and shows rows as a table, or as JSON. **Added by the platform** has the descriptions and rules from the catalog.
- **Recent runs** lists your runs, with **Use these values**. The list is cleared when you leave the page; the calls stay in the [Events](admin-dashboard.md#events).

**Open in "Try it"** on an event of the Dashboard opens this page with its values.

## Activity

![Tools Activity](../images/screenshots/light/admin-admin-tools-activity-light.webp#only-light)![Tools Activity](../images/screenshots/dark/admin-admin-tools-activity-dark.webp#only-dark)

The calls of this tool in the selected time, compared with the previous period: the number, the failures and their reasons, the duration, and the latest calls. The numbers link to the Events of this tool (#3551).

## Enrichment

![Tools Enrichment](../images/screenshots/light/admin-admin-tools-enrichment-light.webp#only-light)![Tools Enrichment](../images/screenshots/dark/admin-admin-tools-enrichment-dark.webp#only-dark)

Shown for a tool of a connected MCP server. It lists the rules that add your own data to the responses of the tool: what each adds, when, and under which name. A rule can be turned on and off here. Its name opens it on the page of the connection, where it can be edited.

## Visibility

![Tools Visibility](../images/screenshots/light/admin-admin-tools-visibility-light.webp#only-light)![Tools Visibility](../images/screenshots/dark/admin-admin-tools-visibility-dark.webp#only-dark)

**Visibility for assistants** shows whether the tool is in the list that assistants get, and hides or shows it. Hiding does not block a tool: an assistant that knows the name can still use it, if its persona allows it. If a rule such as `*_delete` hides the tool, the page shows the rule and the other tools it hides, and links to the rules, which are edited on the Tools page.

**Access by persona** lists every persona, whether it can use the tool, the rule that applies, and how many people have it. A persona's name opens it, to edit its rules.
