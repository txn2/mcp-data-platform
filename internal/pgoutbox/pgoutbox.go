// Package pgoutbox is the SQL of an outbox table, with no connection: the
// migration that creates one (the outbox template), its name and its channel,
// and the statements a drain runs.
package pgoutbox

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Outbox columns, as the outbox template creates them.
const (
	outboxColID      = "id"
	outboxColTable   = "source_table"
	outboxColOp      = "op"
	outboxColPayload = "payload"
	outboxColCreated = "created_at"
)

// MaxChannelBytes is the longest channel name PostgreSQL takes: an
// identifier, NAMEDATALEN-1 bytes.
const MaxChannelBytes = 63

// DrainSQL is what a drain of the outbox ident runs: the read of its oldest
// rows, locking them and skipping the ones another session holds, and the
// delete of the rows it filed.
func DrainSQL(ident string) (sel, del string) {
	sel = fmt.Sprintf("/* mcp-data-platform */ SELECT %s, %s, %s, %s::text, %s FROM %s ORDER BY %s LIMIT $1::int FOR UPDATE SKIP LOCKED",
		outboxColID, outboxColTable, outboxColOp, outboxColPayload, outboxColCreated, ident, outboxColID)
	del = fmt.Sprintf("/* mcp-data-platform */ DELETE FROM %s WHERE %s = ANY($1::bigint[])", ident, outboxColID)
	return sel, del
}

// lowercaseName is an unquoted lowercase PostgreSQL identifier.
var lowercaseName = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// splitTable reads "schema.table", or a bare table in defaultSchema, as two
// lowercase identifiers.
func splitTable(name, defaultSchema string) (schema, table string, err error) {
	schema, table, qualified := strings.Cut(strings.TrimSpace(name), ".")
	if !qualified {
		schema, table = defaultSchema, schema
	}
	if !lowercaseName.MatchString(schema) || !lowercaseName.MatchString(table) {
		return "", "", fmt.Errorf("appdb: %q is not a table named by lowercase identifiers, as schema.table", name)
	}
	return schema, table, nil
}

// Channel is the channel an outbox's trigger notifies and its webhook
// source listens on: the table's qualified name.
func Channel(schema, table string) string { return schema + "." + table }

// Identifier is an outbox table, named "schema.table", as SQL: its two
// identifiers checked and quoted. It refuses a name whose channel PostgreSQL
// would not take.
func Identifier(name string) (string, error) {
	schema, table, err := splitTable(name, "")
	if err != nil {
		return "", err
	}
	if len(Channel(schema, table)) > MaxChannelBytes {
		return "", fmt.Errorf("appdb: outbox %s.%s is longer than the %d bytes a notification channel takes", schema, table, MaxChannelBytes)
	}
	return pgx.Identifier{schema, table}.Sanitize(), nil
}

// Template is the migration that creates an outbox table in schema,
// the trigger function that writes a changed row to it and, when notify is
// set, notifies its channel, and a trigger on each table in capture (a bare
// name is in schema).
// down removes the triggers, the function and the table.
//
// It names nothing in schema with the schema (#2709): an application's
// migration applies to every environment's schema with the search path set
// to it, so the outbox, the function and a bare capture land in the schema
// the migration is applied to. The function pins that search path (SET
// search_path FROM CURRENT), so a write by any session reaches its own
// environment's outbox, and notifies its own environment's channel
// (current_schema() and the table, which is Channel in that schema).
func Template(schema, table string, capture []string, notify bool) (up, down string, err error) {
	if _, err := Identifier(schema + "." + table); err != nil {
		return "", "", err
	}
	ident := pgx.Identifier{table}.Sanitize()
	fn := pgx.Identifier{table + "_capture"}.Sanitize()
	trigger := pgx.Identifier{table + "_capture"}.Sanitize()
	var u, d strings.Builder
	fmt.Fprintf(&u, `CREATE TABLE %s (
    %s bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    %s text NOT NULL,
    %s text NOT NULL,
    %s jsonb NOT NULL,
    %s timestamptz NOT NULL DEFAULT now()
);
CREATE FUNCTION %s() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $outbox$
BEGIN
    INSERT INTO %s (%s, %s, %s)
    VALUES (TG_TABLE_SCHEMA || '.' || TG_TABLE_NAME, TG_OP, to_jsonb(CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END));
%s    RETURN NULL;
END
$outbox$;
`, ident, outboxColID, outboxColTable, outboxColOp, outboxColPayload, outboxColCreated,
		fn, ident, outboxColTable, outboxColOp, outboxColPayload, notifyLine(table, notify))
	for _, name := range capture {
		cs, ct, err := splitTable(name, schema)
		if err != nil {
			return "", "", err
		}
		target := pgx.Identifier{ct}.Sanitize()
		if cs != schema {
			target = pgx.Identifier{cs, ct}.Sanitize()
		}
		fmt.Fprintf(&u, "CREATE TRIGGER %s AFTER INSERT OR UPDATE OR DELETE ON %s FOR EACH ROW EXECUTE FUNCTION %s();\n", trigger, target, fn)
		fmt.Fprintf(&d, "DROP TRIGGER IF EXISTS %s ON %s;\n", trigger, target)
	}
	fmt.Fprintf(&d, "DROP FUNCTION IF EXISTS %s();\nDROP TABLE IF EXISTS %s;\n", fn, ident)
	return u.String(), d.String(), nil
}

// notifyLine is the capture function's notification of the outbox channel,
// or nothing when notify is off. A transaction that notifies takes a lock
// held across every notifying commit, which serializes a table written by
// many sessions at once; without it the source's poll alone finds the rows.
func notifyLine(table string, notify bool) string {
	if !notify {
		return ""
	}
	return "    PERFORM pg_notify(current_schema() || '." + table + "', '');\n"
}
