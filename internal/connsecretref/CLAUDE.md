# internal/connsecretref/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/connsecretref/`**: The save-time half of a connection configuration naming a stored secret as {{secret:<name>}} (#2066): which fields the platform fills as the connection sends a request, and the check the admin API runs before storing one; the fill itself is internal/upstreamauth's and the mcp kind's
