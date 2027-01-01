---
description: "Your own settings: what is emailed to you and when, your addresses, your API keys, and your profile."
---

# Settings


![Settings: email by kind of notification](../images/screenshots/light/user-settings-light.webp#only-light)![Settings: email by kind of notification](../images/screenshots/dark/user-settings-dark.webp#only-dark)

The Settings page, opened from the account menu, holds your own choices. Each
one is saved at once and says so beside it; one that could not be saved goes
back to what it was.

**Emails** decides what is also sent to you by email (#2906): everything you
are told stays in your Inbox for 90 days by default, whatever you choose here.
Each kind is sent **Immediately**, **Daily summary** or as **No email**. Shares,
Mentions, Assigned to you, Feedback, Budgets and goals, Approvals and Messages are about you and your work;
Automations, Connections and Verification are about what you look after;
Alerts, Knowledge review and Channels reach you only if an administrator chose
you. **All notifications** sets every kind, and **Undo** takes that back. **Account**
has no choice: a change to how you sign in is always emailed, so one you did
not make reaches you. Until you choose, every kind is sent at once. A portal
with no mail server says that it cannot send email yet. See
[User notification preferences](../server/notifications.md#user-notification-preferences).

**Desktop alerts** decides what Plexara Desktop alerts you to while it is open
(#3752), once for all of your computers: which kinds, the hours of every day it stays
quiet, and whether an alert shows the message or only who wrote. Quiet hours stay in
the time zone you set them in, which the page names, and what comes meanwhile is in
your Inbox. **Send a test** alerts each computer that has the app open and names them.
See [Desktop alerts](../server/notifications.md#desktop-alerts).

**Email addresses** lists the addresses you can sign in with, and which of
them your emails go to. An administrator adds or removes one.

**Desktop app** lists the computers on which you are signed in to Plexara
Desktop, with the last time each was used (#3720). **Remove** signs one out, for
example a computer that you lost. A link opens the page to set up the app
on another one. The part is there when your organization uses the app. See
[Desktop App](../server/desktop-app.md).

## Profile

![Profile: the account this session is signed in as](../images/screenshots/light/user-profile-light.webp#only-light)![Profile: the account this session is signed in as](../images/screenshots/dark/user-profile-dark.webp#only-dark)

Your picture at the top right opens the account menu, which names the account you are signed in as: your email, or your user ID for an account with none (#2215). It opens **Profile** (`/portal/profile`), with your email address, how and when you signed in, whether you are an administrator, and the personas you have, with what each lets you use and why you have it. **Request more access** sends the administrators a request. **Show support details** adds your user ID and roles, ready to copy. When an administrator named you to enter the password of a mailbox, you enter or replace it here, and the portal tries it at once. A password is never shown again.

When your sign-in service says that it has not verified your address, every page says so and names the address. Until it is verified, things owned by or shared with that address are not open to you.

A section that your access does not include says so in its place, and you can ask for it there.

## API keys

**API keys** holds the keys you have issued for your own account.
Some clients cannot sign in through your identity provider and can only send a
bearer token; a key issued here authenticates as you, with the roles you hold,
so what you do through such a client is yours and is here when you come back to
the portal.

**New API key…** asks for a name and how long it works, and nothing else: the key
is yours and carries what you carry, so there is no access to choose. The key is
shown once, and the page asks before you close it without copying it. It cannot
be read again: the platform stores only its hash.

The list holds every key issued against your account, including any an
administrator issued for you: these are the credentials that can act as you, so
they are all here, with when each was last used, and any of them can be revoked.
A key set in the server's configuration file is the exception. Revoke a key and it stops
authenticating at once, on every replica. A key that was made while your address was not verified can be marked
**Confirm**: it does not work until you say that you made it. Delete it if you did
not. Administrators can see the keys you
hold on Admin > Keys and revoke them too; they never see a key's value.

A request that authenticated with an API key cannot issue, list or revoke keys
here: this page acts on the strength of your being signed in, so a key you hold
cannot quietly make itself another one through it. Administrators manage keys on
Admin > Keys, which is a different surface with its own rules -- a
credential carrying an admin role reaches it, an API key included.

What you were told is in your Inbox's **Notifications** tab, emailed or not
([Inbox](feedback.md)).

