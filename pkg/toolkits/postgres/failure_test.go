package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/pgmigration"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// threeStatements is a migration whose second statement names a column that
// does not exist.
const threeStatements = `-- shipping
CREATE TABLE orders (id int, ship_date date);
/* the report */
CREATE VIEW late_orders AS SELECT id FROM orders WHERE shipped_at > promised_at
  ORDER BY id;
CREATE INDEX orders_ship ON orders (ship_date)`

func missingColumn() *pgconn.PgError {
	return &pgconn.PgError{
		Code: "42703", Message: `column "shipped_at" does not exist`,
		Hint: `Perhaps you meant to reference the column "orders.ship_date".`,
	}
}

func TestMigrationFailureNamesTheStatement(t *testing.T) {
	c := &conn{cfg: Config{ConnectionName: "shop"}}
	at := func(text string) int32 {
		i := strings.Index(threeStatements, text)
		require.GreaterOrEqual(t, i, 0)
		return int32(i + 1) // #nosec G115 -- a test's short SQL
	}
	for name, tc := range map[string]struct {
		sql       string
		err       error
		n, of     int
		firstLine string
	}{
		"the one after those that ran": {
			threeStatements, &pgmigration.ScriptError{Done: 1, Err: missingColumn()}, 2, 3,
			"CREATE VIEW late_orders AS SELECT id FROM orders WHERE shipped_at > promised_at",
		},
		"none ran, and the position is in the third": {
			threeStatements, &pgmigration.ScriptError{Err: &pgconn.PgError{Code: "42601", Position: at("INDEX")}}, 3, 3,
			"CREATE INDEX orders_ship ON orders (ship_date)",
		},
		"none ran, and the server gave no position": {
			threeStatements, &pgmigration.ScriptError{Err: &pgconn.PgError{Code: "42501"}}, 1, 3, "CREATE TABLE orders (id int, ship_date date)",
		},
		"not while a script ran":       {threeStatements, missingColumn(), 0, 0, ""},
		"more ran than were counted":   {"SELECT 1", &pgmigration.ScriptError{Done: 1, Err: missingColumn()}, 0, 0, ""},
		"a password in the first line": {"CREATE ROLE r PASSWORD 'hunter2'", &pgmigration.ScriptError{Err: missingColumn()}, 1, 1, "CREATE ROLE r PASSWORD '[REDACTED]'"},
	} {
		err := c.migrationFailed(context.Background(), 4, tc.sql, tc.err)
		f := MigrationFailureOf(err)
		require.NotNil(t, f, name)
		assert.Equal(t, 4, f.Migration, name)
		assert.Equal(t, tc.n, f.Statement, name)
		assert.Equal(t, tc.of, f.Statements, name)
		assert.Equal(t, tc.firstLine, f.SQL, name)
	}
	assert.Nil(t, MigrationFailureOf(errors.New("plain")))
	assert.Nil(t, MigrationFailureOf(c.migrationFailed(context.Background(), 1, "SELECT 1", errors.New("connection reset"))),
		"a lost connection is not the server refusing a statement")
}

// schemaText is every text block of a refused manage_schema call, and the
// error envelope and the rest of its structured content apart.
func schemaText(ctx context.Context, t *testing.T, tk *Toolkit, in schemaInput) (blocks []string, envelope, beside string) {
	t.Helper()
	in.Connection = "shop"
	res, _, err := tk.handleSchema(ctx, &mcp.CallToolRequest{}, in)
	require.NoError(t, err)
	require.True(t, res.IsError)
	for _, c := range res.Content {
		text, ok := c.(*mcp.TextContent)
		require.True(t, ok)
		blocks = append(blocks, text.Text)
	}
	raw, ok := res.StructuredContent.(json.RawMessage)
	if !ok {
		return blocks, "", ""
	}
	var parts map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &parts))
	return blocks, string(parts["error"]), string(parts["failure"])
}

func callerCtx(email string, admin bool) context.Context {
	return mcpcontext.WithCaller(context.Background(), mcpcontext.Caller{UserID: "u", Email: email, IsAdmin: admin})
}

