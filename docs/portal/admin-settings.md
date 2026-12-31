---
description: Deployment settings, agent instructions, the deployment description, the change log, and running the portal locally.
---

# Settings and Change Log

What the deployment says about itself, what it tells an agent, and the record of every change either produced.

## Agent instructions

Rules that assistants read at the start of a conversation. A persona can replace them with its own instructions.

![Agent instructions](../images/screenshots/light/admin-admin-agent-instructions-light.webp#only-light)![Agent instructions](../images/screenshots/dark/admin-admin-agent-instructions-dark.webp#only-dark)

The text is written as Markdown, with **Write**, **Side by side** and **Preview**. A line above it says who changed it last, or that it comes from the configuration file. **Compare with original** and **Restore original** are shown when the file has a text too.

**Text for assistants** shows what assistants read with your text: first the platform's own rules, then yours, then information about the conversation. Yours do not replace the platform's rules. **View full text** shows the complete text. **Personas with their own text** lists the personas that add to this text or replace it.

**Earlier versions** has the previous texts, which can be viewed and copied to the field; all changes are in the [Change log](#change-log). A change applies from the assistants' next conversation. If someone else saved in the meantime, the page shows their text before anything is replaced.

Every conversation reads this text, so it is bounded: the page says when it is getting long, and a text over the limit cannot be saved. See [Configuration](../server/configuration.md#the-customized-layer-is-byte-bounded) for the values, and [Knowledge](../knowledge/overview.md#the-third-sink-the-deployments-own-operating-rules) for the `apply_knowledge` sink that writes this same text from a reviewed capture.

## Description

The introduction to this platform: its purpose and the questions it can answer. Assistants read it at the start of a conversation, in the response of the first tool that they call, and it is part of the prompt `platform-overview`. The page works like the one above.

![Description](../images/screenshots/light/admin-admin-description-light.webp#only-light)![Description](../images/screenshots/dark/admin-admin-description-dark.webp#only-dark)

## Settings

The Settings page holds global platform settings, one section at a time. A
nav on the left lists the sections by topic, and each section has its own
address, so a link can open it directly:

| Group | Section | Address |
|-------|---------|---------|
| Delivery | Email | `/portal/admin/settings/email` |
| Delivery | Channels | `/portal/admin/settings/channels` |
| Delivery | General feedback | `/portal/admin/settings/general-feedback` |
| Delivery | Platform feedback | `/portal/admin/settings/platform-feedback` |
| Alerts and limits | API changes | `/portal/admin/settings/api-changes` |
| Alerts and limits | Application databases | `/portal/admin/settings/application-databases` |
| Alerts and limits | Approvals | `/portal/admin/settings/approvals-queue` |
| Alerts and limits | Connection sign-in | `/portal/admin/settings/connection-revocations` |
| Alerts and limits | Knowledge review | `/portal/admin/settings/knowledge-review` |
| Alerts and limits | Failed runs | `/portal/admin/settings/run-failures` |
| Alerts and limits | Storage | `/portal/admin/settings/storage` |
| Alerts and limits | Webhooks | `/portal/admin/settings/webhooks` |
| Content | Attributes | `/portal/admin/settings/attributes` |
| Content | Maps | `/portal/admin/settings/maps` |
| Content | Sites | `/portal/admin/settings/sites` |
| Content | Embedded content | `/portal/admin/settings/embed-hosts` |
| Content | Resources | `/portal/admin/settings/resources` |
| Endpoints | Bot protection | `/portal/admin/settings/bot-checks` |
| Deployment | Integrations | `/portal/admin/settings/integrations` |
| Deployment | Link format | `/portal/admin/settings/references` |
| Deployment | Virus scanner | `/portal/admin/settings/file-scanner` |
| Deployment | Blocked addresses | `/portal/admin/settings/refused-addresses` |
| Access | Personas | `/portal/admin/settings/personas` |
| Access | Access requests | `/portal/admin/settings/access-requests` |
| Access | Draft limits | `/portal/admin/settings/draft-limits` |

**Delivery history** is not a section: the button in **Channels** opens the
Dashboard's [Delivery history](admin-dashboard.md#delivery-history).
`/portal/admin/settings` opens on **Email**.

**Search settings** above the list looks through the names of the sections and of
their settings, and through other words people use for them: "smtp host" finds
**Server** in Email. A result opens its section and puts the cursor in the
field. The list marks a section that needs attention, such as emails that were
not sent or an alert without recipients, and one with unsaved changes. On a phone the list is above the section.

Settings has no panel of the other admin pages beside it: **Admin** in the bar
on the left opens their list over the page. The status of an alert or a mail
server, and the button that sends a test, are to the right of the form, or below
it on a narrow screen.

### Reading and saving a section

Every section works the same way.

- **Each setting shows what it changes, its value and its source.** A value from
  the configuration file is marked as such. It applies until another value is
  saved here, and **Use that** puts the configured or default value back in
  the field. Some values are set only in the configuration file: they are shown as
  text. The section says who saved it last, and when.
- **Save** saves the whole section. The changes are listed beside it. An invalid
  value has an error message under its field, and the cursor goes there.
- **A change that affects many people asks for confirmation**, with the numbers:
  the sites whose address changes, the releases that would be deleted, the people
  who lose access.
- **If someone else saved the section in the meantime**, the page shows what they
  changed, and you choose **Use my values** or **Use their values**.
- **Leaving with unsaved changes asks for confirmation**: for another section, through the bar, with the
  browser's Back (#3552) and on closing the tab. **Discard changes** can be
  undone.
- **A section that could not be loaded has no Save button**, so an unknown value is
  not overwritten (#3541). On a platform without a database the settings are
  read-only.

### Recipients

The sections under **Alerts and limits**, **General feedback** and **Platform
feedback** have one field, **Recipients** (#2909): people, personas and channels. A persona includes
everyone who has it, now or later. You can enter the address of someone without
an account; they get email only. An entry that reaches no one shows the reason: a
persona or a channel that was deleted, a channel that is turned off or lost its
connection, a person who no longer has access. A channel that is
turned off cannot be added to an alert.

**Current recipients** beside the form lists the people and channels that get the
alert now. **Send a test** sends them the alert, marked as a test, and shows which
channel rejected it. The test uses the saved settings. Each person sees an
alert in their Inbox, and by email by their own setting for its kind:
Connections for connection sign-in, Automations for failed runs, Knowledge
review and Approvals for those two, Feedback for General feedback, and Alerts
for the rest. See [Who an alert tells](../server/notifications.md#who-an-alert-tells).

### Delivery

**Email** is the mail server that sends [email
notifications](../server/notifications.md): server, port, encryption, username,
password, sender name and sender address. The password is encrypted, is never
shown again, and is used only with the server it was saved for: another server
or port asks for it again. **Send test email** sends to one person or address with
the saved settings. If the mail server does not accept it, the page shows the
reason (the server was not found, the sign-in was rejected, the sender is not
allowed, and others) and what to do; the original message of the mail server is
in the platform's log. The page also says how many emails were sent in the last 7 days
and how many were not. Footer text, legal links and Reply-To are in the
configuration file; see the [portal configuration](../server/configuration.md).

**Channels** lists the destinations a report or an alert is sent to that are not
one person: Slack, Mattermost, a webhook, or a list of email addresses. Each
says where it posts, whether that works, when it last delivered, how many
messages it sent this hour and the maximum, and what is waiting or limited.
**Add a channel** and **Edit** open a form that has only what the kind needs: a
chat asks for an API connection and the channel there, a webhook for a
connection alone, a list of emails for addresses. For a list, **Always send to
every address** (#2743) is for mailboxes outside the portal: the emails have no link to
turn them off. Otherwise the channel names the people who turned these emails
off. The menu of a channel has **Send a test**, **Turn off**, **Delivery
history** and **Delete**. A channel that is turned off can be tested. What an
alert loses with the channel is said before it is turned off or deleted.

A channel holds no credential. What authorizes a post is the named connection's,
held and encrypted there, which also decides who may send: anyone whose persona
reaches that connection. See [notification
channels](../server/notifications.md#notification-channels).

**General feedback** sets who is notified when someone posts to General feedback
in the Inbox (#2603); see [Who hears about a reply](feedback.md#who-hears-about-a-reply).
The people it reaches also change a General thread's status (#2908), and channels
get new posts but not replies. **Send a receipt to the author** is
off by default, and the receipt does not name the recipients. Until the section is
saved, the platform uses `portal.feedback.standalone_recipients`, or the
administrator persona. Without recipients, the page shows a warning, and the form
for a post says that no one is notified yet.

**Platform feedback** lets AI agents report problems and ideas about this
platform, for the personas and up to the limits chosen here; see [Platform
feedback](feedback.md).

### Alerts and limits

- **Approvals** and **Knowledge review** notify people when requests or suggestions
  are waiting: from how many, after how long, and how often to repeat the alert. An
  empty field turns that limit off. See [review queue
  alerts](../server/notifications.md#review-queue-alerts). Approvals also sets after
  how many days a person is reminded of a request that is assigned to them (2) and
  after how many it is shown to every administrator (5); see [Taking and handing over
  a request](feedback.md#taking-and-handing-over-a-request).
- **Connection sign-in** notifies more people when a connection stays signed out
  for longer than the time set here. The person who set the connection up is
  emailed immediately and does not have to be a recipient. See [connection revocation
  alerts](../server/notifications.md#connection-revocation-alerts).
- **Failed runs** notifies people in addition to the owner of an automation, who
  is always notified: at the first failed scheduled run, and when it works again. See
  [scheduled run failures](../server/notifications.md#scheduled-run-failures).
- **API changes** notifies people of a new version or a warning of an API; see [API
  change alerts](../server/api-catalogs.md#api-change-alerts).
- **Application databases**, **Storage** and **Webhooks** set the limits
  at which the recipients are warned, and show the highest value now. An empty
  limit is off. In **Webhooks**, a source can have its own limits.

### Content

**Attributes** defines the groups of details that projects and other work carry;
see [Attributes](attributes.md#defining-groups) (#3156, #3157).

**Logbooks** defines what people record on projects, epics and work items: see [Logbooks and reports](logs.md#defining-logbooks) (#3712).

**Maps** sets the street maps a map asset draws on, and the regions kept for
them. See [Maps](../server/maps.md).

**Sites** has the pages domain, the name and the addresses that domains of sites
point to, the instructions for adding a domain with a preview, the largest
release, which releases are kept, and for how long requests are counted. See
[Sites](../server/sites.md).

**Embedded content** lists the websites an HTML asset or a slide deck may show and play
media from, in the portal and on share links alike (#2069), with how many assets
show each. It starts from `portal.embeds.hosts` (by default the Wistia, YouTube
and Vimeo players). An entry that cannot be used (another scheme, a path, a bare
`*`) has an error in its row, and an empty list turns embeds off. A YouTube or
Vimeo video shows as its poster with a link that opens it in a new tab. It is
the `portal_embeds` section, at `/api/v1/admin/settings/embed-hosts`. See
[Content Types and Viewers](../server/content-viewers.md#the-public-viewers-policy).

**Resources** sets how large files may be (#3153, #3572): **Largest upload**;
**Files in an archive**, **Largest file in an archive** and **Unpacked size of an
archive**; and **Folder download size**. A limit applies to the next
upload or extraction without a restart. An upload link already made keeps the
size it was made with. A proxy in front of the platform has an upload limit of
its own, which may need raising too. It is the `resources` section, at
`/api/v1/admin/settings/resources`; see [Resource
settings](../server/admin-api.md#resource-settings-endpoints).

### Endpoints and deployment

**Bot protection** sets how forms check that a visitor is a person; see
[Endpoints](../scripts/endpoints.md). **Integrations** chooses the automation
that does the site routing; see [Integrations](../scripts/integrations.md).
**Link format** shows the prefix of links to items of this platform, which is set
in the configuration file. **Virus scanner** sets a ClamAV server;
see [File Scanning](../server/file-scanning.md).

**Blocked addresses** lists the address ranges the platform never connects to
when it fetches something for a person, script, document or site (#3181), and
checks whether an address you enter is one of them. The ranges are
`egress.deny_cidrs` in the configuration file, and a change there applies after a
restart. See [Refused Address
Ranges](../server/configuration.md#refused-address-ranges).

### Access

**Personas** decides what somebody with several personas gets. Before the change
is saved, the page lists the people who gain or lose access. See
[People](../personas/people.md).

**Access requests** sets what a person who cannot open an item is shown when they
ask for access ([Requesting access](assets.md#requesting-access)): **Show the
item's name**, off by default, and **Requests expire after**, 14 days by
default. It is the `access_requests` section, at
`/api/v1/admin/settings/access-requests`.

**Draft limits** lets people other than administrators test an automation for
longer (#3246). Without an entry they have 60 seconds. A persona can be given
more, up to `scripts.draft.max_seconds`, and somebody with several personas gets
the longest. One person has at most two long tests running, and reads and
cancels only their own. It is the `draft_limits` section, at
`/api/v1/admin/settings/draft-limits`; a write made by a tool call, an agent's
through the platform-admin connection included, is rejected, so an agent cannot
raise its own limit.

## Change Log

The Change Log shows who changed what and when: settings, connections, personas, the platform's description, the agent instructions, the list of hidden tools, a tool's description and the definitions of attributes (#3447, #3553, #3563). The changes are grouped by day, the newest first. The search looks through names, people, changed fields and texts. The filters are **When**, **Type**, **Changes**, **Person** and **Action**. **Views** has the texts that assistants read and what was deleted, and keeps a search under a name of your own. The menu of a row narrows the list to the same thing or the same person.

![Change Log](../images/screenshots/light/admin-admin-changelog-light.webp#only-light)![Change Log](../images/screenshots/dark/admin-admin-changelog-dark.webp#only-dark)

A change opens beside the list, at its own URL, which can be shared. **Previous** and **Next**, or the keys K and J, go through the list as it is searched and filtered.

- **A setting, a connection or a persona** shows the names of the fields that changed. It never shows a field's value, secret or not, since the log does not have it. A key the settings section or the connection's kind does not have, which may itself be a value pasted in the wrong place, is listed as **Other fields**. A connection's secret saved again unchanged is not listed.
- **The description, the agent instructions and a tool's description** show the difference from the text before, and each text whole.
- **Hidden tools** shows which tools were hidden and which were shown again.

**Restore this text…** restores a previous text, after a confirmation that shows the differences from the current text. On the newest change it is **Restore the previous text…**. Assistants get the text in their next conversation. It is a new change in the log, and **Undo** reverts it. If someone else saved another text in the meantime, nothing is changed and the confirmation compares with that text.

Settings covers every section saved under **Admin > Settings**, notification channels, bot protection, integrations and attribute groups included. A connection the platform's configuration file declares is not listed, because it was not saved here. A server without a database records no changes, and the page says so.

## Local Development

Run the portal locally with demo data using [Mock Service Worker](https://mswjs.io/):

```bash
cd ui
npm install
VITE_MSW=true npm run dev
```

Open `http://localhost:5173/portal/` — no backend required. The mock data includes realistic ACME Corporation demo content with 200+ audit events, 50 knowledge insights, 6 personas, and 12 users.

For full-stack development with a real backend:

```bash
make dev-up                                        # Start PostgreSQL
go run ./cmd/mcp-data-platform --config dev/platform.yaml  # Start server
psql -h localhost -U platform -d mcp_platform -f dev/seed.sql  # Seed demo data
cd ui && npm run dev                               # Start React dev server
```

See [`dev/README.md`](https://github.com/txn2/mcp-data-platform/blob/main/dev/README.md) for complete local development instructions.

### Generating Screenshots

Automated screenshot generation captures every portal page in light and dark modes:

```bash
cd ui
npm run screenshots              # Generate portal PNG screenshots
npm run screenshots:apps         # Generate MCP App PNG screenshots
npm run screenshots:convert      # Convert to optimized WebP
```

Screenshots are saved to `docs/images/screenshots/light/` and `docs/images/screenshots/dark/`. See `ui/e2e/screenshots/README.md` for configuration options including custom branding.

