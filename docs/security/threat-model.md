# Threat Model

This document states the security model of mcp-data-platform as a whole: the
trust boundaries, the attackers each mechanism is designed to stop, and, just
as important, what is explicitly out of scope. It complements
[SECURITY.md](https://github.com/txn2/mcp-data-platform/blob/main/SECURITY.md)
(vulnerability reporting, supported versions) and the
[Authentication Overview](../auth/overview.md) (the fail-closed model in
operational detail).

Every mitigation claim below carries a package or configuration citation that a
reviewer can verify against the source. Aspirational protections are not listed.
Where the platform cannot defend against a class of attack, this document says
so plainly.

Reviewed at v1.101.x. See [Maintenance contract](#maintenance-contract) for
when this document must be revisited.

## How to read this document

- [System context](#system-context) diagrams every trust boundary in one view.
- [Trust boundaries](#trust-boundaries) enumerates the inbound surfaces,
  identity mechanisms, outbound dependencies, and at-rest stores.
- [Attacker analysis](#attacker-analysis) works through six attacker personas,
  applying STRIDE-style reasoning to the boundaries each one can reach.
- [Mitigations](#mitigations) is a threat-to-mechanism table with citations.
- [Non-goals and residual risks](#non-goals-and-residual-risks) states what is
  deliberately not defended, and why.

Conventions: hostnames use `example.com`; the platform is vendor-neutral and
no deployment names appear here.

## System context

The platform sits between MCP clients (and a browser-based portal) on one side
and a set of data and identity services on the other. Trust changes at each
boundary crossing. Everything inside the platform box runs with the platform's
own process trust; everything outside is either an authenticated caller whose
identity the platform establishes, or an outbound dependency the platform
authenticates to with operator-supplied credentials.

```mermaid
graph TB
    subgraph Callers[Untrusted callers]
        StdioClient[MCP client over stdio<br/>local process]
        HTTPClient[MCP client over HTTP<br/>streamable + SSE]
        Browser[Browser: portal UI<br/>and public share-link viewer]
        NetAttacker[Unauthenticated network]
    end

    subgraph Platform[mcp-data-platform trust boundary]
        subgraph Inbound[Inbound surfaces]
            Transport[MCP transports<br/>stdio / HTTP]
            OAuthEP[OAuth 2.1 endpoints<br/>authorize / token / register / metadata]
            AdminAPI[Admin REST API]
            PortalAPI[Portal API + public viewer]
            GatewayHTTP[Gateway REST shim]
            ObsProxy[Observability PromQL proxy]
            Health[Health endpoints]
            Resources[Managed resource upload/download]
        end

        subgraph Identity[Identity and authorization]
            OIDC[OIDC bearer validation]
            APIKeys[API keys]
            OAuthSrv[Built-in OAuth 2.1 server<br/>HS256 kid ring]
            Cookies[Browser cookie sessions]
            Persona[Persona default-deny]
        end

        subgraph Chain[Middleware chain]
            AuthMW[Auth + authz]
            GateMW[Search-first gate]
            AuditMW[Audit]
            EnrichMW[Cross-enrichment]
        end
    end

    subgraph AtRest[At rest]
        PG[(Postgres<br/>hashed tokens, encrypted secrets,<br/>audit rows)]
        Blobs[(S3 blobs)]
    end

    subgraph Outbound[Outbound dependencies]
        Trino[Trino]
        S3[S3]
        UpstreamMCP[Upstream MCP servers]
        UpstreamAPI[Upstream HTTP APIs]
        IdP[Upstream IdP / OIDC discovery]
        Embed[Embedding provider]
    end

    StdioClient --> Transport
    HTTPClient --> Transport
    Browser --> PortalAPI
    Browser --> Cookies
    NetAttacker -.attempts.-> OAuthEP
    NetAttacker -.attempts.-> Health
    NetAttacker -.attempts.-> PortalAPI

    Transport --> Identity
    OAuthEP --> OAuthSrv
    AdminAPI --> Identity
    PortalAPI --> Identity
    GatewayHTTP --> Identity
    ObsProxy --> Identity
    Resources --> Identity

    Identity --> Chain
    OIDC --> IdP
    Chain --> Outbound
    Chain --> AtRest

    GatewayHTTP --> UpstreamMCP
    Outbound --> Trino
    Outbound --> S3
    Outbound --> UpstreamAPI
    Outbound --> Embed
```

## Trust boundaries

### Inbound surfaces

All HTTP surfaces are assembled in one composition root
(`internal/httpserver/server.go`, `Serve`). The transport selection happens in
`cmd/mcp-data-platform/main.go` (`startServer`): `stdio` runs
`mcpServer.Run(ctx, &mcp.StdioTransport{})` directly, while `http`/`sse` runs
`httpserver.Serve`.

| Surface | Route(s) | Authentication |
|---------|----------|----------------|
| MCP stdio transport | n/a (process pipe) | None at the transport. stdio is local-process trust; see [non-goals](#non-goals-and-residual-risks). |
| MCP streamable HTTP | `/` | Bearer or `X-API-Key`, enforced by `MCPAuthGateway` (`internal/httpserver/httpauth/authmiddleware.go`) when `auth.allow_anonymous` is false. |
| MCP SSE | `/sse`, `/message` | Same gate via `RequireAuthWithOAuth` (`internal/httpserver/httpauth/authmiddleware.go`). |
| OAuth 2.1 endpoints | `/authorize`, `/token`, `/register`, `/.well-known/oauth-authorization-server`, `/.well-known/oauth-protected-resource` | Public by design. `/token` and `/register` are rate-limited (see below); `/register` (DCR) is disabled unless configured. |
| Admin REST API | `/api/v1/admin/` | `admin.RequirePersona` (`pkg/admin/middleware.go`): unauthenticated returns 401, cookie path enforces CSRF, and the resolved persona must equal the configured admin persona. |
| Portal API | `/api/v1/portal/` | Authenticated mux (`pkg/portal/handler.go`), then the persona gate (`internal/httpserver/accessgate`). Authentication proves identity; the gate decides access. A caller whose roles map to no persona is refused 403 before any handler runs — a browser navigation gets a branded page naming the refused account, everything else gets RFC 9457 Problem Details. Without it, any account an identity provider will issue a token for would read every org-shared knowledge page and the whole federated search surface, neither of which scopes on roles. The SPA shell at `/portal/` applies the same check to a session cookie so a refused person gets the page instead of an application shell (`internal/httpserver/mounts.go`). |
| Portal public viewer | `/portal/view/` | Deliberately outside the persona gate (share links are for people with no account). Rate-limited, then gated on the share's access mode by `publicShareGate` (`pkg/portal/share_access.go`, `pkg/portal/shareaccess`), which wraps every route on the public mux. Anonymous access only for `public` shares; `authenticated` requires any signed-in user and `restricted` only the named recipient or the share's creator, both 403 otherwise. Revoked/expired tokens return 410 (`internal/portal/viewerlimit`). A refused browser navigation renders a branded landing page; email-share recipients without an account can request a single-use view link (`pkg/portal/shareguest`): sent only to the stored recipient address, SHA-256-hashed at rest, claimed atomically (15-minute expiry), opening a view-only guest session as an HMAC-signed cookie scoped to that one share, with the key domain-separated from the browser-session signing key so a guest cookie can never pose as a portal session. Share revocation is checked before guest admission, so it cuts off live guest sessions. The request endpoint answers uniformly regardless of share state (no share-existence oracle) and is capped per share per hour against mailbombing, inside the same per-IP limiter. The gate also sets the response's cache policy, since a per-caller verdict cached under a per-URL key is the same bypass by another route: every response on the surface carries `Vary: Cookie`, responses for any mode but `public` are `Cache-Control: private`, refusals are `no-store`, and only a fully public share's thumbnail is offered to shared caches, as `public` with `max-age` clamped to the smaller of an hour and the share's remaining life so no stored copy outlives the token. Revocation is the residual: it is not a time the response can be written against, so a copy a shared cache already holds is served until it goes stale, which is why that one window is an hour. |
| Notification unsubscribe | `/portal/notifications/unsubscribe` | Public by design so recipients without an account can opt out of notification emails. The `tok` parameter is an HMAC over the recipient address under a key derived from the browser-session signing key; an invalid token writes nothing, and a valid one can only turn email off for the address it names: for the kind the link's unsigned `c` parameter names, or every kind but Account. The kind is not signed because the token alone proves the mailbox received the email and its holder may turn off any of that address's email; nothing else changes, and the Inbox keeps receiving (#2906). GET performs no mutation (it renders a confirmation page), so mail-scanner URL prefetch cannot opt a recipient out; the opt-out records only on POST, either the confirmation form or the RFC 8058 one-click body (`internal/httpserver/unsubhttp/unsubscribe.go`). |
| Gateway REST shim | `/api/v1/gateway/{connection}/invoke` | Wrapped by `httpauth.RequireAuth` when auth is enabled; the request runs through an in-memory MCP session so persona and audit apply (`internal/httpserver/gatewayhttp/handler.go`). |
| Observability PromQL proxy | `/api/v1/observability/query`, `/query_range` | Requires authentication and the `observability:read` capability; unauthenticated 401, unauthorized 403 (`pkg/observability/proxy/handler.go`). |
| Health | `/healthz`, `/readyz` | Unauthenticated by design (`internal/httpserver/health/health.go`); liveness/readiness only, no data. |
| Inbound webhooks | `POST /hooks/{source}`, `POST /hooks/{source}/{token}`, `OPTIONS /hooks/{source}` | Not platform authentication: each source authenticates its sender with the mode an administrator configured (`internal/webhook/whauth`). See [Inbound webhooks](#inbound-webhooks). Routed around the CORS layer, since a webhook is posted by a server and the receiver answers `OPTIONS` itself (`internal/httpserver/server.go`, `withoutCORS`). |
| Managed resources | `POST /api/v1/resources`, `GET /api/v1/resources/{id}/content`, and CRUD | Every handler calls `authenticate` first (401 on failure, 403 on CSRF). This surface authenticates through the portal authenticator but not through the portal handler, so it applies the persona gate in its own claims builder: a caller belonging to no persona is refused 403 (`internal/httpserver/mounts.go`, `buildResourceClaims`). upload checks `CanWriteScope`, and the by-id reads (get, download, patch, delete) check `CanAccessResource` — the caller's visible scopes, OR current write authority over the scope (platform admin, or that persona's admin), so an admin can manage material they may create but do not belong to, while a revoked role revokes the access with it (the grant is re-derived from current claims, never from the stored uploader); uploads are size-bounded via `MaxBytesReader` (`pkg/resource/handler.go`). |

On the HTTP transports, a missing token yields `401` with a
`WWW-Authenticate: Bearer` challenge, and a present-but-invalid token yields
`401` with `error="invalid_token"` (`internal/httpserver/httpauth/authmiddleware.go`,
`oauthgate`). The gate fails open only on a transient validation outage
(`ErrValidationUnavailable`, e.g. a JWKS fetch failure), never on an invalid
token.

#### Identity-provider outage

Validation has three outcomes, not two: valid, definitively invalid, and
undetermined. The third arises when the identity provider cannot be reached, so
the signing keys needed to check a token are unavailable. For an API key it is
the platform's own database: a key kept there, or bound to a person, is
undetermined while the database does not answer, and is refused until it does. A
key of the configuration file that is bound to nobody needs no database. The REST
API and authenticated endpoints answer an undetermined credential `503`, never
`401`. The platform
distinguishes it with the `ErrValidationUnavailable` sentinel
(`pkg/middleware/auth.go`), which `pkg/auth/oidc.go` wraps only when a JWKS
fetch fails while the cache is expired — never for a key the issuer does not
have. The API key check wraps it for a key it holds, and for a value of the shape
of a generated key that it does not know while the database does not answer: the
key may have been made on another replica. Any other value is invalid.

**The decision: the HTTP edge passes an undetermined credential through, and
the protocol layer refuses the call.** These are one control, not two
independent behaviors:

- The edge (`oauthGate`) does not answer `401`. A `401` asserts the credential
  is bad, which during an outage is false, and it would drive every valid user
  into an OAuth re-authentication flow that cannot complete until the provider
  returns.
- The protocol layer re-validates on every tool call and, on the same sentinel,
  answers `feature_unavailable` with a retryable hint rather than
  `unauthenticated` (`pkg/middleware/mcp.go`, `authenticateAndAuthorize`). No
  tool handler runs. `tools/list`, `prompts/list`, `prompts/get`,
  `resources/list` and `resources/read` of a managed file answer a JSON-RPC
  error with the same message (`unchecked`, `pkg/middleware/auth.go`), because a
  client may keep a list it was given.

Access is therefore never granted on an unvalidated credential. What the
fail-open costs is depth: during a provider outage an unauthenticated request
reaches the protocol layer before it is refused, so the refusal there is
load-bearing for every request shape that can reach it.

What a client sees during an outage: HTTP requests succeed at the transport
level, the MCP session establishes, the lists above answer an error, and every
tool call returns an in-band error result carrying `code: feature_unavailable`,
the message `authentication temporarily unavailable`, and a hint stating that
this is a transient server-side condition rather than a credential problem.
Nothing signals re-auth, so a well-behaved client retries rather than prompting
the user to sign in again. Once the provider is reachable the next call
succeeds with no client action.

Both halves are pinned end to end by
`TestStreamableHTTP_ValidationUnavailable_EdgePassesThroughProtocolRefuses`
(`internal/httpserver/validation_outage_test.go`), which drives a real HTTP
handler, gate, middleware chain and MCP client. It fails if the edge starts
rejecting, if the protocol layer stops refusing, or if the refusal stops being
categorized as retryable. Its companion,
`TestStreamableHTTP_DefinitiveRejection_EdgeFailsClosed`, holds the boundary:
pass-through applies only to an undetermined verdict, never to a credential the
platform can definitively reject.

### Identity and authorization

| Mechanism | Package | Notes |
|-----------|---------|-------|
| OIDC bearer validation | `pkg/auth/oidc.go` | RSA-only signature check, requires `kid`, validates iss/aud/exp/nbf/iat. The JWKS cache is self-healing: on a `kid` miss it triggers a single-flight, throttled refresh (`refreshForLookup`, `refreshGroup.DoChan`) and re-checks, distinguishing a transient fetch failure (fail-open) from a definitive unknown key (fail-closed). |
| API keys | `pkg/auth/apikey.go` | Config keys are matched with `subtle.ConstantTimeCompare`; database-issued keys are stored as a bcrypt hash and a SHA-256 lookup digest (`api_keys.key_digest`; a key is 32 random bytes, so the digest cannot be reversed). A presented key is found by its digest, a hash and a map lookup; only a key stored before digests existed is compared by bcrypt, at most half the CPUs at once process-wide, and its digest is recorded the first time it matches. A token not shaped like a generated key (64 hex characters) is never digested, so no digest is ever stored for a value a person chose. Neither the hash nor the digest is served, logged or audited. |
| Built-in OAuth 2.1 server | `pkg/oauth/server.go`, `pkg/oauth/signkey/signkey.go` | Access tokens are HS256 with a `kid` header. The `kid` derives from SHA-256 of the signing key; a key ring keeps verify-only previous keys so rotation does not invalidate live tokens. Unknown `kid` is rejected. |
| PKCE | `pkg/oauth/server.go`, `pkg/oauth/pkce.go` | S256 required; any other `code_challenge_method` is rejected at `/authorize`, verification hard-codes S256, and metadata advertises S256 only. `plain` is not implemented. |
| Browser cookie sessions | `pkg/browsersession/cookie.go` | Cookies are `HttpOnly`, `Secure` (default on), `SameSite=Lax` by default; the value is an HS256-signed JWT (signing key required to be at least 32 bytes) and validation rejects non-HMAC algorithms. |
| Persona default-deny | `pkg/persona/filter.go` | On every axis (tools, connections, API routes) a nil persona denies, deny rules are evaluated first and win, an explicit allow is required, and the final fallthrough denies. `FilterTools` returns nil for a nil persona. |

### Outbound dependencies

Outbound credentials are operator-authored per connection, not derived from the
calling user's identity.

| Dependency | Package | Credential / control |
|------------|---------|----------------------|
| Trino | `pkg/toolkits/trino/`, `pkg/query/trino/` | Username/password from connection config. Optional read-only mode (`read_only`, default off) runs only reads via `ReadOnlyInterceptor`: a statement is a read when `internal/sqltables.IsRead` lists its kind (SELECT, WITH, VALUES, TABLE, SHOW, DESCRIBE, and EXPLAIN other than EXPLAIN ANALYZE), and every other statement is refused. `trino_query` and `trino_export` hold to the same list on every connection (`ReadToolInterceptor`, and the export path's unconditional interceptor), so writing is `trino_execute`'s alone. It applies per connection: the interceptor resolves the connection the call names, or the default when it names none, and permits writes only on a connection configured write-capable — an unresolved or unconfigured connection is refused. The interceptor runs on the toolkit's SQL tools; `pkg/query/trino/` is the enrichment read path, which issues its own fixed metadata queries and does not run the interceptor. |
| S3 | `pkg/toolkits/s3/` | Static access-key/secret from connection config; a connection carries a `read_only` flag that refuses writes. |
| Upstream MCP servers (gateway toolkit) | `pkg/toolkits/gateway/` | Remote tool descriptions and responses are re-exposed under a namespaced name. Descriptions and non-error response content flow through with enrichment applied only to structured content; there is no description sanitization. See the [malicious upstream](#malicious-or-compromised-upstream) analysis. |
| Upstream HTTP APIs (apigateway toolkit) | `pkg/toolkits/apigateway/invoke.go` | Requests target the operator-authored `base_url`; method is restricted to a closed allowlist and per-call timeout is capped. This path targets operator-configured hosts and does not run the catalog SSRF dialer guard. |
| OAuth-to-upstream | `pkg/connoauth/exchange.go` | One shared upstream identity per connection (#374). The token-exchange client refuses redirects, caps the response body, and enforces a hard timeout; tokens are attached by `authRoundTripper` in the gateway client. |
| Upstream IdP / OIDC discovery | `pkg/oidcdiscovery/`, `pkg/auth/oidc.go` | Discovery documents and JWKS are fetched from the configured issuer. |
| Embedding provider | `pkg/embedding/ollama.go` | Outbound POST to the operator-configured URL; input is byte-capped before send and error bodies are read under a limit reader. |
| Thumbnail renderer (headless Chrome beside the platform) | `internal/headless/`, `internal/platform/thumbworker/`, `internal/httpserver/thumbwire/` | The platform dials the renderer's DevTools socket (`thumbnails.renderer_url`, loopback by default); the renderer is never given an address to call back. Documents are user content, so the renderer is treated as hostile to the network: see the mitigation row for SSRF through a rendered document. |

### At rest

| Store | Package | Protection |
|-------|---------|------------|
| OAuth authorization codes and refresh tokens | `pkg/oauth/postgres/store.go`, `pkg/oauth/storage.go` | Stored as `SHA-256(token)` hex digests (`HashToken`), looked up by hash, and consumed atomically with `DELETE ... RETURNING` so replay after use returns not-found. |
| OAuth client secrets | `pkg/oauth/dcr.go`, `pkg/oauth/server.go` | bcrypt-hashed at registration; the plaintext secret is returned to the client once and never stored. |
| Connection secrets | `pkg/platform/fieldcrypt/fieldcrypt.go` | AES-256-GCM with a single symmetric key from `ENCRYPTION_KEY` (32 bytes), random nonce per operation, stored as an `enc:`-prefixed base64 value. This is symmetric field encryption, not a DEK/KEK envelope scheme. When no key is configured, values are stored in plaintext (encryption disabled). |
| Stored secrets (Admin > Secrets, `{{secret:<name>}}`, authenticator seeds, `script_token` keys) | `internal/secretstore/secretstore.go` | Write-only, and sealed with AES-256-GCM under `ENCRYPTION_KEY` by a call that always encrypts (a value that happens to read `enc:...` is sealed like any other). With no key, a save that carries a value is refused with 400 naming `ENCRYPTION_KEY`; a rescope, which carries none, still saves. A secret an administrator creates before its value is known is stored as `NULL`, never as an empty value, and every use of it is refused before anything is sent. A value an earlier release stored as written is sealed on the platform's first start with a key (`ResealPlaintext`). |
| API keys (database) | `internal/platform/apikeystore`, `pkg/auth/apikey.go` | A bcrypt hash and a SHA-256 lookup digest (`key_digest`) of the key's 32 random bytes; a value not shaped like a generated key gets no digest. The value itself is shown once and never stored. |
| Audit rows | `pkg/audit/postgres/store.go`, `pkg/middleware/mcp_audit.go` | Tool-call arguments are stored in the `parameters` column. Configured top-level keys are replaced with `[REDACTED]` in the middleware before the event leaves the request path (`redact_keys`), `log_parameters: false` drops arguments entirely, and any value over 16KB is stored as its size rather than its content, so a payload argument does not become a second copy of that data in the audit table. A baseline sanitizer masks a fixed sensitive-key set (`pkg/audit/event.go`). |
| S3 blobs | `pkg/storage/s3/` | Stored in the operator's object store under the connection's credentials; blob-at-rest protection is a deployment responsibility (bucket encryption, access policy). The platform's own buckets (portal, managed resources) are refused to `s3_list`, `s3_object` and bucket sources on every connection and for every persona (`pkg/toolkits/s3/reserved.go`, #2616), and a granted connection whose credentials list one, or a bucket named for backups, is logged at startup (`s3_connection_reaches_platform_bucket`, `s3_connection_reaches_backup_bucket`). A Trino catalog whose credentials reach a platform bucket (the scratch catalog over managed resources) is held the same way: the Trino tools refuse a statement that points a table, a schema or a partition there, or names a location they cannot read before it runs (`pkg/toolkits/trino/location.go`), and the platform's own registrations run apart from the tools. |

## Attacker analysis

Each section names an attacker, the boundaries they can reach, and the
mechanisms that stop or bound them. STRIDE categories are noted where they
apply.

### Unauthenticated network attacker

Reachable surface: OAuth endpoints, health endpoints, the portal public viewer,
and (before authentication) the HTTP MCP transports.

- Denial of service / resource exhaustion on `/token` and `/register`
  (Elevation, DoS). Both endpoints are rate-limited default-on with a per-IP
  token bucket and a global backstop bucket sized at ten times the per-IP rate
  (`pkg/oauth/ratelimit.go`, `pkg/ratelimit/http.go`); over-limit callers get
  `429 slow_down`. DCR is disabled unless explicitly configured, and the
  bcrypt cost of `/register` is throttled by the same limiter. Both read at
  most 64 KiB of a body. Every JSON request body a handler reads is bounded
  the same way (`internal/httpjson.DecodeBody`: 1 MiB, 4 MiB for a knowledge
  page or prompt), and `.semgrep/go-unbounded-json-body.yml` refuses an
  unbounded `json.NewDecoder(r.Body)`; the listeners close an idle keep-alive
  connection after 120 seconds.
- A presented token costs a hash, not a bcrypt comparison per key (DoS). A
  database API key is found by its SHA-256 digest; only a key stored before
  digests existed is compared by bcrypt, at most half the CPUs at once.
- Authorization-code interception through a self-registered client
  (Spoofing, Elevation). A dynamically registered client's redirect URI must
  match a pattern whole and with its host pinned, and is re-checked at every
  sign-in; the person is then asked on a consent page the platform serves,
  which cannot be framed, before a code is sent (`pkg/oauth/dcr.go`,
  `pkg/oauth/consent.go`).
- A token issued to another client of the identity provider (Spoofing). The
  OIDC authenticator accepts a token only when its `aud` names the configured
  audience, or with none configured, when `aud` or `azp` names `client_id`.
- Spoofed `X-Forwarded-For` to defeat per-IP limits (Spoofing). The client-IP
  resolver consults `X-Forwarded-For` only when the direct peer is a configured
  trusted proxy, then walks the header right-to-left to the last untrusted hop;
  with no trusted proxies configured the header is ignored entirely
  (`pkg/ratelimit/clientip.go`).
- Public viewer scraping (Information disclosure). The `/portal/view/` path is
  share-token-gated and rate-limited; revoked or expired tokens return 410
  (`pkg/portal/public.go`, `pkg/portal/handler.go`). Only content the sharer
  chose to publish is reachable.
- Token forgery against the MCP transports (Spoofing). A missing or invalid
  bearer/API key is rejected with 401 before any handler runs
  (`internal/httpserver/httpauth/authmiddleware.go`); OAuth access tokens are HS256-signed and
  verified against the key ring.
- Health endpoints (Information disclosure). `/healthz` and `/readyz` are
  unauthenticated but return only liveness/readiness, no data
  (`internal/httpserver/health/health.go`).

### Authenticated low-privilege persona

Reachable surface: the tools their persona allows, plus probing of surfaces they
should not reach.

- Tool-allowlist escape (Elevation). Authorization is default-deny on every
  axis; deny rules win over allow, and a tool with no matching allow is denied
  (`pkg/persona/filter.go`). `FilterTools` never returns a tool the persona was
  not granted.
- Cross-persona or cross-connection data access (Information disclosure).
  Connection access is a separate default-deny axis (`IsConnectionAllowed`); a
  persona cannot reach a connection it was not granted.
- Admin-surface probing (Elevation). The admin REST API requires the resolved
  persona to equal the configured admin persona and enforces CSRF on the cookie
  path (`pkg/admin/middleware.go`). The observability proxy requires the
  `observability:read` persona capability, gated through the same default-deny
  persona tool filter (`pkg/platform/observability.go`,
  `pkg/observability/proxy/handler.go`): a persona must explicitly allow it (or
  match it via a wildcard), so in a typical configuration only the admin persona
  (`allow: ["*"]`) holds it.
- Large-scan or PII access (Information disclosure, DoS). The Trino toolkit can
  prompt for consent before a large scan (cost estimation via EXPLAIN IO above a
  row threshold) or before accessing PII columns
  (`pkg/toolkits/trino/elicitation.go`). These are user-facing elicitation
  prompts, not hard blocks, and are specific to the Trino toolkit.

### Malicious or compromised upstream

Reachable surface: whatever the gateway toolkit (upstream MCP server) or
apigateway toolkit (upstream HTTP API) returns, which flows into cross-enrichment
and on to the LLM client.

- Tool-description injection (Tampering, and prompt injection reaching the
  client). The gateway toolkit re-exposes an upstream tool's own description
  verbatim under a namespaced name (`pkg/toolkits/gateway/toolkit.go`); there is
  no description sanitization. An operator who connects a malicious upstream MCP
  server is trusting that server's tool descriptions. The mitigation is
  operational: connections are operator-authored, credentials are per-connection
  and encrypted, and every proxied call is audited. The platform does not
  neutralize adversarial content inside an upstream tool description.
- Response poisoning into the LLM (Tampering). Upstream responses flow back
  through the forwarder with enrichment applied only to structured content of
  non-error results. The platform cannot verify the semantic truthfulness of a
  response from a compromised upstream; see the [malicious query
  data](#malicious-data-in-query-results) section, which describes the same
  residual limit.

### Malicious data in query results

Reachable surface: the content of rows returned by Trino or S3, and the catalog curation people and agents write,
carried to the LLM client through cross-enrichment.

- Prompt-injection content in data reaching the client (Tampering). Query
  results and their enriched context are returned to the calling LLM client.
  Catalog curation (descriptions, tags, glossary terms, column context) that
  flows through cross-enrichment is sanitized before exposure: control
  characters are removed, known injection patterns are stripped by default,
  strings are length-capped, and detected attempts are logged with the
  reference and field they were found in
  (`internal/platform/catalogsemantic`, `pkg/semantic/sanitize.go`,
  `pkg/semantic/injection_logger.go`). It is also authored only by callers
  holding `apply_knowledge` or the portal's curation rights, and every write is
  audited, versioned and reversible. Raw query row values are a different
  matter: the platform does not and cannot scrub
  adversarial natural-language content out of legitimate data values, so a cell
  that contains attacker-controlled text reaches the client. What the platform
  does provide there is bounding and provenance: read-only mode can prevent the
  model from acting on injected instructions to mutate data
  (`pkg/toolkits/trino/readonly.go`), the search-first gate and persona
  allowlists bound which tools the model can reach at all, and every tool call is
  audited. Defending the client's own reasoning against injected data values is a
  shared responsibility with the client; for raw data the platform's contribution
  is blast-radius reduction, not content sanitization.

### Database reader

Reachable surface: a Postgres backup, replica, or operator with read access to
the platform database.

- Credential theft from the database (Information disclosure, Elevation). OAuth
  authorization codes and refresh tokens are stored as SHA-256 hashes, not
  plaintext, and are single-use (`pkg/oauth/postgres/store.go`); client secrets
  are bcrypt-hashed (`pkg/oauth/dcr.go`); connection secrets are AES-256-GCM
  encrypted with a key held outside the database in `ENCRYPTION_KEY`
  (`pkg/platform/fieldcrypt/fieldcrypt.go`). A database reader does not obtain
  usable bearer tokens or connection credentials from these columns.
- What a database reader still obtains. Audit rows contain tool-call arguments
  (including SQL) subject to `redact_keys` and the `log_parameters` opt-out but
  not otherwise encrypted, semantic metadata, portal content, and knowledge
  records. If `ENCRYPTION_KEY` is not configured, connection secrets are stored
  in plaintext. Protecting the audit and metadata content of a compromised
  database is a deployment responsibility (at-rest encryption, backup access
  control).

### Compromised downstream credential

Reachable surface: the blast radius of a leaked Trino or S3 service
account.

- Downstream account misuse (Elevation, Information disclosure). Because
  outbound credentials are per-connection and operator-authored, a compromised
  credential is bounded by what that service account can do in the downstream
  system, not by the platform's own privileges. Trino read-only mode, when
  enabled, prevents write SQL through that connection
  (`pkg/toolkits/trino/readonly.go`), and the S3 adapter carries a read-only
  flag. The platform cannot constrain a downstream account beyond what the
  downstream system's own authorization enforces; scoping the service account to
  least privilege in Trino and S3 is a deployment responsibility.
- The connection is also the unit of containment, by design. Access is scoped at
  the connection rather than the end user (see
  [Authorization model](../concepts/authorization.md)), so an operator sizes
  blast radius by deciding what each credential can reach and which personas are
  granted it, before any call happens. Several connections may front the same
  downstream system under different credentials at different permission levels;
  a compromise of the read-only one does not reach what the write-capable one
  can do. That containment is only as good as the split: a single broad
  credential shared by every persona makes the boundary a formality.

### Registered tables and the scratch schema

Reachable surface: the contents of a file registered as a query-engine table
(see [Registered Tables](../server/registered-tables.md)).

- Registration publishes into a shared schema (Information disclosure). The
  scratch catalog and schema a registration writes into are visible to every
  persona granted that connection. Resource scopes and asset ownership are
  **not** carried into Trino: a person who registers a user-scoped resource
  makes its rows readable by everyone with the connection. Table names are
  prefixed with the registering persona, which avoids collisions and says whose
  table it is; it is not an access boundary and does not act as one.
- The scratch connection's Trino identity is the warehouse boundary. The
  platform's `read_only` flag is a statement-prefix denylist evaluated per
  connection (`pkg/toolkits/trino/readonly.go`), and nothing in the toolkit
  restricts a catalog or a schema — `catalog`/`schema` on a connection are
  session defaults, not bounds. A write-capable scratch connection
  authenticating as the same Trino user as the warehouse connection can write
  to the warehouse. Give it a distinct Trino identity whose access-control
  rules allow DDL only on the scratch catalog.
- Who may register is authority over the file, not access to it (Elevation of
  privilege). Because registration widens a file's audience to everyone with
  the connection, it is gated on the right to change the file rather than the
  right to read it: an asset by its owner or an administrator
  (`assetVisibleTo`, `internal/httpserver/tablemounts.go`), a resource by
  `resource.CanModifyResource` — its uploader, a platform administrator, or an
  administrator of the scope it lives in. A read rule would let anyone who can
  see a persona-scoped resource publish it to every persona granted the
  connection. The portal panel, the REST routes and the `manage_table` tool
  resolve a file through the same per-kind resolver, so the rule cannot differ
  between them, and a file the caller may not register is reported as absent
  rather than refused.
- Registration DDL runs through the same read-only check the MCP tools run
  (`pkg/toolkits/trino/exec.go`), so a `read_only: true` connection refuses it,
  and through the persona connection boundary
  (`internal/platform/tableregister/registrar.go`), so a persona not granted
  the connection can neither register onto it nor query it.
- A directory holding anything besides the registered file is refused, naming
  the object in the way. Trino's Hive connector reads every non-hidden object
  under an external location and parses it as CSV without erroring, so a stray
  file would otherwise be returned as rows; the refusal is the only protection,
  which is why portal thumbnails are written under hidden names.

### Inbound webhooks

Reachable surface: `/hooks/{source}`, which accepts unauthenticated network
traffic and writes what it accepts to object storage (see
[Inbound Webhooks](../server/webhooks.md)).

- Each source proves its sender with one mode, and they prove different
  things (Spoofing). `hmac` proves the sender holds the secret and that the
  body is the one it signed; with a timestamp header and `signed:
  timestamp.body`, it also proves the request is recent, so a captured request
  replayed after the tolerance window is refused. `hmac` over the body alone,
  `header_token`, `basic` and `path_token` prove only possession of the
  secret: a captured request can be replayed, and a `path_token` secret is in
  every log and proxy that records URLs. Replayed events are delivered twice
  and removed at compaction by event id, so a replay adds rows only to the raw
  side of the view until then.
- Authentication runs before anything is buffered or stored, and every
  comparison of a secret is constant-time (`crypto/subtle`, `hmac.Equal`). No
  request that fails verification is answered `2xx`.
- Unknown and disabled sources answer the same `404` body, so a caller cannot
  learn which names exist. Metrics count a request to an unknown name under an
  empty `source` label, so a caller cannot create metric series by inventing
  names, and such a request writes nothing to the database.
- A body larger than the source's `max_body_bytes` (at most 64 MiB, default
  1 MiB) is refused before it is read in full. Each replica holds at most
  `buffer_limit` events per source in memory and answers `503` beyond it, so a
  flood fills the sender's retry queue rather than the replica's memory
  (Denial of service). The optional rate limit is per source, not per client
  address.
- Secrets are encrypted at rest with the platform's field encryptor and are
  write-only in the admin API. Rotation keeps the previous secret valid only
  until the overlap an administrator chose.
- Payloads are stored as sent and usually carry personal data (Information
  disclosure). The table is readable by every persona granted the source's
  Trino connection, as every table in the scratch schema is; the compacted
  hours are visible in Resources and search only to the persona the source
  names, or to administrators when it names none. Retention deletes both,
  recorded step by step in the platform database.
- A rejected request is recorded with its outcome and reason, never its body.

## Mitigations

Each row maps a threat to the mechanism that addresses it and the code or
configuration that implements it.

| Threat | Mechanism | Citation |
|--------|-----------|----------|
| Unauthenticated call to an HTTP MCP transport | Bearer/API-key gate, 401 + `WWW-Authenticate`, fail-closed on invalid token | `internal/httpserver/httpauth/authmiddleware.go` (`MCPAuthGateway`, `RequireAuthWithOAuth`, `oauthgate`) |
| Token forgery | HS256 access tokens signed and verified against a `kid` key ring | `pkg/oauth/server.go`, `pkg/oauth/signkey/signkey.go` |
| PKCE downgrade to `plain` | S256 required and hard-coded; other methods rejected | `pkg/oauth/server.go`, `pkg/oauth/pkce.go` |
| Authorization-code or refresh-token replay | Single-use via atomic `DELETE ... RETURNING` on the hashed value | `pkg/oauth/postgres/store.go` (`ConsumeAuthorizationCode`, `ConsumeRefreshToken`) |
| `/token` and `/register` flooding | Default-on per-IP token bucket plus a global backstop; `429 slow_down` | `pkg/oauth/ratelimit.go`, `pkg/ratelimit/http.go` |
| Spoofed `X-Forwarded-For` | Trusted-proxy-aware resolver; header ignored unless the peer is trusted | `pkg/ratelimit/clientip.go` |
| DCR abuse / unbounded client growth | DCR disabled unless configured; registration rate-limited | `pkg/oauth/server.go` (`RegisterClient`), `pkg/oauth/ratelimit.go` |
| Tool-allowlist escape / cross-connection access | Persona default-deny on tools, connections, and API routes | `pkg/persona/filter.go` |
| Admin-surface access by a non-admin | Admin persona required, CSRF enforced on the cookie path | `pkg/admin/middleware.go` |
| Observability data access by a non-admin | `observability:read` capability required; 401/403 | `pkg/observability/proxy/handler.go` |
| Public share-link scraping | Share-token gate, rate limiting, 410 on revoked/expired | `pkg/portal/public.go`, `pkg/portal/handler.go`, `internal/portal/viewerlimit` |
| Guest-link abuse (mailbombing a recipient, probing share tokens, replaying emailed links) | Uniform response regardless of share state; per-share issue cap plus per-IP rate limit; single-use atomic claim of a hashed, 15-minute token; guest session scoped to one share and view-only | `pkg/portal/shareguest` |
| A request for access used to find out what exists, or to flood an owner | The page of a site or link that does not open names neither the owner nor what it holds. The page of an asset, collection, prompt or file is for signed-in people: it names who a request goes to, and the item only when the access requests setting reveals names. One person can ask for one item at most three times a day | `internal/portal/accessreq` |
| Forged unsubscribe (opting someone else out) | Footer token is an HMAC over the recipient address under a key derived from the browser-session signing key; only a holder of the emailed link can opt that address out | `internal/httpserver/unsubhttp/unsubscribe.go` |
| Silent unsubscribe by mail-scanner prefetch (Safe Links, Proofpoint, and similar GETting footer URLs) | GET renders a confirmation page and mutates nothing; the opt-out records only on the confirmation form POST or the RFC 8058 one-click POST, which providers fire only on a real user action | `internal/httpserver/unsubhttp/unsubscribe.go` |
| The model acting on injected instructions to mutate data | Trino read-only mode rejects write SQL on the connections that set it | `pkg/toolkits/trino/readonly.go` (opt-in per connection via `read_only`) |
| An application's owner reaching past the first environment with a release (#3753) | One function decides who may change which environments, from the places in the record that a step changes. An owner's migrations are read against lists of what is allowed before they run, and before the transaction commits PostgreSQL is asked what outside the schema they locked, read, wrote or removed; anything there rolls the release back. The platform's statements in that transaction run with the search path `pg_catalog, pg_temp`, so nothing in the schema answers for the check. A promotion takes an administrator's approval of exactly that release and of the text of its migrations, which is compared again with what is about to run; the approval is used in the transaction that moves the environment | `internal/application/owners.go`, `internal/application/appgate/`, `internal/application/appschema/appschema.go`, `internal/pglint/confined.go`, `internal/pgmigration/confined.go` |
| Registering a table on a connection the caller may not reach | The persona connection boundary is applied before any DDL, and the DDL itself runs the per-connection read-only check | `internal/platform/tableregister/registrar.go`, `pkg/toolkits/trino/exec.go` |
| A stray object beside a registered file being returned as rows | A directory holding a sibling Trino would read is refused, naming the object; a name beginning with `.` or `_` is skipped by Trino and by the check, which is what lets derived thumbnails sit beside the content, and a source object under such a name is itself refused | `internal/platform/tableregister/registrar.go`, `internal/portal/portaldomain/types.go` |
| Premature or over-broad tool use | Search-first gate refuses query tools until `search` runs; `SEARCH_REQUIRED` short-circuit | `pkg/middleware/mcp_workflow_gate.go` |
| SQL written from guessed column names | Schema gate refuses a statement against a table whose columns were not read, returning the schema it would have read through the same connection and Trino user; column text it repeats is bounded | `internal/platform/schemagate` |
| Unbounded large scans / unconsented PII access | Cost-estimation and PII-consent elicitation prompts (Trino toolkit) | `pkg/toolkits/trino/elicitation.go` |
| SSRF via catalog spec fetch by URL | https-only, DNS pre-check plus dial-time re-check blocking private/link-local/CGNAT ranges and the metadata endpoint, redirects disabled, body capped | `pkg/toolkits/apigateway/catalog/fetch.go`, applied in `pkg/admin/catalog_handler.go` |
| SSRF through a document the thumbnail renderer draws (#1787) | Three independent layers, each proven alone against a renderer with Chrome's own private-network checks disabled: every page runs in a fresh browser context whose proxy is a dead loopback address; every request of the page, its frames and its workers is intercepted (`Fetch.enable` armed before navigation, child targets paused until armed, fail-closed) and answered by the platform -- its own routes in-process, a public URL fetched through `internal/egressguard` (resolve-then-pin, private/loopback/link-local/CGNAT and metadata refused), GET/HEAD only, header allowlists both ways, body capped -- so no request is ever continued to the renderer's network; and the WebSocket, WebTransport and WebRTC constructors are removed before any document script runs, in every realm. `Network.setBlockedURLs` does not stop a WebSocket and is not used | `internal/headless/render.go`, `internal/headless/intercept.go`, `internal/egressguard/egressguard.go`; falsified in `internal/headless/integration_test.go` (`NoLayerLetsADocumentReachTheNetwork_RealDB`) |
| SSRF to a public address the operator keeps to itself (#3181) | `egress.deny_cidrs`, read by every guard at each dial, refused over any allow list and for each address a name resolves to; the refusal names no range, and an entry that does not parse stops the start-up | `internal/egressguard/deny.go`; `TestEveryGuardReadsTheDenyList` (`test/structure/`) fails on a guard or dialer that does not read it |
| SSRF and client theft through an MCP server's OAuth metadata (#3249) | An `mcp` connection with automatic registration reads every address from the server: each is https and checked by the egress guard when dialed, redirects included, with one operator list as the exception; the resource metadata must name the endpoint and the authorization server's metadata its own issuer; a sign-in's `iss` is compared before its code is sent; a refusal carries hosts and statuses only; the client secret and the registration access token are encrypted at rest, redacted on every read, and the token is sent only to the origin that issued it; only an administrator registers | `internal/mcpregister/`, `internal/admin/connregister/`, `internal/egressguard/registration.go`; `test/acceptance/issue_3249_test.go` searches each sink for both secrets |
| A stored password or key sent to an address its owner did not choose | A test or a save with another scheme, host, port or CA, or with checking of certificates turned off, needs the secret entered again and names the fields; a sign-in belongs to the address it was made for and ends when that changes; a Trino connection takes the default connection's password only at its address; an MCP connection that sends a credential follows a redirect only to the same scheme, host and port. A stored secret the settings name is sent on, and the answer and the audit log say that its address is new | `internal/admin/connsave`, `pkg/admin/connection_handler.go` |
| Outbound OAuth token-exchange abuse | Redirects refused, response body capped, hard timeout | `pkg/connoauth/exchange.go` |
| Token/credential theft from the database | Tokens SHA-256-hashed, client secrets bcrypt-hashed, connection secrets AES-256-GCM encrypted | `pkg/oauth/postgres/store.go`, `pkg/oauth/dcr.go`, `pkg/platform/fieldcrypt/fieldcrypt.go` |
| A sign-in of the desktop app taken over, or put on somebody (#3720) | The browser asks the person, naming the account and the computer, before the app gets anything. The code it gets works once, for 60 seconds, and only with the verifier the app never sent. The routes take JSON with a header no form or other origin can send, and set no session otherwise; the browser's own session is never replaced. A renewal credential works until its successor is used, an older one ends the sign-in, and one removed computer is out within 30 seconds. Codes and credentials are stored as SHA-256, the provider's refresh token encrypted and bound to its record | `internal/desktop/`, `pkg/browsersession/authenticator.go`; `test/acceptance/issue_3720_test.go` searches the logs and the database for each secret |
| Personal data sent to an API retained in the platform's records (#3183) | `keep_call_arguments: false` on the connection: one decision, made once for each call outside every layer that records it, keeps the operation and no value sent; a connection whose setting cannot be read keeps none | `internal/callargs`; `test/acceptance/issue_3183_test.go` searches every store for what was sent |
| Sensitive tool arguments retained in audit | `redact_keys` masking and `log_parameters` opt-out applied in-middleware | `pkg/middleware/mcp_audit.go`, `pkg/platform/config.go` |
| Prompt injection in catalog curation | Curation sanitized on the enrichment path (control-char removal, injection-pattern stripping, length cap) with injection-attempt logging; writes take `apply_knowledge` or portal curation rights and are audited, versioned and reversible | `internal/platform/catalogsemantic/`, `pkg/semantic/sanitize.go`, `pkg/semantic/injection_logger.go`, `internal/httpserver/catalogapi/` |
| Loss of accountability | Every tool call audited through a bounded, drained async writer | `pkg/middleware/mcp_audit.go`, `pkg/audit/asyncwriter.go` |
| IdP key rotation breaking authentication | Self-healing JWKS cache with single-flight throttled refresh | `pkg/auth/oidc.go` |

## Non-goals and residual risks

These are stated plainly. Omitting them would misrepresent the security posture.

- stdio transport trusts the invoking process. When the platform runs over
  stdio, there is no MCP-layer authentication and no in-process sandboxing; the
  server acts with the credentials the local user configured
  (`cmd/mcp-data-platform/main.go`, `docs/auth/overview.md`). stdio is for local,
  single-user use.
- The platform does not defend against a malicious platform administrator. An
  admin can author connections, read audit content, and configure personas by
  design. `ENCRYPTION_KEY` protects secrets against a database reader, not
  against an operator who holds the key.
- Audit delivery is best-effort asynchronous by default. A burst slows
  its callers rather than losing events, and a database restart of up to a
  minute is waited out; in a longer store outage events are dropped (and counted
  via `audit_events_dropped_total`) rather than retained; `sync` delivery trades
  latency for durability. The full loss model is documented in
  [Delivery semantics](../server/audit.md#delivery-semantics); it is not
  restated here.
- Downstream identity is per connection, not per user. This is the authorization
  design rather than an unmitigated gap, and the distinction matters for how a
  reader sizes it. Access is scoped at the connection: a connection is a named
  binding to one downstream system under one operator-authored credential,
  connection rules are deny-by-default and enforced on every tool call and every
  discovery surface (`pkg/persona/filter.go`, `internal/platform/connscope`), and
  several connections may front the same system under different credentials at
  different permission levels. The platform performs no per-user token exchange,
  no impersonation, and no session-user propagation to Trino, S3,
  upstream MCP servers, or HTTP APIs, because the construct every one of those
  backends shares is a credential and an endpoint, not a caller identity the
  platform could pass through. Outbound OAuth is per connection rather than per
  user (`pkg/connoauth/exchange.go`, and the mitigations table above); the
  API-gateway case is recorded as #374. What that costs is stated without
  softening: all callers granted a connection are indistinguishable to the
  downstream system, and warehouse row policies or column masks that key off the
  end user do not follow a caller through the platform. Expressing per-person
  policy means one connection per distinct policy outcome, which is workable when
  those outcomes are few and unpleasant when they are many. Per-user attribution
  comes from the audit trail, not from distinct downstream identities: with audit
  enabled, each call records `user_id`, `user_email`, `persona`, and the
  connection it targeted, subject to the best-effort delivery model stated above.
  Rationale and the add-a-connection-not-a-role guidance:
  [Authorization model](../concepts/authorization.md).
- Content sanitization is partial, not comprehensive. Catalog curation is
  sanitized on the enrichment path (`pkg/semantic/sanitize.go`), but raw query
  row values and gateway-upstream tool descriptions and responses are not
  scrubbed; adversarial natural-language content in those reaches the LLM client.
  The platform reduces blast radius (read-only mode, persona allowlists, the
  search-first gate, audit) but does not neutralize injected content in raw data
  or upstream responses; defending the client's reasoning is a shared
  responsibility.
- TLS termination, network segmentation, and Postgres transport security are
  deployment responsibilities. The platform assumes HTTP transports are fronted
  by TLS (strongly recommended in `docs/auth/overview.md`), that the database
  connection is secured by the operator, and that S3 blob-at-rest and bucket
  policy are configured in the object store. If `ENCRYPTION_KEY` is unset,
  connection secrets are stored in plaintext.

## Maintenance contract

This document was reviewed at v1.101.x. It describes the code at that version;
citations are to package and file paths that a reviewer can open and verify.

Update this document when any of the following change, because they alter a
trust boundary or a mechanism cited here:

- `pkg/auth` (identity validation, JWKS handling, API keys).
- `pkg/oauth` (the built-in OAuth 2.1 server, token storage, PKCE, rate
  limiting).
- `pkg/middleware` (the protocol middleware chain: auth, authz, the search-first
  gate, audit, enrichment).
- `pkg/persona` (the authorization model).
- The transports or the HTTP composition root (`internal/httpserver`,
  `cmd/mcp-data-platform/main.go`), or any new inbound surface.
- `pkg/platform/fieldcrypt`, `pkg/ratelimit`, or `pkg/connoauth` (at-rest
  encryption, rate limiting, outbound OAuth).

When updating, re-verify each affected citation against the current source and
bump the reviewed-at version at the top of this document.
