# pkg/toolkits/postgres/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/toolkits/postgres/`**:   Application database kind appdb (#2400, #2428, #2402, #2404): platform.query/execute/transaction/batch bound directly from the script host to a pgx pool (native binding, typed results, statement cache, pool wait bound, held transactions rolled back with the run), manage_schema's versioned migrations (ledger in the target, advisory-locked apply, plan rolled back, describe), savepoints, cursors read in pages, COPY in and out and structured values (#2452-#2455), the platform's own database refused

A statement's ceiling (#3165) is the connection's `statement_timeout`: `cappedBy` and `bounded` (errors.go) put it on an answer that asked for more and on a failure it caused, and `Config.statementLimits` reports it with where it was set. `internal/pgmigration` holds what a migration's SQL is without a connection: its statements and checks, and a failed migration as its caller reads it (#3180), whose words no `Error()` carries; `internal/pgoutbox` the outbox template and the SQL a drain runs. `internal/pgproto` holds what the protocol and the server say that needs no connection (the SCRAM verifier, SQLSTATE names, the version), and `internal/timeoutcap` the sentence a stopped statement is reported with.
