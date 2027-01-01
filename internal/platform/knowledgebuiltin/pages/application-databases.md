# Application databases from a script

An application database (a connection of kind `appdb`) is an application's
own PostgreSQL database: the orders, customers and line items an application
built in the platform commits. Scripts and endpoints read and write it; no
agent tool reaches its data. Its schema is built with `manage_schema`, and
only inside the application that holds it: add the schema to an application
first (`manage_application` `add_part`, `kind: "schema"`, `part_id:
"<connection>/<schema>"`), and `manage_schema` adds, plans and applies its
migrations. A schema no application holds is refused for migrations, and
`manage_schema status` lists every such schema with the call that adds it.

```mermaid
flowchart LR
  M["manage_schema<br/>add, plan, apply"] --> S["the schema<br/>(describe reads it)"]
  S --> Q["platform.query and<br/>platform.execute"]
  S --> T["platform.transaction(fn)<br/>tx.query, tx.execute, tx.batch,<br/>tx.savepoint, tx.query_iter, tx.copy_in"]
  S --> B["platform.batch<br/>one round trip"]
  S --> P["platform.query_iter<br/>platform.copy_in, copy_out"]
  S --> MT["platform.maintain<br/>analyze, vacuum, reindex"]
  T --> C["commit when fn returns,<br/>roll back when it fails"]
```

Designing the schema itself (upserts, constraints, documents, search, time,
security, queues, partitions) is covered page by page, starting from
mcp:knowledge_page:platform-postgres-write-patterns; what does not work
through the platform's pooled connections is
mcp:knowledge_page:platform-postgres-what-does-not-work.

