package pgmigration

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/pglex"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
)

// Failure is a migration the server refused, as the person or agent
// running it reads it (#3180): the statement that failed and everything the
// server said about it.
//
// It is for the caller alone. Message, Detail and Hint can repeat a stored
// value and SQL is the migration's own text, so no error's Error() holds any
// of it: the audit row, a migration's history, a release's record and the
// logs read Error(), which names the SQLSTATE and the objects involved.
type Failure struct {
	// Migration is the version that failed.
	Migration int `json:"migration" example:"4"`
	// Statement is the failed statement's place in the migration, counted
	// from 1, and Statements how many it holds. Both are absent when no one
	// statement failed, as at the commit.
	Statement  int `json:"statement,omitempty" example:"2"`
	Statements int `json:"statements,omitempty" example:"3"`
	// SQL is the first line of the failed statement, a password it sets
	// redacted.
	SQL       string `json:"sql,omitempty" example:"CREATE VIEW late_orders AS SELECT id FROM orders WHERE shipped_at > promised_at"`
	SQLState  string `json:"sqlstate" example:"42703"`
	Condition string `json:"condition,omitempty" example:"undefined_column"`
	Message   string `json:"message" example:"column \"shipped_at\" does not exist"`
	Detail    string `json:"detail,omitempty"`
	Hint      string `json:"hint,omitempty"`
	// MissingExtensions are the extensions the connection's database has and
	// the test database a migration is checked on does not, read when that
	// check met an object that does not exist. Absent when they were not
	// read.
	MissingExtensions *[]string `json:"missing_extensions,omitempty"`

	// connection is whose extensions MissingExtensions were compared with.
	connection string
}

// Text is the failure as an agent reads it.
func (f *Failure) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "migration %d failed", f.Migration)
	if f.Statement > 0 {
		fmt.Fprintf(&b, ": statement %d of %d", f.Statement, f.Statements)
	}
	state := f.SQLState
	if f.Condition != "" {
		state += ", " + f.Condition
	}
	fmt.Fprintf(&b, " (%s)\n%s", state, f.Message)
	for _, part := range []struct{ prefix, value string }{{"DETAIL: ", f.Detail}, {"HINT: ", f.Hint}, {"", f.SQL}} {
		if part.value != "" {
			_, _ = b.WriteString("\n" + part.prefix + part.value)
		}
	}
	if f.MissingExtensions != nil {
		names := "none"
		if len(*f.MissingExtensions) > 0 {
			names = strings.Join(*f.MissingExtensions, ", ")
		}
		fmt.Fprintf(&b, "\nExtensions %s has and the test database does not: %s", f.connection, names)
	}
	return b.String()
}

// Locate names the statement of sql that failed after done others ran. The
// server parses a whole script before it runs any of it, so with none run
// the error's position in the script says which statement it is about.
func (f *Failure) Locate(sql string, done int, position int32) {
	stmts := Statements(sql)
	n := done + 1
	if done == 0 && position > 0 {
		n = statementAt(sql, int(position))
	}
	if n > len(stmts) {
		return
	}
	f.Statement, f.Statements, f.SQL = n, len(stmts), statementLine(stmts[n-1])
}

// maxStatementLine bounds how much of a failed statement is shown.
const maxStatementLine = 500

// statementLine is the first line of a statement, past the comments before
// it, with any password it sets redacted. The whole statement is read for
// one: what makes a literal a password can be on another line.
func statementLine(stmt string) string {
	s := strings.TrimSpace(pglex.RedactPasswords(stmt))
	for {
		next := strings.TrimSpace(s[pglex.SkipComment(s, 0):])
		if next == s {
			break
		}
		s = next
	}
	first, _, _ := strings.Cut(s, "\n")
	line := []rune(strings.TrimSpace(first))
	if len(line) > maxStatementLine {
		return string(line[:maxStatementLine]) + "..."
	}
	return string(line)
}

// undefinedObject are the SQLSTATEs an object the test database lacks fails
// with: an undefined type, function, table and schema.
var undefinedObject = []string{"42704", "42883", "42P01", "3F000"}

// extensionsSQL lists the extensions a database holds.
const extensionsSQL = "/* mcp-data-platform */ SELECT extname::text FROM pg_catalog.pg_extension ORDER BY 1"

// Querier reads a database: a pool or a transaction.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// CompareExtensions adds to a failure over an object that does not exist the
// extensions the database of connection has and the test database lacks, by
// name. A list that cannot be read is left out.
func (f *Failure) CompareExtensions(ctx context.Context, connection string, database, test Querier) {
	if f == nil || !slices.Contains(undefinedObject, f.SQLState) {
		return
	}
	have, err := extensions(ctx, database)
	if err != nil {
		return
	}
	there, err := extensions(ctx, test)
	if err != nil {
		return
	}
	missing := slices.DeleteFunc(have, func(name string) bool { return slices.Contains(there, name) })
	f.MissingExtensions, f.connection = &missing, connection
}

// extensions are the extensions of the database q reads.
func extensions(ctx context.Context, q Querier) ([]string, error) {
	rows, err := q.Query(ctx, extensionsSQL)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller leaves the list out
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err //nolint:wrapcheck // the caller leaves the list out
		}
		out = append(out, name)
	}
	return out, rows.Err() //nolint:wrapcheck // the caller leaves the list out
}

// The error envelope a failed migration is answered with, as the platform's
// error contract writes one (pkg/middleware, which this package cannot
// import). Carrying it keeps the contract from rebuilding the result around
// its first text block and dropping the second.
const (
	toolErrorCode     = "tool_error"
	toolErrorCategory = "tool_error"
)

// Result answers err, a failed migration, to a caller who may read
// it. The first text block and the error envelope, which the audit row,
// spans, metrics and a script's recording read, hold the value-free summary;
// the server's words are in the second block and beside the envelope.
func Result(err error, f *Failure) (*mcp.CallToolResult, error) {
	structured, encErr := wirejson.Marshal(map[string]any{
		"error":   map[string]string{"code": toolErrorCode, "category": toolErrorCategory, "message": err.Error()},
		"failure": f,
	})
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{
			&mcp.TextContent{Text: fmt.Sprintf("%s (code: %s)", err.Error(), toolErrorCode)},
			&mcp.TextContent{Text: f.Text()},
		},
		StructuredContent: json.RawMessage(structured),
	}, encErr //nolint:wrapcheck // strings and numbers, which always encode
}
