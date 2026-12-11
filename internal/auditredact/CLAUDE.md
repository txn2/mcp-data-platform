# internal/auditredact/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/auditredact/`**: The values one request must never leave in an audit row (#2555): an endpoint request's application cookies, carried on its context and replaced by MCPAuditMiddleware wherever they appear in a call's parameters and error, before the call catalog, lineage or the store read the event