To let someone query an application's tables for a report, see
[Reports on an application's data](#reports-on-an-applications-data).

## One statement

`platform.query` and `platform.execute` bind each `:name` as a parameter,
never as a literal, and run on the connection's pool directly: the query in a
READ ONLY transaction, the execute committed in a transaction of its own. A
list binds as one array, so write `= ANY(:ids)`. What PostgreSQL says about a
failure, DETAIL included, reaches the script alone, under the envelope's
`postgres` field with `on_error="return"`; the run's error names only the
SQLSTATE and the objects.

## Statements that commit together

`platform.transaction(connection, fn, isolation="read_committed",
read_only=False, retry=False, on_error="raise")` opens one transaction, calls
`fn(tx)`, and commits when `fn` returns; it returns what `fn` returned. When
`fn` fails the transaction is rolled back and the failure is the call's.

```python
def main():
    """Places one order and its line items."""
    order = {"id": 1001, "total": "59.70"}
    items = [{"sku": "A-1", "qty": 2}, {"sku": "B-7", "qty": 1}]

    def place(tx):
        """Inserts the order and its items."""
        tx.execute("INSERT INTO orders (id, total) VALUES (:id, :total)", params = order)
        tx.batch([{"sql": "INSERT INTO items (order_id, sku, qty) VALUES (:o, :s, :q)",
                   "params": {"o": order["id"], "s": i["sku"], "q": i["qty"]}} for i in items])

    platform.transaction("orders", place)
```

- `tx.query(sql, params={}, timeout_seconds=0, on_error="raise")`,
  `tx.execute(...)` with the same arguments, and `tx.batch(statements,
  on_error="raise")` run in the transaction and bind as `platform.query` does.
  `tx.savepoint`, `tx.query_iter` and `tx.copy_in` are below.
- The first statement that fails ends the transaction, as PostgreSQL does;
  every later call on `tx` fails saying so.
- `isolation` is `read_committed`, `repeatable_read` or `serializable`.
  `read_only=True` opens a READ ONLY transaction, the only kind a read_only
  connection opens.
- `retry=True` runs `fn` again on a serialization failure (SQLSTATE 40001) or
  a deadlock (40P01), and on nothing else: three tries in all, with a short
  jittered pause. Because `fn` may run more than once, a retried `fn` reads and
  writes only through `tx`: `platform.call`, `platform.query`,
  `platform.execute`, `platform.batch`, `platform.query_iter`,
  `platform.copy_in`, `platform.copy_out`, `platform.export`,
  `platform.publish_data`, `platform.notify`, `platform.publish`,
  `platform.save_state` and `platform.mint_token` are refused inside it.
- Transactions do not nest. While one is open, `platform.query` and
  `platform.execute` on its connection are refused: run those through `tx`.
- A `tx` is used only inside `fn`.

The transaction is rolled back when the run ends however it ends, and when it
goes the connection's `transaction_idle_timeout` (10 seconds by default)
without a statement, so do slow work before or after it. An endpoint handler
may open one; it does not outlive the request. In a draft, `tx.execute` and
`tx.batch` are writes, refused unless the draft allows writes. A recording
keeps each statement and whether it committed, and a test replays them.

## Statements in one round trip

`platform.batch(connection, statements, on_error="raise")` sends statements
pipelined, in a transaction of their own that commits only when every one
succeeds, and returns their results in order. A statement is a SQL string or
`{"sql": ..., "params": {...}}`, and none reads another's result. A batch is a
write in a draft, and a failure names its statement: `statement 2 of the
batch: ...`.

## Undoing part of a transaction

`tx.savepoint(fn, on_error="raise")` calls `fn(tx)` under a savepoint the
platform names. When `fn` returns the savepoint is released and its work kept;
when `fn` fails the transaction is rolled back to the savepoint, so only `fn`'s
work is undone and the transaction goes on. It returns what `fn` returned.

```python
def import_rows(tx, rows):
    """Inserts each row, skipping the ones whose key already exists."""
    skipped = 0
    for r in rows:
        got = tx.savepoint(lambda t: t.execute(
            "INSERT INTO customers (email, name) VALUES (:email, :name)", params = r),
            on_error = "return")
        if got and got.get("error"):
            skipped += 1
    return skipped
```

- A statement in `fn` that fails stops the savepoint even when `fn` took the
  failure with `on_error="return"` and went on: PostgreSQL runs nothing in it
  after a failure, so the platform rolls back to it and the failure is
  `tx.savepoint`'s. `on_error="return"` hands back a failed statement's
  envelope, as for every call; `fn`'s own `fail(...)` ends the run after the
  rollback.
- Savepoints nest, and none is left open past the call that made it. The SQL
  statements `SAVEPOINT`, `RELEASE` and `ROLLBACK TO` are refused.
- Each savepoint is a subtransaction. PostgreSQL keeps 64 of them per session
  in memory and spills past that, and a transaction holding thousands slows
  every other session that checks row visibility. A savepoint per row of a
  large import is the case to avoid: insert with `ON CONFLICT DO NOTHING`, or
  check first, and keep savepoints for the steps that can fail.

## Results larger than max_rows

`platform.query_iter(connection, sql, params={}, page_rows=0,
timeout_seconds=0, on_error="raise")` returns the query's rows to loop over,
read in pages of `page_rows` (the connection's `max_rows` when 0, at most
100000) from a cursor in a READ ONLY transaction of its own.
`tx.query_iter(sql, ...)` reads from a cursor in the transaction.

```python
def main():
    """Totals every order, however many there are."""
    total = 0
    for row in platform.query_iter("orders", "SELECT total FROM orders WHERE placed_at >= :since",
                                   params = {"since": "2026-01-01"}, page_rows = 5000):
        total += float(row["total"])
    print(total)
```

- The run holds one page at a time, and each page is charged against its
  memory budget. Keep a row only if the result needs it.
- A loop reads at most the connection's `iter_max_rows` rows (1000000 by
  default); past it, a page that fails to read, or the memory budget, the run
  fails naming why. A loop never ends early as though the result were whole.
- The cursor closes when the loop ends, breaks or fails, and never outlives
  the run. A result is read by one loop; call `query_iter` again to read it
  again.
- A loop body that spends longer than the connection's
  `transaction_idle_timeout` between pages loses the cursor's transaction.
