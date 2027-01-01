package pgmigration

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/txn2/mcp-data-platform/internal/pglint"
)

// A migration held to its schema (#3753): what someone who is not an
// administrator applies. It runs as the connection's own user, who may own
// every schema of the database, so what it could do without its transaction
// showing it is refused before it runs (pglint.Unconfined), and the rest is
// read from PostgreSQL before it commits.

// OutsideError is a confined migration that reaches outside its schema, or
// could without it being seen.
type OutsideError struct{ Schema, Why string }

func (e *OutsideError) Error() string {
	return fmt.Sprintf("the migration %s. Someone who is not an administrator applies only migrations that stay in schema %s; "+
		"an administrator applies this one", e.Why, e.Schema)
}

// Confinable refuses SQL that holds what its transaction would not show.
func Confinable(schema, sql string, transactional bool) error {
	if why := pglint.Unconfined(sql, transactional); len(why) > 0 {
		return &OutsideError{Schema: schema, Why: "cannot be held to schema " + schema + ": " + why[0]}
	}
	return nil
}

// RunConfined runs sql, a migration's up or down, in tx, and refuses it when
// it reaches outside schema.
func RunConfined(ctx context.Context, tx pgx.Tx, schema, sql string) error {
	if err := Confinable(schema, sql, true); err != nil {
		return err
	}
	return OwnStatement(ctx, tx, schema, func() error {
		f, err := NewFence(ctx, tx, schema)
		if err != nil {
			return err
		}
		if err := f.written(sql); err != nil {
			return err
		}
		return f.Held(ctx, tx, sql)
	})
}

// maxOutside is how many objects a refusal names.
const maxOutside = 5

// notHere is true for a schema that is not the migration's ($1), nor one that
// PostgreSQL makes for a table's long values or a session's temporary tables.
const notHere = `(n.nspname <> $1 AND n.nspname <> 'pg_toast' AND n.nspname NOT LIKE 'pg\_temp\_%' AND n.nspname NOT LIKE 'pg\_toast\_temp\_%')`

// elsewhere is notHere without PostgreSQL's own.
const elsewhere = `(` + notHere + ` AND n.nspname NOT IN ('pg_catalog', 'information_schema'))`

// uses is how often the open transaction read or wrote each table. PostgreSQL
// counts what a block with an exception handler undid too, whose locks are
// gone.
const uses = `SELECT relid, COALESCE(seq_scan, 0) + COALESCE(idx_scan, 0) + n_tup_ins + n_tup_upd + n_tup_del AS n FROM pg_stat_xact_all_tables`

// OutsideSQL lists what is outside schema $1 before a migration runs: tables,
// views and sequences, functions, and types, with how often each was used in
// the session already. The three tables of PostgreSQL's own hold values of
// other tables' rows. The types of an extension, and the functions of one that
// PostgreSQL calls trusted, are open to every schema.
const OutsideSQL = `/* mcp-data-platform */ WITH uses AS MATERIALIZED (` + uses + `), trusted AS MATERIALIZED (
 SELECT e.oid FROM pg_extension e JOIN pg_available_extension_versions v ON v.name = e.extname AND v.version = e.extversion WHERE v.trusted
 ), shared AS MATERIALIZED (
 SELECT d.classid, d.objid FROM pg_depend d WHERE d.refclassid = 'pg_extension'::regclass AND d.deptype = 'e'
  AND (d.classid = 'pg_type'::regclass OR (d.classid = 'pg_proc'::regclass AND d.refobjid IN (SELECT oid FROM trusted)))
 )
SELECT COALESCE(array_agg(o.class), '{}'), COALESCE(array_agg(o.id), '{}'), COALESCE(array_agg(o.name), '{}'), COALESCE(array_agg(o.used), '{}'), COALESCE(array_agg(o.open), '{}') FROM (
 SELECT 'pg_class'::regclass::oid AS class, c.oid AS id, n.nspname || '.' || c.relname AS name, COALESCE(u.n, 0)::int8 AS used, false AS open
  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace LEFT JOIN uses u ON u.relid = c.oid
  WHERE c.relkind IN ('r', 'p', 'f', 'v', 'm', 'S', 'i', 'I') AND (` + elsewhere + ` OR (n.nspname = 'pg_catalog' AND c.relname IN ('pg_statistic', 'pg_statistic_ext_data', 'pg_largeobject')))
 UNION ALL SELECT 'pg_proc'::regclass::oid, p.oid, n.nspname || '.' || p.proname, 0, EXISTS (SELECT 1 FROM shared s WHERE s.classid = 'pg_proc'::regclass AND s.objid = p.oid)
  FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE ` + elsewhere + `
 UNION ALL SELECT 'pg_type'::regclass::oid, t.oid, n.nspname || '.' || t.typname, 0, EXISTS (SELECT 1 FROM shared s WHERE s.classid = 'pg_type'::regclass AND s.objid IN (t.oid, t.typelem))
  FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace WHERE ` + elsewhere + `
) o`

