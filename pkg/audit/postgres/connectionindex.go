package postgres

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/lib/pq"
)

const (
	// connectionIndex is the partitioned index on (connection, timestamp)
	// migration 000312 declares on audit_logs alone (#3069).
	connectionIndex = "idx_audit_logs_connection"
	// connectionIndexSuffix names a partition's own index, as PostgreSQL names
	// the one it makes with a new partition.
	connectionIndexSuffix = "_connection_timestamp_idx"

	// connectionlessPartitions lists the partitions with no index attached to
	// connectionIndex.
	connectionlessPartitions = `
		SELECT c.relname
		FROM pg_inherits i
		JOIN pg_class c ON c.oid = i.inhrelid
		WHERE i.inhparent = to_regclass('audit_logs')
		  AND NOT EXISTS (
		    SELECT 1 FROM pg_inherits a
		    JOIN pg_index x ON x.indexrelid = a.inhrelid
		    WHERE a.inhparent = to_regclass('idx_audit_logs_connection') AND x.indrelid = c.oid)
		ORDER BY c.relname
	`
	// connectionIndexValid reads whether every partition has its index.
	connectionIndexValid = `SELECT COALESCE((SELECT indisvalid FROM pg_index WHERE indexrelid = to_regclass('idx_audit_logs_connection')), false)`

	// unindexedWindow is how far back the connections are listed while the
	// index is still being built: the range's rows are read then.
	unindexedWindow = 24 * time.Hour
)

// EnsureConnectionIndex gives every partition of audit_logs its index on
// (connection, timestamp) and attaches it to the table's. Each is built
// concurrently, so audit writes go on during a build of any length. An index
// a stopped build left behind is dropped first; a partition already attached
// is left alone, so once done this reads the catalog and nothing else.
func (s *Store) EnsureConnectionIndex(ctx context.Context) error {
	partitions, err := s.partitionNames(ctx, connectionlessPartitions)
	if err != nil {
		return err
	}
	for _, p := range partitions {
		started := time.Now()
		for _, stmt := range connectionIndexStatements(p) {
			if _, err := s.db.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("indexing the connections of %s: %w", p, err)
			}
		}
		slog.InfoContext(ctx, "audit: connection index built", "partition", p, "duration_ms", time.Since(started).Milliseconds())
	}
	return nil
}

// connectionIndexStatements builds partition's index and attaches it, each a
// statement of its own: a concurrent build runs in no transaction.
func connectionIndexStatements(partition string) []string {
	index, table := pq.QuoteIdentifier(partition+connectionIndexSuffix), pq.QuoteIdentifier(partition)
	return []string{
		"DROP INDEX CONCURRENTLY IF EXISTS " + index,
		"CREATE INDEX CONCURRENTLY " + index + " ON " + table + " (connection, timestamp)",
		"ALTER INDEX " + connectionIndex + " ATTACH PARTITION " + index,
	}
}

// connectionsSince bounds a listing of every connection while the index is
// not complete: without it each probe of the listing reads the whole table.
// Nil once the index is valid, which is remembered.
func (s *Store) connectionsSince(ctx context.Context) *time.Time {
	if s.connectionIndexed.Load() {
		return nil
	}
	var valid bool
	if err := s.db.QueryRowContext(ctx, connectionIndexValid).Scan(&valid); err == nil && valid {
		s.connectionIndexed.Store(true)
		return nil
	}
	since := time.Now().Add(-unindexedWindow)
	return &since
}
