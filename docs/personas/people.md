# People

A person's personas come from the roles their identity provider sends, and an
administrator can add more in the platform. This page covers what an
administrator can decide about a person, in the portal under **Admin > Users**
and through the admin API under `/api/v1/admin/people`:

- holding every persona their roles grant, rather than one (`personas.combine`)
- personas assigned in the platform, which are added to what the identity provider's roles give
- roles assigned in the platform, which a person presents beside the identity provider's
- **No access**, which refuses every request the person makes
- addresses that sign in as the person, and which one is primary

## Holding several personas

By default a person whose roles match several personas gets the one with the
highest priority ([Role Mapping](role-mapping.md#multiple-role-matching)). With
`personas.combine: all`, they hold every persona their roles grant:

```yaml
personas:
  combine: all        # priority (default) or all
```

An administrator can change it at run time under **Admin > Settings > Personas**
(`PUT /api/v1/admin/settings/personas`). The saved value applies on every
replica and wins over the file's. Before saving, the page shows who the switch
would change and what they would gain or lose, from the roles each person
signed in with last (`GET /api/v1/admin/settings/personas/preview?combine=all`).

What a person holding several personas can do:

| | Rule |
|---|---|
| A tool call | Allowed only when **one** persona they hold allows the tool, the connection and the API route together. Holding a tool through one persona and a connection through another does not allow the call. |
| `tools/list`, visible connections | Everything any persona they hold allows. |
| Portal areas | The highest level any persona they hold gives. |
| Shares, grants, endpoint callers, secrets | Anything shared or granted to any persona they hold. |
| Agent context | Every held persona's prefix and instructions, in priority order, each once. |
| Service account | A caller is one when any persona they hold is. |
| External personas | A person whose roles grant an external persona holds that persona alone. |

The audit log records the persona that allowed each call (`allowed_by`) and
every persona held (`personas`). The `persona` column keeps the
highest-priority one.

A persona name may not contain `+`: the platform joins the names of held
personas with it.

## Personas assigned in the platform

An administrator can assign a person personas on their page in
**Admin > Users** (`PUT /api/v1/admin/people/{email}/personas`). From their
next request, the person holds what their identity provider roles grant
(combined as `personas.combine` says) **and** every persona assigned to them.
**Remove** beside a persona added by hand takes it away, after a question that
says what the person can no longer use; they keep what their identity provider
grants (`DELETE .../personas` takes all of them away).

| Sign-in | Holds |
|---|---|
| The identity provider says the address is verified | What their roles grant, and every assigned persona |
| The identity provider does not say so | What their roles grant, and nothing assigned |
| Set to **No access** | Nothing |

An assignment never takes access away, so assigning a smaller persona does not
narrow what a person reaches. To take access away, change their roles in the
identity provider or set them to [No access](#no-access).

- An administrator can add someone who has not signed in yet
  (`POST /api/v1/admin/people`), with or without personas. They get the
  assigned personas on their first sign-in, once their identity provider says
  the address is verified.
- External personas cannot be assigned: they come only from identity provider roles.
- The platform refuses any change that would leave nobody able to reach the
  administrator persona.
- An address is matched only when the identity provider sends
  `email_verified: true`. A person signing in without that claim keeps
  what their roles grant and gets neither assigned personas nor their aliases.
  Their page lists the assigned personas as **Does not count** and says why
  (`email_verified` in the API). An API key they issue themselves from such a
  sign-in gets nothing assigned either, and is for that account only
  ([a key made while the address was not verified](../auth/api-keys.md#keys-issued-against-a-user-account)).
- A person whose roles grant an external persona holds that persona alone,
  whatever is assigned to them.
- The page lists each persona with where it came from: the identity provider
  role that gives it, or who assigned it and when.
- A role an identity provider sends that starts with `platform-persona:` is
  ignored and logged. The platform reserves that prefix.

Assignments live in the database and are not read from the configuration file.

### An address that is not verified

When the identity provider sends `email_verified: false`, the address may be
somebody else's, so it does not stand for the person who signs in. They keep
what their roles grant and everything recorded under their user id: their
assets, collections, files and sessions. Nothing that names the address reaches
them: no prompt, automation, site or project of its owner, no share, team, access
request or approval, and no mail. The platform gives them an address of their own
instead, for example `dana.example.com-3f2a...@unverified.local`, and their
name and account menu show the address that is not verified and why things are
missing. `GET /api/v1/portal/me` answers it in `unverified_email`. Nobody reads
the made address: in the portal, in emails and in the names a site shows, other
people see the name with "(address not confirmed)", and a page that refuses the
person names the address they signed in with. Only the API, the tools and the
audit log hold it.

- A provider that sends no such claim is trusted, as before. Such a person is
  only not given assigned personas and aliases.
- Some providers send `false` for every account an administrator made. Mark the
  addresses as verified there (in Keycloak: the user, **Email verified**), so
  that it sends `true`. It counts from the next sign-in. An app the person
  connected before, such as Claude, keeps what the provider said on that day
  until it is connected again.
- Where only an administrator adds accounts to the provider, nobody can sign in
  with an address of their own choice. Set
  [`auth.oidc.trust_email: true`](../auth/oidc.md#addresses-that-are-not-verified)
  and every address it states counts as verified, whatever it says of it.
- The last word of a provider counts for the sign-ins and tokens that say
  nothing. After a `false`, leaving the claim out changes nothing for that
  account: only `true` does.
- API keys the person made for themselves go with them: they act under the
  address of their own, and under theirs again once it is verified.
- **No access** given to a person holds under both addresses, before and after the
  address is verified. The automations and endpoints they own under either one do
  not run, unless another account is known by the stated address.
- An automation that reads its caller gets the address of their own, too.
- What the person makes meanwhile and that is owned by an address, such as a
  prompt or a site, belongs to the address of their own. It does not move when the
  address is verified: an administrator can change its owner.

## Roles assigned in the platform

Some things are granted to a role rather than a persona, such as an automation
a role may run. When a person's identity provider does not send the role, an
administrator can give it to them on their page in **Admin > Users**, under
**Roles** (`POST /api/v1/admin/people/{email}/roles` with `{"role": "..."}`),
and takes it away there (`DELETE .../roles/{role}`).

- From their next request the person presents the role beside the ones their
  identity provider sends.
- A role a persona lists gives that persona, combined with what the person's
  other roles grant as `personas.combine` says. Personas assigned to them stay
  either way.
- A persona that lists a role shares its folder and prompts with everyone who
  holds the role, whatever persona they hold.
- Before the role is added the form says what it gives (`GET
  .../roles/check?role=`, which changes nothing): which
  personas the role would add, whose folders it opens, and the automations
  granted to it (at most 50), or the refusal an add would meet.
- A role starting with `platform-persona:` is refused, by the API and by the
  form, because that prefix marks assigned personas. So is a role
  an identity provider would not send. A role is 1 to 128 letters, digits and
  `. _ - :`.
- Under **No access** a person presents nothing. An address the identity
  provider has not verified picks up no assigned role. An API key that carries
  its own roles keeps exactly those.
- Removing a role is refused when it would leave no administrator. The same rule
  holds for every other way: a persona's roles, its order and its deletion, a
  person's personas, roles, access and addresses, a change of several people at
  once, and an undo. Somebody who was invited and has not signed in yet does not
  count.
- Each add and remove is recorded in the audit log as `people.add_role` or
  `people.remove_role`, naming the person and the role.

The identity provider's roles stay listed on the page, apart from the assigned
ones, and are not changed here.

## No access

**No access** (`PUT /api/v1/admin/people/{email}/no-access`) refuses every
request from the person on their next one, whatever their identity provider
says:

- the portal, agents and the admin API
- API keys bound to them
- runs of automations they own or authored, and requests to their endpoints
  (answered `503 this endpoint is not available`)

Nothing they own is deleted or moved. Clearing it (`DELETE .../no-access`)
restores their access on their next request.

## Addresses

An administrator can add addresses that sign in as a person
(`POST /api/v1/admin/people/{email}/addresses`). Signing in through one opens the
person's account: everything they own, everything shared with them, and their
personas. The audit log keeps the address that signed in (`signed_in_email`).

- An alias is an address the person already receives things at. What is
  addressed to it follows the person in the same transaction: its active
  shares (assets, collections, prompts, resources, folders), the saved views
  shared to it, and the sites shared to it, a site grant the person already
  holds keeping the stronger level and every environment either opened. A
  directory entry an administrator added for the address that never signed in
  is removed, with the personas assigned to it; the person keeps their own. A
  key issued to an alias is bound to the person and authenticates as them.
- Anything shared to the address after it is an alias is stored under the
  person's address.
- An address is refused only when someone has signed in with it, since it is a
  person of its own and two people who signed in are never combined, or when
  it is already another person's primary address or alias.
- **Check** (`GET .../addresses/check?address=`) answers what adding an address
  would move, or the refusal it would meet, and changes nothing. The Add
  address dialog shows it before the administrator confirms, and the audit row
  of the add records what moved.
- The person is emailed at their primary address when an address is added.
- **Make primary** (`PUT .../primary`) chooses the address the platform shows and
  emails. Records stay under the address the person started with, so nothing is
  moved or rewritten.
- The primary address cannot be removed: make another primary first.
- A person chooses which of their addresses their notifications go to under
  **Settings** (`PUT /api/v1/portal/me/notify-to`). It is their primary unless
  they choose another.

## How it takes effect

Each replica holds who is assigned (personas and roles), refused and aliased in memory. It reloads
when PostgreSQL notifies it of a change (`people_changed`), and once a minute in
case a notification was missed. Until the first load succeeds, every person is
treated as having no roles; an API key bound to nobody keeps its own roles.

## Effective access

A person's page shows their access (`GET /api/v1/admin/people/{email}/access`):
every tool and connection, which persona grants each, the rule that does it, and
why each other persona does not. It also names a call the person cannot make
even though they hold the tool and the connection, each through a different
persona.

A persona's **People** tab (`GET /api/v1/admin/personas/{name}/people`) lists
who it is assigned to, the roles that give it, and who holds it together with
another persona.
