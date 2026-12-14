# pkg/middleware/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/middleware/`**: MCP protocol middleware chain (auth, authz, enrichment, audit, rules)

## Architecture

```mermaid
graph TB
    subgraph "MCP Data Platform"
        subgraph "Authentication"
            OIDC[OIDC Provider]
            APIKey[API Keys]
            OAuth[OAuth 2.1 Server]
        end

        subgraph "Authorization"
            Persona[Persona Registry]
            Filter[Tool Filter]
        end

        subgraph "Middleware Chain"
            Auth[Auth Middleware]
            Authz[Authz Middleware]
            Enrich[Semantic Enrichment]
            Audit[Audit Middleware]
        end

        subgraph "Providers"
            Semantic[Semantic Provider]
            Query[Query Provider]
        end

        subgraph "Toolkits"
            Trino[Trino Toolkit]
            Search[search / fetch]
            S3[S3 Toolkit]
        end
    end

    Client --> Auth --> Authz --> Toolkits
    Toolkits --> Enrich --> Audit --> Client
    Enrich --> Semantic
    Enrich --> Query
```

## MCP Protocol Middleware

Request processing flows through MCP protocol-level middleware registered via `server.AddReceivingMiddleware()`.

**IMPORTANT**: `AddReceivingMiddleware` wraps the current handler — each call makes the new middleware the **outermost** layer. The LAST middleware added runs FIRST. In `finalizeSetup()`, middleware is added innermost-first:

Execution order (outermost to innermost):
-1. **mcpobs.Middleware** (`internal/mcpobs`, #1889) - Outermost: a server span named by the method and `mcp_requests_total{method,status}` / `mcp_request_duration_seconds` for every method other than tools/call (tools/list, resources/read, prompts/get, ...). It is outer to the result-type layer and the list decorators so its duration covers them. A tools/call passes through to the observers at 4 and 5. The same package holds the trace-context and protocol-version helpers the tools/call tracer reads (`TraceContext`, `ProtocolVersion`, the `Attr*` convention keys). The HTTP request a message arrives in has its own server span and `http_server_request_duration_seconds{route,method,status_class}` from `internal/httpobs`, the outermost layer of the listener, under which this span nests.
0. **MCPResultTypeMiddleware** - Types every tools/call, prompts/get and resources/read result with the `resultType` the negotiated protocol revision requires (#1382, #1383). The SDK stamps only the result its own handler returns; a gate's refusal, the error contract's rebuild and the managed resource read are built by the layers below and are typed here. The list decorators (icons, descriptions, visibility, session-handle and purpose schemas, **MCPOutputSchemaMiddleware** opening every advertised output schema to the platform's keys (#1381)) sit between it and MCPAppsMetadataMiddleware.
1. **MCPAppsMetadataMiddleware** - Injects `_meta.ui` into tools/list responses
2. **MCPToolCallMiddleware** - Authenticates user, authorizes tool access, creates PlatformContext
3. **MCPWorkflowGateMiddleware** - Search-first hard gate (#787): refuses query tools until `search` is called in the session, short-circuiting with a `SEARCH_REQUIRED` error before the handler runs. Default-on; disabled by `workflow.require_search: false`.
   - **Schema gate** (`internal/platform/schemagate`, #2386, #2387), directly inner to it: refuses a SQL statement (`trino_query`, `trino_execute`, `trino_export`) against a table whose columns the session has not read, with `SCHEMA_REQUIRED` carrying the table's schema; adds the columns of a failed statement's tables to a column or type error. Default-on; the refusal is disabled by `workflow.require_schema: false`.
4. **MCPAuditMiddleware** - Logs tool calls asynchronously (reads PlatformContext from ctx)
5. **MCPSemanticEnrichmentMiddleware** - Adds cross-service context to results
6. **trino.RereadMiddleware** (`pkg/toolkits/trino`, #3037) - Innermost: runs a `trino_query` again when Trino reports a partition it had listed was unregistered while it planned, so the call is authorized, counted and audited once

All middleware intercepts `tools/call` requests at the MCP protocol level. MCPToolCallMiddleware must be **outer** to MCPAuditMiddleware so that `PlatformContext` (set via `context.WithValue`) is present in the `ctx` that MCPAuditMiddleware receives. MCPWorkflowGateMiddleware is inner to MCPToolCallMiddleware (needs PlatformContext and the recorded tool call) and outer to Audit/enrichment so a gated call never reaches them, mirroring the session gate.

### Cross-Enrichment Pattern

**Trino → catalog**: When describing or querying a table in Trino, the response includes the platform catalog's curation (description, owners, tags, glossary terms, properties, open incidents, column context).

**Catalog → Trino**: `fetch` on a catalog dataset includes query availability (can this be queried, on which connection, how many rows).
