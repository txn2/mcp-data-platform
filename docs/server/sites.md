# Sites and pages

The platform serves two kinds of browser traffic on hostnames other than its
own: an application's browser pages, and static sites with environments. Both
go through one serving layer that routes by `Host` and sits outside the
platform's routes, so a request to a site or page origin never reaches a
portal, admin, MCP or API route, and a request for any other hostname passes
through untouched.

People run sites from the portal's **Sites** section and agents through
`manage_site`. Both act through one service, so they cannot disagree about who
may do what.

## Publish, promote and roll back

Two buttons sit on every environment card, and they do different things:

- **Publish** turns files into a new release and puts it in `dev`. It is the
  only way a release is made.
- **Promote** makes no new release. No files are sent and nothing is rebuilt:
  the next environment serves, unchanged, the release the environment before it
  serves, so what reaches `prod` is exactly what was checked in `dev` and
  `stage`.
- **Roll back** returns an environment to a release it served before.

With `manage_site`, a change reaches `prod` on a site with a `stage` in three
calls:

```json
{"command": "publish", "site": "marketing", "files": [{"path": "index.html", "content": "<h1>Spring</h1>"}]}
{"command": "promote", "site": "marketing", "to": "stage"}
{"command": "promote", "site": "marketing", "to": "prod"}
```

The publish makes release N in `dev`; each promote moves that same release N
one environment along.

## Agents work in dev, people use what was promoted

`dev` is where a site is changed. Every publish, patch and in-place edit lands
there and nowhere else, whether a person or an agent makes it, and nothing
anyone relies on is served from it. You change `dev`, review it at its address,
and **promote** the exact release to an environment people use, such as `stage`
or `prod`. Those environments are read-only: they move only by promote and
rollback, with approval where an environment requires it. A publish, an overlay
or a patch aimed at one is refused, naming `dev` and `promote`, even for an
administrator.

