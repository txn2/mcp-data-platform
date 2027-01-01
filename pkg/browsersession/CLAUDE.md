# pkg/browsersession/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/browsersession/`**: Browser-based OIDC authentication (cookie sessions) `tokens.go` is what the desktop app's sign-in needs of it (#3720): a code exchanged for the person and a refresh token, and that token exchanged again. A session of the app names its computer in the cookie, and `AuthenticateHTTP` asks `internal/desktop` whether that computer is still signed in. A browser's session is never asked about.
