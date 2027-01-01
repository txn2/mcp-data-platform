// Package pgplan reads what migrations do to a database's structure from the
// transaction they were tried in (#3468): each table, column, rule, index,
// view, sequence, function, trigger and policy that is new, changed or gone.
//
// PostgreSQL's catalogs do not say which of the two a row written by the
// transaction is, so the reading has two halves: Read inside the transaction,
// and Settle after it was rolled back, which looks up what was there before.
package pgplan

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
)

// The changes an object is reported with.
const (
	New     = "new"
	Changed = "changed"
	Removed = "removed"
)

// kindTable and kindColumn are the kinds Settle tells apart.
const (
	kindTable  = "table"
	kindColumn = "column"
)

// Object is one thing the migrations made, changed or removed.
type Object struct {
	// Kind is table, column, constraint, index, view, materialized_view,
	// sequence, function, trigger or policy.
	Kind   string `json:"kind"`
	Schema string `json:"schema"`
	// Table is the table a column, constraint, index, trigger or policy is of.
	Table string `json:"table,omitempty"`
	Name  string `json:"name"`
	// Change is new, changed or removed.
	Change string `json:"change"`
	// Definition is a column's type or a rule's text, as it is afterwards.
	Definition string `json:"definition,omitempty"`

	class, id uint32
	sub       int32
	wrote     string
	gone      bool
}

// Querier runs a statement: a transaction, or the connection it ran on.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// objectsSQL is every object of the database that a migration can make, with
// the transaction that last wrote its row. An index that a constraint made is
// left out: the constraint is named.
const objectsSQL = `/* mcp-data-platform */ SELECT classid::oid, objid, sub, kind, schema, tbl, name, def, wrote::text FROM (
 SELECT 'pg_class'::regclass AS classid, c.oid AS objid, 0 AS sub, c.xmin AS wrote, c.relnamespace AS nsp,
  CASE c.relkind WHEN 'v' THEN 'view' WHEN 'm' THEN 'materialized_view' WHEN 'S' THEN 'sequence' WHEN 'i' THEN 'index'
   WHEN 'I' THEN 'index' ELSE 'table' END AS kind, COALESCE(t.relname, '')::text AS tbl, c.relname::text AS name, ''::text AS def
  FROM pg_class c LEFT JOIN pg_index i ON i.indexrelid = c.oid LEFT JOIN pg_class t ON t.oid = i.indrelid
  WHERE c.relkind IN ('r', 'p', 'f', 'v', 'm', 'S', 'i', 'I') AND NOT EXISTS (SELECT 1 FROM pg_constraint o WHERE o.conindid = c.oid AND o.contype IN ('p', 'u', 'x'))
 UNION ALL SELECT 'pg_class'::regclass, a.attrelid, a.attnum, a.xmin, c.relnamespace, 'column', c.relname, a.attname,
  CASE WHEN a.attisdropped THEN '' ELSE format_type(a.atttypid, a.atttypmod) || CASE WHEN a.attnotnull THEN ' NOT NULL' ELSE '' END END
  FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid WHERE a.attnum > 0 AND c.relkind IN ('r', 'p', 'f')
 UNION ALL SELECT 'pg_constraint'::regclass, o.oid, 0, o.xmin, o.connamespace, 'constraint', c.relname, o.conname, pg_get_constraintdef(o.oid)
  FROM pg_constraint o JOIN pg_class c ON c.oid = o.conrelid WHERE o.contype IN ('p', 'u', 'c', 'f', 'x')
 UNION ALL SELECT 'pg_proc'::regclass, p.oid, 0, p.xmin, p.pronamespace, 'function', '', p.proname || '(' || pg_get_function_identity_arguments(p.oid) || ')', ''
  FROM pg_proc p
 UNION ALL SELECT 'pg_trigger'::regclass, g.oid, 0, g.xmin, c.relnamespace, 'trigger', c.relname, g.tgname, ''
  FROM pg_trigger g JOIN pg_class c ON c.oid = g.tgrelid WHERE NOT g.tgisinternal
 UNION ALL SELECT 'pg_policy'::regclass, y.oid, 0, y.xmin, c.relnamespace, 'policy', c.relname, y.polname, ''
  FROM pg_policy y JOIN pg_class c ON c.oid = y.polrelid
) o JOIN (SELECT oid AS nsoid, nspname::text AS schema FROM pg_namespace) n ON n.nsoid = o.nsp
WHERE schema NOT IN ('pg_catalog', 'information_schema', 'pg_toast') AND `

