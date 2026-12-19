package pgmigration

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStatements(t *testing.T) {
	sql := `CREATE TABLE a (s text DEFAULT 'x;y', "we;ird" int); -- a comment; COMMIT
CREATE FUNCTION f() RETURNS void AS $body$ BEGIN PERFORM 1; COMMIT; END $body$ LANGUAGE plpgsql;
/* nested /* COMMIT; */ still a comment; */ INSERT INTO a VALUES (E'it\'s; fine', 1);
DO $$ BEGIN RAISE NOTICE 'x;'; END $$;
SELECT $1::int;
;;`
	got := Statements(sql)
	require.Len(t, got, 5, "%q", got)
	assert.Contains(t, got[1], "$body$ BEGIN PERFORM 1; COMMIT; END $body$")
	assert.Contains(t, got[2], `E'it\'s; fine'`)
	assert.Equal(t, "SELECT $1::int", got[4])
	assert.Empty(t, Statements("  ;  -- only a comment\n"))
	assert.Len(t, Statements("SELECT 'unterminated; still one"), 1)
	assert.Len(t, Statements("SELECT $tag$ never closed; still one"), 1)
	assert.Len(t, Statements("SELECT 1 /* never closed; still one"), 1)
	assert.Len(t, Statements("SELECT $ 1; SELECT 2"), 2, "a lone $ quotes nothing")
}

func TestCheckSQL(t *testing.T) {
	require.NoError(t, CheckSQL(`CREATE TABLE a (id int);
CREATE PROCEDURE p() LANGUAGE plpgsql AS $$ BEGIN COMMIT; END $$;`, true))
	for _, sql := range []string{
		"CREATE TABLE a (id int); COMMIT; DROP TABLE b",
		"begin; create table a (id int)",
		"CREATE TABLE a (id int);\n  -- x\n  END",
		"SAVEPOINT s",
		"ROLLBACK",
	} {
		require.Error(t, CheckSQL(sql, true), sql)
	}
	require.ErrorContains(t, CheckSQL("CREATE TABLE a (id int); COMMIT", true), "statement 2 is COMMIT")
	require.NoError(t, CheckSQL("CREATE INDEX CONCURRENTLY i ON a (id)", false))
	require.ErrorContains(t, CheckSQL("CREATE INDEX CONCURRENTLY i ON a (id); SELECT 1", false), "exactly one statement")
}

func TestStatementAt(t *testing.T) {
	sql := "SELECT 'é;' ; -- é\nSELECT 2;\n;SELECT 3"
	pos := func(text string) int {
		before, _, found := strings.Cut(sql, text)
		require.True(t, found, text)
		return len([]rune(before)) + 1
	}
	assert.Equal(t, 1, statementAt(sql, 1))
	assert.Equal(t, 1, statementAt(sql, pos(" ; --")+1), "the semicolon after a statement is that statement's")
	assert.Equal(t, 2, statementAt(sql, pos("SELECT 2")))
	assert.Equal(t, 3, statementAt(sql, pos("SELECT 3")))
	assert.Equal(t, 3, statementAt(sql, 999), "past the end is the last one's")
	assert.Equal(t, 1, statementAt("", 1))
}

// serverOf is a connection whose server answers one script with answers.
func serverOf(t *testing.T, answers ...pgproto3.BackendMessage) *pgconn.PgConn {
	t.Helper()
	client, server := net.Pipe()
	served := make(chan error, 1)
	go func() {
		served <- func() error {
			backend := pgproto3.NewBackend(server, server)
			if _, err := backend.ReceiveStartupMessage(); err != nil {
				return fmt.Errorf("startup: %w", err)
			}
			backend.Send(&pgproto3.AuthenticationOk{})
			backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
			if err := backend.Flush(); err != nil {
				return fmt.Errorf("ready: %w", err)
			}
			if _, err := backend.Receive(); err != nil {
				return fmt.Errorf("the script: %w", err)
			}
			for _, m := range answers {
				backend.Send(m)
			}
			backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
			return backend.Flush()
		}()
	}()
	cfg, err := pgconn.ParseConfig("host=127.0.0.1 user=test dbname=test sslmode=disable")
	require.NoError(t, err)
	cfg.DialFunc = func(context.Context, string, string) (net.Conn, error) { return client, nil }
	pc, err := pgconn.ConnectConfig(context.Background(), cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, <-served)
		require.NoError(t, server.Close())
	})
	return pc
}

func TestRunScriptCountsWhatRanBeforeTheFailure(t *testing.T) {
	ran := func(tag string) *pgproto3.CommandComplete { return &pgproto3.CommandComplete{CommandTag: []byte(tag)} }
	require.NoError(t, RunScript(context.Background(), serverOf(t, ran("CREATE TABLE"), ran("CREATE INDEX")), "two statements"))

	err := RunScript(context.Background(), serverOf(t, ran("CREATE TABLE"), ran("INSERT 0 1"),
		&pgproto3.ErrorResponse{Severity: "ERROR", Code: "42703", Message: "no such column"}), "three statements")
	stopped, ok := errors.AsType[*ScriptError](err)
	require.True(t, ok, "%v", err)
	assert.Equal(t, 2, stopped.Done)
	assert.Contains(t, stopped.Error(), "42703")
	_, ok = errors.AsType[*pgconn.PgError](stopped)
	assert.True(t, ok, "the server's error is inside it")
}
