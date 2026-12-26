//go:build integration

package testdb

import (
	"context"
	"database/sql"
	"testing"
	"time"
)

// Meanwhile runs second while first's transaction is open, commits first once
// second waits for a lock it holds, and is what second returned: two callers
// at once, the same way every time. A second that never waits fails t, since
// what it read was then not held until its own write.
func Meanwhile(t *testing.T, db *sql.DB, first func(tx *sql.Tx) error, second func() error) error {
	t.Helper()
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("testdb: begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := first(tx); err != nil {
		t.Fatalf("testdb: the first caller: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- second() }()
	for deadline := time.Now().Add(10 * time.Second); ; {
		var waiting bool
		err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
		if err != nil {
			t.Fatalf("testdb: reading who waits: %v", err)
		}
		if waiting {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("testdb: the second caller did not wait for the first: %v", err)
		case <-time.After(5 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatal("testdb: the second caller never waited for the first")
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("testdb: commit: %v", err)
	}
	return <-done
}