- For results a person pages through (an endpoint's list view), use keyset
  pagination in SQL, `WHERE (placed_at, id) < (:last_at, :last_id) ORDER BY
  placed_at DESC, id DESC LIMIT 50`, which reads the same rows whatever page
  is asked for and holds nothing between requests.

## Copying rows in and out

`platform.copy_in(connection, table, columns, rows, on_error="raise")` writes
rows into a table through PostgreSQL's COPY protocol, in a transaction of its
own, and returns the number written. `tx.copy_in(table, columns, rows)` writes
them in the transaction, committed with it. A row is a list in `columns`'
order or a dict keyed by column; values bind by each column's type as a
parameter does. It runs as the persona's role with the caller's claims set.

In place of `rows`, `resource="mcp:resource:<id>"` loads a CSV file from
Resources, streamed into COPY and never held as values: `header=True` skips
its first line, `gzip=True` or `False` says whether it is gzipped (`None`
looks), and `format` is `"csv"`. `copy_max_bytes` and `copy_max_rows` bound
the file; past either the copy is refused naming the limit and none of its
rows is kept. `tx.copy_in(table, columns, resource=...)` after a
`tx.execute("DELETE FROM ...")` replaces a table's rows in one commit.

`platform.copy_out(connection, name, sql, params={}, format="csv",
timeout_seconds=0, on_error="raise")` writes every row of a query as an output
named `name`, CSV with a header or COPY's text format (`format="text"`, stored
as tab-separated values), however many rows `max_rows` allows a query. It
takes `platform.export`'s `destination`, `key`, `register`, `tags`,
`metadata`, `scope`, `scope_id` and `index`, and its output is stored where an
export's is. The rows stream from the database to the output and are never
the script's values.

- One call moves at most the connection's `copy_max_rows` rows (1000000) and
  `copy_max_bytes` bytes (64 MiB); a `copy_out` is also held to the 100 MB an
  output may be. A `copy_in` past either is refused before its first row is
  sent.
- A `copy_in` row's values reach no audit row, log, span or metric label, and
  its recording keeps the table, the columns and the row count, never a value.
- `COPY` written as SQL is refused in every statement a script runs.

## Values

