# GraphQL Toolkit

The GraphQL toolkit (`kind: graphql`) reaches a GraphQL endpoint through the platform's auth, persona, audit and export pipeline. It is the third gateway kind, alongside the MCP [Gateway Toolkit](gateway.md) and the [API Gateway Toolkit](api-gateway.md).

It is a kind of its own rather than a shape of API connection because a GraphQL endpoint is one URL that everything is POSTed to. There is no route to authorize, no path to rank, and a failure arrives as an `errors` array inside an HTTP 200. What the kind adds on top of the shared upstream transport is a schema it keeps by introspection, an index of the operations that schema exposes, validation of the document before it is sent, and an operation-level policy that reduces a document to the fields it actually selects.

Three tools serve every connection: `graphql_discover` finds an operation and renders a document that runs it, `graphql_query` executes one, and `graphql_export` streams one into a portal asset. No tool is generated per operation, so a schema with a thousand fields does not inflate the tool catalog.

## Registering a connection

Register the upstream as a connection of kind `graphql`, in the portal under **Admin > Connections** or through `PUT /api/v1/admin/connection-instances/graphql/{name}`. In YAML:

```yaml
toolkits:
  graphql:
    enabled: true
    instances:
      metadata:
        endpoint_url: "https://metadata.example.com/api/graphql"
        auth_mode: bearer
        credential: "${METADATA_API_TOKEN}"
        description: "The metadata service's GraphQL API."
        schema_validation: strict
        max_query_depth: 15
        namespace_depth: 3
        read_only: false
```

