package postgres

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/lib/pq"
)

// laterIndex is an index a migration declares on audit_logs alone, whose
// partitions get theirs here: building it in the migration would hold every
// audit write for the build.
type laterIndex struct {
	name string
	// suffix names a partition's own index, as PostgreSQL names the one it
	// makes with a new partition.
	suffix string
	// on are the columns, and the condition of a partial index.
	on string
}

const connectionIndex = "idx_audit_logs_connection"

var laterIndexes = []laterIndex{
	{connectionIndex, "_connection_timestamp_idx", "(connection, timestamp)"},
	{"idx_audit_logs_persona", "_persona_timestamp_idx", "(persona, timestamp)"},
	{"idx_audit_logs_user_email", "_user_email_timestamp_idx", "(user_email, timestamp)"},
	{"idx_audit_logs_feedback_prompt", "_timestamp_persona_feedback_prompt_idx", "(timestamp, persona, feedback_prompt) WHERE feedback_prompt IS NOT NULL"},
	{"idx_audit_logs_error_category", "_error_category_timestamp_idx", "(error_category, timestamp) WHERE error_category <> ''"},
	{"idx_audit_logs_api_key", "_timestamp_api_key_idx", "(timestamp, api_key) WHERE api_key <> ''"},
}

const (
	// connectionIndexValid reads whether every partition has its index.
	connectionIndexValid = `SELECT COALESCE((SELECT indisvalid FROM pg_index WHERE indexrelid = to_regclass('idx_audit_logs_connection')), false)`

	// unindexedWindow is how far back the connections are listed while the
	// index is still being built: the range's rows are read then.
	unindexedWindow = 24 * time.Hour
)

// without lists the partitions with no index attached to the index.
func (x laterIndex) without() string {
	return `
		SELECT c.relname
		FROM pg_inherits i
		JOIN pg_class c ON c.oid = i.inhrelid
		WHERE i.inhparent = to_regclass('audit_logs')
		  AND to_regclass('` + x.name + `') IS NOT NULL
		  AND NOT EXISTS (
		    SELECT 1 FROM pg_inherits a
		    JOIN pg_index x ON x.indexrelid = a.inhrelid
		    WHERE a.inhparent = to_regclass('` + x.name + `') AND x.indrelid = c.oid)
		ORDER BY c.relname
	`
}

// EnsureConnectionIndex gives every partition of audit_logs its index on
// (connection, timestamp), and those of the other laterIndexes, and attaches
// each to the table's. Each is built concurrently, so audit writes go on
// during a build of any length. An index a stopped build left behind is
// dropped first; a partition already attached is left alone, so once done this
// reads the catalog and nothing else.
func (s *Store) EnsureConnectionIndex(ctx context.Context) error {
	for _, x := range laterIndexes {
		partitions, err := s.partitionNames(ctx, x.without())
		if err != nil {
			return err
		}
		for _, p := range partitions {
			started := time.Now()
			for _, stmt := range x.statements(p) {
				if _, err := s.db.ExecContext(ctx, stmt); err != nil {
					return fmt.Errorf("building %s for %s: %w", x.name, p, err)
				}
			}
			slog.InfoContext(ctx, "audit: index built", "index", x.name, "partition", p, "duration_ms", time.Since(started).Milliseconds())
		}
	}
	return nil
}

// statements builds partition's index and attaches it, each a statement of its
// own: a concurrent build runs in no transaction.
func (x laterIndex) statements(partition string) []string {
	index, table := pq.QuoteIdentifier(partition+x.suffix), pq.QuoteIdentifier(partition)
	return []string{
		"DROP INDEX CONCURRENTLY IF EXISTS " + index,
		"CREATE INDEX CONCURRENTLY " + index + " ON " + table + " " + x.on,
		"ALTER INDEX " + x.name + " ATTACH PARTITION " + index,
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
