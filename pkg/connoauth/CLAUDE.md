# pkg/connoauth/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/connoauth/`**: Shared OAuth-to-upstream-MCP implementation across connection kinds

**Every credential a token request sends goes on the request's Redactor** (`Config.filled`, `AddCredential`), a literal one as well as one filled from a stored secret: a provider may repeat it in its refusal, which is logged and shown on the callback page (#3238). `PKCEOff` is named for the exception so the zero `Config` keeps PKCE.

**registration.go** (#3249) is the record of a client the platform registered itself: the `oauth_registration*` keys, which are the platform's to write (`DropRegistered`, `CarryRegistered`), and the reduction of a provider's refusal to an error code for such a client, since its token address was chosen by the server and its text is not to be repeated. A token request for one goes through `GuardedTransport`.

A sign-in belongs to the place it was made for (#3470): `Config.Place` is the addresses its token is sent to, the token endpoint, the issuer and the trusted certificates, and it is stored with the token and with a started sign-in. A token of another place is not sent, renewed or shown as signed in. A renewal and a refused renewal write through `Store.Replace`, which changes the row only while it still is the sign-in that was read; never `Set` or `Delete` there. A kind's `ParseOAuthConfig` fills `Config.SentTo` with every address it sends the token to.
