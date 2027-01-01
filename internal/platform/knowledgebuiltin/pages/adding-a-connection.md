# Adding a connection: the keys each kind takes, its secrets, sign-in, test and who reaches it

A connection is one system the platform reaches for its people: a Trino
cluster, an S3 bucket, an MCP server, an HTTP API, a GraphQL API or a
PostgreSQL database. An administrator adds one in the portal under
**Admin > Connections > Add a connection**, or through the admin API. Its name
has 1 to 64 small letters, numbers, dashes and underscores and begins with a
letter. These are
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

The same request changes a connection that exists. Send `If-None-Match: *` when
you mean a new one, and `If-Match` with the `version` you read when you change
one: a save over someone else's is then refused.

A key the kind does not read is saved and ignored, and the answer's
`warnings` names it, with the key it was likely meant as:
`"end_point" is not a key the mcp kind reads: it is stored and ignored. Did
you mean "endpoint"?` Save again without it. In the portal, **Settings that do
nothing** lists each one, with Remove beside it.

An `api` connection is set up in two steps: a catalog from the vendor's
OpenAPI spec (**Admin > API catalogs > Add an API**, or
`POST /api/v1/admin/api-catalogs`), then the connection with
`config.catalog_id` naming it.

## 3. Keep credentials in stored secrets

A token, key or password is better stored once as a secret than written into the
connection. An administrator stores it under **Admin > Secrets** (`PUT
/api/v1/admin/secrets/{name}`), and the connection's credential field holds
`{{secret:<name>}}`, filled at each request. A credential field written directly
is encrypted at rest and read back as `[REDACTED]`; sending `[REDACTED]` again
keeps the stored value, as long as the connection goes to the same host and port
and is protected on the way as before. Otherwise the save is refused and the
answer's `fields` names the settings to send again. `allow_secrets` in the save
allows the connection to use the secrets it names. A secret named before it has
a value (created as waiting) lets the connection save: the answer's
`waiting_for` names it, and its calls are refused until the value is entered.

## 4. Sign in, for an OAuth connection

With `auth_mode: oauth` and `oauth_grant: client_credentials`, the platform
fetches its own token at `oauth_token_url`; there is nothing to sign in to.
With `oauth_grant: authorization_code`, a person signs in once: open the
connection in the portal and choose **Sign in**, or call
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

Then a person signs in as above. In the portal this is **The portal registers
itself**, the choice a new connection starts with. A server that registers
nobody is refused when you save: register the platform there yourself, and enter
the client id and secret. If the server stops accepting the client, choose
**Register again** on the connection's Sign-in tab, or call `POST
/api/v1/admin/connections/mcp/{name}/register-oauth`, then sign in once more.
Saving a changed address registers with the new server by itself, and needs a
new sign-in too: a sign-in belongs to the address it was made for.

## Sign in with a username and password

Some systems take a username and password at a login address and answer with a
session token. `auth_mode: session_login` does that sign-in for you. Store the
password under **Admin > Secrets**, allowed on this connection, and name it in
the body where the password goes.

A login form, the kind a browser posts:

```json
{"description": "Orders portal, signed in as the platform's own user",
 "config": {
   "base_url": "https://orders.example.com",
   "auth_mode": "session_login",
   "session_login_url": "/login",
   "session_login_content_type": "application/x-www-form-urlencoded",
   "session_login_body": "username=platform&password={{secret:orders-portal-password}}",
   "session_token_source": "body:token",
   "session_token_header": "X-Session"}}
```

A login that takes JSON:

```json
{"description": "Warehouse API, signed in as the platform's own user",
 "config": {
   "base_url": "https://warehouse.example.com",
   "auth_mode": "session_login",
   "session_login_url": "/api/auth/signin",
   "session_login_body": "{\"user\": \"platform\", \"password\": \"{{secret:warehouse-password}}\"}",
   "session_token_source": "body:auth.token"}}
