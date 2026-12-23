# internal/admin/connregister/

**`internal/admin/connregister/`**: An mcp connection's automatic client registration through the admin API (#3249): what a save does around it (`Begin`, `Complete`, `Settle`), `POST /connections/{kind}/{name}/register-oauth`, and the client's deletion with its connection

- A registration happens only here: an administrator saves a connection with `oauth_registration: automatic` for an address it has no client for, or asks to register again. A save with the same address keeps the client.
- `Begin` drops every key a registration writes from what the caller sent, then carries the stored ones: a caller's token address or client id is never believed in this mode.
- A `[REDACTED]` client secret is dropped when a registered connection becomes one with a typed client: carried, the registered secret would be sent to the address the caller typed.
- The old sign-in is deleted before the new client is stored, never after: a peer that reloads the connection between the two would send the old server's token to the new one.