A new site starts with two environments: `dev`, and `prod`, which holds the
main address. `dev` is always first and `prod` always last; an environment
between them is placed when it is created and can be moved later, and a release
moves one environment at a time, from `dev` to `prod` (see
[Environments and promotion](#environments-and-promotion)).

Access is decided per **address** (#2619):

- **Every address on the pages domain** (the main address and each
  `<site>--<env>`) is **private**: it asks for the platform's sign-in and opens
  only for administrators, the site's owner, the people who manage the site, and
  whoever the environment is shared with. Anything finer is the site's own
  business, using the identity the platform hands it (see
  [Inside a private environment](#inside-a-private-environment)).
  On the Access tab **Remove** asks first, naming who loses access and what they
  can no longer open (#3550).
- **An added domain** is private too, unless it is set **public**: then it opens
  for anyone at that one hostname. The platform asks no one to sign in there; a
  site that wants a sign-in builds its own.

**An agent stops at dev** (#2643). `promote`, `rollback`, and `add_domain` or
`set_domain` with `public: true`, on any environment other than `dev`, never
carry out on an agent's word alone, whatever the role of the person it works
for. Over MCP the platform asks the person through their client (elicitation),
naming the site, the release, the environment, the address to look at and the
files the move changes; accepting carries out exactly that move, and a site that
changed in the meantime is asked about again. A client that cannot ask files a
request in **Approvals** and answers `APPROVAL_REQUIRED` with the request's id,
its address in the portal and why it was not asked (the client does not support
questions, it uses an MCP revision older than 2026-07-28, which a deployment with a
database cannot ask, or the question failed, with the error), also as `approval`
(`request_id`, `url`, `not_asked`) in the structured answer (#3174). The address
opens the request and decides nothing: someone signed out signs in and lands on
it. A person decides it in the portal, and the agent's session can never decide it (`manage_approval decide`
refuses a site request, and so does the portal's own API reached through the
`platform-admin` connection, whose every call is served in process and marked as
a tool call's whether or not it carries the caller's token, #2656). The portal's buttons are the person and are
unchanged. **Who may release** (`who_may_release`, #2938) says it on each
environment, with the name and choices an application's environments have:
`people`, the default past dev, is the rule above, and `anyone` lets the agents
and scripts of everyone who manages the site promote and roll back with nobody
asked. Anyone who manages the site restricts an environment to people; only an
administrator opens one to anyone, in the portal and never from an agent's
session. `dev` is always `anyone`. Making a domain public waits on a person
either way. History and the audit
record name whose decision moved an environment an agent asked to move:
`elicitation`, `approval` or `environment_setting`. The elicitation trusts the
MCP client application to show the question to the person, which is what
elicitation is.

No domain is needed: an environment works at its pages addresses for people who
sign in. Making an environment answer anyone takes two deliberate steps, adding a
domain and setting that domain public, and only the owner or an administrator
takes the second.

## How a site is used

1. Someone whose persona holds `manage_site` creates a site. They own it. It has
   `dev`, at `<site>--dev.<pages_domain>`, and `prod`, at
   `<site>--prod.<pages_domain>` and the site's main address,
   `<site>.<pages_domain>`.
2. The owner invites internal people to work on it (**Can manage**). They and
   their agents publish and edit `dev`.
3. They add the environments a release passes through on its way to `prod`
   (`stage`, `test`) with **Add environment** or `set_environment`, placed
   between `dev` and `prod`, and promote releases one step at a time.
4. They share each environment with people and personas, and give the main
   address to the environment people should reach there, or to none.
5. They add domains such as `example.com` to any environment but `dev`. A domain
   is private until the owner or an administrator sets it public.
6. A system administrator adds an ingress rule for each domain. Admin > Domains
   lists every address that needs one. The pages domain needs one wildcard. Or
   an administrator chooses a **Site routing** script in Admin > Settings >
   Integrations, and the platform hands it every hostname it serves, and each
   one added or removed, to route through the ingress itself
   ([Integrations](../scripts/integrations.md), #2659). A domain added then reads
   `pending` until the script answers, and `ready` or `failed` with the
   script's message after, on its row and in `manage_site`. A script that answers
   `pending`, while the certificate is being issued for example, is asked again by
   itself, and meanwhile the domain is shown as not ready yet, with the script's message
   and since when; after an hour it is shown as a problem and counted under
   Needs attention (#3746).

The platform does not manage or check DNS, certificates or who owns a name, and
TLS belongs to the ingress. Which record to create depends on the deployment's
load balancer, CDN or ingress, so an administrator writes it once, as the
[DNS instructions](#dns-instructions).

### DNS instructions

The DNS instructions, **Custom domain instructions** under Admin > Settings > Sites, say which DNS record
someone adding a domain creates (#3045). It is Markdown, at most 4,000
characters. Cover a subdomain (`www.example.com`), a bare domain (`example.com`,
where many DNS providers do not allow a CNAME), and who to contact. Put no secret
in it: the people who manage a site, and their assistants, read it.

| Where | Who reads it |
|---|---|
| A site's **Domains** tab, under **Instructions of your organization** at a domain whose DNS record is missing | People who can manage the site, and administrators |
| `manage_site add_domain`, as `dns_instructions` and `dns_prompt` filled in for the domain it added, for a site or an application | Whoever added the domain |
| `manage_site get` and `GET /api/v1/portal/sites/{site}`, as `dns_instructions`, and filled in for each domain not yet served in `domain_dns` | People who can manage the site, and administrators |
| `GET /api/v1/portal/sites/{site}/dns-instructions?hostname=`, filled in for the hostname | People who can manage the site, and administrators |
| `POST /api/v1/admin/sites/dns-instructions`, the saved text or the text sent, filled in for a hostname (the settings preview) | Administrators |

Someone who can only view a site gets it from none of these, and the Sites list
never carries it. With none saved the field is left out.

**Placeholders** (#3136). The text is filled in for the domain it stands at, and in
`manage_site`:

| Placeholder | For `shop.example.org` | For `example.org` |
|---|---|---|
| `{{domain}}` | `shop.example.org` | `example.org` |
| `{{zone}}` | `example.org` (the registrable domain, from the public suffix list) | `example.org` |
| `{{name}}` | `shop` | `@` |
| `{{www}}` | `www.shop.example.org` | `www.example.org` |
| `{{address4}}`, `{{address6}}` | The first IPv4 and IPv6 [Domain address](#domain-addresses) | The same |

Until the hostname is valid, the placeholders read as plain words ("your domain",
"the name"), so nothing typed lands in the text before it is a hostname, which
holds only letters, digits, dots and hyphens. Text with no placeholders is shown
as it is. The answers of `manage_site` and of the routes carry `dns_prompt`, text for
the DNS provider's assistant: the zone and record name, to delete any other A, AAAA or
CNAME record of that name the instructions do not list, to leave MX and TXT
records alone, to check any CAA record, and to report what it changed, followed by
the filled instructions. It adds nothing else, so it never names a record the
administrator did not write, and with no instructions saved there is no prompt.

`sites.dns_instructions` seeds it. Once it is saved in the portal the saved text
is used, and saving an empty one leaves it empty, through a restart too. A `PUT
/api/v1/admin/settings/sites` that leaves `dns_instructions` out keeps what is
saved. The portal shows the text through its Markdown renderer, so HTML and
script in it do not run.

### Domain addresses

**IP addresses for custom domains**, under Admin > Settings > Sites, are
the IPv4 and IPv6 addresses site domains point at (#3137), at most 16. The [certificate
check](#certificates) compares a domain that is not served, or whose certificate
expired, with them, and the DNS instructions name them as `{{address4}}` and
`{{address6}}`. With none saved no comparison is made: the platform never takes
the portal's own hostname for them, since site domains can be served from another
ingress or load balancer than the portal. A value that is not an IP address is
refused; addresses are stored in canonical form. `sites.domain_addresses` seeds
them, and a settings save that leaves `domain_addresses` out keeps what is saved.

`sites.domain_target` is a name of yours that the `CNAME` record of a site domain
points at, such as `edge.example.net` (#3397), so a new address is changed in one
place. A domain with no name before its zone, such as `example.org`, cannot have a
`CNAME` record and points at the domain addresses. A settings save that leaves
`domain_target` out keeps what is saved.

## Addresses

| Address | What answers |
|---|---|
| `<site>.<pages_domain>` | The **main address**: the one environment the owner gives it to (`prod` on a new site), or, given to none, a "Nothing is published here" page. Always private |
| `<site>--<env>.<pages_domain>` | That environment, whichever environment holds the main address. Always private |
| A domain added to an environment | That environment: private, or public when set public |

Every address on the pages domain is one label under it, so one
`*.<pages_domain>` wildcard certificate and one wildcard ingress rule cover
every site and environment, and moving the main address needs no DNS or ingress
change. Moving the main address is the owner's or an administrator's, since it
changes what people reach at the site's main address.

No site or environment name holds `--`, and an application created since #2604
cannot either, so `<site>--<env>` is never another site's or application's
address. An application whose name held `--` before then keeps its address. A
site or environment whose address could not be one DNS label is refused with
the reason: a composed label longer than 63 characters (a new site's `dev` and
`prod` addresses count, so a site name is at most 57), and a label with `--` as its 3rd
and 4th characters, the form RFC 5891 reserves for an encoded international name
(`xn--`), which certificate authorities refuse to issue for. Every
`<site>--<env>` of a two-character site has that form, so a site name cannot be
two characters (#2611). A site created with such a name before this rule keeps
its main address and its domains; its environments' `<site>--<env>` addresses
are not reported (its `pages_addresses` are `""` for them), its JSON carries an
`address_note` saying why, `GET /api/v1/admin/sites/domains` does not list
them, and the platform logs the `site_reserved_label` configuration warning
naming the site at startup. Give each environment people use a domain.

## Configuration

```yaml
sites:
  enabled: true                  # default: on with a database and a portal bucket
  pages_domain: pages.example.net
  dns_instructions: |            # which DNS record a domain needs, in Markdown, at most 4,000 characters (#3045); placeholders (#3136)
    In the DNS for {{zone}}, create an **A** record named `{{name}}` with the value `{{address4}}`.
  domain_addresses: [203.0.113.10]  # the addresses site domains point at (#3137); none compares with nothing
  domain_target: edge.example.net   # the name the CNAME record of a site domain points at (#3397)
  max_release_files: 20000
  max_file_bytes: 67108864       # 64 MiB
  max_release_bytes: 2147483648  # 2 GiB
  max_concurrent_requests: 1024          # site requests a replica works on at once (#2965)
  max_concurrent_requests_per_site: 256  # of them, for any one site
  captures_per_minute: 10       # pages one person may have captured a minute, per replica
  cache:
    memory_bytes: 268435456      # per replica
    dir: /var/cache/platform-sites
    disk_bytes: 2147483648
  crawl:
    allow_private_cidrs: []
    max_pages: 2000
    max_bytes: 536870912
  identity:                      # an application's own identity provider (#2878)
    allow_private_cidrs: []      # ranges a provider on the internal network may be on
  reserved_hostnames: []         # names the deployment answers on itself
  releases:
    keep_default: 50             # releases each environment keeps; 0 keeps every one
    mode: delete                 # delete, or report: the cleanup counts and deletes nothing
    orphan_grace: 24h            # how old an object no release names must be before it goes
    every: 24h                   # how often the cleanup runs
  tls:
    hsts:
      enabled: false             # send Strict-Transport-Security on https answers (#2557)
      max_age: 31536000          # seconds a browser keeps the rule; 0 is a year
      include_subdomains: false  # apply it to every name under each address too
  traffic:                       # each site's traffic and latency (#2647)
    enabled: true                # default on
    minute_retention: 24h        # minute rows: the last-hour and 24-hour views
    hour_retention: 2160h        # hour rows (90 days): the 7-day and 30-day views
  typecheck:                     # type checks a site's _build.json asks for (#2793)
    enabled: true                # default on; needs the portal bucket
    memory_limit: 0              # bytes; default a quarter of the container's memory limit (512 MiB to 3 GiB)
    timeout: 5m
    registry: ""                 # default the npm registry
    dir: ""                      # writable directory a check works in; default the temp directory
    compile_cache: false         # keep the compiled compiler in dir between checks, about 177 MiB (#2833)
```

`sites.typecheck` bounds the [type checks](#type-checks) a release asks for.

`sites.identity.allow_private_cidrs` lists the private ranges an application's
own identity provider may be on (#2878). Every provider is reached through the
egress guard, which refuses private, loopback, link-local and metadata
addresses unless a range here, or **Allowed private address ranges** under Admin >
Settings > Sites, admits it. The ranges are seeded from the file and then read
from the saved settings on every replica. A provider at an internal name (`localhost`, `*.internal`, `*.svc.cluster.local`) is reached only at addresses inside a listed range.

The file's values are the seed. Once an administrator saves **Admin > Settings >
Sites** (`PUT /api/v1/admin/settings/sites`), the pages domain, the name and the
addresses that domains point to, the DNS instructions and the limits
come from `platform_settings` and apply on every replica within a few seconds,
with no restart. `sites.verify` no longer exists, and `sites.tls` holds only
`hsts`: a configuration that sets either's other keys is refused at startup.

`sites.tls.hsts` sends `Strict-Transport-Security` on every https answer at a
page origin, a site's addresses on the pages domain and its added domains. The
platform does not verify who owns an added domain, so each one is held to it
alike. It is off by default: once a browser holds the rule, it will not open
those addresses over plain http until the rule expires, whatever the setting
says then. Nothing is sent over http.

`pages_domain` is the parent of every application's page origin
(`<application>.<pages_domain>`) and every site address (`<site>.<pages_domain>`
and `<site>--<env>.<pages_domain>`). With none set, no page and no site address
is served, and a domain added to a site still is.

!!! warning "Use a registrable domain of its own"
    Give `pages_domain` a registrable domain the portal is not on. A sibling of
    the portal, such as `pages.example.com` beside `platform.example.com`, is
    same-site: browsers then send the portal's `SameSite=Lax` cookie on requests
    a page makes. The portal's cross-origin rules still refuse to let a page read
    the answer, and its writes need a CSRF token, but a separate domain removes
    the exposure. The platform refuses a `pages_domain` that holds the portal's
    host or sits under the session cookie's `Domain`.

On https with no cookie `Domain`, the portal's session cookie carries the
`__Host-` prefix, so a script on a sibling hostname cannot set it. Upgrading to
this release signs everyone out once.

## How routing works

```mermaid
flowchart LR
  R[Request] --> H{Host}
  H -- "portal or unknown" --> P[Platform routes]
  H -- "label.pages" --> N{Label}
  N -- "an application" --> A[Application's page origin]
  N -- "site--env" --> E[That environment]
  N -- "site" --> M[The environment holding the main address, or not found]
  H -- "added domain" --> V{Maps to}
  V --> E2[That environment, as the domain is set]
  V --> A
  E --> G{Signed in and let in}
  M --> G
  E2 --> X{Public domain?}
  X -- "no" --> G
  G --> F[Its release]
  X -- "yes" --> F
```

A hostname routes as soon as it is added. Which release it serves, and whether
it is private, is read again every half second per replica and at once on the
replica that changed it, so a promote, a rollback, a change of a domain's access
or a move of the main address takes effect immediately. Whether a request is
private is decided by the route its `Host` matched, an address on the pages
domain or an added domain, and by no other header the client sends. File bytes are cached by content
digest in memory and on disk, which never go stale. A site and an application
cannot be created with one name; a pair from before that rule answers as the
application.

## Who may do what

| | Everyone with the Sites area | Shared with | Can manage | Owner | Administrator |
|---|---|---|---|---|---|
| See the site in the portal | Its name and owner, by its name | Yes, and only the environments they can open | Yes | Yes | Yes |
| Open an environment at its private addresses | Only if shared with them | The environments shared | Every one | Every one | Every one |
| Publish and edit dev, promote, roll back, add domains, add and place environments | No | No | Yes | Yes | Yes |
| Share an environment, make a domain private, restrict releases to people | No | No | Yes | Yes | Yes |
| Make a domain public, move the main address | No | No | No | Yes | Yes |
| Add or remove people who manage, edit, change owner | No | No | No | Yes | Yes |
| Delete the site, map a domain to an application, let agents and scripts release into an environment, take approval off, move an environment forward past one that requires approval | No | No | No | No | Yes |

A share names **who** and **which environments**:

- **A person**, by the email the identity provider reports. A person can also
  be given **Can manage**, which is site-wide and for internal people only.
  External people can be shared with, never made managers. When the provider
  says outright that it has not verified an address, the address matches no
  owner or grant, and the person is told why. A provider that sends no
  `email_verified` claim is trusted.
- **A persona**. A persona share is matched on every request against the
  persona the viewer's roles resolve to in the live registry, so a change to
  the persona applies on their next request. A role changed at the identity
  provider applies at their next sign-in, as everywhere on the platform.
- **Everyone internal** is a per-environment setting (`internal_view`): it opens
  that environment's private addresses to everyone signed in whose persona is not
  external.
- **The application's sign-in** (`access: "application"`, #2878; **Who can open**
  in the portal) opens an environment that is a part of an application to the
  people that application environment's own identity provider signs in, in place
  of platform users: a visitor with no session goes to `/_auth/app/start`, grants,
  personas and `internal_view` no longer apply, and `/_viewer` answers
  `auth_type` `application` with `issuer`, `subject`, `email`, `email_verified`,
  `name` and `claims`, never a token. A request to `/endpoints/` is admitted by
  the endpoint's own access mode (a session, a bearer token, or anyone for a
  public endpoint), as on a public domain. The application environment must name a
  provider ([Applications](applications.md)). Opening an environment that
  requires approval this way, or an agent doing so outside dev, waits in
  Approvals (purpose `site_application`); `access: "platform"`, the default,
  goes back at once.

A share naming no environments opens every environment. A share applies at every
private address of an environment; at a public domain anyone opens it.

Someone who does not manage a site sees, in the portal, in the site's API answers
and through `manage_site`, only the environments they can open and the domains on
them. They see its releases without their file names, redirects, headers and source.
Of a site they can open no environment of, reading it by its name answers its name
and owner, so they know whom to ask, and nothing else. No list, count or search holds
it, and every other route and command answers as for a site that does not exist.

The Sites area is a persona's `portal.sites` switch. Unset, it is on for a persona
holding `manage_site`. An external persona never has it: its stored switch is kept
and reported in the persona editor's capped areas (`capped_by_external`).

Anyone a share names finds those environments on the portal's Home, under
**Sites shared with you** (#2718), external people included: each environment a
share to their verified email or to their persona opens, with its address and an
Open link, an offline one marked Offline with its message and no link. Nothing
else of the site is listed: not its other environments, not who else it is
shared with, not who shared it. A person no share names sees no section. The list
is `GET /api/v1/portal/shared-sites`, which every signed-in person may read.

## Making a domain public

Public is a setting of a domain, not of an environment (#2619). `set_environment`
with `public` is refused, naming the domain setting. A domain is added private
unless public is asked for (`add_domain` with `public: true`), and its access
changes later with `set_domain` (`public: true` or `false`), Make public and Make
private on the Domains tab, or `PUT /api/v1/portal/sites/{site}/domains/{hostname}`.

Only the owner or an administrator makes a domain public; anyone who manages the
site makes one private. On an environment that requires approval, an owner's
request files a request in Approvals (purpose `site_public`, naming the domain)
and the domain stays private; once it is approved, the same request makes it
public. An approval holds for the access it was asked against: a domain made
private and then public again asks again. An administrator's own request goes
through at once. Every address on the pages domain keeps asking for a sign-in
whatever its environment's domains are set to.

Caching follows the address: a public domain's answers are cacheable as public
answers are (`immutable` on a fingerprinted name, `max-age=0, must-revalidate`
otherwise), and every private address answers `Cache-Control: private,
no-cache` with `Vary: Cookie`.

## Environments and promotion

A site's environments have a stored order, the path a release takes (#2617):

- `dev` is always first and `prod` always last. Neither can be moved, and
  neither can be deleted while the site exists.
- A new environment is placed when it is created, with `after` naming the
  environment it follows: `dev` or one between `dev` and `prod`. Nothing goes
  after `prod`. With only `dev` and `prod` there is one place, and a new
  environment goes there; with more, leaving the place out is refused, naming the
  environments it could follow.
- An environment between them can be moved later the same way
  (`set_environment` with `after`, or **Move…** in its menu). Moving one
  forward past an environment that requires approval is an administrator's:
  otherwise a release that environment never approved could feed the next one.
- Every list of a site's environments follows the stored order: the cards, the
  Sites list, the Promote window and `manage_site get`.

**Promotion goes one step.** An environment takes a release only from the
environment immediately before it, and only the release that environment serves.
With `dev`, `stage`, `prod`, `prod` takes only what `stage` serves. `promote`
names the target (`to`); `from`, when given, must be the environment before it,
and a `release`, when given, must be the one that environment serves. A refusal
names the environment the release must come from, in the same words from the
portal, the API and `manage_site`. Nothing is promoted to `dev`, which takes every
publish and edit directly. Rollback is unchanged: an environment returns to a
release it served before.

**Applications.** An application release moves each coupled site environment part,
and each linked part it names in `move_sites` (#2679), to what the environment before
it serves, and `dev`, which has nothing before it, to the site's newest release. A
linked part is otherwise moved only by promote and rollback here. A promotion into an
environment that is a part of an application is refused when the release's
`_application` file declares a contract range that excludes the application's
contract version (see [Applications](applications.md#the-compatibility-contract)).
When the application runs an older release there than where the site's release comes
from, or none, the promote goes through and says so (#3707): `warning` in the answer
of `manage_site promote` and of the portal's route, the promote sheet, and the request
an approver reads name both releases and the migrations not applied there. The
environment carries it as `promote_warning` before the promote and as `warning` after
it, with a link to the application on its card, until the application is promoted. A
release of the application made after the site was promoted does not warn by itself.
Pins are read before any environment moves, so an
application holding both `stage` and `prod` moves each one step in one release, as
promoting each would. Application rollback is unchanged.

## Offline and redirecting

Every environment other than `dev` has a status (#2631, #2632): **Online**, the
default, serves its release; **Offline** answers every address and every path,
`/endpoints/` included, with `503 Service Unavailable`, the platform's page
showing the site's name and a message (plain text, at most 1,000 characters,
with the runes that hide or reorder text removed), `Retry-After` while an
expected-back time is set and ahead, `Cache-Control: no-store` and
`X-Robots-Tag: noindex`; **Redirecting** answers every address with `302 Found`
and `no-store` to an `https://` address, with the request's path and query
appended when **Keep the path** is set. The request can only add path below the
target: `//evil.example/x` lands at the target's `/evil.example/x`. One status
applies at a time, and an environment moves between any two directly.

- The access check runs first: on a private address someone not signed in is
  asked to sign in, and learns neither the message nor where the environment
  points.
- The release pointer is untouched: promote, roll back and publish keep working,
  and Online serves exactly what the environment then points at.
- Anyone who manages the site sets it, at once, even on an environment that
  requires approval: an outage cannot wait in a queue. The exception is a
  redirect on an environment that requires approval, set by someone who is not an
  administrator: it waits in Approvals (purpose `site_redirect`, naming the
  target), the environment keeps answering as it does, and the same request goes
  through once it is approved. Lifting a redirect is always immediate.
- A redirect target must be an absolute `https://` URL with a host, no user
  name or password, no control character, at most 2,048 characters, and none of
  the environment's own domains, the pages domain or the platform's own
  hostnames, which would loop.
- The expected-back time is only what visitors are told: the environment stays
  offline until someone brings it online.
- History records `offline` with its message, `redirect` with its target, and
  `online`. It also has the releases and the changes of access, domains and settings.

## Renaming and removing an environment

The environments between `dev` and `prod` can be renamed and removed (#2630);
`dev` and `prod` cannot.

**Rename** (`set_environment` with `rename_to`, alone, or the PUT route with
`rename_to`) takes a name that passes the environment-name and address rules and
is not `dev`, `prod`, `default` or one the site uses. One transaction moves every
reference: the environment, its domains, its history, its jobs, the main
address, each share's environments, the application parts and pins written
`<site>/<env>`, pending approvals that target it, and its tile (#2751). It answers at
`<site>--<new>` at once; the old `<site>--<old>` answers "Nothing is published
here", its domains keep answering, and `mcp:site:<site>/<old>` references written
elsewhere stop resolving.

**Remove** (`remove_environment`, or `DELETE .../environments/{name}`) is
refused while the environment has a domain, holds the main address, is a part of
an application or has a job running, each naming what to do first, and only an
administrator removes one that requires approval. One transaction removes it,
withdraws pending approvals that target it, deletes its tile (#2751), drops it
from every share, and **deletes a share that named only it**: an empty list means every private
environment, so emptying one would widen it. Its history stays, marked removed,
and stops counting toward its release limit, so releases only it kept go at the
next sweep; an environment created later with the same name starts with no
history.

## Traffic

The platform records each site's traffic and latency itself (#2647), so a
site's people see it with no Prometheus backend and no grant beyond seeing the
site. Each replica tallies every request the gateway answers in memory (one
status-class count and one latency bucket, for the site and environment and for
the replica: no allocation, no shared lock, no database call on the request path)
and once a minute adds its counts into rows its replicas share, one per site and
environment that had traffic, at the minute and the hour grain, and into its own
row across all sites: a fixed two statements per replica per minute, however many
sites or requests. A minute is never counted twice: a flush that fails before it
commits is held and tried with the next minute (up to an hour of them), and one
whose commit outcome is unknown is dropped. Minute rows are kept 24 hours and hour
rows 90 days by default (`sites.traffic`, and Admin > Settings > Sites); the rows
past their period are swept hourly. A row's key is the resolved route and the
replica's `X-Platform-Instance` only: the request's path, query, host, client
address, cookies and user agent never reach a row, a response or the portal. The
Prometheus series `site_requests_total` and `site_request_duration_seconds` are
unchanged.

- `GET /api/v1/portal/sites/{site}/traffic?range=1h|24h|7d|30d&environment=`
  answers requests by status class and p50, p95 and p99 over time, the range's
  totals and the same by environment; someone who does not manage the site sees
  the environments they can open.
- `GET /api/v1/portal/sites/{site}/traffic/figures` answers what the Traffic tab shows:
  the same ranges or own days up to 90 days back, beside the time before, with the steps
  in which nothing was measured.
- The Sites list carries each site's `traffic.requests_24h` and `traffic.p95_ms`.
- `manage_site get` answers `traffic`: the last 24 hours, for the site and per
  environment.
- `GET /api/v1/admin/sites/traffic/replicas?range=` answers each replica's
  figures across all sites, for administrators. The portal shows them on
  **Admin > Dashboard > Health** as
  [Site traffic by instance](../portal/admin-dashboard.md#site-traffic-by-instance)
  (#3046), and not on the Sites page.

## Reading a site file

`GET /api/v1/portal/sites/{site}/file/content?path=<path>[&release=<n>]`
answers one file's bytes for the portal's viewer (#2629): dev's file without
`release`, that release's with it. It reads as `/file` does: the people who
manage the site read dev's source, someone dev is shared with what dev serves; a
release's file is read by the people who manage the site, and by anyone else only
while an environment they can open serves it. The bytes go out through the same
writer every asset and resource uses: a sandbox `Content-Security-Policy`,
`nosniff`, a parameter-free content type, private caching, HTML, SVG, JavaScript
and XML as attachments, and byte ranges, so a video seeks without the file being
read whole. `_redirects` and `_headers` answer their rendered text, and a path
outside the tree is refused.

`manage_site get_content` on a folder (`path` ending in `/`, such as `posts/`) or a whole site
(no `path`) returns every text file in it, whole and in path order, from one release (#2963).
`path_pattern` narrows them. An answer holds what the caller's does: an agent's result
budget, and 4 MiB for a script. When files remain, `truncated` is true, and calling
again with `offset` (its `next_offset`) and `release` continues on the same release,
whatever was published since. A binary file, or one too large to return whole, is
listed in `skipped` with the reason.

## Naming a new site

What a person types in **New site** is input, not the name (#2636). The server
turns it into the name every address uses (lowercase; spaces, underscores and
other separators become `-`; any other character outside `a-z` and `0-9` is
dropped; repeated hyphens collapse; hyphens at the ends go) and checks it:
`My Website` becomes `my-website`. `POST /api/v1/portal/sites/check-name` with
`{name}` answers the name, the dev and prod addresses, the longest environment
name it leaves room for, and the reason it would be refused, creating nothing;
`create` applies the same rule. A site name is at most 57 characters, since every
address adds `--` and an environment name to it and one part of an address holds
63, and a two-character name makes a form DNS reserves.

## Traffic a site takes

Public sites serve heavy traffic from one replica (#2965). Measured figures are in
[Tuning and scaling](../reference/tuning-and-scaling.md#sites).

- **No visitor waits on a query.** A replica holds what each hostname serves, the
  release's files and the mounted files in memory, up to `sites.cache.memory_bytes`,
  and on disk. PostgreSQL tells every replica when one changes, so a promote or a
  replaced file shows within about a second.
- **A database outage.** A public address keeps serving what the replica holds for
  up to 5 minutes. A private one is refused at once: who may open it cannot be
  checked.
- **Limits.** A replica works on at most `max_concurrent_requests` site requests at
  once, `max_concurrent_requests_per_site` of them for one site, and answers any
  more 503 with `Retry-After`. A request counts until its answer begins, so slow
  readers use no place. Files that have to be read from storage are read 32 at a
  time, 8 for one site, and the rest wait their turn. One busy site therefore slows
  neither the others nor the platform.
- **Shared caching.** `manage_site set_environment shared_cache_seconds=10`, or the
  environment's settings, lets a CDN or proxy keep its public files for up to 60
  seconds. Off (0) by default, because a promote, or making a domain private, then
  takes that long to show. Nothing private is ever offered to a shared cache.

The Traffic tab shows the share of requests answered from cache, and how many were
refused.

## Seeing a page

An agent looks at its work with `manage_site capture` (#2949), and a person with
**Take a screenshot…** in an environment's menu:

```
manage_site command=capture site=city-news environment=dev path=/blog/launch/ size=phone
```

It returns the picture, the files that did not load, and whether the page is wider
than the screen. `size` is `phone` (390 by 844 pixels), `tablet` (820 by 1,180) or
`desktop` (1,280 by 800, the default); a phone and a tablet are drawn as touch
screens. A width and height in CSS pixels, `size=1100x800`, draws a screen of any
other size, 320 to 2,560 wide and 480 to 2,000 tall (#3693): one 820 wide or less is
drawn as a touch screen, and one outside those limits is refused, naming them.
`resource` files the picture in a folder the caller can write to. A path the
site does not have draws its Not found page and says so. `path` keeps its query and fragment (#3005): `path=/app#/orders/42` loads
`/app` and hands `#/orders/42` to the page's own script, so a single-page
application's inner screens are captured. A fragment that names a part of the page
(`path=/#pricing`) scrolls to it, and the picture is the screen a person sees there
(#3034); `full_page` still starts at the top of the page. The fragment never reaches
what serves the page.

A picture taken in the portal is kept for 7 days, at most 100 for each person and site, and
only the person who took it sees it. One `manage_site capture` takes is in the answer, and
kept only where `resource` files it.

### Several pictures in one capture

Each call counts as one capture, however many pictures it returns:

- `sizes` (#3006), in place of `size`, draws the page once at each screen listed, at
  most three, each a name or a width and height: `sizes=["phone", "1100x800"]` returns
  two pictures.
- `full_page` draws the whole page, with the images below the fold loaded. A page
  longer than 5,000 pixels comes as several pictures (#3066), each starting where the
  one before it ends, and at most 20 in a call, so 100,000 pixels down at one size.
  With `sizes` the 20 are shared equally between the sizes. A page longer than that is
  `cut_off`, and a note says how far down the capture stopped. `full_page` is refused
  with `clip` or `clip_selector`, which are each a part of the page.

`pictures` then lists each picture in the order they are returned, with its `size`,
the `y` it starts at, its `width` and `height`, and the page's own `page_width` and
`page_height`. The fields beside it describe the first picture; `failed` and `notes`
cover them all. With `resource`, each picture is filed, the second as `home-2.png` and
so on, and `resources` lists them.

### What a capture may do

The page is drawn in the renderer that draws tiles, with no network of its own, as
the person asking. Someone the environment does not open for is told the site does
not exist. Its application endpoints run with writes refused: a GET or HEAD runs, its
handler's attempt to change anything fails, and any other method answers 405. When an
endpoint failed because it was refused a write, its entry in `failed` says so in
`reason`, naming the tool and method (`api_invoke_endpoint POST was refused: a page
being captured writes nothing`); the page itself reads what a visitor reads, `the
endpoint failed`, and no error text, argument or upstream answer is repeated. Ten
captures a minute for one person (`sites.captures_per_minute`), drawn one at a time on each replica; an asset's
capture (`manage_asset action=capture`, #2980) counts against the same ten and waits
its turn on the same replica.

The page is loaded at the environment's own address (#3126), the main address for
the main environment and `<site>--<env>` for the others, always over https and still
served from the platform: `location`, `document.domain` and relative URLs are what a
visitor there has. The answer's `drawn_at` is the address it was drawn at. An
environment with no address is drawn at a host of the renderer's own, `drawn_at` is
empty, and a note says so.

A page is given 45 seconds to settle at each size. A page still busy then, an
animation or a script that never stops, is drawn as it stands: its animation-frame
loops are stopped, the picture is taken, `settled` is `false` and a note says so
(#3112). CSS animations and SVG SMIL animations are paused at their start or end
before every picture, with those that the end of another starts.

A page that draws a map is taken once every map on it is drawn, with its tiles, data
and labels, and again after `steps`, within the same 45 seconds (#3729). Nothing is
asked of the page: every map it makes with MapLibre's global `maplibregl` is followed,
in the page and in the frames of its own address that are shown. A map that is not
finished by then, because its tiles do not arrive or it never stops moving, is taken as
it stands: `settled` is `false` and a note says that a map was not finished.
A page that has loaded MapLibre and has no map is given until no request has been
outstanding for half a second, at most 8 seconds, to make one (#3765).

A page being captured writes nothing, on `dev` as anywhere (#3693). A write to its own
application's endpoint, to `/endpoints/<name>` at the platform's address, to another
host or from a frame is refused, and `failed` lists it with why. What the browser asks
an endpoint before such a write (a preflight) is answered as a visitor's browser is
answered, so an endpoint whose `allowed_origins` does not list the environment's address
says so (#3186). To check a form, call its endpoint with
[`manage_script handler_call`](tools.md), which sends the request and answers what the
endpoint did, and have a person submit the form on `dev`.

A page at the platform's own address loads what a visitor's browser loads there
(#3074): a form's page (`/forms/<form>`) and a GET or HEAD of an endpoint
(`/endpoints/...`) are answered in process, with every write the endpoint's script makes refused, and
as no one: no cookie, API key or viewer token of the person capturing is sent, and an
authenticated endpoint answers as it answers someone not signed in. The request carries
the Origin a browser at the environment's address sends (`null` for an asset), so an
endpoint's `allowed_origins` decide as they do for a visitor: the page is not given the
answer of one that does not list the address, and its entry in `failed` says the endpoint
does not answer requests from there (#3186). Any other platform path
(the portal, its API, sign-in) is not loaded, and its entry in `failed` says why in
`reason`. A tile or a PDF still draws an embedded form as a card and runs none of its
script.

The page runs in a secure context (#3028): it is loaded at an `https` address that
is answered in-process, as every other request it makes is, so `crypto.subtle`,
`navigator.clipboard` and the other features a browser gives only a secure page are
there, as they are for a visitor. Nothing a page leaves reaches the next capture:
each capture has its own browser, with its own storage, at an address no other
capture shares, and a page that registers a service worker is refused it, as a
browser with service workers switched off refuses it.

### What the page's own policy stopped

A page is captured under the `Content-Security-Policy` its release declares in
[`_headers`](#response-headers), so the policy stops there what it stops for a visitor.
`blocked` lists what that was (#3743):

```json
"blocked": [
  {"directive": "script-src", "address": "inline", "count": 1, "hash": "sha256-GfV6DSHIwBscRt0+xsa90g7kijNGkZeCo6CplpvNfis="},
  {"directive": "img-src", "address": "https://images.example.com/menu.png", "count": 2}
]
```

- `directive` is the policy's directive that stopped it, and `count` how often.
- `address` is the address that was stopped, without its query, or `inline`, `eval`,
  `wasm-eval` or `trusted-types`.
- `hash` is there for an inline script or style. Added to that directive in single quotes,
  it allows exactly that code; moving the code to a file of the site needs none. Code in an
  attribute (`onclick`, `style`) has `attribute: true`: a hash allows it only beside
  `'unsafe-hashes'`, and the browser gives none for an event handler.

Each thing is listed once, however many sizes were drawn, and at most 50 are:
`blocked_more` counts the rest. `notes` say it in words. None of a script's text is
returned. A page with no policy, or one that stopped nothing, has no `blocked`. A file the
policy stopped was never asked for, so it is not in `failed`, which lists the files that
were asked for and did not load. **Take a screenshot** in the portal lists the same beside
the picture.

### Capturing an environment an application signs people in to

An environment with `access: application` (#2878) shows its pages to the application's
own accounts, so a capture of one is drawn as the account the person asking uses there
(#3006). They confirm which account that is once for each application environment:

1. Open `/_auth/app/capture` at the environment's address, from the link in the
   portal's **Take a screenshot** or from a refused capture.
2. Sign in to the application, then to the platform if the browser is not signed in to
   the portal.
3. Press **Confirm** on the page naming both accounts.

A capture then needs that account to be signed in on the environment: while it is, the
page, `/_viewer` and the endpoints whose `auth_mode` is `application` see the account,
and each endpoint's audit row names it. Without a confirmed account, or once its
sign-in has ended, the capture is refused with the address to sign in at. Email is
never used to match the two accounts: the confirmation is kept for the platform user
and the account's issuer and subject. A capture does not extend the sign-in, and no
cookie or session reaches the renderer, the answer, the audit row or a log.

**Take a screenshot** in the portal shows which account is used and stops using it. Only the
person it belongs to sees it. A capture asked for with an API key is refused, unless
the key is bound to a person who confirmed an account.

### Drawing it another way

A capture takes, beside `path`, `size` or `sizes`, and `full_page` (#3029):

| Argument | What it does |
|---|---|
| `clip_selector` | Crops the picture to the first element matching a CSS selector, `.hero`. A selector that matches nothing is refused, naming it |
| `clip` | Crops the picture to a region of the page, `{"x": 0, "y": 400, "width": 600, "height": 300}` in CSS pixels. Give `clip` or `clip_selector`, not both |
| `output_width` | The picture's width in pixels (16 to 4,000), scaled with its proportions kept |
| `format` | `png` (the default), `jpeg` or `webp` |
| `quality` | 1 to 100 for `jpeg` and `webp` (default 80) |
| `loaded` | `true` lists the files the page loaded, each once with its status, at most 200 with a `total`, and the file each picture on the screen chose from its `srcset` (`images`, at most 50). Query values are left out and a reference's or signed address's token is shown as `…`, so no token reaches the answer, the audit row or a log |
| `accessibility` | `true` runs the accessibility rules (axe-core 4.14.1, MPL-2.0) on the page as drawn, after the steps and the picture, at each size. Each problem gives its `rule`, `impact`, `help`, the number of `elements` and at most three CSS `selectors`; at most 100 problems, the most serious first, with `total` and `by_impact`. The rules run apart from the page's own scripts, so a Content-Security-Policy does not stop them, and no field's value is included. When they cannot run, `error` says so and the picture is still returned |
| `steps` | At most ten things done on the page, in order, before the picture: `{"click": "#open-menu"}`, `{"wait_for": ".menu"}` (waits up to ten seconds for the element to be shown: laid out with a size and not hidden), `{"fill": "#search", "value": "orders"}`. Each is also written `{"action": "click", "selector": "#open-menu"}` |

```
manage_site command=capture site=city-news path=/ clip_selector=.hero output_width=400 format=webp resource={"path":"cards","filename":"hero.webp"}
```

When `resource` is given the picture is filed in the format and at the size asked,
under its format's extension. A step whose element is never shown fails within the
capture's time limit, naming the step and its selector. The text a `fill` step types
is the caller's own: it is not stored, logged, kept in the call's audit row or
repeated in an error. Steps run on a page the caller may already capture, with the
same refusal of every write, so they reach nothing the capture did not.
`scroll_x` and `scroll_y` say where the steps left the page.
`manage_asset action=capture` takes the same arguments, and `full_page`, for an HTML
asset. The portal's Capture takes them as `POST .../capture` does, with `width` and
`height` (#3075, #3228), `color_scheme` (`dark` draws the page with
`prefers-color-scheme: dark`) and `keep_scroll` (`true` draws the screen where the steps
left the page) besides. The asset capture's `resource`
(#3131) files the one picture there, named after the asset with its format's
extension by default; the same address again writes the file's next version. A
capture of several pictures (`slide=all`, `full_page`) is refused a resource. From a
script, a capture with `resource` is a write, so a draft refuses it unless it allows
writes.

In the portal, **Take a screenshot** offers a phone, a tablet, a desktop, all
three or another width with an optional height, and asks for the files loaded and for
accessibility problems. The problems are listed beside the picture, their selectors
shown as text.

## Response headers

A `_redirects` rule with status 200 is a rewrite (#2558): the path is answered
in place, with status 200, by the file of this site the target names, so a
single-page application answers its own routes (`/* /index.html 200`, or
`/products/* /index.html 200` for one section). The target is a local path; a
file the release holds still answers itself first, and a rewrite to a file the
release lacks answers the 404 page.

A release may carry a `_headers` file (#2557). Like `_redirects` it is read into
the release rather than served, it travels with the release, so a rollback
restores the headers that release declared, and it reads and edits like any file
(`manage_site patch` with `path` `_headers`). A path line starts a block, in
the form a redirect's `from` takes (`/*` matches everything beneath), and each
indented `Name: value` line under it is a header every answer under that path
carries:

```
/*
  Content-Security-Policy: default-src 'self'; img-src 'self' data:
  Permissions-Policy: camera=(), microphone=()
/embed/*
  Content-Security-Policy: frame-ancestors https://partner.example
```

A release may set only `Content-Security-Policy`,
`Content-Security-Policy-Report-Only`, `Permissions-Policy`,
`Cross-Origin-Opener-Policy`, `Cross-Origin-Embedder-Policy`,
`Cross-Origin-Resource-Policy`, `X-Frame-Options` and `Referrer-Policy`. Any
other header (a cookie, caching, CORS), a value holding a control character, or
a malformed line refuses the publish, naming the file and line. Where two blocks
match a path, the later one's header replaces the earlier one's of the same name.
What a `Content-Security-Policy` stops on a page is in `blocked` of a
[capture](#what-the-pages-own-policy-stopped), with the hash that allows an inline script.

A site's files carry `Referrer-Policy: strict-origin-when-cross-origin` unless
their release declares one. A declared `Referrer-Policy` replaces that default
for the paths it covers, so the answer carries exactly one; its value is one of
the policies the standard defines (`no-referrer`, `no-referrer-when-downgrade`,
`same-origin`, `origin`, `strict-origin`, `origin-when-cross-origin`,
`strict-origin-when-cross-origin`, `unsafe-url`), or a comma-separated list of
them as a fallback, and any other value refuses the publish:

```
/reset/*
  Referrer-Policy: no-referrer
```

The value travels with the release, so promote and rollback carry it.

A release that declares no framing rule is served with
`Content-Security-Policy: frame-ancestors 'self'`, so nothing on another origin
can frame it. Declaring `frame-ancestors` in a `Content-Security-Policy`, or
`X-Frame-Options`, replaces the default; a `Content-Security-Policy` without
`frame-ancestors` is sent beside it, and a browser enforces both. The platform's
own sign-in, no-access and not-found pages keep their own policy, and nothing a
release declares reaches them.

## Signing in to a private environment

Every request to a private environment, on every path and for `HEAD`, on its
pages address or a domain, is checked first, and a refusal holds nothing of the
release.

- A `GET` or `HEAD` with no valid sign-in goes straight to the portal's sign-in and
  comes back to the hostname and path it started on, so someone already signed in
  to the portal arrives with no click. Any other method gets a sign-in page, since
  it cannot be carried across a redirect.
- Signing in hands the portal's session across by a code good for a minute, once,
  bound to the site, the hostname and the browser that started it. The portal's
  handoff (`/sites/handoff`) reads the hostname from the request only to choose:
  it sends the person back only to a hostname the store says serves a private
  environment of that site, and refuses any other.
- The hostname then keeps its own HttpOnly, host-only cookie, bound to that site
  and that hostname, for an hour. It never receives the portal's session.
- Somebody signed in whom the environment does not open for gets a page of the
  platform that names neither the site nor its owner, and can ask there for access
  to that environment, at most three times a day. The site's managers and
  administrators answer in the Inbox. A person whose address the identity provider
  states as not verified cannot ask.
- `/_signout` ends the sign-in on the site and, through the portal
  (`/sites/signout`), the portal's own, and comes back to the site.
- Who may open the environment is read on every request, so removing someone, or
  changing a persona, takes effect on their next one. Files are
  `Cache-Control: private, no-cache`, so a browser has to come back and be checked.
- Administrator, external and persona are read from the live registry, never from
  the cookie.
- API keys are not honored, and every answer carries `X-Robots-Tag: noindex`.
- `/_auth`, `/_signin`, `/_signout`, `/_signedout`, `/_ask`, `/_viewer` and, on an environment that is a
  part of an application, `/endpoints/` are answered before any file, so a release
  holding those paths cannot stand in for them.

A domain beside the portal (portal `portal.example.com`, site `docs.example.com`)
can be added and made private when the session cookie names no `Domain`, as it
does by default (`__Host-` on https): the site signs people in on its own
hostname and never receives the portal's session. A deployment whose session
cookie names a `Domain` refuses hostnames under it.

## Inside a private environment

A site builds its own access control (roles, per-page rules, what a person can see
or do) and uses the platform's sign-in for who someone is.

- `/_viewer` answers the signed-in person as JSON: `email`, `user_id`, `persona`
  and `name` (the directory's display name, empty when it has none). It never
  carries the cookie or anything signed. At a public domain it answers 401,
  "nobody is signed in on this site".
- When the environment is a part of an application (`add_part kind=site`), its
  hosts also serve that application's endpoints at `/endpoints/<name>/...`, run as
  the signed-in person (`req["caller"]`), as on the application's page origin. Every
  site and environment under the pages domain is one site to a browser, so the
  viewer is attached only to a request the browser marks as coming from this
  origin (`Sec-Fetch-Site: same-origin`, or `none` for an address the person typed);
  a sibling site's page cannot call an environment's endpoints as its viewer. At a
  public domain the endpoints run as nobody. Each environment calls the application
  environment of its own name; on a site that is a part of an application, an
  environment the application has no environment of carries a `warning` in
  `manage_site get`, `set_environment` and the site's page in the portal, because
  its endpoints answer 404 until the application has it (#3023).
- The platform makes no decision inside the site beyond who may open the
  environment.

## Pages

See the `platform-pages-and-sites` knowledge page for how to build one. What an
operator should know:

- A page origin answers `/endpoints/...`, `/_static/...`, `/_viewer` and `/_auth`,
  and every other path with the endpoint named after the application: `/` alone
  when its path is empty, any path when its path ends in a catch-all
  `/{route...}` (#2553), which the handler routes itself. Portal, admin and MCP
  routes do not exist there.
- The portal's session never crosses. A signed-in person is handed over by a code
  good for a minute, once, bound to the browser that started the sign-in; the
  origin then keeps its own HttpOnly cookie, scoped to one application, for
  twelve hours. API keys are not honored on a page origin.
  The page origin answers on the port of `portal.public_base_url`, and the redirect back to it names the stored hostname and that port, nothing the request sent.
- A page's content policy is built by the platform per binding: its own origin,
  `page_cdns` for scripts, styles, images and fonts, and `page_frame_origins`,
  `page_connect_origins` and `page_form_origins` for `frame-src`, `connect-src`
  and `form-action` (#2554). Endpoints that do not opt in keep
  `default-src 'none'; sandbox`, and a page requested on the portal's own origin
  stays sandboxed.
- A handler on the application's origin reads and sets application cookies
  under the prefix `__Host-app-` (`app-` over http), which no platform cookie
  has (#2555), and so does one a site environment that is a part of the
  application calls at `/endpoints/<name>` on the site's own address (#2558). A request with a method other than GET or HEAD carries them only
  when the browser says it came from that origin. Their values are replaced in
  every audit row the request writes.
- `req["client_ip"]` and an endpoint's `ip_rate_limit` read the client's address
  through `server.trusted_proxies` (#2556); see
  [The client's address](configuration.md#the-clients-address).

## Sites

A file's bytes are kept once per site, under `sites/<id>/objects/<sha256>` in the
portal bucket with their gzip and brotli variants beside them (files published
before this stay under `sites/<id>/releases/<release id>/`, named by
`site_release_files.stored_in`). Promote and rollback only move an environment's
pointer, and `site_deployments` records every move. Serving
needs no CDN: strong ETags and `304`, `immutable` on fingerprinted names on a
domain, range requests, redirects and a custom 404. A CDN can be put in front
later with no change.

A site holds [attributes](attributes.md), such as a billing code, set in the **Attributes** card on its page and through `manage_site update` (#3157). The Sites list and `manage_site list` filter on them. A reader of the site sees the attributes marked for readers, its managers see all of them, and a visitor to its public pages sees none.

### Changing a site in place

An argument `manage_site` does not have is refused by name, with what replaced it when it had one before (#3693); until v1.200.1 it was ignored.

An agent reads and changes a site's files with `manage_site` alone (#3692):
`outline`, `locate`, `get_content`, `stats`, `diff` and `patch` take `site`,
`environment` (`dev` when left out) and `path`, a file's path from the site's root, a
folder's ending in `/`, or no path for every file. An answer names the `release` it
read. `base_version` is the release the edits were made against, and is refused when
`dev` has moved past it, with nothing written. `patch` writes a new release derived
from the current one, with `note` as what it is for. An argument a command does not
read is refused by name and nothing is done.
One patch edits up to 500 files in one release, all or nothing (#2948): `edits`
with a folder or the whole tree, narrowed by `path_pattern`, or `file_edits`, each with
a `path` and its own `edits`. Across a folder, files with no match are skipped and
counted; a named file must match; an ambiguous match refuses the call naming every
file that failed; `dry_run` reports the matches and `base_version` refuses the
whole call once dev has moved. An entry of `file_edits` with `create: true` and its whole
`content` adds a file in the same release as the edits (#2978), such as an include the
edited pages start to use; a create naming a path the release already holds is refused
and nothing is written, so a create never replaces a file. `dry_run` lists a created
file beside the edited ones, marked `created`.
`manage_site publish` with `base` overlays that release: files sent are added or
replaced, an entry with `delete: true` removes a path, and the rest carries over.

An entry of `files` takes `content_ref` in place of `content` (#3095): a managed
resource, `mcp:resource:<id>` or its `mcp://` URI, whose bytes are the file, read
byte for byte (a binary file included) under the per-file limit. It is how a built
file reaches a site without its text passing through the agent's context. The
resource is read as the caller, and only after the caller is found to be allowed to
publish to the site, so someone who may not publish learns nothing of it; a resource
the caller cannot read is refused in the words a missing one is, `no managed resource
you can read is at that reference`. An entry with both `content` and `content_ref`,
or `content_ref` and `delete`, is refused and nothing is written. Nothing is written
to the library either: the resource stays where it is. The answer lists the paths
under `from_resources` and says in `served_note` that dev now serves them to everyone
who can open dev.

Only `dev` takes a publish, an edit or an overlay, and `promote` moves a finished
change to any other environment, so a change made in several patches reaches people
in one step. A publish, overlay or patch aimed at any other environment is refused:
"environment "prod" is read-only: publish, patch and edits change dev, and a release
reaches prod by promote". A build pipeline publishes to `dev` and promotes. Patching
needs manage access, and every one of these commands a persona that holds
`manage_site`. `diff` and earlier releases need manage. `manage_asset` acts on assets
only: a site's file named in its `asset_id` is refused, with the `manage_site` command
to use.

A derived release stores only what differs from its parent, plus a removal row for
each deleted path, and `Files` reads the whole set by walking the chain. Every
32nd link stores the whole set again, so a read walks at most 32 releases and a
patch on a release of 20,000 files writes one row. The manifest digest is computed
over the whole set, so a rollback is provably the same files. A file set is listed
with `limit` and `offset`, and a search across a tree reports what it scanned and
skipped, so a search that could not reach a file does not read as a clean result.
A `locate` across a folder or tree that stops at its `limit` answers `truncated`, a
`next_offset` and the `release` it read (#2979): the same call with that `offset` and
`release` returns the next matches of that release, so the pages of one search never
mix releases, and a release that is no longer current is still read. `path_pattern`
decides which files a `locate` reads (#3689): `count`, `files_scanned` and the pages
cover those alone, `docs/**/*.md` being every Markdown file under `docs`. The first page
also names every file with a match in `matching_files`, in path order with each one's
`count`, up to 200 of the `matching_files_total`, so the files a `patch` with the same
pattern and text would change are known from one call.

### Rendering

A site with a `_layouts/` folder is rendered during publish, inside the platform,
with no build tool: `_layouts/` and `_includes/` hold Liquid templates, `_data/<collection>/`
holds records as JSON, YAML or Markdown, and any `.html`, `.md`, `.xml`, `.json` or
`.txt` file with front matter is a page. `for_each` generates one page per record or
taxonomy value and `per_page` makes paged lists. `for_each: tags` or `for_each: categories`
walks the pages' field of that name, unless the site has a collection named `tags` or
`categories` (a `_data` folder or a content folder): then the collection wins, and when
pages also carry that field the publish lists a warning naming the page and the clash
(#3149). To make a page per value of the pages' field, rename the collection. On each output of a `for_each` page,
every string front matter value is rendered with that output's `item`, `paginator` and
`site` before the layout reads `page`, and `page.permalink` is the output's address
(#2977): `meta_title: "{{ item.name }} | Example"` reaches the layout as "Widget |
Example". A value that does not render fails the publish naming the page and the key,
and an output that still holds `{{ ... }}` or `{% ... %}` is listed in the publish's
`warnings`, unless its page shows markup in a raw or comment block. Only folders of `_data` are read: a publish
succeeds and lists `warnings` for a file directly under it, and for a template that reads
`site.data.<name>` with no such folder (#2960); the release's page shows them to the people
who manage the site. A site with no `_layouts/` folder is
served exactly as published.

`blank` and `empty` are Liquid's keywords as Shopify defines them (#3009): `{% if
x == blank %}` holds for an unset value, `nil`, `false`, an empty or all-space
string, and an empty list or map; `x == empty` for an empty string, list or map.
Either side of the comparison may be the keyword, in `if`, `elsif` and `unless`,
and in an included or rendered template too.

A rendered release holds two trees: the output, which is all the gateway reads, and
the source, which is what the content commands read and what someone who manages
the site reads. Someone the site is shared with reads the output. Source is unservable because
it is not in the tree that is served. The record of what each output read is stored
with the release, and a patch re-renders only the outputs that read a changed file;
a change to a layout renders every page using it, in one release.

`rendered: true` reads the output instead (#2920): `get_content`, `outline`, `locate`
and `stats` answer with what the environment serves, for
anyone who may read its source. On an environment with content folders that is
the release rendered with the environment's records, content pages included, the
same files a visitor gets (#3024), not what the publish wrote. `diff` with
`rendered: true` is one page's whole change as two releases serve it (#3571):
`from_version` and `to_version` (the release it was made from, and what the environment
serves, when left out). See [Comparing what two releases
serve](#comparing-what-two-releases-serve). `patch` takes no `rendered`, and one of a rendered file is
refused naming the source it comes from. A publish or patch with `dry_run` lists the
outputs it would add, change and remove (`outputs`, up to 100 paths in all, with
`outputs_changed` the total). On a site with content folders the dry run also renders
the release with the target environment's records, as the publish will, and lists the
pages they make under `outputs.from_content`, never as removed (#3094); see
[Content folders](#content-folders).

Templates are written by the people who manage a site and their agents, and they run
in the platform's process, so each render is bounded: one render at a time per
replica, a five-minute deadline, and limits on loop iterations (50,000,000), include
depth (32), block nesting (64), the bytes one page can hold (`sites.max_file_bytes`),
total output (`sites.max_release_bytes`), output files (`sites.max_release_files`)
and records held in memory (256 MiB). A panic in the template engine fails the page.
Source and output each count against the limits on their own. A render is a function
of the source tree: `date` refuses `now`, loops over objects run in key order, and no
template reaches the network or a file outside the tree. A `for` loop's range bounds,
and a loop's `limit`, `offset` and `cols`, are whole numbers: a literal, a `size`, the
result of integer arithmetic (`plus`, `minus`, `times`, `divided_by` or `modulo` on
whole numbers) or a whole number in a JSON or YAML record (#2633). A float such as
`6 | divided_by: 2.0` is refused as a bound; `| floor` makes it one. A template error
refuses the release, lists every file and line that failed, and leaves the environment
where it was.

### TypeScript, TSX and JSX

A release with a `_build.json` at its root compiles its TypeScript, TSX and JSX
during publish (#2774), with esbuild inside the platform: no Node, npm or
`node_modules`. A release without one is published exactly as before.

```json
{
  "entries": ["app.tsx", "admin/admin.tsx"],
  "imports": {
    "react": "https://esm.sh/react@18.3.1",
    "react-dom/client": "https://esm.sh/react-dom@18.3.1/client"
  },
  "remote": "external",
  "sourcemap": false,
  "minify": false
}
```

Each entry is bundled with the local modules it imports (`./`, `../` or `/`,
resolved inside the tree and refused when they leave it) into one ES module at
the same path ending `.js`: `app.tsx` is served as `/app.js`, and a CSS file it
imports as `/app.css`. An entry may also be JavaScript (`.js`, `.mjs`, #3250), and
an `entries` item may be an object naming its output, `{"entry": "src/app.js",
"output": "/app.js"}`; a `.js` entry must name one (its default output is its own
path), or the publish is refused naming the file and the key. An entry's source is
never served, a `.js` entry included (with the local stylesheets it `@import`s; its `url()`
references and an `@import` of a stylesheet on the web are left as written). A bare import (`react`, `@tanstack/react-query`) is
resolved only through `imports`: its own key, a key ending `/` that prefixes it,
or, for a path inside a mapped package, that package's URL with the path added
(`react/jsx-runtime` from `react`). Every URL is `https` at an exact version
(`@18.3.1`); an unmapped bare import, a range such as `@18`, and an `http` URL
refuse the publish, naming it. `remote: "external"` (the default) leaves URL
imports for the browser to load and reads nothing from the network, so the
compile stays a function of the source tree. `remote: "bundle"` fetches them at
publish through the egress guard (public `https` only, no redirects, 8 MiB a
module, 30 seconds a fetch, kept in the replica's memory by URL) and bundles them,
so the release loads nothing from a CDN. `sourcemap: true` writes `app.js.map`,
which holds the source text and is served; see `sourcemap` below for `"private"`.

The `.ts`, `.tsx`, `.jsx`, `.mts` and `.cts` files and `_build.json` are source:
they are stored as `text/plain`, read and patch through `manage_site`, and are
never served. So are a project's package and tooling files at the root of a
release with `_build.json` (`package.json`, `package-lock.json`, `pnpm-lock.yaml`,
`pnpm-workspace.yaml`, `yarn.lock`, `tsconfig*.json`, `*.config.{js,ts,mjs,cjs,mts,cts}`,
and the dotfiles `.nvmrc`, `.node-version`, `.eslintrc*`, `.prettierrc*`,
`.editorconfig`, `.browserslistrc`, which a release accepts at its root), and what
`exclude` globs name (#2785). `.npmrc` is refused at publish, since it often holds a
registry token. In every rendered release `_layouts/`, `_includes/`, `_data/` and the
site's guide `AGENTS.md` are never served (#2779, #2782); a release holding any of
them is rendered, Liquid running only where it has layouts or does not compile.

A file in the release at an output's path, or under `_chunks/`, refuses the
publish, naming both, also when a publish with `base` adds it beside an entry that
did not change (#2777). A compile error refuses the release, naming each file, line
and column, and the environment does not move. A publish, and its `dry_run`, also
parses every `.ts`, `.tsx`, `.jsx`, `.mts` and `.cts` file that no entry imports, and
every `.js` and `.mjs` file in a folder an entry is compiled from (#3008), without
bundling, serving or type checking it: one that does not parse refuses the publish
naming its file, line and column, so a component written before any screen uses it
is checked the day it is published. A `.js` file outside those folders (`public/`,
or beside an entry at the root) is served as it is written and is not parsed, nor is
a file `exclude` names. Each output records what it read and
what it looked for, so a patch compiles again only the entries that read the
changed file, and a newer compiler compiles everything again. The render's
deadline and limits cover the compile: per entry 2,000 modules, 4 MiB a module,
64 MiB of modules, and `sites.max_file_bytes` of output, within the release's
`sites.max_release_bytes` and `sites.max_release_files`. Types are removed, not
checked. PostCSS, Sass and Vue or Svelte single-file components need a JavaScript
toolchain and are not compiled.

The rest of `_build.json`:

| Key | What it does |
|---|---|
| `splitting` | Default `true` (#2778): each `import()` an entry makes becomes a chunk at `/_chunks/<name>-<hash>.js` (`ChunkNames`), the entry keeping its path. An entry with no dynamic import is one file, as before; `false` is one file always. Two entries that load the same module write one chunk; the same path with different bytes refuses the publish. Chunks are served `public, max-age=31536000, immutable`; a chunk the current release lacks is served from one of the five releases before it that is not pruned, so a page loaded before a publish still loads its lazy routes. |
| `imports` local prefixes | A key ending `/` may map to a folder of the site written from its root, `"@/": "/src/"` (#2781); it resolves through the local resolver, extensions, `index` files and incremental tracking included. |
| `define` | `import.meta.env.X` and `process.env.X` replaced by JSON scalars (#2781). A read of an `import.meta.env.X` that `define` does not set, or of `import.meta.env` whole, refuses the publish naming the file, line and key. |
| `imports_from` | `"package.json"`: the imports map generated at every publish from package.json and the lockfile, the explicit entries winning (#2785). A library mapped in `imports`, by its own key, a prefix key or its package's key, publishes though the lockfile does not lock it, so a library is added with one line in `_build.json` and no lockfile edit (#2790); the singleton check still judges its URL. A specifier neither locked nor mapped refuses the publish naming it. `manage_site imports` returns the same map as a proposal, `missing` naming only what neither the lockfile nor `imports` resolves; with `tailwind` set, the stylesheet's `@import "tailwindcss"` is the stylesheet compiler's and is never proposed. |
| `singletons` | Packages beside `react` and `react-dom` only one copy of which may load. In `external` mode a publish is refused when two URLs name one at different versions, a `deps` pin names another version, or an esm.sh URL for a package that peers on one does not pin it; peers come from the lockfile, else the npm registry through the egress guard, and a registry that does not answer leaves them unjudged. |
| `exclude` | Globs kept as source and never served. |
| `sourcemap` | `true` serves maps to anyone; `"private"` writes them and serves them only on a private environment's own address to someone signed in there who manages the site (owner, a manage grant, or an administrator), recorded on the release as `site_releases.private_maps` (#2784); `false` writes none. `manage_site symbolicate` maps a stack trace through them. |
| `tailwind`, `tailwind_input` | Tailwind CSS 4 at an exact version (#2780). `tailwindcss@<version>` is fetched from the npm registry through the egress guard, held to the registry's sha512 integrity, its `dist/lib.js` rewritten for goja by esbuild and kept per version; the stylesheet importing `tailwindcss` is compiled with the release's files split into class candidates (`@source` and `@source not` widen and narrow them), and its output replaces the stylesheet in the entry. No module loader is given, so `@plugin` and `@config` refuse the publish naming the directive. A run is bounded by 30 seconds, 500,000 candidates, 64 MiB of files scanned and 8 MiB of output, and a refusal names the limit. |
| `budgets` | Per entry `js`, `js_gzip`, `css`, `css_gzip`: a warning in the publish result past it, never a refusal (#2783). `js` and `js_gzip` are judged against what loads at start, the entry's script and the shared chunks it imports statically (#2791). |

The build report (`manage_site build_report`, and `builds` in a publish result)
describes what loads when the page starts: the entry's script and every chunk it
imports statically, transitively (#2791). A chunk reached only through `import()` is
loaded when first used and is left out. `start_imports` are the URLs that set imports
when the page loads, `start_bytes` and `start_gzip_bytes` its size, and
`largest_inputs` the modules contributing most to it; `largest_inputs_lazy` names the
modules contributing most to the chunks loaded later.

### Type checks

esbuild removes types and does not check them, so a type error publishes. A site
can ask for each release to be type-checked after it publishes (#2793) by adding a
`typecheck` block to `_build.json`:

```json
{
  "entries": ["app.tsx"],
  "typecheck": {"tsconfig": "tsconfig.json"}
}
```

`tsconfig` is the project file checked, a `.json` path in the site; left out it is
`tsconfig.json`, and a path outside the site or not ending `.json` refuses the
publish. The check is a check, not a gate: the release publishes and the
environment moves whether or not it passes, and a check that could not be queued
is logged and never fails the publish.

- **Queued at publish.** `manage_site publish` reports the queued check as `typecheck: {id,
  status}` when the release's `_build.json` asks for one; the portal reads it
  from the release's type check route. Checks run one at a
  time on each replica, oldest first, from a queue in the database
  (`site_typechecks`); a replica wakes on its own publishes and looks for checks
  another replica queued every 30 seconds. A check whose replica stopped while
  running it is claimed again once its claim lapses (the timeout plus five
  minutes).
- **The compiler.** TypeScript 7's `@typescript/typescript-wasip1-wasm`, pinned at
  `7.1.0-dev.20261030.1` and verified against the sha512 integrity hash the
  registry publishes for that version. It is fetched from the registry once, kept
  in the portal bucket under `sites/_typecheck`, and laid out on the replica's
  disk under `sites.typecheck.dir` (the temporary directory when unset). The
  checks are the one part of the platform that writes files: an image with no
  `/tmp` names a volume there, and a check that cannot write to it fails naming
  the setting. Once any check has run, the laid-out compiler stays there, about
  54 MiB per replica; each check adds the release and its dependency types while
  it runs and removes them when it ends. Give `sites.typecheck.dir` a volume of
  its own rather than a `/tmp` sized for upload spooling: going over an
  `emptyDir`'s `sizeLimit` evicts the pod. It runs as WebAssembly under wazero in
  a worker process of its own (the platform binary run again as
  `mcp-data-platform typecheck-worker`), with `sites.typecheck.memory_limit` as
  its memory limit and 512 MiB more for the worker's own runtime. The worker
  runs in the replica's container, so its memory counts against the container's
  limit beside the server's heap: unset, `memory_limit` is a quarter of the
  container's memory limit (at least 512 MiB, at most 3 GiB; 3 GiB when no limit
  can be read), and startup logs a warning when a worker could take more than
  half the container's limit (#2828).
- **What a check costs in CPU.** Before the compiler reads a file, wazero
  compiles its WebAssembly (about 50 MB) to machine code: about 7 seconds of
  one fast core, and about 100 seconds at a CPU limit of 0.5. A check holds as
  much of the replica's CPU limit as it can get from start to end, so the
  replica's tool calls and script runs share that CPU for the whole check, and
  every publish to a site that sets `typecheck` starts one. A small three-file
  check took 162 seconds at a 0.5 CPU limit, 104 of them compiling the
  compiler, and 35 to 49 seconds on 4 CPUs. Each check reports the compiling
  part as `compile_ms`, and logs it with `duration_ms` in its `site type check
  finished` line.
- **The compilation cache.** `sites.typecheck.compile_cache: true` keeps the
  compiled compiler under `sites.typecheck.dir/compile-cache` (#2833): the
  first check on a replica compiles it, and every later one reads it in under a
  second. It takes about 177 MiB of `dir` for as long as the setting is on, so
  give `dir` a volume of its own with room for it beside the laid-out compiler
  (54 MiB) and the largest release a check lays out; an `emptyDir` keeps it
  until the pod is replaced. It is off by default, which compiles the compiler
  for every check and keeps nothing. Starting with the setting off removes the
  cache; a newer compiler or wazero version leaves the older copy to be
  removed at the next start. A cache that cannot be read or written (a full
  volume) never fails a check: the check compiles without it and logs a
  warning naming why. The cache is machine code the worker runs as it reads
  it, so `dir` must be writable by the platform alone; the compiler itself
  never sees it, since only the release, the standard library and the check's
  state are mounted in its file system.
- **Dependency types.** Read from the release's lockfile: `package-lock.json`
  (versions 2 and 3), `pnpm-lock.yaml`, or a Yarn 1 `yarn.lock`, the first found.
  Each locked package is fetched at its locked version from its `https` tarball
  URL, verified against the lockfile's integrity hash, and only its
  `package.json` and declaration files (`.d.ts`, `.d.mts`, `.d.cts`) are kept. No
  install script runs. Kept files are cached in the portal bucket by the hash they
  were verified against, so a second check of the same packages fetches nothing.
  Every fetch goes through the egress guard (no private, loopback, link-local or
  metadata address) and follows no redirect. A package the lockfile names with no
  SHA-256, SHA-384 or SHA-512 integrity hash (a SHA-1 hash alone does not count)
  or no `https` tarball is not fetched and is listed as `unverifiable`. A Yarn 2+ lockfile carries no npm integrity hash and fails the
  check, naming the lockfiles that work. A `node_modules` folder in the release is
  ignored. A lockfile locking more than 3,000 packages, or over 32 MiB, fails the
  check.
- **Incremental.** Each site environment keeps the compiler's `.tsbuildinfo` after
  its last check (`site_typecheck_state`), and the next check of that environment
  starts from it.

A finished check is one of:

| Status | Meaning |
|---|---|
| `clean` | The compiler exited cleanly. |
| `errors` | Each diagnostic with its `file`, `line`, `column`, `category`, `code` and `message` (at most 1,000; a diagnostic about the project rather than a place in a file, such as TS18003 for an `include` that matches no file, TS6053 for a missing `extends` target or TS5110 for an option the compiler refuses, has an empty `file` and `line` and `column` 0), and `missing`: the packages the code imports whose types were not found (from TS2307 "Cannot find module", relative and `@/` specifiers left out), which the lockfile does not lock. |
| `over_limit` | The compiler needed more than `sites.typecheck.memory_limit` and was stopped. The site is not affected. |
| `unsupported` | The release has no file at the `tsconfig` path, or its tsconfig sets `compilerOptions.baseUrl`, which TypeScript 7 no longer reads; the message says to replace it with `paths` entries that start with `./`. |
| `failed` | The check could not run: the compiler or a package could not be read, the lockfile could not be read, the check ran past `sites.typecheck.timeout`, or the compiler exited without a diagnostic. The message says which; a compiler that crashed is reported with its own panic message and the first frames of its stack (#2830), and one that exited without a diagnostic with the first 4 KiB of what it wrote (#2834). |

A check also reports the `lockfile` read, how many `packages` it locks, how many
were `fetched` rather than read from the cache, `duration_ms`, and `compile_ms`,
the part of it spent compiling the compiler before it read a file (#2833). `queued` and
`running` are the statuses before it finishes; a queued check says how many run
before it (`ahead`).

`manage_site build_report` carries the release's newest check under `typecheck`.
`manage_site typecheck` queues the check again (`site`, `environment` default
`dev`, `release` default the one the environment serves) for someone who may
publish to the environment; the release's `_build.json` must ask for one. A
deployment with no portal bucket, or with `sites.typecheck.enabled: false`, runs no
checks and refuses `typecheck`.

```yaml
sites:
  typecheck:
    enabled: true            # default on
    memory_limit: 0          # bytes one check's compiler may hold; default a quarter of the container's limit, 512 MiB to 3 GiB
    timeout: 5m              # longest one check may run; default 5m
    registry: ""             # where the compiler and package types are fetched; default https://registry.npmjs.org/
    dir: ""                  # writable directory a check lays the compiler and release out in; default the temp directory
    compile_cache: false     # keep the compiled compiler in dir between checks (about 177 MiB); default off
```

A JavaScript import of a stylesheet by URL in `external` mode becomes an `@import`
of it in the entry's stylesheet (#2779), and `import.meta.site` is defined as the
release's `{release, published_at, site}` (#2784): the release's number is fixed
before the compile, and a release written by another publish first is refused as a
conflict to publish again. An entry that reads `import.meta.site` compiles at every
publish.

Every publish, patch and dry run returns `builds`, one report per compiled entry from
esbuild's metafile (#2783): each output's bytes and gzip bytes, its change against
the environment's previous release (a chunk compared by its name without the hash),
the ten inputs contributing most bytes, the URLs the entry imports at start, and
budget warnings. Reports are kept in the release's render index, which
`manage_site build_report` reads.

A dry run of an environment's first publish reports `release: null`, since the
environment serves no release yet (#2817); before, it failed.

`AGENTS.md` at a site's root is the site's guide (#2782): `manage_site get` returns it
(up to 32 KiB, noting when it goes on), and the first `manage_site` read of its files, patch or
publish on a site in an MCP session carries it as `site_guide`, once per
session and site on each replica.

The portal's Files tab marks such a site Compiled and opens its TypeScript in the
editor.

A publish, a copy, a check of addresses and a picture of a page from the portal run in
the background (`site_jobs`): they go on if the browser goes away and can be stopped. The
result of a publish or a copy, such as why it was refused or which pages could not be
copied, is offered to the people who manage the site until one of them closes it. A job nobody has reported
on for fifteen minutes reads as failed, since the replica running it has stopped.

An environment that required approval before v1.177.0 still does
(`requires_approval`; an administrator takes it off and nothing sets it, since
`who_may_release` replaced it): a release reaches it only by promote, and
someone who is not an administrator files a request in Approvals first. Promote
and Approvals show the files changed, added and removed and the redirects added.
A promote that serves a release while a request for that release and
environment still waits, an administrator's own or one an agent's promote
confirmed in its client, withdraws the request (`withdrawn`, its comment naming
who served it) and drops its approvers' emails not yet sent, so nobody is left
to decide what is already live (#2873). The approvers' email names what the
request is for: "release 55 of site marketing to be served in prod",
"the address www.example.com of site marketing to be opened to anyone, without signing in" or
"environment prod of site marketing to redirect to another website".

Every `manage_site` call and every portal write is audited. Requests to a site
are not audited individually; they are recorded under the HTTP route `site`
(`pages` for an application's page origin) and counted per site and environment in
`site_requests_total` and `site_request_duration_seconds`, with
`site_cache_reads_total` counting where each file came from (see
[Observability](observability.md)).

A release is never rendered on the portal's origin.

## Branches

A branch is a separate site that starts from another site's files (#2893). Work on
it for as long as it takes, a redesign or a campaign, while the original goes on
being published to, then release it into the original. It is an ordinary site with
its own name, addresses, environments, releases and access, and its page says which
site and release it started from.

| Step | Portal | `manage_site` |
|---|---|---|
| Start | **New branch…** in the site's menu | `create` with `branch_of`, and `from`: `prod` (the default), `dev` or `empty` |
| Compare | The branch's **Release this branch** tab | `branch_check` |
| Copy the original's changes | **Copy here**, **Compare…** or **Copy N files here** in step 1 of that tab | A person does this on that tab; `publish` with `base` writes a file into the branch |
| Release | **Release into `<original>`…** in step 3 of that tab | `release_branch`, with `release` and `note` |
| End without releasing | **Close branch…** | `close_branch` |

**Starting** needs manage access to the original, and whoever starts the branch owns
it. Release 1 holds the files the original's `prod` or `dev` serves, its redirects and
headers included, byte for byte. The original's grants, domains and application
membership are not copied, and the branch serves the resource folders of the
original that its owner can read; the others are named in `folders_left_out`.

- Pages compiled or rendered for the original are copied as they are, so an address
  written into them at build time (`import.meta.site`) stays the original's until the
  branch publishes the page again.
- A branch is not a part of the original's application. A page that calls
  `/endpoints/` gets no answer on the branch until the branch's environment is added to
  an application.
- A branch cannot be branched.

**The check** compares the branch's newest release with the original as it is now:
what `prod` serves, or `dev` when nothing was promoted.

- *Changes*: the files the original changed, added or removed since the branch
  started, and for each whether the branch changed it too, left it as it was, or does not
  have it. Releasing replaces these files with the branch's, so copy any change worth
  keeping into the branch first. **Copy here** on that tab (#3083) puts the original's
  current version of a file, or of every file the branch left unchanged, into the
  branch's `dev` as one release, and removes the ones the original removed. A file the
  branch changed too is copied only once the person agrees to replace it. Copying needs
  manage access to both sites and writes only to the branch's `dev`. An open branch's
  page lists its steps: a release of its own, the original's changes not carried over,
  the missing pages, the release into the original and the promote there. Work in the original's `dev` that is not promoted is
  named and not compared.
- *Missing pages*: the pages the original serves that the branch has no page or
  redirect for, each with a redirect suggested. **Use suggestion** and **Choose…** publish
  a redirect into the branch's `_redirects`, in its `dev`, or mark a page that is meant to
  go.

Neither stops a release. Someone who manages the branch and cannot open the
environment compared is refused the check, and is told whom to ask.

**Releasing** needs manage access to both sites. One release of the branch (the
one its `dev` serves unless another is named) becomes one new release of the
original, with the same files and redirects. It replaces the original's files; nothing is
merged. It lands in the original's `dev` and nowhere else, and goes on to people the
way every release does, through the original's environments, approvals and
[who may release](#environments-and-promotion). The original keeps its name, domains,
grants, folders, traffic and application membership. Its release's note names the
branch and the branch's release, and to undo it, roll the original back.

A released or closed branch is read-only: every publish, patch, promote and
rollback of it is refused, and it cannot be opened again. Its pages are still served and
it can be shared or deleted. Of two people releasing at once, one succeeds and the other is
told the branch was released.

Deleting the original makes its open branches ordinary sites, and a branch that had
ended takes releases again. While a branch is open, the cleanup keeps the release it
started from (`kept_by` names the branch), so the check can always compare.

Every start, release and close is audited as a `manage_site` call naming both sites.

## New site from a site

A copy of a site is a separate site from the start (#3256): the way a second
storefront, event or client site begins from one that works. Nothing links the two
afterwards, so a later change to either does not reach the other. For work that goes
back into the original, start a [branch](#branches).

```
manage_site command=create name=harbor-events copy_of=harbor from=prod
  files=[{"path":"_data/site.json","content":"{\"name\":\"Harbor Events\"}"}]
```

In the portal it is **Duplicate site…** in the site's menu. (**Copy a website into
dev…** in the same menu copies pages of a website on the internet into this one.)

- **Who.** It needs manage access to the original; the new site is owned by whoever
  copies it and is private. A site the caller cannot open is answered as one that does
  not exist.
- **Files.** Release 1 holds what the original's `prod` serves, or its `dev` when
  nothing was promoted or `from` is `dev`, byte for byte, with its redirects and
  headers. It lands in the new site's `dev`; nothing is promoted. `files` and `delete`
  change the copy in the same call, as release 2, and are checked as any publish is.
- **Folders.** The new site serves the same resource folders, each environment's own
  included, so both sites read the same records until its mounts are changed. The caller
  must be able to read every one: a folder they cannot read refuses the copy by name.
- **Environments.** The same names in the same order, with the deployment's default
  settings: approval, internal view and releases kept are not copied.
- **Left behind.** Domains, access and application membership. `not_copied` names the
  ones the original has, so they can be set up on purpose.
- **A refusal leaves nothing**: no site, no name taken and no stored file.

## Releases kept

Each environment keeps its last `keep_releases` distinct releases, the deployment's
default (`sites.releases.keep_default`, 50, or **Releases kept per environment** in
Admin > Settings > Sites) unless it has its own: `manage_site set_environment
keep_releases=N`, `0` for every release, `"default"` to return to the default, also
in the environment's **Settings…** in the portal. Only the owner or an
administrator changes it, since a lower limit removes rollback history at the next
cleanup.

A release stays while it is in any environment's window, an environment points at
it, an application release pins it, a pending approval request names it, or an open
[branch](#branches) started from it. The
daily cleanup (one replica at a time, under an advisory lock) removes every other
release's file rows and the objects no kept release names, compressed forms
included. A removed release keeps its record, marked `pruned`, so the deployments
and approvals that name it read as before; it cannot be served, compared, promoted
or rolled back to, and the refusal names the limits (a comparison's refusal names
only the release). A move that started while a cleanup was deciding waits for it
and is then refused if the cleanup removed its release. A kept release that read its
files through a removed one is rewritten first, onto its nearest kept ancestor or
whole, and checked to resolve to exactly the files it held. Files stored before
v1.157.0 under a release's own prefix stay while any kept release names them.

The same cleanup deletes objects under a site that no release names (a render that
failed, a delete that failed) once they are older than `orphan_grace`, and refuses
a site where more than half of what it holds reads as orphaned. In report mode it
decides exactly as delete mode does and deletes nothing.

A publish and a cleanup never overlap on one site's stored files. A publish holds
them from its first stored file until its release is recorded, and a cleanup holds
them from before it decides until its deletes finish (`site_object_holds`). The
cleanup leaves a site with a publish in progress for the next run, and a publish
that starts while a cleanup is deleting waits up to a minute and is then refused,
saying the cleanup is running. Holds expire, so a replica that stopped while
holding one blocks the other only for a few minutes; a publish whose hold ran out
is refused rather than recorded. A site whose bucket cannot be listed still has
its releases cleaned up, and the run reports `orphans_unchecked` for it.

| Route | What it does |
|---|---|
| `GET /api/v1/admin/sites/retention` | The default, the mode, the grace, the interval, and the recent cleanups' counts |
| `POST /api/v1/admin/sites/retention/run` | `{mode: "report" or "delete", site?}`: a cleanup now, answering which releases it removes per site and the files, bytes and orphans |

`manage_site get` shows each environment's `keep_releases`,
`keep_releases_default` and `releases_kept`; `releases` and the portal's release
reads carry `pruned` and `kept_by` (the environments, `application <name>`,
`branch <name>` and `approval` that keep each release).

`releases` answers a page of them, newest first (#3091): `limit` (20 without it, at
most 200) from `offset`, with `total`, the count of every release the site has. Each
release carries `served_by`, the environments serving it now, `[]` for none. A
`limit` above 200 or below 0, or a negative `offset`, is refused naming the range.

## Exporting a release

`manage_site export` files a zip of one release in the caller's library and answers
a download link (#3093). It names the release by `environment` (the one it serves) or
by `release` number, not both. `rendered` (default `true`) zips the pages the release
serves, byte for byte; `false` zips its source, the templates, layouts and `_data`
publish read, with `_redirects`, `_headers` and `_application` written back as files,
so `publish archive=` takes the zip back as the same release. A release that is not
rendered has the same files either way.

- **Where it goes.** `exports/sites/<site>/<site>-<n>.zip` in the caller's own
  library (`<site>-<n>-source.zip` for the source), or the `path` and `filename` the
  caller names, with `scope` and `scope_id` as a library write takes them. A name
  already taken is refused, `A file named <name> is already in <folder>. Choose another
  name.`, and nothing is replaced. The answer gives the `reference`, the `resource`
  and a `download_link` with `download_link_expires_at`, a single-download link like
  the one a resource read gives.
- **Who may.** Only someone who can edit the site: the source can hold templates and
  data its visitors never see, and a private environment's served pages are no more
  open than the environment. A refused caller gets nothing written.
- **Who sees it.** Nobody else until it is shared, and the answer says so. When the
  caller names a folder a site serves, the answer says `served: true` and that
  everyone who can open that site can now open the zip.
- **From a script.** A [script run](../scripts/running.md) may export (#3744), with the
  access of the script's author: a site they may not read does not exist for the run, and
  a library they may not write to refuses it and keeps nothing. The zip is filed in the
  author's own library unless the script names another, and the answer has no
  `download_link`, which would open the zip for whoever holds it. Nothing is replaced, so a
  script that keeps a copy every night names the file itself, with the date for example, or
  exports only when `releases` shows a new one. `promote`, `rollback` and everything else that
  changes what visitors are served stay a person's.
- **What is left out.** Pages made from a content folder are not part of a release.
  For an environment with content folders the answer carries `left_out`: the
  `content_folders` it serves, its own or the site's (every environment's, for a
  release none serves), and for served pages the count of `pages` the environment
  serves from them and their `paths` (the first 50).

### Comparing what two releases serve

A change to a layout or an include can alter every page of a site, and is often meant to
alter none. `compare` says which it did (#3571):

```
manage_site command=compare site=marketing from=12 to=dev
manage_site command=compare site=marketing from=prod to=marketing-redesign/dev path_pattern=blog/**/*.html
```

It compares the files each side serves, not its source. The answer has:

- `counts` for the whole site: `different`, `added`, `removed`, `whitespace` and
  `identical`;
- `pages`, the paths that are not identical, `different` first, then `added`, `removed`
  and `whitespace`, 25 at a time with `total` and `next_offset`. A `different` text file
  has an `excerpt`, its first differing lines `from` each side and `to` the other, each
  with its line number;
- `redirects_added` and `redirects_removed`.

`whitespace` means the two are the same once a run of whitespace is read as one space, and
none counts beside a block element such as `<p>` or `<div>`. Whitespace inside `pre`,
`textarea`, `script`, `style` and an attribute's value counts, and so does all of it in
CSS, JavaScript, JSON and plain text. An image or other binary file, and a file over 1 MB,
is compared by its digest, and its `note` says so.

A branch's release can be either side, so it can be compared before it is released. A
release the release limit removed is refused by its number. Pages made from
[content records](#content-folders) belong to an environment: they are compared when both
sides are environments, and `left_out` says so when one is a release. Mounted media is
not compared.

The answer holds page text, so it takes what reading the site's files takes, on both
sides: any release for the people who manage the site, and for anyone else only what an
environment they can open serves now.

`manage_site diff` with `rendered: true` is one page's whole change. In the portal,
a release's page shows the counts, the pages in three groups (**Different**, **Added or
removed** and **Whitespace only**) and **View change** for one page, to the people who
manage the site; anyone else who opens it sees the paths that changed.

## Media folders

A site mounts managed-resource folders at URL prefixes for what changes without a
release: images, video, downloads, data a page loads, and the records its pages are
made from:

```
manage_site command=update site=marketing
  media=[{"prefix":"/media/","scope":"global","folder":"sites/marketing/media"}]
```

`media` is the whole list (`[]` removes every mount), also `PATCH
/api/v1/portal/sites/{site}` with `{"media": [...]}` and the Content tab in the
portal. A prefix is a path under the site such as `/media/`, never `/`, `/_...` or
`/.well-known/`; a site has at most 20.

The gateway answers a path from the release first, then the longest mount whose
prefix it starts with, then the redirects and the 404 page. A mounted file is
served by range with its validators on every environment, with that environment's
access; publish, promote and rollback leave media alone and it counts toward no
release limit. Files are held in memory and on disk as release files are (#2956):
one replaced with `manage_resource replace_content` shows at once on the replica that
replaced it and within about a second on the others. JSON, CSV and other text is
sent compressed, and a file whose name carries a content hash is kept by browsers.
A mount serves only what its folder holds now: a file moved out of it stops
answering at its old address at once (the library's own reference to the old
address keeps working for the file's readers), and a file moved within it answers
at its new path.
HTML, SVG, JavaScript and XML in a mount are sent as downloads, so a media folder
cannot become a second, unreviewed site.

**A mounted file answers at the path it was given, too (#3568).** The library files a
name in lowercase, turns spaces into hyphens and drops characters such as `(`, `)` and
`@`, and a folder's name is cut at 31 characters, so `Team Photos/Lobby (front).PNG`
is stored at `team-photos/lobby-front.png`. The pages of a site built elsewhere ask for
the path they were written with, so both answer: `/media/Team%20Photos/Lobby%20(front).PNG`
and `/media/team-photos/lobby-front.png` serve the same bytes with the same `ETag`, to
`GET`, `HEAD` and a range, under the same access and the same `visible_from` and
`visible_until`. Nothing in the pages or the files has to be renamed. It holds for a file
extracted from an archive or a bucket and for one uploaded alone. No other spelling
answers: `LOBBY%20(front).png` is a 404, and so is a path with an encoded slash or a
control character. A file filed before given names were kept (#3026) answers at its stored
address only. A file's details in Resources list its **Website addresses**: each site and
environment that serves it, for the sites you can open.

Mounting publishes the folder: whoever mounts must manage the site and be able to
read the folder, and its files are then public at a public domain. A folder that
holds no file yet is mounted by someone who may write to it, by the rule an upload
there meets (#3007), so a site can mount the folder its uploads will land in and
serve each file from the moment it is filed; anyone else mounts only a folder that
is there. The folder's library is `global`, `persona`, `project` or `user`: a project's
Resources folder mounts with `scope=project` and the project's id (#3567). The people
who open the site may not be the people who open the folder, so the answer to a
`manage_site` call that sets folders carries `folders_open_to`, who opens the files on
each environment, and the portal's folder dialog says the same before you add one.
A file in a mounted folder is refused deletion (`manage_resource delete`, or `DELETE
/api/v1/resources/{id}` answering 409) unless forced (`force=true`).

### Each environment's folders

An environment may put a folder of its own behind one of the site's prefixes (#2956),
and serves the site's otherwise:

```
manage_site command=set_environment site=harbor environment=preview
  media=[{"prefix":"/content/","scope":"global","folder":"sites/harbor/preview","content":true}]
```

`content` is the environment's own (#3162): `true` makes the folder's records pages of
this environment and `false` serves its files as they are, whatever the site's mount
says. Left out, it stays what it is at the prefix. `{"prefix":"/content/","content":false}`
changes only that, for the folder served there now, and is decided as any other change
of folder is. `get` answers each environment's `folders`: every prefix with the folder
it serves, `content`, and `own` for one that is not the site's. The portal's
Environments list shows the same table.

A prefix given neither goes back to the site's. Promote and rollback never change
it, a rename keeps it, and removing the environment removes it. It needs read access
to the folder, and is decided as a release into the environment is: an agent's change
anywhere but `dev` waits on a person, unless anyone may release there.

### Content folders

A mount with `content: true` is a folder of records the site's templates make pages
from, with no release (#2955). Each folder directly in it is a collection and each
JSON, YAML or Markdown file in that a record, read as `site.data.<collection>` exactly
as a release's `_data` is. A collection is in one or the other, never both.

- **A release is the code; an environment's pages are that release rendered with the
  environment's records.** When a record is added, changed, moved or deleted, one
  replica renders the pages that read it, in the background and a few seconds later,
  and every replica serves them as files. Other pages are left alone.
- **Moves.** A publish, promote or rollback renders the release with the target's
  records first, and is refused, naming the record, when it does not render. None of
  them changes content.
- **A publish checks the release with every content collection empty** (#3024). The
  same release is served with each environment's own records, so a publish reads
  none of them, and a template must work when a collection is empty. A page that
  fails after reading one says so, naming the collection: guard a read of a record
  that may not be there, `{% if posts.first %}`.
- **A dry run reports the pages content makes** (#3094). A publish's `dry_run`, and
  the check the portal's Save dialog makes before a save, render the release with the
  target environment's records through the same path the publish takes, and store
  nothing. The pages those records make are listed under `outputs.from_content`:
  `pages` (the first 100) and `total`, the `collections` they come from and the
  `templates` that make them. They are never in `added`, `changed` or `removed`, and
  `outputs_changed` counts only the release's own pages. A page the environment makes
  from content now whose record is gone from its folder is listed in
  `outputs.removed` and in `from_content.removed`. The Save dialog shows them on their
  own line, "25 pages from content", or "24 pages from content · 1 removed" naming the
  page. A site with no content folders answers as it did, with no `from_content`.
- **A record's times decide when it shows** (#3253). A file's `visible_from` and
  `visible_until`, set by `manage_resource` create or update or by **On sites** in the
  file's Edit dialog, take it off the site outside them: its page answers as an address
  that never existed, and no listing, feed, `sitemap.xml` or `search.json` a template
  makes from the collection holds it. The page appears or goes within a minute of the
  time, and nothing has to be scheduled. The same times hold for a file a mount serves
  as it is, to the second. A page is cached no longer than until the next time. When the
  render after a time fails, the pages of what is hidden still go, and the rest stay as
  they were. `content` on the environment names a file that waits to a person who can
  open the folder, never to a visitor.
- **A bad record breaks nothing.** The last good page stays up. The Content tab, and
  `content.failures` on the environment in `manage_site get`, name the record, the
  line and the reason.
- **A record is not code.** Whoever writes to the folder may not manage the site, so
  a record's text is escaped wherever a template puts it, and HTML in it loses
  scripts, event handlers, frames, forms and styles. A record cannot take an address
  that is in use. A template must not load a script from an address a record gives.
- **Limits.** 64 MiB of records for one environment, 4 MiB for one record, and
  `sites.max_release_files` files.

On a site of 10,000 records, rendering one edit took 0.2 seconds on two cores, with the
heap reaching about 230 MB (`BenchmarkOneEdit` in `internal/site/sitecontent`). A
render no environment serves is removed, with the pages only it stored.

## Domains

Whoever manages a site adds a domain with `add_domain`, or Add domain on the site
page, naming the environment it serves; an environment that does not exist yet is
created, placed by `after`. The domain is **private** unless the
request asks for public, which only the owner or an administrator can; on an
environment that requires approval, someone who is not an administrator adds it
private and the request to make it public goes to Approvals. `dev` cannot have a
domain: it is where changes are made, not an address people rely on. Only an
administrator maps a hostname to an application, whose domain answers by the
application's own rules and has no public setting.

The gateway answers an added hostname before the platform's routes, so the
portal's hostname, the OAuth and sign-in issuers' hostnames, anything under the
pages domain and anything under the session cookie's `Domain` are refused. If the
deployment answers on any other name, such as an internal service name, list it in
`sites.reserved_hostnames`; that name and everything under it are refused too.

A domain on an environment that requires approval can be removed only by an
administrator, since moving it to another environment would publish to it
unapproved.

### Primary and redirecting domains

Most public websites answer at two hostnames and want one of them to win:
`example.com` serves and `www.example.com` sends its visitors there, or the other
way around (#2687). One domain of an environment can be its **primary**, the
canonical hostname. Every other domain of that environment either **serves** the
release (the default, and every domain added before this) or **redirects**: the
gateway answers every request with a permanent redirect to the primary, path and
query kept, `301 Moved Permanently` for `GET` and `HEAD` and `308 Permanent
Redirect` for any other method, with `Cache-Control: public, max-age=3600`. A
redirect domain reads no release and serves nothing. It answers anyone when the
primary is public; when the primary is private it asks for the sign-in, as the
primary would, before it redirects. Either direction works with no special case
for `www.`: whichever domain is primary wins.

`add_domain` and `set_domain` take `primary: true` and `mode: serve|redirect`,
and the site's Domains tab shows which domain is the main one, with **Make it the main
domain…**, **Redirect to the main domain…** and **Open the website instead of redirecting**. Making a domain primary takes the mark
from the previous primary, which keeps serving; a primary always serves. A domain
cannot redirect on an environment with no primary, and a primary that other
domains redirect to cannot be given up until another domain is primary or those
domains serve. It can be removed: the domains that redirected to it then serve the site
themselves. A change takes effect at once on every replica, and
promote and rollback leave it alone: it belongs to the environment's domains, not
to a release. The environment's address, and the site's production address, is
its primary; a redirect domain is never an address. The temporary,
environment-wide redirect is a different thing: [Offline and
redirecting](#offline-and-redirecting) answers `302` with `no-store`.

`GET /api/v1/admin/sites/domains` lists every site address (each main address and
each `<site>--<env>`) and every domain, with each domain's `primary`, `mode` and,
for a redirect domain, `redirects_to`, for the system administrator's ingress rules.
A redirect domain needs the same ingress and certificate as any other hostname;
the gateway answers the redirect.
A `<site>--<env>` no certificate can be issued for (a two-character site's, #2611)
is left out.

### Certificates

The platform checks the certificate each domain serves (#3114), so an expiring or
missing one is seen before visitors see a browser warning. A check is one TLS
handshake to the domain on port 443 that sends the name and nothing else: no
request, no credentials. It runs when a domain is added, when the [Site
routing](../scripts/integrations.md) script first answers that it is ready (#3746), every
12 hours on one replica, and when someone asks with **Check again**. The domain's state
is one of:

| State | Shown as | Means |
|---|---|---|
| `issued` | Issued, with the issuer and expiry | A certificate that covers the name and verifies |
| `expiring` | Expires in N days | Within 14 days of expiry |
| `expired` | Expired | Past its expiry |
| `not_served` | Not yet served | No certificate for this name: the handshake failed, the certificate is for other names or does not verify, or the name does not resolve. The error says which, and where the name resolves; beside it the [Domain addresses](#domain-addresses), only when they are saved and the name resolves to none of them |
| `private` | Not checked | The name resolves to a private, loopback, link-local or shared address, or is an internal name (`localhost`, `*.internal`, `*.svc.cluster.local`). The platform connects to no such address, so nothing is checked |

An `issued` or `expiring` certificate never carries an address comparison: the
handshake at the address the name resolves to proves the platform serves it
there. An `expired` one names where the name resolves, and the Domain addresses
in the same way as `not_served`. `manage_site domains` answers `expected` only
then.

Only the state, the
issuer, the expiry, the last error and the addresses are kept, in
`site_domain_certificates`; a check that cannot reach the name keeps the last issuer
and expiry beside the new error. The error is one of a fixed set of sentences or the
server's own TLS alert, and never names the platform's own or its resolver's addresses.

Check again is for whoever can edit the site (an application's domain, an
administrator). A second one within a minute of the last answers the last result
with `checked: false` and `next_check_at`, without connecting. Everyone who can see
the site sees its state on the Domains tab, and Admin > Domains shows it for every
domain. The addresses a name resolves to can be inside the network, so they are
shown only to whoever can edit the site and to administrators, and `manage_site
domains` carries a domain's certificate only to them.

When a site domain's certificate comes within 14 days of expiry, and again at 3
days, the site's owner and each person given manage on it get one platform
notification, *A certificate on `<site>` expires in N days*, with the last error and
a link to the site's domains. Each notice is sent once for a given certificate: a
renewed one starts over. An application's domain sends none; Admin > Domains shows
it.

## manage_site

| Command | What it does |
|---|---|
| `create` | A site with `dev` and `prod`, `prod` holding the main address. `branch_of` starts it as a [branch](#branches) of another site, `from` that site's `prod` (the default), `dev` or `empty`. `copy_of` makes a [separate site](#new-site-from-a-site) from another's files and folders, with `from`, `files` and `delete` |
| `check_paths` | What a request for each path gets from an `environment` (default `dev`), by the routing it serves (its release or content pages, `_redirects`, mounted folders and not-found page), with no page fetched (#3150). `paths` (up to 5,000; a URL counts as its path) or `paths_ref`, a text resource with one path per line (blank lines and `#` lines skipped). Answers `checked`, `counts` by result (`page`, `file`, `redirect`, `not_found`, `endpoint`, `offline`, `unreadable`, `invalid`) and `not_pages`: each path that is not a page with its `status`, a redirect's `target` and `from` (`release`, `rewrite` or `media`). For whoever can see the environment; a private source map answers `not_found` to someone who does not manage the site |
| `compare` | What changed in the pages two releases or environments serve (#3571): `from` and `to`, each a release number (`"12"`), an environment (`"prod"`) or a branch's (`"<branch>/dev"`); `to` is `dev` and `from` the release `to` was made from when left out. `path_pattern` and `change` narrow the list, `limit` (1 to 200, default 25) and `offset` page it. See [Comparing what two releases serve](#comparing-what-two-releases-serve) |
| `branch_check` | Compares a branch with its original: `changes` (each `path`, what happened `there` and how the branch holds it `here`) and `missing_pages` (each `page` with the `redirect_to` suggested), at most 500 of each with the totals |
| `release_branch` | Releases a branch into its original's `dev`: `release` (default the one the branch's `dev` serves) and `note`. The branch is read-only after |
| `close_branch` | Ends a branch without releasing it. It is read-only after, and the original is not changed |
| `set_environment` | Creates, places or changes an environment: `after` (the environment it goes after, or moves after), `internal_view`, `who_may_release`, `keep_releases` (owner and administrators), `shared_cache_seconds` (0 to 60), `media` (the environment's own [folders](#each-environments-folders)), `access` (`platform` or `application`, #2878), and `main: true` to give it the main address. `public` is refused: it is a setting of a domain. `status` (`online`, `offline` with `message` and `back_at`, `redirect` with `redirect_to` and `keep_path`) changes what it answers; `rename_to`, alone, renames it; `who_may_release` `anyone` is refused, an administrator's in the portal |
| `remove_environment` | Removes an environment between dev and prod with no domain, main address, application part or running job |
| `update` | `description`, `owner_email`, `main_environment` to move the main address (`""` gives it to none), and `media`, every mounted resource folder |
| `publish` | A new release into `dev` (files, an archive or a folder; `base` overlays dev's release). A file takes `content` or `content_ref`, a managed resource's bytes (#3095). The answer has how many `redirects` and `headers` rules the release has, with `redirects_added`, `redirects_removed`, `headers_added` and `headers_removed` against the release before; `verbose` lists every rule in `release` (#3172) |
| `promote`, `rollback` | Move an environment's pointer; `promote` takes the release of the environment before `to` |
| `grant` | `email`, `persona` or `project`, `level` (`view`; `manage` is for a person or a project's named Leads and Members, site-wide), and `environments` the view grant opens (none is every private environment). With `project`, the grant is to the team of a project the site is linked to and follows the team as it stands ([Site access for the team](projects.md#site-access-for-the-team), #2910). A grant to an `email` answers `account_exists`, and when no one has signed in at that address yet a `note` that the grant takes effect at its first sign-in (#3139); it is never refused for that, and the portal's Share dialog shows the same note |
| `revoke` | `email`, `persona` or `project` |
| `add_domain`, `set_domain`, `remove_domain`, `domains` | Domains. `domains` lists the domains of applications and of the sites the caller can open, each domain of a site they manage with its [certificate](#certificates); with `hostname` it checks that domain's certificate again and answers it, at most once a minute. `add_domain` with `public` opens the domain to anyone; `set_domain` with `hostname` and `public` changes it later. `primary: true` makes a domain its environment's primary and `mode: redirect` answers it with a permanent redirect to the primary, on either command; `remove_domain` refuses a primary others redirect to. `after` places an environment `add_domain` creates |
| `crawl` | Copies an existing site into `dev`: one file per path, the files each page loads (with the query string or redirect they need), and a redirect rule for each page that moved; what could not be copied is listed in `skipped` |
| `capture` | Draws a page and returns the picture: `environment` (default `dev`), `path`, `size` or `sizes` (a name or `1100x800`), `full_page`, `resource`, `clip_selector` or `clip`, `output_width`, `format`, `quality`, `steps`, `loaded`, `accessibility`. See [Seeing a page](#seeing-a-page) |
| `typecheck` | Queues a release's [type check](#type-checks) again: `environment` (default `dev`) and `release` (default the one it serves); the release's `_build.json` must ask for one. `build_report` carries the newest check under `typecheck` |
| `export` | Files a zip of a release in the caller's library and answers its `reference` and `download_link`: `environment` or `release`, `rendered` (default `true`; `false` for the source), `path`, `filename`. Needs edit access. See [Exporting a release](#exporting-a-release) |
| `get`, `list`, `releases`, `deployments` | Read, of the environments the caller can open (see [Who may do what](#who-may-do-what)). Of a site they can open nothing of, `get` answers the name and the owner to ask, and the others that there is no such site; `releases` takes `limit` (default 20, at most 200) and `offset`, answering `total` and each release's `served_by`; `get` answers the environments in their order, each environment's `addresses` and `pages_addresses`, the site's `production_address` (the portal list's), the site's `domains` with each one's `public`, `primary`, `mode` and `redirects_to`, and `traffic`, the last 24 hours for the site and per environment. `list` is the sites the caller manages or can open an environment of; it takes `query` (a part of a name, description, owner or domain hostname), `limit` (at most 200) and `offset`, answering `total` and each site's `production_addresses` (#2658) |
| `outline`, `locate`, `get_content`, `stats`, `diff` | Read the text of a site's files: `path` names a file, a folder ending in `/`, or nothing for every file; `rendered` reads what is served. Who may read an environment is as for `get`; `diff` needs manage (see [Changing a site in place](#changing-a-site-in-place)) |
| `patch` | Anchored edits of one file (`edits`), of a folder's (`path_pattern`), or of files named one by one (`file_edits`, which also adds new ones), as one release of `dev`. Needs manage |

`default`, the old name of `dev`, is read as `dev` wherever an environment is named
for one minor release, and the answer carries a `note` saying so. An application
part `<site>/default` is added as `<site>/dev`.

## Portal routes

| Route | What it does |
|---|---|
| `GET /api/v1/portal/shared-sites` | The environments a share to the caller's verified email or persona opens, each `{site, environment, address, online, message?}`, in site name order; `[]` for none. Every signed-in person, external included; nothing else of those sites is named (#2718) |
| `GET /api/v1/portal/sites?q=&limit=&offset=` | The sites the caller manages or can open an environment of that `q` names (every word is in the name, the description, a domain of the site's own or the owner's address before the @, any case; a word with an @ is compared with the whole address, #3734), `limit` at a time (at most 200, every match without it) from `offset`; `total` counts every match. The query and page are applied before anything is read per site (#2658) |
| `GET /api/v1/portal/sites/{site}/environments/{name}/tile` | The environment's tile, a PNG of the release it serves, to someone who may open the environment; the picture another environment the caller may open has of the same release while it has none (#3706); 404 for none, no release, offline or redirecting, or one the caller may not open (#2658) |
| `POST /api/v1/portal/sites/{site}/environments/{name}/tile` | Has the picture drawn again, for whoever manages the site (#3706). 204; 422 where nothing draws or no release is shown |
| `PUT /api/v1/portal/sites/{site}/environments/{name}` | Creates, places or changes an environment. Body `{who_may_release?, requires_approval?, internal_view?, keep_releases?, shared_cache_seconds?, media?, after?, access?, status?, message?, back_at?, redirect_to?, keep_path?, reason?, rename_to?}`, a field left out left alone; `keep_releases` is a number or `"default"`, `who_may_release` `anyone` is an administrator's, `requires_approval` is only turned off, and `public` is refused. Answers `{site, status, note?, approval?}` |
| `POST /api/v1/portal/sites/{site}/environments/{name}/capture` | `{path?, size?, sizes?, full_page?, color_scheme?, clip_selector?, clip?, output_width?, format?, quality?, steps?, width?, height?, keep_scroll?, loaded?, accessibility?}`: the page drawn, with `image` as a `data:` URL, `drawn_at` and `settled`, and `pictures`, each with its own `image`, when there are several |
| `GET /api/v1/portal/sites/{site}/environments/{name}/capture-account` | The application account the caller's captures are drawn as (#3006): `{needed, confirmed, email, name, issuer, confirmed_at?, signed_in, address}`, `address` being where to sign in and confirm it |
| `DELETE /api/v1/portal/sites/{site}/environments/{name}/capture-account` | Forgets the account the caller confirmed |
| `DELETE /api/v1/portal/sites/{site}/environments/{name}` | Removes an environment between dev and prod |
| `POST /api/v1/portal/sites/check-name` | `{name}`: what the typed name becomes, its addresses, `environment_name_room` and `refusal?` |
| `GET /api/v1/portal/sites/{site}/file/content?path=&release=` | One file's bytes for the viewer |
| `GET /api/v1/portal/sites/{site}/traffic?range=&environment=` | The site's traffic |
| `POST /api/v1/portal/sites/{site}/domains` | `{hostname, environment, public?, reason?, before?, after?}`. Answers the domain with `status` (`done` or `awaiting_approval`) and `approval?` |
| `PUT /api/v1/portal/sites/{site}/domains/{hostname}` | `{public, reason?}`: makes one domain public or private. Answers as above |
| `POST /api/v1/portal/sites/{site}/domains/{hostname}/check` | Checks the domain's [certificate](#certificates) again, for whoever can edit the site. Answers `{hostname, certificate, checked, next_check_at?}`; `checked` is false within a minute of the last check |
| `PUT /api/v1/portal/sites/{site}/main-environment` | `{environment}`; `""` gives the main address to none. Owner and administrators |
| `GET /api/v1/portal/sites/{site}/access` | `{owner_email, grants, personas, not_signed_in}`: each grant's `email` or `persona`, `level` and `environments`, every persona a share can name, and the granted addresses no one has signed in at yet, which the Access tab marks *Not signed in yet* (#3139) |
| `PUT /api/v1/portal/sites/{site}/access` | `{email? or persona?, level, environments?, notify?}`; a grant to an email answers `account_exists`, and a `note` when no one has signed in at it yet (#3139) |
| `DELETE /api/v1/portal/sites/{site}/access?email=` or `?persona=` | Removes the grant; applies on the next request |
| `GET /api/v1/portal/sites/{site}/team-grants` | `{grants, projects}`: the site's grants to project teams, and the projects it is linked to that the caller can grant (#2910) |
| `PUT`, `DELETE /api/v1/portal/sites/{site}/team-grants/{project}` | `{level, environments?}` grants the project's team; `DELETE` removes it |
| `GET /api/v1/portal/sites/{site}/releases?find=&environment=&limit=&offset=` | The site's releases, newest first, `limit` at a time (20 without it, at most 200) from `offset`, with `total` and the page's `limit` and `offset`; out of range is `400` naming it (#3091). `environment` keeps the releases that environment has served. Each carries `changes`: the files `added`, `changed` and `removed` since the release numbered before it, and `size_change` in bytes, counted when the release is written; absent when that release's files were removed first. `find` keeps the releases whose note holds it, any case (at most 200 characters), and for someone who manages the site those that wrote a file whose path holds it (#2895) |
| `GET /api/v1/portal/sites/{site}/releases/{number}` | One release with its files (none once removed, and for someone who does not manage the site) and `deployments`: every move naming it as `from_release` or `to_release`, newest first, in the environments the caller may open (#2895) |
| `POST /api/v1/portal/sites/{site}/releases/{number}/export` | `{rendered?, path?, filename?}`: what `manage_site export` does, for someone who can edit the site; answers the same fields (#3093) |
| `POST /api/v1/portal/sites/{site}/publish` | `environment` is `dev`, and may be left out |
| `GET /api/v1/portal/sites/{site}/branches` | `{branches}`: the site's [branches](#branches), newest first, to someone who manages it |
| `POST /api/v1/portal/sites/{site}/branches` | `{name, description, from}`: starts a branch. `201` with the new site, its `release`, `address` and `folders_left_out`; `403` for someone who does not manage the site |
| `GET /api/v1/portal/sites/{site}/copies/plan` | What a [new site from this one](#new-site-from-a-site) can start from: `from`, each environment with its release and file count, `prod` first, and `folders`, how many resource folders it would share. To someone who manages the site |
| `POST /api/v1/portal/sites/{site}/copies` | `{name, description, from}`: makes a separate site. `201` with the new site, its `release`, `address`, `files`, `folders`, `copied_from` and `not_copied`; `403` for someone who does not manage the site or cannot read one of its folders, `422` when the environment has no release |
| `GET /api/v1/portal/sites/{site}/branch/check` | What `branch_check` answers, for a branch |
| `POST /api/v1/portal/sites/{site}/environments/{name}/check-paths` | `{paths}`: what `check_paths` answers, for whoever can see the environment (#3150). In the portal, **Check a list of addresses…** in an environment's menu on the Environments tab, with a pasted list or a sitemap of up to 5,000 addresses, a page with a similar name beside each one that is not found, and redirects for them added to `dev` in one release |
| `GET /api/v1/portal/sites/{site}/compare?from=&to=` | The files `changed`, `added` and `removed` between two releases, by path alone, and the redirects added and removed. For whoever can find the site |
| `GET /api/v1/portal/sites/{site}/compare-pages?from=&to=&change=&path_pattern=&limit=&offset=` | What `manage_site compare` answers (#3571); `change` may be repeated. `403` for someone who cannot read both sides, `422` for a release the release limit removed |
| `GET /api/v1/portal/sites/{site}/compare-pages/diff?from=&to=&path=` | One path's unified `diff` as each side serves it, with its `change`; `truncated` past 256 KB |
| `GET /api/v1/resources/{id}/site-addresses` | Where sites serve a file (#3568): `addresses`, each `site`, `environment` and `address`, for the environments the caller can open, and `others`, true when it also answers where they cannot. `404` for a file they cannot read |
| `POST /api/v1/portal/sites/{site}/branch/copy` | `{paths?, all_unchanged?, replace?}`: copies the files the original changed into the branch's `dev` as one release: those in `paths`, or every one the branch did not change with `all_unchanged`, a file the branch changed too only with `replace`; answers `{branch, original, original_release, release, copied, removed, address}` |
| `POST /api/v1/portal/sites/{site}/branch/redirects` | `{redirects: [{page, to}]}`, at most 500: publishes them into the branch's `dev` |
| `PUT /api/v1/portal/sites/{site}/branch/left-gone` | `{page, left_gone}`: marks a missing page as meant to go, or takes that back |
| `POST /api/v1/portal/sites/{site}/branch/release` | `{release?, note?}`: releases the branch into its original's `dev` |
| `POST /api/v1/portal/sites/{site}/branch/close` | Ends the branch without releasing it |
| `GET /api/v1/portal/sites/list`, `.../sites/{site}/{releases,branches,history,domains,access}/list` | The lists as the portal shows them, a page at a time: `q`, `f.<name>`, `sort`, `page`, `per_page`. `sites/list` with `q` and no `sort` has the best match by name first, and compares a site's own domains and not the one all sites share (#3734) |
| `POST /api/v1/portal/sites/{site}/access/share` | Access for up to 50 people and personas, or the team of one project, with `notify` and a message |
| `POST /api/v1/portal/sites/{site}/files/move`, `.../files/remove`, `.../files/preview` | Renames or moves a file or folder of `dev` with the links to it, deletes one, or makes a page with a change that is not saved. The page has its styles, pictures and fonts in it, each of up to 1 MB and 8 MB together; `left_out` is how many are not |
| `POST /api/v1/portal/sites/{site}/uploads/compare`, `PUT .../uploads/{sha256}`, `POST .../uploads/publish` | Says what a release of the chosen files would change, receives them one at a time, and publishes them. The publish is a job: a replica reads the files of one publish at a time, and the others wait with the phase `Waiting for another publish`, at most 20 with it |
| `POST /api/v1/portal/sites/{site}/folders/add`, `.../change`, `.../remove` | One folder of Resources the site shows |
| `POST /api/v1/portal/sites/{site}/domains/add`, `.../domains/{hostname}/change`, `.../move`, `.../remove` | One domain, with the DNS records it needs |
| `GET /api/v1/portal/sites/{site}/typechecks` | `{releases}`: the newest [type check](#type-checks) of each release by number, each `{status, errors}`; a release never checked is absent |
| `GET /api/v1/portal/sites/{site}/releases/{number}/typecheck` | `{release, check}`: the release's newest check in full, `check` null when none has run. The type check routes answer the site's owner, the people they add and an administrator: a check's errors quote the release's source, which only they read |
| `POST /api/v1/portal/sites/{site}/releases/{number}/typecheck` | `{environment?}`: queues the check again for someone who may publish to the site; `202` with `{release, check}`. Refused when the release's `_build.json` asks for none or the deployment runs no checks |

A site's JSON carries `main_environment`, `address` (the production address: where
the environment holding the main address is reached, its public domain first, then
any other domain mapped to it, then its pages address, `""` when the main address
is given to none, #2658), `more_domains` (how many other domains that environment
answers at), `addresses` (where people reach each environment: a public domain
first, then another domain, otherwise its pages address), `pages_addresses` (each environment's
address on the pages domain: the main address for the one holding it, otherwise
`<site>--<env>`, which answers only where the deployment's ingress routes it),
`address_note` when a two-character name leaves its environments without a pages
address, `domains` with each one's `public`, and per environment, in the site's
order, `public_domains` and `internal_view`. `addresses` and `pages_addresses` are
the ones `manage_site get` answers (#2607).

## Tiles

Every environment serving a release has a tile (#2658): the tile worker draws
the release's root page in the headless renderer and keeps it in the portal
bucket under the release it is of (`site_tiles`, migration 000253). A promote,
rollback or publish changes the release and the tile is drawn again; a tile of
another release is never served. The page is answered in process by the rules
the environment's own address serves the release with (#2681): its files,
redirects and rewrites, media folders and 404 page, with the same site's other
hostnames answered as the release, another site or an application's page
origin not found, and a public file (a CDN's script, a web font) fetched through
the renderer's egress guard. No address of the environment is opened, so
drawing a private one opens nothing. An environment with no release, offline,
redirecting, or with no pages address shows a placeholder saying so. A tile is
answered only to someone who may open its environment, by the rule its
addresses apply.

A tile is drawn as the site's owner (#2747). Every pages address asks for a
sign-in, so a page as a signed-out visitor sees it is a page nobody sees, and a
site that loads its first screen from its application's endpoints drew the
endpoint's 401. The owner is resolved from the user directory and the persona
registry each time a tile is drawn, never from a stored copy: `/_viewer`
answers them, and in an environment that is a part of an application the
page's GET and HEAD requests to `/endpoints/` run as them, in the application
environment of the environment's name. The run's caller has `auth_type`
`site_tile` and its audit row the parameter `tile_draw: true`, so a draw is told
apart from the owner's own visit. Any other method answers 405 without running
a script: a page being drawn reads and changes nothing, which the renderer
holds to for every request to the page's own origin. The page's application
cookies are withheld from the handler and any cookie it sets is dropped. A draw
is not counted as the site's traffic. An owner the directory no longer holds,
or whose roles resolve to no persona, draws the page for nobody: `/_viewer` and
the endpoints answer 401. People who may open the environment see the owner's
view of it in the tile, including what the owner's endpoints return to the
owner. Raising the renderer generation to 4 drew every stored tile again under
this rule, the ones recorded as failures included.

A tile waits for the fonts and for the images in the 1280x960 frame it is drawn
from, and for nothing else (#2677): an image below the fold, a
`loading="lazy"` one included, a slide parked off the canvas or a
`content-visibility: auto` section cannot change a pixel of the tile and is not
waited on.

A tile is the picture `capture` takes of the environment's `/` (#3706). A
redirect inside the site is followed, to another address of the same site too; a
page that goes to any other website is not followed there, and that is recorded.
A call that fails does not stop the picture, and a page still busy after 45
seconds is drawn as it stands. The page's own application is reached as in a
capture, with every write refused. The page has the `Content-Security-Policy` its
release declares, and a map on it is waited for (#3729); a picture whose map was not
finished is drawn again on the schedule below.

What could not be drawn is recorded as the environment's `tile_failure`, on the
first attempt when the page is the reason and after five when the renderer did
not answer (#2664). It is drawn again with no new release: after 15 minutes, 1
hour, 4 hours, 16 hours, and then once a day. A picture that lacks something that
may arrive later, because a call answered 5xx or 429 or a host did not answer, is
stored and drawn again on the same schedule, five times at most. A picture of the
release stays while it is drawn again. Tiles recorded by v1.200.2, failures
included, are drawn again after the upgrade (renderer generation 5), and those of
v1.201.0 likewise (renderer generation 6).

While an environment has no picture of the release it serves, it shows the one
another environment has of the same release, if the reader may open that
environment too. Whoever manages the site can have it drawn again: **Create
preview** on a card that has none, **Create preview again** in the card's menu, or
`POST /api/v1/portal/sites/{site}/environments/{name}/tile`, which answers 204,
and 422 where nothing draws or the environment shows no release. The card shows
the new picture when it is there (`tile_asked`, `tile_drawn_at`).

A file the page loads is answered up to 16 MiB, a range from its start for a
video, and a release's `index.html` larger than that is recorded as a tile that
cannot be drawn; the files every tile being drawn in a replica loads are held to
64 MiB together (#2721), so redrawing every site's tile after an upgrade costs
what drawing one does. See [Thumbnails](configuration.md#thumbnails).

## In the portal

The **Sites** section lists the sites a person can open, each with a picture, what is
online, its address and what needs attention, and groups them by project on request.
**New site** shows the address before the site is created and refuses a two-character
name, saying why. A site's page names what is online, where, and its owner, with
**Open website** and a menu for a new branch, a copied website, a
[new site from this one](#new-site-from-a-site), the description and owner, projects
and deleting. Its parts are Environments, Files, Content, Releases, Branches, Access,
Domains, Traffic and History; a branch has **Release this branch** in place of Branches.
Someone the site is shared with sees only the environments open to them.

**Environments** stand in the site's stored order, `dev` first and `prod` last. Each
says its release and since when, how far it is behind the one before it, its address,
who can open it and who can release to it. `dev` offers **Publish files…**, the others
**Promote release N to `<environment>`…** for what the one before them serves. The menu of each holds
sharing, settings, going back, a picture of a page, a check of a list of addresses,
taking it offline, redirecting it, and moving or renaming the ones between. An
environment with no domain has its pages address, which always asks for a sign-in. A
site with an `address_note` (#2611) shows it.

Promoting and going back show the start page now and afterwards and list the pages that
change, before anything happens; what follows offers the way back. Requests that wait
for approval stand above the environments, and a declined one with its reason until it
is hidden.

A site that an application holds as one of its parts names it (#2735), with the
environments it uses. The names are shown only to a reader whose persona reaches the
Applications pages; to anyone else the site reads as if no application used it. The
site read (`GET /api/v1/portal/sites/{site}`) answers them as `applications`, each with
its `id`, `name` and `environments` (`[]` when none), and each environment's
`application` (`id`, `name`), under the same rule; the Sites list carries each
environment's `application` too.

### Domains of a site

**Add domain…** takes the domain, also pasted as a whole web address, says at once
whether it can be used, and which environment it opens. People must sign in there
unless the owner or an administrator chooses that anyone can open it, now or later with
**Make public…**, which asks for the domain's name to be typed. Where the environment
requires it, that waits in Approvals. The pages addresses keep asking for a sign-in.

A new domain shows its steps: the DNS record with its type, name and value to copy and
what providers call them, then the certificate, then the website. **Check again** says
what was found and how long to wait. **Admin > Domains** lists the domains of every site
and application with what does not work first, and each site address the system
administrator's ingress needs.

### Branches of a site

Someone who manages a site starts a [branch](#branches) with **New branch…** in the
site's menu and finds its branches in the **Branches** tab. A branch's page opens with what
it is a branch of, **Close branch…** and **Open `<original>`**. **Release this
branch** has three steps: the files changed in the original since the branch started,
the pages missing in the branch, and the release, which says what is still open and can
go ahead without it. Someone who manages only the branch sees whom to ask in place of the
release button. A released or closed branch offers no publish, promote or edit.

### Releases

The Releases tab lists what is **Online now** and then all releases: the number and the
environments serving it, the note, the number of files changed, what is wrong with it,
when and by whom it was published. They are searched by note, file and person and
filtered by environment, person and whether their files are kept, 20 at a time (#3091).

Someone who can edit the site gets **Download…** in the menu of each release whose files
are kept (#3093): **Published website** or **Source files**. The
zip is saved in their Resources and downloaded.

A release's page has its note, its problems, what changed from the release before it or
from another one ([Comparing what two releases serve](#comparing-what-two-releases-serve)),
its files, redirects and headers, what it was made from, why it is kept, and its history:
every move that put it into an environment or took it out, with who and when. It opens
where it serves, and is promoted from there one step on. A release whose files were
deleted keeps its note and history and offers nothing else.

## Worked examples

**An intranet** for people who already have platform accounts. `dev` is for the
people who develop it; `prod`, on the main address, is for a persona. No domain is
needed: everyone signs in.

```
manage_site command=create name=intranet                       # dev and prod; prod holds the main address
manage_site command=set_environment site=intranet environment=prod who_may_release=people
manage_site command=grant site=intranet persona=management-team environments=["prod"]
manage_site command=publish site=intranet files=[...]          # lands in dev
manage_site command=promote site=intranet to=prod              # from dev, through Approvals
```

`intranet--dev.<pages_domain>` opens for the owner, the people who manage the site
and administrators; `intranet.<pages_domain>` serves `prod` to `management-team`.

**A client site** with a client review stage. `stage` is the client's, and `prod`
answers anyone at the client's domain.

```
manage_site command=create name=cool-site
manage_site command=grant site=cool-site persona=web-team environments=["dev"]
manage_site command=set_environment site=cool-site environment=stage           # between dev and prod
manage_site command=set_environment site=cool-site environment=prod who_may_release=people
manage_site command=grant site=cool-site email=client@example.com level=view environments=["stage"]
manage_site command=add_domain site=cool-site hostname=cool-site.example.com environment=prod public=true
                                                                                 # owner: through Approvals
manage_site command=promote site=cool-site to=stage                            # from dev
manage_site command=promote site=cool-site to=prod                             # from stage, through Approvals
```

`cool-site.<pages_domain>` and `cool-site--prod.<pages_domain>` still ask for a
sign-in; only `cool-site.example.com` answers anyone.

## Upgrading to v1.196.0 (migration 000338)

Nothing to do. Migration 000338 adds `visible_from` and `visible_until` to a file,
both empty, so every file shows as it did.

## Upgrading to v1.190.0 (migration 000320)

A folder an environment serves in place of the site's keeps its own `content` (#3162).
Every one that exists takes the site's setting for its prefix, so nothing served
changes. From then on, changing the site's `content` at a prefix does not change an
environment with a folder of its own there.

`manage_site publish` no longer lists every redirect and header rule of the release
unless `verbose` is true (#3172). The portal's publish routes answer as before.

## Upgrading to v1.188.0 (migration 000315)

Nothing to do. Migration 000315 adds `site_domain_certificates`, empty; the
domains are checked from start-up, 100 a pass every ten minutes, and each every 12
hours after. The platform makes outbound TLS handshakes on port 443 to each
domain's public addresses: a network policy that limits the platform's egress
needs to allow them for the column to show more than Not yet served.

## Upgrading to v1.185.0 (migration 000311)

Nothing to do. Migration 000311 adds the [branches](#branches) of a site and the pages
each branch leaves without a redirect, both empty.

## Upgrading to #2895 (migration 000285)

Migration 000285 adds each release's change from the release numbered before
it to `site_releases` and fills it for every release already written, by
comparing the two stored manifests in SQL. A release whose previous release was
already removed keeps no counts, and its row in the Releases tab reads `—`. The
fill reads every kept release's manifest once; a deployment with many large
sites spends that time on the first start of this release.

## Upgrading to #2833

A type check reports `compile_ms` beside `duration_ms` and logs both when it
finishes. `sites.typecheck.compile_cache: true` keeps the compiled compiler in
`sites.typecheck.dir` between checks, about 177 MiB; a deployment with a
fractional CPU limit that sets `typecheck` on a site gains the most from it.
Nothing changes until it is set. A diagnostic with no file location (TS18003
and other configuration errors) is reported as a diagnostic, and a check whose
compiler exited without one quotes what it wrote (#2834).

## Upgrading to v1.169.1 (migration 000269)

Migration 000269 gives `site_typechecks` and `site_typecheck_state` a foreign
key to `sites` that cascades, so deleting a site deletes its type checks and
incremental state, and removes the rows of sites deleted before it. Type checks
no longer keep wazero's compilation cache on disk: the `wasm-cache` folder
v1.169.0 left under `sites.typecheck.dir` (about 177 MiB) is removed when the
platform starts. An unset `sites.typecheck.memory_limit` is now a quarter of
the container's memory limit rather than 3 GiB (#2828). The project is mounted
at `/project` in the compiler's file system, which lets a tsconfig `include`
name a file (#2830); each environment's incremental state is rebuilt on its
next check.

## Upgrading to #2793 (migration 000268)

Migration 000268 adds `site_typechecks`, one row per type check of a release, and
`site_typecheck_state`, each environment's incremental state. Nothing is checked
until a release's `_build.json` sets `typecheck`.

## Upgrading to v1.164.0 (migration 000258)

Migration 000258 adds a primary mark and a mode to every domain: every existing
domain serves and none is primary, so nothing answers differently until someone
marks a primary. The Site routing integration's item for a site's domain gains
`primary`, `mode` and, for a redirect domain, `redirects_to`; a routing script
needs no change, since a redirect domain is routed to the platform like any other
hostname and the gateway answers the redirect.

## Upgrading to v1.178.0 (migrations 000295 and 000296)

Nothing to do. Migration 000295 adds the triggers that tell replicas what changed, and
each replica holds one more database connection to hear them. 000296 adds content
folders, each environment's folders and shared caching, all off until set.

## Upgrading to v1.177.0 (migration 000290)

Each environment gets `who_may_release` (#2938): `anyone` where
`agents_may_promote` was on, and on dev; `people` everywhere else. Nobody gains
access, and an environment that required approval keeps sending its promotions
to Approvals. `manage_site` no longer takes `requires_approval` or
`agents_may_promote`.

## Upgrading to v1.162.0 (migrations 000249 and 000250)

Migration 000249 gives every environment a status, Online for every existing
one, and `agents_may_promote`, off; adds `detail`, `decided_by` and `removed_at`
to the history and the `offline`, `online`, `redirect` and `rename` actions; and
the Approvals purpose `site_redirect`. Migration 000250 adds the traffic rows.
After the upgrade an agent's promote, rollback or public domain on an environment
other than dev waits on a person (#2643): an administrator who wants a preview
environment to keep taking agents' promotions marks it **Agents may promote
here**. `create` now turns a typed name into an address (`My Site` becomes
`my-site`) rather than refusing it, and a site name longer than 57 characters is
refused at create time.

## Upgrading to v1.159.0 (migrations 000244 and 000245)

- **Order (000244).** Every site's environments are stored in the order the portal
  drew them by until now: `dev` first, `prod`, `production` and `live` last, the rest
  by name between. Every site with no `prod` gets an empty one, last, with no
  release; its main address stays where it was. Promotion goes one step from here
  on, so a site that promoted `dev` straight to an environment past `stage` now
  promotes through `stage`.
- **Access (000245).** An environment that was public keeps answering anyone at
  each of its domains, which become public. Its pages addresses (the main address
  and `<site>--<env>`) answer only to someone signed in from here on.
- **A public environment with no domain stops answering anonymously.** Before
  000245 runs, the platform logs the `site_public_without_domain` configuration
  warning for each one, naming the site and environment. Add a domain to it and
  set the domain public to open it to anyone again. A deployment already past
  000245 is not warned: nothing recorded what was public.
- A request still waiting in Approvals to make an environment public is withdrawn,
  with a note saying public is now a setting of each domain; ask again for a
  domain.
- Existing grants open every environment they opened before, now at every private
  address of it.

## Upgrading to #2604 (migration 000239)

- Every environment named `default` becomes `dev`, with its release, deployment
  history, domains, jobs and approval requests. A site that already held an
  environment named `dev` beside `default` has that one renamed first, to
  `development`, or `dev-previous` when that is taken too.
- Every site keeps its main address on `dev`, so `<site>.<pages_domain>` serves what
  it served.
- Every environment that already had a domain becomes public, so nothing that
  answered stops answering. Every other environment is private.
- A site's "Everyone internal can view" moves onto `dev`, which is what it opened.
- Existing grants name no environment, so they open every private environment.
- An application part `<site>/default` becomes `<site>/dev`, in the parts and in
  every release's pins, so releasing and rolling back the application still move it.
- An environment cannot be renamed, so a site whose `dev` was the team's real
  development environment keeps it as `development` (or `dev-previous`). Before
  000239 runs, the platform logs the `site_environment_renamed` configuration
  warning for each site whose `dev` environment has a domain, naming the site, its
  domains and the name the environment is given (#2608). A deployment already past
  000239 is not warned: nothing recorded what it renamed.