```

**The platform encodes the password for you.** Store it exactly as it is, with
every `&`, `+`, `%`, `=`, quote and space in it. As the sign-in is sent, the
platform escapes the value for `session_login_content_type`: form encoding for a
form, JSON escapes for JSON, XML entities for XML. A password you encode yourself
is encoded twice and refused. Only the secret is escaped; the rest of the body is
sent as you wrote it, so encode a username that needs it.

`session_token_source` is where the answer holds the token: `body:<path>` or
`header:<name>`. `session_token_header` is the header every later call sends it
in; without it, calls send `Authorization: Bearer <token>`. A password typed
straight into the connection goes in `session_login_secret`, with `{{secret}}` in
the body where it is written. It is escaped in the same way, encrypted at rest
and read back as `[REDACTED]`.

Test it once, as in the next section: the test signs in for real. Each server
the platform runs on tries a refused sign-in once, then waits 30 seconds, so a
wrong password does not lock the account; calls in that time get the same
failure. After correcting the secret, wait 30 seconds before testing again.

## Sign requests for AWS

An AWS service, an API behind API Gateway with IAM authorization, and a file
store that checks the same signature take `auth_mode: aws_sigv4`. Store the
secret access key under **Admin > Secrets**, allowed on this connection:

```json
{"description": "Order queues in SQS",
 "config": {
   "base_url": "https://sqs.eu-central-1.amazonaws.com",
   "auth_mode": "aws_sigv4",
   "aws_region": "eu-central-1",
   "aws_service": "sqs",
   "aws_access_key_id": "AKIAIOSFODNN7EXAMPLE",
   "aws_secret_access_key": "{{secret:order-queues-key}}",
   "probe_path": "/?Action=ListQueues&Version=2012-11-05"}}
```

`aws_service` is the short name in the signature, usually the first part of the
address: `execute-api` for API Gateway, `sqs`, `sns`, `lambda`, `s3`. Set
`probe_path` to something that only reads: many services answer `/` without
looking at the key, so the test would not prove it. A call sets no
`Authorization` and no `X-Amz-*` header but two: `X-Amz-Target`, in which
DynamoDB and Secrets Manager take the name of the operation, and
`X-Amz-Invocation-Type` for Lambda. Every operation of such a service has the
same path, so only the permissions of the key in IAM limit which ones a call may
use. Temporary keys and roles are not supported.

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
deny it in, every other persona. **Tools and connections** on the persona's
page shows what the persona reaches as you edit it.

## An email service for an application

An application or a site mails its own customers through an email service it has
an account with, added as an `api` connection. `notify` does not send that mail
(mcp:knowledge_page:platform-application-email says which one sends what).

1. At the provider, add the domain the mail is sent from and publish the SPF and
   DKIM records it gives you in that domain's DNS. Without them the mail goes to
   spam or is refused. Create a key that can only send.
2. Store the key under **Admin > Secrets** as `mail-provider-key`, allowed on the
   connection `mail-provider`.
3. Save the connection with the provider's base URL:

   ```
   PUT /api/v1/admin/connection-instances/api/mail-provider
   {"description": "Email service of the shop: mail to its customers",
    "config": {"base_url": "https://api.mail.example.com", "auth_mode": "bearer",
               "credential": "{{secret:mail-provider-key}}"}}
   ```

   A provider that takes the key in a header of its own uses `auth_mode: api_key`
   and `api_key_header`.
4. Send one mail to your own address, with the path and fields the provider
   documents: `api_invoke_endpoint` with `connection: "mail-provider"`,
   `method: "POST"`, `path: "/v1/send"` and `body: {"to": "you@example.com",
   "subject": "Test", "text": "Test"}`. Check that it arrives and that its SPF and
   DKIM results are pass.
5. Allow the connection in the persona whose scripts send the mail, and in no
   other. Whoever reaches it can mail anyone under that domain.

## Every refusal and its fix

| Answer | Fix |
|---|---|
| `400` naming keys "is required" | Add each key named; the `connection-kinds` route says what each takes. |
| `400` "invalid <key>" | The value is not one the key takes; the schema lists the allowed values. |
| `200` with a warning naming a key | The key is not read: remove it, or move its value to the key named. |
| `400` with `fields`, and a `type` ending in `enter-secret-again` | The address changed: send the credential itself in each field named, not `[REDACTED]`. |
| `409` "declared in the platform configuration file" | The configuration file owns that connection; edit it there. |
| `oauth_registration: automatic` is refused | The answer says why: the server does not support registration, or its sign-in details cannot be trusted. Leave the key out and enter a client id and secret. |
| Test fails after a save | Read the upstream's answer in the test result; fix the host, credential or sign-in. |
