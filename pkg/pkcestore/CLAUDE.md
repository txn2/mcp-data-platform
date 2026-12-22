# pkg/pkcestore/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/pkcestore/`**: In-flight PKCE state for outbound OAuth (oauth-start → callback). `without_pkce` records a sign-in started without PKCE (#3238): the callback follows the row, never the connection, and a row that used PKCE and holds no verifier is refused
