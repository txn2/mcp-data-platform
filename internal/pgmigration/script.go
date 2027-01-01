// Package pgmigration is what a migration's SQL is, and what the server says
// of one that failed, without the connection it runs on: its statements, the
// checks it passes before it runs, and the failure as the caller reads it.
package pgmigration

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/txn2/mcp-data-platform/internal/pglex"
)

// Statements cuts SQL into its top-level statements (pglex.Split),
// dropping one that is only a comment.
func Statements(sql string) []string {
	var out []string
	for _, s := range pglex.Split(sql) {
		if !pglex.Blank(s) {
			out = append(out, s)
		}
	}
	return out
}

// statementAt is which of sql's statements, counted from 1 as Statements
// lists them, holds the character at position (the server's, also from 1):
// the last one starting at or before it.
func statementAt(sql string, position int) int {
	at := len(sql)
	if runes := []rune(sql); position <= len(runes) {
		at = len(string(runes[:position-1]))
	}
	n, from := 0, 0
	for _, s := range pglex.Split(sql) {
		start := strings.Index(sql[from:], s)
		if start < 0 || from+start > at {
			break
		}
		from += start + len(s)
		if !pglex.Blank(s) {
			n++
		}
	}
	return max(n, 1)
}

// CheckSQL refuses migration SQL that would end the transaction a
// migration runs in -- a top-level COMMIT would commit the statements before
// it, run the ones after it outside any transaction, and let a plan, which
// rolls back, keep them -- and a migration that runs outside a transaction
// holding more than its one statement.
func CheckSQL(sql string, transactional bool) error {
	stmts := Statements(sql)
	for i, s := range stmts {
		if word := pglex.FirstWord(s); pglex.EndsTransaction(word) {
			return fmt.Errorf("statement %d is %s, and a migration does not end or split the transaction it runs in; "+
				"the platform commits each migration itself", i+1, strings.ToUpper(word))
		}
	}
	if !transactional && len(stmts) != 1 {
		return fmt.Errorf("a migration that runs outside a transaction holds exactly one statement (it holds %d); "+
			"give each such statement a migration of its own", len(stmts))
	}
	return nil
}

// ScriptError is a script the server stopped, with how many of its
// statements had run.
type ScriptError struct {
	Done int
	Err  error
}

func (e *ScriptError) Error() string { return e.Err.Error() }
func (e *ScriptError) Unwrap() error { return e.Err }

// RunScript runs SQL that may hold several statements over the simple
// protocol, counting the ones that ran before a failure.
func RunScript(ctx context.Context, pc *pgconn.PgConn, sql string) error {
	results, err := pc.Exec(ctx, sql).ReadAll()
	if err == nil {
		return nil
	}
	done := 0
	for _, r := range results {
		if r.Err == nil && r.CommandTag.String() != "" {
			done++
		}
	}
	return &ScriptError{Done: done, Err: err}
}

// RunEach runs SQL one statement at a time, each as a command of its own: the
// server refuses a command that holds more than one, so what Statements read
// as one statement is one (#3753).
func RunEach(ctx context.Context, pc *pgconn.PgConn, sql string) error {
	for i, stmt := range Statements(sql) {
		if res := pc.ExecParams(ctx, stmt, nil, nil, nil, nil).Read(); res.Err != nil {
			return &ScriptError{Done: i, Err: res.Err}
		}
	}
	return nil
}
