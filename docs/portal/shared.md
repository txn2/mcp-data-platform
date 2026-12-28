---
description: "Shared With Me: the work other people have shared with you."
---

# Shared With Me

Work other people have shared with you. The conversation that happens on it is
[Feedback](feedback.md).

Items that other users share with you appear in the corresponding pages, filtered by ownership scope:

- **Assets**: **Shared with me** over the list of Assets, with the owner of each and what you can do with it on its page
- **Collections**: **Shared with me** over the list of Collections
- **Resources**: the library **Shared with me** holds the files that people shared with you
- **Prompts**: prompts shared with you appear in the Prompts page's **My prompts** list with who shared them. These are real runnable prompts: your agent can invoke a shared prompt over MCP as `shared-<name>`, or resolve it by name with `manage_prompt use`

![Shared Assets](../images/screenshots/light/user-assets-shared-light.webp#only-light)![Shared Assets](../images/screenshots/dark/user-assets-shared-dark.webp#only-dark)

The **Shared with you** widget of [Home](home.md) lists all four kinds together,
the last shared first, with who shared each item, whether you can view or edit
it, and **New** on what you have not opened. It reads one route (#3661):

```
GET /api/v1/portal/shared-items?kind=asset&kind=file&unopened=true&limit=5
```

`kind` is `asset`, `collection`, `file` or `prompt`, given once for each and left
out for all. `unopened=true` keeps what you have not opened, and `limit` is 20
when left out and at most 200. Each of the `items` has `kind`, `id`, `name`,
`shared_by`, `shared_at`, `permission` (`viewer` or `editor`) and `new`. A share
with your persona counts like one with your address, and an item shared more than
once is listed once, with its latest share. An item open to everyone or by a link
is not listed, nor is one whose share ended or was revoked, or that was deleted.
A person of an external persona reaches the route too and is told of no prompt.
Files and prompts shared before the platform counted who opens them are not
marked as new.

Click a shared asset to open it:

![Shared Asset](../images/screenshots/light/user-shared-asset-light.webp#only-light)![Shared Asset](../images/screenshots/dark/user-shared-asset-dark.webp#only-dark)
