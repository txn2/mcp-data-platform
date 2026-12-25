// Package serverlist counts the servers that run the portal (#3474): each opens
// its own connections to an application database, so a limit for one server is
// not what the database sees.
package serverlist

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
)

const (
	every = time.Minute
	// gone is how long a server that says nothing is still counted.
	gone     = 3 * every
	stmtTime = 5 * time.Second
)

// Start says every minute that the server named id is running, until stop is
// called.
func Start(ctx context.Context, db *sql.DB, id string) (stop func()) {
	if db == nil {
		return func() {}
	}
	end := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		bgloop.Run(ctx, bgloop.Loop{
			Name: bgloop.NameServerList, Every: every, Immediate: true, Stop: end,
			Body: func(ctx context.Context) error { return seen(ctx, db, id) },
			Final: func(ctx context.Context) {
				ctx, cancel := context.WithTimeout(ctx, stmtTime)
				defer cancel()
				_, _ = db.ExecContext(ctx, `DELETE FROM portal_servers WHERE id = $1`, id)
			},
		})
	})
	return func() { close(end); wg.Wait() }
}

// seen records the server and forgets the ones that stopped without a word.
func seen(ctx context.Context, db *sql.DB, id string) error {
	ctx, cancel := context.WithTimeout(ctx, stmtTime)
	defer cancel()
	if _, err := db.ExecContext(ctx, `INSERT INTO portal_servers (id, seen_at) VALUES ($1, NOW())
		ON CONFLICT (id) DO UPDATE SET seen_at = NOW()`, id); err != nil {
		return fmt.Errorf("recording this server: %w", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM portal_servers WHERE seen_at < NOW() - INTERVAL '1 day'`); err != nil {
		return fmt.Errorf("forgetting servers that stopped: %w", err)
	}
	return nil
}

// Count is how many servers run now, 0 without a database.
func Count(ctx context.Context, db *sql.DB) (n int, err error) {
	if db == nil {
		return 0, nil
	}
	err = db.QueryRowContext(ctx, `SELECT count(*) FROM portal_servers WHERE seen_at > NOW() - make_interval(secs => $1)`, gone.Seconds()).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("counting the servers: %w", err)
	}
	return n, nil
}
