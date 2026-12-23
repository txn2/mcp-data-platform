# pkg/toolkits/gateway/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/toolkits/gateway/`**:   MCP gateway toolkit (proxies tools from upstream MCP servers)

A connection with `oauth_registration: automatic` parses only with the endpoint its client was registered for (`forEndpoint`, #3249): a changed endpoint never signs in with the old server's client. The registration itself is an admin save's (`internal/admin/connregister`), so a file-declared connection cannot ask for one.
