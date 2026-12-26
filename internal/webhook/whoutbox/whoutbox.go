// Package whoutbox reads which tables of an application database are an outbox
// a webhook source could read, what the connection's user is missing on each,
// and how many rows wait in them (#3493, #3496). It reads names, rights,
// counts and times, and nothing of a row.
package whoutbox

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/pgoutbox"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// Querier runs one reading statement as a connection's user.
// *postgres.Toolkit satisfies it.
type Querier interface {
	Query(ctx context.Context, s postgres.Statement) (*postgres.Result, error)
}

const (
	// maxTables bounds the tables listed, outboxes first.
	maxTables = 500
	// maxCounted bounds the rows of one outbox that are counted.
	maxCounted = 10_000
	// timeoutSeconds bounds each statement: a person waits for the answer.
	timeoutSeconds = 15
)

// Why a table cannot be read, in the words the page shows beside it.
const (
	whyColumns = "Not an outbox: it has other columns"
	whyName    = "Its name has capital letters or is too long"
	whySelect  = "The user of the connection may not read it"
	whyDelete  = "The user of the connection may not delete rows in it"
)

// Table is one table of the database.
type Table struct {
	Name string `json:"name" example:"public.outbox"`
	// Outbox is whether it has an outbox's columns, Usable whether a source
	// can read it now, and Why what is missing when it cannot.
	Outbox bool   `json:"outbox"`
	Usable bool   `json:"usable"`
	Why    string `json:"why,omitempty"`
	// Waiting are the rows it holds, nil where they cannot be read.
	Waiting *Waiting `json:"waiting,omitempty"`
}

// Waiting is what an outbox holds that is not an event yet.
type Waiting struct {
	Rows int64 `json:"rows"`
	// More is set when there are more than Rows, which stops at 10,000.
	More bool `json:"more"`
	// Oldest is when the oldest of them was written, nil when there is none.
	Oldest *time.Time `json:"oldest"`
}

// listSQL is each table the user may name, and whether it has the outbox's
// columns, those DrainSQL reads.
const listSQL = `/* mcp-data-platform */
WITH t AS (
  SELECT c.oid, n.nspname || '.' || c.relname AS name,
         (SELECT COUNT(*) FROM pg_attribute a
           WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
             AND CASE a.attname
                   WHEN 'id' THEN a.atttypid IN ('int8'::regtype, 'int4'::regtype)
                   WHEN 'source_table' THEN a.atttypid IN ('text'::regtype, 'varchar'::regtype)
                   WHEN 'op' THEN a.atttypid IN ('text'::regtype, 'varchar'::regtype)
                   WHEN 'payload' THEN a.atttypid IN ('jsonb'::regtype, 'json'::regtype, 'text'::regtype)
                   WHEN 'created_at' THEN a.atttypid = 'timestamptz'::regtype
                   ELSE FALSE END) = 5 AS outbox
    FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
   WHERE c.relkind IN ('r', 'p') AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
     AND has_schema_privilege(n.oid, 'USAGE')),
picked AS (SELECT * FROM t ORDER BY outbox DESC, name LIMIT %d)
SELECT COALESCE(json_agg(json_build_object('name', name, 'outbox', outbox,
         'read', has_table_privilege(oid, 'SELECT'), 'remove', has_table_privilege(oid, 'DELETE'))
         ORDER BY outbox DESC, name), '[]')::text
  FROM picked`

type found struct {
	Name   string `json:"name"`
	Outbox bool   `json:"outbox"`
	Read   bool   `json:"read"`
	Remove bool   `json:"remove"`
}

// List is the tables of connection's database, outboxes first, with the rows
// waiting in each a source could read. more reports that there are more tables
// than are listed.
func List(ctx context.Context, q Querier, connection string) (tables []Table, more bool, err error) {
	var all []found
	if err := one(ctx, q, connection, fmt.Sprintf(listSQL, maxTables+1), &all); err != nil {
		return nil, false, err
	}
	if len(all) > maxTables {
		all, more = all[:maxTables], true
	}
	tables = make([]Table, 0, len(all))
	usable := []string{}
	for _, f := range all {
		t := Table{Name: f.Name, Outbox: f.Outbox, Why: why(f)}
		if t.Usable = t.Why == ""; t.Usable {
			usable = append(usable, f.Name)
		}
		tables = append(tables, t)
	}
	waiting, err := Count(ctx, q, connection, usable)
	if err != nil {
		return nil, false, err
	}
	for i := range tables {
		if w, ok := waiting[tables[i].Name]; ok {
			tables[i].Waiting = &w
		}
	}
	return tables, more, nil
}

// why is what stops a source from reading a table, "" when nothing does.
func why(f found) string {
	if !f.Outbox {
		return whyColumns
	}
	if _, err := pgoutbox.Identifier(f.Name); err != nil {
		return whyName
	}
	switch {
	case !f.Read:
		return whySelect
	case !f.Remove:
		return whyDelete
	}
	return ""
}

// Count is the rows waiting in each of the outboxes named, read in one
// statement.
func Count(ctx context.Context, q Querier, connection string, outboxes []string) (map[string]Waiting, error) {
	out := make(map[string]Waiting, len(outboxes))
	if len(outboxes) == 0 {
		return out, nil
	}
	parts := make([]string, 0, len(outboxes))
	for i, name := range outboxes {
		ident, err := pgoutbox.Identifier(name)
		if err != nil {
			return nil, err
		}
		parts = append(parts, fmt.Sprintf(
			"SELECT %d AS i, COUNT(*) AS n, MIN(created_at) AS oldest FROM (SELECT created_at FROM %s ORDER BY id LIMIT %d) q%d",
			i, ident, maxCounted+1, i))
	}
	var rows []struct {
		I      int        `json:"i"`
		N      int64      `json:"n"`
		Oldest *time.Time `json:"oldest"`
	}
	if err := one(ctx, q, connection, "/* mcp-data-platform */ SELECT json_agg(w)::text FROM ("+strings.Join(parts, " UNION ALL ")+") w", &rows); err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[outboxes[r.I]] = Waiting{Rows: min(r.N, maxCounted), More: r.N > maxCounted, Oldest: r.Oldest}
	}
	return out, nil
}

// one runs sql, which answers one row of one JSON text, into out.
func one(ctx context.Context, q Querier, connection, sql string, out any) error {
	res, err := q.Query(ctx, postgres.Statement{Connection: connection, SQL: sql, TimeoutSeconds: timeoutSeconds})
	if err != nil {
		return fmt.Errorf("reading the tables of %s: %w", connection, err)
	}
	if len(res.Rows) != 1 || len(res.Rows[0]) != 1 {
		return fmt.Errorf("reading the tables of %s: the database answered %d rows", connection, len(res.Rows))
	}
	text, ok := res.Rows[0][0].(string)
	if !ok {
		return fmt.Errorf("reading the tables of %s: the database answered no text", connection)
	}
	if err := json.Unmarshal([]byte(text), out); err != nil {
		return fmt.Errorf("reading the tables of %s: %w", connection, err)
	}
	return nil
}
