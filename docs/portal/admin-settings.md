---
description: Deployment settings, agent instructions, the deployment description, the change log, and running the portal locally.
---

# Settings and Change Log

What the deployment says about itself, what it tells an agent, and the record of every change either produced.

## Agent Instructions

The Agent Instructions page edits the operating guidance every agent session receives. The editor is a split markdown view (source on the left, live preview on the right); a **Database override** badge appears when the value is stored in the database rather than the config file.

![Agent Instructions](../images/screenshots/light/admin-admin-agent-instructions-light.webp#only-light)![Agent Instructions](../images/screenshots/dark/admin-admin-agent-instructions-dark.webp#only-dark)

Above the editor sits the read-only **Platform baseline**: the platform-owned "how to operate" guidance composed beneath your instructions. It names only the tools this deployment exposes (search, query, save, capture), so you can see what is already covered and add only your business and deployment context on top.

Beside the Save button a **size meter** reports what this value costs, in bytes, against the limit the write path enforces. Every session on the deployment reads this layer in its first response, so it is bounded: past the advisory the page says the layer has grown from a set of rules into a document and names knowledge pages as the home for the overflow, and past the limit the save is refused. Both numbers come from the server, so the meter and the write path cannot disagree. See [Configuration](../server/configuration.md#the-customized-layer-is-byte-bounded) for the values, and [Knowledge](../knowledge/overview.md#the-third-sink-the-deployments-own-operating-rules) for the `apply_knowledge` sink that writes this same layer from a reviewed capture.

## Description

The Description page sets the platform's identity string, surfaced to MCP clients (for example in `platform_info`). Same split markdown editor and database-override semantics as Agent Instructions.

![Description](../images/screenshots/light/admin-admin-description-light.webp#only-light)![Description](../images/screenshots/dark/admin-admin-description-dark.webp#only-dark)

## Settings

The Settings page holds global platform settings, one section at a time. A
nav on the left lists the sections by topic, and each section has its own
address, so a link can open it directly:

| Group | Section | Address |
|-------|---------|---------|
| Delivery | Email | `/portal/admin/settings/email` |
| Delivery | Channels | `/portal/admin/settings/channels` |
| Delivery | Delivery history | `/portal/admin/audit#delivery` (the Dashboard tab) |
| Delivery | General feedback | `/portal/admin/settings/general-feedback` |
| Delivery | Platform feedback | `/portal/admin/settings/platform-feedback` |
| Alerts | API changes | `/portal/admin/settings/api-changes` |
| Alerts | Application databases | `/portal/admin/settings/application-databases` |
| Alerts | Approvals | `/portal/admin/settings/approvals-queue` |
| Alerts | Connection revocations | `/portal/admin/settings/connection-revocations` |
| Alerts | Knowledge review | `/portal/admin/settings/knowledge-review` |
| Alerts | Run failures | `/portal/admin/settings/run-failures` |
| Alerts | Storage | `/portal/admin/settings/storage` |
| Alerts | Webhooks | `/portal/admin/settings/webhooks` |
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

**Attributes** defines the groups of details that projects and other work
carry; see [Attributes](attributes.md#defining-groups) (#3156, #3157).

**Delivery history** is a link, not a section: it opens the Dashboard's
[Delivery history](admin-dashboard.md#delivery-history).
`/portal/admin/settings` opens on **Email**. The nav marks **Email** when no
mail server is configured, **Channels** when a channel's last delivery
failed, and **General feedback** when a new post there reaches nobody. In file config mode it says the settings are read-only. On a narrow
screen the nav is a picker above the section.

Each section saves on its own. A section with unsaved changes asks before it
is left, whether for another section or through the sidebar, and the browser
asks before the tab is closed or reloaded. Browser Back asks too (#3552). A
section whose saved value cannot be loaded says so, with **Retry** and no
**Save**, so nothing is saved over a value nobody saw (#3541).

**Email** configures outbound mail for [email
notifications](../server/notifications.md). Host, port, credentials, sender address,
and TLS mode are stored in the database (the password encrypted at rest
and write-only), and a **Send test** action verifies the configuration by
delivering a test email; when the target address has opted out of
notification emails, an informational notice appears next to the send
action (the test still sends). Like other admin configuration, editing
requires database config mode. Email branding (footer text, legal links,
Reply-To) is implementor-owned YAML, not part of this page; see the
[portal configuration](../server/configuration.md).

Every section in the **Alerts** group, and **General feedback** and
**Platform feedback**, says who it tells with the same **Who is told** control
(#2909): **Personas** (each with how many people it reaches now; a member who
joins later is told too), **People** by address, and **Channels**, one checkbox
per configured channel with its kind. Under them it says how many people and
channels are told today, and **Show who** names the people. A persona that was
deleted, a persona nobody holds yet, a channel that was deleted and an address
with no account (which gets email only) each say so beside it, and a deleted
channel stays listed so it can be unchecked. Each person gets an Inbox row,
and email by their own setting for the alert's kind: Connections for
connection revocations, Automations for run failures, Knowledge review and
Approvals for those queues, Feedback for General feedback, and Alerts for the
rest. See [Who an alert tells](../server/notifications.md#who-an-alert-tells).

**Knowledge review** decides when the
platform alerts about unreviewed insights — the pending-count
and oldest-age thresholds, the re-alert cooldown, and who is told. A section
that would deliver nothing (enabled telling nobody, or with both thresholds
cleared) says so in a banner rather than saving silently. **Approvals** does
the same for the approvals queue.
See [review queue alerts](../server/notifications.md#review-queue-alerts).

**Connection revocations** decides who hears
that a connection's OAuth credential was discarded and every call through it
now fails needing reauthorization. The person who authorized the connection is
emailed as soon as it happens and needs no configuration here; what this
section sets is the escalation — how long a revoked connection goes
unauthorized before the people and personas named here are told as well — and
the channels a revocation is posted to the moment it happens and again when it
escalates. Naming nobody is the default, and the section says so in a banner
rather than implying a gap. See [connection revocation
alerts](../server/notifications.md#connection-revocation-alerts).

**Run failures** names who else is told of a failing automation, beside its
owner, who always is: the failed scheduled run that begins the failure, with a
link to it, and the run that recovers it. See [scheduled run
failures](../server/notifications.md#scheduled-run-failures).

**API changes** names who is told of an API catalog's change report and of a
new upstream warning ([API change alerts](../server/api-catalogs.md#api-change-alerts)).
**Application databases**, **Storage** and **Webhooks** hold those alerts'
thresholds beside who they tell.

**Channels** lists the destinations a report or
an alert is sent to that are not one person — a Slack channel, a Mattermost channel,
an incoming webhook, or a named list of addresses. Each row opens its editor
on click, showing only the fields its kind can use: the chat kinds ask for an
api connection and a target channel id, a webhook asks for the connection
alone (its URL is where the message lands), and an email list asks for
recipients and no connection. An email list can be marked **Delivery list**
(#2743) for mailboxes outside the platform: every address receives every
message whatever its notification preferences, with no preferences or
unsubscribe link and no List-Unsubscribe header; the list shows a **Delivery
list** badge. An ordinary email list names, under its status line, the
recipients who turned email notifications off ("1 opted out of email:
lee@example.com"), since what it sends never reaches them.

A channel holds no credential. What authorizes a post is the named
connection's, held and encrypted there, which also decides who may send:
anyone whose persona reaches that connection. A channel naming a connection no
live toolkit serves is flagged in the list rather than looking configured and
failing when something is sent to it. Under each channel's name is what it
has done recently: when it last delivered, its sends this hour against its
hourly cap ("Sent this hour 12 of 60"), what is waiting, how many repeats its
keys are holding back, and the last error still recorded against it.

**Send test** delivers a message immediately through the channel's own
transport and reports what the upstream answered — a refusal reaches the
screen as it was given, since that is what tells you what to fix. A disabled channel can still be tested, so nothing has
to be enabled untested. See [notification
channels](../server/notifications.md#notification-channels).

**Maps** sets the basemap a map asset draws on. See [Maps](../server/maps.md).

**Embed hosts** lists the https hosts an HTML asset or slide deck may frame and play media from, one per line, in the portal and on share links alike (#2069). It starts from the configuration file's `portal.embeds.hosts` (by default the Wistia, YouTube and Vimeo players), and **Restore the configured list** puts that back in the draft. An entry the platform cannot write into a security policy (another scheme, a path, a bare `*`) is refused naming it, and an empty list turns embeds off. A YouTube or Vimeo video shows as its poster with a link that opens it in a new tab. It is the `portal_embeds` section, at `/api/v1/admin/settings/embed-hosts`. See [Content Types and Viewers](../server/content-viewers.md#the-public-viewers-policy).

**Refused addresses** lists the address ranges the platform never connects to when it fetches something for a person, script, document or site (#3181). It is read-only: the ranges are `egress.deny_cidrs` in the configuration file, and a change there applies after a restart. See [Refused Address Ranges](../server/configuration.md#refused-address-ranges).

**General feedback** is who is told when someone posts to General feedback in the Inbox (#2603); see [Who hears about a reply](feedback.md#who-hears-about-a-reply). Its **Who is told** names the personas whose people are told (everyone who has signed in with roles that map to one, so someone who only uses an API key is not counted), people told as well such as a team list, and the channels a new post is also sent to (replies are not). The people it reaches also change a General thread's status (#2908). Below it is **Tell the author it was received**, off by default, which emails the poster without naming who was told. A list that reaches no person and no channel is marked with a warning naming a chosen persona that has no people. Until it is saved the section shows **Default**: `portal.feedback.standalone_recipients`, or the administrator persona. It is the `general_feedback` section, at `/api/v1/admin/settings/general-feedback`. The composer for a General post says it "is sent to the people who handle feedback", or, when the list reaches nobody, that nobody is told yet.

**Access requests** sets what a person who cannot open an item is shown when they ask for access ([Requesting access](assets.md#requesting-access)): **Show the item's name on the request page**, off by default, and **Requests expire after**, 14 days by default. It is the `access_requests` section, at `/api/v1/admin/settings/access-requests`.

**Resources** sets how large files may be (#3153, #3572): **Largest upload (MB)**, **Most files in an archive**, **Largest extracted file (GB)**, **Extracted files in total (GB)** and **Largest folder zip (GB)**. Under each, the page says the limit in force and where it comes from: set here, the configuration file, or the default. A limit set here applies to the next upload or extraction without a restart; clearing the field returns to the configuration file's value or the default, which the page names. A value out of range is not saved, and the page states the range. An upload link already made keeps the size it was made with. A proxy in front of the platform has an upload limit of its own, which may need raising too. Every save is in the audit log and the Change Log. It is the `resources` section, at `/api/v1/admin/settings/resources`; see [Resource settings](../server/admin-api.md#resource-settings-endpoints).

**Draft limits** lets people other than administrators run longer drafts of a managed script (#3246). Without an entry, only administrators run a draft past 60 seconds, up to `scripts.draft.max_seconds`. **Add persona** lists a persona with its **Limit (seconds)**: more than 60 and at most `scripts.draft.max_seconds`, which the card names when a limit passes it and does not save. A member of a listed persona may run a draft up to that limit, in the background past 60 seconds, as an administrator's runs; a longer ask runs at the limit and says so. One person has at most two background drafts running, and reads and cancels only their own. It is the `draft_limits` section, at `/api/v1/admin/settings/draft-limits`; a write made by a tool call, an agent's through the platform-admin connection among them, is refused, so an agent cannot raise its own limit.

## Change Log

The Change Log shows who changed what and when: Settings, connections, personas, the platform's description, the agent instructions, the list of hidden tools and a tool's description (#3553, #3563). A filter narrows it to one kind.

An entry for Settings, a connection or a persona says whether it was created, updated or deleted and lists the names of the fields that changed. It never holds a field's value, secret or not. A key the settings section or the connection's kind does not have, which may itself be a value pasted in the wrong place, is listed as `other fields`. A connection's secret saved again unchanged is not listed. The description, the instructions, the hidden tools and tool descriptions keep the text that was written, which **Show value** opens.

Settings covers every section saved under **Admin > Settings**, notification channels, bot checks and integrations included, except Attributes. A connection the platform's configuration file declares is not an entry: nobody saved it here.

![Change Log](../images/screenshots/light/admin-admin-changelog-light.webp#only-light)![Change Log](../images/screenshots/dark/admin-admin-changelog-dark.webp#only-dark)

Each entry shows:

- **Config key** — The configuration path that changed (e.g., `server.description`, `server.agent_instructions`)
- **Action** — **Updated** when a value was written, **Deleted** when it was removed
- **Who** — The administrator who made the change
- **Timestamp** — When the change was made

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

