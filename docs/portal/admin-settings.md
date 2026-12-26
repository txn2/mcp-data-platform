---
description: Deployment settings, agent instructions, the deployment description, the change log, and running the portal locally.
---

# Settings and Change Log

What the deployment says about itself, what it tells an agent, and the record of every change either produced.

## Agent instructions

Rules that assistants read at the start of a conversation, unless their persona has its own.

![Agent instructions](../images/screenshots/light/admin-admin-agent-instructions-light.webp#only-light)![Agent instructions](../images/screenshots/dark/admin-admin-agent-instructions-dark.webp#only-dark)

The text is written as Markdown, with **Write**, **Side by side** and **Preview**. A line above it says who changed it last, or that it comes from the configuration file. **Compare with the original** and **Use the original** are there when the file has a text too.

**What assistants get** says what is around your text: first the platform's own rules, then yours, then what belongs to the conversation. Yours do not replace the platform's rules. **See the whole text** shows all of it as an assistant reads it. **Personas with a text of their own** lists those that add to this text or have another in its place.

**Earlier versions** has the texts from before, each to read and to use again; all changes are in the [Change log](#change-log). A save counts from the assistants' next conversation. When somebody else saved meanwhile, the page says so before anything is replaced.

Every conversation reads this text, so it is bounded: the page says when it is getting long, and past the limit the save is refused. See [Configuration](../server/configuration.md#the-customized-layer-is-byte-bounded) for the values, and [Knowledge](../knowledge/overview.md#the-third-sink-the-deployments-own-operating-rules) for the `apply_knowledge` sink that writes this same text from a reviewed capture.

## Description

What this platform is about, and which questions it can answer. Assistants read it at the start of a conversation, in the answer of the first tool that they call, and it stands in the prompt `platform-overview`. The page works as the one above.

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
| Alerts and limits | Connection revocations | `/portal/admin/settings/connection-revocations` |
| Alerts and limits | Knowledge review | `/portal/admin/settings/knowledge-review` |
| Alerts and limits | Run failures | `/portal/admin/settings/run-failures` |
| Alerts and limits | Storage | `/portal/admin/settings/storage` |
| Alerts and limits | Webhooks | `/portal/admin/settings/webhooks` |
| Content | Attributes | `/portal/admin/settings/attributes` |
| Content | Maps | `/portal/admin/settings/maps` |
| Content | Sites | `/portal/admin/settings/sites` |
| Content | Embed hosts | `/portal/admin/settings/embed-hosts` |
| Content | Resources | `/portal/admin/settings/resources` |
| Endpoints | Bot checks | `/portal/admin/settings/bot-checks` |
| Deployment | Integrations | `/portal/admin/settings/integrations` |
| Deployment | References | `/portal/admin/settings/references` |
| Deployment | File scanner | `/portal/admin/settings/file-scanner` |
| Deployment | Refused addresses | `/portal/admin/settings/refused-addresses` |
| Access | Personas | `/portal/admin/settings/personas` |
| Access | Access requests | `/portal/admin/settings/access-requests` |
| Access | Draft limits | `/portal/admin/settings/draft-limits` |

**Delivery history** is not a section: the button in **Channels** opens the
Dashboard's [Delivery history](admin-dashboard.md#delivery-history).
`/portal/admin/settings` opens on **Email**.

**Find a setting** above the list looks through the names of the sections and of
their settings, and through other words people use for them: "smtp host" finds
**Server** in Email. A result opens its section and puts the cursor in the
field. The list marks a section that needs attention, such as emails that were
not sent or an alert that reaches nobody, and one with changes that are not
saved. On a phone the list is above the section.

Settings has no panel of the other admin pages beside it: **Admin** in the bar
on the left opens their list over the page. What an alert or a mail server does
now, and the button that sends a test, stand to the right of the form where
there is room, and below it where there is not.

### Reading and saving a section

Every section works the same way.

- **Each setting says what it does, what it is now and where that comes from.**
  A value from the configuration file says so. It counts until another value is
  saved here, and **Use that** puts the configured or usual value back in the
  field. Some values are set only in the configuration file: they are shown as
  text. The section says who saved it last, and when.
- **One Save for the section.** Beside it stands what changed. A value that
  cannot be saved is said under its field, and the cursor goes there.
- **A change that affects many people is asked about first**, with the numbers
  the platform has: the sites whose address changes, the releases a smaller
  number would delete, the people who can do less.
- **When somebody else saved the section meanwhile**, the page shows what they
  changed. You keep your values or take theirs; nothing is replaced unseen.
- **Leaving with changes asks**, for another section, through the bar, with the
  browser's Back (#3552) and on closing the tab. **Discard changes** can be
  undone.
- **A section that could not be loaded says so and has no Save**, so nothing is
  saved over a value nobody saw (#3541). On a platform without a database the
  settings are text, since there is nowhere to save them.

### Who is told

The sections under **Alerts and limits**, **General feedback** and **Platform
feedback** have one field, **People, personas and channels** (#2909). A persona
means everyone who has it, now or later. The address of somebody without an
account can be typed; they get email only. An entry that nobody hears through
says why: a persona or a channel that was deleted, a channel that is turned off
or lost its connection, a person who has no access any more. A channel that is
turned off cannot be added to an alert.

**Told now** beside the form names the people who are told today and the
channels. **Send a test** sends the alert to exactly them, marked as a test, and
says which channel refused it. The test uses what is saved. Each person sees an
alert in their Inbox, and by email by their own setting for its kind:
Connections for connection revocations, Automations for run failures, Knowledge
review and Approvals for those two, Feedback for General feedback, and Alerts
for the rest. See [Who an alert tells](../server/notifications.md#who-an-alert-tells).

### Delivery

**Email** is the mail server that sends [email
notifications](../server/notifications.md): server, port, connection, sign-in
name, password, and the sender people see. The password is encrypted, is never
shown again, and is used only with the server it was saved for: another server
or port asks for it again. **Send the test** sends to one person or address with
what is saved. When the mail server does not take it, the page says what kind of
failure it is (the name was not found, the sign-in was refused, the sender is
not allowed, and others) and what to do; the mail server's own words are in the
platform's log. The page also says how many emails were sent in the last 7 days
and how many were not. Footer text, legal links and Reply-To are in the
configuration file; see the [portal configuration](../server/configuration.md).

**Channels** lists the destinations a report or an alert is sent to that are not
one person: Slack, Mattermost, a webhook, or a list of email addresses. Each
says where it posts, whether that works, when it last delivered, how many
messages it sent this hour of the most it may, and what waits or is held back.
**Add a channel** and **Edit** open a form that has only what the kind needs: a
chat asks for an API connection and the channel there, a webhook for a
connection alone, a list of emails for addresses. For a list, **Always every
address** (#2743) is for mailboxes outside the portal: the emails have no link to
turn them off. Otherwise the channel names the people who turned these emails
off. The menu of a channel has **Send a test**, **Turn off**, **Delivery
history** and **Delete**. A channel that is turned off can be tested. What an
alert loses with the channel is said before it is turned off or deleted.

A channel holds no credential. What authorizes a post is the named connection's,
held and encrypted there, which also decides who may send: anyone whose persona
reaches that connection. See [notification
channels](../server/notifications.md#notification-channels).

**General feedback** is who is told when someone posts to General feedback in the
Inbox (#2603); see [Who hears about a reply](feedback.md#who-hears-about-a-reply).
The people it reaches also change a General thread's status (#2908), and channels
get new posts but not replies. **Email the writer that the post has arrived** is
off by default and does not name who was told. Until it is saved, the platform
uses `portal.feedback.standalone_recipients`, or the administrator persona. When
it reaches nobody, the page says so, and the form for a post says that nobody is
told yet.

**Platform feedback** lets AI agents report problems and ideas about this
platform, for the personas and up to the limits chosen here; see [Platform
feedback](feedback.md).

### Alerts and limits

- **Approvals** and **Knowledge review** tell people when requests or suggestions
  wait: how many, how long the oldest has waited, and how soon to tell them
  again. A number left empty is off. See [review queue
  alerts](../server/notifications.md#review-queue-alerts).
- **Connection revocations** tells more people when a connection stays signed out
  for longer than the time set here. The person who set the connection up is
  emailed at once and needs nothing here. See [connection revocation
  alerts](../server/notifications.md#connection-revocation-alerts).
- **Run failures** tells people beside the owner of an automation, who always is
  told: at the first failed run on a schedule, and when it works again. See
  [scheduled run failures](../server/notifications.md#scheduled-run-failures).
- **API changes** tells people of a new version or a warning of an API; see [API
  change alerts](../server/api-catalogs.md#api-change-alerts).
- **Application databases**, **Storage** and **Webhooks** hold the levels at
  which people are warned beside who is told, with the highest value now. A level
  left empty is off. In **Webhooks**, a source can have levels of its own.

### Content

**Attributes** defines the groups of details that projects and other work carry;
see [Attributes](attributes.md#defining-groups) (#3156, #3157).

**Maps** sets the street maps a map asset draws on, and the regions kept for
them. See [Maps](../server/maps.md).

**Sites** has the pages domain, the name and the addresses that domains of sites
point to, the instructions for adding a domain with a preview, the largest
release, which releases are kept, and for how long requests are counted. See
[Sites](../server/sites.md).

**Embed hosts** lists the websites an HTML asset or a slide deck may show and play
media from, in the portal and on share links alike (#2069), with how many assets
show each. It starts from `portal.embeds.hosts` (by default the Wistia, YouTube
and Vimeo players). An entry that cannot be used (another scheme, a path, a bare
`*`) is refused at its row, and an empty list turns embeds off. A YouTube or
Vimeo video shows as its poster with a link that opens it in a new tab. It is
the `portal_embeds` section, at `/api/v1/admin/settings/embed-hosts`. See
[Content Types and Viewers](../server/content-viewers.md#the-public-viewers-policy).

**Resources** sets how large files may be (#3153, #3572): **Largest file**; for
the files of an archive, **Most files in it**, **Largest file in it** and **All
files together**; and **Largest folder download**. A limit applies to the next
upload or extraction without a restart. An upload link already made keeps the
size it was made with. A proxy in front of the platform has an upload limit of
its own, which may need raising too. It is the `resources` section, at
`/api/v1/admin/settings/resources`; see [Resource
settings](../server/admin-api.md#resource-settings-endpoints).

### Endpoints and deployment

**Bot checks** are what a form asks of a visitor; see
[Endpoints](../scripts/endpoints.md). **Integrations** chooses the automation
that does the site routing; see [Integrations](../scripts/integrations.md).
**References** shows the word that links to things of this platform begin with,
which is set in the configuration file. **File scanner** names a ClamAV server;
see [File Scanning](../server/file-scanning.md).

**Refused addresses** lists the address ranges the platform never connects to
when it fetches something for a person, script, document or site (#3181), and
says whether an address you type is one of them. The ranges are
`egress.deny_cidrs` in the configuration file, and a change there applies after a
restart. See [Refused Address
Ranges](../server/configuration.md#refused-address-ranges).

### Access

**Personas** decides what somebody with several personas gets. Before the change
is saved, the page names the people who can do more or less with it. See
[People](../personas/people.md).

**Access requests** sets what a person who cannot open an item is shown when they
ask for access ([Requesting access](assets.md#requesting-access)): **Show the
name of the item**, off by default, and **A request ends after**, 14 days by
default. It is the `access_requests` section, at
`/api/v1/admin/settings/access-requests`.

**Draft limits** lets people other than administrators test an automation for
longer (#3246). Without an entry they have 60 seconds. A persona can be given
more, up to `scripts.draft.max_seconds`, and somebody with several personas gets
the longest. One person has at most two long tests running, and reads and
cancels only their own. It is the `draft_limits` section, at
`/api/v1/admin/settings/draft-limits`; a write made by a tool call, an agent's
through the platform-admin connection among them, is refused, so an agent cannot
raise its own limit.

## Change Log

The Change Log shows who changed what and when: settings, connections, personas, the platform's description, the agent instructions, the list of hidden tools, a tool's description and the definitions of attributes (#3447, #3553, #3563). The changes stand under their day, the newest first. The search looks through names, people, changed fields and texts. The filters are **When**, **Kind**, **What was changed**, **Person** and **What was done**. **Views** has the texts that assistants read and what was deleted, and keeps a search under a name of your own. The menu of a row narrows the list to the same thing or the same person.

![Change Log](../images/screenshots/light/admin-admin-changelog-light.webp#only-light)![Change Log](../images/screenshots/dark/admin-admin-changelog-dark.webp#only-dark)

A change opens beside the list, at an address of its own that can be sent to somebody else. **Previous** and **Next**, or the keys K and J, go through the list as it is searched and filtered.

- **A setting, a connection or a persona** shows the names of the fields that changed. It never shows a field's value, secret or not, since the log does not have it. A key the settings section or the connection's kind does not have, which may itself be a value pasted in the wrong place, is listed as **Other fields**. A connection's secret saved again unchanged is not listed.
- **The description, the agent instructions and a tool's description** show the difference from the text before, and each text whole.
- **Hidden tools** shows which tools were hidden and which were shown again.

**Use this text again** puts an earlier text back, after a question that shows what changes in the text used now. On the newest change it is **Use the earlier text**. Assistants get the text in their next conversation. It is a new change in the log, and **Undo** takes it back. When somebody else saved another text in the meantime, nothing is changed and the question compares with that text.

Settings covers every section saved under **Admin > Settings**, notification channels, bot checks, integrations and attribute groups included. A connection the platform's configuration file declares is not listed: nobody saved it here. A server without a database records no changes, and the page says so.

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

