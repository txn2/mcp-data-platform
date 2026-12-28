---
description: "Prompts in the portal: finding, writing, sharing and offering them, their versions, and the page for administrators."
---

# Prompts

A prompt is a task you wrote down once: your AI assistant runs it by its name. **My prompts** has the prompts you own and the ones shared with you, with who shared each. **Library** has the approved prompts for everyone and for your personas.

![Prompts](../images/screenshots/light/user-prompts-light.webp#only-light)![Prompts](../images/screenshots/dark/user-prompts-dark.webp#only-dark)

Both lists are in the groups of their **collections**, or in one list. The search looks through all prompts you can open, by what you mean and not only by the words you type. The filters are collection, status, owner, who it is for, how much it is used, project, tag and attributes, and what you chose stays in the address. **Copy run instruction** is in the menu of each row.

**Prompts** on [Home](home.md) lists the ones you can use now, the most used first (#3665). It leaves out prompts that are turned off, outdated or replaced, and your own while they wait for an administrator (`usable=true` on `GET /api/v1/portal/prompts/list`). Without an audit log nothing counts the runs, and the prompts are then in the order of their last change.

![Prompt library](../images/screenshots/light/user-prompts-library-light.webp#only-light)![Prompt library](../images/screenshots/dark/user-prompts-library-dark.webp#only-dark)

The **Collections** tab makes, changes and deletes collections. Anyone can make one; only the person who made it or an administrator can change or delete it. Deleting a collection keeps its prompts, which are then in no collection.

![Collections](../images/screenshots/light/user-prompt-collections-light.webp#only-light)![Collections](../images/screenshots/dark/user-prompt-collections-dark.webp#only-dark)

## Writing a prompt

**New prompt** opens a page with the name, a description, the text, and beside it the collection, tags, category and files. Something that is different each time, such as a district, is a value: write `{{district}}` in the text, or press **Insert value…**. The page lists the values it finds in the text as you write, each with what to give and whether it is needed, and **Preview** shows the text with its values marked. A word in single braces, such as `{district}`, stays as it is; the page offers to make it a value. What you typed stays in your browser until it is saved.

![New prompt](../images/screenshots/light/user-prompt-create-light.webp#only-light)![New prompt](../images/screenshots/dark/user-prompt-create-dark.webp#only-dark)

## The page of a prompt

![A prompt](../images/screenshots/light/user-prompt-view-light.webp#only-light)![A prompt](../images/screenshots/dark/user-prompt-view-dark.webp#only-dark)

**Run in a chat** has a field for each value and a sentence to copy into the chat with your assistant. Below it are the text, the files each assistant gets with it, the versions, and beside it who owns it, who it is for and how often it runs.

| Status | What it means |
|---|---|
| **Draft** | Only you use it, and the people you shared it with. |
| **Approved** | The people it is for can use it. |
| **Outdated** | It should not be used any more. The page names the prompt that replaces it, where there is one. |

A prompt can also be turned off, and wait for a review.

## Versions

Each saved text is a version, with who wrote it, when, and who approved it. **Compare** shows what changed between a version and the one in use, and an older text can be used again. A new text for a prompt that others use waits for approval: they keep the approved one until then.

![A prompt of the library with its versions](../images/screenshots/light/user-prompt-view-library-light.webp#only-light)![A prompt of the library with its versions](../images/screenshots/dark/user-prompt-view-library-dark.webp#only-dark)

![Two versions compared](../images/screenshots/light/user-prompt-version-diff-light.webp#only-light)![Two versions compared](../images/screenshots/dark/user-prompt-version-diff-dark.webp#only-dark)

Everyone who can open a prompt sees its versions. A text that waits for approval shows only who wrote it and when, and a refused one shows only to administrators. A prompt that somebody shared with you shows only its text in use.

## Attributes

A prompt holds [attributes](../server/attributes.md), set in the **Attributes** card on its page or with `manage_prompt update` (#3157): by the owner on a personal prompt, and by administrators on any. They are no part of a version, so setting them starts no review.

## Sharing a prompt

**Share…** on the page of your prompt gives it to a person by name or email address. They find it under **My prompts**, with your name, and their assistant can run it. It needs no approval, and you can take it back in the same place. **Save a copy as an asset** in the menu saves the text as a separate asset.

## Offering it to others

**Make available to others…** asks an administrator to offer your prompt to people with a certain persona, or to everyone. You can add a message, and take the request back. Until it is answered, the prompt stays yours alone. The answer comes to your Inbox, with the reason when it is refused.

## For administrators

**Admin > Prompts** has the prompts of all people. **Requests** has what waits for an answer, oldest first: open one to read its text, what is new in it and the message, then approve it or refuse it with a reason. When somebody saved another text while you were reading, nothing is decided: the page shows what is new, and you decide again. The same holds when you approve a draft, give one to others or use an outdated prompt again: its text is shown first. **Owner is no longer active** has the prompts whose owner no longer has an account; **Change owner…** gives them a new one. An administrator can also write a prompt for everyone or for a persona, turn one off, and replace an outdated one with another. Several prompts can be changed at once; drafts and prompts that only their owner has are given to others one at a time, after you read them.

## Personal naming and scope prefixes

Personal prompt names are unique per owner, so two users can each have a prompt named `report` without colliding. When prompts are served to an AI agent over MCP, names are prefixed by scope so they never clash across users or personas:

- Personal prompts appear as `personal-<name>` (for example, `personal-report`)
- Persona prompts appear as `<persona>-<name>` (one entry per persona you belong to, for example `analyst-report`)
- Global prompts appear as `global-<name>`
- Prompts shared with you appear as `shared-<name>`

These prefixes are computed at serve time; the stored name stays bare. To make a personal prompt visible at the persona or global scope, rename it if a prompt with that name already exists at the target scope.

You never need to type these names. Ask your agent to run a prompt by whatever handle you know: its name, its display name ("run the Daily Sales Report"), or a description of it. The agent resolves it against the prompt library with the `manage_prompt` `use` command.

