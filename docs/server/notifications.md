# Notifications

The platform tells people when something needs their attention. Most of what
follows is email; the last surface, [notification
channels](#notification-channels), is the same pipeline delivering to a
Mattermost channel, an incoming webhook, or an operator-named mailing list.

The platform emails users when something needs their attention: a teammate
shares an asset, collection, prompt, file or site with them, comments on
something they own or that is shared with them, names them in a comment with
an @-mention, asks them to decide a request (access to an item they own, or an
administrator's approval), or answers a request of theirs. It also alerts
operators when the knowledge review queue goes unworked, and tells whoever
authorized a connection when its credential is discarded. Delivery is durable
(a database-backed queue with retries) and never blocks the originating
request.

Everything addressed to a person reaches their **Inbox** in the portal,
whatever they chose for email (#2906). Email preferences are per kind
(Shares, Feedback, Mentions, Approvals, Alerts, Automations, Connections,
Knowledge review, Verification, Channels, Messages): each one is emailed at once, in a
daily digest, or not at all, and Account email is always sent. Turning a kind's
email off stops the email and nothing else: the notification is still written,
listed in the Inbox's Notifications tab and counted as unread.

A notification's link opens a page its recipient can open (#2907): one whose
persona does not open the linked page is linked to their Inbox's
Notifications tab instead, where the notification is. A person whose persona
has no portal Feedback area reads no feedback thread, so they are told about
none: no comment, mention, status change or validation request is written for
them, and their Notifications tab and unread count leave out any written before
their persona changed.

Every email says what happened in a sentence of its own kind (#2876): a site
share reads "Alice shared the site “marketing” with you", an
approval request names what it is for ("Alice requests your approval: ..."), its
answer "Approved: ..." or "Declined: ...", and a notification of a kind this
build has no sentence for reads "Update: “<item>”", never another kind's
words. An email has one button, loads no picture, and says the same in its plain
text. A mail rule that looks for the words of an earlier release has to be
changed.

Email is one of three ways the platform tells someone that something needs
them. The [portal activity feed](../portal/activity.md) shows it to anyone who
opens the portal, and [session-start notices](session-notices.md) put it in
front of a person working through an agent, who may open neither.

Email notifications require a database-backed deployment running the HTTP
transport: the queue, the send worker, and SMTP are owned by the HTTP server,
which is the long-lived process they belong in. With no database, or under
stdio, the feature is absent and everything else works unchanged - including
feedback replies written through `manage_feedback`, which are stored either
way.

## How it works

```mermaid
graph LR
    subgraph Triggers
        Share[Share created]
        Comment[Thread comment / feedback]
        Mention["@-mention in a comment"]
        Review[Review queue over threshold]
    end
    subgraph Queue
        Prefs[(user preferences)]
        Rows[(notifications queue)]
    end
    subgraph Delivery
        Worker[Send worker]
        SMTP[SMTP server]
    end
    Share --> Prefs
    Comment --> Prefs
    Mention --> Prefs
    Review --> Prefs
    Prefs --> Rows
    Rows --> Inbox[The person's Inbox]
    Rows -->|email on for the kind| Worker --> SMTP
```

1. When a direct share is created or a feedback thread event is written, the
   platform writes a notification row for the recipient. Their preference for
   the row's kind decides whether it is also emailed: a row whose kind they
   turned off is kept for the Inbox alone (status `inbox`), and the mail
   worker never claims it. The insert is cheap and failures are logged, never surfaced:
   a share or comment always succeeds regardless of notification state.
   A thread event reaches the target's owner, the people it is shared with,
   and the thread's participants: its author, everyone who wrote a message in
   it, and everyone a message mentions (#2512). Every one of them must be able
   to open the target when the row is queued, decided by the same rule the
   portal's read applies (ownership, an email share, a persona share, a
   collection share; on an asset or a collection, being an administrator is
   not access, as the portal's pages hold, #3100), so a person who lost access
   is told nothing; a message that was deleted makes nobody a participant. On a page of a
   project the people who follow it are told instead of these (#3596), and whether
   a recipient still opens the page is asked again when the email is sent. A new
   topic of a project (#3597) is told to those who chose to be told of every one,
   the project's Leads unless they chose otherwise, and a reply in it to everyone
   who wrote in it, each while they can open the project, asked again when the
   email is sent. Each row
   names the message it is about, and deleting the message drops its rows not
   yet sent and removes its text from the rest (#2514). Anyone the comment @-mentioned is notified in the
   mention category instead, so one comment never sends the same person two
   emails, and mentions are queued first: enqueueing is rate-limited per
   author, so on a widely-shared item the people addressed by name are the ones
   that get through. The person who wrote the event is never a recipient of
   it: the actor is excluded at the enqueue seam every trigger passes through,
   comparing normalized addresses so an owner or grantee recorded as
   `Display Name <addr>` is still recognized as the author. A thread event
   whose author cannot be resolved queues no general fan-out at all -- it
   cannot be shown not to be a self-notification -- though addresses the body
   named explicitly still get their mention.
   Two kinds of recipient are dropped for a reason that is not a preference,
   because their address is an identity and not a mailbox. A service API key
   acts as `name@apikey.local`, which becomes the owner of every asset an agent
   saves under that key; its contact is whom to ask about the key and is sent
   nothing either. A person whose identity provider says that their address is
   not verified has an address at `unverified.local`
   ([People](../personas/people.md#an-address-that-is-not-verified)), so no mail
   goes to one that may be somebody else's. The drop happens at the same enqueue
   seam as the others, so it holds for every category.
2. A background send worker claims due rows (immediately via Postgres
   LISTEN/NOTIFY, or on a poll interval), renders a branded HTML email with
   a plaintext alternative, and delivers it over SMTP. Failed sends retry
   with exponential backoff before being marked failed; queued rows survive
   pod restarts and expired delivery leases are reclaimed automatically.
3. A kind set to daily is emailed in one digest per day summarizing that
   window's events instead of one email per event. Each event is in the Inbox
   when it happens; only its email waits for the digest hour.
4. One trigger has no human behind it: a scheduled check compares the
   knowledge review queue against the operator's staleness threshold and
   queues an alert when it crosses. See
   [Review queue alerts](#review-queue-alerts) below.

## Admin SMTP settings

Admins configure the mail server in the portal under **Admin, then
Settings**, or via the REST API. Settings are stored in the database
(`platform_settings`), so no config file edit or restart is needed. The
SMTP password is encrypted at rest with the platform's `ENCRYPTION_KEY`
(the same field encryption used for connection credentials) and is
write-only: no API response ever includes it.

| Field | Description |
|-------|-------------|
| `enabled` | Master switch for outbound email. |
| `host`, `port` | SMTP server address. Port 587 for STARTTLS, 465 for implicit TLS. |
| `username`, `password` | SMTP AUTH credentials. The auth mechanism is negotiated automatically from what the server advertises (SCRAM-SHA-1/256, LOGIN, PLAIN, CRAM-MD5, and others). Leave username empty for unauthenticated relays. An empty password on update keeps the stored one. |
| `from`, `from_name` | Sender address and optional display name. |

![Admin Settings: the Email section](../images/screenshots/light/admin-admin-settings-light.webp#only-light)![Admin Settings: the Email section](../images/screenshots/dark/admin-admin-settings-dark.webp#only-dark)

The Settings page carries both cards: the mail server above, and the review
queue alert below it.
| `tls_mode` | `starttls` (default), `implicit`, or `none` (closed-network relays only). |

The read and update responses carry a `warnings` array describing accepted
but hazardous combinations in the stored configuration; the admin UI shows
them as a banner above the form. A save is never blocked by one. The only
warning today fires when `tls_mode: none` is stored alongside a username or
password: SMTP AUTH then runs over an unencrypted connection and the
credential crosses the network in the clear. It is evaluated against the
stored settings rather than the request body, so it still fires when the
write-only password field was left empty and the previously stored
credential was kept.

The **Send a test** action delivers a test email through the stored settings
so the configuration can be verified end to end before users depend on it.
It requires an enabled, saved configuration; a disabled or unconfigured
setup gets a 409 rather than sending around the master switch. A test send
deliberately bypasses per-user preference gating (a delivery test should
deliver); when the target address has opted out of notification emails,
the admin UI shows an informational notice next to the send action so
"receives test mail but never notifications" is self-explaining rather
than a troubleshooting mystery.

A failed send answers 503 with fixed text that does not vary with the
failure mode. The host and port are admin-chosen and deliberately
unrestricted, so a reflected dial error would distinguish refused from
timed out from TLS handshake failure for any address the server can reach.
The underlying error is written to the server log instead, together with
the host and port that produced it:

```
level=ERROR msg="notification: test send failed" recipient=admin@example.com smtp_host=smtp.example.com smtp_port=587 error="..."
```

```
GET  /api/v1/admin/settings/smtp                     read settings (password_set only, never the password)
PUT  /api/v1/admin/settings/smtp                     update settings
POST /api/v1/admin/settings/smtp/test                send a test email  {"to": "admin@example.com"}
GET  /api/v1/admin/settings/smtp/recipient-status    opt-out state of an address  ?to=admin@example.com
```

Like other admin configuration, writes require database config mode; in
file mode the endpoints respond 405.

## Who an alert tells

Every alert the platform raises takes the same recipients (#2909): the review
queue, approvals waiting, connection revocations, run failures, storage,
webhooks, application databases, API changes, platform feedback and the General
feedback list. Each alert's settings carry one `recipients` object:

| Field | Description |
|-------|-------------|
| `people` | Addresses, at most 50. Each person gets an Inbox row, and email by their own preference for the alert's kind. An address with no account here gets email only. |
| `personas` | Persona names, at most 20. Each member of a persona, as the people directory (**Admin > Users**) holds them when the alert is sent, is told as a person is, so someone who joins a persona later is told too. |
| `channels` | [Notification channels](#notification-channels) by name, at most 10. Each gets a post. |

```json
"recipients": {"people": ["oncall@example.com"], "personas": ["ops"], "channels": ["ops-alerts"]}
```

A person named twice, directly and through a persona, is told once. On a
`PUT`, a list left out of `recipients` keeps the stored one and `[]` clears it,
so a client that sends only channels does not clear the people; a persona or
channel that does not exist is refused with 400, and an address that is not
one is refused naming it. A channel that exists but is turned off is accepted,
so turning it on later does not mean naming it again. Every list reads back as
`[]`, never `null`. What each alert named before #2909 (its `recipients`
address list, its `channels`, and General feedback's `personas`) was carried
into this object when the platform upgraded.

In the portal every alert's settings have the same field, **Recipients**,
and **Current recipients** beside it lists the people and the channels that get
the alert now. A persona or a channel that was deleted, a persona without
people, a channel that is turned off and an address without an account are
marked. **Send a test** sends the alert to them. The list comes
from the server, which resolves a routing without storing or sending anything:

```
POST /api/v1/admin/settings/alert-recipients/resolve   {"people": [...], "personas": [...], "channels": [...]}
```

It answers `people` (everyone told now, once each), `channels` (how many named
channels exist and are turned on), `persona_options` (every persona with how
many people it reaches), and the names that need a look: `unknown_personas`,
`empty_personas`, `unknown_channels`, `disabled_channels` and `no_account`.

An alert raised by the platform names no actor, so no per-actor rate limit
holds it back. Email to the members of a large persona is bounded as a share's
is: past 200 people, the rest get the Inbox row only.

## Review queue alerts

An `apply_knowledge` review queue that nobody works erodes the knowledge
flywheel silently: captures stop becoming shared knowledge and agents keep
re-deriving facts nobody promoted. The pending count and its age are already
visible to anyone who looks (`bulk_review`, `platform_info`, and the portal's
**Knowledge > Insights** list all report them). This is the push signal for
everyone who does not look.

A scheduled check reads the pending queue once an hour through the same
lightweight rollup `platform_info` uses -- one aggregate query, never on a
request path -- and queues an alert when the queue crosses the operator's
threshold. The alert is a normal notification: it reaches each recipient's
Inbox, goes through the same preference gate (the Knowledge review kind),
queue, worker and branded renderer as every other email, and a recipient who
chose daily for it reads it as one line of their digest.

Admins configure it in the portal under **Admin > Settings > Knowledge review**
(`/portal/admin/settings/knowledge-review`), or via the REST API:

| Field | Description |
|-------|-------------|
| `enabled` | Master switch for the scheduled check. |
| `pending_threshold` | Alert once this many insights are awaiting review. `0` turns this condition off. |
| `oldest_pending_days` | Alert once the oldest pending insight reaches this age in days. `0` turns this condition off. Defaults to 30, the same age at which the portal badges an insight stale. |
| `cooldown_hours` | Minimum gap between two alerts while the queue stays over threshold (1-720, default 24). |
| `recipients` | [Who the alert tells](#who-an-alert-tells): people, personas and channels. The queue is a channel post's [key](#repeating-alerts-key), so a queue that crosses again inside a channel's repeat window is counted rather than posted. |

Either threshold alone is enough to cross; an empty queue never crosses.

Like the SMTP section, the read and update responses carry a `warnings` array
for a configuration that saves cleanly and delivers nothing -- an enabled
alert that names no people, personas or channels, or with both thresholds cleared -- and the admin UI
shows them as a banner above the form. Neither blocks a save.

```
GET /api/v1/admin/settings/review-queue-alert    read the threshold, cooldown and recipients
PUT /api/v1/admin/settings/review-queue-alert    update them
```

The check runs hourly. `MCP_PLATFORM_REVIEW_ALERT_INTERVAL` (a duration such
as `30s`) overrides that, for a local stack proved against in seconds; the
first check runs one interval after startup.

**Re-alert policy.** A queue that stays over threshold produces one alert per
cooldown window, not one per check. A queue worked back under the threshold
clears the marker, so the next crossing alerts immediately rather than serving
out a cooldown that belongs to a queue which has since been dealt with. The
claim is a single conditional write against a one-row table, so it also makes
the alert a cluster-wide singleton: on a multi-replica deployment exactly one
replica's check wins a given window.

**Requests that wait on a person (#3710).** `approval-queue-alert` has two more
fields: `remind_person_days` (2) and `show_others_days` (5), each 0 for never and
at most 365. The first reminds the people a request has been assigned to for that
long, once for each request and person, on the interval of the check above; the
reminder is claimed in the database, so several replicas send one. The second
shows the request to the others who may decide it. Both are kept when a write
leaves them out. Being handed a request, and being reminded of one, are the
Approvals kind of notification. See [Taking and handing over a
request](../portal/feedback.md#taking-and-handing-over-a-request).

**What the email says.** The pending count, the age of the oldest pending
insight, how many are past the staleness threshold, and a deep link to the
review queue itself (`<portal>/knowledge#review`, which opens **Knowledge >
Insights > To review**). The figures are the queue as the check saw it, so a digest
delivered hours later still reports what actually tripped the threshold. The
link opens the review queue for anyone holding `apply_knowledge`; a recipient
without that capability lands on their own insights in the same place, since
the review queue is not a surface they can act on.

**Preferences.** A recipient chooses how the Knowledge review kind is emailed
in their own Settings, or turns it off through the unsubscribe link the email
carries like any other; the alert still reaches their Inbox. Removing a person
or persona from the alert's settings is how an operator stops telling them.

## Connection revocation alerts

A connection's OAuth credential is authorized once, in a browser, by one
person. Everyone else reaches the upstream through it without ever seeing that
sign-in. When the upstream rejects the refresh, the platform discards the
credential and every call through that connection fails needing
reauthorization -- and until this existed, nobody was told. The revocation was
written to the connection's auth-event history and shown on its OAuth status
card, both of which answer an operator who already knows to ask.

This is the one auth surface where the person holding the credential is
deliberately not the person using the connection day to day, which is exactly
why that person is not watching the status card. On a scheduled script there
is no person at all: the run comes back with an empty or partial answer that
reads like data rather than like an outage.

**Before a sign-in ends.** When it is known until when a sign-in holds, the person
who signed in and the people of this alert are told before: 7 days before the end,
or in the last quarter of a shorter sign-in. Nobody is told twice of the same end.

**Who is told, and when.** The moment the credential is discarded, the
platform emails the identity that authorized the connection. The email names
the connection and the upstream, says when the refresh failed and what the
upstream returned, and links to the Connections page, where reconnecting it
restores access.

One email per revocation, not one per rejected call: the revocation is
recorded as an open row, and a connection that already has one is not
announced again. Authorizing the connection again deletes that row, so a
later revocation is news.

**Escalation.** The premise of the first email is that its recipient may be
unreachable -- the reason [proactive refresh](../auth/oauth-gateway.md) exists
at all. A connection is a tenant asset, so a revocation nobody has acted on
after the operator's window is raised with the addresses the operator named.
That email says whose authorization lapsed and how long it has been, so the
reader knows why it reached them rather than the person who signed in.
Open revocations are checked for escalation every minute;
`MCP_PLATFORM_CONNECTION_ALERT_INTERVAL` (a duration such as `2s`) overrides
that, for a local stack proved against in seconds.

![Admin Settings: the Connection sign-in section](../images/screenshots/light/admin-admin-settings-connection-alert-light.webp#only-light)![Admin Settings: the Connection sign-in section](../images/screenshots/dark/admin-admin-settings-connection-alert-dark.webp#only-dark)

Admins configure it in the portal under **Admin > Settings > Connection
sign-in** (`/portal/admin/settings/connection-revocations`), or via the REST
API:

| Field | Description |
|-------|-------------|
| `enabled` | Master switch for these emails. Off, the revocation is still recorded in the history of the sign-in and shown on the connection's page, and nobody is told. |
| `escalate_after_hours` | How long a connection stays revoked before the escalation is raised (1-720, default 24). |
| `recipients` | [Who the alert tells](#who-an-alert-tells). The people and personas are told when it escalates; the channels are posted to at once, when the credential is discarded or an assertion is refused, and again when it escalates. The connection is a channel post's [key](#repeating-alerts-key). Naming nobody is the default and means no escalation: the person who authorized the connection is still told, and nobody else is. |

```
GET /api/v1/admin/settings/connection-alert    read the window and recipients
PUT /api/v1/admin/settings/connection-alert    update them
```

**The three ways a credential is discarded.** The email says which one it was,
because they ask the reader for different things. The upstream rejected the
refresh (the email carries the RFC 6749 code it returned, such as
`invalid_grant` for a revoked refresh token or `invalid_client` for a client
secret that no longer works); the connection held no refresh token to renew
with; or the refresh deadline the upstream had disclosed passed before the
renewal. Only the first is a rejection, and the email never reports one that
did not happen.

**Escalation policy.** The sweep stamps each revocation as it escalates it, in
the same statement that selects it, so exactly one replica raises a given
escalation and it is raised once. It also re-checks the credential table
before mailing anyone: a connection that holds a credential again is never
escalated, whatever the bookkeeping row says.

**A refused `jwt_bearer` assertion.** A connection on `oauth_grant: jwt_bearer`
holds no stored credential: it signs an assertion with a key the upstream
registered and exchanges it at the token endpoint. When the endpoint refuses it
(`invalid_grant`, `invalid_client` or `unauthorized_client`), every call
through the connection fails until the upstream is fixed, which is the same
incident, and it is told through the same row and settings with three
differences. Nobody signed in to authorize the connection, so the alert goes to
the configured `recipients` at once rather than after the window, and is never
escalated; with nobody named nothing is recorded, so the first refusal after
an operator names someone is announced. The email
says the upstream refused the signed assertion, quotes the upstream's
`error_description`, and names the causes an operator fixes at the upstream
(an unapproved key or integration user, or clock skew) instead of asking
anyone to reconnect. And the row is cleared by the first exchange the upstream
next accepts, on whichever replica makes it, because there is no callback to
clear it. See [OAuth JWT bearer grant](api-gateway.md#oauth-jwt-bearer-grant-rfc-7523).

**Preferences.** Both emails are the Connections kind: a recipient chooses how
it is emailed in their own Settings, or turns it off through the unsubscribe
link the email carries, and the alert still reaches their Inbox.

## Scheduled run failures

A managed script's run that nobody was present for, one that a schedule, an
incoming webhook event (#2332), a new version of a file, a change in a project or
an approval started, that fails emails the script's owner, also when it was
stopped at its time limit and could have sent nothing itself:
they are accountable for the automation and can fix it. The email names the
script and what started the run (subject "Failed: ..."), why the run failed, the head of its error and
the tail of its log, and links to the run's page. A run the platform refused
because the script was disabled, deprecated, superseded or made a library
after the run was queued has cause `refused` and says nothing in the script
failed (#2876). A run somebody started with `run_script` reports its failure
in the answer they are already reading and sends nothing.

A failing automation is one incident, not one email per run. The failed
scheduled run that starts it is the one emailed; the scheduled runs that fail
while it continues are counted and send nothing, so a script that fails every
five minutes overnight sends one email, not dozens. The next run of the script
that succeeds, scheduled or started by hand, ends the incident and sends one
**recovered** email (subject "Resolved: ..."): the run that succeeded, when the failing began and how long
it lasted, how many runs failed, and the cause, the error line naming the failure and the link of
the run that began it. A single failed run followed by a success therefore
sends exactly two emails. The failure says further failed runs are not
announced only where the incident was recorded; with none recorded every
failure is told, and the alert says nothing about holding the next ones. A canceled run neither starts nor ends an incident;
a run failed because its worker was lost counts as a failure.

It says that the latest run succeeded. It does not say that what the
failed runs left undone was redone: that happens only if the script redoes it,
and the email says so. The incident is kept in the database
(`script_failure_incidents`), so it survives a restart and a failure on one
replica pairs with the recovery on another. It agrees with the session-start
notice about which automations are failing (#1934): both end a failure at the
next succeeded run.

The owner is always told. An operations team that watches a chat channel, or
a persona that should hear of every failing automation, is named here, once
for every script:

| Field | Description |
|-------|-------------|
| `recipients` | [Who the alert tells](#who-an-alert-tells) beside the owner: the failed run that starts an incident, and the run that recovers it. The script is a channel post's [key](#repeating-alerts-key), and the recovery is posted under its own key, so a failure's repeat window never holds back the recovery that ends it. |

```
GET /api/v1/admin/settings/script-run-alert    read the recipients
PUT /api/v1/admin/settings/script-run-alert    set them
```

In the portal it is **Admin > Settings > Failed runs**
(`/portal/admin/settings/run-failures`). The post is authorized as the platform, as the email is:
naming the channel here is the authorization, and no persona is consulted.

### Leveled alerts: webhooks and storage

Two alerts judge a condition at a warning and a critical level and tell
[the recipients](#who-an-alert-tells) their settings name: the webhook receiver's conditions (#2149, **Admin > Settings >
Webhooks**, `/api/v1/admin/settings/webhook-alert`, see
[Inbound Webhooks](webhooks.md#alerts)) and storage filling up (#2148,
**Admin > Settings > Storage**, `/api/v1/admin/settings/storage`, see
[Storage Capacity](storage.md#alerts)). A person, or a persona's member, is
told once when a condition starts or moves to another level, and once when it
ends. A condition is posted to a channel every evaluation
under a key carrying its level and when that level began,
`<condition key>:<warning|critical>:<unix time>`, so the channel's
[repeat window](#repeating-alerts-key) holds back the repeats of one episode,
while a move to critical, or a condition that clears and comes back, posts at
once. A condition that was alerting and is not alerting now is posted once
more, saying how it ended (#2876):

| Title | When | Key |
|-------|------|-----|
| `Resolved: <title>` | The pass checked the condition under the settings it began under, and it is gone. | `<condition key>:resolved:<unix time>` |
| `No longer checked: <title>` | The pass no longer checks it, and the body says why: its webhook source was disabled or deleted, its replica is gone or stopped reporting, its schema's drift could not be checked, its connection was removed, its store left the storage report or its capacity could not be read. | `<condition key>:unchecked:<unix time>` |
| `No longer alerting: <title>` | The alert settings were saved after it began, so it may have ended because a threshold was raised or a rule turned off rather than improved; the body says when they were saved. | `<condition key>:settings:<unix time>` |

A store or replica a pass could not read keeps the condition it had rather
than ending it. What was
alerting is kept in the database (`alert_conditions`), so a restart, or the
next evaluation running on another replica, still sends the resolution.

## Who notify is for

`notify` tells the people who use the platform, and the people who run what is
built on it, about something. An application or a site mails its own customers
through a connection to its own email service (#3576).

| Message | Sent with |
| --- | --- |
| A site's owner is told that someone filled in the contact form | `notify` |
| The team is told that a job failed or a report is ready | `notify` |
| A customer is told that an order was placed or shipped | the application's email service connection |
| A person who filled in a form gets a confirmation | the application's email service connection |
| Subscribers get the site's newsletter | the application's email service connection |

The email service is an `api` connection, and a script calls it with
`platform.call("api_invoke_endpoint", ...)`: the mail goes out under the
product's own name and domain, through the account the product has with its
provider. `notify` with an address that nobody in the user directory has is
refused, naming that connection, and an email channel mails only the fixed list
an administrator entered. The built-in knowledge page
`platform-application-email` has the connection and a script that confirms a
form submission.

## Notification channels

![Admin Settings: the Channels section](../images/screenshots/light/admin-admin-settings-channels-light.webp#only-light)![Admin Settings: the Channels section](../images/screenshots/dark/admin-admin-settings-channels-dark.webp#only-dark)

A **channel** is an operator-configured destination that is not one person: a
Slack channel, a Mattermost channel, an incoming webhook, or a named list of email addresses. A managed script posts what it found to one, a person in a
session asks the agent to send to one, and the portal offers the same action
on an asset.

Channels are configured in the portal under **Admin > Settings > Channels**
(`/portal/admin/settings/channels`), or through the REST routes below. Nothing about a channel lives in
YAML.

### Kinds

| Kind | Delivers through | Needs | Carries |
| --- | --- | --- | --- |
| `slack` | `chat.postMessage`, with files through `files.getUploadURLExternal` and `files.completeUploadExternal` | an api connection with `base_url: https://slack.com/api`, `auth_mode: bearer` and the bot token as its `credential`; the target channel id; the bot invited to that channel | a title, a markdown body Slack renders, up to 5 files in the message's thread, and a link |
| `mattermost` | `POST /api/v4/files`, then `POST /api/v4/posts` | an api connection holding the bot token, and the target channel id | a title, a markdown body, up to 5 files, and a link |
| `webhook` | one POST to the connection's base URL: `{"text": ...}` (`format: text`, the default), or a JSON envelope (`format: json`) | an api connection whose base URL is the webhook URL, with any secret part as its `path_secret` | `text`: a title and a text body, each attachment and the link appended as a line. `json`: every field, the body whole, the attachments by link, and the sender's `data` |
| `email` | the deployment's mail server | one to 20 recipient addresses | a subject, the body rendered from markdown, up to 5 files as attachments, and a link button, in the branded template |

### A channel holds no credential

The two HTTP kinds name an **api connection** rather than storing a token.
That is the whole security model of a channel:

- The bot token is the connection's `credential`, encrypted at rest by the
  platform's field encryptor like every other upstream credential, and rotated
  in one place.
- The outbound client is the connection's, with its TLS material, its timeouts
  and the platform's User-Agent.
- **Who may send to a channel is whoever may reach its connection.** A persona
  denied the connection is denied the channel: it is not listed to them and
  cannot be sent to. Restricting a channel to fewer people means giving it its
  own connection. No new persona dimension was added.

An `email` channel names no connection, so there is no upstream authorization
to inherit, and it is reachable by anyone who can send at all - as the
built-in portal destination is reachable by every script.

### What is sent

A **document**: a title, a markdown body, an optional link back to whatever
produced it, and up to five attachments. Each kind shows as much of it as it
can and falls back to an excerpt plus the link past its own cap, so a long
report always arrives as a summary and a pointer rather than as a wall or a
truncation.

| Kind | The body | Files | Cap |
| --- | --- | --- | --- |
| `email` | rendered to HTML (headings, tables, lists, code, links, strikethrough) in the branded template; the plain-text part carries the markdown as written | attached as MIME parts | the queue's 256 KiB |
| `slack` | a header block with the title, a `markdown` block Slack renders into its own headings, tables, lists and code, and a context block with the link | uploaded, then shared into the message's thread | 12,000 bytes of markdown; a 150-character header |
| `mattermost` | the title as a heading, then the markdown, which Mattermost renders | uploaded to the channel and attached to the post | 16,000 bytes |
| `webhook` (`text`) | the title and the markdown as text | each named on its own line with its link | 12,000 bytes |
| `webhook` (`json`) | the body whole in the envelope | named with their links in `attachments` | the queue's 256 KiB |

A cut ends on a paragraph boundary where one is near, and the attachments
named by link and the document's own link always survive it: they are added
after the cut, not before.

The email body is rendered by [goldmark](https://github.com/yuin/goldmark)
with its default renderer, which writes no raw HTML from the source (an HTML
tag in a sender's markdown arrives as an omission comment) and drops a
`javascript:` link, so nothing a sender writes becomes markup of its own.

#### Attachments

An attachment names a portal asset or a managed resource. A queue row carries
the reference and never the bytes; the worker reads the file when it delivers:

- **An asset** is sent at the version it had when the message was queued, so
  editing the asset afterwards does not change what a queued message sends.
- **A resource** is sent as it is when the message is delivered.
- **A preview** is an asset's light tile image. `notify action=publish`
  attaches it on its own when the asset has one, so a chat reader sees what
  the report looks like before opening it.

Who may attach a file is decided when the message is queued, against the
sender: an asset they can read, a resource they can read. The worker acts for
nobody and checks nothing, which is why the check cannot wait for it. A file
over 8 MiB, or one that can no longer be read (deleted since it was queued),
is sent as its link instead; it does not fail the message.

#### Repeating alerts: `key`

A monitor whose condition stays true would post on every schedule tick, which
is what gets a channel muted. A send that names a **key** is held back when
the same key was posted to the same channel inside the channel's
`repeat_after` window (default 1 hour): it is counted on the key and not
queued, and the sender is told so (`suppressed: true`). The next send with the
key after the window goes through, opening with a line that says how many
repeats were not posted and since when:

> 4 repeats of this alert since 2026-10-10 09:00 UTC were not posted.

A send may pass `repeat_after` to lengthen the window for its key (`"6h"`);
a value shorter than the channel's own is ignored, so a sender can make an
alert quieter, never louder. The key, the count and the window are decided by
the database in the transaction that writes the message, under a per-channel
lock, so two replicas sending the same alert at once post it once. A key's
record is purged with the queue's retention, once its window has long ended.

A daily channel's posts are not keyed: a day's posts are already one bulletin.

#### Hourly cap

Every channel has a `max_per_hour` (default 60), counted in sends across every
replica: an email channel's send is one send however many recipients it fans
out to. A send past the cap is refused, and the refusal names the cap; nothing
is queued and the history records nothing. A send held back by its key does
not count.

#### Daily channels

A channel with `mode: daily` delivers once a day, at the deployment's
digest hour (`notifications.digest_hour`, or `digest_hour_utc` where that is
not set). A chat or text webhook channel posts the
day's documents as **one bulletin**: each document's title, its first
paragraph and its link, titled `<channel>: daily bulletin, <n> updates`. It goes
out at the digest hour with what arrived since the last one, so it claims no
day. A bulletin of documents of more than one type is typed `bulletin`. Attachments
are not carried in a bulletin; each item's link is where its files are. A
`json` webhook still receives each document as its own envelope, because a
system wants each event. An email channel's recipients get the day's documents
in the branded digest, each as its first paragraph and link.

Every send is an ordinary row in the same queue every email uses: claimed by
the same worker, retried on the same backoff, purged on the same retention,
and visible in the same delivery history. There is no synchronous send path,
so an upstream outage is a retry rather than a failed script.

An `email` channel fans out at enqueue to **one row per recipient**, so a
person on an operator's list keeps everything a person has: their own delivery
mode, their own digest window, and the unsubscribe link in the footer. One
person opting out silences nothing for anybody else. A send says how many of
the list it did not reach (#2743): the `notify` result's `opted_out` and its
detail ("accepted for 2 of 3 recipients of "sales"; 1 has opted out of email
and was not sent it"), the run log line a script's post writes, the run page's
posts ("1 of 3 recipients opted out of email", from `opted_out` on
`GET /api/v1/portal/scripts/{id}/runs/{runID}/posts`), and the Channels page,
which names each email channel's opted-out recipients (`opted_out` on the
admin channel routes).

### Delivery lists

An `email` channel marked **Delivery list** (`delivery_list: true`, #2743) is
a fixed list an administrator keeps of mailboxes outside the platform, such as
the addresses a scheduled data file is sent to at a client. Every address
listed receives every message as it is sent, whatever notification
preferences the address has: the administrator's list decides, and removing
an address is how sending to it stops. Its messages carry no preferences line,
no unsubscribe link and no `List-Unsubscribe` or `List-Unsubscribe-Post`
header, so neither a person nor a mail client can stop the feed while the
sender sees it accepted. A daily digest made only of such rows carries no
footer; one that also holds a person's own notifications keeps it. Only an
email channel can be a delivery list; the admin API refuses it on another
kind. Pair it with `link=None` on `platform.notify` so the message carries no
button to a portal page its readers cannot sign in to.

### Reply-To

A message's Reply-To says where a reader's **Reply** goes (#2903). An
`email` channel sets a default with **Reply-To** in its editor (`reply_to` on
the admin channel routes), and a sender sets one for one message: `reply_to`
on the `notify` tool's `action=send`, or on `platform.notify`. A script that
alerts on a contact form passes the visitor's address, so the site owner
answers the visitor with **Reply**:

```python
platform.notify(
    channel = "email-site-forms",
    title = "New contact form: " + values["subject"],
    body = values["message"],
    reply_to = values["email"],
)
```

The sender's value wins, then the channel's, then the deployment's
`portal.reply_to`; with none of them the header is left off and replies go to
the sender address. Messages are always sent **from** the deployment's own
address, so SPF, DKIM and DMARC are unaffected.

A Reply-To is one plain address: no display name, no angle brackets, no list,
no line break, no character that is not printable, at most 254 characters. The
value often comes from a public form, so anything else is never written into a
header. The admin API refuses such a channel default. A sender's value that is
not one plain address is left off rather than refused, so a bad value typed
into a form never stops the alert: the message is sent with the channel's
Reply-To, and the tool's answer says why, such as `reply_to held a line break,
so it was not used; sent with the channel's Reply-To, web@example.com`. The
answer never repeats the value. The run's page shows the Reply-To each email
post carried and, when the script's was not used, why.

Slack, Mattermost and webhook channels send no email, so they ignore a
sender's `reply_to` (the answer says so) and the admin API refuses one as a
channel default. A daily channel's bulletin carries a Reply-To only when every
post in it took the same one. The run's recording keeps the value as the
script gave it, so a script test asserts on
`testing.outputs().notifies[0]["reply_to"]`.

A failure that retrying cannot fix - a deleted channel, a revoked bot token, a
chat channel the bot was never invited to - fails the row at once rather than
five times, and the upstream's own words are recorded on it.

### A webhook for a system: `format: json`

A `webhook` channel with `format: json` posts one envelope per notification,
for a system that routes on fields rather than a person reading a chat client:

```json
{
  "id": "ntf_48213",
  "type": "script.finding",
  "occurred_at": "2026-09-30T14:02:11Z",
  "deployment": "ACME Data Platform",
  "channel": "ops-events",
  "title": "Restock delayed for 12 stores at reorder point",
  "body": "markdown body as sent",
  "link": "https://platform.example.com/portal/automations/.../runs/...",
  "source": {"kind": "script", "script": "mcp:script:...", "run_id": "..."},
  "data": {"stores": [3, 7, 12]}
}
```

- `id` is the queue row's, the same on every retry of that row, so a receiver
  deduplicates on it. A test send has an id of its own each time.
- `type` is what produced it: `script.finding` (a script's
  `platform.notify`), `script.published` (`platform.publish`),
  `notify.sent` and `notify.published` (a person's `notify` call),
  `platform.feedback` (an agent's [platform feedback](tools.md#platform-feedback)
  post, whose `data` is the post's fields), `platform.alert` (one of the
  platform's own alerts: a leveled condition and its end, a failed or
  recovered automation, a revoked connection, a queue past its threshold),
  `api.change` and `api.warning` (an API catalog spec's change report and an
  upstream's warning), `feedback.posted` (a General feedback post),
  `bulletin` (a daily bulletin of mixed types), or `test` (**Send a test**). A
  document with no type is `document`; before #2876 the platform's alerts
  arrived as `notify.sent`, a person's send. A receiver routes on it.
- `source` is a script's reference and run, or `{"kind": "user"}`.
- `data` is the sender's structured payload, verbatim: `notify action=send
  data=...` or `platform.notify(..., data=...)`, JSON of at most 64 KiB. A
  `text` channel, a Mattermost channel and an email channel ignore it.
- `deployment` is the portal's brand name.

**Signing comes from the connection.** The channel holds no secret: with
[`auth_mode: hmac`](api-gateway.md#hmac-signing) on its connection, every
delivery is signed, and with `hmac_id_header` set the envelope's `id` is sent
in that header too, covered by the signature. **Send a test** delivers a `test`
envelope through the same path, so a receiver's signature check is proved from
the editor.

A receiver verifies the signature over the raw body, drops an `id` it has seen,
and routes on `type`. For a connection with `hmac_preset: platform`:

```python
import hashlib, hmac, json, time

def receive(headers, raw_body, secret, seen):
    ts = headers["X-Timestamp"]
    if abs(time.time() - int(ts)) > 300:
        return 401
    want = "sha256=" + hmac.new(secret.encode(), f"{ts}.".encode() + raw_body, hashlib.sha256).hexdigest()
    if not hmac.compare_digest(want, headers["X-Signature"]):
        return 401
    event = json.loads(raw_body)
    if event["id"] in seen:
        return 200
    seen.add(event["id"])
    if event["type"] == "script.finding":
        open_ticket(event["title"], event["data"])
    return 202
```

Another deployment's [inbound webhook source](webhooks.md) receives the
envelope as a table when it is configured with `event_id_path: $.id` and
`event_type_path: $.type`: a retried delivery is one event after compaction.

**What the upstream answers.** Any 2xx is delivered. A `429` or a `503` is
retried, after the `Retry-After` it sends when it sends one, up to the queue's
longest wait (32 minutes). A `410 Gone` fails the row at once, recording that
the receiver asked for no more deliveries. Any other 4xx fails at once with an
excerpt of the upstream's answer.

### Sending

| Surface | How |
| --- | --- |
| A person in a session | the `notify` tool: `action=list`, then `action=send` (to a `channel`, with optional `target`, `data`, `attachments`, `key`, `repeat_after` and `reply_to`, or to [`people`](#messages-to-people)) or `action=publish` (with optional `target`, `access`, `expires_in`, `key` and `repeat_after`) |
| A managed script | `platform.notify(channel, title, body="", link=<the run's page>, data=None, key="", repeat_after="", attachments=None, target="", reply_to="", people=None)` and `platform.publish(channel, name, message="", key="", repeat_after="", access="", expires_in="", target="", people=None)` |
| A person in the portal | **Share** on an asset they own, under **Share to a Channel**: the channel, who can open the posted link, and an optional message |
| An administrator | **Send a test** in the channel's menu, which delivers immediately and reports what the upstream said |
| The platform | the [review-queue](#review-queue-alerts), [connection revocation](#connection-revocation-alerts) and [scheduled run failure](#scheduled-run-failures) alerts, to the channels each names |

`attachments` takes a list whose entries are an asset id, an asset's portal
URL, a resource id or `mcp:resource:` reference, or an object naming
`asset_id` or `resource_id` with an optional `name`; the two forms may be
mixed. A string that could be either an asset or a resource id is tried as an
asset first. An object may also carry `"scan": true`, which has the
deployment's [file scanner](file-scanning.md) check the file when the message is
sent and again when it is delivered (#3032); an infected file, or one the
scanner gives no verdict on, is not sent.

`notify` is an ordinary tool, so persona allow lists, the per-session rate
limit and audit apply to it unchanged. A script's send is the run's principal,
holding the roles its version author held, and is refused in a draft run
without `allow_writes` - a message in somebody else's chat client is not
something a rehearsal may leave behind. A script's post links back to the run
that produced it unless the script names its own link; `link=None` or
`link=""` sends no link and no **Open** button (#2743), for an email read by
people with no account here. The `notify` tool sends no link unless one is
given. The run's page lists every post the run made, with whether it was
delivered and how many recipients opted out.

### Messages to people

`notify` and a script's `platform.notify` and `platform.publish` also take
`people` in place of `channel` (#3044): one address or name, a list of up to 50
of them, or a string holding a JSON list. The message goes to each person's
Inbox, and by email as they chose for **Messages**.

```python
platform.publish(people=["dana@example.com", "Sam Lee"], name="Weekly store report", key="weekly")
```

In a script, `name` is the name `platform.export` saved the asset under, in
this run or an earlier one (#3065), or an asset's id or portal address. A name
finds only the script's own outputs: another script's output of the same name
is never published, and a name the script has none under fails the run with the
outputs it has. The same holds for a publish to a channel.

**Who may send.** The persona's [Messages to people](../personas/overview.md#messages-to-people)
setting, off until an administrator turns it on; administrators always may, and
an external persona never may. `action=list` answers `message_people` and
`people_per_hour` for the session asking.

**Who it is from.** Always a person: the one signed in, or the one an
automation acts for. The message shows their name and, for an automation, its
name, and a reply to the email goes to them. A session signed in as nobody,
such as an API key with no mailbox, sends none.

**Who it can reach.** People in the platform's user directory, found by any
address they sign in with or by name. An entry that matches nobody, matches
several people, or is a person set to No access refuses the whole message, and
nobody is told. The sender may name themselves: an automation that sends its
owner their report reaches them. A name is looked up among at most 100 matches; when the directory holds more, the message is refused and asks for the address, because another person of that name may be among those not read.

| Parameter | With `people` |
| --- | --- |
| `title`, `body`, `link`, `attachments` | as for a channel. A script's message carries no link unless it names one, since the run's page is not the recipients' to open. Attachments need the persona's sharing permission, and travel with the email; the Inbox does not show them |
| `key`, `repeat_after` | as for a channel, with a window of at least the default, held for this person and this automation |
| `access` | `action=publish` only: `share` (the default) or `existing`, below |
| `target`, `data`, `reply_to`, `expires_in` | refused: they apply to a channel |

**Publishing an asset** sends its title, its excerpt and the link to its page
to the people who can open it. `access=share` first gives view access to each
person without it, when the caller could share the asset with them (its owner
or an administrator, whose persona allows sharing); `existing` gives none.
The people who already have access are its owner and those it is shared with, by
a share to the person, their persona or a collection holding it. An
administrator opens every asset, but a publish does not count that as access: an
administrator recipient is given a share like anyone else (#3100), and finds the
asset in Shared with me. A person who already has access keeps exactly the access they had. Anyone who
still cannot open the asset is told nothing of it, and the answer's `not_sent`
names them with the reason. A publish that reaches nobody, because it was held
back by its key, was over the cap or failed, takes back the access it gave. An
automation that publishes with `access=share` on a schedule gives access again
on its next run to a person whose share was revoked; publish with
`access=existing` to leave access to its owner.

**How many.** One person's messages, and all of their automations' messages
together, reach at most `notifications.people_per_hour` people an hour (100 by
default), counted across replicas. A message that would pass it reaches nobody.

The answer lists `recipients`, each with the person, how they are emailed
(`immediate`, `daily` or `off`) and, for an asset, whether their access was
`held` or `given`. A run's page shows the same for every message the run sent,
with what became of each email and who it was not sent to. A message that
reached nobody is in the run's log alone.

### A bot's chat channels

A `slack` or `mattermost` channel names the api connection holding a bot
token, and its `target` is optional. With a target, it is a fixed destination
that agents, scripts and alerts post to. Without one, it stands for the bot:
`notify action=list` reports, under each such channel's `targets`, the chat
channels its bot is in, read from the upstream on each list (Slack
`users.conversations`, public and private channels, or public ones alone when
the token lacks `groups:read`; Mattermost, the open and private channels of
every team the bot is on). A send or publish names one of them as `target`,
and a send to a channel with no target of its own that names none is refused.
A `daily` channel collects one bulletin for one chat channel, so it needs its own target and takes none per post. One immediate channel per workspace is enough: the person posting chooses among the
channels the bot was invited to, and a channel the bot joined a minute ago is
offered on the next list. A target outside the bot's channels is refused.
Channels on one connection share one bot, so each lists the same chat
channels: the list reads them once per connection however many channels
deliver through it, and the portal's **Post to a channel** offers each chat
channel once, posted through the channel whose own `target` it is when there
is one, so that channel's limits apply, and otherwise through the first channel
that lists it (#2770).

### Who can open a published link

`notify action=publish` (and `platform.publish`) takes `access`, who the posted
link opens for (#2088):

| `access` | The link posted | Who may choose it |
| --- | --- | --- |
| `signed_in` (default) | a link share any signed-in user opens, with no expiration; posting the same asset to the same place again reuses it | the asset's owner, or an administrator, whose persona allows sharing |
| `public` | a link share anyone with the URL opens until `expires_in` (required, e.g. `168h`) | the same |
| `existing` | the asset page, which opens only for the people who already have access | anyone who can read the asset |

The share a post creates is an ordinary link share with origin `channel_post`
and `posted_to` naming where it went (`#general (slack)`): it is listed in the
asset's shares, and revoking it stops the posted link from opening. A post
that was held back by a repeat key, or refused, revokes a share it created.
The result reports `access`, `share_id` and, for a public link, `expires_at`.

![Share dialog: Post to a channel](../images/screenshots/light/user-asset-share-to-channel-light.webp#only-light)![Share dialog: Post to a channel](../images/screenshots/dark/user-asset-share-to-channel-dark.webp#only-dark)

In the portal, **Share** on an asset its owner holds offers **Post to a
channel** (#2241, #2291): the chat channels each bot is in and the other
channels the person reaches, **Anyone who can sign in** or **Anyone with the
link** with when it stops working, an optional message, and a preview of what
the channel will see. When the channel shows files (Slack, Mattermost, email)
the dialog says everyone in it sees the preview image and, for a text item, the
start of its content. A post is listed under **Posted to channels** in the
Share view, where **Remove** stops its link opening. The post is the same tool
call: the portal opens an in-process session as the signed-in person and calls
`notify`, so the channels offered, the persona rules, the rate limit and the
audit row are the tool's. A persona without the [sharing
permission](../personas/overview.md) has no Share action, and the channel
routes answer it 403.

### REST

| Route | Does |
| --- | --- |
| `GET /api/v1/admin/notification-channels` | list every channel, and the kinds this deployment delivers to |
| `GET /api/v1/admin/notification-channels/{name}` | read one |
| `PUT /api/v1/admin/notification-channels/{name}` | create or replace one |
| `DELETE /api/v1/admin/notification-channels/{name}` | remove one |
| `POST /api/v1/admin/notification-channels/{name}/test` | deliver a test through the channel's own transport |
| `GET /api/v1/admin/notification-channels/{name}/status` | what the channel has done recently: when it last delivered, the last failure still recorded against it, its sends in the last hour against its cap, what is waiting, and the repeats its keys are holding back |

Every route is admin-only and audited. The write routes answer 405 in file
config mode, as every other admin configuration surface does. The settings
page shows each channel's status under its name.

The portal routes are the signed-in person's, and each is a `notify` call made
as them:

| Route | Does |
| --- | --- |
| `GET /api/v1/portal/channels` | the channels the person can share to, with each bot's chat channels under `targets`; 403 for a persona without sharing |
| `POST /api/v1/portal/assets/{id}/channel-shares` | share an asset to a channel: `{"channel": "...", "target": "...", "access_mode": "authenticated" or "public", "expires_in": "168h", "message": "..."}`; creates the link share and posts its URL; 403 for a persona without sharing |
| `POST /api/v1/portal/channels/{name}/send` | post a message (`{"title": "...", "body": "...", "link": "..."}`) |
| `GET /api/v1/portal/scripts/{id}/runs/{runID}/posts` | the posts one run made, each with its channel, title and status (`sent`, `failed`, `queued`), and for an email post its `reply_to`, `reply_to_from` (`sender` or `channel`) and `reply_to_refused`. A message to people has no channel: `recipients` lists each person with their `email` (`sent`, `queued`, `daily`, `failed`, `off`), its `error` and their `access` (`held`, `given`), `not_sent` who it did not reach and why, and `asset_id` and `asset_version` what it published; readable by the script's owner, an administrator and whoever requested the run |

A refusal from the tool answers 400 in the tool's own words, and its per-session
rate limit answers 429.

#### Slack

The bot needs `chat:write`, and `files:write` for attachments, and must be
invited to the channel (`/invite @<bot>`). Slack answers a refusal with HTTP
200 and `ok: false`, so the platform reads that envelope: `ratelimited`,
`internal_error`, `service_unavailable`, `fatal_error` and `request_timeout`
retry, and every other code fails the message at once with the next step an
operator takes (`not_in_channel` says to invite the bot, `missing_scope` names
the scope, a revoked token says to reinstall the app). An answer that is not a
Web API envelope means the connection's `base_url` is not
`https://slack.com/api`.

A message's files are uploaded before it is posted and shared after it: an
asset's preview image into the channel itself, the line under the message,
so everyone in the channel sees it without opening a thread, and every other
file into the message's thread. The bot needs `channels:read` (and
`groups:read` for private channels) for its channels to be listed. The bytes go only to an
upload address on the connection's own domain (`files.slack.com` for
`slack.com`). A share that fails after the message was posted fails the
delivery saying so, rather than retrying and posting the message twice.

### Local development

`make dev` runs both upstreams a channel can be exercised against:

- **mailpit** on `http://localhost:8025` - every email the dev stack sends
  lands there, and the stack points SMTP at it automatically.
- **mattermost** on `http://localhost:8065` (`admin@example.com` /
  `Dev-Password-1`) - seeded with a team, an `ops-alerts` channel and a token,
  and registered as the `mattermost-dev` api connection with an `ops-alerts`
  channel over it. An `ops-email` channel is registered too.
- **Slack**, when `dev/.slack-env` (gitignored) holds `SLACK_TEST_BOT_TOKEN`
  and `SLACK_TEST_CHANNEL_ID` for a workspace of your own: the stack registers
  a `slack-dev` connection and channel over it. No Slack server runs locally,
  so without the file there is no Slack channel.

## User notification preferences

Each person manages their own preferences in the portal under **Settings >
Emails** (their own settings, not admin), or through the self-scoped
REST API. A person can only ever read or write their own preferences, and they
decide email alone: everything addressed to the person reaches their Inbox
whatever they say (#2906).

Each kind has its own choice: **At once** (one email per event, the default),
**Daily summary** (one email per day) or **No email**.

| Kind | `categories` key | What it covers |
|------|------------------|----------------|
| Shares | `share` | An asset, collection, prompt, file or site shared with you. |
| Feedback | `comment` | Comments, status changes, validation requests and their answers on threads about what you own or is shared with you, and on threads you took part in; comments on a project's page, epic or work item that you follow; and new topics of a project and replies in the topics you take part in. |
| Mentions | `mention` | Someone names you with an @-mention. |
| Chats | `chat` | A [chat](../portal/chat.md) has a message you did not read within 15 minutes: every one of a direct chat, and in General or a project's channel the ones that name you, or what you chose there (#3602, #3603, #3768). One email for what is new, which says who wrote and never what. |
| Assigned to you | `assigned` | Someone, their agent or their automation, gave you a work item (#3756). See [Work given to a person](#work-given-to-a-person). |
| Budgets and goals | `budget` | What is recorded on a project you lead, an epic you own or a work item assigned to you reached a percentage of its budget or goal (#3738). See [Budgets](projects.md#budgets). |
| Approvals | `approval` | A request for you to decide (access to an item you own, an administrator's approval), the answer to yours (#2876), what a reviewer decided about an insight your assistant noted, and the approvals queue waiting past its threshold. |
| Alerts | `alert` | The platform's alerts you are named on, directly or through a persona, that are none of the kinds here: storage, webhooks, application databases, API changes and platform feedback among them. |
| Automations | `script_run` | A run of your automation failed, and when it recovered; a vendor library your automation loads lost its trusted connection. |
| Connections | `connection_auth` | A connection you authorized lost its credential, or one you are named on was not reauthorized. |
| Knowledge review | `review_queue` | The knowledge review queue went unworked. |
| Verification | `verification` | The Verified badge on an asset you verified or own expires within a week. |
| Channels | `channel` | Posts to an email channel you are on. |
| Messages | `message` | Someone, or their automation, sends you a message or a report by name (#3044), or an asset that yours uses was moved to Trash. |

What can be undone for 10 minutes is told when they are over, and not at all when
it was undone: a changed status, a request to validate, the answer that it is
solved, and a decision about an insight. The answer that it is not solved is told
at once, and so is a decision an assistant made with `apply_knowledge`.

**Account** has no choice: an administrator changing how you sign in, such as
adding an address, is always emailed, so a change you did not make reaches you.
**Every kind** sets them all at once, and shows a choice only when every kind
agrees. A person with no stored preferences is emailed every kind at once.
What a person chose before per-kind preferences existed carried over when the
platform upgraded: delivery mode Off became Off for every kind, a switched-off
category Off for its kind, and Daily became Daily for every kind that was on.
When Messages was added, a person whose other kinds were all Off, or all Daily
digest, got the same choice for it.

![Settings: email by kind](../images/screenshots/light/user-settings-light.webp#only-light)![Settings: email by kind](../images/screenshots/dark/user-settings-dark.webp#only-dark)

```
GET /api/v1/portal/notification-prefs
PUT /api/v1/portal/notification-prefs   {"categories": {"mention": "daily", "share": "off"}}
```

A `PUT` changes the kinds it names and leaves the rest. Both responses carry
`categories` (every kind with its choice), `inbox_retention_days` (how long the
Inbox keeps a notification, from [configuration](#configuration)) and
`delivery_available`, a read-only boolean derived from the stored SMTP
settings: false when SMTP has never been configured, when it is disabled, or
when its host is empty. It exposes no SMTP detail, so it is safe for a
non-admin caller, and it is the signal the Settings page uses to grey the
choices out, saying that everything still reaches the Inbox, rather than
offering live controls over email nothing can send. Stored preferences are
untouched while delivery is unavailable; they take effect as soon as an admin
configures SMTP. Admins see the same note with **Set up email**, a link into
**Admin > Settings > Email**, and that section itself states the consequence
of leaving delivery off: triggers keep writing rows, which reach the Inbox, and
their email expires unsent after 7 days.

Preferences are keyed by bare email address, so they also apply to share
recipients who have no platform account. Because such a recipient cannot
reach the Settings page, every notification email carries an unsubscribe
footer link that works without signing in: it opens
`GET /portal/notifications/unsubscribe?tok=...&c=<kind>`, which verifies an
HMAC token bound to the recipient address and renders a confirmation page.
For an email of one kind the page offers **Stop these emails**, **Send one daily email instead** and **Stop all emails**; for a daily email of several kinds, or a link
sent before per-kind preferences, it offers **Stop all emails** and **Send one daily email instead**. Each can be taken back on the same page with **Turn on again**.
Either way the page says notifications keep reaching the Inbox. The GET itself records
nothing: corporate mail security layers (Safe Links, Proofpoint, and similar)
prefetch URLs in message bodies, and since the token is a bearer credential a
mutating GET would let a recipient's own mail infrastructure silently opt
them out. Confirming submits a form `POST` to the same URL, which turns email
off for that kind, or every kind but Account. The kind in the link is not
signed: the token alone proves the mailbox received the email, and its holder
may turn off any of that address's email, so a changed kind grants nothing.
The token is minted with a key derived from the browser-session signing key,
so only a holder of the emailed link can opt an address out. Opting out stops
notification emails only; one-time view links requested from a share's landing
page are transactional (the recipient asks for each one) and still send.

The same token URL is emitted as an RFC 8058 one-click unsubscribe header
pair (`List-Unsubscribe` and `List-Unsubscribe-Post`) on every message that
carries the footer link, which Gmail and Yahoo require of bulk senders. A
mail provider acting on the header sends `POST` to the same endpoint with
body `List-Unsubscribe=One-Click`; the server turns email off for the
email's kind (every kind but Account when the link names none) and returns a
bare status with no page. Providers fire this only on a real user
action in their own UI, so it is not exposed to scanner prefetch.
Transactional sends (one-time guest links, admin SMTP tests) carry neither
the footer nor the headers, and neither does a [delivery list](#delivery-lists)'s
message (#2743).

Somebody without an account turns emails on again on the same page, from the last
line of any email they still have.

### Work given to a person

Whoever becomes the assignee of a work item, when it is created or later, in the
portal, through `manage_project` or by an automation, is told under **Assigned to
you** with who gave it, the item and its project, and the notice opens the item
(#3756). Nobody is told what they gave themselves, also through their own agent, and
nobody is told who cannot open the project. The owner of an epic is not told.

- One call that gives a person many items is one notice with their number. To take
  all of a call it appears about two seconds after the last of them.
- Before its email or desktop alert, each notice is judged again: it is not sent
  when the item is no longer theirs, is archived or in Trash, or when they cannot
  open the project any more. Somebody taken off the team does not see it in their
  Inbox either.
- Who gives an item back within 10 minutes of taking it from the same person tells
  them nothing.
- At most 30 notices an hour from one person to another are emailed. The rest are
  in the Inbox.

## Desktop alerts

In Plexara Desktop the portal also alerts through the operating system while the app
is open (#3752). **Settings > Desktop alerts** has a person's choices, which are the
same on all of their computers:

| Choice | `desktop/alerts` field | At the start |
|---|---|---|
| Alert me about | `kinds`: `mention`, `chat`, `assigned`, `comment`, `approval`, `message`, `share`, `script_run` | All but Shares and Automations |
| Quiet hours | `quiet`: `on`, `from` and `to` as times of day, `zone` as a time zone | Off, 19:00 to 07:30 |
| Show the message in the alert | `show_message` | On |

Quiet hours are every day in the time zone they were set in, over midnight when they
end earlier than they begin. What is not alerted to is in the Inbox all the same,
and an alert is not repeated when they end. With the message hidden an alert has who
wrote and nothing else: the server does not send the text to the app.

An alert is decided by the server, when the notification reaches the Inbox and again
when the app reads it. Nothing alerts that the Inbox does not show the person at that
moment, or that they have read. An alert has at most 100 characters of a title and
300 of a text, and opens a page of the portal. A connection that was lost for at most
five minutes makes up for the alerts of that time.

**Send a test** alerts every computer that has the app open, whichever replica it is
connected to, and names them.

```
GET  /api/v1/portal/desktop/alerts?tz=America/Chicago
PUT  /api/v1/portal/desktop/alerts        {"kinds": ["mention", "assigned"], "show_message": false}
GET  /api/v1/portal/desktop/alerts/{id}   one alert, 404 when it is not to be shown
POST /api/v1/portal/desktop/alerts/test   {"sent_to": ["Dana-MacBook-Pro"]}
```

## Sharer control over the share email

A share addressed to a person or a persona tells its recipients by default.
The share dialog calls it **Tell them**, and says before **Share** who will be
told: the people chosen, or how many people a persona reaches. Each recipient
gets an Inbox row, and email by their own preference for Shares; past 200
people a persona's members get the Inbox row only, and the dialog says so. The
sharer can change two things at the moment they share, from the dialog or the
API:

- **`notify`** (`*bool`, omitted means notify): `false` shares quietly. No
  row is written, so nothing reaches anyone's Inbox and no email is sent; the
  share itself is created exactly as it would be otherwise, and the recipient
  finds it in Shared with me. The recipient's own preferences still apply when
  notification is on, so this only removes the sharer's ability to force one.
- **`message`** (optional, 500 characters): a plain-text note from the
  sharer, rendered in the email as a quoted block attributed to them. It is
  never persisted: it travels with the one notification the share produces
  and is stored nowhere, so a share created with `notify: false` carries no
  note anywhere.

The note is plain text and is checked as such at validation time: markup and
links are rejected with a 400 rather than escaped and delivered. Escaping
alone would stop a note from rendering as markup, but a plausible-looking
link inside a trusted platform email is a phishing vector however it is
encoded. Rendering escapes as well, so the two defenses are independent.

```
POST /api/v1/portal/assets/{id}/shares
{"shared_with_email": "colleague@example.com", "notify": false}

POST /api/v1/portal/assets/{id}/shares
{"shared_with_email": "colleague@example.com",
 "message": "Here's the Q3 revenue breakdown you asked about"}
```

Recipient addresses are accepted in both the bare form and the
`Example User <user@example.com>` form mail clients put on the clipboard;
only the bare address is stored, lowercased. A value that names no single
routable address is refused with a 400 instead of being stored raw, which
previously produced a share matching no signed-in user and a notification
addressed to a string no mail server would route. The share dialog applies
the same rule as the field loses focus, so what the sharer sees is what will
be stored and mailed.

A share addressed to a person carries no expiration: it grants that person
access until the owner revokes it. `expires_in` belongs to a public link
alone -- there the URL is the credential, and a bounded life limits what a
forwarded copy is worth -- so it is required for `access_mode: public` and
refused everywhere else, rather than silently resolved either way.

## Delivery history

The admin's Delivery history and each person's Notifications read the same
rows. Both are bounded by the retention pass below: they show recent history,
not an archive, and both state the effective window.

**Admin (Dashboard > Delivery history, `/portal/admin/audit/delivery`)** lists
every email and channel post with its subject, whom it went to, its kind, its
status and what happened: the try it was sent on, when the next one is, or why
it was not sent. A message opens beside the list with the reason in words and
what was kept of the error, and one that failed can be sent again. A row
kept for the Inbox alone was never sent, so it is not listed. When many
messages failed for the same reason, a note above the list says so. Each
channel in **Admin > Settings > Channels** links to its own history
(`/portal/admin/audit/delivery?f.ch=<name>`). Addresses with the old names of
the tab, `#delivery` and `#notifications`, still open it. The routes sit
behind the admin persona gate:

```
GET /api/v1/admin/notifications?status=failed&recipient=user@example.com
GET /api/v1/admin/notifications?channel=ops-alerts
GET /api/v1/admin/notifications/stats
```

A message to a notification channel names its channel in the list, and opened,
it says how many repeats its key held back before it went through.

![Dashboard: Delivery history](../images/screenshots/light/admin-admin-audit-delivery-light.webp#only-light)![Dashboard: Delivery history](../images/screenshots/dark/admin-admin-audit-delivery-dark.webp#only-dark)

**Each person (Inbox > Notifications)** sees every notification addressed to
them, emailed or not (#2906): what it was about, who did it, the excerpt and
when, newest first, filtered by kind or to the unread ones, kept for
`notifications.inbox_retention_days` (90 by default), which the list states.
Opening a row marks it read and opens what it is about: a thread opens in
place, anything else on its page. The endpoint is self-scoped server-side --
the authenticated caller's address is the only recipient it queries, and
there is no parameter to widen it:

```
GET  /api/v1/portal/notifications?category=mention&unread=true
GET  /api/v1/portal/notifications/unread-count
POST /api/v1/portal/notifications/read      {"ids": [12, 13]}   (no ids: all)
POST /api/v1/portal/notifications/read      {"item_id": "<thread, asset, collection or prompt id>"}
```

**Inbox > Timeline** draws the same notifications by kind and time, over the
person's own work and dates ahead (#3598); see [Timeline](../portal/feedback.md#timeline).
It reads the same rows under the same conditions, so what the list leaves out is
neither drawn nor counted.

The unread count and list read the rows themselves, so a reply or a mention
reaches a person in the portal whether its email was sent, failed, was turned
off or was never possible (#2512). The Inbox's Notifications tab and the Inbox
entry in the bar carry the count; opening a row, or **Mark all read**,
marks it read. Opening what a notification is about marks it read too,
however the person got there: a thread, asset, collection or prompt opened
from an email's link or anywhere in the portal marks their unread rows about
it read (`item_id`). A status change on a thread is listed only once its undo
window has closed, and never when it was undone inside it. Rows written
before the read state existed are read. An id belonging to someone else
changes nothing.

The person's view deliberately says nothing about delivery: no status and no
error text. A failed send fails for reasons belonging to the platform's mail
infrastructure (host names, credentials, relay refusals), which the recipient
can act on none of, and the notification is in front of them either way.

## Branded emails

Emails are responsive, table-based HTML (broad email-client compatibility)
with a plaintext alternative part. They carry the deployment's brand name
linked to the portal, the implementor footer when configured, deep links to
the shared or discussed item (`portal.public_base_url` must be set for
links to render), and a link to the recipient's notification preferences.
A notification about a thread links to the thread on its item's page
(`/portal/assets/<id>#thread-<thread id>`, and the same on a collection,
prompt or knowledge page), which opens with that thread showing, so
following the link marks the notification read (#2906); a General thread
opens in the Inbox (`/portal/feedback#thread-<id>`), and a topic of a project
on its own page (`/portal/projects/<id>/discussions/<topic>`).
When `portal.terms_url` or `portal.privacy_url` is set, the footer also
renders the corresponding legal link; useful when the portal runs on a
different domain than the mail From address, since it gives recipients and
content filters body links that associate with the sending identity. When
`portal.about_text` or `portal.support_contact` is set, a small help/about
block renders below the legal links in both the HTML and plain text parts
of every mail type (an email support contact links as `mailto:`, an
http(s) URL links directly): it gives first-contact recipients context
about the sender and lifts short image-bearing messages out of the
low-text band content filters penalize. When `portal.reply_to` is set,
every outgoing message carries it as the Reply-To header so recipient
replies reach a monitored mailbox instead of bouncing off a no-reply From
address. Like the rest of the email branding these are YAML config, owned
by the implementor rather than the runtime admin settings, so fully
managed deployments keep them out of admin hands. Each message's
`Message-ID` domain is taken from the configured From address rather than
the server hostname, so IDs resolve to the sending domain in containerized
deployments.
Share links for assets and collections use the token viewer; prompt shares
link to the in-app prompt page. The emailed link is not a bearer credential:
a share addressed to a person is restricted to that person, so the viewer
resolves it only once the recipient is signed in (or opens a one-time guest
link requested from the share's landing page), and forwarding the message
grants nothing.

One-time guest link emails are a separate, transactional send: rendered
through the same branding but delivered directly rather than queued, so they
are never deferred into a daily digest and are not gated on notification
preferences. They exist only because the recipient pressed the request
button on the share page.

## Configuration

Notifications are enabled by default whenever a database is configured. The
YAML section controls only the enqueue/delivery machinery; the SMTP
connection itself is admin-configured at runtime as described above.

```yaml
notifications:
  enabled: false            # opt out of email notifications entirely
  digest_hour: 7            # hour (0-23) daily digests are sent, in portal.timezone
  inbox_retention_days: 90  # how long a person's notifications are kept in their Inbox (default: 90)
  people_per_hour: 100      # how many people one person's messages may reach in an hour (default: 100)
```

`digest_hour` is an hour in the time zone `portal.timezone` names (default UTC)
and stays that hour when the clocks change. Without it `digest_hour_utc`, an
hour in UTC, decides (default: 13). A `digest_hour` that is not from 0 to 23,
or a `portal.timezone` that is not the name of a time zone, stops the start.

`inbox_retention_days` unset, or below one day, is 90. It bounds every row
addressed to a person, emailed or not; a channel's posts keep the 30-day
delivery retention below. `people_per_hour` unset, or below one, is 100; it
bounds [messages to people](#messages-to-people), an automation's counted with
those of the person it acts for.

## Delivery semantics

- Immediate rows are picked up as soon as they are queued (LISTEN/NOTIFY)
  or within the worker's 30 second poll fallback.
- A delivery attempt is bounded by a 2 minute lease; if a worker dies
  mid-send, the row returns to claimable state and another replica picks it
  up.
- Failed sends retry up to 5 times with exponential backoff (30s doubling
  to a 32 minute cap), then are marked failed with the error recorded on
  the row.
- When SMTP is unconfigured or disabled, queued rows simply wait without
  burning retry attempts; configuring SMTP later delivers the recent
  backlog.
- Retention bounds the table, in an hourly pass. A row addressed to a
  person is kept for `inbox_retention_days` (90 by default) whatever its
  email did; its email, unsent after 7 days, is marked failed ("not sent
  within 7 days") rather than sent late, so enabling SMTP months into a
  deployment does not deliver an ancient backlog, and the notification stays
  in the Inbox. A channel's sent and failed posts are purged after 30 days,
  and its unsent posts are dropped after 7.
  `MCP_PLATFORM_NOTIFY_PURGE_INTERVAL` (a duration such as `5s`) runs the
  pass more often, for a local stack proved against in seconds; it changes
  how often the pass looks, never how long a row is kept.
- A per-actor rate limit (burst of 30, 6 per minute sustained, per
  replica) bounds how much outbound email one account can generate;
  excess events are dropped with a log line, never a request failure.
  An alert the platform raises is charged to no actor: its channel's
  hourly cap and repeat window bound it, so the repeats a leveled alert
  sends every pass can never use up a budget and drop the resolution
  that follows them.
