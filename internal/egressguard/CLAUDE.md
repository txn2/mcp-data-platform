# internal/egressguard/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/egressguard/`**: The SSRF guard for a fetch whose destination a caller or a document chose: resolve, refuse private/loopback/link-local/CGNAT/metadata addresses, dial the address that was checked. Shared by the util connection and the thumbnail renderer (#1787). deny.go holds egress.deny_cidrs (#3181), one process-wide list platform.New sets before anything is built: each guard reads it at each dial, it wins over every allow list, and test/structure/egress_guard_test.go fails on an outbound guard or dialer that does not read it

**registration.go** (#3249) is the guard for an address an MCP server's OAuth metadata names, with `egress.oauth_registration_allow_private_cidrs` as its only exception: `ForRegistration` for a request, `Guard.Check` for an address the platform hands to a browser and never dials.