// TestAddAnswersWhatTheServerSaid: the author of the schema's migrations, an
// administrator, a persona that applies and whoever the platform says may
// read them are told what the server said, the statement and the extensions;
// anyone else the SQLSTATE summary, which is all the first block, the
// envelope and the history ever hold.
func TestAddAnswersWhatTheServerSaid(t *testing.T) {
	setup := func(code string, pg *pgconn.PgError) (*Toolkit, *memStore) {
		pg.Code = code
		cfg := baseConfig()
		cfg.SchemaApplyPersonas = []string{"builder"}
		tk, store := schemaToolkit(&fakeLedger{exists: true, extensions: []string{"citext", "plpgsql"}}, cfg)
		first := migration(1, "CREATE TABLE a (id int)", "", true)
		first.Author = "author@example.com"
		store.migrations = []Migration{first}
		tk.scratchHook = func(name string, cfg Config) (*Toolkit, error) {
			sess := &fakeSession{
				ledger:      fakeLedger{exists: true, extensions: []string{"plpgsql"}},
				txScriptErr: map[int]error{1: &pgmigration.ScriptError{Done: 1, Err: pg}},
			}
			cfg.ConnectionName, cfg.LedgerSchema = name, DefaultLedgerSchema
			return &Toolkit{name: name, connections: map[string]*conn{name: {
				cfg: cfg, types: newTypeCache(), ledgerQ: &sess.ledger,
				openSession: func(context.Context) (session, error) { return sess, nil },
			}}}, nil
		}
		return tk, store
	}
	in := schemaInput{Command: schemaAdd, Version: 2, Name: "late orders", Up: threeStatements}
	said := []string{"shipped_at", "Perhaps you meant", "late_orders"}

	for name, ctx := range map[string]context.Context{
		"administrator":   callerCtx("admin@example.com", true),
		"author":          callerCtx("author@example.com", false),
		"applies":         mcpcontext.WithPersona(callerCtx("builder@example.com", false), "builder"),
		"platform's read": callerCtx("owner@example.com", false),
	} {
		tk, store := setup("42703", missingColumn())
		tk.SetMigrationReaders(func(ctx context.Context, connection, schema string) bool {
			caller, _ := mcpcontext.GetCaller(ctx)
			return caller.Email == "owner@example.com" && connection == "shop" && schema == DefaultSchema
		})
		blocks, envelope, beside := schemaText(ctx, t, tk, in)
		require.Len(t, blocks, 2, name)
		assert.True(t, strings.HasPrefix(blocks[1], "migration 2 failed: statement 2 of 3 (42703, undefined_column)\n"), blocks[1])
		assert.NotContains(t, blocks[1], "Extensions", "an undefined column is not an extension's")
		assert.Contains(t, blocks[0], "SQLSTATE 42703")
		for _, s := range said {
			assert.Contains(t, blocks[1], s, name)
			assert.Contains(t, beside, s, name)
			assert.NotContains(t, blocks[0], s, name)
			assert.NotContains(t, envelope, s, name)
		}
		assert.Len(t, store.migrations, 1, "nothing saved")
		assert.Empty(t, store.events)
	}

	for name, ctx := range map[string]context.Context{
		"another person": callerCtx("other@example.com", false),
		"no caller":      context.Background(),
	} {
		tk, _ := setup("42703", missingColumn())
		blocks, envelope, beside := schemaText(ctx, t, tk, in)
		all := strings.Join(blocks, "\n") + envelope + beside
		assert.Contains(t, all, "SQLSTATE 42703", name)
		for _, s := range said {
			assert.NotContains(t, all, s, name)
		}
	}
	tk, store := setup("42703", missingColumn())
	store.err = errors.New("store down")
	assert.False(t, tk.wroteEvery(callerCtx("author@example.com", false), schemaInput{Connection: "shop", Schema: DefaultSchema}))

	// An undefined object lists the extensions the test database lacks.
	for _, code := range []string{"42704", "42883", "42P01", "3F000"} {
		tk, _ := setup(code, missingColumn())
		blocks, _, _ := schemaText(callerCtx("admin@example.com", true), t, tk, in)
		assert.Contains(t, blocks[1], "Extensions shop has and the test database does not: citext", code)
	}
}

// TestApplyAndDownAnswerWhatTheServerSaid: both tell the caller, keep the
// history value-free, and a plan's answer names the SQLSTATE alone.
func TestApplyAndDownAnswerWhatTheServerSaid(t *testing.T) {
	duplicate := &pgconn.PgError{Code: "23505", Message: "could not create unique index", Detail: "Key (email)=(marker3180@example.com) is duplicated."}
	admin := callerCtx("admin@example.com", true)
	m := migration(1, "CREATE UNIQUE INDEX one_email ON users (email)", "DROP INDEX one_email", true)
	for _, command := range []string{schemaApply, schemaDown, schemaPlan} {
		sess := &fakeSession{ledger: fakeLedger{exists: true}, txScriptErr: map[int]error{0: &pgmigration.ScriptError{Err: duplicate}}}
		if command == schemaDown {
			sess.ledger.applied = []Applied{{Version: 1, Checksum: m.Checksum}}
		}
		tk := liveToolkit(sess, baseConfig())
		store := &memStore{migrations: []Migration{m}}
		tk.SetMigrationStore(store)
		blocks, envelope, _ := schemaText(admin, t, tk, schemaInput{Command: command})
		for _, sink := range []string{blocks[0], envelope, fmt.Sprintf("%+v", store.events)} {
			assert.NotContains(t, sink, "marker3180", command)
			assert.NotContains(t, sink, "could not create", command)
			assert.NotContains(t, sink, "one_email", command)
		}
		if command == schemaPlan {
			assert.Len(t, blocks, 1, "a plan runs on the live rows and asks no grant")
			continue
		}
		require.Len(t, blocks, 2, command)
		assert.Contains(t, blocks[1], "Key (email)=(marker3180@example.com) is duplicated.", command)
		assert.Contains(t, blocks[1], "migration 1 failed: statement 1 of 1 (23505, unique_violation)", command)
		assert.Contains(t, blocks[1], "INDEX", command)
		assert.Equal(t, 1, store.eventsOf(EventFailed), command)
	}
}
