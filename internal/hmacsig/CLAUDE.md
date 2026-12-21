# internal/hmacsig/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/hmacsig/`**: The one definition of a webhook HMAC signature (#1996): the bytes signed (body, timestamp.body, id.timestamp.body), the signature header written and read back (prefix, space-separated signatures, Stripe's t=,v1= format), the Standard Webhooks whsec_ key, and the standard_webhooks/github/stripe/platform presets. Inbound sources verify with it (internal/webhook/whauth) and an outbound auth_mode=hmac connection signs with it (internal/upstreamauth), so the two agree by construction. `RequestBody` opens what a request will send so it can be signed as a stream, a stored file never held in memory (#3201)
