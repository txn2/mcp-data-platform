//go:build integration

package testdb

import (
	"database/sql"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// AtOnce runs one and other as two callers at the same moment: a transaction
// takes the lock both need first, with the statement hold, and lets it go when
// one, and then other, waits for a lock. It answers what each came to.
func AtOnce(t *testing.T, db *sql.DB, hold string, one, other func() error) (errs [2]error) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(t.Context(), hold)
	require.NoError(t, err)
	var wg sync.WaitGroup
	for i, do := range []func() error{one, other} {
		wg.Go(func() { errs[i] = do() })
		require.Eventually(t, func() bool {
			var n int
			err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
			return err == nil && n == i+1
		}, 20*time.Second, 10*time.Millisecond, "caller %d does not wait for a lock", i+1)
	}
	require.NoError(t, tx.Rollback())
	wg.Wait()
	return errs
}
