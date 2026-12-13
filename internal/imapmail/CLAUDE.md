# internal/imapmail/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/imapmail/`**: IMAP protocol for a webhook source's imap input (go-imap v2): TLS-only session, EXAMINE, UID SEARCH, BODY.PEEK header and whole-message fetches, a message over the limit read part by part with each limit on the bytes that arrive rather than the size declared (parts.go, #3038), MIME bodies to text, HTML to visible text, quoted history collapsed
