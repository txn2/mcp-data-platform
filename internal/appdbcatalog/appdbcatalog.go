// Package appdbcatalog lists what an application database holds for the pages
// that work on it: the names of its tables and columns, for the console
// (#3469), and its schemas, each with its migrations and the application and
// environments that use it (#3468).
package appdbcatalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// Querier runs one read-only statement on an application database as the
// connection's own login: the postgres toolkit.
type Querier interface {
	Query(ctx context.Context, s postgres.Statement) (*postgres.Result, error)
}

// read runs a statement that answers one JSON value: a result of rows is held
// to the connection's max_rows, which would cut a list of names.
func read(ctx context.Context, q Querier, stmt postgres.Statement, into any) error {
	res, err := q.Query(ctx, stmt)
	if err != nil {
		return err
	}
	if len(res.Rows) != 1 || len(res.Rows[0]) != 1 {
		return errors.New("the database did not answer with a list")
	}
	text, _ := res.Rows[0][0].(string)
	if err := json.Unmarshal([]byte(text), into); err != nil {
		return errors.New("the list of the database could not be read")
	}
	return nil
}

// Name is a table or a column that can be put into a query.
type Name struct {
	Schema string `json:"schema" example:"public"`
	Table  string `json:"table" example:"orders"`
	// Column is "" for the table itself.
	Column string `json:"column,omitempty" example:"customer_id"`
	// Type is a column's type, or what a table is: table or view.
	Type string `json:"type" example:"bigint"`
	// Text is what goes into the query: quoted where it has to be, and with
	// its schema where the connection would not find it without.
	Text string `json:"text" example:"customer_id"`
}

// MaxNames is the most names one search answers.
const MaxNames = 200

// namesSQL finds tables by $1 in their name, then columns by it in
// table.column. $2 is one more than are answered, which tells that there are
// more.
const namesSQL = `/* mcp-data-platform */ WITH t AS (
 SELECT c.oid, n.nspname::text AS schema, c.relname::text AS tbl, CASE WHEN c.relkind IN ('v', 'm') THEN 'view' ELSE 'table' END AS type,
  CASE WHEN pg_table_is_visible(c.oid) THEN '' ELSE quote_ident(n.nspname) || '.' END || quote_ident(c.relname) AS txt, pg_table_is_visible(c.oid) AS near
 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
 WHERE c.relkind IN ('r', 'p', 'f', 'v', 'm') AND NOT c.relispartition AND n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
), found AS (
 (SELECT 0 AS part, near, schema, tbl, 0 AS nr, NULL::text AS col, type, txt FROM t WHERE strpos(lower(schema || '.' || tbl), lower($1::text)) > 0
  ORDER BY near DESC, tbl, schema LIMIT $2::int8)
 UNION ALL
 (SELECT 1, t.near, t.schema, t.tbl, a.attnum::int4, a.attname::text, format_type(a.atttypid, a.atttypmod), quote_ident(a.attname)
  FROM t JOIN pg_attribute a ON a.attrelid = t.oid
  WHERE a.attnum > 0 AND NOT a.attisdropped AND strpos(lower(t.tbl || '.' || a.attname), lower($1::text)) > 0
  ORDER BY t.near DESC, t.tbl, t.schema, a.attnum LIMIT $2::int8)
), first AS (SELECT * FROM found ORDER BY part, near DESC, tbl, schema, nr LIMIT $2::int8)
SELECT COALESCE(json_agg(json_build_object('schema', schema, 'table', tbl, 'column', COALESCE(col, ''), 'type', type, 'text', txt)
 ORDER BY part, near DESC, tbl, schema, nr), '[]')::text AS names FROM first`

// Names finds the tables and columns search is in, the tables first, and says
// whether there are more than it answers.
func Names(ctx context.Context, q Querier, connection, search string) (names []Name, more bool, err error) {
	names = []Name{}
	if err := read(ctx, q, postgres.Statement{Connection: connection, SQL: namesSQL, Params: []any{strings.TrimSpace(search), MaxNames + 1}}, &names); err != nil {
		return nil, false, err
	}
	if len(names) > MaxNames {
		return names[:MaxNames], true, nil
	}
	return names, false, nil
}

