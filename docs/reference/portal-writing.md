# Writing for the Portal

The rules for every text a person sees in the portal, on shared pages and in emails: titles, labels, buttons, help, empty states, errors, dialogs and notifications. They apply to people and to agents who write for it.

The standard is the wording of any well-known business website, such as Stripe, GitHub or Google Workspace. If a customer has to read a text twice, or a word is used in a way they have not seen elsewhere, rewrite it.

## Rules

1. **Use the usual word for a thing.** Do not invent a name or describe the thing instead of naming it.
2. **No riddles, coined phrases or personification.** Settings do not “stand”, files do not “belong”, and an alert is not “told” to anyone.
3. **Write short, active sentences** that say what happens or what to do.
4. **Leave out the reasons behind the design**, how it works inside, and how it used to be.
5. **A setting says what it changes**, for whom, and how to use it.
6. **An error says what happened and what to do next.**
7. **An empty state says what appears there and how to add it.**
8. **Say the consequence before the action**, not after it.
9. **Use the same name for the same thing everywhere**: in the menu, the page, the dialog, the email and the docs.
10. **Use the established technical term** where there is one, such as STARTTLS or DNS record, and explain it in the help text if needed.

## Examples

| Where | Do not write | Write |
|---|---|---|
| Saved views in a side pane | Views you save will stand here. | No saved views yet. Set filters, then select “Save view”. |
| Filter in Resources | Files of colleagues | Personal libraries |
| Admin > Catalog | What is left out | Excluded schemas and tables |
| Alert settings | Who is told, Told now | Recipients |
| Settings | Nobody has changed this yet. These are the usual values. | Default settings |
| Settings > Email, encryption | Protected after connecting | STARTTLS |
| Settings > Email, sender | It stands before the address | Sender name |
| Project overview | How it goes | Progress |
| Project overview | What belongs to it | Related items |
| Work item | Nobody does it | Unassigned |
| Delete dialog | Keep it | Cancel |
| Error on saving | It was not saved. Your text is still here. | Your changes could not be saved. Try again. |
| Error on loading | This table is not here. | Table not found. It may have been removed, or you do not have access to it. |
| Name field | Type a name. | Enter a name. |
| Name already used | There is one with this name. Choose another one. | A collection with this name already exists. Enter another name. |
| Two people editing | Somebody else was faster. | This page has been changed since you opened it. Reload it and try again. |
| Access | One you cannot open | You do not have access |

## Kinds of message

| Kind | What it says |
|---|---|
| Help under a field | What to enter, with an example, and what the setting changes. |
| Empty state | What appears here and how to add the first item. |
| Error | What happened and what to do. |
| No permission | Which access is missing and who can give it. |
| Confirmation dialog | The title names the item. The text says what is deleted or changed and what is kept. The button repeats the verb. |
| Risky setting | Who is affected and how, before it is turned on. |
| Set in the configuration file | Where it is set, and that it cannot be changed on this page. |
| Success | The result in a few words, with Undo if it can be undone. |

Most fields need no help text. Write it only where the label is not enough. Ask for confirmation only when something is lost or other people are affected. Otherwise do it and offer Undo.

## Buttons

A button has the same label on every page.

| Label | Use | Not |
|---|---|---|
| Delete | Moves an item to Trash or deletes it permanently. The dialog says which. | Destroy, purge |
| Remove | Removes an item from a list. The item itself is kept. | Unlink, detach, take out |
| New … | Opens the form for a new item: New project. | Add new |
| Create … | Submits that form: Create project. | Submit, OK |
| Add | Adds an existing item to a list. | Attach, register |
| Edit | Opens an item for changes. | Change it |
| Save | Saves the changes. | Apply, update |
| Discard changes | Deletes unsaved changes. | Reset, revert, throw away |
| Cancel | Closes a form or dialog without any change. | Keep it, abort, never mind |
| Close | Closes a window or panel. | Dismiss, hide |
| Turn off | Stops a feature until it is turned on again. The opposite is Turn on. | Disable, switch off |
| Pause | Stops a schedule until it is resumed. The opposite is Resume. | Suspend, snooze |
| Run | Runs an automation once, now. | Execute, trigger |
| Share | Gives other people access. | Grant |
| Revoke | Ends an access or a key permanently. | Invalidate, kill |
| Approve | Accepts a request. The opposite is Decline. | Accept, reject, refuse |
| Release | Makes a saved version the live version. | Promote, deploy, publish to |
| Restore | Restores an item from Trash or an earlier version. | Undelete, bring back |

The status labels are in one list as well, `STATUSES` in `ui/src/lib/status.ts`. Each has a shape and a word, never a color alone.

## Usual words

| Write | Not |
|---|---|
| Created by, Created on | Made by, Made |
| Type | Kind |
| Visible to | Who can open it |
| Owner, Assignee | Who it belongs to, who does it |
| No one, Unassigned, No owner | Nobody |
| Recipients, notified | Who is told, told |
| Status, Progress | How it goes, how it stands |
| Due date, Overdue | The day, late |
| Description | What it is for |
| Enter, Select | Type, choose |
| Expires | Lives until |
| Not found, no access | Not here, one you cannot open |
| The server did not respond | It did not answer |
| No longer | Any more, not there now |

## Words

A term can be selected where it first appears on a page to show its explanation. The explanations are in `ui/src/lib/glossary.ts`. A page uses `<Word>` and does not write its own.

| Word | What it is |
|---|---|
| Access key | A password that a program uses to sign in. Anyone who has the key can use it, so keep it secret. |
| API | An interface that programs use to exchange data, for example with a payment or shipping service. |
| Application | A custom tool with its own pages, such as a shift planner. |
| Approval | Permission from another person that a change needs before it is made. |
| Asset | A report, chart, page or other file created by you, an assistant or an automation. |
| Assistant | An AI program such as Claude. It has the same access as the person using it. |
| Automation | A task that runs on a schedule or when something happens. |
| Catalog | The list of all tables and columns, with their descriptions, owners and tags. |
| Collection | A group of assets that can be shared together. |
| Connection | The saved address and sign-in for another system, such as a database. |
| Domain | A web address, such as stores.example.com. |
| Endpoint | A web address that other programs call to run an automation and get the result. |
| Environment | A separate copy of a site or application, for example one for testing and one for production. |
| Epic | A large piece of work that is split into work items. |
| Handler | What starts an automation, such as a schedule, a new file version, a form or a request from another program. |
| Insight | A fact about your data that an assistant or a person suggested. After approval it is added to a page or the catalog. |
| Knowledge page | A page that documents how your business works. Assistants use it to answer questions. |
| Persona | A set of permissions that controls which tools and connections a person can use. A person can have more than one. |
| Project | A shared space for a team with work items, pages, files and other items. |
| Prompt | A saved instruction for an assistant that can be reused. |
| Reference | A link to an item in text form, such as mcp:asset:ast_7c1e. In a shared item, it also gives readers access to the linked item. |
| Release | A saved version of a site or application. You choose which release is live and can return to an earlier one. |
| Resource | An uploaded file that people and assistants can use. |
| Saved view | A saved combination of search and filters for a list. |
| Scratch table | A table created from a file, so that it can be queried together with other data. Everyone with access to its connection can read it. |
| Secret | A stored password or key that is never shown again. Automations can use it without revealing it. |
| Site | A website that is built and hosted here. |
| Tool | An action an assistant can perform, such as searching or running a query. |
| Webhook | A web address where another system sends events. |
| Work item | A task with an assignee and a status. |
