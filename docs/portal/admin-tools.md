---
description: "The admin Tools page: every tool, what assistants are told about it, a way to try it, its activity, and who may use it."
---

# Tools

Assistants use the tools of the platform and of the MCP servers connected to it to do their work. The list has all of them, hidden ones too, with their name for assistants, whether they are shown, what they can do (**Only reads**, **Adds**, **Can change or delete**), the calls and failed calls of the last 24 hours, and how many personas may use them. **List**, **By kind** and **By connection** arrange it. The filters are **Status**, **What it can do**, **Kind**, **Connection**, **Persona that may use it** and **Calls**. Chosen tools can be hidden or shown together.

A tool has a page of its own.

## Overview

![Tools Overview](../images/screenshots/light/admin-admin-tools-overview-light.webp#only-light)![Tools Overview](../images/screenshots/dark/admin-admin-tools-overview-dark.webp#only-dark)

**What assistants are told** is the tool's description. **Edit** replaces it here, **See what was changed** compares it with the original, and **Use the original** goes back. Assistants read the new text when they next ask for the list of tools; no restart is needed. **Arguments** lists what the tool takes, with those that the platform adds. **Who may use it** has the personas that may and may not.

## Try it

![Tools Try it](../images/screenshots/light/admin-admin-tools-tryit-light.webp#only-light)![Tools Try it](../images/screenshots/dark/admin-admin-tools-tryit-dark.webp#only-dark)

Runs the tool for real, with the values of a form made from its arguments, or written as JSON.

- **A tool that can change or delete something asks first**, and says what is sent, where and with whose access. A tool that adds data, or does not say what it does, says so above the button.
- **Run as** chooses a persona, to see what its people would get. The run then has the tools and connections of that persona and none of your administrator rights, and the call is recorded with your name and the persona. Your projects, assets, memories, sign-ins at a connection and your limit of calls stay yours. Not possible this way: a connection that passes on the sign-in of the person who calls, the platform's own connection, and what works with the rights of its owner whoever starts it: running, drafting or changing an automation, changing an application, changing or capturing a site, and deciding on an approval. An automation that watches the connection, or waits for a file the call saves, still runs with the rights of its owner; the answer says so.
- **The answer** says whether it worked, failed, was refused or waits for an approval, and shows rows as a table, or as JSON. **What the platform added** has the descriptions and rules from the catalog.
- **Runs of this visit** lists what you ran, with **Use these values**. It is gone when you leave the page; the calls stay in the [Events](admin-dashboard.md#events).

An event of the Dashboard opens here with its values through **Run again in "Try it"**.

## Activity

![Tools Activity](../images/screenshots/light/admin-admin-tools-activity-light.webp#only-light)![Tools Activity](../images/screenshots/dark/admin-admin-tools-activity-dark.webp#only-dark)

The calls of this tool in a chosen time, compared with the time before: how many, how many failed and why, how long they took, and the newest calls. The numbers lead to the Events, narrowed to this tool (#3551).

## Enrichment

![Tools Enrichment](../images/screenshots/light/admin-admin-tools-enrichment-light.webp#only-light)![Tools Enrichment](../images/screenshots/dark/admin-admin-tools-enrichment-dark.webp#only-dark)

Shown for a tool of a connected MCP server. It lists the rules that add your own data to the tool's answers: what each adds, when, and under which name. A rule can be turned on and off here. Its name opens it at the connection, where it is changed.

## Visibility

![Tools Visibility](../images/screenshots/light/admin-admin-tools-visibility-light.webp#only-light)![Tools Visibility](../images/screenshots/dark/admin-admin-tools-visibility-dark.webp#only-dark)

**Do assistants see it?** says whether assistants are told that the tool exists, and hides or shows it. Hiding does not block a tool: an assistant that knows the name can still use it, if its persona allows it. A tool that a rule such as `*_delete` hides names the rule and the other tools it hides, and links to the rules, which are changed on the Tools page.

**Who may use it** has every persona, whether it may use the tool, the rule that decides, and how many people have it. A persona's name opens it, to change its rules.
