---
description: Application databases (kind appdb). An application's own PostgreSQL database, read and written by the scripts and endpoints an application is built from, with transactions, batches, a statement cache, versioned schema migrations, native parameter binding, typed results, and values kept out of audit, logs and spans.
---

# Application Databases

An application database (`kind: appdb`) is an application's own PostgreSQL database: the system of record for an application built in the platform, such as an order system or a CRM. The scripts and endpoints the application is made of read and write it. Trino is the platform's analytical engine and holds no transaction, row lock or enforced constraint; an application database holds the rows an application commits.

An application database is not a data source. Its tables never appear in `search` or the catalog, and its data is reached by no agent tool. Agents reach remote software through [API connections](api-gateway.md) and connected data sources through Trino. An agent builds an application by writing its schema as [migrations](#schema-migrations) with `manage_schema`, the one tool this kind registers, and by writing [managed scripts](../scripts/running.md) and endpoints, which reach the application database through `platform.query`, `platform.execute`, `platform.transaction`, `platform.batch`, `platform.query_iter`, `platform.copy_in` and `platform.copy_out`.

To report on application data, an operator adds a Trino catalog (the `postgresql` connector) over the same database, with a database user that can only read and is granted the views the report needs. It is then a connected data source like any other, and everyone who can use the connection has that user's access: row-level rules that depend on the signed-in person do not apply. The built-in knowledge page `platform-application-databases` has the steps and who does each (#3569).

## Registering a connection

The server must be PostgreSQL 17 or later. A connection to an older server is refused when it is saved, when it is tested and on every physical connection its pool opens, with a message naming the version found and the floor, so a connection configured in YAML is held to it as one saved through the admin API is. A connection's `test_connection` is an application database too and is held to the same floor.

Register the database as a connection of kind `appdb`, in the portal under **Admin > Connections** (shown as "Application database") or through `PUT /api/v1/admin/connection-instances/appdb/{name}`. In YAML:

```yaml
toolkits:
  appdb:
    enabled: true
    instances:
      orders:
        host: "db.internal.example.com"
        port: 5432
        database: "orders"
        user: "orders_app"
        password: "{{secret:orders-db-password}}"
        sslmode: "verify-full"
        tls_ca_bundle_pem: |
          -----BEGIN CERTIFICATE-----
          ...
        max_conns: 5
        statement_timeout: "30s"
        max_rows: 1000
        read_only: false
        statement_cache: true
        pool_wait_timeout: "5s"
        transaction_idle_timeout: "10s"
        schema_apply_personas: []
        schema_ledger: "mcp_schema"
        test_connection: ""          # this connection; its user needs CREATEDB
        persona_roles:               # a persona's statements log in as its own role
          sales: "orders_sales"
        persona_role_passwords:
          sales: "{{secret:orders-sales-password}}"
        description: "The order system"
    default: orders
```

| Key | Default | Meaning |
|-----|---------|---------|
| `host` | (required) | Server host name or address |
| `port` | `5432` | Server port |
| `database` | (required) | Database to connect to. The platform's own database is refused (below) |
| `user` | (required) | The database user every statement on this connection runs as |
| `password` | | The user's password, or `{{secret:<name>}}` naming a [stored secret](api-gateway.md#a-secret-in-the-request) whose `allow_connections` lists the connection. Encrypted at rest and never returned by a read. The secret may have [no value yet](api-gateway.md#a-secret-whose-value-comes-later): the connection saves, is refused until the value is entered, and connects then with no restart |
| `sslmode` | `verify-full` | `disable`, `require` (encrypts, checks nothing), `verify-ca` (checks the chain, not the name) or `verify-full` (checks the chain and that the certificate names `host`) |
| `tls_ca_bundle_pem` | | Certificates trusted beside the system roots |
| `mtls_client_cert_pem`, `mtls_client_key_pem` | | A client certificate and its key. The key is encrypted at rest and never returned by a read |
| `max_conns` | `5` | Pool size on each replica, at most 100 |
| `statement_timeout` | `30s` | Longest one statement may run, at most `10m`. A statement's `timeout_seconds` may only lower it; see [How long a statement may run](#how-long-a-statement-may-run) |
| `max_rows` | `1000` | Most rows one result returns, at most 100000 |
| `iter_max_rows` | `1000000` | Most rows one [`query_iter`](#results-larger-than-max_rows) loop reads, at most 100000000. Past it the run fails naming the bound |
| `copy_max_rows` | `1000000` | Most rows one [`copy_in` or `copy_out`](#copying-rows-in-and-out) call moves, at most 10000000 |
| `copy_max_bytes` | `67108864` | Most bytes one `copy_in` or `copy_out` call moves (64 MiB), at most 1 GiB. A `copy_in` past this or `copy_max_rows` is refused before its first row is sent |
| `read_only` | `false` | Refuse `platform.execute` on this connection for every script |
| `statement_cache` | `true` | Keep each statement prepared on the physical connection that first ran it, so it is described once. Set `false` behind PgBouncer in transaction mode |
| `pool_wait_timeout` | `5s` | Longest a statement waits for a free pooled connection, at most `1m`. Past it the statement fails naming the pool and its `max_conns` |
| `transaction_idle_timeout` | `10s` | Longest a script's transaction may go without a statement, at most `10m`. Past it the transaction is rolled back |
| `schema_apply_personas` | `[]` | Personas that may apply and revert this connection's migrations. Empty means administrators only |
| `schema_ledger` | `mcp_schema` | Schema in this database that holds the ledger of applied migrations |
| `test_connection` | this connection | Application database connection whose server the throwaway databases of this connection's migration checks and script tests are created on. Its user needs `CREATEDB` |
| `persona_roles` | `{}` | Maps a persona to the database login role its statements run as. A persona not named runs as `user`. See [Persona roles](#persona-roles) |
| `persona_role_passwords` | `{}` | Maps a persona named in `persona_roles` to its role's password, or `{{secret:<name>}}`. Encrypted at rest and never returned by a read, the config export, an audit row or a log |

An application database cannot take a name a Trino connection holds, or the reverse: `platform.query` names its connection alone, and the save is refused with 409.

A connection saved through one replica is usable through every replica as soon as the save returns. A replica that has not yet received the save's announcement reads the connection from the connection store the first time a call names it: creating an application, `manage_schema`, a script's `platform.query`, and the admin routes all find it, and a name no replica saved is refused as before (#2662).

A script uses a connection only when the persona its run presents allows the connection in its `connections:` list. The check runs once per run, at the run's first statement on that connection. The driver is `jackc/pgx/v5`; the platform's own database stays on `lib/pq`.

**Test** on the page of the connection (**Admin > Connections**) opens a connection and reports the server version, the database and the user it reached, logs in as every persona role and names each (warning of one that is a superuser or has `BYPASSRLS`, which row-level security does not apply to), and reports whether a notification sent through the pool reaches a listening connection, which a [webhook source with input postgres](webhooks.md#an-application-database-as-a-source) needs. Through PgBouncer in transaction mode it does not. Each connection's state (`healthy`, `unreachable`, `auth_failed`) is the one its statements last found; a persona role's failed login is reported under the connection's name.

## From a script

`platform.query` and `platform.execute` take an application database's name as `connection`. Placeholders are `:name`, as for every connection; on an application database each is sent as a bound parameter and never written into the SQL text:

```python
def main():
    rows = platform.query(
        "SELECT id, total FROM orders WHERE customer_id = :customer AND status = ANY(:statuses)",
        connection="orders",
        params={"customer": 42, "statuses": ["open", "paid"]},
    )["rows"]
    platform.execute(
        "UPDATE orders SET status = 'shipped' WHERE id = :id",
        connection="orders",
        params={"id": rows[0]["id"]},
    )
```

- `platform.query` runs one statement in a `READ ONLY` transaction that is always rolled back. A statement that writes fails there.
- `platform.execute` runs one statement and commits it in a transaction of its own.
- A list is bound as one array parameter: write `= ANY(:ids)`, not `IN :ids`.
- Each value is read by the type PostgreSQL gives its parameter: a number or a string is parsed as that type (pass a `numeric` as a string to keep every digit), `json` and `jsonb` take a dict or a list as that document and a string of JSON text (what `json.encode` returns) as that text, so `jsonb_to_recordset(CAST(:rows AS jsonb))` inserts many rows from one parameter, an array type takes a list, `bytea` takes base64, and `None` is NULL.
- A dollar-quoted string (`$$ ... $$`), a string literal, a quoted identifier and a comment are left as written.

The statements do not cross the MCP server: the script host calls the connection's pool directly, so a request an endpoint answers pays no tool call, middleware pass or audit row per statement. In a draft run, `platform.execute` on an application database is a write and is refused unless the draft allows writes, like any other write. A recording keeps each statement and its answer, and a script test answers from the recording with the database stopped.

## Transactions

`platform.transaction(connection, fn, isolation="read_committed", read_only=False, retry=False, on_error="raise")` opens one transaction, calls `fn(tx)`, and commits when `fn` returns. It returns what `fn` returned. When `fn` fails, the transaction is rolled back and the failure is the call's. Inside `fn`, `tx.query`, `tx.execute` and `tx.batch` bind values as `platform.query` does and run in the transaction, as do [`tx.savepoint`](#savepoints), [`tx.query_iter`](#results-larger-than-max_rows) and [`tx.copy_in`](#copying-rows-in-and-out):

```python
def main():
    order = {"id": 1001, "total": "59.70"}
    items = [{"sku": "A-1", "qty": 2}, {"sku": "B-7", "qty": 1}]

    def place(tx):
        tx.execute("INSERT INTO orders (id, total) VALUES (:id, :total)", params=order)
        tx.batch([
            {"sql": "INSERT INTO items (order_id, sku, qty) VALUES (:o, :s, :q)",
             "params": {"o": order["id"], "s": i["sku"], "q": i["qty"]}}
            for i in items
        ])
        return tx.query("SELECT count(*) AS n FROM items WHERE order_id = :o", params={"o": order["id"]})["rows"][0]["n"]

    platform.transaction("orders", place)
```

An order and its line items commit together or not at all: when a line item violates a constraint, nothing is left, and the run's error names the constraint.

- `isolation` is `read_committed`, `repeatable_read` or `serializable`. `read_only=True` opens a `READ ONLY` transaction, the only kind a `read_only` connection opens.
- The first statement that fails ends the transaction, as PostgreSQL does, unless it ran inside a [savepoint](#savepoints). Every later call on `tx` fails saying so.
- `retry=True` runs `fn` again when the transaction fails with a serialization failure (SQLSTATE `40001`) or a deadlock (`40P01`), and on nothing else: three tries in all, with a short jittered pause between them. Because `fn` may run more than once, a retried `fn` reads and writes only through `tx`: `platform.call`, `platform.query`, `platform.execute`, `platform.batch`, `platform.query_iter`, `platform.copy_in`, `platform.copy_out`, `platform.export`, `platform.publish_data`, `platform.notify`, `platform.publish`, `platform.save_state`, `platform.mint_token`, `platform.secret_put` and `platform.secret_delete` are refused inside it.
- Transactions do not nest. While one is open, `platform.query` and `platform.execute` on its connection are refused, since they would run on another pooled connection and wait on the transaction's own locks.
- A `tx` is used only inside `fn`.

The transaction holds one pooled connection for its life, and is never held across MCP calls or by an agent. It is rolled back when the run ends however it ends (finished, failed, timed out, shed by admission, drained at shutdown), when it goes `transaction_idle_timeout` without a statement, and when the replica closes its pools; the next call on it names the reason. An endpoint handler may open one, and it does not outlive the request.

## Savepoints

`tx.savepoint(fn, on_error="raise")` calls `fn(tx)` under a savepoint the platform names (`mcp_sp_<depth>`). When `fn` returns the savepoint is released and its work kept; when `fn` fails the transaction is rolled back to the savepoint, so only `fn`'s work is undone and the transaction goes on. It returns what `fn` returned.

```python
def main():
    """Imports customers, skipping the ones whose email is already taken."""
    def fill(tx):
        """Inserts each customer under a savepoint of its own."""
        skipped = 0
        for c in run.params["customers"]:
            got = tx.savepoint(lambda t: t.execute(
                "INSERT INTO customers (email, name) VALUES (:email, :name)", params = c), on_error = "return")
            if got and got.get("error"):
                skipped += 1
        return skipped

    print(platform.transaction("orders", fill), "skipped")
```

- A statement in `fn` that fails stops the savepoint even when `fn` took the failure with `on_error="return"` and went on: PostgreSQL runs nothing in it after a failure, so the platform rolls back to it and the failure is `tx.savepoint`'s. With `on_error="return"`, a failed statement's envelope is returned as for every call; `fn`'s own `fail(...)` ends the run after the rollback.
- Savepoints nest, and none is left open past the call that made it. The SQL statements `SAVEPOINT`, `RELEASE` and `ROLLBACK TO` are refused, so a script cannot release a savepoint the platform holds. Opening, releasing and rolling back each count as a call of the run and are kept in its recording, so a test replays them.
- Each savepoint is a subtransaction. PostgreSQL caches 64 per session; past that every other session checking row visibility reads them from disk, and a transaction holding thousands slows the whole server. Keep savepoints for the steps that can fail; for a large import, `INSERT ... ON CONFLICT DO NOTHING` or a check first does the same work without one per row.

## Results larger than max_rows

`platform.query_iter(connection, sql, params={}, page_rows=0, timeout_seconds=0, on_error="raise")` returns a query's rows to loop over, read in pages of `page_rows` (the connection's `max_rows` when 0, at most 100000) from a server-side cursor in a `READ ONLY` transaction of its own. `tx.query_iter(sql, ...)` reads from a cursor declared in the transaction. Values bind as for `platform.query`.

```python
def main():
    """Totals a year of orders, however many there are."""
    total = 0
    for row in platform.query_iter("orders", "SELECT total FROM orders WHERE placed_at >= :since",
                                   params = {"since": "2026-01-01"}, page_rows = 5000):
        total += float(row["total"])
    print(total)
```

- The run holds one page at a time, and each page is charged against the run's memory budget as it is read. A row the loop keeps is the script's to account for.
- A loop reads at most the connection's `iter_max_rows`. Past it, when a page fails to read, or past the memory budget, the run fails naming the reason: Starlark has no way to raise inside a loop, and a loop that ended early would hand the script a partial result as if it were whole. A refused query (a syntax error, a parameter that does not fit) fails when `query_iter` is called, where `on_error` applies.
- The cursor is closed when the loop ends, breaks or fails, and when the run ends; a cursor of its own takes its transaction with it. A result is read by one loop.
- A loop body that spends longer than `transaction_idle_timeout` between pages loses the cursor's transaction to the server's idle bound.
- For results a person pages through, such as an endpoint's list view, use keyset pagination in SQL: `WHERE (placed_at, id) < (:last_at, :last_id) ORDER BY placed_at DESC, id DESC LIMIT 50` reads the same rows whatever page is asked for and holds nothing between requests, where `OFFSET` reads and discards every row before the page.

## Copying rows in and out

`platform.copy_in(connection, table, columns, rows, on_error="raise")` writes rows into a table through PostgreSQL's COPY protocol, in a transaction of its own that commits, and returns the number written. `tx.copy_in(table, columns, rows)` writes them in the transaction, and they commit or roll back with it. `table` is `table` or `schema.table`; it and `columns` are quoted as identifiers. A row is a list in `columns`' order or a dict keyed by column, and each value is encoded by its column's type as a bound parameter is. The copy runs as the persona's role with the caller's claims set, so a table the role may not insert into fails with SQLSTATE `42501`.

**From a file in Resources (#3148).** In place of `rows`, `copy_in` takes `resource`, a managed resource's `mcp:resource:<id>` reference, with `format="csv"` (the one format), `header` (`True` skips the file's first line, which names the columns; the columns copied are still `columns`, in the file's order) and `gzip` (`True` decompresses it, `False` reads it as stored, `None`, the default, reads its first bytes to tell). `platform.copy_in("orders", "shop.order_lines", ["id", "sku", "qty"], resource="mcp:resource:...", header=True)` loads a nightly export of a few hundred megabytes: the file streams from storage into COPY a 4 MiB block at a time and never becomes the script's values, so the run's memory does not grow with it. The resource is found as the run, the way `manage_resource get` finds it, so a file the run cannot read is refused in the words of one that is not there. `copy_max_bytes` bounds the file's bytes (decompressed), refused before its first byte is sent when its stored size already passes it, and `copy_max_rows` its rows; a copy past either is refused naming the limit, and its transaction rolls back, so none of its rows is kept. Inside `platform.transaction`, `tx.copy_in(table, columns, resource=...)` loads the file in the transaction, after a `tx.execute("DELETE FROM ...")` say, and the table changes all at once when it commits. The recording keeps the reference in place of rows, and a script test's database, which has no file to read, refuses it.

`platform.copy_out(connection, name, sql, params={}, format="csv", timeout_seconds=0, on_error="raise")` writes every row of a query as an output named `name`: CSV with a header, or COPY's text format (`format="text"`, tab-separated with `\N` for null, stored as `text/tab-separated-values`). It takes `platform.export`'s `destination`, `key`, `register`, `tags`, `metadata`, `scope`, `scope_id` and `index`, returns what `platform.export` returns, and its output is stored where an export's is, with the same access. The rows stream from the server to the output a row at a time and never become the script's values, so a result far past `max_rows` reaches a file. The query runs in a `READ ONLY` transaction through the extended protocol, since `COPY (query) TO STDOUT` takes no parameters; each value is the text PostgreSQL writes for it, as COPY writes it.

- One call moves at most `copy_max_rows` rows and `copy_max_bytes` bytes, and a `copy_out` is also held to the 100 MB an output may be. A `copy_in` past either bound is refused before its first row is sent; a `copy_out` past one fails when it reaches it.
- `COPY` written as SQL is refused in every statement a script runs: `COPY ... FROM PROGRAM` runs a program on the database server for a user allowed to, and these two bindings are how rows are copied.
- A `copy_in` row's values reach no audit row, log line, span or metric label. Its recording keeps the table, the columns and the row count in place of the rows, and a test replays it by those. A `copy_out`'s bytes go to the output alone; its recording keeps the row and byte counts.

## Batches

`platform.batch(connection, statements, on_error="raise")` sends statements pipelined, in one round trip, in a transaction of their own that commits only when every one succeeds, and returns their results in order. `tx.batch(statements)` does the same inside a transaction. A statement is a SQL string or `{"sql": ..., "params": {...}}`, and none reads another's result. A batch is a write in a draft. A failure names the statement: `statement 2 of the batch: ...`.

## Statement cache and pool

With `statement_cache` on, each statement is prepared on the physical connection that first runs it and run as a prepared statement after that, which saves the round trip that describes it. Each physical connection keeps at most 256 statements, least recently used dropped first. When the platform applies a migration, every connection drops what it holds at its next use; a change made outside the platform makes the first call fail with SQLSTATE `0A000` and the next one prepare the statement again. Behind PgBouncer in transaction mode a session's statements land on different server connections, so set `statement_cache: false` there.

A statement that finds no free pooled connection within `pool_wait_timeout` fails naming the pool and its `max_conns`, rather than hanging the request. The bound is the wait for a connection other calls hold: a pool with room opens a new connection, and that is bounded by the connect timeout, so a slow connect is not reported as a full pool.

## Grants are the boundary

What a script can do is what the connection's database user may do. `platform.query`'s `READ ONLY` transaction keeps a read from writing by mistake, but the boundary is the user's grants: give a connection meant for reading a user that can only read.

Session state does not outlive a call: each connection is reset as it returns to the pool, so a `SET ROLE`, a `SET search_path`, a `LISTEN` or a temporary table one statement leaves is gone before the next uses the connection. With `statement_cache: false` the reset is `DISCARD ALL`. With the cache on it is the sequence PostgreSQL documents `DISCARD ALL` as, less its `DEALLOCATE ALL`: `CLOSE ALL`, `SET SESSION AUTHORIZATION DEFAULT`, `RESET ALL`, `UNLISTEN *`, `pg_advisory_unlock_all()`, `DISCARD PLANS`, `DISCARD TEMP` and `DISCARD SEQUENCES`. The prepared statements it keeps are the platform's own.

## Application run roles

A script that is a part of an application holding a schema on the connection logs in as that application's run role, whatever persona its author holds, in a run, a draft of the saved script, an endpoint request, a form and an event run alike (#2539). The platform creates the role when the schema is added to the application (the connection's `user` needs `CREATEROLE`), stores its password sealed in the platform's database and opens it only to build the role's pool, and drops it when the schema is removed. Each environment of the application runs in a schema of its own with a run role of its own, its `search_path` that schema (#2709); the role holds what the platform grants it on its schema alone (`USAGE`, and `SELECT`, `INSERT`, `UPDATE`, `DELETE` on every table, sequence and routine, after each release or promote applies migrations there; a schema whose migrations defined `<schema>_write` before #2709 also keeps the membership), so the application's scripts read and write their environment's schema and change no table; a run in one environment is refused by the database on another environment's schema; another application's script, which logs in as its own role, is refused by the database on it, and the platform names the application holding the schema in the error. See [Applications](applications.md#the-schema-is-a-part).

## Persona roles

A script that is part of no application, or of one holding no schema on the connection, runs as its persona's role as below. The platform authorizes every run's use of a connection by persona first. A connection can also make the database a second boundary: `persona_roles` maps a persona to a login role, and every statement a run of that persona makes logs in as that role, through a pool of its own on each replica, sized `max_conns` and opened on first use. The database's own grants and row-level security then apply to it. A persona the map does not name runs as the connection's `user`.

A run presents the persona of the script version's author, as it does for every call, so a script saved by someone in `sales` runs as `orders_sales`. An endpoint request runs its script the same way: as the author's persona, never the caller's.

The roles log in directly; the platform never switches to one with `SET ROLE`. A session can `RESET ROLE` or `SET ROLE` to any role the role it logged in as is a member of, so a switched role is no boundary against the person writing the SQL. A role that logged in has nothing to reset to. Do not make a persona role a member of a role with more privileges, a superuser, or a role with `BYPASSRLS`; the connection test warns of the last two.

A script test's throwaway database keeps the persona roles when the test server is the connection's own server, where the roles exist, so a test runs each statement as the role it would run as. On another test server every statement runs as the test server's user.

## Caller claims

Every transaction sets who it runs for as transaction-local settings, from bound values, before its first statement:

| Setting | Value |
|---------|-------|
| `mcp.user_id` | An authenticated endpoint's caller: the user id the platform authenticated them as. Outside an endpoint, the script version's author's, which is empty until the platform has seen the author sign in. In a script's test (`testing.database`), the person whose session runs the test: the one saving or testing the script (#2413) |
| `mcp.email` | The same person's address |
| `mcp.persona` | The persona the statement runs as (the author's) |
| `mcp.source` | `endpoint` for an endpoint request, `script` for a run |

On a public or bot-check endpoint `mcp.user_id` and `mcp.email` are empty. Every setting is set in every transaction, empty when absent, so a statement never reads a value an earlier caller's transaction on the same pooled connection set. A row-level security policy reads them with `current_setting('mcp.user_id', true)`, and treats the empty string as no one:

```sql
ALTER TABLE orders ENABLE ROW LEVEL SECURITY;
CREATE POLICY own_orders ON orders TO orders_sales
  USING (customer_id = nullif(current_setting('mcp.user_id', true), ''));
```

What a claim is worth depends on who wrote the SQL. The author of a script can set any setting in their own statement, so a claim protects against the person who did not write the SQL: an endpoint's caller, a form's submitter. Against the person writing the SQL the boundary is their persona's login role.

## Statements the platform refuses

`BEGIN`, `COMMIT`, `ROLLBACK` and `PREPARE` are refused: the platform holds the transaction, and `platform.transaction` is how statements commit together. `SAVEPOINT`, `RELEASE` and `ROLLBACK TO` are refused naming [`tx.savepoint`](#savepoints), and `COPY` naming [`copy_in` and `copy_out`](#copying-rows-in-and-out). `DEALLOCATE` and `DISCARD` are refused too. A string holding two statements is refused by the server, since the extended protocol carries one.

## The platform's own database is never a target

A connection that reaches the platform's own database is refused. A script with `platform.execute` there could rewrite personas, grants and the audit log.

Comparing host, port and database name would be defeated by a DNS alias, an address in place of a name, or a pooler in front of the same server, so the check asks the database. The platform takes a random advisory lock on its own database, asks the new connection whether `pg_locks` shows that lock in the connection's own database, and releases it. The check runs when a connection is saved, if its database answers, and again on every physical connection a pool opens, so a connection whose host name is later pointed at the platform's database is refused at its first statement. A streaming replica does not show the primary's advisory locks; do not connect to a replica of the platform's database.

## Results

`res["columns"]` lists each column's name and the type PostgreSQL gave it (`integer`, `numeric`, `timestamp with time zone`, `text[]`), and `res["rows"]` holds one dict per row in column order. Values map by type:

| PostgreSQL | Script value |
|------------|--------------|
| integers, `real`, `double precision` | number; an integer beyond 2^53 - 1 either way is a decimal string; `NaN` and infinities are their PostgreSQL spelling |
| `numeric` | decimal string, every digit kept |
| `timestamptz` | RFC 3339 in UTC |
| `timestamp` | `YYYY-MM-DDTHH:MM:SS[.ffffff]` |
| `date` | `YYYY-MM-DD` |
| `json`, `jsonb` | the decoded document |
| `uuid` | canonical string |
| arrays | lists, each element mapped by the element type |
| `bytea` | base64 |
| a range (`int4range`, `tstzrange`, one a schema declares) | `{"lower", "upper", "lower_inc", "upper_inc", "empty"}`, each bound mapped by the range's element type, an unbounded one `null` |
| a multirange | a list of ranges |
| `interval` | `{"months", "days", "microseconds", "text"}`: the three parts PostgreSQL keeps, and the text it writes in its own `IntervalStyle` |
| a composite type | an object keyed by attribute name, each mapped by its type |
| `hstore` | an object of string to string or `null` |
| `vector` (pgvector) | a list of numbers |
| `inet`, `cidr`, an enum, `ltree`, `tsvector`, anything else | the text PostgreSQL writes for it; the column's type names the type, so an enum is told from text |

The same shapes bind as parameters: a range object, a list of them for a multirange, an object of attributes for a composite (an attribute it does not name is null, one the type lacks is refused), an interval's parts or `{"text": ...}`, an object for an `hstore`, a list of numbers for a `vector`. A string is taken as the type's own literal. `hstore` and `vector` are read this way only as the base types their extensions define; an enum or a domain a schema happens to name `vector` is text.

A query returns at most the run's row cap and the connection's `max_rows`; a result cut at either fails the run, as for every query a script makes, since a partial result would silently change what it computes.

## How long a statement may run

A statement runs at most the connection's `statement_timeout`, 30 seconds unless the connection sets it. `timeout_seconds` on `platform.query`, `platform.execute`, `tx.query`, `tx.execute`, `query_iter` and `copy_out` only lowers it (#3165).

- `manage_script help` lists `limits.appdb_statement_limits`: for each application database the caller may use, `statement_timeout_seconds`, `max_rows`, and for each a `_source` of `connection` (set on the connection) or `default`. `statement_max_timeout_seconds` in the same list is the query engine's ceiling, not this one.
- A call asking for more than the ceiling runs under the ceiling, and its answer carries `timeout_capped_by`, the ceiling in seconds: `platform.execute(..., timeout_seconds = 600)` on a connection at the default answers `timeout_capped_by: 30`. A failure of such a call carries it in its envelope (`on_error = "return"`).
- A statement the ceiling stops fails naming the ceiling, what the script asked for and the setting that raises it, and its envelope carries `timeout_capped_by` whether or not the call named a timeout:

```text
postgres: statement failed with SQLSTATE 57014 (query_canceled): canceling statement due to statement timeout. Stopped at 30 seconds, the longest a statement may run on orders. The script asked for 600 seconds. An administrator can raise Statement timeout (statement_timeout) on the connection, up to 10 minutes.
```

The connection's page in the portal shows both limits and where each is set. `GET /api/v1/admin/connection-instances/effective` reports them on each application database as `statement_timeout_seconds`, `statement_timeout_source`, `max_rows` and `max_rows_source`.

## Errors

A statement PostgreSQL refuses fails with its SQLSTATE, condition name, and the constraint, table, column and type it named. That sentence is what the run's error, its audit record and the logs carry. The server's message, `DETAIL` and `HINT` can repeat a value (`Key (email)=(ada@example.com) already exists`), so they go to the script alone: with `on_error="return"` the failure is returned to the script, and its `postgres` field holds them.

## Schema migrations

An application's tables are created and changed through versioned migrations the platform keeps, applies and reports, never by ad hoc DDL. A migration belongs to a connection and a schema (namespace, `public` by default): a version, a name, the SQL that applies it, optional SQL that reverts it, its author and a checksum. The platform keeps each migration and its history in its own database. The target database holds the ledger of what was applied in `mcp_schema.migrations` (the schema is `schema_ledger`): version, checksum, when, by whom and how long it took.

A schema exists only inside an [application](applications.md#the-schema-is-a-part) (#2539): `add`, `plan`, `apply` and `down` on a schema no application holds are refused, naming the call that adds it (`manage_application add_part`, `kind: "schema"`, `part_id: "<connection>/<schema>"`), and so is the portal's plan route. `status` names the application holding the schema (`application`) and lists every schema of the connection with migrations that no application holds (`unheld_schemas`), each with that call; the admin migrations report carries the same two fields, `unheld_schemas` only when the platform governs schemas. A migration that creates, alters, drops or grants to a role, `PUBLIC` included (rule `role_named`), or names an object qualified by its own schema (rule `schema_qualified`), is refused, statements in a `DO` block's or a function's body included (#2709), and so is a role statement a `DO` block passes to `EXECUTE` as a string or builds there at run time (#2750): an application's migrations apply to every environment's schema with the search path set to it, and the platform grants each environment's run role what they create. `apply` on a held schema gives the run role those grants. An environment's schema (`<schema>_<env>`) keeps no migrations of its own: `status`, the pending plan and schema drift on it read the application's migrations, so it reports as the application's schema does (#2720). A migration runs with its schema then `pg_temp` on the search path, so a function pinned with `SET search_path FROM CURRENT` keeps `pg_temp` last (#2719).

`manage_schema` takes a `command`, a `connection` (an application database) and an optional `schema`:

| Command | What it does |
|---------|--------------|
| `status` | What the ledger records as applied, what is pending, and any drift between the ledger and the platform's migrations |
| `add` | Adds a migration (`version`, `name`, `up`, optional `down`, `transactional`), or replaces one still pending. Its version must be above every applied version |
| `plan` | Runs the pending migrations (up to `to_version`) in a transaction, reports the relations and columns they change and the locks they take from `pg_locks`, and rolls back |
| `apply` | Applies the pending migrations (up to `to_version`) |
| `down` | Reverts the latest applied migration, or every one above `to_version`, with its down SQL |
| `history` | What happened to each migration: added, edited, applied, reverted, failed |
| `describe` | What the server is and what the applied migrations produced, read from the target's `pg_catalog`. This is how an agent reads its application's schema while writing scripts. See [Describe](#describe) |

```json
{"command": "add", "connection": "orders", "version": 1, "name": "orders",
 "up": "CREATE TABLE orders (id bigint PRIMARY KEY, total numeric(10,2) NOT NULL)",
 "down": "DROP TABLE orders"}
```

- An applied migration is immutable. Adding an applied version again is refused, and its checksum is compared with the ledger on every apply and status: a mismatch stops the apply and names the version. A fix is a new migration.
- `add`, `apply` and `down` on a schema an application holds are part of that application's [one move at a time](applications.md): while a release, a promotion or a rollback of it runs they are refused at once, and the other way round (#3584). A migration one of its environments has applied is not replaced, and one is added under the application's own schema, never an environment's.
- `apply` holds an advisory lock in the target database for the whole apply, so two replicas or two callers never apply at once: the second waits up to 30 seconds and then finds nothing pending, or reports the lock. Each migration runs in a transaction of its own with `lock_timeout` (10 seconds) and `statement_timeout` (the connection's, or `timeout_seconds`) set and `search_path` set to its schema, and writes its ledger row in the same transaction. A migration that fails partway leaves no change and no ledger row, and stops the apply.
- A statement that cannot run in a transaction (`CREATE INDEX CONCURRENTLY`) is a migration of its own with `transactional: false`. It runs alone and is not planned, and so is its down (#2490): `down` runs it on the session with the same lock and statement timeouts and `search_path`, then deletes its ledger row. Its up and its down each hold one statement; write the down with `IF EXISTS`, since a down whose ledger row could not be deleted runs again on the next `down`. A transactional migration whose down runs `CONCURRENTLY` (`CREATE`, `DROP` or `REINDEX`) is refused at `add`, naming `transactional: false`.
- Adding and planning need the connection in the caller's persona and a connection that is not `read_only`. Applying and reverting need the admin persona or a persona the connection's `schema_apply_personas` names.
- The Migrations tab of an application database (**Admin > Connections**) lists the migrations of a schema that wait and that are applied, tries the waiting ones and takes them back, and shows the history and what was changed without a migration.

A migration's SQL is kept in the platform's database and in the target's ledger checksum. Do not write a secret into a migration.

### A failed migration

A migration PostgreSQL refuses is answered with what it said (#3180): the migration, the failed statement's place in it, the SQLSTATE, the server's message, its `DETAIL` and `HINT` when it sent them, and the statement's first line. A failure no one statement caused, such as a deferred constraint at the commit, names no statement.

```text
migration 4 failed: statement 2 of 3 (42703, undefined_column)
column "shipped_at" does not exist
HINT: Perhaps you meant to reference the column "orders.ship_date".
CREATE VIEW late_orders AS SELECT id FROM orders WHERE shipped_at > promised_at
```

`add`, whose migrations run on a throwaway database, ends with one more line when a type, function, table or schema does not exist (SQLSTATE `42704`, `42883`, `42P01`, `3F000`): the extensions the connection's database has and the throwaway database lacks, or `none`. A migration using one of them creates it first (`CREATE EXTENSION IF NOT EXISTS citext`).

```text
Extensions orders has and the test database does not: citext, pg_trgm
```

The server's words can repeat a stored value (`Key (email)=(ada@example.com) is duplicated`), so they reach the caller alone: in the result's second text block, and as `failure` beside `error` in its structured content. The first block and `error` hold the sentence naming the SQLSTATE and the objects, which is what the audit row, the migration's history, the logs, spans and a script's recording keep. A password the statement sets is shown as `[REDACTED]`.

| Where | Who reads the server's words |
|-------|------------------------------|
| `manage_schema apply`, `down` | The caller, who may apply on the connection |
| `manage_schema add` | An administrator, a persona in `schema_apply_personas`, the owner of the application holding the schema, and whoever wrote every other migration of the schema. Anyone else reads the SQLSTATE sentence |
| `manage_schema plan` | No one: it runs on the live rows and needs no grant, so it answers the SQLSTATE sentence |
| **Test now…** on the connection's Migrations tab, and `POST /api/v1/admin/connection-instances/appdb/{name}/migrations/plan` (`400`) | The administrator |
| [Releasing, promoting, rolling back](applications.md) and importing an application in the portal (`422`) | The administrator. `stays_applied` lists the migrations applied before the failure that could not be reverted |

### Describe

`describe` returns, for the migration's schema:

- `server`: the server's `major` (17, 18) and full `version`.
- `extensions`: the extensions installed in the database, with their versions and schemas, and `available_extensions`: the ones the server offers that the database has not installed, with their default versions.
- `tables`: each table, partitioned table, view and materialized view, with its columns (type, nullability, default, comment), constraints (primary key, unique, foreign key, check, exclusion), indexes, `row_security` and `force_row_security`, its `policies` (command, roles, permissive or restrictive, `using`, `with_check`), its `triggers` (timing, events, row or statement level, `when`, the function, enabled state, definition), a partitioned table's `partition_key` and `partitions` with their bounds, and a view's `view` (definition, `security_invoker`, `security_barrier`, check option). Nullability is reported per column on every major: PostgreSQL 18 also records `NOT NULL` as a constraint, and `describe` leaves those out of `constraints` so its answer is the same on 17 and 18.
- `functions`: each function and procedure, with its arguments, return type, language, volatility, `security_definer`, the `search_path` it pins, and its body.
- `enums` with their values in order, and `domains` with their base type, nullability, default and checks.

An object an extension created is left out, since no migration wrote it. An empty kind is `[]`. Function bodies, view definitions and policy expressions are returned to the caller and are not logged, traced, audited or indexed; they are the database's text, so a literal a migration wrote into one is returned as written.

### Review before a migration saves

`add` reviews a migration before it saves it (#2405), the way a script's source passes its save gate:

| Rule | Statement | Severity | Safe form |
|------|-----------|----------|-----------|
| `create_index_locks` | `CREATE INDEX` without `CONCURRENTLY` on a table an earlier migration created | warning | `CREATE INDEX CONCURRENTLY` in a migration of its own with `transactional: false` |
| `not_null_without_default` | `ADD COLUMN ... NOT NULL` with no default | warning | A constant `DEFAULT`, or nullable, backfilled, then `SET NOT NULL` |
| `volatile_default_rewrites` | `ADD COLUMN ... DEFAULT` a value computed per row (`random()`, `clock_timestamp()`, `gen_random_uuid()`, `nextval()`) | warning | No default or a constant one, then a batched backfill |
| `type_change_rewrites` | `ALTER COLUMN ... TYPE` | warning | A new column, backfilled, reads moved to it |
| `constraint_validates` | `ADD CONSTRAINT ... FOREIGN KEY` or `CHECK` without `NOT VALID` | warning | `NOT VALID`, then `VALIDATE CONSTRAINT` in a later migration |
| `lock_timeout_raised` | `SET lock_timeout` above the platform's 10 seconds, or 0 | warning | Leave it, and retry an apply that times out |
| `rename_referenced` | `RENAME` of a table or column a saved script names in a string (its SQL, or a row key) beside the connection's name | warning | The new name beside the old, the scripts moved, the old removed later |
| `drop_table`, `drop_column`, `truncate`, `unbounded_delete`, `unbounded_update` | `DROP TABLE`, `DROP COLUMN`, `TRUNCATE`, a `DELETE` or `UPDATE` with no `WHERE` | destructive | |

The review also reads each migration for statements that leave the database open to a role that should not reach it, and for features the server's major does not have (#2449). The major, the schema's tables with row-level security and its virtual generated columns are read from the connection at `add`; when they cannot be read the migration is reviewed without the rules that need them and `add` returns a `target_unread` warning saying so.

| Rule | Statement | Severity | Safe form |
|------|-----------|----------|-----------|
| `security_definer_search_path` | A `SECURITY DEFINER` function or procedure without `SET search_path` ending in `pg_temp`. `FROM CURRENT` is pinned, since a migration runs with its schema then `pg_temp` on the search path (#2719), unless an earlier statement of the migration changed `search_path` (`SET`, `RESET`, `set_config`, in a `DO` block too), whose path it would keep | warning | `SET search_path FROM CURRENT` with the path left alone, or `SET search_path = <its schemas>, pg_temp` on a schema no application holds |
| `security_definer_public_execute` | A `SECURITY DEFINER` function with no `REVOKE ... FROM PUBLIC` covering it in the same migration (on the function, on `ALL FUNCTIONS IN SCHEMA`, or `ALTER DEFAULT PRIVILEGES` before it) | warning | `REVOKE EXECUTE ON FUNCTION <name> FROM PUBLIC` in the same migration, naming no other role: the platform grants each environment's run role `EXECUTE` on the functions in its own schema, as it grants the table privileges, so the application's scripts still call it (#3142) |
| `row_security_not_forced` | `ENABLE ROW LEVEL SECURITY` without `FORCE ROW LEVEL SECURITY` on the same table in the same migration: the owner, which migrations and connections without a persona role run as, passes every policy | warning | `FORCE ROW LEVEL SECURITY` in the same migration |
| `view_bypasses_row_security` | A view reading a table with row-level security (enabled on the server or in the migration) without `security_invoker = true`: the view reads as its owner | warning | `CREATE VIEW ... WITH (security_invoker = true)`, or `ALTER VIEW ... SET (security_invoker = true)` in the same migration |
| `index_on_virtual_column` | On PostgreSQL 18, an index on a generated column declared without `STORED`, which 18 makes virtual and cannot index | warning | `GENERATED ALWAYS AS (...) STORED` |
| `feature_needs_newer_server` | On PostgreSQL 17, a feature 18 introduced: `uuidv7()` or `uuidv4()`, `RETURNING old`/`new`, a virtual generated column, `WITHOUT OVERLAPS`, `NOT ENFORCED` | warning | The finding names the form 17 has |
| `copy_program` | `COPY ... FROM PROGRAM` or `TO PROGRAM` | refused | |
| `untrusted_code` | `CREATE LANGUAGE`, `CREATE EXTENSION` of an untrusted language, or a function, procedure or `DO` block in one (`plpython3u`, `plperlu`, `pltclu`, `C`, `internal`) | refused | |
| `event_trigger` | `CREATE EVENT TRIGGER` | refused | |
| `alter_system` | `ALTER SYSTEM` | refused | |
| `password_literal` | `CREATE`/`ALTER ROLE` or `USER`, `CREATE GROUP`, or `CREATE`/`ALTER USER MAPPING`, given a password in the migration (`PASSWORD NULL` aside), at the top level, inside a dollar-quoted body (a `DO` block, a function's body), or in SQL a body passes as a string (`EXECUTE '...'`, `dblink_exec`), read once unquoted (#2750); a body that builds such a statement at run time (`EXECUTE format(...)`, a concatenation), which cannot be read, is refused as `SQL built at run time`, and its audit copy has every literal replaced; the finding names the object, never the value | refused | Create the role without a password and set it outside the migration; a persona's role password belongs in the connection's `persona_role_passwords` (#2411) |

The down SQL is held to the refused rules too (#2475): it is stored, exported and run like the up SQL. A refusal in it names the statement as `down statement <n>`. Its destructive findings are what a revert is for and are not asked about.

The `password_literal` rule is also what keeps the password out of every copy of the SQL the platform keeps (#2475): the audit row of a `manage_schema` call, of a `platform.execute`, and any other call whose arguments hold SQL, and a script run's recording, have each literal after the `PASSWORD` of a statement the rule reads replaced by `'[REDACTED]'`, a statement inside a `DO` block or a function's body included. SQL that sets no password is stored as sent.

A refused statement stops the save and the refusal names each one: they need privileges an application's role must not hold, or reach outside the database. On a 17 server a statement using an 18 feature, and on 18 an index on a virtual generated column, also fail the apply from zero below; that refusal names what the review found.

A table the same migration creates is not a live table, and no rule reads a statement on it. Every finding names the statement, the object, what it does to a live table and the safe form, and is returned in `add`'s `findings` and recorded in the migration's history. A warning does not stop the save. A destructive finding does: the migration saves only with `change_summary` (what it removes, in plain words) and `user_agreed: true` once the person the application is built for agreed, and the summary and who agreed are in its history.

Then every migration of the schema, the new one included, is applied from zero on a throwaway database on the connection's test server. A set that does not apply is refused naming the migration, [the statement and what the server said](#a-failed-migration). A test server whose user lacks `CREATEDB` cannot run this check: the migration saves with a `from_zero_unchecked` warning naming the privilege. The database built is kept as the schema's template, so the next check or script test that needs the same migrations starts from it.

### The outbox template

`manage_schema add` with `template: "outbox"` writes a migration the platform provides in place of `up` and `down`: an outbox table in the migration's schema (`outbox_table`, default `outbox`), a trigger function that writes each inserted, updated or deleted row of a captured table to it as JSON and notifies the channel named `<schema>.<table>`, and a trigger on each table in `capture`. It names nothing in the schema with the schema (#2709): the function pins the search path it was created with (`SET search_path FROM CURRENT`) and notifies `current_schema()` and the table, so each environment's schema has its own outbox and channel. With `notify: false` the trigger function writes the row and sends no notification: a transaction that notifies takes a lock at commit that every other notifying commit waits on, which serializes a table many sessions write at once, and the source's poll every `poll_seconds` then delivers the rows on its own. It is reviewed, applied and reverted like any other migration. A [webhook source with input postgres](webhooks.md#an-application-database-as-a-source) in mode `outbox` then files each row as an event.

```json
{"command": "add", "connection": "orders", "version": 4, "template": "outbox", "capture": ["orders", "order_items"]}
```

| Column | Holds |
|--------|-------|
| `id` | The row's place, `bigint` identity |
| `source_table` | The captured table, as `schema.table` |
| `op` | `INSERT`, `UPDATE` or `DELETE` |
| `payload` | The new row, or the old one for a `DELETE`, as `jsonb` |
| `created_at` | When the transaction that made the change began |

### Script tests against a throwaway database

A script's test can run against a real database built from the connection's migrations (#2407) rather than answering its statements from a recording, so constraints, triggers, row-level security and concurrency are exercised:

```python
def test_a_duplicate_email_is_refused():
    testing.database("orders", schemas = ["app"])
    platform.execute("INSERT INTO app.users (email) VALUES (:e)", connection = "orders", params = {"e": "a@example.com"})
    msg = assert.fails(lambda: platform.execute("INSERT INTO app.users (email) VALUES (:e)",
                                                connection = "orders", params = {"e": "a@example.com"}))
    assert.contains(msg, "23505")
```

- `testing.database(connection, schemas=None)` builds the database from the connection's migrations in the named schemas, or every schema, pending migrations included. For each set of migrations the platform builds a template once, under an advisory lock on the test server, and clones each test's database from it with `CREATE DATABASE ... TEMPLATE`, so a test starts in well under a second.
- After the call, every statement, transaction and batch the test makes on that connection runs on the clone; a statement on another application database the test did not open is refused. Fixtures are written with `platform.execute`. Nothing reaches the connection's own database.
- The clone is dropped when the test ends; an altered-rows rerun starts from a clone of its own. Coverage and the altered-rows check work as for a recorded test.
- The databases are created on the server of the connection's `test_connection`, the connection itself by default, with that connection's credentials and this connection's limits. A test server whose user lacks `CREATEDB` fails the test naming the privilege and the user. A test runs only when its run is allowed both the connection and its `test_connection`.
- The `test_connection`'s user runs the migrations `add` checks and the statements tests make for every connection that names it. Give it `CREATEDB` on a server that holds nothing else, and no other privilege.
- They are named `mcpt_<hash>_<head>` (a template, kept while it is the newest for its migrations), `mcpb_<unix seconds>_<random>` (one being built) and `mcpc_<unix seconds>_<random>` (a test's clone). Each replica runs a sweep, one at a time under an advisory lock on the platform's database, that drops builds and clones its test server's user owns older than `MCP_PLATFORM_APPDB_TEST_MAX_AGE` (default `1h`) every `MCP_PLATFORM_APPDB_TEST_SWEEP_INTERVAL` (default `10m`), and once at start: the ones a run that died never dropped. No other database is ever dropped. `DROP DATABASE ... WITH (FORCE)` needs PostgreSQL 13 or later.
- A drop that fails does not keep the sweep from the rest (#2937). A server left holding 20 or more builds and clones past that age takes no more: a test is refused and reported as not run, since it is not the script's failure, and building resumes once they are removed. They are listed on the connection's Maintenance tab (Admin > Connections, **Test databases**), which tries again on request (`GET .../connection-instances/appdb/{name}/test-databases`, `POST .../remove`), and counted in `appdb_health_leftover_test_databases`.

## Operating an application database

The admin connection page (Admin > Connections, an application database) and the admin API under `/api/v1/admin/connection-instances/appdb/{name}/` carry what an operator does with a running application database. Every route is for administrators; a lesser persona is answered 403 and nothing about it changes any agent's `tools/list`. The kind still registers one MCP tool, `manage_schema`.

```mermaid
flowchart LR
  L["health loop<br/>(one replica)"] --> H["samples:<br/>appdb_health_samples"]
  L --> D["drift: applied migrations<br/>built on a throwaway database<br/>vs the live schema"]
  H --> A["leveled alerts<br/>(family appdb)"]
  D --> A
  O["administrator"] --> R["health report, drift,<br/>adopt, maintenance,<br/>cancel/terminate, console"]
  S["scheduled script"] --> M["platform.maintain"]
```

### Drift

`GET .../drift` (and `manage_schema status`, under `schema_drift`) builds the schema the applied migrations produce on a throwaway database (the connection's `test_connection` server, whose user needs `CREATEDB`) and compares it with the live one: tables, columns with their types, nullability and defaults, constraints, indexes, triggers, policies, row-level security, partitions, views, functions, enums and domains. Each difference names the object and whether it was added outside migrations, is missing, or changed. Pending migrations are not built, so a migration added and not yet applied is not drift. A schema the platform keeps no migrations for is reported unchecked, with adopt as the way to manage it.

### Adopting an existing schema

`POST .../adopt?schema=public` reads a schema the platform keeps no migrations for and writes it as a baseline migration, version 1, marked applied in the target's ledger without running it. The baseline is generated from the catalog: extensions, enums, domains, sequences, tables (identity and generated columns, defaults, collations, storage parameters, partitions), constraints with foreign keys last, views and materialized views, functions and procedures (a SQL-standard body after the tables it reads), indexes, triggers, row-level security and policies, sequence ownership and comments, every name schema-qualified. Before it is saved it is applied from zero on a throwaway database and compared with the live schema; it is saved only when nothing differs, and otherwise the answer lists what still differs. Aggregates, composite and range types, rules, table inheritance, operators, collations, statistics objects, text search configurations and foreign tables refuse the adoption and are listed. Roles and grants are not written: they belong to the server. A schema already managed is answered 409.

### Health

`GET .../health` reads the database's own statistics views when asked: server version and extensions, size, transaction id age, connections by state against `max_connections`, each table's size, row estimate, live and dead tuples, sequential and index scans and its last vacuum and analyze, unused, duplicate and invalid indexes, sessions running past the long-running bound or idle in a transaction, each waiting session with who holds the lock (its program and its query), the cache hit ratio, replication lag on a primary, and the application's statements `pg_stat_statements` ranks first by total time when the extension is installed and loaded by `shared_preload_libraries` (its absence, or installed and not loaded, is said, not failed). The ranking leaves out the platform's own statements: those that open with the comment `/* mcp-data-platform */` (the report's own queries, and the type lookups, describe, plan, outbox and per-call claims statements the toolkit runs), and every entry whose query id is one of theirs, read from `EXPLAIN (GENERIC_PLAN, VERBOSE)` of each at every reading (#2536). `pg_stat_statements` gives a statement the same query id with or without a comment and keeps the text of the first execution it saw, so a statement first recorded by a release before the comment existed keeps its untagged text while every tagged execution is added to it, and PostgreSQL 18 keeps no leading comment in the text at all. The ranking also leaves out the session plumbing the toolkit runs around every call (`BEGIN` with its `SET LOCAL` bounds, `COMMIT`, `ROLLBACK`, and the reset a released connection runs); each statement carries `max_ms`, its slowest call. A statement of another role whose text the connection's login cannot read (PostgreSQL answers it as `<insufficient privilege>` unless the role holds `pg_read_all_stats`) is counted in `statements.hidden_other_roles` and not listed. `status` (`healthy`, `warning`, `critical`) and `findings` judge the report against the alert settings below by the rule the alerts are posted by, so the card and the alerts agree: a session idle in a transaction past its threshold (one finding per session, naming its process), the transaction id age, connections against `max_connections`, an invalid index and the dead rows of a table autovacuum is behind on each carry their level and the threshold they crossed, and advice no alert is posted for (an unused or duplicate index, a blocked session, a long-running statement) is level `info` and leaves the status alone. A section the database refuses is listed under `errors` and the rest stands. Session and statement text can repeat a literal: it is in this response alone, never stored, logged, sent in an alert or put in a metric label.

One replica at a time (advisory lock 4713210404) samples every application database at the settings' interval and keeps the reading reduced to numbers in `appdb_health_samples`, with each managed schema's drift; `GET .../health/history?days=7` reads it, and `GET .../health/days` reads it day by day, with a day nobody sampled left out. `manage_schema describe` adds `findings` over the schema its migrations made: an index never scanned since the statistics were reset that backs no constraint, indexes that index the same thing, and a table that autovacuum is behind on past the dead tuple warning ([when dead rows count](#when-dead-rows-count)).

### Alert settings

`GET` and `PUT /api/v1/admin/appdb-health/settings` (Admin > Settings > Application databases, linked from the Health tab of each) hold the platform_settings section `appdb_health`: `recipients` (who the alerts tell: people, personas and channels, [Who an alert tells](notifications.md#who-an-alert-tells), #2909; the `channels` it named before were carried over), `interval_seconds` (300, at least 10), `history_days` (30), `long_running_seconds` (60), and a warning and critical threshold for each condition, 0 being off: `transaction_id_age` (500,000,000 and 1,000,000,000), `idle_in_transaction_seconds` (300 and 1,800, the longest idle session), `connections_percent` (80 and 95), `invalid_indexes` (1), `dead_tuple_percent` (20 and 50, of [a table autovacuum is behind on](#when-dead-rows-count)), `drift_objects` (1, judged per schema: each managed schema is a condition of its own). A condition over a threshold is posted at its level under family `appdb` and posted again when it ends: `Resolved` when it cleared, `No longer checked` when its connection was removed or its schema's drift could not be checked (the alert names no reason text; the drift report holds it), and `No longer alerting` when the settings were saved after it began (#2876); an alert names counts and objects, never statement text. A database that does not answer keeps its conditions as they stood.

### When dead rows count

A table that is replaced in one go is half dead rows until autovacuum's next round, which is no fault. Dead rows are a condition only when autovacuum is behind on the table (#3642): it holds 1,000 rows or more, its dead rows take 10 MiB or more (its size with indexes times the share of dead rows), and over the readings of five `autovacuum_naptime` periods (5 minutes at PostgreSQL's default) the share stayed past the threshold and most of the rows were not removed. Autovacuum that is turned off for the table, that has not kept up, or that runs and removes nothing because an old transaction holds the rows all count; a table vacuumed and replaced again between two samples does not, wherever the samples fall. The level follows the lowest share over those readings.

The alert, `status` and `findings` of the health report, the state shown on the connection, the values beside the settings and `manage_schema describe` use this one rule. The samples hold what it compares (`dead_tables`), so it needs a second sample: the first one of a new connection, and the first after an update from a release before v1.200.0, raises nothing and leaves an alert that stands as it is. The alert says how many rows are dead and live, the table's size with its indexes, and when autovacuum last ran on it. `max_dead_ratio` in the history, `appdb_health_dead_tuple_ratio` and the chart are the share measured, whether or not autovacuum is behind.

### Maintenance

`POST .../maintenance` with `{"command": "analyze" | "vacuum" | "vacuum_full" | "reindex", "table": "schema.table", "timeout_seconds": 600}` runs `ANALYZE`, `VACUUM (ANALYZE)`, `VACUUM (FULL, ANALYZE)` (an ACCESS EXCLUSIVE lock on the table while it is rewritten) or `REINDEX TABLE CONCURRENTLY` outside a transaction as the connection's own login, under a 5 second `lock_timeout`, one statement through the extended protocol. `vacuum_full` and `reindex` need a table. In the portal **Shrink table** (`VACUUM FULL`) asks for confirmation and names the table (#3550), and a run goes on when the page is left. Any other command, creating or dropping an index among them, is refused naming `manage_schema`.

With `background: true` the answer is `202` and the command runs on; `GET .../maintenance` lists what runs and the last 50 commands, and one that was not done has a `reason`: the table was in use, it took too long, somebody stopped it, or it failed.

A script runs the same commands with `platform.maintain(connection, command, table=None)` (`analyze`, `vacuum`, `vacuum_full`, `reindex`), for the administrator persona and the personas the connection's `schema_apply_personas` names; any other persona's run fails naming the grant. It is refused in a draft.

A script that is part of an application maintains the schema of the environment it runs in, and no other (#3164). `table` is looked up in that schema: `platform.maintain(db, "analyze", table="orders")` analyzes dev's `orders` in dev and prod's in prod. A name the schema does not hold, one qualified with another schema and a quoted one are refused, the first two naming the schema looked in. `analyze` and `vacuum` without a table act on every table of that schema rather than the whole database. The statement still runs as the connection's own login, which maintenance needs, with the schema and the table written and quoted by the platform. A script in no application names its table as the API does. The built-in example `example-nightly-maintenance` is a scheduled one.

### Cancelling and terminating a backend

`POST .../backends/{pid}/cancel` or `.../terminate` sends `pg_cancel_backend` or `pg_terminate_backend` only to a backend in the connection's database logged in as one of the connection's roles (its user and each persona role); the check and the signal are one statement. Any other backend is refused and named by role and database. These are never a script binding.

### Console

`POST .../console` with `{"sql": "...", "params": [...], "read_only": true}` (or `"statements": [{"sql", "params"}]`) runs one statement or several in one transaction as the connection's own login through its pool, so the own-database refusal and the reset on release hold. It is READ ONLY unless `read_only` is false; a write in a read-only request is refused by the database and changes nothing, and with `read_only` false the answer says it committed. At most 50 statements and 1 MiB of SQL a request. What PostgreSQL said about a failure, DETAIL included, is in the answer alone.

### What an operation records

| Action | Audit row (event kind `admin`) |
|--------|-------------------------------|
| Console | source `admin_console`, tool `appdb_console`: the connection, `read_only`, each statement's SQL text and its parameters' names or positions and JSON types, never a value; whether it committed; the value-free summary of a failure |
| Maintenance | tool `appdb_maintenance`: the connection, command and table |
| Cancel, terminate | tool `appdb_signal`: the connection, signal and pid |
| Adopt | tool `appdb_adopt`: the connection, schema, whether it was adopted and how many objects were unsupported or differed |
| Settings | tool `appdb_health_settings` |

A SQL literal typed into the console's SQL text is part of the text, and is in the audit row like any audited statement; bind values with `params` to keep them out. The connection's password and its persona roles' passwords reach no report, alert, error, log, span or metric label.

Gauges per connection, from the newest sample: `appdb_health_size_bytes`, `appdb_health_transaction_id_age`, `appdb_health_connections`, `appdb_health_max_connections`, `appdb_health_idle_in_transaction_sessions`, `appdb_health_long_running_sessions`, `appdb_health_blocked_sessions`, `appdb_health_invalid_indexes`, `appdb_health_unused_indexes`, `appdb_health_schema_drift_objects` (across the managed schemas that could be checked), `appdb_health_dead_tuple_ratio`, `appdb_health_cache_hit_ratio`, each labeled by `connection` alone.

## What is recorded

| Sink | What it keeps |
|------|---------------|
| Audit | The run's own `script_run` event; no row per statement |
| Spans | `postgres.<operation>` per statement with the operation, a table summary, the database and the connection; the SQL text only under `OTEL_TRACES_INCLUDE_DB_STATEMENT=true`; a failure's SQLSTATE, never its message |
| Metrics | `postgres_statements_total{connection,operation,status}`, `postgres_statement_duration_seconds{connection,operation}`, `postgres_slow_statements_total{connection,operation}`; `status` is `ok`, `canceled`, `error` or the SQLSTATE class (`class_23`). `appdb_statement_cache_total{connection,result}` (hit, miss), `appdb_transactions_total{connection,outcome}` (committed, rolled_back, retried, idle_timeout), `appdb_pool_wait_timeouts_total{connection}`, and per replica `appdb_pool_connections{connection,state}` (acquired, idle, max), `appdb_pool_acquires_total{connection,wait}` and `appdb_pool_wait_seconds_total{connection}` |
| Recordings | Each statement in or out of a transaction, its bound values and its answer, and whether a transaction committed, which replay and script tests need. A `copy_in`'s rows are kept as their count and a `copy_out`'s bytes not at all. With an encryption key configured, every recording is sealed whole, bound to its run, before it is stored; without one it is stored gzipped |
| Migrations | `manage_schema` calls are audited like any tool call. A migration's SQL and history are kept in the platform's database |

A bound value reaches no audit row, log line, metric label or span. A value a script decrypts and binds reaches the run's recording, which is sealed when the deployment holds an encryption key.