// mine is the numbers the open transaction and its blocks wrote with: its own,
// and how many after it the last one is. Each block that wrote has one, and the
// savepoint kept has just made has the last of them. The snapshot's upper bound
// would not do: it ends before the numbers of whoever is still at work, and so
// before the transaction's own.
const mine = `mine AS MATERIALIZED (
 SELECT txid_current() AS top, (SELECT max((l.transactionid::text::int8 - txid_current() % 4294967296 + 4294967296) % 4294967296)
  FROM pg_locks l WHERE l.pid = pg_backend_pid() AND l.locktype = 'transactionid' AND l.mode = 'ExclusiveLock' AND l.granted) AS last
 )`

// after is how many numbers after the transaction's own the one is that wrote
// row. PostgreSQL shows the last 32 bits of it, also of a row so old that the
// number was given out again since.
func after(row string) string {
	return fmt.Sprintf(`((%s.xmin::text::int8 - (SELECT top FROM mine) %% 4294967296 + 4294967296) %% 4294967296)`, row)
}

// near is true for a row whose number is one of mine, or that of another
// transaction which began meanwhile. The first three numbers are those of rows
// PostgreSQL keeps for good.
func near(row string) string {
	return fmt.Sprintf(`(%s.xmin::text::int8 > 2 AND %s <= (SELECT last FROM mine))`, row, after(row))
}

// ownRow is true for a catalog row that the open transaction, or a block in
// it, wrote. PostgreSQL is asked about a near one only: to ask about a number
// that was not given out yet is an error.
func ownRow(row string) string {
	return fmt.Sprintf(`CASE WHEN %s THEN txid_status((SELECT top FROM mine) + %s) = 'in progress' ELSE false END`, near(row), after(row))
}

// TouchedSQL names what the open transaction locked, read, wrote, made, removed
// or came to depend on outside schema $1, given what OutsideSQL listed ($2 to
// $6). A table is locked by whatever names it, until the transaction ends. A
// function or a type is locked for itself alone when it is removed, has a new
// row when it is replaced or its rights change, as a table has, and what is
// made of it (a default, a trigger) depends on it.
var TouchedSQL = `/* mcp-data-platform */ WITH uses AS MATERIALIZED (` + uses + `), ` + mine + `, locks AS MATERIALIZED (
 SELECT CASE locktype WHEN 'relation' THEN 'pg_class'::regclass::oid ELSE classid END AS class, CASE locktype WHEN 'relation' THEN relation ELSE objid END AS id
  FROM pg_locks WHERE pid = pg_backend_pid() AND granted AND (locktype = 'relation' OR (locktype = 'object' AND mode = 'AccessExclusiveLock'))
 ), known AS MATERIALIZED (SELECT * FROM unnest($2::oid[], $3::oid[], $4::text[], $5::int8[], $6::bool[]) AS o(class, id, name, used, open))
SELECT DISTINCT name FROM (
 SELECT o.name FROM known o JOIN locks l ON l.class = o.class AND l.id = o.id
 UNION ALL SELECT o.name FROM known o JOIN uses u ON u.relid = o.id WHERE o.class = 'pg_class'::regclass AND u.n > o.used AND o.name NOT LIKE 'pg\_catalog.%'
 UNION ALL SELECT o.name FROM known o JOIN pg_depend d ON d.refclassid = o.class AND d.refobjid = o.id WHERE NOT o.open AND ` + ownRow("d") + `
 UNION ALL SELECT n.nspname || '.' || c.relname FROM locks l JOIN pg_class c ON l.class = 'pg_class'::regclass AND c.oid = l.id JOIN pg_namespace n ON n.oid = c.relnamespace WHERE ` + elsewhere + `
 UNION ALL SELECT n.nspname || '.' || p.proname FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE ` + notHere + ` AND ` + ownRow("p") + `
 UNION ALL SELECT n.nspname || '.' || t.typname FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace WHERE ` + notHere + ` AND ` + ownRow("t") + `
 UNION ALL SELECT n.nspname || '.' || c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE ` + notHere + ` AND ` + ownRow("c") + `
 UNION ALL SELECT 'schema ' || n.nspname FROM pg_namespace n WHERE ` + notHere + ` AND ` + ownRow("n") + `
 UNION ALL SELECT 'extension ' || x.extname FROM pg_extension x WHERE ` + ownRow("x") + `
) o ORDER BY 1`

