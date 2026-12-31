# pkg/audit/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/audit/`**: Audit logging (postgres/ = PostgreSQL implementation)

## Configuration: Audit Logging

Both `enabled` and `log_tool_calls` are `*bool` defaulting to on when a database is available; with no `audit:` block a DB-backed deployment logs tool calls out of the box. Set `enabled: false` to disable audit entirely, or `log_tool_calls: false` to keep audit on but skip per-tool-call rows.

```yaml
audit:
  enabled: false          # opt out of audit logging
  log_tool_calls: false   # keep audit on but skip per-tool-call rows
  retention_days: 90

database:
  dsn: "${DATABASE_URL}"
```

## A call always leaves its row

`postgres/storable.go` makes every value one its column takes before the insert (#3721): a text over the column's length keeps its beginning and a marker, a NUL or a byte that is not UTF-8 is replaced, a number is held to INTEGER. A new text column with a length, or one in an index, goes into `columnChars`, and `TestColumnChars_RealDB_NamesEveryLimitedColumn` fails until it does. What a caller, a toolkit or a proxied server filled in is untrusted alike. `internal/storable` is the part the call catalog shares.

## Reads that add up audit_logs

A statement over many rows of `audit_logs` or `call_records` is read through `internal/nojit` (`Read`, `Row`, `Rows`) or, in a list, with `listquery.SQL.Interpreted` (#3722). The planner's estimate for such a statement passes PostgreSQL's limit for compiling it as the table grows, and compiling took seconds where running took a fraction of one. A real-database test asserts it on the plan that ran: `testdb.Compiling` is a database that compiles every statement it may, and `Compiled.Reading` returns the ones over a table that it compiled. A lookup by an indexed column with a LIMIT does not need it.
