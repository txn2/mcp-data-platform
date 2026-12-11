# internal/httpobs/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/httpobs/`**: What every inbound HTTP request reports (#1889): the route TEMPLATE it matched (never the path), `http_server_request_duration_seconds{route,method,status_class}`, a server span named `{method} {route}` whose traceparent is written back onto the request so the MCP layer's spans nest under it, `http_rate_limited_total{limiter}` for every 429 a limiter marked (`MarkRateLimited`), and the `slow HTTP request` WARN past `server.slow_request_threshold`. `Routed(mux, wrap)` resolves a nested mux's template before the auth layer clones the request and refines it after the mux served; `Detached` keeps an in-process re-entry (the PDF route reading the content route) off the caller's record
