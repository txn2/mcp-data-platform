---
description: "Personas in the portal: the list, comparing two, and one persona with its people, instructions, tools and connections, API operations and portal access, each saying who gains and who loses before it is saved."
---

# Personas

A persona says what a group of people and their assistants can use. **Admin > Personas** lists every persona with how many people have it, the roles that give it, how many tools and connections it can use, and when it was changed. "Who can use `trino_query`?" is the filter **Tool**, and the filter **Connection** does the same for a connection.

![Personas](../images/screenshots/light/admin-admin-personas-light.webp#only-light)![Personas](../images/screenshots/dark/admin-admin-personas-dark.webp#only-dark)

**New persona** starts empty, or with the rules and texts of another one. Roles are not taken over. **Make a copy** in the menu of a row does the same with that row. **Compare with…**, or two selected rows and **Compare**, shows two personas side by side, at first only where they differ.

If a deleted persona had the same ID, the form shows who still has it and what it could use: the new persona gets all of that immediately. Choose another ID to avoid this.

![New persona](../images/screenshots/light/admin-admin-persona-create-light.webp#only-light)![New persona](../images/screenshots/dark/admin-admin-persona-create-dark.webp#only-dark)

## One persona

| Tab | What it holds |
|---|---|
| Overview | Name, description, type (internal people, external people or a program), the roles that assign it, its priority, and where else it is used |
| People | Who has it and why: through a role, or added individually, by whom and when. For a program, its API keys |
| Instructions | The two texts that assistants read, **Description** and **Agent Instructions**, each added to the platform's text or replacing it |
| Tools and connections | Which tools assistants can use, and on which connections |
| API operations | What assistants can call on each API and GraphQL connection |
| Portal | What the people can see and do in the portal, with a summary of all permissions of the persona |

Before a change is saved, the page shows its effect: who gets or loses the persona, which tools, connections and operations are gained or lost, and for up to how many people. The form that adds people marks those who were already added individually. A change that would leave no administrator cannot be saved. If someone else saved the persona in the meantime, nothing is overwritten: the page shows both values and asks which to keep.

**Tools and connections** are in groups, with how many of each group can be used. Beside each tool is the rule that applies, for example "Allowed by `trino_*`", and three choices, **Allow**, **No rule** and **Deny**, which write a rule for that one name. A rule that denies wins over every rule that allows. **Patterns** lists the rules that cover several names, each with the tools it matches now. **Use a template…** replaces the rules for tools with all tools, read-only, read and create, or none. No template makes anyone an administrator; only the administrator persona does.

**API operations** has one setting for each API: **Everything**, **Read-only**, or **Custom rules**. Without rules, all operations are allowed. With rules, only the allowed operations are available, and a rule that denies always wins. The operations can be searched, and each can be allowed or denied individually. The page shows a note when the persona cannot use the tools that make the calls.

![API operations of a persona](../images/screenshots/light/admin-admin-persona-api-routes-light.webp#only-light)![API operations of a persona](../images/screenshots/dark/admin-admin-persona-api-routes-dark.webp#only-dark)

**Portal** sets one access level for each section of the portal, and says when assistants can still do the same with a tool. **Permissions**, beside the settings, shows what is added and removed by unsaved changes. **Used in other places** lists where the persona is used: secrets, automations, prompts, shares, webhooks, endpoints and API keys.

![Permissions of a persona](../images/screenshots/light/admin-admin-persona-summary-light.webp#only-light)![Permissions of a persona](../images/screenshots/dark/admin-admin-persona-summary-dark.webp#only-dark)

An external persona has no tools and only the portal sections that are available to external people. Its other settings are kept, and apply if it is made internal again. **Resources** lets its people read their own folder, or also add files to it. Administrators have access to all portal sections, so none can be turned off for them.

![External persona](../images/screenshots/light/admin-admin-persona-external-light.webp#only-light)![External persona](../images/screenshots/dark/admin-admin-persona-external-dark.webp#only-dark)

**Delete** first shows how many people have the persona, who of them has no other, which automations and API keys lose access, and where else it is used. A persona that is also in the configuration file is reset to the settings in the file. Neither can be undone.

![Deleting a persona](../images/screenshots/light/admin-admin-persona-delete-light.webp#only-light)![Deleting a persona](../images/screenshots/dark/admin-admin-persona-delete-dark.webp#only-dark)

Leaving with unsaved changes asks for confirmation: for another page, with browser Back, or when the tab is closed or reloaded (#2268, #3552).

See [Personas](../personas/overview.md) for the configuration file and [API endpoint rules](../personas/overview.md#api-endpoint-rules) for how a rule is evaluated.