// Schema is a schema of an application database.
type Schema struct {
	Name string `json:"name" example:"public"`
	// Exists is false for a schema that an application has and no release has
	// created yet.
	Exists bool `json:"exists"`
	Tables int  `json:"tables" example:"11"`
	// Migrations is how many the platform keeps for it. Those of an
	// environment's schema are the ones of its application.
	Migrations int `json:"migrations" example:"8"`
	// Application is the one that has the schema, nil for none: new migrations
	// are refused until one does.
	Application *Holder `json:"application"`
}

// Holder is the application a schema belongs to.
type Holder struct {
	ID   string `json:"id" example:"app_01J9..."`
	Name string `json:"name" example:"store-app"`
	// Environments run in the schema. None for an application without
	// environments.
	Environments []string `json:"environments" example:"prod"`
}

// schemasSQL is every schema of the database but PostgreSQL's own and $1, the
// one with the record of the migrations.
const schemasSQL = `/* mcp-data-platform */ SELECT COALESCE(json_agg(json_build_object('name', name, 'exists', true, 'tables', tables) ORDER BY name), '[]')::text AS schemas
FROM (SELECT n.nspname::text AS name, count(c.oid) AS tables FROM pg_namespace n
 LEFT JOIN pg_class c ON c.relnamespace = n.oid AND c.relkind IN ('r', 'p', 'f') AND NOT c.relispartition
 WHERE n.nspname NOT LIKE 'pg\_%' AND n.nspname NOT IN ('information_schema', $1::text) GROUP BY n.nspname) s`

// keptSQL is the schemas of connection $1 the platform knows: the ones with
// migrations, an application's own, and the ones of its environments.
const keptSQL = `WITH kept AS (SELECT schema_name, count(*) AS n FROM appdb_migrations WHERE connection = $1 GROUP BY schema_name),
	held AS (SELECT a.id, a.name, a.schema_name AS own, a.schema_name FROM applications a WHERE a.connection = $1 AND a.schema_name <> ''
		UNION SELECT a.id, a.name, a.schema_name, e.schema_name FROM applications a JOIN application_environments e ON e.application_id = a.id
			WHERE a.connection = $1 AND a.schema_name <> '' AND e.schema_name <> '')
	SELECT COALESCE(h.schema_name, k.schema_name), COALESCE(own.n, k.n, 0), COALESCE(h.id, ''), COALESCE(h.name, ''),
		ARRAY(SELECT e.name FROM application_environments e WHERE e.application_id = h.id
			AND COALESCE(NULLIF(e.schema_name, ''), h.own) = h.schema_name ORDER BY e.position)
	FROM held h FULL JOIN kept k ON k.schema_name = h.schema_name LEFT JOIN kept own ON own.schema_name = h.own`

// Schemas is every schema of the database with what the platform knows of it.
// ledger is the schema the record of the migrations is in, which is not one of
// them.
func Schemas(ctx context.Context, q Querier, db *sql.DB, connection, ledger string) ([]Schema, error) {
	out := []Schema{}
	if err := read(ctx, q, postgres.Statement{Connection: connection, SQL: schemasSQL, Params: []any{ledger}}, &out); err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, keptSQL, connection)
	if err != nil {
		return nil, fmt.Errorf("reading which schemas have migrations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var s Schema
		h := Holder{Environments: []string{}}
		if err := rows.Scan(&s.Name, &s.Migrations, &h.ID, &h.Name, pq.Array(&h.Environments)); err != nil {
			return nil, fmt.Errorf("reading which schemas have migrations: %w", err)
		}
		i := slices.IndexFunc(out, func(x Schema) bool { return x.Name == s.Name })
		if i < 0 {
			out, i = append(out, s), len(out)
		}
		out[i].Migrations = s.Migrations
		if h.ID != "" {
			out[i].Application = &h
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading which schemas have migrations: %w", err)
	}
	slices.SortFunc(out, func(a, b Schema) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}
