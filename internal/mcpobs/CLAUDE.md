# internal/mcpobs/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/mcpobs/`**: What every MCP request carries for observation (#1889, #1893): the caller's trace context from params._meta or the HTTP headers, the negotiated protocol version, the MCP semantic-convention attribute keys, and the observer of every method other than tools/call (a span named by the method, `mcp_requests_total{method,status}`), the outermost receiving middleware. pkg/middleware's tools/call tracer reads the same helpers
