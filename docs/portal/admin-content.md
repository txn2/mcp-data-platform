---
description: "Administering the portal's content: assets, collections, resources, prompts, and automations (scripts) across every owner."
---

# Content

The same content surfaces the user portal carries, across every owner rather than only your own.

## Assets (Admin)

**Admin > Assets** lists the assets of everyone, with the same search, filters, columns and views as [Assets](assets.md), and with the owner of each. **Owner is no longer active** shows the ones whose owner is no longer there; the menu of a row changes the owner.

![Admin Assets](../images/screenshots/light/admin-admin-assets-light.webp#only-light)![Admin Assets](../images/screenshots/dark/admin-admin-assets-dark.webp#only-dark)

An asset opens on the same page its owner sees, which says whose it is:

![Admin Asset Detail](../images/screenshots/light/admin-admin-asset-detail-light.webp#only-light)![Admin Asset Detail](../images/screenshots/dark/admin-admin-asset-detail-dark.webp#only-dark)

An administrator can share an asset of someone else. This matters most for content a program made: an agent session signed in with an API key owns its assets under an identity like `<key name>@apikey.local`, which nobody can sign in as, so only an administrator can hand such an asset to the person who needs it. The same holds for collections and personal prompts: an administrator can share one, read whom it is shared with, and take a share back. A share names the administrator who made it, in the audit log too.

## Tags (Admin)

**Admin > Tags** lists every tag on every live asset in the deployment with how many assets carry it, most carried first (#2508). Tags are compared without regard to case: `Finance` and `finance` are one row, shown in the spelling most assets use, and **Written as** lists each spelling with its own count. **Looks like** names a tag that may be the same one. The search narrows the list.

**Rename…** writes a new name in place of the tag, in every spelling, on every asset that has it; when the new name is a tag already, the form says so and both become one. **Merge with…** writes one tag in place of several. Each asset keeps the order of its tags and has the resulting tag once. Deleted assets are changed too, so restoring one does not bring an old spelling back, and each changed asset is embedded again for search. Both are recorded in the audit log (`admin_tags_rename`, `admin_tags_merge`, with the tags and how many assets changed).

The routes are `GET /api/v1/admin/tags` (`q`, `limit`, `offset`), `POST /api/v1/admin/tags/rename` (`from`, `to`) and `POST /api/v1/admin/tags/merge` (`from` as a list, `into`), behind the admin API's authentication.

## Collections (Admin)

**Admin > Collections** lists the collections of everyone, with the owner of each. Search matches name, description and owner: the name, or the address before the @, and the whole address when an @ is typed.

![Admin Collections](../images/screenshots/light/admin-admin-collections-light.webp#only-light)![Admin Collections](../images/screenshots/dark/admin-admin-collections-dark.webp#only-dark)

A collection opens on the page its owner sees, with the owner named. Its assets open in this section too, so reading a collection never depends on owning what is in it. An administrator can share it, correct its name and description, and move it to Trash, which leaves its assets where they are:

![Admin Collection Detail](../images/screenshots/light/admin-admin-collection-detail-light.webp#only-light)![Admin Collection Detail](../images/screenshots/dark/admin-admin-collection-detail-dark.webp#only-dark)

![Admin Collection Details Form](../images/screenshots/light/admin-admin-collection-edit-light.webp#only-light)![Admin Collection Details Form](../images/screenshots/dark/admin-admin-collection-edit-dark.webp#only-dark)

## Resources (Admin)

**Admin > Resources** is the [Resources](resources.md) page over every library of the deployment.

![Admin Resources](../images/screenshots/light/admin-admin-resources-light.webp#only-light)![Admin Resources](../images/screenshots/dark/admin-admin-resources-dark.webp#only-dark)

What it adds:

- **Every persona** as a library, whether or not the administrator belongs to it
- **Personal libraries**: one folder per person who has files, named by their address and read when it is opened (`GET /api/v1/resources/people`, platform administrators only). It is how an administrator reads, moves and deletes another person's files.
- **Last opened** as a column, so that files nobody reads can be found
- **Upload** into any library, Global and a person's folder included
- **Move to…** any persona, Global, or the folder of a person. See [Moving a resource to another library](resources.md#moving-a-resource-to-another-library).

Opening a file shows it at `/admin/resources/{id}`, the same page the reader's section serves at `/resources/{id}`.

## Prompts (Admin)

**Admin > Prompts** lists the prompts of all people, with the owner of each, who each is for and how often it runs. The parts over the list are all prompts, **Requests** and **Owner is no longer active**.

![Admin Prompts](../images/screenshots/light/admin-admin-prompts-light.webp#only-light)![Admin Prompts](../images/screenshots/dark/admin-admin-prompts-dark.webp#only-dark)

**Requests** has what waits for an answer, oldest first: a prompt somebody offered to others, or a new text of a prompt of the library. A request opens beside the list with its message, the text, what the new text changes, the values and the files. **Approve** puts it in the library; a refusal needs a reason, which its owner reads. An answer goes with the text that was read: when somebody saved another one meanwhile, nothing is decided, the page shows what is new, and the administrator decides again. A name that the library has already has to be changed before the request can be approved.

**Owner is no longer active** lists the prompts whose owner can no longer sign in, to be given to somebody else.

The menu of a row, and the bar over several chosen prompts, change the owner, who can use it and its collection, turn it off and on, mark it as outdated, put another prompt in its place, and delete it. **New prompt** and the page of a prompt are the ones everybody has ([Prompts](prompts.md)), with **Owner** and who can use it beside them. A prompt an administrator writes for others is approved by saving it.

![New Prompt](../images/screenshots/light/admin-admin-prompt-create-light.webp#only-light)![New Prompt](../images/screenshots/dark/admin-admin-prompt-create-dark.webp#only-dark)

## Automations (Admin)

**Admin > Automations** (`/portal/admin/automations`) has the pages of [Automations](scripts.md) for every automation on the platform, and two more tabs: **Endpoints** and **Handlers**. An administrator can do on each automation what its owner can. A saved script runs with the roles its author held at the save, so nothing here approves a version; see [Managed Scripts: Security Model](../scripts/security.md).

![Admin Automations](../images/screenshots/light/admin-admin-scripts-light.webp#only-light)![Admin Automations](../images/screenshots/dark/admin-admin-scripts-dark.webp#only-dark)

An automation whose owner is **Nobody** was made by a program that has no address, and only administrators can change it.

### One automation

The page is the one its owner opens.

![One script](../images/screenshots/light/admin-admin-script-detail-light.webp#only-light)![One script](../images/screenshots/dark/admin-admin-script-detail-dark.webp#only-dark)

An administrator also gives an automation to another owner, on **Access**, and adds an endpoint that is not a form, a webhook, a policy, a transform or a watch. The owner of an application adds an endpoint for signed-in people while only its first environment runs the automation.

![Transferring a script](../images/screenshots/light/admin-admin-script-owner-light.webp#only-light)![Transferring a script](../images/screenshots/dark/admin-admin-script-owner-dark.webp#only-dark)

The new owner is chosen from the people who have signed in at least once: an address nobody has signed in with cannot open the portal, so an automation given to one would be seen by administrators only. The change is saved as a new version whose author is the administrator, and from then on a run has the roles of that administrator. It is refused when the new owner has an automation of the same name, and it is in the audit log as `script_transfer_owner` with both owners.

### Schedules

The timeline and the list of all schedules on the platform. See [Seeing every schedule at once](../scripts/running.md#seeing-every-schedule-at-once).

![Script schedules](../images/screenshots/light/admin-admin-script-schedules-light.webp#only-light)![Script schedules](../images/screenshots/dark/admin-admin-script-schedules-dark.webp#only-dark)

### Runs

Every run on the platform, with search and filters, as a list or as charts.

![Script runs](../images/screenshots/light/admin-admin-script-runs-light.webp#only-light)![Script runs](../images/screenshots/dark/admin-admin-script-runs-dark.webp#only-dark)

The charts compare a time with the one before it: how many runs there were and how many failed, the usual and the longest time, what runs now and what waits to start, the automations that failed most often, ran most and took longest, and **Missed runs**, the planned runs that did not start. After an interruption only the latest planned run starts; the earlier ones are counted here. Every figure opens the runs it counts. They come from the platform's own records (`GET /api/v1/admin/scripts/runs/numbers`) and need no metrics backend; the same facts are metrics as well, see [Observability](../server/observability.md).

### Endpoints

Every address where an automation answers, with its requests, failures and refusals of the last 24 hours or 7 days. See [Every endpoint on one page](../scripts/endpoints.md#every-endpoint-on-one-page).

### Handlers

Every handler of every automation, with what is wrong with those that cannot start theirs. See [Handlers](../scripts/handlers.md).
