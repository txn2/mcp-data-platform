---
description: "The Inbox: what is waiting on you, the feedback you take part in, and everything you were told."
---

# Inbox

The section is **Inbox**: one place for everything addressed to you (#2907). Every
signed-in person reaches it, and it opens on **Waiting for you**. Its tabs are:

| Tab | What it lists |
|-----|---------------|
| **Waiting for you** | Everything that waits on you by name, newest first, each acted on where it is listed. Its count is on the tab and on Home. What anyone of a group can answer is listed below it. |
| **Recent** | The latest activity on threads you can open: on assets, collections, prompts and knowledge pages, and the [topics](discussions.md) of your projects. |
| **General** | The General (standalone) channel's threads. |
| **Notifications** | Everything you were told, emailed or not, with an unread count. |
| **Timeline** | What you were told by type and time, and your own work and dates ahead. See [Timeline](#timeline). |

The number on **Inbox** in the bar is what waits for you (#3600). Your work items are on the [Work](projects-work.md#the-work-of-every-project) page, which has a number of its own (#3709); an old link to My work in the Inbox opens it.

Recent, General and new feedback need your persona's portal Feedback area. A
persona without it still has Waiting for you (its approval and access requests)
and Notifications, and its people are sent no thread's title or id. Which kinds
of notification are also emailed is set in [Settings](../server/notifications.md#user-notification-preferences).

## Waiting for you

| Kind | When it is listed | Answered in place |
|------|-------------------|-------------------|
| **Approval** | A request that is assigned to you, such as your agent's request to make a site public. | **Preview**, then **Approve**; **Decline…** with a reason |
| **Access request** | Someone asked for access to an item you own, to look at it or to change it. See [Requesting access](assets.md#requesting-access). | **Allow viewing**, **Allow editing**, **Decline…** with a reason if you give one |
| **Feedback** | An open thread needing resolution on what you own or edit, or a General thread when the General feedback list reaches you. | **Answer**, **Mark as resolved**, or ask the author whether it is fixed |
| **Mention** | A message names you and you have not read it. | **Answer**, **No answer needed** |
| **Validation** | Someone asked you to confirm your feedback was resolved correctly. | **Yes, fixed**, or **No…** with what is still wrong |

### Who a request is assigned to

Being allowed to decide something does not make it yours (#3600). An approval
request is assigned to the first of these that applies:

1. the people it names as approvers;
2. the person who asked, when they can decide it themselves, such as an
   administrator whose agent asked for it;
3. the owner of the site, application, automation or file it is about, when they
   can decide it;
4. nobody in particular: the people of the persona it names, or the
   administrators.

An access request is assigned to the owner of the item, and to the administrators
only when no owner can answer it. Someone who can no longer sign in is passed over.

What is assigned to nobody in particular is in a group under the list,
**Administrator requests**, or **Requests for** and the persona. The group is
closed until you open it, says how many it holds, and is in no other number.
When it is all that is left, the page says that nothing is waiting for you.

This decides who is asked and not who may decide. **Approvals** lists every
request you can decide, with who each is assigned to, and the page of a request
says "Assigned to you", with the reason, or who else it is assigned to, above the
buttons. A new request is announced to the people it is assigned to, and one for a
group to everyone in the group.

### Taking and handing over a request

A request does not have to stay with the person it is assigned to, or with nobody
(#3710). Anyone who may decide it can change that on its page and in the Inbox:

| Button | What it does |
|--------|--------------|
| **Take it** | The request is yours. The others see "Taken by" and your name. |
| **Hand to…** | It is assigned to another person who may decide it, who is notified. A message is optional, and only people who may decide the request can read it. |
| **Put back** | It is back with everyone who may decide it. Only the person who has it can put it back. |
| **Remind** and a name | The person it is assigned to is sent a reminder. A person is reminded of a request once in 24 hours, whoever asks. |

A request that you took or were handed is in your number, and in nobody else's.
None of this decides anything: everyone who may decide the request still can. When
two people take one at the same moment, one gets it and the other is told who has
it. When the person who has it can no longer decide it, because they lost the role
or can no longer sign in, it is with the group again at once.

An unanswered request reminds the people it is assigned to after 2 days, once, and
after 5 days it is also in the group, with whom it waits on and for how long. Both
are set in **Settings > Approvals**, as **Remind them after** and **Show to all
administrators after**; an empty field turns that one off. The requests that are
older than that when a release with this feature starts are reminded of then.
Nobody is reminded while the alerts of that page or notifications are off.

Each change is kept on the request, with who made it and when, and is in the audit
log as `waiting.take`, `waiting.hand`, `waiting.put_back` and `waiting.remind`,
without the message. An agent reads who has a request with `manage_approval get`
(`waits_on`, `holder_changes`) and cannot take it, hand it over or put it back.

```
GET    /api/v1/portal/waiting/{kind}/{id}/holder          who has it, and the changes
POST   /api/v1/portal/waiting/{kind}/{id}/holder          take it, or hand it to `person` with a `note`
DELETE /api/v1/portal/waiting/{kind}/{id}/holder          put it back
GET    /api/v1/portal/waiting/{kind}/{id}/holder/people   who may decide it
POST   /api/v1/portal/waiting/{kind}/{id}/holder/remind   remind the people it is assigned to
```

`kind` is `approval` or `access_request`. The other kinds are always one person's
own and answer 422. `held_by` is who had the request when the page was read: the
change answers 409, with who has it now, when that is somebody else. A caller who
cannot open the request is answered as for one that does not exist.

Insights to review are listed and counted in [Knowledge](knowledge.md), under
**Insights**, and nowhere else.

### Answering

Each entry says what it is, who asked, what it is about, why it waits for you and
since when. An answer is given in the row, and the row then says what happened
and, where the answer can be taken back, offers **Undo**. What you typed is kept
until you send it, and leaving asks first. Saying that something is fixed, and
the answer to it, can be undone for 10 minutes; the other person hears of it only
after that. When someone else answered first, the entry says so and
**Remove from this list** takes it away. Each kind is the list its own page
keeps, chosen by the check that page uses, so Waiting for you shows nothing those
pages would not; a kind that could not be read this time is named above the list
and the rest is current.

```
GET /api/v1/portal/waiting?limit=50&offset=0
```

It answers `data` (each entry's `kind`, `id`, `title`, `asked_by`, `about`,
`since`, `link`, `waits_on`, and `record`, the source's own record), `total`,
which is the one count the bar, the tab and Home show, `queues`, and
`unavailable`, the kinds that could not be read. `waits_on` says who an approval
or an access request waits on: `people` and `why` (`named`, `asked`, `owner`,
`taken`, `handed` or `queue`), with `owned` for what an owner owns, `by` and `at`
for who handed it over and when, `queue` for the group, `reminded_at`, and `days`
for how long it has waited on somebody else. `queues`
is what waits on a group, each with its `name` (`administrators` or the personas),
its own `total` and its newest entries in `data`; `total` leaves them out. A person of an external persona reaches it too, and every
source applies their areas.

`kind` keeps the entries of one kind (`approval`, `access_request`, `feedback`,
`mention` or `validation`) and leaves `total` and `kinds`, the count of
each kind, as they are. `insight`, which releases before v1.201.0 had, is accepted
and answers an empty list. Given several times, `total`, `kinds` and `unavailable`
are of those kinds alone (#3655). The **Waiting for you** widget of
[Home](home.md) reads it so, with the kinds chosen in its settings, and links to
the rest.

A link in an approval email opens the request on its own page,
`/portal/approvals/<id>`, which its approver can open whatever their portal
areas. The page says what a yes does and what a no does before the question, and
**Approve…** and **Decline…** ask once more; declining needs a reason, and an
approval cannot be undone. Approving a release, a public address, a redirect or
a change of name allows it and does not carry it out: the page says what happens
next and who does it, and the person who asked finds the button for it there. A
request already decided says who decided it, when and how.

Feedback lets the people who review your work, including subject-matter experts and stakeholders who do not use an agent, leave structured corrections and questions on the things you share with them, instead of relaying that feedback over email.

Feedback is organized into **threads**. A thread targets one asset, collection, prompt, or knowledge page, or it lives on a **standalone channel** for general feedback not tied to a single object. Each thread has a kind (comment, question, correction, rating, approval, rejection, or suggestion), a status (open, answered, resolved, won't fix, acknowledged), an optional `requires_resolution` flag, and a timeline of events (the opening message plus replies and status changes). A thread can be anchored to a specific selection within the target so a correction like "we don't use that term" stays pinned to the place it refers to, along with the version it was raised against. Standalone-channel threads are visible to every signed-in user; feedback on an asset, collection, or prompt is visible to people who can already view that object; knowledge pages are org-shared, so any signed-in user can read and add feedback on them.

Feedback you have not seen also reaches you outside the portal: an
[email notification](../server/notifications.md) when a thread event lands, and a
[session-start notice](../server/session-notices.md) on the first `platform_info` call of
an agent session, which lists the unresolved threads other people left on assets
you own.

## Timeline

The **Timeline** tab is a [project's Timeline](projects-work.md) for one person (#3598). You answer things in **Waiting for you**; here you see when they came and what is next.

- **Planned** has the epics you own, the work items assigned to you, and the [dates](../server/projects.md) of your projects, each with the name of its project.
- **Notifications** has one row for each type, with how many reached you in each piece of time. Selecting a number, or a type, lists them.
- **Coming up** and the list by day are under it, as on a project. The time shown, the search and the list view work as they do there. The filters are the type and the person.

Each notification is there once, at the time it reached you, and opens what it is about; an address of another site opens in a new tab. One about something you cannot open any more, such as an item of a project you left, is neither shown nor counted. Notifications are kept as long as in the **Notifications** tab, so the timeline goes back no further. With nothing to show, the tab says what appears in it.

The page reads these routes, each answering only for the signed-in person:

| Route | What it answers |
|-------|-----------------|
| `GET /api/v1/portal/my-timeline/table` | How many notifications of each kind reached them in each piece of `from` to `to` |
| `GET /api/v1/portal/my-timeline/lines` | The notifications themselves, the newest first, a page at a time |
| `GET /api/v1/portal/my-timeline/offered` | What the filters offer, and how far ahead something of theirs is planned |
| `GET /api/v1/portal/my-timeline/planned` | Their epics, work items and dates between `from` and `to` |

They take `kind`, `who` and `q` as a project's do, with the kinds of [notifications](../server/notifications.md).

## The feedback panel

Open the **Feedback** button in an asset, collection, prompt, or knowledge-page viewer to open the feedback panel beside the item, or under it on a screen narrower than 1024px. Nothing lies over the item while it is open, so you can keep scrolling a document or paging a deck as you write, and what you have typed stays. The arrow keys page a deck unless your cursor is in a text box. It lists the threads on that item with their kind, status, author, and activity under **Open**, **Closed** and **All**, and says how many the owner still has to close. In markdown or plain-text content (an asset, a prompt, or a knowledge page), select a passage before pressing **Add**, or press **Select a passage** in the form, to attach your feedback to it. In the Knowledge hub, each knowledge-page card shows an open-thread badge so you can see where feedback is waiting.

On a phone the panel is a sheet under the item (#2705). It opens at 60% of the screen; tap or drag its handle, or the arrow in its header, to make it fill the screen below the top bar and back again, and the size you chose stays as you move between threads. An open thread's own row replaces the panel's header, with what can be done with the thread under its **…** menu. The comments and the thread's subject scroll as one surface, and the reply box waits as a single row until you tap it, so the conversation gets most of the sheet. While you type with the on-screen keyboard open, the reply, its buttons and the last lines of the comment you are answering stay on screen.

![Asset feedback panel](../images/screenshots/light/user-asset-feedback-light.webp#only-light)![Asset feedback panel](../images/screenshots/dark/user-asset-feedback-dark.webp#only-dark)

Opening a thread shows its full timeline: each message is a card with its author's name, and each status or visibility change is a thin line between them ("Name marked Answered"). Anyone can reply; the item's owner, an editor, or an admin can change the status or delete the thread. Deleting asks first, naming the thread and how many replies go with it (#3550), and **Undo** brings it back for a short time. The status is a button in the thread's header that opens the statuses, each with a line saying what it means.

Picking a status shows a notice with **Undo**, and the line the change wrote carries the same Undo. Undo restores the previous status and removes the line, so the thread reads as if the change never happened; nobody is notified of either, and the audit log records both (`POST /api/v1/portal/threads/{id}/events/{eventID}/undo`). It is offered to the person who made the change, for 10 minutes, and only until someone else adds to the thread; after that a change is reverted by picking the earlier status, which writes a line of its own.

The reply box is one line until you click into it or reach it with the keyboard, and then stays open (#3724). It has formatting tools for the Markdown a reply is written in and a preview, and offers **Reply and resolve** to whoever may change the thread's status. What you started to write is kept while you look at something else.

![Feedback thread detail](../images/screenshots/light/user-asset-feedback-detail-light.webp#only-light)![Feedback thread detail](../images/screenshots/dark/user-asset-feedback-detail-dark.webp#only-dark)

## Internal and shared threads

A thread is **Internal** or **Shared** (#2227). An internal thread is for the organization: a person of an [external persona](../personas/overview.md#external-personas) never sees it, in a list, a count, the sign-off, or by its address, and a mention or notification of it reaches nobody external. A shared thread is seen by everyone who can open the item, external people included. New feedback is internal: **People with access**. **More options** in the form has **People with access and visitors with a link**, which makes it shared. A shared thread says that visitors with a link can see it, and the item's owner, an editor or an administrator can change it later with **Show to visitors**, which asks first, or **Hide from visitors** in the thread's **…** menu; the change is recorded on the timeline. A thread an external person opens is always shared, and an external person cannot change one.

## Sign-off

An asset or collection shared with others shows how many people have approved it where its threads are listed (#603, #2908): **Approved by N of M** in its feedback panel and on its threads in Waiting for you. M is the item's owner and the people it is shared with (a share to a persona adds no one), and N is how many of them left an Approval; each person counts once. The panel says who the count is out of. An item shared with nobody shows no badge, since its owner alone is not a sign-off. It is read from `GET /api/v1/portal/assets/{id}/signoff` and `.../collections/{id}/signoff`.

## Asking the author to validate

The item's owner, an editor, an administrator, or on a General thread a person the General feedback list reaches, can ask the person who raised a thread to confirm it was resolved correctly: **Request confirmation** in the thread's **…** menu, or in Waiting for you (#2908). The thread then waits on the author, who answers **Yes, fixed** or that it is still wrong, on the thread or in Waiting for you; saying that it is still wrong re-opens the thread. While it waits, the thread says who was asked and when. The author cannot ask themselves, and the ask is refused when the author can no longer open what the thread is about, saying to share it with them first. It is `POST /api/v1/portal/threads/{id}/validation-request`, and `manage_feedback action=request_validation` asks through the same route.

## Starting a thread

A thread is its messages, like a comment on a document (#2513). **Add** asks for the kind and the message, and no title. Wherever a thread is listed (the item's feedback panel, Recent, Waiting for you, notification emails, and the session-start notice an agent receives) it is shown by who wrote it, the first line of its first message, and the item it is on. A thread opened before titles were dropped keeps its stored title as its heading. A thread whose first message was deleted is listed by its next message with text, and one with no text at all (a rating left without words) by its kind.

The message box starts four lines high and the reply box one, and both grow with what you type up to a limit, then scroll, and take the full width of the panel. **Cmd+Enter** (macOS) or **Ctrl+Enter** sends; **Enter** starts a new line.

## Writing a message

A thread's messages are Markdown (#2214): emphasis, `code`, lists, headings, tables and links render as such, and a single line break is kept as written. Raw HTML is not rendered and a link with a script address is not followed. **Preview** above the composer shows the message as it will read, with the mentions that will be delivered as chips; **Write** goes back to editing. A notification email renders the message the same way. A picture kept on another site is not loaded until you press **Load the picture**, since loading it tells that site who read the message; an email never loads one.

The formatting tools are those of the document editor (#3731): heading, bold, italic, quote, code, link, bullet list, numbered list, task list, table, picture, diagram and divider. **Enter** in a list starts the next item and **Tab** indents it. On a page of a project a picture that is pasted, dropped or chosen goes where the cursor is and shows there in the preview and in the message; a line holds its place while it uploads. Elsewhere there is no picture button, since the discussion keeps no files. Whoever may change a message can press the boxes of a task list in it, which saves that one box and shows the message as edited; for everyone else the boxes are read only.

In a project `#` offers its work items, and the number of one, such as WEB-42, is a link to it. A pasted address of the portal becomes a link with the name of what it opens. What you did not post is kept in your browser, for you and that item, also when the page is closed (#3596).

Every message has the same menu: **Copy link** where it has an address, **Quote**, and for its author **Change** and **Delete…**. People react to it with one of six signs; nobody is notified of a reaction.

On a page of a project and in a [topic](discussions.md) of one a message takes files, kept in the project's Resources. See [Work and My work](projects-work.md).

## Mentioning a teammate

Type `@` anywhere in a feedback message or reply to address someone directly. The composer suggests people as you type and inserts the person as `@marcus.johnson(example.com)`, which reads as a name in the thread and is stored as an address so it keeps working when someone's display name changes.

![Mentioning a teammate](../images/screenshots/light/user-asset-feedback-mention-light.webp#only-light)![Mentioning a teammate](../images/screenshots/dark/user-asset-feedback-mention-dark.webp#only-dark)

The suggestions are the people who can already open the item being discussed: its owner and everyone it is shared with, directly or through a collection. Knowledge pages and the standalone channel are open to every signed-in user, so any known user may be mentioned there. This is deliberate. A mention sends the item's title and an excerpt of the comment by email, so it may only go to someone who could open the item anyway.

Whether a mention is delivered is decided by the same rule that decides who can open the item (#2512): a person who opens it through a share to their persona, an email share or a collection share can be mentioned, judged by the roles they last signed in with. A person the item is not shared with by any route is not. On an asset or a collection that includes an administrator: they can open every asset and collection and read and answer its threads there, but a mention or a reply tells them only when the item is shared with them (#3100).

You can still type an address by hand. If it belongs to someone without access, the composer says so while you are writing and the mention posts as ordinary text: it is not recorded, not rendered as a chip, and delivers nothing. Share the item with them first, then mention them.

Being mentioned is its own kind of notification, separate from Feedback, so someone who turned Feedback email off still hears when a comment names them. An unread mention is listed in Waiting for you until it is read or answered.

## Who hears about a reply

A message notifies the item's owner, the people it is shared with, and everyone the thread involves: its author, everyone who has written in it, and everyone it mentions (#2512). Nobody is told of their own message, and a person who can no longer open the item is told nothing: that is judged when the message is written and again when its email is sent. On a page of a project, its epics and work items among them, whoever follows it is told instead (#3596): the person who made it, its assignee or owner, everyone who wrote in it, and whoever chose **Follow**, without the ones who chose **Stop following**. In a [topic](discussions.md#who-is-told) of a project everyone who wrote in it is told of a reply, and a new topic is told to those who chose to be told of every one. What was said on a project's page or in a topic leaves the Inbox of a person taken off the project's team, and comes back when they are added again. A notice names a message's files, at most five, and holds nothing of what is in them. Every notification is also in the **Notifications** tab of the Inbox, with an unread count on the tab and on the Inbox in the bar, so a reply or a mention reaches people whatever happens to its email.

A status change tells the thread's author and the others in it who can still open it, with a sentence naming the change ("resolved your feedback on ..."), when its 10-minute undo window closes (#2908). The notice that the status changed says who will be told and when ("Resolved. ann@example.com and 2 other people in this thread are told at 3:10 PM."), and an undo inside the window tells nobody. A person of an external persona is never told about an internal thread.

A thread on the General (standalone) channel has no item, so no owner and nobody it is shared with. Who hears about it is the General feedback list (#2603): the people of the personas it names (everyone in the user directory whose roles map to one of them, which leaves out someone who only uses an API key), addresses it names such as a team list, and notification channels. They are told of a new post and of every reply, as an item's owner is, and they change a General thread's status, which the thread says to them (#2908); a channel gets the new post only. The email links to the thread in the Inbox (`/portal/feedback#thread-<id>`). The list can also send the author a "Your feedback was received" email, which never names the recipients and is sent only when someone was told. A new post that reaches nobody is logged as a warning. Until an administrator saves a list, it is `portal.feedback.standalone_recipients`, and with that unset the administrator persona. An administrator sets it in Admin > Settings > General feedback ([Settings](admin-settings.md#settings)), with the same field every alert has (people, personas and channels, [Who an alert tells](../server/notifications.md#who-an-alert-tells)); it is read and saved at `GET`/`PUT /api/v1/admin/settings/general-feedback` (the `general_feedback` section, its `recipients` object); `GET /api/v1/portal/feedback/general` answers only whether anyone is told. A thread on an item whose owner cannot be found (a deleted item, a page with no recorded author) falls back to the same list, each person still held to the item's access.

## Platform feedback from agents

An agent that the platform could not serve (a refusal it cannot fix, a parameter or tool it needed that does not exist, a gate that forced a workaround) can report it to whoever runs the platform with `manage_feedback` `action=report` (#2820, #2891), and so can one that found a change that would have saved it calls, tokens or a workaround, with `kind=improvement` (#2885). Such a post is not a thread: it is not listed among the Inbox's threads, and it is sent to the people, personas and notification channels an administrator names (each person finds it in their Inbox's Notifications), never to the General feedback list. It is off until an administrator turns it on through `PUT /api/v1/admin/settings/platform-feedback`. See [Platform feedback](../server/tools.md#platform-feedback).

Administrators read the posts in **Admin > Platform feedback**. **Blocked** lists what agents could not do, **Improvements** the changes they proposed. A line above each list says how many reports came in the last 7 days, how often agents were asked for one, and how many were not accepted. The list starts on **Open**; **Planned**, **Shipped**, **Declined** and **All** show the rest, and it can be narrowed by tool, persona and delivery. A note above the list says when posts were not delivered, and shows them.

A post has a page of its own: what the agent tried and what stopped it, or what it observed and proposes; the decision; the reports, with the personas and sessions they came from; and to whom it was sent, with **Send again** for a delivery that failed. The decision is **Planned**, **Shipped** (with the release it shipped in, required), **Declined** (with the reason, required) or **Open** again. An agent that posts the same thing after that is told the release or the reason instead. A task for a project can be made from a post.

**Feedback requests** shows, over the last 7, 30 or 90 days and for each persona, how often agents were asked to report (a refusal, a missing capability, a gate, a pattern in their calls) and how many posts followed. A managed script's calls are never asked. A server without a database keeps no posts, and the page says so.

## Editing and deleting a message

The author of a message can edit it or delete it from the thread (#2514). An edited message shows **edited**, which opens the text it had before. Deleting asks first, and can be undone for a short time. A deleted message shows **This comment was deleted.** in its place, so the replies after it still read in order, and its text is no longer returned anywhere: the thread, the lists, search and the notifications. Deleting the opening message of a thread nobody answered deletes the thread.

The item's owner or editor and an administrator can delete any message on it; only the author can edit one. On a page of a project, its epics and work items among them, a Lead and an administrator can delete any message (#3596). Only messages can be changed: an approval, rejection, rating, status change or validation result records a decision and is never edited or deleted. Adding a mention by editing notifies the person newly named, once.

A message has at most 20,000 characters, from the portal, the API, `manage_project` and `manage_feedback` alike (#3731; 2,000 before v1.201.1). A longer one is refused with both numbers and nothing is changed. The box counts down once fewer than 1,000 are left. Lists, notices and emails show the beginning.

Agents work on threads through the same routes: every `manage_feedback` action on a thread (list, get, create, reply, resolve, validation, edit and delete) is served by the portal's route as the calling person (#2371, #2908), so a thread an agent can read, write or resolve is one the person could in the portal, knowledge-page threads included, and a reply carries mentions and fires the same notifications. It needs the HTTP server; a stdio-only deployment answers that the HTTP API is not served. See [manage_feedback](../server/tools.md#manage_feedback).

## Turning feedback into knowledge

A correction or suggestion is only useful if it can change something. When you have **apply_knowledge** access, an unresolved correction or suggestion thread has **Send to Knowledge** in its **…** menu. Capturing it creates a pending insight from the thread (its title and first comment) that enters the review queue alongside insights captured by agents, and resolves the thread with a link to that insight. If the title and first comment together are over the 4,000-character limit for an insight, the panel shows the text in an editable field with a live count, and you shorten it before capturing; nothing is cut for you. When the server refuses a capture, the panel shows its reason. From there the normal apply_knowledge review and promote/apply pipeline takes over: once the insight is promoted to a knowledge page or applied to the catalog, the thread's knowledge chain shows the resulting change, closing the loop for both the reviewer and the person who raised the feedback. This is how feedback on any content becomes durable, reviewed knowledge rather than a dead-end comment.

The Inbox's **General** tab is the standalone channel for general feedback. The My Assets and Collections lists show an open-thread badge on items you own so you can see at a glance where feedback is waiting.

![The Inbox, open on Waiting for you](../images/screenshots/light/user-feedback-light.webp#only-light)![The Inbox, open on Waiting for you](../images/screenshots/dark/user-feedback-dark.webp#only-dark)

## Leaving feedback through a public link

When you share an asset or collection with a public link, an anonymous visitor can view it and sees a **Sign in to leave feedback** prompt. Signing in through that link, when the visitor has no prior share for the item, grants them a viewer share automatically so the item appears in their portal and they can leave feedback. An existing editor is never downgraded to a viewer by this flow.

Once they hold that share, opening the link takes them straight to the item in their portal, where the feedback panel is. The public page is still one click away from there, under **Shared page**.
