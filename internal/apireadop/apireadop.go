// Package apireadop is the operations of an api connection an administrator
// marked as only reading (#2921). Some APIs search with a POST, which a script
// draft otherwise refuses as a write. A mark changes that one judgment: what a
// persona or a connection lets a caller reach is decided elsewhere and is not
// loosened by it.
package apireadop

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
)

// Methods is the methods a mark may name: the ones a draft reads as writes.
func Methods() []string { return []string{"POST", "PUT", "PATCH", "DELETE"} }

// MaxPath bounds a marked path.
const MaxPath = 1024

// Operation is one marked operation. Path may hold {placeholders}.
type Operation struct {
	Method  string    `json:"method" example:"POST"`
	Path    string    `json:"path" example:"/reports/search"`
	AddedBy string    `json:"added_by" example:"sam@example.com"`
	AddedAt time.Time `json:"added_at"`
}

// Clean reads a mark an administrator sent, or says what is wrong with it.
func Clean(method, path string) (cleanMethod, cleanPath string, err error) {
	method, path = strings.ToUpper(strings.TrimSpace(method)), strings.TrimSpace(path)
	switch {
	case !slices.Contains(Methods(), method):
		return "", "", fmt.Errorf("method must be one of %s", strings.Join(Methods(), ", "))
	case !strings.HasPrefix(path, "/") || len(path) > MaxPath:
		return "", "", fmt.Errorf("path must start with / and be at most %d characters", MaxPath)
	case strings.ContainsAny(path, "?#%*\\ \t\r\n\x00"):
		return "", "", errors.New("path is the operation's path alone, such as /reports/{id}/search: no query, wildcard or encoded character")
	case allPlaceholders(path):
		return "", "", errors.New("path must name at least one fixed segment: one of placeholders alone would mark every operation of its length")
	}
	if err := pathtemplate.ValidateCallerPath(path); err != nil {
		return "", "", errors.New("path must be a plain path with no empty, . or .. segment")
	}
	return method, path, nil
}

func allPlaceholders(path string) bool {
	for _, seg := range pathtemplate.Split(path) {
		if seg != "" && !pathtemplate.IsPlaceholderSegment(seg) {
			return false
		}
	}
	return true
}

// Store keeps the marks.
type Store struct{ DB *sql.DB }

// List is a connection's marks.
func (s *Store) List(ctx context.Context, connection string) ([]Operation, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT method, path, added_by, added_at FROM api_read_operations
		WHERE connection = $1 ORDER BY path, method`, connection)
	if err != nil {
		return nil, fmt.Errorf("reading the operations that only read: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Operation{}
	for rows.Next() {
		var o Operation
		if err := rows.Scan(&o.Method, &o.Path, &o.AddedBy, &o.AddedAt); err != nil {
			return nil, fmt.Errorf("reading the operations that only read: %w", err)
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the operations that only read: %w", err)
	}
	return out, nil
}

// Add marks an operation; one already marked keeps who marked it.
func (s *Store) Add(ctx context.Context, connection, method, path, by string) error {
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO api_read_operations (connection, method, path, added_by)
		VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, connection, method, path, by); err != nil {
		return fmt.Errorf("adding an operation that only reads: %w", err)
	}
	return nil
}

// Remove takes a mark off, and reports whether there was one.
func (s *Store) Remove(ctx context.Context, connection, method, path string) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM api_read_operations WHERE connection = $1 AND method = $2 AND path = $3`,
		connection, method, path)
	if err != nil {
		return false, fmt.Errorf("removing an operation that only reads: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("removing an operation that only reads: %w", err)
	}
	return n > 0, nil
}

// Namer names the catalog operation a request on a connection is, "" for none
// (the api toolkit's ResolveOperationID).
type Namer func(ctx context.Context, connection, method, path string) string

// readTimeout bounds the read a draft's call waits on.
const readTimeout = 5 * time.Second

// Reads reports whether the request only reads: it is an operation marked on
// the connection. Anything that cannot be decided is not.
func (s *Store) Reads(ctx context.Context, name Namer, connection, method, path string) bool {
	if s == nil || s.DB == nil || connection == "" {
		return false
	}
	path = pathtemplate.StripQuery(path)
	if strings.Contains(path, "%") || pathtemplate.ValidateCallerPath(path) != nil {
		return false // an upstream may read it as another path
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	marks, err := s.List(ctx, connection)
	if err != nil {
		slog.WarnContext(ctx, "drafts: reading the operations that only read failed", "error", logsan.SanitizeForLog(err.Error()))
		return false
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	return slices.ContainsFunc(marks, func(m Operation) bool {
		return m.Method == method && (m.Path == path || covers(ctx, name, connection, m, path))
	})
}

// covers reports whether a marked template covers the path: only when the
// catalog has both as one operation, so /reports/{id} does not cover a
// declared /reports/purge.
func covers(ctx context.Context, name Namer, connection string, m Operation, path string) bool {
	if pathtemplate.CountPlaceholders(m.Path) == 0 || !pathtemplate.Match(path, m.Path) {
		return false
	}
	return name == nil || name(ctx, connection, m.Method, path) == name(ctx, connection, m.Method, m.Path)
}
