---
description: "Personas in the portal: the list, comparing two, and one persona with its people, instructions, tools and connections, API operations and portal access, each saying who gains and who loses before it is saved."
---

# Personas

A persona says what a group of people and their assistants can use. **Admin > Personas** lists every persona with how many people have it, the roles that give it, how many tools and connections it can use, and when it was changed. "Who can use `trino_query`?" is the filter **Can use the tool**, and **Can reach the connection** asks the same of a connection.

![Personas](../images/screenshots/light/admin-admin-personas-light.webp#only-light)![Personas](../images/screenshots/dark/admin-admin-personas-dark.webp#only-dark)

**New persona** starts empty, or with the rules and texts of another one. Roles are not taken over. **Make a copy** in the menu of a row does the same with that row. **Compare with…**, or two selected rows and **Compare**, shows two personas side by side, at first only where they differ.

If a deleted persona had the same short name, the form says who still has it and what was given to it: the new persona gets all of that at once. Choose another short name if that is not wanted.

![New persona](../images/screenshots/light/admin-admin-persona-create-light.webp#only-light)![New persona](../images/screenshots/dark/admin-admin-persona-create-dark.webp#only-dark)

## One persona

| Tab | What it holds |
|---|---|
| Overview | Name, description, whom it is for (internal people, external people or a program), the roles that give it, its place in the order, and what else names it |
| People | Who has it and why: by a role, or added by hand, by whom and when. For a program, its API keys |
| Instructions | The two texts that assistants read, **Description** and **Agent Instructions**, each added to the platform's text or used instead of it |
| Tools and connections | Which tools assistants can use, and on which connections |
| API operations | What assistants can call on each API and GraphQL connection |
| Portal | What the people see and do in the portal, with a summary of everything the persona allows |

Before a change is saved the page says what it does: who gets or loses the persona, which tools, connections and operations are gained or lost, and for up to how many people. It names the first of them, and says how many more there are. The form that adds people marks those who were added by hand already. A change that would leave nobody as an administrator cannot be saved. When somebody else saved the persona in the meantime, nothing is overwritten: the page shows both values and asks which to keep.

**Tools and connections** are in groups, with how many of each group can be used. Beside each tool stands what decides about it, for example "Allowed by `trino_*`", and three choices, **Allow**, **No rule** and **Deny**, which write a rule for that one name. A rule that denies wins over every rule that allows. **Patterns** lists the rules that cover several names, each with what it covers now. **Start from…** replaces the rules for tools by every tool, only reading, reading and making new things, or nothing. None of these makes anyone an administrator, which only the administrator persona does.

**API operations** gives each API one choice: **Everything**, **Only reading**, or **By rules**. An API without a rule is open. With a rule, only what a rule allows is open, and a rule that denies always wins. The operations can be searched, and each can be allowed or denied by itself. The page says so when the persona may not use the tools that make the calls.

![API operations of a persona](../images/screenshots/light/admin-admin-persona-api-routes-light.webp#only-light)![API operations of a persona](../images/screenshots/dark/admin-admin-persona-api-routes-dark.webp#only-dark)

**Portal** sets one level for each part of the portal, with a sentence on what it lets people do, and says when their assistants can still do it with a tool. **What the persona allows** stands beside the settings and shows what is new and what is no longer there while a change is not saved. **Set in other places** lists what names the persona: secrets, automations, prompts, shares, webhooks, endpoints and API keys.

![What a persona allows](../images/screenshots/light/admin-admin-persona-summary-light.webp#only-light)![What a persona allows](../images/screenshots/dark/admin-admin-persona-summary-dark.webp#only-dark)

An external persona has no tools and only the parts of the portal that can be given to external people. Its other choices are kept, and count if it is made internal again. **Resources** lets its people read their own folder, or also add files to it. Administrators have every part of the portal, so nothing can be switched off there.

![External persona](../images/screenshots/light/admin-admin-persona-external-light.webp#only-light)![External persona](../images/screenshots/dark/admin-admin-persona-external-dark.webp#only-dark)

**Delete** says first how many people have the persona, who of them has no other, which automations and API keys lose its access, and what still names it. A persona that the configuration file has too goes back to what the file says. Neither can be undone.

![Deleting a persona](../images/screenshots/light/admin-admin-persona-delete-light.webp#only-light)![Deleting a persona](../images/screenshots/dark/admin-admin-persona-delete-dark.webp#only-dark)

Leaving with changes that are not saved asks first: for another page, with browser Back, or when the tab is closed or reloaded (#2268, #3552).

See [Personas](../personas/overview.md) for the configuration file and [API endpoint rules](../personas/overview.md#api-endpoint-rules) for how a rule is evaluated.
