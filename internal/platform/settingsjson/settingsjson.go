// Package settingsjson stores one platform_settings section as a JSON value of
// a Go type: the read, the upsert, and the audit columns beside the value.
// Each alert and feature with an admin-written section used to carry its own
// copy of the two statements; a section added since #2148 is one of these.
package settingsjson

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/configlog"
)

// ErrNotFound is returned by Get when the section has never been written.
var ErrNotFound = errors.New("settingsjson: section not written")

// Stored is a section's value with who wrote it last and when.
type Stored[T any] struct {
	Value     T
	UpdatedBy string
	UpdatedAt time.Time
}

// Section is one platform_settings section holding a T.
type Section[T any] struct {
	db   *sql.DB
	name string
}

// New returns the section name over db.
func New[T any](db *sql.DB, name string) *Section[T] {
	return &Section[T]{db: db, name: name}
}

// Get returns the stored value, or ErrNotFound.
func (s *Section[T]) Get(ctx context.Context) (Stored[T], error) {
	var (
		raw []byte
		out Stored[T]
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT value, updated_by, updated_at FROM platform_settings WHERE section = $1`,
		s.name).Scan(&raw, &out.UpdatedBy, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, fmt.Errorf("reading settings %s: %w", s.name, err)
	}
	if err := json.Unmarshal(raw, &out.Value); err != nil {
		return out, fmt.Errorf("decoding settings %s: %w", s.name, err)
	}
	return out, nil
}

// Set upserts the value, recording author as its writer.
func (s *Section[T]) Set(ctx context.Context, v T, author string) error {
	if err := configlog.SaveSection(ctx, s.db, s.name, v, author); err != nil {
		return fmt.Errorf("storing settings %s: %w", s.name, err)
	}
	return nil
}

// Change stores what change makes of the stored value, found false before any
// is written. Nobody else's change of the section comes between the two.
func (s *Section[T]) Change(ctx context.Context, author string, change func(stored T, found bool) (T, error)) error {
	if err := configlog.ChangeSection(ctx, s.db, s.name, author, change); err != nil {
		return fmt.Errorf("changing settings %s: %w", s.name, err)
	}
	return nil
}
