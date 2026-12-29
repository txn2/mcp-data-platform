# API Catalogs

OpenAPI specs describe **the API**, not the credential pointed at it. An organization with a Salesforce sandbox and a Salesforce production org has two connections, one set of credentials each, but both talk to the same sObjects, query, and bulk-job endpoints. Pasting the same documentation into both connection records is duplication that drifts.

An **API catalog** is a versioned, globally-owned bundle of component OpenAPI 3.x specs. Each `(name, version)` pair is its own catalog row. Connections of kind `api` reference one catalog by id via `config.catalog_id`; the toolkit resolves connection, catalog, and specs at runtime and exposes the merged operation index through `api_discover`.

To read what a catalog exposes without opening the spec text, use the [operation browser](../portal/apis.md).

## What's in a catalog

A catalog has:

- **id**: operator-chosen slug (lowercase alphanumeric + hyphens, 1 to 100 chars). Immutable after creation. Referenced by `connection_instances.config.catalog_id`.
- **name**: vendor/product slug, e.g. `salesforce-rest`. Free-text.
- **version**: optional free-text label, e.g. `2024-10`. Two catalogs may share a name but their `(name, version)` pair must be unique.
- **display_name**: operator-facing label in the portal.
- **description**: optional operator notes.
- A list of **component specs**, each with:
  - **spec_name**: slug surfaced to the model in `OperationSummary.spec` to disambiguate operations across components.
  - **content**: the document the operator supplied, in the format `spec_format` names.
  - **spec_format**: `openapi` (the default), `wsdl` or `graphql` — what `content` is, which is a different question from how it arrived. A WSDL is converted to OpenAPI at save time and the conversion kept beside the operator's document. A GraphQL schema is SDL and is converted to nothing: it is served to `kind: graphql` connections referencing this catalog, not to the HTTP API gateway, which skips it. A Swagger 2.0 document (`swagger: "2.0"`, JSON or YAML, which swaggo/swag and many older generators emit) is accepted as `openapi`: it is kept as `content` and converted to OpenAPI 3 on every save and refresh, so no converted copy has to be maintained. The spec reports `converted_from: "swagger 2.0"` and its row in the portal is badged **Swagger 2.0**. Its `basePath` becomes the converted document's server path, which the gateway prefixes operations with when the spec's `base_path` is empty (#2005).
  - **source_kind**: `inline`, `upload`, `url`, or `embedded`. `embedded` is reserved for the built-in `platform-admin` catalog, whose content comes from the OpenAPI document embedded in the binary (see [Self-Configuration](self-configuration.md)); operators cannot create `embedded` specs through the admin API.
  - **source_url / etag / last_fetched_at**: populated when `source_kind` is `url`. The values of the address's query are masked in every answer; the masked address sent back unchanged keeps the stored one, and another address with a masked value is refused.
  - **base_path**: optional operator override for the URL path segment prepended to every operation in the spec. Empty derives the prefix from the spec's `servers[0].url`. `"/"` is the root and adds no prefix: operations are joined to it with one slash, never `//` (#3013). A PUT whose body has no `source_kind`, `content` or `source_url` changes only the `base_path`, `title` and `description` it names on an existing spec and keeps its document and operations, so a wrong `base_path` is corrected without sending the spec again; a field the body leaves out is unchanged, and `""` clears it. See [Base paths and shared specs](#base-paths-and-shared-specs) for how the prefix interacts with each connection's `base_url`.
  - **title / description**: optional operator overrides for the per-spec summary shown at `api_discover`'s specs level. Empty derives them from the spec's `info.title` / `info.description`. Validated on write: trimmed, no embedded CR/LF/NUL, capped at 200 / 2000 characters.

Multiple connections can reference the same catalog. Editing a spec inside a catalog fans out to every referencing connection: the toolkit rebuilds each connection's parsed-doc state in place so `api_discover` reflects the new content without a process restart. A `kind: graphql` connection on the catalog re-reads the schema in the same fan-out.

### A GraphQL schema as a catalogued spec