// writtenSQL narrows objectsSQL to what was written by the current
// transaction or a later one: a block with an exception handler writes under
// a number of its own, after its transaction's (#3584). Settle leaves out what
// is there with the same number after the rollback, which others wrote.
const writtenSQL = `(wrote::text::int8 - txid_current() % 4294967296 + 4294967296) % 4294967296 < 2147483648`

// beforeSQL narrows it to the objects looked up after the rollback.
const beforeSQL = `objid = ANY($1::oid[])`

// goneSQL is what the transaction holds a lock on that is not there any more:
// to remove an object PostgreSQL locks it first.
const goneSQL = `/* mcp-data-platform */ SELECT DISTINCT COALESCE(l.classid, 'pg_class'::regclass::oid), COALESCE(l.objid, l.relation)
FROM pg_locks l WHERE l.pid = pg_backend_pid() AND l.granted AND l.mode = 'AccessExclusiveLock' AND l.database = (SELECT oid FROM pg_database WHERE datname = current_database())
 AND ((l.locktype = 'relation' AND NOT EXISTS (SELECT 1 FROM pg_class c WHERE c.oid = l.relation))
  OR (l.locktype = 'object' AND l.objsubid = 0 AND (
   (l.classid = 'pg_constraint'::regclass AND NOT EXISTS (SELECT 1 FROM pg_constraint o WHERE o.oid = l.objid))
   OR (l.classid = 'pg_proc'::regclass AND NOT EXISTS (SELECT 1 FROM pg_proc p WHERE p.oid = l.objid))
   OR (l.classid = 'pg_trigger'::regclass AND NOT EXISTS (SELECT 1 FROM pg_trigger g WHERE g.oid = l.objid))
   OR (l.classid = 'pg_policy'::regclass AND NOT EXISTS (SELECT 1 FROM pg_policy y WHERE y.oid = l.objid)))))`

// Read is what the open transaction wrote and removed. Settle finishes it.
func Read(ctx context.Context, tx Querier) ([]Object, error) {
	out, err := objects(ctx, tx, objectsSQL+writtenSQL)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, goneSQL)
	if err != nil {
		return nil, fmt.Errorf("reading what the migrations removed: %w", err)
	}
	gone, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Object, error) {
		o := Object{gone: true}
		if err := r.Scan(&o.class, &o.id); err != nil {
			return o, fmt.Errorf("a row: %w", err)
		}
		return o, nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading what the migrations removed: %w", err)
	}
	return append(out, gone...), nil
}

// Settle says of each object whether it was there before, on the connection
// whose transaction was rolled back, and orders them: a table before what is
// part of it. The columns, rules and indexes of a new or a removed table are
// left out, and so is what came and went within the transaction.
func Settle(ctx context.Context, conn Querier, read []Object) ([]Object, error) {
	ids := make([]uint32, len(read))
	for i, o := range read {
		ids[i] = o.id
	}
	rows, err := objects(ctx, conn, objectsSQL+beforeSQL, ids)
	if err != nil {
		return nil, err
	}
	before := make(map[key]Object, len(rows))
	for _, o := range rows {
		before[o.key()] = o
	}
	out, whole := []Object{}, map[string]bool{}
	for _, o := range read {
		if o, ok := settled(o, before); ok {
			out = append(out, o)
			if o.Kind == kindTable && o.Change != Changed {
				whole[o.Schema+"."+o.Name] = true
			}
		}
	}
	out = slices.DeleteFunc(out, func(o Object) bool { return o.Table != "" && whole[o.Schema+"."+o.Table] })
	out = joined(out)
	slices.SortStableFunc(out, func(a, b Object) int {
		return cmp.Or(
			cmp.Compare(a.Schema, b.Schema), cmp.Compare(cmp.Or(a.Table, a.Name), cmp.Or(b.Table, b.Name)),
			cmp.Compare(a.Table, b.Table), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name),
		)
	})
	return out, nil
}

