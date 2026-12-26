# Gateway Toolkit

The gateway toolkit lets the platform act as an MCP **client** against arbitrary upstream MCP servers and re-expose their tools through the platform's own MCP server. Every proxied tool inherits the platform's authentication, persona enforcement, and audit logging — operators get one security envelope across every MCP they integrate.

!!! info "When to use the gateway"
    Use the gateway when you want a third-party MCP (vendor APIs, internal services, partner integrations) to participate in the platform's security model without being a separately managed MCP endpoint. If you only need the platform's native data access (the catalog, Trino, S3) the gateway is not required.

## Architecture

```mermaid
graph LR
    Client[AI Client] -->|tools/list, tools/call| Platform[mcp-data-platform]
    Platform -->|auth + persona check| Forwarder[Gateway Forwarder]
    Forwarder -->|tools/call| Upstream1[Upstream MCP A]
    Forwarder -->|tools/call| Upstream2[Upstream MCP B]
    Upstream1 -->|response| Forwarder
    Upstream2 -->|response| Forwarder
    Forwarder -->|enriched response| Platform
    Platform -->|response + audit| Client

    EnrichmentEngine[Enrichment Engine] -.->|context| Forwarder
    EnrichmentEngine -.-> TrinoSrc[Trino Source]
    EnrichmentEngine -.-> CatalogSrc[Catalog Source]
```

The forwarder dials each configured upstream once at startup, discovers its tool catalog, and re-registers every tool under a connection-namespaced local name (`<connection>__<remote_tool>`). Persona rules and audit middleware see proxied tools the same way they see native tools, with no special handling required.

## Protocol revision boundary

The platform and each upstream negotiate their MCP protocol revisions separately. A client may be on `2026-07-28` while an upstream three releases behind settles on `2025-06-18`, and neither side sees the other's revision: a proxied call leaves the platform stamped with the revision the platform negotiated with THAT upstream, and the result the caller receives is typed for the revision the caller negotiated. An upstream that refuses revisions it does not know therefore stays reachable through the gateway however new the calling client is.

## Terminology

- The platform IS the gateway — it owns the proxying behavior, the admin endpoints under `/api/v1/admin/gateway/*`, the enrichment-rule storage, and the docs you are reading.
- A **connection** of kind `mcp` is a single remote MCP server the gateway proxies to. Operators see `mcp` as a connection kind in the admin UI, alongside `trino`, `s3`, `api` and `graphql`.

## Configuring connections

MCP connections live in the database, not in `platform.yaml`. Operators add and authenticate them through the admin portal (or directly via the admin REST API). Required for the kind to be active in YAML:

```yaml
toolkits:
  mcp:
    enabled: true
    # No instances here — connections are managed via the admin portal.
```

Once enabled, create a connection through the admin REST API:

```bash
curl -X PUT \
  -H "X-API-Key: $ADMIN_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "config": {
      "endpoint": "https://vendor.example.com/mcp",
      "auth_mode": "bearer",
      "credential": "your-vendor-token",
      "connection_name": "vendor"
    },
    "description": "Vendor analytics MCP"
  }' \
  https://platform.example.com/api/v1/admin/connection-instances/mcp/vendor
```

The credential field is encrypted at rest (AES-256-GCM) when `ENCRYPTION_KEY` is set. The connection name (`vendor` above) becomes the prefix for every proxied tool: a remote `get_contact` tool surfaces as `vendor__get_contact`.

### Authentication modes

| `auth_mode` | Header injected on outbound requests   |
|-------------|----------------------------------------|
| `none`      | none                                   |
| `bearer`    | `Authorization: Bearer <credential>`   |
| `api_key`   | `X-API-Key: <credential>`              |
| `oauth`     | `Authorization: Bearer <token>` (token acquired and refreshed automatically) |

Connections use a **shared service credential** per connection — one upstream identity for every platform user that hits the proxied tool. User-level attribution remains in the audit log; the upstream sees the connection's credential.

