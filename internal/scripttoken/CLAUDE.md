# internal/scripttoken/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/scripttoken/`**: Signed tokens a script mints and verifies (#2175): platform.mint_token/verify_token as run bindings answered by an Issuer in a run and from the recording in a test, the HMAC-SHA256 token over a JSON body (claims, the endpoints or script it is bound to, expiry, id, single use), the key derived from a stored secret whose allow_connections lists `script_token` and whose allow_personas is checked against the author's persona, and script_token_uses, the single-use record every replica refuses a second use from
