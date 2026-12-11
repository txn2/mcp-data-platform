# internal/conntrim/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/conntrim/`**: The whitespace a paste brings removed from the connection configuration fields where it is never part of the value (URLs, identifiers and claims, the scope, durations), on every admin API connection save; a secret, a body, a header value and a PEM block are stored as sent (#2467)
