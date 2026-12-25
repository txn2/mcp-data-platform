# pkg/pkcestore/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/pkcestore/`**: In-flight PKCE state for outbound OAuth (oauth-start → callback). `without_pkce` records a sign-in started without PKCE (#3238): the callback follows the row, never the connection, and a row that used PKCE and holds no verifier is refused

`issuer` and `iss_required` (#3249) are the authorization server a sign-in was started with, and whether it promises to name itself on the callback (RFC 9207): the callback compares them before the code is sent anywhere, and a connection whose sign-in service moved since is refused.

`place` (#3470) is where the sign-in was started for (`connoauth.Config.Place`: the addresses its token may be sent to, the token endpoint, the certificates trusted). The callback refuses a connection that has another place by then.