`res["columns"]` names each column's PostgreSQL type, so a script tells an enum
(its type's name) from text. Beyond numbers, strings, timestamps, `json`,
`uuid`, arrays and `bytea`:

| Type | Value |
|------|-------|
| range | `{"lower", "upper", "lower_inc", "upper_inc", "empty"}`, bounds mapped by the element type, an unbounded one null |
| multirange | a list of ranges |
| `interval` | `{"months", "days", "microseconds", "text"}` |
| composite | an object keyed by attribute name, each mapped by its type |
| `hstore` | an object of string to string or null |
| `vector` (pgvector) | a list of numbers |
| `inet`, `cidr`, an enum, `ltree`, `tsvector` | the text PostgreSQL writes |

The same shapes bind as parameters, so a booking's period goes in as
`{"lower": start, "upper": end}` and an exclusion constraint refuses an
overlapping one with SQLSTATE 23P01. A string is taken as the type's own
literal.

A `json` or `jsonb` parameter takes a dict or a list as that document, and a
string holding JSON text (what `json.encode` returns) as that text, so many
rows go in with one statement and one parameter:

```python
rows = [{"sku": "A1", "qty": 2}, {"sku": "B2", "qty": 5}]
platform.execute("""INSERT INTO stock (sku, qty)
SELECT sku, qty FROM jsonb_to_recordset(CAST(:rows AS jsonb)) AS r(sku text, qty int)""",
    connection = "shop", params = {"rows": json.encode(rows)})
```

A failed statement's error names the SQLSTATE and the server's message.

## The schema

Tables are created and changed through versioned migrations, never ad hoc DDL:
`manage_schema` `add` a migration (version, name, up SQL, optional down SQL),
`plan` it to see what it changes and the locks it takes, and `apply` it (an
administrator, or a caller holding a persona the connection's `schema_apply_personas` names).
`describe` returns the server's major and version, the extensions installed
and available, and every object the applied migrations produced: tables with
their columns, constraints, indexes, row-level security, policies, triggers
and partitions, views with their definitions, functions and procedures with
their bodies, enums and domains. It is how to read an application's schema
while writing its scripts, and the major it reports is the one to write SQL
for. An applied migration is immutable: a fix is a new one. The server is
PostgreSQL 17 or later; an older one is refused.

`add` reviews a migration before it saves. Each statement that locks or
rewrites a live table is returned as a finding naming the statement, what it
does and the safe form: `CREATE INDEX` without `CONCURRENTLY`, a column added
`NOT NULL` with no default or with a default computed per row, `ALTER COLUMN
... TYPE`, a foreign key or check added without `NOT VALID`, a `lock_timeout`
set above the platform's 10 seconds, and a rename of a table or column a saved
script names. A migration that removes data (`DROP TABLE`, `DROP COLUMN`,
`TRUNCATE`, a `DELETE` or `UPDATE` with no `WHERE`) saves only with
`change_summary` saying what it removes and `user_agreed=true` once the person
the application is built for agreed; the summary is in its history. The
schema's migrations are then applied from zero on a throwaway database, and a
set that does not apply is refused naming the migration.

When a migration fails, `add`, `apply` and `down` answer two text blocks. The
second is what to fix from: the migration, the statement's place in it
(*statement 2 of 3*), the SQLSTATE, PostgreSQL's message with its DETAIL and
HINT, and the statement's first line. When a type, function, table or schema
does not exist, `add` also lists the extensions the connection's database has
and the throwaway one lacks: add a migration that creates the one it uses
(`CREATE EXTENSION IF NOT EXISTS citext`) before it. The words can repeat a
stored value, so only the first block, which names the SQLSTATE, is kept in the
audit log and the migration's history; do not copy the second into a page or a
change summary. A caller who may read neither the schema's migrations nor
apply them gets the first block alone, as `plan` answers everyone.

A statement PostgreSQL runs only outside a transaction block (`CREATE INDEX
CONCURRENTLY`, `DROP INDEX CONCURRENTLY`, `REINDEX ... CONCURRENTLY`) goes in
a migration of its own added with `transactional=false`. Such a migration runs
alone, and so does its down: `down` runs it on the session under the same lock
and statement timeouts and `search_path`, then deletes its ledger row. Its up
and its down each hold one statement; write the down with `IF EXISTS`, since
a down whose ledger row could not be deleted runs again on the next `down`.
A transactional migration whose down runs `CONCURRENTLY` is refused at `add`,
naming `transactional=false`: its down could never be reverted.

The review also warns on what leaves the database open: a `SECURITY DEFINER`
function without `SET search_path = ..., pg_temp` or without `REVOKE EXECUTE
... FROM PUBLIC` in the same migration, `ENABLE ROW LEVEL SECURITY` without
`FORCE ROW LEVEL SECURITY`, and a view over a table with row-level security
created without `security_invoker = true`. Against a PostgreSQL 17 server it
warns on what 18 introduced (`uuidv7()`, `RETURNING old`/`new`, virtual
generated columns, `WITHOUT OVERLAPS`, `NOT ENFORCED`), and against 18 on an
index of a generated column declared without `STORED`. `COPY ... PROGRAM`,
`CREATE LANGUAGE` or code in an untrusted language, `CREATE EVENT TRIGGER`,
`ALTER SYSTEM`, and a role, user, group or user mapping given a password in
the migration (`PASSWORD '...'`) are refused, in the up SQL and the down SQL
alike: a migration is stored, applied and exported as written, so a
credential never belongs in one. A password is found in a `DO` block or a
function's body too, and in SQL a body passes as a string (`EXECUTE
'ALTER ROLE ... PASSWORD ...'`, `dblink_exec`), read once unquoted; a body
that builds such a statement at run time (`EXECUTE format(...)`, a
concatenation) cannot be read and is refused as one, named `SQL built at run
time`. Two more refusals follow from an
application's environments each running in a schema of its own (#2709): a
statement that creates, alters, drops or grants to a role, `PUBLIC` included
(`role_named`; in a `DO` block's body and its `EXECUTE` strings too, and a
body building one at run time is refused), and a name qualified by the
migration's own schema
(`schema_qualified`, in a function's or `DO` block's body too). The same
migration applies to every environment's schema with the search path set to
it, so a bare name lands in that environment's schema, and the platform
grants each environment's run role what the migration creates. The audit row of the call keeps the SQL with
the password replaced by `'[REDACTED]'`, inside an `EXECUTE` string as well;
a body that builds the statement at run time has every literal it holds
replaced.

When the application's owner, who is not an administrator, releases or rolls
back the first environment, each migration must also stay in that environment's
schema (`outside_schema`): what it may hold is in
mcp:knowledge_page:platform-applications, section 7.

`status` also reports `schema_drift` for the schema: the applied migrations
are built from zero on a throwaway database and compared with the live
schema, and each object that differs (a table, column, constraint, index,
trigger, policy, view, function, enum or domain) is named as added outside
migrations, missing, or changed. Drift means someone changed the database by
hand; write a migration that makes the change, or undo it, before the next
apply. `describe` adds `findings` a build can act on in the schema its
migrations made: an index never scanned, indexes that index the same thing,
and a table whose dead rows autovacuum has not removed for several of its
rounds. A table that was just replaced is not one of them.

## How long a statement may run

A statement runs at most the connection's statement timeout, 30 seconds unless
the connection sets it. `timeout_seconds` only lowers it. `manage_script
command=help` lists each connection's `statement_timeout_seconds` and where it is
set under `limits.appdb_statement_limits`. A call asking for more runs under the
ceiling, and its answer, or its failure's envelope, carries `timeout_capped_by`,
the ceiling in seconds. A statement the ceiling stops fails naming the ceiling;
make it do less, work in smaller batches, or ask an administrator to raise
Statement timeout on the connection, at most 10 minutes.

## Maintenance

`platform.maintain(connection, command, table=None, on_error="raise")` runs
`analyze`, `vacuum` (with ANALYZE), `vacuum_full` (VACUUM FULL, which holds an
ACCESS EXCLUSIVE lock on the table while it rewrites it) or `reindex` (REINDEX
TABLE CONCURRENTLY) outside a transaction, under a 5 second lock timeout, and
returns a struct, read as `done.statement` and `done.duration_ms`; with
`on_error="return"` a failure is the dict `{"error": {...}}`, so
`type(done) == "dict"` tells them apart. A script that is part of an application
maintains the schema of the environment it runs in and no other: `table` is
looked up there, and a name that schema does not hold is refused naming it.
`analyze` and `vacuum` without a table act on every table of that schema, or on
the whole database for a script in no application; the other two need a table.
It is allowed for the
administrator and the personas the connection's `schema_apply_personas`
names, refused in a draft, and audited. A scheduled script calling it is how
maintenance runs on a timer (the built-in example `example-nightly-maintenance`
shows one). Creating or dropping an index is a schema change, refused here:
add it as a migration.

## Tests against a real database

In a test, `testing.database(connection, schemas=None)` answers every
statement the test makes on that application database from a database built
from its migrations (every schema, or the ones named), cloned for that test
alone and dropped when it ends, rather than from the recording. Constraints,
triggers and policies run. Write fixtures with `platform.execute`; nothing
reaches the connection's own database.

    def test_a_duplicate_email_is_refused():
        testing.database("shop", schemas = ["app"])
        platform.execute("INSERT INTO users (email) VALUES (:e)", connection = "shop", params = {"e": "a@example.com"})
        msg = assert.fails(lambda: platform.execute("INSERT INTO users (email) VALUES (:e)",
                                                    connection = "shop", params = {"e": "a@example.com"}))
        assert.contains(msg, "unique_violation")

The databases are created on the server of the connection's `test_connection`
(the connection itself by default), whose user needs `CREATEDB`; without it
the test fails naming the privilege. When 20 or more test databases are left on
that server past their age, the test is reported as not run, which is not the
script's failure: an administrator removes them on the connection's page
(**Test databases**, under Maintenance).

## Who a statement runs for

An application's schema is owned by the connection's `user`, which runs its
migrations (`manage_schema` and a release). The application's statements never
run as the owner: when the schema is added to the application the platform
creates the application's run role, a login role named for the schema (`<schema>_run_` and eight characters derived from the database's name), with no
`SUPERUSER`, `BYPASSRLS`, `CREATEROLE` or `CREATEDB` and a password the
platform generates, stores encrypted and never shows, and every statement of
the application's scripts (a run, a draft, an endpoint request, a form, an
event) logs in as it. Creating it needs `CREATEROLE` on the connection's user,
which whoever runs the database server grants once (`ALTER ROLE <user>
CREATEROLE`); without it adding the schema is refused naming that statement.
Removing the schema from the application drops the role.

Each environment of the application runs in a schema of its own with a run
role of its own (`<environment schema>_run_` and the same eight characters),
created when the environment is added, its search path set to that schema, so
a statement naming a table without a schema reads and writes its own
environment's. The application's first environment keeps the schema and run
role the application had. What a run role may do is below. A schema's own scripts
reach it; any other script, of another application or of none, has no grant on
it, and its statement is refused by the database, with an error naming the
application that holds the schema: reach that data through the application's
endpoints and exports. A run in one environment is refused the same way on
another environment's schema (`permission denied for schema shop`). A script
that reads or writes a schema another application holds is refused when it is
added to an application.

A script that is a part of no application logs in as the role of the persona
its author holds, when the connection's `persona_roles` maps that persona to a
login role (`persona_role_passwords` holds its password, encrypted), and as the
connection's `user` otherwise. The connection's user owns the schemas, so where
every script must be kept out of the applications' schemas, map each persona
to a role of its own. A role logs in itself; it is never switched to with `SET
ROLE`, so `RESET ROLE` in a statement changes nothing.

## Policies and transforms on the connection

An administrator's tool-call handlers on the connection see a script's
statements on every path: `platform.query`, `platform.execute`, each statement
of `platform.batch`, everything inside `platform.transaction`, `query_iter`,
`copy_in`, `copy_out` and `platform.maintain`, matched as `appdb.query`,
`appdb.execute`, `appdb.batch`, `appdb.copy_in`, `appdb.copy_out` and
`appdb.maintain` (a statement in a transaction as the same statement outside
one). A policy that refuses or holds a statement refuses it, naming the policy:
nobody can be asked mid-run. A transform covering the run changes the rows of a
query, a transaction's query, each batch result and every `query_iter` page,
refuses a protected column used outside a plain selection (followed through
views), and refuses `copy_out`, whose bytes no transform reads; read those rows
with `platform.query` or `query_iter` instead.

## What the run role may do

The platform grants it: after each release or promote applies migrations to
an environment's schema, that environment's run role is granted `USAGE` on
the schema and `SELECT`, `INSERT`, `UPDATE` and `DELETE` on every table,
sequence and routine in it, and nothing on any other schema. A migration names
no role (it is refused when it is added), since one migration applies to every
environment's schema and a role belongs to the whole server: a grant written
for one environment's role would reach another's data or another
application's. A schema whose migrations defined `<schema>_write` before
environments had their own schemas keeps the run role a member of it.

Narrower when the data calls for it, as ordinary PostgreSQL practice has it,
without naming a role:

- Row-level security with `FORCE` and policies on the `mcp.*` claims (below)
  for data that belongs to a caller.
- A constraint or trigger for a table that is append-only: a ledger row a
  trigger refuses to update or delete holds whoever writes it.
- A `SECURITY DEFINER` function with its search path pinned (`SET search_path
  FROM CURRENT`, which keeps the schema it was created in) and `EXECUTE`
  revoked from `PUBLIC`, for the one privileged operation a run role otherwise
  must not have.
- Never `SUPERUSER`, `BYPASSRLS` or `CREATEROLE` on a run role; the platform
  creates it without them.

## The claims a transaction carries

Every transaction sets who it runs for as transaction-local settings, read
with `current_setting(name, true)`:

- `mcp.user_id` and `mcp.email`: an authenticated endpoint's caller; empty on
  a public endpoint; outside an endpoint, the script's author (in a draft, the
  person running it; in a test, the person saving or testing the script).
- `mcp.persona`: the persona whose role the statement runs as.
- `mcp.source`: `endpoint` or `script`.

A policy that shows each caller their own rows treats an empty setting as no
one:

    CREATE POLICY own_orders ON orders
      USING (customer_id = nullif(current_setting('mcp.user_id', true), ''));

A claim protects against the person who did not write the SQL, such as an
endpoint's caller. The script's author can set any setting in their own
statement; against them the boundary is their persona's login role.

## Rows as events

`manage_schema` `add` with `template="outbox"` (and `capture`, the tables to
watch) writes a migration the platform provides: an outbox table, a trigger
function that writes each inserted, updated or deleted row of a captured table
to it and notifies its channel, and a trigger on each captured table. A
webhook source with input `postgres` and mode `outbox` then files each row as
an event and deletes it, and the scripts naming that source run once per row,
reading it from `run.event["payload"]["row"]`. The template names nothing
with its schema: the trigger function pins the search path it was created
with (`SET search_path FROM CURRENT`) and notifies `<schema>.<outbox table>`
of the schema it runs in, so each environment's outbox fills and notifies on
its own.

For a table many sessions write at once, add with `notify` set to false. Each
transaction that notifies takes a lock at commit that every other notifying
commit waits on; without the notification the source's poll (`poll_seconds`)
still delivers every row, only later.

## Reports on an application's data

No agent tool queries an application database, but its data can be read with
`trino_query` like any other source. Do not copy the tables on a schedule: give
Trino a login of its own that can only read, and add a connection over it.

```mermaid
flowchart LR
  V["a view in the<br/>application's schema"] --> R["a database user<br/>that can only read it"]
  R --> C["a Trino catalog<br/>(postgresql connector)"] --> K["a trino connection"] --> P["the personas<br/>it is allowed in"]
```

1. **Whoever builds the application** adds a migration with a view that holds the
   columns and rows a report needs, and leaves out what its readers should not
   have:

   ```sql no-run
   CREATE VIEW order_report AS
       SELECT id, placed_at, total FROM orders;
   ```

   A table with forced row-level security shows nothing to someone who is not the
   customer, and the view reads it under the same rule. Add a policy to the same
   migration that lets the reporting user read:

   ```sql no-run
   CREATE POLICY orders_reports ON orders FOR SELECT
       USING (current_user = 'shop_reports');
   ```

2. **Whoever runs the database server** creates the reporting user and grants it
   the view, never the application's own login or an owner role. A migration
   cannot do this: it may name no role.

   ```sql no-run
   CREATE ROLE shop_reports LOGIN;
   ALTER ROLE shop_reports SET default_transaction_read_only = on;
   GRANT USAGE ON SCHEMA shop TO shop_reports;
   SET search_path = shop;
   GRANT SELECT ON order_report TO shop_reports;
   ```

   Set its password at the server (`\password shop_reports` in psql). A release
   that drops and creates the view again needs the last grant again.
3. **Whoever runs Trino** adds a catalog with `connector.name=postgresql`, the
   database's address, and `connection-user=shop_reports`.
4. **An administrator** adds a `trino` connection for that catalog, under a name
   no application database connection has, and allows it in the personas that may
   read the reports (mcp:knowledge_page:platform-adding-a-connection).

**Everyone who can use the connection has that user's access.** A Trino
connection has one database user for all of its callers, so `mcp.email` and
`mcp.user_id` are empty in its queries, and a policy that shows each customer
their own rows cannot tell its readers apart. What a reader must not have is left
out of the view, or goes in a second view with a user and a connection of its own.
