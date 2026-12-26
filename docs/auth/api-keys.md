# API Key Authentication

API keys authenticate clients that cannot sign in through an identity provider.
A key is one of two things:

- **A service key**, with a name and a set of roles of its own. It acts as
  itself: its address is `<name>@apikey.local` and its user id `apikey:<name>`.
  This is the standalone identity a key has always been, and it is right for automation:
  an ingestion job or a scheduler is not a person and should not act as one.
- **A key issued against a person's account** (#1759). It authenticates as that
  person — their user id, their address, their roles — so a client that can only
  send a bearer token reaches the platform as the same identity their signed-in
  session does. Their work through that client is theirs, and it is there when
  they open the portal.

Some MCP clients do not support OAuth. Without the second kind, a person
connecting through one of those is a different user from themselves, their
activity is attributed to a key, and their access follows the key rather than
their account.

## Configuration

```yaml
auth:
  api_keys:
    enabled: true
    keys:
      - key: ${API_KEY_ADMIN}
        name: "admin-service"
        roles: ["admin"]

      - key: ${API_KEY_ANALYST}
        name: "analyst-service"
        roles: ["analyst"]

      - key: ${API_KEY_READONLY}
        name: "readonly"
        roles: ["viewer"]
```

| Field | Required | Description |
|-------|----------|-------------|
| `enabled` | Yes | Enable API key authentication |
| `keys` | Yes | List of API key definitions |
| `keys[].key` | Yes | The API key value (use env vars) |
| `keys[].name` | Yes | Identifier for this key |
| `keys[].roles` | Yes | Roles assigned to this key |
| `keys[].email` | No | The contact: whom to ask about this key |

### The contact of a key

A service key can name a contact, `email` in the configuration file and **Ask**
on Admin > Keys. It says whom to ask about the key. The
key does not act for that person: it sees, lists and deletes none of their
prompts, files, assets, shares, sessions or memories, and mail about what the key made
does not go to them. To have a client act as a person, make the key for that
person instead (below).

An endpoint is told the contact as `caller.email`, so an application that keeps
its customers by the address their key was made with finds them. When the
address is a person's (in **Admin > People**, or one of their other addresses),
the endpoint is told the key's own address instead: a program is never taken
for a person. `caller.user_id` is `apikey:<name>` either way.

Since v1.200.0 every service key has an identity of its own, those of the
configuration file too. The upgrade does this:

- The address becomes the contact, and the key acts as `<name>@apikey.local`.
- Everything that records the key's user id is the key's as before: its assets,
  collections, files, sessions and audit events.
- What records only an address is moved by the upgrade. If no person ever had
  the address and one key used it, what it owns goes to the key: automations,
  prompts, sites, applications and memories. What was shared with the address,
  and its places in projects and sites, stay with it, and the key gets the same.
- If the address is a person's, or several keys used it, the key gets the
  automations, prompts and applications it made itself, and may manage the
  sites and work in the projects it made. The rest stays with the address: an
  administrator can change an owner, or share a thing with the key's address.
  Which prompts, applications, sites and projects a key made is read from the
  audit log, so it is known only as far back as `audit.retention_days`.
- A schedule keeps running. A run acts for whoever saved its version of the
  automation, so a version that a key saved now runs as the key and reaches what
  the key reaches. Look at what such an automation needs.
- A key acts as a person only when it belongs to that person. For a client that
  has to, make one under **Settings > API keys**, or on Admin > Keys with the
  person as its owner, and replace the value in the client. **Admin > Keys**
  points out every key to look at until you confirm that it is right as it is.
- A key of the configuration file never belongs to a person. One that has to act
  as a person is made in the portal.

### Before you upgrade to v1.200.0

Open **Admin > Keys** and look at every key that has a person's address and does
not belong to a person, and at each `email` under `auth.api_keys.keys` in the
configuration file. Decide for each whether the program should act as itself or
whether it needs a key of that person. These queries read the same from the
database and change nothing:

```sql
-- Keys with a contact, and whether a person has the address
SELECT k.name, k.email, k.roles, (u.email IS NOT NULL) AS person
  FROM api_keys k LEFT JOIN users u ON lower(u.email) = lower(k.email)
 WHERE k.user_email = '' AND k.email <> '' AND k.email NOT LIKE '%@apikey.local';

-- Keys of people that have to be confirmed after the upgrade
SELECT name, user_email, created_at FROM api_keys WHERE user_email <> '' AND NOT address_verified;

-- Contacts that are not a person here and that something is shared with
SELECT DISTINCT s.shared_with_email FROM portal_shares s JOIN api_keys k ON lower(k.email) = lower(s.shared_with_email)
 WHERE k.user_email = '' AND NOT EXISTS (SELECT 1 FROM users u WHERE lower(u.email) = lower(k.email));

-- Names that differ in letter case only: make one of the keys again
SELECT lower(name), count(*) FROM api_keys GROUP BY 1 HAVING count(*) > 1;
```

### The name of a key

A new key's name has the letters a to z and A to Z, numbers, and `.`, `_` and
`-`. Names that differ in letter case only are the same name. Older names go on
working; the log names those that are the same but for letter case when the
server starts.

What a key was given ends when the key is deleted: shares, places in projects
and sites, and the automations it may run. What it made stays under its
address, and an administrator can change the owner. A key made later under the
same name is another key: it acts as `<name>~<8 characters>@apikey.local` and
has nothing of the first. A key of the configuration file has no id of its own
and always acts under its name.

**When the database does not answer.** A key of the configuration file needs no
database. A key made in the portal, and any key that belongs to a person, cannot
be checked without it and is refused until it answers: `503` from the REST API
and from endpoints, and "temporarily unavailable" from a tool call, not `401`,
which would tell a client to drop a key that is still good.

## Keys issued against a user account

A person issues a key for themselves on **Settings > API keys** in the portal,
or an administrator issues one for them on **Admin > Keys** by choosing the
person it belongs to.

**What the key carries.** A bound key presents the subject that person's own
sessions present, so audit rows, portal assets, saved work and the search-first
gate all see one identity across both credentials. Its roles are the ones the
platform last recorded for them, read on every request: a role their identity
provider stops granting stops reaching the key at their next sign-in.

**A role set of its own.** An administrator may give a bound key roles of its
own, pre-filled on the form with the roles that person holds. Edited, the set is
stored on the key and used verbatim: it replaces the person's roles on that key
rather than narrowing them, so an administrator can issue a key that acts as
somebody with access they do not themselves have. That follows from an
administrator deciding what every key may reach, and it is worth stating plainly
rather than reading the field as a restriction.

A key a person issues for themselves never has one. They cannot widen their own
key, and there is nothing to narrow it to that they could not already reach.

**A key made while the address was not verified.** When somebody makes a key for
themselves and their identity provider has not said that their address is
verified, the key is for the account they signed in with, and for no other
account that has the address later. For such a key from before v1.200.0 the
account is not recorded, so it is refused until it is confirmed. The person
does that on **Settings > API keys**
(`POST /api/v1/portal/api-keys/{name}/confirm`), or an administrator on
**Admin > Keys** (`POST /api/v1/admin/api-keys/{name}/confirm`) after asking
them. A key that nobody says is theirs is deleted. A tool call cannot confirm a
key.

Whether the address was verified is recorded since v1.196.0. Keys made before
that are not pointed out, so look through them once
(`SELECT name, user_email, created_at FROM api_keys WHERE user_email <> '' ORDER BY created_at`)
and delete those their person does not know.

A key a person made before v1.200.0 is refused with 401 when their provider
later says that the address is not verified: have the address confirmed at the
provider, or make a new key.

**Who may manage keys.** The self-service routes behind Settings > API keys are
a signed-in action: a request that authenticated with an API key cannot issue,
list or revoke keys for its own account, and is answered 403. Issuing one also
needs the portal's signed-in browser session: a request authenticated by an
OAuth or OIDC bearer token is answered 403 on `POST`, since a key would outlive
the short-lived token an application holds. It can still list and revoke.

