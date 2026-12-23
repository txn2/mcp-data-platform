# Adding a connection: the keys each kind takes, its secrets, sign-in, test and who reaches it

A connection is one system the platform reaches for its people: a Trino
cluster, an S3 bucket, an MCP server, an HTTP API, a GraphQL API or a
PostgreSQL database. An administrator adds one in the portal under
**Admin > Connections > New connection**, or through the admin API. These are
the steps for each kind, in the order they are taken.

```mermaid
flowchart LR
  K["GET connection-kinds/{kind}"] --> P["PUT connection-instances/{kind}/{name}"]
  P --> S["sign in (OAuth authorization_code only)"]
  S --> T["POST .../test"]
  P --> T
  T --> R["persona connection rules"]
```

## 1. Read what the kind takes

A connection's `config` is an object whose keys depend on its kind. Ask the
platform which keys a kind reads before writing one:

```
GET /api/v1/admin/connection-kinds/mcp
```

The answer is the JSON Schema of `config`: every key, its type and what it
does, with the keys a kind requires listed in `required`. The kinds are
`trino`, `s3`, `mcp`, `api`, `graphql` and `postgres`, and
`GET /api/v1/admin/connection-kinds` lists them all. A value is stored as
written: `${VAR}` is not expanded on a connection the portal or the API saves,
and is refused.

## 2. Save it

```
PUT /api/v1/admin/connection-instances/mcp/vendor-tools
{"description": "Vendor tools for the support team",
 "config": {"endpoint": "https://tools.example.com/mcp", "auth_mode": "bearer",
            "credential": "{{secret:vendor-tools-token}}"}}
```

A config the kind cannot use is refused with `400`, naming every missing or
invalid key at once and the `connection-kinds` route; nothing is saved. An
`mcp` connection with `auth_mode: oauth` and nothing else is refused naming
`endpoint`, `oauth_token_url`, `oauth_client_id` and `oauth_client_secret`.
A refusal names keys, never the values sent, so a secret sent under the wrong
key is not repeated.

A key the kind does not read is saved and ignored, and the answer's
`warnings` names it, with the key it was likely meant as:
`"end_point" is not a key the mcp kind reads: it is stored and ignored. Did
you mean "endpoint"?` Save again without it. In the portal the same warning is
shown above the form, and **Keys this kind does not read** lists each one.

An `api` connection is set up in two steps: a catalog from the vendor's
OpenAPI spec (`POST /api/v1/admin/api-catalogs`), then the connection with
`config.catalog_id` naming it.

## 3. Keep credentials in stored secrets

A token, key or password is better stored once as a secret than written into
the connection. An administrator stores it under **Admin > Secrets**
(`PUT /api/v1/admin/secrets/{name}`), and the connection's credential field
holds `{{secret:<name>}}`, filled at each request. A credential field written
directly is encrypted at rest and read back as `[REDACTED]`; sending
`[REDACTED]` again keeps the stored value. A secret named before it has a
value (created as waiting) lets the connection save: the answer's
`waiting_for` names it, and its calls are refused until the value is entered.

## 4. Sign in, for an OAuth connection

With `auth_mode: oauth` and `oauth_grant: client_credentials`, the platform
fetches its own token at `oauth_token_url`; there is nothing to sign in to.
With `oauth_grant: authorization_code`, a person signs in once: open the
connection in the portal and choose **Connect**, or call
`POST /api/v1/admin/connections/{kind}/{name}/oauth-start`, which answers the
provider's `authorization_url`. After the sign-in the provider returns to the
platform, which keeps the refresh token, encrypted, and refreshes it from then
on.

An `mcp` server usually needs no client id or secret. Save the connection with
`oauth_registration: automatic` and only the server's address; the platform
finds the sign-in service from it and registers itself there:

```
PUT /api/v1/admin/connection-instances/mcp/vendor-tools
{"description": "Vendor tools for the support team",
 "config": {"endpoint": "https://tools.example.com/mcp", "auth_mode": "oauth",
            "oauth_grant": "authorization_code", "oauth_registration": "automatic"}}
```

Then a person signs in as above. In the portal this is **Register
automatically**, the choice a new connection starts with. A server that
registers nobody is refused when you save: register the platform there
yourself, and enter the client id and secret. If the server stops accepting the
client, the connection says **Needs a new registration**: choose **Register
again**, or call `POST /api/v1/admin/connections/mcp/{name}/register-oauth`,
then sign in once more. Saving a changed address registers with the new server
by itself, and needs a new sign-in too.

## 5. Test it

```
POST /api/v1/admin/connection-instances/mcp/vendor-tools/test
```

The test opens the connection and reports what the upstream said. A config
the schema accepts can still fail here: a wrong host, a refused credential, an
expired sign-in. A saved connection is not working until its test passes.

## 6. Decide who reaches it

Connections are deny by default: a persona reaches a connection only when its
`connections.allow` patterns match the connection's name and no
`connections.deny` pattern does. To limit `vendor-tools` to the support
persona, allow it there (`allow: ["vendor-tools"]`) and leave it out of, or
deny it in, every other persona. The persona editor's **Access summary** shows
what a persona reaches as you edit it.

## Every refusal and its fix

| Answer | Fix |
|---|---|
| `400` naming keys "is required" | Add each key named; the `connection-kinds` route says what each takes. |
| `400` "invalid <key>" | The value is not one the key takes; the schema lists the allowed values. |
| `200` with a warning naming a key | The key is not read: remove it, or move its value to the key named. |
| `409` "declared in the platform configuration file" | The configuration file owns that connection; edit it there. |
| `oauth_registration: automatic` is refused | The answer says why: the server registers nobody, or its sign-in details cannot be trusted. Leave the key out and enter a client id and secret. |
| Test fails after a save | Read the upstream's answer in the test result; fix the host, credential or sign-in. |