Every request to the upstream server carries the W3C `traceparent` and `tracestate` headers, so an upstream that records its own telemetry joins the trace of the tool call that reached it; `trace_propagation: false` on the connection leaves them off for an upstream that rejects unknown headers or must not see the deployment's trace ids (#1895). Each forwarded call is counted by `gateway_upstream_calls_total{connection, outcome}` and every re-dial after a dropped session by `gateway_session_redials_total`; see [Observability](observability.md#outbound-requests).

### OAuth 2.1

Two grants are supported:

| `oauth_grant`         | Use when                                                                  |
|-----------------------|----------------------------------------------------------------------------|
| `client_credentials`  | The upstream supports machine-to-machine credentials (no human in loop).   |
| `authorization_code`  | The upstream requires a browser sign-in (Salesforce Hosted MCP, etc.).     |

**`client_credentials`** — set `oauth_token_url`, `oauth_client_id`, `oauth_client_secret`, and `oauth_scope`. The platform fetches a token on first use and refreshes automatically as it expires. No human interaction required.

**`authorization_code`** — adds `oauth_authorization_url` and uses PKCE (RFC 7636), or takes every address and the client from the server with [automatic registration](#automatic-registration). After saving the connection, choose **Sign in** on its page in the admin portal. The browser is redirected to the upstream, you sign in, and the upstream redirects back to `/api/v1/admin/oauth/callback` with an authorization code. The platform exchanges the code for an access token + refresh token, encrypts both at rest, and persists them.

Once connected, the refresh token keeps the access token alive without further interaction — including for cron jobs and scheduled prompts running at 3 a.m. The platform reauthorizes silently every time the access token expires. Operators only need to sign in again if the upstream invalidates the refresh token.

The OAuth token row lives in `gateway_oauth_tokens` (migration `000035`). When `ENCRYPTION_KEY` is set, both `access_token` and `refresh_token` are encrypted with AES-256-GCM. Without an encryption key, tokens are stored in plaintext and the admin UI surfaces a warning.

#### Automatic registration

With `oauth_registration: automatic` the platform registers itself with the server's sign-in service when the connection is saved, so an `authorization_code` connection needs only its endpoint (#3249). It is the default for a new OAuth connection in the admin portal.

```json
{
  "config": {
    "endpoint": "https://mcp.vendor.example.com/mcp",
    "auth_mode": "oauth",
    "oauth_grant": "authorization_code",
    "oauth_registration": "automatic"
  }
}
```

On save the platform:

1. reads the server's resource metadata (RFC 9728) and the metadata of the authorization server it names (RFC 8414);
2. uses its own client metadata document where that server accepts one, and registers a client (RFC 7591) otherwise;
3. stores the sign-in addresses, the client and who registered it when.

An administrator then chooses **Sign in** on its page and signs in. PKCE is always used.

| Key | Written by | Meaning |
|-----|------------|---------|
| `oauth_registration` | you | `automatic`, or left out to enter a client id and secret. |
| `oauth_scope` | you, optional | Empty requests the scopes the server lists. `offline_access` is not added for you: enter the scopes if the server lists none and needs it for a refresh token. |
| `tls_ca_bundle_pem` | you, optional | Certificates to trust beside the system's, for a server a private authority signed. |
| `oauth_registration_details` | the platform | The authorization server, when it registered, and who saved it. A value you send is ignored. |
| `oauth_registration_access_token` | the platform | What the client is deleted with. Encrypted at rest and read back as `[REDACTED]`. A value you send is ignored. |

**Saving again** with the same endpoint keeps the client. A changed endpoint registers a new one, deletes the old one and its sign-in. Deleting the connection deletes its client too, where the server allows that.

**Registering again** is for a server that forgot the client: `POST /api/v1/admin/connections/mcp/{name}/register-oauth`, or **Register again** on the connection's page. The connection's calls fail until someone signs in again. A connection with a client entered by hand answers `409`.

**The metadata document** is `GET /oauth/client-metadata.json`, public, and holds the platform's name, its callback address and its grant types. It is served only when `portal.public_base_url` is an `https` address; without one the platform registers.

A save that cannot register answers `400`, stores nothing and has one of these problem types, under `urn:mcp-data-platform:problem:`:

| Type | Meaning |
|------|---------|
| `registration-not-offered` | The server registers nobody and accepts no metadata document. Register the platform with the vendor, and enter the client id and secret. |
| `registration-not-trusted` | The server's details contradict each other, name an address that is not `https` or is inside the network, or offer no S256 PKCE. |
| `registration-failed` | The server could not be reached or refused the registration. The message has the host and the status, never the server's own text. |

Every address in the server's metadata is checked before use, redirects included; see [Refused Address Ranges](configuration.md#refused-address-ranges) for a server inside your network. A connection declared in the platform configuration file cannot register itself.

#### Salesforce Hosted MCP

Salesforce's Hosted MCP Server (Beta as of Dreamforce 2025) requires `authorization_code` + PKCE through an **External Client App (ECA)** with the `Web Server Flow` enabled.

1. In Salesforce Setup, create an External Client App with OAuth scopes `api`, `refresh_token`, and the MCP scope.
2. Set the callback URL to `https://<your-platform-host>/api/v1/admin/oauth/callback`.
3. In the platform admin portal, add an MCP connection of kind `mcp`:
    - `endpoint`: the Salesforce Hosted MCP URL
    - `auth_mode`: `oauth`
    - `oauth_grant`: `authorization_code`
    - `oauth_authorization_url`: `https://login.salesforce.com/services/oauth2/authorize` (or your domain)
    - `oauth_token_url`: `https://login.salesforce.com/services/oauth2/token`
    - `oauth_client_id` / `oauth_client_secret`: ECA consumer key/secret
    - `oauth_scope`: `api refresh_token <mcp scope>`
4. Save the connection, then choose **Sign in** on its page. Sign in to Salesforce, approve the scopes, and the platform persists the tokens.
5. The connection's tools are now usable by any persona that allows them, including from scheduled cron prompts that run while no one is watching.

### Test and refresh endpoints

Two gateway-specific admin endpoints help operators manage connections:

- **Test connection** — `POST /api/v1/admin/gateway/connections/{name}/test` dials the upstream with a posted config (without saving) and returns the discovered tool list. Useful for validating credentials before persisting.
- **Refresh connection** — `POST /api/v1/admin/gateway/connections/{name}/refresh` re-dials a stored connection and re-registers its tools on the live MCP server. Use after an upstream changes its tool catalog.

Both endpoints respect the `[REDACTED]` placeholder for sensitive fields, so the admin UI can re-test an existing connection without re-entering secrets.

## Persona enforcement

Proxied tools are subject to persona rules with the same syntax as native tools. The double-underscore separator (`__`) makes gateway tools easy to target by pattern:

```yaml
personas:
  marketer:
    roles: ["marketing_team"]
    tools:
      allow:
        - "platform_info"
        - "search"                # Required: the search-first gate refuses
        - "fetch"                 #   trino_query until search has been called
        - "trino_query"           # Native: read warehouse
        - "vendor__list_*"        # Gateway: read vendor objects
        - "vendor__send_*"        # Gateway: trigger vendor sends
      deny:
        - "vendor__delete_*"      # Block destructive vendor calls
    connections:
      allow: ["*"]
```

See [Tool Filtering](../personas/tool-filtering.md) for the full pattern grammar.

## Cross-enrichment rules

The gateway can run declarative enrichment rules that augment a proxied tool's response with context fetched from another platform source (Trino query, catalog lookup). Rules let operators turn a vendor MCP from "tool that returns vendor data" into "tool that returns vendor data joined with the customer's warehouse context" — without writing Go code.

A rule only reads: a query that does more is refused when the rule is saved and when it runs. A stored rule that does more is turned off when the platform starts, and `off_reason` says why. Rules run in the order they were made. A rule has a `name`, can be tried before it is saved, and gets the email address of the person who calls.

A rule has three structured fields stored as JSONB:

```json
{
  "tool_name": "vendor__get_contact",
  "when_predicate": { "kind": "response_contains", "paths": ["$.email"] },
  "enrich_action": {
    "source": "trino",
    "operation": "query",
    "parameters": {
      "connection": "warehouse",
      "sql_template": "SELECT lifetime_value, last_order_at FROM mart.customers WHERE email = :email",
      "email": "$.response.email"
    }
  },
  "merge_strategy": { "kind": "path", "path": "warehouse_signals" },
  "enabled": true
}
```

When `vendor__get_contact` returns a response containing `email`, the engine resolves `:email` from `$.response.email`, runs the SQL against the named Trino connection, and merges the result into `response.warehouse_signals`. The original response content is preserved; the enrichment lands in `StructuredContent` so the LLM sees both.

### Predicates

| `kind`               | Behavior                                                                  |
|----------------------|---------------------------------------------------------------------------|
| `always` (default)   | Rule fires on every successful tool call.                                 |
| `response_contains`  | Rule fires only when every JSONPath in `paths` resolves in the response.  |

### Sources

| Source     | Operation             | Parameters                                  |
|------------|-----------------------|---------------------------------------------|
| `trino`    | `query`               | `connection`, `sql_template`, `<bindings>`  |
| `catalog`  | `get_dataset`         | `reference` (`mcp:dataset:(kind,connection,path)`) |
| `catalog`  | `get_definition`      | `reference` (`mcp:glossary_term:<id or slug>`, a tag, domain or data product) |

Bindings (any string parameter starting with `$.` or `$[`) are JSONPath expressions resolved against `{ args, response, user }`. SQL template `:name` placeholders are substituted with safely-quoted ANSI-SQL literals; single-quoted regions are skipped so timestamp literals are never mangled.

### Merge strategies

| `kind`         | Behavior                                                              |
|----------------|-----------------------------------------------------------------------|
| `path` (default) | Attaches the source result to `response[merge.path]`. Default path is `enrichment`. |

### Failure mode

Rule failures **never** break the parent tool call. Each warning is appended to the response as an additional `TextContent` entry prefixed `warning:`, and the unaltered response content is returned. This keeps enrichment opt-in — a misconfigured rule degrades gracefully.

### Authoring rules

Rules are persisted in `gateway_enrichment_rules` (migration `000034`) and managed through the admin REST API:

```
GET    /api/v1/admin/gateway/connections/{name}/enrichment-rules
POST   /api/v1/admin/gateway/connections/{name}/enrichment-rules
GET    /api/v1/admin/gateway/connections/{name}/enrichment-rules/{id}
PUT    /api/v1/admin/gateway/connections/{name}/enrichment-rules/{id}
DELETE /api/v1/admin/gateway/connections/{name}/enrichment-rules/{id}
POST   /api/v1/admin/gateway/connections/{name}/enrichment-rules/{id}/dry-run
```

The `dry-run` endpoint accepts a sample `{ args, response, user }` and returns the merged response plus per-rule traces (timing, errors). Use it from the admin UI's rule editor to validate bindings before going live.

## Failure isolation

A gateway upstream that's unreachable at startup logs a structured warning, records zero tools for that connection, and does **not** block platform startup. Other connections (gateway and native) keep working. Recovery requires either a platform restart (when the upstream is back) or a `refresh` admin call.

A connection that becomes unhealthy at runtime returns tool-error results prefixed `upstream:<connection>:` so the LLM can self-correct, and the audit log captures the failure with the same event shape as a successful call.

## What's next

- [Persona Tool Filtering](../personas/tool-filtering.md) — write composite personas with native + gateway tools.
- [Audit Logging](audit.md) — review proxied tool calls with the same query patterns as native tools.
- [Admin API](admin-api.md) — full REST reference for connection and enrichment-rule CRUD.