A catalog holding a spec whose `spec_format` is `graphql` is the schema every `kind: graphql` connection referencing that catalog answers with, instead of introspecting its own endpoint (#1745). What that buys is what a catalog already gives an OpenAPI endpoint:

- **A schema registered from a URL.** An SDL published at a stable address — a schema registry, a build artifact, a `schema.graphql` in a repository — is fetched and refreshed on its `etag` through the same path an OpenAPI document uses. An endpoint that disables introspection no longer has to be re-pasted by hand on every upstream change.
- **One schema serving several connections.** A read-only and a read-write connection against one endpoint, or prod and sandbox, reference one catalog, so the schema is stored, hashed and embedded once rather than once each. Operation embeddings are keyed on `(catalog_id, spec_name, operation_id)` like every other catalogued operation's.
- **A schema that is an inventoried object.** It is listed, versioned, browsed operation by operation and given embedding-job status beside every other spec, rather than being reachable only through the connection that owns it. The operations browser renders either format in one pane: the operation kind is the method and the dotted id the path, and where an OpenAPI operation shows parameters, a request body and per-status responses, a GraphQL one shows its arguments, the input types they reference, the shape it returns and a document that already calls it. `list_connections` reports a GraphQL connection's `catalog_id` and operation count the way it reports a REST one's.

The content must be SDL. An introspection result is refused with a message naming where SDL comes from — `graphql_export` writes it, as does a schema registry.

A catalog carries at most one GraphQL schema. A connection pointed at a catalog holding two is refused by name rather than served one chosen by map order.

A connection referencing a catalog never introspects, and its **Schema** part offers no upload: an upload would be replaced by the catalog on the next read, and would differ from what every other connection on the catalog serves. The platform refuses one for the same reason, naming the catalog to edit instead. Clearing `catalog_id` returns the connection to reading its own endpoint.

## Base paths and shared specs

Every operation's full path is the spec's **base path** plus the operation's spec-relative path, and that full path is joined onto the connection's `base_url` at call time. The base path is resolved per connection, at registration:

1. The spec's `base_path` override, when the operator set one.
2. Otherwise, the path component of the spec's `servers[0].url` — host and scheme are ignored, because the connection's `base_url` is the operator's authoritative choice of host.

The resolved prefix is then dropped when the connection's own `base_url` path already ends with a path the spec declares, so a `base_url` pointed straight at the documented base does not get that base glued on twice.

When one curated spec backs several connections that speak the identical API — a Kansas and a Missouri deployment of the same ArcGIS feature server, a sandbox and a production tenant — declare **each** deployment under `servers`:

```yaml
servers:
  - url: https://kanplan.example.gov/adaptor/rest/services/AADT/FeatureServer
  - url: https://geo.example.gov/server/rest/services/Hosted/HPMS_MO/FeatureServer
```

Every entry is a candidate for the drop rule, so each connection resolves against the server that is its own. Declaring only the first deployment leaves the others with that first deployment's path prefixed onto their own `base_url`, which produces a path concatenating two deployments and an upstream 400 that says nothing about the cause. Two other shapes avoid the prefix entirely: omit `servers` from the shared spec, or set `base_path` per spec. `base_path` is authoritative and singular — when it is set, the spec's `servers` entries are not consulted.

`api_discover`'s specs level reports the resolved prefix for each spec as `base_path`, and `api_invoke_endpoint` reports the path an `operation_id` call resolved to as `resolved_path`. Between them the effective routing for a connection is readable without inspecting the spec.

## Use cases

- **Google Workspace** publishes Drive, Calendar, Gmail, and Admin SDK as separate API specs. Create one catalog `google-workspace-2024-10`, add each as a component spec (`drive`, `calendar`, `gmail`, `admin`), and point every Google Workspace connection at it.
- **Salesforce REST** is a single large spec, one component named `default`. The dev sandbox connection and the production connection both reference the same catalog.
- **A bumpy upstream**: when the vendor releases an incompatible schema change, clone the catalog to a new version (`salesforce-rest-2025-01`) and update the spec content. Move connections to the new catalog when ready; the old catalog remains for connections that haven't migrated.

## Managing catalogs in the portal

The **API catalogs** page is one of the administration pages, beside Connections. It lists every catalog with its version, its state, how many operations it has and which connections use it. **Not used** shows the ones no connection uses. The page of a catalog has its **Overview**, its **API descriptions** and the **Knowledge** of the vendor; its menu copies it to a new version, moves connections to another version, and deletes it (refused while a connection uses it).

![API catalogs](../images/screenshots/light/admin-admin-api-catalogs-light.webp#only-light)![API catalogs](../images/screenshots/dark/admin-admin-api-catalogs-dark.webp#only-dark)

**Add API** creates a catalog with its first API description.

![Adding an API](../images/screenshots/light/admin-admin-catalog-create-light.webp#only-light)![Adding an API](../images/screenshots/dark/admin-admin-catalog-create-dark.webp#only-dark)

On **API descriptions**, **Add API description** accepts one of three sources:

- **URL**: a public HTTPS URL. The server fetches it once as it is saved, keeps the ETag, and stores the content. **Check now** fetches it again later.
- **File**: a `.yaml`, `.yml` or `.json` file of up to 10 MB.
- **Text**: YAML or JSON, pasted.

The server checks the content as OpenAPI 3.x before it is saved; if it cannot be read, the form shows the reason.

![Adding an API description](../images/screenshots/light/admin-catalog-spec-modal-light.webp#only-light)![Adding an API description](../images/screenshots/dark/admin-catalog-spec-modal-dark.webp#only-dark)

URL-fetch enforces strict SSRF guards: HTTPS only, private/loopback/link-local/CGNAT IP ranges blocked (with a dial-time recheck to defeat DNS rebinding), 10 MB body cap, redirects refused. A public URL like `https://petstore3.swagger.io/api/v3/openapi.json` works; private-network URLs are rejected.

### What "validates as OpenAPI 3.x" means

Structural validation runs in full: the document must be parseable JSON or YAML, `openapi` must be `3.x`, `info.title`/`version` must be present, operation IDs must be unique within a spec, `$ref` targets must resolve inside the document, and parameter / request body / response shapes must be well-formed. Vendor specs that fail any of these are rejected with an inline message pointing at the offending path.

Three categories of strict-validation checks are intentionally relaxed, matching what production OpenAPI consumers (Swagger UI, Postman, Insomnia) accept:

1. **Example vs schema drift.** A property declared `type: object` may carry string examples like `"Blue"` or an ISO timestamp. Examples are documentation hints, not part of the wire contract.
2. **Regex patterns Go does not support.** Specs that use ECMA constructs like lookahead (`(?=...)`) parse instead of failing.
3. **Default-value drift.** Same documentation-only role as examples.

External `$ref` resolution stays disabled at the parser regardless of source (paste / upload / URL), so a malicious spec cannot trigger an SSRF at parse time by referencing a private-network URL.

## Wiring a connection to a catalog

Open the form of an API connection in the portal. **API catalog** finds every catalog; choose one and save. The form of a GraphQL connection has the same field, and leaving it empty is what makes the connection read its own endpoint. The model immediately sees the catalog's operations the next time it calls `api_discover` against that connection.

A connection with no catalog selected (or an empty `catalog_id`) still works — the model can call `api_invoke_endpoint` with an explicit method and path. It just won't have discovery or schema retrieval via `api_discover`, and search finds none of its operations. That state is said wherever the connection appears (#2271): `PUT /api/v1/admin/connection-instances/api/{name}` saves it and answers with `warnings` naming the fix, the Connections list says **No API description**, and the APIs page lists it as **no catalog** rather than as 0 operations.

Setting up an API is therefore two steps, which is what the route's description tells an agent configuring the platform through the admin API: create a catalog from the vendor's OpenAPI spec (or reuse one), then save the connection with `catalog_id` naming it. When no spec can be found, the agent says so to the person rather than reporting the setup as done.

The legacy `openapi_spec` JSONB key (inline-only, per-connection) is no longer read by the toolkit. The connection's page offers to make a catalog of it in one step (`POST /api/v1/admin/connection-instances/api/{name}/description-to-catalog`).

## Keeping specs current

Vendor APIs change: an operation is deprecated or removed, a parameter renamed, a response reshaped. A spec can be checked against its upstream on a schedule, the difference reported operation by operation, and what uses each operation named, so the automations to retest are known before one fails (#2469).

### Checking a spec's upstream

On a spec's page, **Edit…** sets **Check for changes** (never, daily, weekly or monthly; the admin API takes any duration from 1h to 2160h). One replica at a time checks the specs that are due, under an advisory lock, at most 20 a minute (#2483). The fetch is conditional: it sends the stored ETag as `If-None-Match`, and a 304 costs no parse. **Check now** runs the same check immediately.

When the fetched document differs, it is compared with the spec in use and a **change report** recorded: operations added and removed, operations whose parameters, request body or responses changed (each names the parts), operations newly marked `deprecated: true`, and a change to `info.version`. Operations are matched by `operationId`, or by `METHOD path` for one with none; schemas are compared through their `$ref`s. A change that moves no operation and no version (formatting, comments, a description) is applied with no report. Each list is cut at 500 operations, and the report says so.

A changed URL-sourced spec is applied: saved, its operations queued for embedding, and the connections that read the catalog reloaded on every replica, exactly as an edit is. With **Review before applying** it is held instead: the fetched document is stored beside the spec in use, `api_discover` and every connection keep reading the spec in use, and the change waits on the spec's page for **Apply change…** or **Dismiss…**. A newer held change replaces the waiting one. A GraphQL schema fetched from a URL is refreshed with no report, since a report reads OpenAPI operations.

### An uploaded or pasted spec's upstream

An uploaded or pasted spec may have a **Provider’s URL** (#2484). It is checked the same way, and the difference is recorded as **Reported**, but the spec in use is never replaced: it may have been edited or cut down on purpose, for example to fit the fetch limits. The first check compares the upstream with the spec itself; each later one compares it with the last copy read from it, so a report says what the vendor changed since. Changing the URL forgets the copy read from the old one.

### What uses an operation

Every report names, per operation, what uses it through the connections that reference the catalog (#2485): managed scripts whose saved source calls it with `api_invoke_endpoint` or `api_export` (read from the source, literal connection and operation only), scripts a run of which called it in the last 90 days (recorded from the audit pipeline, script, connection and operation only, never the call's arguments), the endpoints bound to either, and prompts whose text names the operation and the connection. The same list is **Used by** on the page of an operation, for administrators, and on an api connection's page.

### Upstream warnings

An upstream that publishes no spec, or publishes it late, still says when an operation is going away (#2486). Every answer an api connection receives to a call addressing a catalog operation is read for a `Deprecation` or `Sunset` header, and an operation that answered 2xx before and now answers 404 or 410 is recorded as **Removed**. Each warning is recorded once per connection, operation and kind, with when it was first and last seen and how often, and shown in an api connection's **Upstream warnings**. A warning is filed under the operation id or `METHOD template`, never the concrete path, which can carry a filled secret; only those two header values are kept. The two headers are also returned to the caller in `api_invoke_endpoint`'s headers.

### API change alerts

**Admin > Settings > API changes** (#2909, formerly **Change notifications** on the API Catalogs page), names who is told of a change report and a new upstream warning: personas, people and channels, the `recipients` object every alert takes ([Who an alert tells](notifications.md#who-an-alert-tells), the `api_changes` settings section); nobody by default. A person is told in their Inbox, and by email under their Alerts setting; a channel gets a post. What the section named before, its channels, was carried over on upgrade. A report lists the removed, changed, deprecated and added operations with what uses each. A warning is posted once, by whichever replica records it first. Neither carries a spec URL.

### Specs published on an internal network

A spec fetch reaches only public addresses over https. A deployment whose spec is published by an internal service lists its prefixes:

```yaml
apigateway:
  catalog_fetch:
    allow_private_cidrs: ["10.20.0.0/16"]
```

A host whose every address is inside a listed prefix may also be fetched over http; any other host is held to the usual rules. The list applies to adding a spec by URL, refresh and the scheduled check alike, and is read from the configuration file only. An entry that does not parse is logged and the whole list ignored. A range in [`egress.deny_cidrs`](configuration.md#refused-address-ranges) is refused although it is listed here (#3181).

## Vendor knowledge

A catalog can also import the knowledge pages and automations its API's vendor publishes, while one of its connections is trusted. See [Vendor knowledge for API catalogs](api-knowledge.md).

## REST API

The admin REST API matches the portal one-to-one. All routes require admin auth.

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/api/v1/admin/api-catalogs` | List catalogs (with spec_count and ref_count) |
| `GET` | `/api/v1/admin/api-catalogs/list` | List catalogs a page at a time, with search and sort, each with its state and the connections that use it |
| `POST` | `/api/v1/admin/api-catalogs` | Create catalog header |
| `POST` | `/api/v1/admin/api-catalogs/add` | Add a catalog with its first description, or nothing when either is refused |
| `POST` | `/api/v1/admin/api-catalogs/read-description` | Read a description from an address, a file or a text without saving it |
| `GET` | `/api/v1/admin/api-catalogs/name-available` | Whether a catalog can have a name, version and ID |
| `GET` | `/api/v1/admin/api-catalogs/{id}` | Catalog detail |
| `GET` | `/api/v1/admin/api-catalogs/{id}/detail` | A catalog with its descriptions, their states, the connections that use it and its other versions |
| `PUT` | `/api/v1/admin/api-catalogs/{id}` | Partial update (name, version, display_name, description) |
| `PATCH` | `/api/v1/admin/api-catalogs/{id}` | Change the name, version or description; with `If-Match`, 409 when somebody changed it since |
| `DELETE` | `/api/v1/admin/api-catalogs/{id}` | Delete catalog (refused if referenced by any connection) |
| `POST` | `/api/v1/admin/api-catalogs/{id}/clone` | Clone catalog and all specs to a new id/version |
| `POST` | `/api/v1/admin/api-catalogs/{id}/copy` | Copy the catalog to a new version; connections stay where they are |
| `GET` | `/api/v1/admin/api-catalogs/{id}/missing-in/{other}` | The operations another catalog does not have, with what uses them |
| `POST` | `/api/v1/admin/api-catalogs/{id}/move-connections` | Move connections to another catalog |
| `GET` | `/api/v1/admin/api-catalogs/{id}/specs` | List component specs (metadata only) |
| `POST` | `/api/v1/admin/api-catalogs/{id}/specs` | Add a description |
| `GET` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}` | Get one spec with content |
| `GET` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}/operations` | List the operations a spec exposes, in either format |
| `GET` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}/operations/{operationId}` | One operation's parameters, body and responses; for a GraphQL spec, its arguments, input types, return shape and a document that calls it |
| `PUT` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}` | Upsert spec (inline or URL source) |
| `PATCH` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}` | Change a description's settings and leave its text; takes `If-Match` |
| `POST` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}/replace` | Put another text in use and keep the settings; takes `If-Match` |
| `GET` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}/used-by` | What uses the operations of a description |
| `PUT` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}/upload` | Multipart upload of a spec file |
| `POST` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}/refresh` | Check the spec's upstream now: apply, hold or report what changed |
| `GET` `PUT` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}/watch` | How the spec is kept current: refresh_interval, hold_changes, upstream_url |
| `GET` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}/changes` | The spec's change reports, newest first |
| `GET` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}/changes/{change}` | One change report |
| `POST` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}/changes/{change}/apply` | Put a held change in use |
| `POST` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}/changes/{change}/discard` | Drop a held change |
| `GET` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}/operations/{operationId}/used-by` | What uses an operation |
| `GET` | `/api/v1/admin/connection-instances/api/{name}/used-by` | What uses each of an api connection's operations |
| `GET` | `/api/v1/admin/connection-instances/api/{name}/warnings` | An api connection's upstream warnings |
| `GET` `PUT` | `/api/v1/admin/settings/api-changes` | The channels change reports and warnings are posted to |
| `POST` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}/reembed` | Recompute and persist per-operation embeddings for the spec |
| `DELETE` | `/api/v1/admin/api-catalogs/{id}/specs/{spec}` | Delete one spec |

## Persisted operation embeddings

Semantic and hybrid ranking on `api_discover` need a vector per operation. The toolkit stores these in PostgreSQL (`api_catalog_operation_embeddings`, migration 000044) keyed on `(catalog_id, spec_name, operation_id)` with a 768-dimensional `pgvector` column. Embeddings persist across pod restarts and are shared by every connection that mounts the same catalog, including a `kind: graphql` connection reading a catalogued schema — its item ids are the dotted operation ids the namespace descent produces, which is what such a connection ranks by.

A search of API or GraphQL operations embeds its query once and ranks every connection with that vector, in a fixed order, so two equal searches give the same operations in the same order (#3684). A connection that could not be ranked by meaning is ranked by words, and the log says how many were.

### Embedding job queue

Embedding work runs through a Postgres-backed job queue. As of migration 000051 this is the shared, source-kind-agnostic `index_jobs` queue (`pkg/indexjobs`); api-catalog work uses it with `source_kind = 'api_catalog'` and a `source_id` that packs `(catalog_id, spec_name)`. (The earlier per-toolkit `api_catalog_embedding_jobs` table, migration 000045, is dropped by migration 000052 — its job rows were transient and the reconciler rebuilds any pending work on the next boot.) Spec writes enqueue a job atomically with the spec row; worker goroutines across every running pod race for the next job via `SELECT ... FOR UPDATE SKIP LOCKED`, take a time-bounded lease, compute embeddings off the request path, and write vectors. The model is the standard pattern Postgres has supported since 9.5: idempotent producers, multi-replica safe workers, exponential backoff on retry.

The admin contract is unchanged: the `/api/v1/admin/api-catalogs/{id}/embedding-status`, `embedding-health`, and `embedding-jobs` endpoints return the same shapes, now backed by a join of `index_jobs` (filtered to `source_kind = 'api_catalog'`) against the api-catalog tables. The api-catalog **vector** table (`api_catalog_operation_embeddings`) is untouched and keeps its `ON DELETE CASCADE` to `api_catalog_specs`.

Four components run alongside the admin server:

- **Producer** — every spec write (`upsert`, `upload`, `refresh`, `clone`) and the manual-retry admin action insert a row into `index_jobs`. A partial unique index on `(source_kind, source_id) WHERE status IN ('pending','running')` makes duplicate enqueues a no-op, so a spec edited twice in quick succession does not stack redundant work.
- **Worker** claims one job per iteration, looks up the source kind's `Source`+`Sink` in the registry, loads the unit's items, runs the embedding provider, persists vectors, marks the job succeeded. Lease default is 10 minutes; a pod that crashes mid-embed leaves its row in status=running and the reaper recovers it. Each pod runs `apigateway.embed_jobs.workers` goroutines (default 1) that share the queue; the SKIP LOCKED predicate plus the lease guarantee mean two goroutines (in the same pod or across pods) never pick the same job. During a long embed the worker publishes `items_done` at every chunk boundary so the catalog status endpoint can render incremental progress before the final atomic upsert commits `embedding_count`.
- **Reaper** — sweeps every 30 seconds: any row in status=running with `lease_expires_at <= NOW()` flips back to pending. Multiple pods, fast lease recovery.
- **Reconciler** — periodic gap detector. Walks every registered kind's `Sink.FindGaps`; for api-catalog that compares `api_catalog_specs.operation_count` (set at write time) against the actual count of rows in `api_catalog_operation_embeddings` and enqueues jobs for any spec where they disagree. Runs once on pod boot and every 5 minutes thereafter. This is the convergence backstop: a spec written before an embedder was configured, vectors lost to a partial restore, or any other gap is filled in without operator action. The kinds with the fewest gaps are queued first, so a kind with a long backlog (every recorded call, when an embedder is first configured) does not hold up the others. A sweep that runs out of time leaves the rest to the next one and logs one line for each kind, with how many it left.

A job that succeeds reloads the connections mounting its catalog on the replica that ran it and announces the reload over the reload bus, so every replica's in-memory vectors pick up the new rows rather than only that replica's (#2276).

Failure handling: retryable provider errors back off exponentially (5s, 10s, 20s, 40s, 80s) up to 5 attempts. After that the job moves to `failed` with the last error message on the row; **Admin > Dashboard > Indexing** lists it under **Not indexed** with the reason, where an administrator tries it again. Notification of newly enqueued work flows over `LISTEN/NOTIFY` on the `index_jobs` channel; workers also poll at 30s intervals as a backstop for missed notifications.

### Operator view

![Dashboard: the Indexing tab](../images/screenshots/light/admin-admin-audit-indexing-light.webp#only-light)![Dashboard: the Indexing tab](../images/screenshots/dark/admin-admin-audit-indexing-dark.webp#only-dark)

**Admin > Dashboard > Indexing** is the cross-kind view of the same queue,
covering every consumer of `index_jobs` rather than one catalog: what is being
indexed now, what could not be and why, and the runs of the last days. The page of
the API catalogs says when search by meaning is not set up.

The `/api/v1/admin/api-catalogs/{id}/embedding-health` and `/api/v1/admin/api-catalogs/{id}/embedding-status` endpoints expose the same data for programmatic consumers. Polling them every 5 seconds is sufficient; the worker is the source of truth.

### What the queue replaces

Earlier revisions of this toolkit ran the embedding pass synchronously inside the admin spec-write HTTP handler. That design had three production-grade problems the queue fixes:

1. A slow embedding provider (Ollama at ~200ms/op, a 300-op spec is 60 seconds) timed out at ingress before the embed completed; the operator saw a failed request but the server-side work may have committed or rolled back, with no way to tell.
2. A pod restart mid-embed lost progress because there was no checkpoint. The operator had to click "Re-embed" again, which then raced N other operators doing the same on other specs.
3. Multiple operators or multiple replicas racing to embed the same catalog blocked each other on the embedding provider's per-host concurrency, multiplying the latency for every involved operator.

The queue model collapses all three to a single design: enqueue is fast and synchronous, work is async and observable, retries are automatic, multi-replica is free.

## WebDAV operations (`x-webdav-method`)

WebDAV verbs (`PROPFIND`, `REPORT`, `MKCOL`, `MOVE`, `COPY`) are not representable as OpenAPI `PathItem` methods, which are limited to `GET`, `POST`, `PUT`, `DELETE`, `PATCH`, and `HEAD`. To document a WebDAV operation, declare it under an unused carrier method sharing the same path and add an `x-webdav-method` extension naming the real verb. A caller then invokes with the real verb via `api_invoke_endpoint` (e.g. `method: PROPFIND`), which the gateway forwards upstream unchanged.

```yaml
paths:
  /remote.php/dav/files/{username}/{path}:
    get:    { operationId: webdav-download-file, ... }   # real GET, no extension
    put:    { operationId: webdav-upload-file, ... }     # real PUT, no extension
    delete: { operationId: webdav-delete, ... }          # real DELETE, no extension
    post:                                                # POST carries PROPFIND
      operationId: webdav-propfind
      x-webdav-method: PROPFIND
    patch:                                               # PATCH carries MKCOL
      operationId: webdav-mkcol
      x-webdav-method: MKCOL
    head:                                                # HEAD carries MOVE and COPY
      operationId: webdav-move-copy
      x-webdav-method: MOVE or COPY
```

The `x-webdav-method` value is free text: a single verb (`PROPFIND`) or several in one string (`MOVE or COPY`); any recognized WebDAV verb token is honored, and a YAML/JSON sequence (`[MOVE, COPY]`) works too. `GET`, `PUT`, and `DELETE` WebDAV operations use their own standard method and need no extension.

Two things resolve WebDAV requests against these operations: the inbound-metrics `operation_id` label (so REST-shim WebDAV traffic is attributed to `webdav-propfind` rather than `unknown`) and invoke-time `Content-Type` negotiation. Both honor the `x-webdav-method` carrier mapping and match a slash-bearing subpath against the trailing `{path}` variable, so a nested resource path (`.../{username}/reports/2026/report.pdf`) resolves the same as a single-segment one. A path genuinely absent from the catalog still resolves to `unknown`; nested matching applies only to WebDAV-flavored path items.

## Model-facing surface

From the model's perspective, catalogs are invisible. Two tools see them through the connection:

- `api_discover` walks the catalog at the depth its arguments select. A bare call on a catalog that bundles more than one component spec returns one summary per spec: `name`, `title`, `description`, `operation_count`, and `base_path`, so the model browses the sections (e.g. `drive`, `calendar`, `gmail`) before asking for one section's operations, and never pulls every operation across every section in one oversized response. A call with `spec`, `query`, or both returns one `OperationSummary` per matching operation; each carries a `spec` field set to the component spec name (e.g. `constituent`, `gift`) so the model can tell which spec defined the operation when names collide. A bare call on a single-spec catalog lists operations directly. A call with `operation_id` returns parameters, request body, and per-status response schemas for that operation, stripping `security`, `securitySchemes`, `servers`, and auth-vendor extensions (`x-amazon-*`, `x-google-*`, `x-azure-*`, `x-apigateway-*`) — the connection is pre-authenticated and the model has no business choosing auth. When an `operation_id` is defined by more than one component spec, the refusal names the candidate specs; the model retries with `spec` set. A connection with no catalog returns a note pointing at direct `api_invoke_endpoint`.
- `api_invoke_endpoint` takes an `operation_id` (with `spec` for a collision) or explicit `method` + `path` — the catalog only feeds discovery and id resolution.

Per-call response size is capped at ~50 KB after marshal; deeper schemas truncate with a `note` field explaining the cap. The model can always fall back to `api_invoke_endpoint` to probe shape directly.
