# internal/pgtext/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/pgtext/`**: The text forms PostgreSQL writes for a range, a multirange, a composite row, an hstore and pgvector's vector, read and written back (#2455), and the scalars JSON has no form for or would change (a numeric, a time, a uuid, an integer beyond 2^53); the appdb kind maps each part by its type