// Fence is what stood outside a migration's schema when it began.
type Fence struct {
	schema     string
	class, ids []uint32
	names      []string
	used       []int64
	open       []bool
}

// NewFence reads what is outside schema.
func NewFence(ctx context.Context, tx pgx.Tx, schema string) (*Fence, error) {
	f := &Fence{schema: schema}
	if err := tx.QueryRow(ctx, OutsideSQL, schema).Scan(&f.class, &f.ids, &f.names, &f.used, &f.open); err != nil {
		return nil, fmt.Errorf("reading what is outside schema %s: %w", schema, err)
	}
	return f, nil
}

// kept refuses what the migration did when it reached outside the fence. The
// message gives the savepoint a number, which is after every one the migration
// wrote with; both are undone.
func (f *Fence) kept(ctx context.Context, tx pgx.Tx) error {
	for _, sql := range []string{"SAVEPOINT reached", "SELECT pg_catalog.pg_logical_emit_message(true, 'mcp-data-platform', '')"} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return fmt.Errorf("numbering what the migration wrote: %w", err)
		}
	}
	rows, err := tx.Query(ctx, TouchedSQL, f.schema, f.class, f.ids, f.names, f.used, f.open)
	if err != nil {
		return fmt.Errorf("reading what the migration reached: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("reading what the migration reached: %w", err)
	}
	if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT reached"); err != nil {
		return fmt.Errorf("undoing the platform's own savepoint: %w", err)
	}
	return f.reaches(names)
}

// written refuses SQL that writes the name of something outside the fence,
// before any of it runs: a sequence it advances stays advanced, and a function
// it makes is only read when somebody calls it.
func (f *Fence) written(sql string) error {
	written, names := pglint.Names(sql), []string{}
	for i, name := range f.names {
		if !f.open[i] && written[strings.ToLower(name)] && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return f.reaches(names)
}

// reaches is the refusal of a migration that reaches names, nil for none.
func (f *Fence) reaches(names []string) error {
	if len(names) == 0 {
		return nil
	}
	said := strings.Join(names[:min(len(names), maxOutside)], ", ")
	if more := len(names) - maxOutside; more > 0 {
		said += fmt.Sprintf(" and %d more", more)
	}
	return &OutsideError{Schema: f.schema, Why: "reaches " + said + ", which is not in schema " + f.schema}
}

// Held runs sql and refuses it, undone, when it reached outside the fence.
func (f *Fence) Held(ctx context.Context, tx pgx.Tx, sql string) error {
	if _, err := tx.Exec(ctx, "SAVEPOINT confined"); err != nil {
		return fmt.Errorf("beginning a confined migration: %w", err)
	}
	failed := f.through(ctx, tx, sql)
	if failed != nil {
		// What the server says of a failure can quote a row (RAISE with a
		// value it read), so it is passed on only when no row outside was
		// read. PostgreSQL's count of what was read outlives the rollback.
		if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT confined"); err != nil {
			return fmt.Errorf("undoing a migration that failed: %w", err)
		}
	}
	if err := SetPath(ctx, tx, OwnPath, true); err != nil {
		return err
	}
	if err := f.kept(ctx, tx); err != nil {
		return err
	}
	return failed
}

// through runs sql with its schema's path. What is left for the end of the
// transaction (a deferred trigger) runs with it, before the check and not
// after.
func (f *Fence) through(ctx context.Context, tx pgx.Tx, sql string) error {
	if err := SetPath(ctx, tx, SearchPath(f.schema), true); err != nil {
		return err
	}
	if err := PlainStrings(ctx, tx, true); err != nil {
		return err
	}
	if err := scriptEach(ctx, tx, sql); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "SET CONSTRAINTS ALL IMMEDIATE"); err != nil {
		return fmt.Errorf("checking what waits for the end of the transaction: %w", err)
	}
	return nil
}