// joined makes one change of what was removed and made again under its name, as
// PostgreSQL does with an index whose column changes its type.
func joined(objects []Object) []Object {
	type named struct{ kind, schema, table, name string }
	at, out := map[named]int{}, []Object{}
	for _, o := range objects {
		n := named{o.Kind, o.Schema, o.Table, o.Name}
		i, twice := at[n]
		if !twice {
			at[n] = len(out)
			out = append(out, o)
			continue
		}
		if out[i].Change == Removed {
			out[i] = o
		}
		out[i].Change = Changed
	}
	return out
}

// key is an object's address in the catalogs.
type key struct {
	class, id uint32
	sub       int32
}

func (o Object) key() key { return key{o.class, o.id, o.sub} }

// settled is o with its change, false for one that came and went, and for one
// the migrations did not write.
func settled(o Object, before map[key]Object) (Object, bool) {
	was, there := before[o.key()]
	switch {
	case !o.gone && there && was.wrote == o.wrote:
		return o, false
	case o.gone, o.Kind == kindColumn && o.Definition == "":
		// A removed column keeps its row without its name.
		was.Change, was.Definition = Removed, ""
		return was, there
	case !there:
		o.Change = New
	default:
		o.Change = Changed
	}
	return o, true
}

func objects(ctx context.Context, q Querier, sql string, args ...any) ([]Object, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("reading the structure: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Object, error) {
		var o Object
		if err := r.Scan(&o.class, &o.id, &o.sub, &o.Kind, &o.Schema, &o.Table, &o.Name, &o.Definition, &o.wrote); err != nil {
			return o, fmt.Errorf("a row: %w", err)
		}
		return o, nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading the structure: %w", err)
	}
	return out, nil
}

// Lock is a relation lock a planned migration took.
type Lock struct {
	Relation string `json:"relation"`
	Mode     string `json:"mode"`
}

// ChangesSQL reads the relations and columns whose catalog rows the current
// transaction wrote: what its DDL created or altered.
const ChangesSQL = `/* mcp-data-platform */ SELECT n.nspname || '.' || c.relname AS object FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.xmin::text = (txid_current() % 4294967296)::text AND n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
UNION
SELECT n.nspname || '.' || c.relname || '.' || a.attname FROM pg_attribute a
JOIN pg_class c ON c.oid = a.attrelid JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE a.attnum > 0 AND a.xmin::text = (txid_current() % 4294967296)::text
AND n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
ORDER BY 1`

// LocksSQL reads the relation locks this session holds, outside the system
// catalogs the reads themselves lock.
const LocksSQL = `/* mcp-data-platform */ SELECT n.nspname || '.' || c.relname, l.mode FROM pg_locks l
JOIN pg_class c ON c.oid = l.relation JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE l.pid = pg_backend_pid() AND l.locktype = 'relation' AND l.granted
AND n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
ORDER BY 1, 2`

// Effects reads the relations and columns the transaction created or altered
// and the relation locks it holds.
func Effects(ctx context.Context, tx Querier) (changed []string, locks []Lock, err error) {
	if changed, err = all(ctx, tx, ChangesSQL, pgx.RowTo[string]); err != nil {
		return nil, nil, fmt.Errorf("reading what the migrations changed: %w", err)
	}
	if locks, err = all(ctx, tx, LocksSQL, lockOf); err != nil {
		return nil, nil, fmt.Errorf("reading the locks of the migrations: %w", err)
	}
	return changed, locks, nil
}

func lockOf(r pgx.CollectableRow) (l Lock, err error) {
	if err := r.Scan(&l.Relation, &l.Mode); err != nil {
		return l, fmt.Errorf("a lock: %w", err)
	}
	return l, nil
}

// all is every row of sql, [] for none.
func all[T any](ctx context.Context, tx Querier, sql string, row pgx.RowToFunc[T]) ([]T, error) {
	rows, err := tx.Query(ctx, sql)
	if err != nil {
		return nil, fmt.Errorf("the query: %w", err)
	}
	out, err := pgx.AppendRows([]T{}, rows, row)
	if err != nil {
		return nil, fmt.Errorf("its rows: %w", err)
	}
	return out, nil
}