| Key | Meaning |
| --- | --- |
| `endpoint_url` | The full URL documents are POSTed to. Required. Unlike an HTTP API's `base_url` this is the whole address: a GraphQL endpoint has exactly one |
| `description` | Human-readable description, surfaced by `list_connections` and the admin UI. Empty falls back to the endpoint |
| `auth_mode` and its credentials | The shared upstream authentication modes: `none`, `bearer`, `api_key`, `basic`, `signed_jwt`, `hmac`, `aws_sigv4`, `session_login`, `oauth`, `mtls`. Same keys, same behavior and same at-rest encryption as the API gateway's. `aws_sigv4` with `aws_service: appsync` is for AWS AppSync; see [AWS Signature Version 4](api-gateway.md#aws-signature-version-4). `signed_jwt` is what a Sage X3 connected application needs; see [Signed JWT upstreams](signed-jwt-auth.md). `oauth` takes the `client_credentials`, `authorization_code`, `jwt_bearer` and `password` grants; see [OAuth JWT bearer grant](api-gateway.md#oauth-jwt-bearer-grant-rfc-7523) and [OAuth password grant](api-gateway.md#oauth-password-grant-legacy-upstreams) |
| `static_headers` | Headers attached to every outbound request. This is where an upstream's tenant or folder routing goes, and where a `User-Agent` other than the platform's default `mcp-data-platform/<version>` is pinned. Operator-owned; the model never sets or overrides them |
| `connect_timeout`, `call_timeout` | Dial and per-call bounds. Default 10s and 60s |
| `max_concurrent_calls` | How many calls the endpoint takes at once, across every replica; a call over it waits for a slot. Unset or 0 is unlimited, at most 32. See [Upstreams that take one call at a time](#upstreams-that-take-one-call-at-a-time) |
| `max_response_bytes` | Upstream read cap: the most the platform reads of one response. An answer past it is refused, naming the cap and `graphql_export`. Default 10 MiB |
| `mtls_client_cert_pem`, `mtls_client_key_pem`, `tls_ca_bundle_pem` | The connection's TLS material, as on an `api` connection |
| `identity_passthrough` | Forwards the acting caller's inbound bearer token instead of this connection's credential |
| `trace_propagation` | Whether every request carries the W3C `traceparent` and `tracestate` headers so the upstream's telemetry joins the caller's trace. Default `true`; `false` for an upstream that rejects unknown headers. See [Trace propagation](api-gateway.md#trace-propagation) |
| `schema_validation` | `strict` (default) or `warn`. See [Schema validation](#schema-validation) |
| `max_query_depth` | Deepest selection a document may have. Default 15 |
| `namespace_depth` | How many segments a dotted operation id may have. Default 3. See [Namespace descent](#namespace-descent) |
| `read_only` | Refuses every mutation document on this connection, for every persona |

A connection is saved with at most 1,000 for `max_query_depth`, 10 for `namespace_depth`, 1 hour for `connect_timeout` and `call_timeout`, and 2 GB (2147483648) for `max_response_bytes`. More is refused with the setting and its limit. A larger value that an earlier version stored goes on working, can be saved again as it is, and is shown as over the limit on the connection's page. Once it is lowered and saved, it cannot be raised above the limit again. A connection in the configuration file is not held to these limits.

The credential, header, timeout, response-cap and TLS keys are read by `internal/upstreamauth`, the same code the API gateway reads them with, so an operator who has configured one kind has configured the other.

## The schema

The platform keeps each connection's schema and serves discovery from it rather than from the endpoint.

**On register and on reconcile** the toolkit runs the canonical introspection query through the connection's own credential, converts the result to schema definition language, and stores it compressed with its SHA-256 hash and the time it was read. The hash is what the operation index and its embeddings are keyed on: a re-read that produces the same schema leaves both alone.

**A connection may take its schema from a catalog instead**, by naming one in `catalog_id` — the same field, the same catalogs and the same dropdown an `api` connection uses. Such a connection never introspects: the schema is the SDL the catalog holds, which is refreshed at the catalog from a URL on its `etag` like any other spec and shared by every connection referencing it. `source` reports `catalog` beside the hash and the time it was read, so `graphql_discover` still says which version answered and where it came from, and the re-read button re-reads the catalog. Operation embeddings are then the catalog's, keyed on `(catalog_id, spec_name, operation_id)`, so two connections against one endpoint embed the schema once. An upload onto such a connection is refused, naming the catalog to edit instead: it would be replaced on the next read and would differ from what every other connection on the catalog serves. See [API Catalogs](api-catalogs.md#a-graphql-schema-as-a-catalogued-spec).

**A schema is checked before it is used.** `POST /api/v1/admin/connection-instances/graphql/{name}/schema/check` takes a schema and answers what is new, changed and gone against the one in use, and which automations use an operation that goes. An upload is refused with `409` when somebody else changed the schema since the check. Who uploaded a schema is kept with it.

**A read that fails keeps the schema the connection holds** and reports the failure beside it: `error` is filled, `schema_hash` and `operation_count` are unchanged, whatever the schema's source. A configuration save is a change to the connection, not a deletion followed by a registration, so the stored schema is kept through it; deleting the connection is what drops the schema. When the re-read fails, the connection loads what the store holds, which on a multi-replica deployment may be a schema another replica read or was handed.

**The store is the source of truth across replicas.** The replica that takes a save serves the connection once its read is over and stores what the read found before the save returns. Every other replica answers from the store from that moment, without waiting for the save's announcement on the reload bus:

- A request for a connection a replica does not hold yet reads the connection's saved configuration and its stored schema, and serves it. A connection the store no longer holds is not served.
- A request that uses a connection's schema (`graphql_discover`, `graphql_query`, `graphql_export`, the schema route, a re-read) first reads the stored schema's version: its hash, when it was read, and the refusal recorded beside it. When that differs from what the replica holds, the replica installs the stored schema before answering. The schema itself is read only then.
- The announcement of a saved connection installs it the same way, from the store, and reads the endpoint only when the store holds no schema for it. What such a read finds is served on that replica and not stored.
- A request answers from the connection it brought up to the stored version (#2704). When an announcement replaces the connection between the request finding it and reading the stored version, the request takes the replacement and brings that one up to date instead, so an upload made while the announcement was being applied is what the request reports and discovers from.

Two replicas therefore answer one schema state for one connection from the moment a save, an upload or a re-read returns, and a replica whose own read fails serves what the store holds rather than nothing.

**A call made while a replica is still reading a connection's first schema waits for it** (#2707). A replica takes script runs before its startup read of each connection's schema has finished, so a scheduled run firing in those seconds would otherwise fail on a condition that clears by itself. `graphql_discover`, `graphql_query` and `graphql_export` on a connection that holds no schema and records no failed read wait up to 30 seconds, within the call's own deadline, looking at the store as they wait, and are served by the schema the read installs. A read still in flight after that answers with the `upstream_unavailable` code, which a script's run records as the upstream's failure (`cause: upstream`, retryable), not the script's. A connection whose read failed answers at once with the cause it recorded.

**A refused read is kept with the schema it is reported beside** (`read_error` on `graphql_connection_schemas`, migration 000144). The re-read route runs on one replica, so its refusal is written to the stored row and announced like a stored schema: every replica reports the same `error`, and so does a replica that restarts afterwards. A read or an upload that installs a schema clears it. A connection the platform holds no schema for has no row to write to; each replica reads such a connection's endpoint when it starts and reports its own answer.

**Admin > Connections** shows what the platform holds for a graphql connection — how many operations, whether it was introspected, uploaded or taken from a catalog, when, and the hash — with **Reload schema**. `GET /api/v1/admin/connection-instances/graphql/{name}/schema` reports the same state, and `POST .../refresh-schema` performs the read and answers with the state it left: a re-read the endpoint refuses is a 200 with `error` filled, the same shape the read route answers, and only a pasted schema that does not parse is a 400. The refusal is not a 5xx because a CDN in front of a deployment replaces the body of an origin 502, and the button would have shown a status code in place of the upstream's sentence. A connection whose last read failed shows the schema it is still serving with the refusal beside it; only a connection the platform holds no schema for says so. See [the schema of a connection](../portal/admin-connections.md#graphql-connections-the-schema).

**An endpoint that disables introspection** is a named error on the connection, not a silent empty index: `graphql_discover` refuses and quotes what the upstream said, and `graphql_query` refuses a document for the same reason, since without an operation index there is nothing to reduce the document to and authorize it under. For that case an operator supplies the schema themselves — point the connection at a catalog holding it, paste it into the same panel, or POST it as the body of `refresh-schema`. The catalog is the one of those three that refreshes itself and serves more than one connection. Both SDL and a saved introspection result are accepted, in either the full GraphQL response shape or the `__schema` object alone. An upload that does not parse is refused as the operator's input and leaves the connection as it was.

**An endpoint behind a web application firewall** may answer the introspection with HTTP 403 and an HTML block page, which says nothing about the request. The platform sends every request as `User-Agent: mcp-data-platform/<version>` rather than Go's default, which is the value such a rule most often refuses; when a 403 HTML page comes back anyway, the error recorded on the connection names the User-Agent the request carried and the key that changes it, `static_headers: {"User-Agent": "<value>"}`. The pinned value is then what every query and every page of a walk on that connection presents.

The introspection query the platform sends is at the compatibility level every GraphQL server implements: no `isRepeatable` on directives, no `specifiedByURL` on scalars, no `includeDeprecated` argument on `args`. The cost of that floor is that directive repeatability is not recorded, so a document repeating a custom directive on one element is refused under strict validation; such a document passes under `warn`.

### Namespace descent

An operation is a field on the query or mutation root, or a field reached by descending through fields that are namespaces rather than work.

The walk descends through a field when it takes no arguments and returns a singular object type that is not a Relay connection. Everything else is terminal and becomes an operation, with one exception: a field that takes no arguments and yields only scalar data is a column of its parent's record rather than a unit of work, so the object holding it is emitted instead. `namespace_depth` caps how many segments a dotted id may have.

A flat schema therefore indexes its root fields:

```
query:searchAcrossEntities
query:dataset
mutation:updateDescription
```

A namespaced one — a package, an entity, then a verb — indexes the verbs:

```
query:masterData.product.query
query:masterData.product.read
mutation:sales.salesOrder.create
```

A Relay connection is recognized by its shape (an `edges` or a `pageInfo` field) rather than by its name, so a schema that names an entity's namespace `<Entity>_Connection` while giving it verb fields is descended into, and one that returns real `edges` is where the walk stops.

## Discovering an operation

`graphql_discover` takes a `connection` and answers at one of two depths. Every response carries `level`, `schema_hash` and `schema_fetched_at`, so a caller comparing two answers can see whether the schema moved underneath them.

- **Operations** (`level: operations`): a call with or without `query` returns the matching operations (`operation_id`, `kind`, `path`, `summary`, `return_type`, `arguments`). `kind` is `QUERY` or `MUTATION` and `path` is the dotted id with dots as slashes — the two coordinates a persona rule names.

  A ranked row carries `score` and `lexical_match`, and the result carries `matched_lexical` and `shown_semantic`: how many operations contain every token of the query, and how many followed them as neighbors by intent. Ranking is `hybrid` by default once the connection's schema has been indexed, `lexical` otherwise, and a mode that fell back says why in `note`. The relevance arithmetic is the platform's own, shared with the API gateway.

- **Operation** (`level: operation`): a call with `operation_id` returns that operation's arguments with their types, descriptions and defaults; the input-object types those arguments reference, expanded; the return type's field tree; and a **skeleton document with a variables stub**.

The skeleton is the load-bearing part. It already carries the selection set the operation needs, including the `edges { node { ... } }` shape of a paged connection, and it validates against the connection's stored schema, so the first `graphql_query` call is a real call rather than a round of validation errors:

```graphql
query masterDataProductQuery($first: Int, $after: String, $filter: String) {
  masterData {
    product {
      query(first: $first, after: $after, filter: $filter) {
        edges {
          node {
            _id
            name
          }
        }
        pageInfo {
          hasNextPage
          endCursor
        }
      }
    }
  }
}
```

Every argument is declared as a variable, and the stub carries the required ones. A variable the document declares but the stub omits is absent from the call, which is what leaves the schema's own default in force; a caller adds an optional argument by adding its key.

Operations the persona's route rules deny are absent from the list and reported as not found at the operation level.

## Running a document

`graphql_query` takes the `connection`, the `query` document, its `variables`, and `operation_name` when the document defines more than one operation.

`variables` accepts a JSON object (`{"first": 10}`) or a string holding that object's JSON (`"{\"first\": 10}"`). Both forms reach the same request: a client that stringifies structured arguments sends the second, and refusing it would make the tool work for some clients and not others.

Before anything is sent, the document is parsed, the operation to run is resolved, and it is checked. Refused without a call: a subscription; a `__schema` or `__type` selection (the platform serves the schema through `graphql_discover`); a document deeper than `max_query_depth`; a multi-operation document with no `operation_name`; a document the persona's rules deny; and, under strict validation, one the stored schema does not admit.

### Schema validation

`schema_validation: strict` (the default) refuses a document naming a field the connection's schema does not have, and the refusal names the connection and when its schema was read — which is what makes schema drift diagnose itself rather than present as an upstream error. `warn` sends the document anyway and reports the violations in `validation_warnings` alongside the answer, for a deployment whose endpoint has moved ahead of the stored schema.

### Failures arrive in the body

A GraphQL endpoint reports almost every failure as an HTTP 200 carrying an `errors` array. The result reports `upstream_error: true` for a non-2xx *or* a 200 with errors, and that is what the platform's audit, call catalog and outbound metrics classify the call on. The `errors` array is passed through unchanged — its messages, paths and `extensions` are the upstream's own words and the only diagnosis a caller gets — and any partial `data` is preserved beside it.

A failure that carries no `errors` array (a `429`, `502` or `503`, a proxy's error page, an answer that is not GraphQL at all) used to read as `errors` absent and nothing else, so every such failure looked the same. The result now carries the start of the endpoint's answer in `upstream_body` (at most 2 KiB, with the stored secrets the connection filled into the request redacted), beside `status`, whenever the status is not 2xx or the answer is not a GraphQL response. It also says whether the same document is expected to get past the endpoint later, by the rules `api_invoke_endpoint` uses with the operation kind standing in for the method: `upstream_retryable: true` on a `429` to any document and on a `502`, `503` or `504` to a query, never on such a failure of a mutation, which may have done part of its work, with `retry_after_seconds` from the endpoint's `Retry-After`. A managed script's host waits on it and sends the document again, as it does for `api_invoke_endpoint`.

A send the endpoint never answered (the connection refused or reset, a TLS failure, the deadline passing first) is a failed call whose result is structured rather than a bare message: `transport_error` names the failure, `upstream_error` is true, and `error.code` is `upstream_unavailable` with category `upstream`, which a caller and a script's host read as the upstream being unavailable.

`timeout_seconds` may lower the connection's `call_timeout` but never raise it. A value above it is replaced by it, and the result now says so on success and failure alike: `timeout_applied_seconds`, `timeout_capped_by: "connection call_timeout"` and `timeout_requested_seconds`. A send that runs out of time names its limit: `timed out after 120s (the connection's call_timeout; timeout_seconds 240 was capped)`. `graphql_export` reports its own cap the same way, `timeout_capped_by: "export max_timeout"`, when its `timeout_seconds` is above `portal.export.max_timeout`.

A call whose result says `upstream_error: true` is a failed call everywhere the platform records it, as an `api_invoke_endpoint` whose upstream answered a 4xx is. Its audit row and its call record carry `success: false` and an `error_message` naming the first upstream error (and how many followed it), so the record's outcome is `failed` and `fetch mcp:call:<id>` says so. The outbound metric records the same verdict, `status_category="upstream_err"` under `http_status_class="2xx"`, because for this kind the status line is not where the answer is. `graphql_export` is held to the same rule: the export lands, carrying the errors as sent, and reports `status` and `upstream_error` beside the asset.

### Results too large to read

A model client's result is held to the platform's context budget, `tools.result_budget` (see [Tool result context budget](configuration.md#tool-result-context-budget)). A result past it is re-encoded compactly first. One still past it has the list in its `data` cut on whole items: the one array the answer carries, found through objects that each carry one object, as a connection's `edges` are (`datasets.edges`). What is shown stays valid JSON, with the rest of the connection object (`pageInfo`) intact; the result sets `data_truncated`, reports `data_bytes` and `data_items: {path, shown, total}`, and carries `export_arguments`: the `graphql_export` call that writes the same result to a portal asset. To read the items after the ones shown, ask for them with the list's own paging arguments in the query. An answer with no list to cut, or whose first item alone is past the budget, has its `data` withheld whole, since a JSON document cut in half cannot be parsed, with `data_truncated` and the same `export_arguments`. A managed script's call is never held to the budget and receives the answer whole.

An answer larger than the connection's `max_response_bytes` is refused for every caller, naming the cap and `graphql_export`: a document cut at the read cap cannot be parsed, so it is not returned as though the call had answered.

### Paging

Pass `paginate` to walk a paged connection inside one call and receive one page's shape holding every row.

```json
{
  "connection": "erp",
  "query": "query P($after: String) { masterData { product { query(after: $after) { edges { node { _id name } } pageInfo { hasNextPage endCursor } } } } }",
  "paginate": {
    "items": "masterData.product.query.edges",
    "cursor_variable": "after",
    "max_pages": 5
  }
}
```

`items` names the array to merge, as a dotted path inside the response's `data`. `cursor_variable` names the document variable each page's cursor is bound to, so the document itself is unchanged between pages. By default the cursor is read from the Relay `pageInfo` beside the items array (`pageInfo.endCursor`, `pageInfo.hasNextPage`).

An upstream that pages some other way names its own path. A scroll-style API with a bare next cursor and no `pageInfo`:

```json
{
  "paginate": {
    "items": "searchAcrossEntities.searchResults",
    "cursor_variable": "scrollId",
    "next_cursor_path": "searchAcrossEntities.nextScrollId"
  }
}
```

The walk stops when the upstream reports no next page, when a cursor comes back null or absent, at `max_pages` (default 10), or on the first page the upstream refuses. The result's `pagination` reports `pages_fetched`, `items_merged`, `stopped_by` (`end`, `max_pages`, `error`) and, when it stopped at the page bound, the `next_cursor` the walk would have used.

## Exporting a result

`graphql_export` runs the same document under the same gates and writes the result into a portal asset instead of returning it through the model context. It takes `graphql_query`'s arguments plus the asset metadata (`name`, `description`, `tags`, `idempotency_key`, `create_public_link`) and returns the asset's id, URL, size and share link — not the data. `paginate` works there too: the merged pages go into the one asset.

The export is all or nothing: a result past the platform's `portal.export.max_bytes` cap is refused rather than written partly, because a partial asset reads as a complete answer to whoever opens it later.

### Long exports run in the background

A page walk long enough to outlast a model client's own tool-call timeout failed on the client's side, with no asset written and no handle to reconnect to, and a client does not let the platform raise that timeout. A page walk from a model client now runs in the background: the call answers at once with `run_id`, `status: running` and an `idempotency_key` (the caller's own, or one minted for it), and the walk finishes on the replica that took the call. `async: true` sends any export to the background; `async: false` keeps a walk inline. A script's call and a REST caller's are answered inline unless they ask, since they wait for their own answer. In the background, `timeout_seconds` defaults to the deployment's export maximum, since nobody is waiting on the call.

Calling `graphql_export` again with the `idempotency_key` reads the run: `pages_fetched` and `items_merged` while it runs, and once it is done the export's own answer, the asset included. A key whose export is still running answers with that run, so a retry never starts a second walk against the endpoint. A run that failed is reported, and the call starts the walk again. A finished or failed background export is listed under `background_exports` in the next `platform_info` its caller reads, with the key that reads it.

A background export is a call task, the record a client declaring the MCP Tasks extension follows with `tasks/get`; it is kept as long as `tasks.retention_days` says, and its replica stopping is read as a failure that can be started again.

## Upstreams that take one call at a time

Some endpoints cannot serve parallel requests: started together, the calls fail with timeouts, `system-error`s and answers with no `errors` at all, where the same calls made one after another succeed. `max_concurrent_calls` on the connection holds it to that many calls in flight at once, across every replica of the deployment, whatever sends them: `graphql_query`, `graphql_export`, a page walk, and a managed script's `platform.call`. A call over the limit waits for a slot instead of failing, and the wait counts against its own timeout; a call whose time runs out while it waits fails naming the limit and how long it waited. Unset or `0` is unlimited. An `api` connection takes the same key.

`list_connections` names the limited connections under `call_limits`, so a caller sees the limit before fanning out calls that would queue behind each other, and the connection's admin form shows it. `upstream_calls_inflight{kind,connection}` counts the calls a replica holds a slot for, and `upstream_slot_wait_seconds{kind,connection}` how long each waited. A slot is a PostgreSQL advisory lock held for the length of the call, so each call in flight holds one database connection; the limit is capped at 32.

A managed script whose runs are started by hand in a batch against such an endpoint can also set `exclusive: queue`, which holds a second run pending until the first ends instead of refusing it ([Running a script](../scripts/running.md)).

## Authorizing an operation

A GraphQL operation carries the same three coordinates an HTTP endpoint does, which is what lets a persona's existing `api_routes` rules govern it: the **method** is the operation kind (`QUERY` or `MUTATION`) and the **path** is the dotted operation id with dots as slashes.

A read-only persona on a GraphQL connection is one rule — an **allow** naming the QUERY method:

```yaml
personas:
  analyst:
    connections:
      allow: ["*"]
    api_routes:
      - connection: "erp"
        methods: ["QUERY"]
```

Naming no `paths` is what makes it cover every operation: a path glob would not, because a glob's `*` does not cross a `/` and `**` is not recursive. And an allow is what expresses it, because `api_routes` is a narrowing: once any rule names a connection, a call needs a matching allow, so a mutation is refused by matching none. A deny beside it states the intent and is what the refusal names, but a deny on its own would close the connection entirely rather than make it read-only.

Name paths to scope further, one rule per depth:

```yaml
    api_routes:
      - connection: "erp"
        methods: ["QUERY"]
        paths: ["/masterData/product/*"]
```

The document is reduced to the operations it invokes, not to its root fields: `{ masterData { product { read(_id: "1") { _id } } } }` is authorized as `QUERY /masterData/product/read`, so a rule can name an entity's verb rather than only a whole package. Aliases are resolved to the underlying field name and fragments are expanded, so a denied operation cannot be reached by renaming it or hiding it in a fragment. Every operation a document invokes must pass: a mixed document is refused when any one of them is denied, rather than being sent with the denied part stripped.

`read_only: true` on the connection refuses mutations for every persona, which is what an operator sets once when an endpoint is mounted for reporting.

## Search and the call catalog

A GraphQL operation joins the universal `search` tool's **endpoints** group alongside the API gateway's operations. Both answer one question — which remote operation serves this intent — and a caller narrowing a search to `endpoints` does not have to know which kind their connection is. The per-connection route policy is applied first, so a federated search never surfaces an operation a scoped `graphql_discover` would have hidden.

Semantic ranking needs the connection's schema to be indexed. The platform's index-jobs framework embeds each connection's operations off the request path under the source kind `graphql_operations`, keyed on `(connection, schema_hash, operation_id)`: a schema change leaves the previous version's vectors addressable, and a pass that has not run yet leaves ranking lexical, with the note saying so. The replica that ran a pass re-reads the connection's vectors and announces it over the reload bus, and every other replica re-reads them too (#2276).

A `graphql_query` or `graphql_export` call is recorded in the [call catalog](configuration.md#call-catalog-configuration) as a `graphql` record: the document is its statement, `QUERY`/`MUTATION` is its method (which is what says whether the call only read), and the fields the document selected are its targets. On a saved asset's provenance panel a GraphQL call renders as its document rather than as a request line, because every GraphQL call is a POST to one URL.

## What is not here

- **Subscriptions.** Refused with a clear message: a subscription is a long-lived stream over a transport this kind does not open.
- **A client-minted JWT auth mode.** An upstream that expects a short-lived token the client signs itself is not reachable through any of the modes above; that is a separate change on the shared upstream-auth seam.
- **Cursor-following bulk export.** `graphql_export` walks pages exactly as `graphql_query` does, bounded by `max_pages`; there is no unbounded streaming export. An export walk stopped at its page bound with another page to fetch is refused when the default bound stopped it, and written and flagged when your `max_pages` did; see [Exports cut at a limit](export-truncation.md).
