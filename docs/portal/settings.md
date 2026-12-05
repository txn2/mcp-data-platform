---
description: "Your own settings: which kinds of notification are emailed and when, and the API keys you hold."
---

# Settings


![Settings: email by kind of notification](../images/screenshots/light/user-settings-light.webp#only-light)![Settings: email by kind of notification](../images/screenshots/dark/user-settings-dark.webp#only-dark)

The Settings page (user section of the sidebar) holds per-user preferences.
The **Notifications** section decides which notifications are also emailed
(#2906): everything you are told stays in your Inbox for 90 days by default,
whatever you choose here. Each kind (Shares, Feedback, Mentions, Approvals,
Alerts, Automations, Connections, Knowledge review, Verification, Channels)
is emailed **Immediately**, in a **Daily digest** or not at all (**Off**);
**Every kind** sets them all at once. **Account** has no choice: a change to
how you sign in is always emailed, so one you did not make reaches you. Every
kind is emailed immediately until you change it, and a change saves as it is
made; one that fails says so and puts the choice back. With no mail server
configured the choices are greyed out and the section says everything still
reaches your Inbox. See [User notification preferences](../server/notifications.md#user-notification-preferences).

## Profile

![Profile: the account this session is signed in as](../images/screenshots/light/user-profile-light.webp#only-light)![Profile: the account this session is signed in as](../images/screenshots/dark/user-profile-dark.webp#only-dark)

The sidebar's footer names the account you are signed in as, above **Sign Out**: your email (or user ID for an account with none) beside an avatar of its initials, or the avatar alone with the account in its tooltip when the sidebar is collapsed (#2215). It opens **Profile** (`/portal/profile`), which shows your email, user ID, persona, roles, whether you are an administrator, and whether you signed in with single sign-on or an API key, with a **Sign Out** button. It changes nothing about the account and shows no token or key.

## API Keys

The **API Keys** section holds the keys you have issued for your own account.
Some clients cannot sign in through your identity provider and can only send a
bearer token; a key issued here authenticates as you, with the roles you hold,
so what you do through such a client is yours and is here when you come back to
the portal.

Issuing one takes a name and an expiration, and nothing else: the key is yours
and carries what you carry, so there is no access to choose. It never expires
unless you pick a lifetime. The key value is shown once, in a copy-now banner,
and is never readable again — the platform stores only its hash.

The list holds every key issued against your account, including any an
administrator issued for you: these are the credentials that can act as you, so
they are all here and any of them can be revoked. Revoke a key and it stops
authenticating at once, on every replica. Administrators can see the keys you
hold on Admin > API Keys and revoke them too; they never see a key's value.

A request that authenticated with an API key cannot issue, list or revoke keys
here: this page acts on the strength of your being signed in, so a key you hold
cannot quietly make itself another one through it. Administrators manage keys on
Admin > API Keys, which is a different surface with its own rules -- a
credential carrying an admin role reaches it, an API key included.

What you were told is in your Inbox's **Notifications** tab, emailed or not
([Inbox](feedback.md)).

