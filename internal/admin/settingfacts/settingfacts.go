// Package settingfacts counts what is true now beside each section of
// Admin > Settings (#3502 to #3528), so that a level or a recipient is not a
// guess: the queue a level is about, the failures an alert would have told, the
// places a change reaches. Everything here is read for administrators only.
package settingfacts

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Facts reads the figures from the platform's database.
type Facts struct {
	DB *sql.DB
	// Now is the time the figures are of; nil is the clock.
	Now func() time.Time
}

func (f Facts) now() time.Time {
	if f.Now != nil {
		return f.Now().UTC()
	}
	return time.Now().UTC()
}

const week, month = 7 * 24 * time.Hour, 30 * 24 * time.Hour

// subject is what a query reads, in words for its error.
type subject struct {
	db   *sql.DB
	what string
}

func (f Facts) on(what string) subject { return subject{db: f.DB, what: what} }

func (s subject) failed(err error) error { return fmt.Errorf("reading %s: %w", s.what, err) }

// each reads every row of a query with scan.
func each[T any](ctx context.Context, about subject, query string, scan func(*sql.Rows, *T) error, args ...any) ([]T, error) {
	rows, err := about.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, about.failed(err)
	}
	defer func() { _ = rows.Close() }()
	out := []T{}
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, about.failed(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, about.failed(err)
	}
	return out, nil
}

// one reads a single row into dst.
func (f Facts) one(ctx context.Context, what, query string, args []any, dst ...any) error {
	if err := f.DB.QueryRowContext(ctx, query, args...).Scan(dst...); err != nil {
		return f.on(what).failed(err)
	}
	return nil
}

func timeOf(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	at := t.Time.UTC()
	return &at
}

// OverLevel is something that is over one of the levels now.
type OverLevel struct {
	Key   string    `json:"key" example:"storage:database:used"`
	Level string    `json:"level" example:"warning"`
	Title string    `json:"title" example:"Database is 82% full"`
	Since time.Time `json:"since"`
}

// Over is what one alert has reported and has not yet reported as over, the
// oldest first.
func (f Facts) Over(ctx context.Context, family string) ([]OverLevel, error) {
	return each(ctx, f.on("what is over a level"), `
		SELECT key, level, title, since FROM alert_conditions WHERE family = $1 ORDER BY since, key`,
		func(r *sql.Rows, o *OverLevel) error { return r.Scan(&o.Key, &o.Level, &o.Title, &o.Since) }, family)
}
