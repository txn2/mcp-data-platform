# internal/appdbhealth/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`internal/appdbhealth/`**: An application database's health from its statistics views (#2409): sizes, dead tuples, vacuum state, unused/duplicate/invalid indexes, transaction id age, connections, long-running and idle-in-transaction sessions, blocking, replication lag, pg_stat_statements; a size is never read of a relation somebody holds an ACCESS EXCLUSIVE lock on, since PostgreSQL's size functions wait for it (#3467); tables.go lists every table for the Tables page; Summary (numbers only) and manage_schema describe findings
