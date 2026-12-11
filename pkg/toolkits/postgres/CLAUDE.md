# pkg/toolkits/postgres/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/toolkits/postgres/`**:   Application database kind appdb (#2400, #2428, #2402, #2404): platform.query/execute/transaction/batch bound directly from the script host to a pgx pool (native binding, typed results, statement cache, pool wait bound, held transactions rolled back with the run), manage_schema's versioned migrations (ledger in the target, advisory-locked apply, plan rolled back, describe), savepoints, cursors read in pages, COPY in and out and structured values (#2452-#2455), the platform's own database refused
