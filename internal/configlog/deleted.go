package configlog

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/lib/pq"
)

// ConnectionsDeleted is when connections of some kinds were last deleted, by
// name. One the log knows nothing about is left out.
func ConnectionsDeleted(ctx context.Context, db *sql.DB, kinds, names []string) (map[string]time.Time, error) {
	keys := make([]string, 0, len(names))
	for _, kind := range kinds {
		for _, name := range names {
			keys = append(keys, kind+"/"+name)
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT SUBSTRING(key FROM POSITION('/' IN key) + 1), MAX(changed_at) FROM config_changelog
		WHERE kind = $1 AND action = 'delete' AND key = ANY($2) GROUP BY 1`, KindConnection, pq.Array(keys))
	if err != nil {
		return nil, fmt.Errorf("reading when connections were deleted: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]time.Time{}
	for rows.Next() {
		var name string
		var at time.Time
		if err := rows.Scan(&name, &at); err != nil {
			return nil, fmt.Errorf("reading when connections were deleted: %w", err)
		}
		out[name] = at
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading when connections were deleted: %w", err)
	}
	return out, nil
}