The admin routes are not. `GET/POST /api/v1/admin/auth/keys` and
`DELETE /api/v1/admin/auth/keys/{name}` require the admin persona and accept any
credential that carries it, an API key included. A service key whose roles reach
that persona manages keys exactly as an administrator signed in to the portal
does: it lists every key, issues one with any role set and any expiry, revokes
any of them, and issues a key bound to a person, which then authenticates as
that person, with their user id, their address and their roles.

An automation can make and delete keys with the admin routes, as an application
that gives its customers keys does. An assistant's tool call that makes one is
refused: a key is shown once, and the answer would stay in the conversation.

An admin role on a key is therefore the whole of key management, and a key that
holds one can issue a second key wider than itself. Give that role only to a key
meant to administer the deployment: an automation that reads data carries the
roles of its work, not an administrator's. Whichever route issues a key, the key
store records the address of the credential that issued it in `created_by` --
for a key-authenticated request, the issuing key's own address, which is
`<name>@apikey.local` for a service key.

**The account must have signed in.** A directory row an administrator pre-added
has no recorded subject and no recorded roles, so a key bound to it would
authenticate as nobody and list no tools. Creating one is refused, naming the
reason. The person signs in once and the key can be issued.

**Revocation.** A person revokes their own keys on their settings page.
An administrator sees every key on Admin > Keys, keys people issued for
themselves included (with the person under **Belongs to**), and can revoke any of them. Removing somebody from the users directory stops
their bound keys authenticating, since there is no longer an account to resolve.

**Requirements.** Binding needs a database: the users directory is where the
subject and roles are recorded. A deployment without one issues service keys
only, and the self-service routes are not registered.

Keys declared in the config file are always service keys. A file is not where a
person's credential belongs, and a binding declared there could name somebody
the platform has never seen.

## Using API Keys

Include the API key in the Authorization header:

```
Authorization: Bearer <api-key>
```

