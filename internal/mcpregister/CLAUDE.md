# internal/mcpregister/

**`internal/mcpregister/`**: How the platform becomes an MCP server's OAuth client by itself (#3249): the server's resource metadata (RFC 9728), its authorization server's metadata (RFC 8414), then the platform's client metadata document or a registration (RFC 7591), and the deletion of a client it registered (RFC 7592)

- Every document and answer is the remote server's. Every address in one is https and passes `egressguard.ForRegistration` before use, the authorization address included, which the platform never dials itself; the operator's exception is `egress.oauth_registration_allow_private_cidrs`, and `egress.deny_cidrs` wins over it.
- A `Refusal` names hosts and statuses only. Nothing a server wrote reaches one but a plain OAuth error code (`connoauth.ErrorCode`): an answer can repeat the client secret.
- A value a server returns is refused when it reads as a stored secret's placeholder (`usable`): saved, it would have the platform fill that secret and send it to the server.
- The registration access token is kept only when the address it came with is on the registration endpoint's own origin, and is sent nowhere else.
- A server with no resource metadata is refused: the older discovery that treated the MCP server as its own authorization server names no issuer to check.
