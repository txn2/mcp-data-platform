# pkg/connoauth/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/connoauth/`**: Shared OAuth-to-upstream-MCP implementation across connection kinds

**Every credential a token request sends goes on the request's Redactor** (`Config.filled`, `AddCredential`), a literal one as well as one filled from a stored secret: a provider may repeat it in its refusal, which is logged and shown on the callback page (#3238). `PKCEOff` is named for the exception so the zero `Config` keeps PKCE.
