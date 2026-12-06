// Package notifyprefs is the persistence layer for per-user notification
// preferences: the PostgreSQL implementation of notification.PrefsStore,
// backed by the user_notification_prefs table.
//
// The preference model itself (modes, categories, defaults) lives in
// pkg/notification, so the enqueue path and the HTTP surface share one
// vocabulary without depending on where the rows are kept.
package notifyprefs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// PostgresStore implements notification.PrefsStore backed by
// user_notification_prefs.
type PostgresStore struct {
	db *sql.DB
}

// NewPostgresStore creates a PostgreSQL-backed preferences store.
func NewPostgresStore(db *sql.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

// Get returns the stored preferences or notification.DefaultPrefs when absent,
// with a value for every category.
func (s *PostgresStore) Get(ctx context.Context, email string) (notification.Prefs, error) {
	var (
		p     notification.Prefs
		modes []byte
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT email, category_modes, updated_at FROM user_notification_prefs WHERE email = $1`, email).
		Scan(&p.Email, &modes, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return notification.DefaultPrefs(email), nil
	}
	if err != nil {
		return notification.Prefs{}, fmt.Errorf("querying notification prefs: %w", err)
	}
	if err := json.Unmarshal(modes, &p.Categories); err != nil {
		return notification.Prefs{}, fmt.Errorf("decoding notification prefs: %w", err)
	}
	return p.Normalized(), nil
}

// Set applies u over the user's current (or default) preferences and upserts
// the result.
func (s *PostgresStore) Set(ctx context.Context, email string, u notification.PrefsUpdate) (notification.Prefs, error) {
	if err := u.Validate(); err != nil {
		return notification.Prefs{}, fmt.Errorf("invalid notification prefs: %w", err)
	}
	current, err := s.Get(ctx, email)
	if err != nil {
		return notification.Prefs{}, err
	}
	u.Apply(&current)
	modes, err := json.Marshal(current.Categories)
	if err != nil {
		return notification.Prefs{}, fmt.Errorf("encoding notification prefs: %w", err)
	}
	err = s.db.QueryRowContext(ctx,
		`INSERT INTO user_notification_prefs (email, category_modes)
		 VALUES ($1, $2)
		 ON CONFLICT (email) DO UPDATE SET
		   category_modes = EXCLUDED.category_modes,
		   updated_at = NOW()
		 RETURNING updated_at`,
		email, modes).
		Scan(&current.UpdatedAt)
	if err != nil {
		return notification.Prefs{}, fmt.Errorf("storing notification prefs: %w", err)
	}
	current.Email = email
	return current, nil
}

// Verify interface compliance.
var _ notification.PrefsStore = (*PostgresStore)(nil)
