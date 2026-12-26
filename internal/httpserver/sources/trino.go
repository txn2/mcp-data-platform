// Package sources provides concrete enrichment Source adapters for the
// platform's built-in sources (Trino, the platform catalog). Each adapter is a thin
// shim that satisfies the enrichment.Source interface and delegates to a
// caller-supplied client function so the underlying SDK version stays a
// detail of platform startup, not of this package.
package sources

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/trinoread"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/gateway/enrichment"
)

// Trino source operation names, parameter keys, and the SQL literal
// strings the query renderer emits. Defined as constants because each
// appears in the operation allowlist, dispatch, parameter lookup, and
// the output renderer.
const (
	opQuery = "query"

	paramConnection  = "connection"
	paramSQLTemplate = "sql_template"

	sqlLiteralNULL  = "NULL"
	sqlLiteralTRUE  = "TRUE"
	sqlLiteralFALSE = "FALSE"
)

// TrinoQueryFunc executes a SQL query against a named Trino connection
// and returns the row set. Implementations are platform-side.
type TrinoQueryFunc func(ctx context.Context, connection, sql string) ([]map[string]any, error)

// TrinoSource exposes a single read-only "query" operation that runs a
// SQL template against a named Trino connection. The :name placeholders
// in the template are substituted with **escaped ANSI-SQL literals**
// derived from the binding values — single quotes are doubled, NULL is
// emitted for nil, ints/floats/bools are rendered as literals. This is
// not server-side parameter binding (the Trino Go client does not expose
// a parameterized exec path on our existing query interface); the
// escaping is sound for the supported value types but identifiers are
// not substitutable. A statement that does more than read is refused, both
// when a rule is stored and when it runs.
type TrinoSource struct {
	exec TrinoQueryFunc
}

// NewTrinoSource builds a Source backed by the given query function.
func NewTrinoSource(exec TrinoQueryFunc) *TrinoSource {
	return &TrinoSource{exec: exec}
}

// Name returns the canonical source name "trino".
func (*TrinoSource) Name() string { return enrichment.SourceTrino }

// Operations returns the read-only operation allowlist.
func (*TrinoSource) Operations() []string { return []string{opQuery} }

// Execute runs the requested operation. Recognized parameters for "query":
//
//	connection    string  required — name of a configured Trino connection
//	sql_template  string  required — SQL with optional :name placeholders
//
// Any additional parameters are treated as bindings and substituted into
// :<name> placeholders. Strings are single-quoted with embedded quotes
// doubled per ANSI SQL; numbers and bools are rendered as literals; nil
// becomes NULL. Other types are rejected.
func (s *TrinoSource) Execute(ctx context.Context, op string, params map[string]any) (any, error) {
	if op != opQuery {
		return nil, fmt.Errorf("trino: operation %q not supported", op)
	}
	connection, err := requireString(params, paramConnection)
	if err != nil {
		return nil, err
	}
	tmpl, err := requireString(params, paramSQLTemplate)
	if err != nil {
		return nil, err
	}
	sql, err := renderSQL(tmpl, params)
	if err != nil {
		return nil, err
	}
	sql, err = trinoread.Statement(sql)
	if err != nil {
		return nil, fmt.Errorf("trino: %w", err)
	}
	rows, err := s.exec(ctx, connection, sql)
	if err != nil {
		return nil, fmt.Errorf("trino: %w", err)
	}
	return rows, nil
}

// Check reports why the stored form of an operation would be refused each time
// it runs: a query without a connection, one that does more than read, or a
// :name that no parameter fills (#3466).
func (*TrinoSource) Check(op string, params map[string]any) error {
	if op != opQuery {
		return fmt.Errorf("trino: operation %q not supported", op)
	}
	if _, err := requireString(params, paramConnection); err != nil {
		return err
	}
	tmpl, err := requireString(params, paramSQLTemplate)
	if err != nil {
		return err
	}
	if err := trinoread.Check(tmpl); err != nil {
		return fmt.Errorf("the query cannot be used: %w", err)
	}
	names, err := trinoread.Names(tmpl)
	if err != nil {
		return fmt.Errorf("the query cannot be used: %w", err)
	}
	for _, name := range names {
		if _, ok := params[name]; !ok {
			return fmt.Errorf("the query uses :%s, which has no value", name)
		}
	}
	return nil
}

// requireString fetches a string parameter or returns a clear error.
func requireString(params map[string]any, key string) (string, error) {
	v, ok := params[key]
	if !ok {
		return "", fmt.Errorf("missing required parameter %q", key)
	}
	s, ok := v.(string)
	if !ok || s == "" {
		return "", fmt.Errorf("parameter %q must be a non-empty string", key)
	}
	return s, nil
}

// renderSQL puts the literal of each binding in the place of its :name.
// Reserved parameter keys (connection, sql_template) are skipped. A :name
// without a binding is an error.
func renderSQL(tmpl string, params map[string]any) (string, error) {
	literals := make(map[string]string, len(params))
	for k, v := range params {
		if k == paramConnection || k == paramSQLTemplate {
			continue
		}
		lit, err := sqlLiteral(v)
		if err != nil {
			return "", fmt.Errorf("binding %q: %w", k, err)
		}
		literals[k] = lit
	}
	sql, err := trinoread.Fill(tmpl, literals)
	if err != nil {
		return "", fmt.Errorf("filling in the values: %w", err)
	}
	return sql, nil
}

// sqlLiteral renders a Go value as an ANSI-SQL literal that's safe to
// concatenate into a query. Returns an error for unsupported types so
// the source never produces a query containing untyped data.
//
// Hardening:
//   - Strings containing a NUL byte are rejected (Trino's behavior with
//     embedded NUL is undefined; cleaner to refuse).
//   - NaN and Inf floats are rejected (they format as "NaN"/"+Inf"
//     which Trino can't parse, producing an opaque error at runtime;
//     fail fast at binding time instead).
func sqlLiteral(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return sqlLiteralNULL, nil
	case string:
		if strings.ContainsRune(x, 0) {
			return "", errors.New("string binding contains a NUL byte")
		}
		return "'" + strings.ReplaceAll(x, "'", "''") + "'", nil
	case bool:
		if x {
			return sqlLiteralTRUE, nil
		}
		return sqlLiteralFALSE, nil
	case int, int32, int64:
		return fmt.Sprintf("%d", x), nil
	case float32:
		return formatFloatLiteral(float64(x))
	case float64:
		return formatFloatLiteral(x)
	}
	return "", errors.New("unsupported binding type")
}

// formatFloatLiteral rejects NaN/Inf and otherwise renders the value
// in shortest decimal form Trino can parse.
func formatFloatLiteral(f float64) (string, error) {
	if math.IsNaN(f) {
		return "", errors.New("float binding is NaN")
	}
	if math.IsInf(f, 0) {
		return "", errors.New("float binding is +Inf or -Inf")
	}
	return fmt.Sprintf("%g", f), nil
}
