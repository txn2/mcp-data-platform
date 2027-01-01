---
description: API keys and the people directory.
---

# Keys and Users

Who and what may reach the platform: the keys programmatic callers present, and the people it knows.

## Keys

**Admin > Keys** lists the API keys that programs sign in with: whom each belongs to, what it can act as, when it was last used and when it ends. A key that is refused or can do nothing says why in its row, and **Show them** lists only those.

![Keys](../images/screenshots/light/admin-admin-keys-light.webp#only-light)![Keys](../images/screenshots/dark/admin-admin-keys-dark.webp#only-dark)

**New key** asks for a name, whom the key belongs to, what it can do and when it ends. Before the key is made the form says what it could use, and warns when it could do everything or nothing.

- A key of a **program** gets a persona, or roles.
- A key of a **person** signs in as that person. It has what they have, also when that changes, unless it gets roles of its own. Only people who have signed in can be chosen. See [API keys](../auth/api-keys.md#keys-issued-against-a-user-account).

![New key](../images/screenshots/light/admin-admin-key-create-light.webp#only-light)![New key](../images/screenshots/dark/admin-admin-key-create-dark.webp#only-dark)

The key is shown once, to be copied. Closing the window without copying asks first. **Replace** makes a new value for the same key, and the old one stops working. **Delete** takes one or several keys away after a question that says who used them. Keys from the configuration file are only changed there.

Two kinds of key are pointed out until you have looked at them, and **Confirm** ends that:

- A person's key that was made while their address was not verified. It does not work. Ask the person whether it is theirs. Confirm it if it is, and delete it otherwise.
- A program's key from before v1.200.0 that has a contact address. It acts as itself, not as that person. If the program should act as the person, make a key that belongs to them. See [the contact of a key](../auth/api-keys.md#the-contact-of-a-key).

A key whose name begins with `user:` was made before that beginning was kept for the keys that people make themselves. It still works. Its page says to replace it by one with another name.

## Users

**Admin > Users** lists the people the platform knows, with their personas, what gives them those, and their last sign-in. Everyone who signs in is added with the name and roles that the sign-in system sent. People without a persona can use nothing, and the page says how many there are.

![Users](../images/screenshots/light/admin-admin-users-light.webp#only-light)![Users](../images/screenshots/dark/admin-admin-users-dark.webp#only-dark)

- **Add users** adds one person, or several addresses pasted at once, before they have signed in, with personas if you like. Those who are here already stay as they are.
- Personas can be added, and **No access** set or cleared, for several people at once. The question names them and says what changes.
- The page of a user shows their personas, roles and email addresses, what they own, and what they can use. **Check a permission** answers for a tool, a connection or a part of the portal whether they can use it, which persona allows it and by which rule.

- **Desktop app** on that page lists the computers on which the user is signed in to [Plexara Desktop](../server/desktop-app.md), when the app is turned on (#3720). **Remove** signs one out. The user can sign in there again; **No access** prevents that.

Users need a database. See [People](../personas/people.md) for how personas, roles, **No access** and addresses count.

### External users

An external user is a person outside the organization: an account in the identity provider given a role that resolves to an [external persona](../personas/overview.md#external-personas) (#2290). They sign in like anyone else and are recorded in the directory on their first sign-in. The list shows the persona that their roles give, marked **External**, as they are in the share dialog's person picker and in the audit drawer.

An external person sees only what is shared with them or with their persona, and their own folder; they leave feedback on shared threads, change their own notification settings, and, when their persona allows [uploads](../personas/overview.md#uploads-by-external-people), upload files to their own folder. People whose persona has External files at **View** or **Manage** reach those folders under **External files** on the Resources page.