Or as a query parameter (for SSE connections that don't support headers):

```
GET /sse?api_key=<api-key>
```

## Key Generation

Generate secure API keys using standard tools:

```bash
# Using OpenSSL
openssl rand -base64 32

# Using Python
python3 -c "import secrets; print(secrets.token_urlsafe(32))"

# Using uuidgen
uuidgen | tr -d '-'
```

Store keys in environment variables, not in configuration files:

```bash
export API_KEY_ADMIN="your-secure-key-here"
export API_KEY_ANALYST="another-secure-key"
```

## Role Assignment

Each API key maps directly to roles:

```yaml
keys:
  - key: ${API_KEY_DATA_TEAM}
    name: "data-team"
    roles: ["analyst", "data_engineer"]
```

These roles are used for persona mapping. A key with roles `["analyst", "data_engineer"]` could map to either persona if both roles are configured.

A key's roles are matched against each persona's `roles` list, not against persona names. A key whose roles no persona carries still authenticates, and lists no tools. The admin API and the portal flag such a key: creating one answers with a warning naming the roles the personas do carry, and the key listing marks it `no_persona` (**Nothing**, with the reason, on Admin > Keys).

![Keys: every key and what it can act as](../images/screenshots/light/admin-admin-keys-light.webp#only-light)![Keys: every key and what it can act as](../images/screenshots/dark/admin-admin-keys-dark.webp#only-dark)

**Admin > Keys** lists every key, those this YAML declares included. The filter
**Set in** tells them apart. A key of the configuration file is changed and
deleted in the file, the others in the portal.

![Keys: the form for a new key](../images/screenshots/light/admin-admin-key-create-light.webp#only-light)![Keys: the form for a new key](../images/screenshots/dark/admin-admin-key-create-dark.webp#only-dark)

**New key** asks for a name, whom the key belongs to, what it can do and when it
ends. A key of a program needs a persona or roles. A key of a person has what
that person has, also when that changes, unless it gets roles of its own. The
key is shown once, to be copied, and never again.

## Attributes

A key can carry named values that reach every call it makes as claims:

```yaml
auth:
  api_keys:
    keys:
      - key: "${REPORTING_APP_KEY}"
        name: reporting-app
        roles: ["dp_service"]
        attributes:
          tenant: acme
```

A key created through `POST /api/v1/admin/auth/keys` takes the same
`attributes` object, and the key listing returns it. A managed-script
parameter declared `bind: "caller.tenant"` takes its value from here, so an
application's key names its tenant and no request can name another. See
[Running Managed Scripts](../scripts/running.md#parameters-the-caller-supplies).

## Multiple Keys

You can define multiple keys with different access levels:

```yaml
auth:
  api_keys:
    enabled: true
    keys:
      # Full administrative access
      - key: ${API_KEY_ADMIN}
        name: "admin"
        roles: ["admin"]

      # Read and write data access
      - key: ${API_KEY_DATA_TEAM}
        name: "data-team"
        roles: ["analyst"]

      # Read-only access
      - key: ${API_KEY_VIEWER}
        name: "dashboard"
        roles: ["viewer"]

      # Service account for ETL
      - key: ${API_KEY_ETL}
        name: "etl-service"
        roles: ["service", "write"]
```

## Combined with OIDC

API keys work alongside OIDC authentication:

```yaml
auth:
  oidc:
    enabled: true
    issuer: "https://auth.example.com"
    # ... OIDC config

  api_keys:
    enabled: true
    keys:
      - key: ${API_KEY_SERVICE}
        name: "background-service"
        roles: ["service"]
```

The platform checks authentication in order:
1. If a Bearer token looks like a JWT, validate via OIDC
2. Otherwise, check against API keys
3. If neither matches, reject the request

## Client Configuration

### Claude Code

```bash
# Set environment variable
export MCP_API_KEY="your-api-key"

# Add server with API key
claude mcp add mcp-data-platform -- \
  mcp-data-platform --config platform.yaml
```

The platform reads the API key from the request headers set by the MCP client.

### Claude Desktop

```json
{
  "mcpServers": {
    "mcp-data-platform": {
      "command": "mcp-data-platform",
      "args": ["--config", "platform.yaml"],
      "env": {
        "MCP_API_KEY": "your-api-key"
      }
    }
  }
}
```

### HTTP Clients

```bash
# HTTP transport with API key header (SSE endpoint)
curl -H "Authorization: Bearer your-api-key" \
  http://localhost:8080/sse

# Or as query parameter
curl "http://localhost:8080/sse?api_key=your-api-key"
```

## Security Best Practices

**Never commit API keys to version control:**
```yaml
# Bad - key in config file
keys:
  - key: "abc123-actual-key"
    name: "service"

# Good - key from environment
keys:
  - key: ${API_KEY_SERVICE}
    name: "service"
```

**Use different keys for different purposes:**
- Separate keys for production vs development
- Separate keys for different services
- Separate keys for different access levels

**Rotate keys periodically:** for a key made in the portal, **Replace** on **Admin > Keys** (or `POST /api/v1/admin/api-keys/{name}/replace`) gives the same key a new value. It keeps its access, and the old value stops at once, so have the clients ready for the new one. For a key in the configuration file:

1. Add a new key with the same roles
2. Update clients to use the new key
3. Remove the old key from configuration

**Monitor key usage:**
Enable audit logging to track API key usage:
```yaml
audit:
  enabled: true
  log_tool_calls: true
```

## Key Validation

The platform validates API keys by:
1. Checking the key exists in configuration
2. Matching exactly (case-sensitive)
3. Key must be non-empty

Invalid keys return 401 Unauthorized.

## Troubleshooting

**Key rejected:**
- Verify the key matches exactly (no extra whitespace)
- Check environment variable is set correctly
- Ensure `api_keys.enabled: true`

**Wrong roles applied:**
- Check the key definition in configuration
- Verify the correct key is being used
- Review persona mapping for those roles

**Key connects but lists no tools:**
- Its roles reach no persona. Admin > Keys says that the key can do **Nothing**, and `GET /api/v1/admin/auth/keys` reports `no_persona: true`
- Give the key a role a persona's `roles` list carries; a persona's name is not one of its roles

**Key works locally but not in production:**
- Environment variables may differ between environments
- Check configuration is using the right variable names

## Next Steps

- [OAuth 2.1 Server](oauth-server.md) - Dynamic client authentication
- [Personas](../personas/overview.md) - Role-based access control
