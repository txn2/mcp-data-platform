package applisting

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/lib/pq"
)

// Postgres keeps the entries in application_status, which every replica reads.
type Postgres struct{ DB *sql.DB }

// Load is the kept entries of the named applications.
func (p Postgres) Load(ctx context.Context, ids []string) (map[string]Entry, error) {
	rows, err := p.DB.QueryContext(ctx,
		`SELECT application_id, counts, read_at, took_ms FROM application_status WHERE application_id = ANY($1)`, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("reading the kept counts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]Entry{}
	for rows.Next() {
		var (
			id   string
			raw  []byte
			e    Entry
			took int64
		)
		if err := rows.Scan(&id, &raw, &e.ReadAt, &took); err != nil {
			return nil, fmt.Errorf("reading the kept counts: %w", err)
		}
		if err := json.Unmarshal(raw, &e.Counts); err != nil {
			return nil, fmt.Errorf("reading the kept counts of %s: %w", id, err)
		}
		e.Took = time.Duration(took) * time.Millisecond
		out[id] = e
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the kept counts: %w", err)
	}
	return out, nil
}

// Save keeps e, unless a later read is kept already. An application deleted
// while it was read keeps nothing.
func (p Postgres) Save(ctx context.Context, id string, e Entry) error {
	raw, err := json.Marshal(e.Counts)
	if err != nil {
		return fmt.Errorf("writing the counts of %s: %w", id, err)
	}
	_, err = p.DB.ExecContext(ctx, `
		INSERT INTO application_status (application_id, counts, read_at, took_ms)
		SELECT id, $2::jsonb, $3, $4 FROM applications WHERE id = $1
		ON CONFLICT (application_id) DO UPDATE
		SET counts = EXCLUDED.counts, read_at = EXCLUDED.read_at, took_ms = EXCLUDED.took_ms
		WHERE application_status.read_at <= EXCLUDED.read_at`,
		id, string(raw), e.ReadAt.UTC(), e.Took.Milliseconds())
	if err != nil {
		return fmt.Errorf("keeping the counts of %s: %w", id, err)
	}
	return nil
}
