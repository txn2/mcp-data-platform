package configlog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/txn2/mcp-data-platform/internal/basedon"
)

// NeverChanged is the version of something the Change Log has no entry for.
const NeverChanged = "0"

// Latest is the newest entry of one thing: its version, and who made it.
type Latest struct {
	Kind string `json:"kind" example:"setting"`
	Key  string `json:"key" example:"storage"`
	// Version goes with a save in If-Match, so that it is refused when
	// somebody else saved since.
	Version   string    `json:"version" example:"412"`
	ChangedBy string    `json:"changed_by" example:"dana@example.com"`
	ChangedAt time.Time `json:"changed_at"`
}

// Versions is the newest entry of everything of a kind, or of one thing when
// key is given. Something that was never changed is not in it: its version is
// NeverChanged.
func Versions(ctx context.Context, db *sql.DB, kind, key string) ([]Latest, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT DISTINCT ON (kind, key) kind, key, id, COALESCE(changed_by, ''), changed_at
		FROM config_changelog WHERE kind = $1 AND ($2 = '' OR key = $2) ORDER BY kind, key, id DESC`, kind, key)
	if err != nil {
		return nil, fmt.Errorf("reading versions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Latest{}
	for rows.Next() {
		var l Latest
		var id int64
		if err := rows.Scan(&l.Kind, &l.Key, &id, &l.ChangedBy, &l.ChangedAt); err != nil {
			return nil, fmt.Errorf("reading versions: %w", err)
		}
		l.Version = strconv.Itoa(int(id))
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading versions: %w", err)
	}
	return out, nil
}

// DB is what a write runs on: the database, or the transaction that also
// compares the version.
type DB interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Based carries out a write that records itself in the Change Log. When the
// context says which version the change began from, a lock on the thing keeps a
// second such write out until this one is done, and a newer version refuses it
// with a basedon.StaleError.
func Based(ctx context.Context, db *sql.DB, kind, key string, write func(DB) error) error {
	if _, ok := basedon.Version(ctx); !ok {
		return write(db)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning the write: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := Compare(ctx, tx, kind, key); err != nil {
		return err
	}
	if err := write(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finishing the write: %w", err)
	}
	return nil
}

// Compare is the check of Based inside a transaction the caller already has.
// It holds the thing until that transaction ends.
func Compare(ctx context.Context, tx DB, kind, key string) error {
	if _, ok := basedon.Version(ctx); !ok {
		return nil
	}
	if err := hold(ctx, tx, kind, key); err != nil {
		return err
	}
	version, by, at := NeverChanged, "", time.Time{}
	// ORDER BY id alone would take the text beside SELECT: 9 after 10.
	err := tx.QueryRowContext(ctx, `SELECT id::text, COALESCE(changed_by, ''), changed_at FROM config_changelog
		WHERE kind = $1 AND key = $2 ORDER BY config_changelog.id DESC LIMIT 1`, kind, key).Scan(&version, &by, &at)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("reading the version of %s %s: %w", kind, key, err)
	}
	if err := basedon.Check(ctx, version, by, at); err != nil {
		return fmt.Errorf("saving %s %s: %w", kind, key, err)
	}
	return nil
}

// hold keeps every other write that compares a version, or changes a part,
// waiting until the transaction ends.
func hold(ctx context.Context, tx DB, kind, key string) error {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('config:' || $1 || ':' || $2, 0))`, kind, key); err != nil {
		return fmt.Errorf("holding %s %s: %w", kind, key, err)
	}
	return nil
}
