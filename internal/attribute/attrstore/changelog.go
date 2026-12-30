package attrstore

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/configlog"
)

// The definitions are a list in Admin > Settings: each group is in the Change
// Log under its own key, its attributes and options with it, and the order of
// the groups under a key no group can have (#3519).
const (
	groupKey = "attribute_group/"
	orderKey = "*"
)

// updateGroup writes a group's own fields and records which of them changed.
var updateGroup = configlog.Change{
	Kind: configlog.KindSetting, Key: "'" + groupKey + "' || (written.row->>'key')", By: "$9",
	Prior: `SELECT to_jsonb(g) AS row FROM attribute_groups g WHERE g.id = $1`,
	Write: `UPDATE attribute_groups SET label = $2, description = $3, visibility = $4, kinds = $5, every_project = $6, every_epic = $7, every_work_item = $8, updated_at = NOW()
	 WHERE id = $1 RETURNING to_jsonb(attribute_groups) AS row, updated_at`,
}.SavedReturning("updated_at")

// opened refuses a change based on an older version of the group, and holds
// the group until the transaction ends.
func opened(ctx context.Context, tx *sql.Tx, groupID string) error {
	var key string
	if err := tx.QueryRowContext(ctx, `SELECT key FROM attribute_groups WHERE id = $1`, groupID).Scan(&key); err != nil {
		return changing("read the attribute group", err)
	}
	if err := configlog.Compare(ctx, tx, configlog.KindSetting, groupKey+key); err != nil {
		return fmt.Errorf("the attribute group: %w", err)
	}
	return nil
}

// groupChange is what somebody did to a group, and to which of its fields.
type groupChange struct {
	action, groupID, by string
	fields              []string
}

// changed records a change of a group, once however many statements of one
// transaction make the same one: changed_at is when that began.
func changed(ctx context.Context, tx *sql.Tx, c groupChange) error {
	return exec(ctx, tx, "record the change", `
		INSERT INTO config_changelog (kind, key, action, fields, changed_by)
		SELECT 'setting', '`+groupKey+`' || key, $2, $3, $4 FROM attribute_groups g WHERE id = $1
		   AND NOT EXISTS (SELECT 1 FROM config_changelog l WHERE l.kind = 'setting' AND l.key = '`+groupKey+`' || g.key
		                      AND l.action = $2 AND l.fields = $3 AND l.changed_at = NOW())`,
		c.groupID, c.action, pq.Array(append([]string{}, c.fields...)), c.by)
}

// changedAttributes is a change of a group's attributes, compared with the
// version it is based on first.
func changedAttributes(ctx context.Context, tx *sql.Tx, groupID, by string) error {
	if err := opened(ctx, tx, groupID); err != nil {
		return err
	}
	return changed(ctx, tx, groupChange{action: "update", groupID: groupID, by: by, fields: []string{"attributes"}})
}
