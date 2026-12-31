package attrstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
)

// A logbook is a group kept apart from the others (#3712): is_log says so, its key
// is stored after logKey, and builtin keeps the release before from changing
// it. The store of the logbooks reads and writes nothing else, and no other store
// reads them.

// logKey is what the key of a logbook begins with where it is stored.
const logKey = "log/"

// Logs is the store of the logbooks.
func Logs(db *sql.DB) *Store { return &Store{db: db, logs: true} }

// In is the store with everything read and written in tx.
func (s *Store) In(tx *sql.Tx) *Store { return &Store{db: s.db, tx: tx, logs: s.logs} }

// stored is a group's key as it is stored.
func (s *Store) stored(key string) string {
	if s.logs {
		return logKey + key
	}
	return key
}

// asLog makes a group read from the table the logbook it is.
func asLog(g *attribute.Group) { g.Key, g.Builtin = strings.TrimPrefix(g.Key, logKey), false }

// ChangedLog records a change of what a logbook has beside its fields.
func ChangedLog(ctx context.Context, tx *sql.Tx, id, by string, fields []string) error {
	return changed(ctx, tx, groupChange{action: "update", groupID: id, by: by, fields: fields})
}

// HoldLog waits for every write to an entry of the logbook and holds off the next.
func HoldLog(ctx context.Context, tx *sql.Tx, id string) error {
	return exec(ctx, tx, "hold the log", `SELECT 1 FROM attribute_groups WHERE id = $1 AND is_log FOR UPDATE`, id)
}

// DropField deletes a field no entry holds, and says whether it did. HoldLog
// comes first.
func DropField(ctx context.Context, tx *sql.Tx, logID, field, by string) (bool, error) {
	var id string
	err := tx.QueryRowContext(ctx, `
		DELETE FROM attributes a WHERE a.id = $1 AND a.group_id = $2
		   AND NOT EXISTS (SELECT 1 FROM item_attribute_values v WHERE v.attribute_id = a.id) RETURNING a.id`, field, logID).Scan(&id)
	if err == nil {
		return true, changedAttributes(ctx, tx, logID, by)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return false, fmt.Errorf("delete the field: %w", err)
}

// logsOnSQL is the projects of $1 each logbook was turned on in, the ones on every
// project left out.
const logsOnSQL = ofEach + theseProjects + nearest + `
	SELECT c.group_id, c.project FROM chosen c WHERE c.item_kind = 'log_entry' AND c.is_on ORDER BY c.group_id, c.project`

const theseProjects = `p.id, p.id, 0 FROM projects p WHERE p.id = ANY($1)`

// LogsOn is which of the projects each logbook was turned on in, by the logbook's id.
func (s *Store) LogsOn(ctx context.Context, projects []string) (map[string][]string, error) {
	return s.pairs(ctx, logsOnSQL, pq.Array(projects))
}

// HeldSQL reads what the items $2 of kind $1 hold, and Scan one row of it, for a
// caller that reads in a transaction of its own.
var HeldSQL = entriesSQL(heldQuery)

// Scan reads one row of HeldSQL.
func Scan(scan func(dest ...any) error) (attribute.Entry, error) { return scanEntry(scan) }
