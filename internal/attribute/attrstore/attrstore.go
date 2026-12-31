// Package attrstore keeps attribute groups, their attributes and the values
// items hold in PostgreSQL (#3156).
package attrstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/usecount"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/producedby"
)

// Store is the PostgreSQL store.
type Store struct {
	db *sql.DB
	// tx is the transaction everything is read and written in, nil for one of
	// each write's own.
	tx *sql.Tx
	// logs makes the groups the logs (#3712), which no other store reads.
	logs bool
}

// New is the store over db.
func New(db *sql.DB) *Store { return &Store{db: db} }

// scanner reads the current row into dest.
type scanner func(dest ...any) error

// each runs read on every row of a query.
func (s *Store) each(ctx context.Context, what, q string, read func(scanner) error, args ...any) error {
	query := s.db.QueryContext
	if s.tx != nil {
		query = s.tx.QueryContext
	}
	rows, err := query(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("read %s: %w", what, err)
	}
	defer func() { _ = rows.Close() }()
	return everyRow(rows, what, read)
}

func everyRow(rows *sql.Rows, what string, read func(scanner) error) error {
	for rows.Next() {
		if err := read(rows.Scan); err != nil {
			return fmt.Errorf("read %s: %w", what, err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read %s: %w", what, err)
	}
	return nil
}

// within runs fn in one transaction.
func (s *Store) within(ctx context.Context, fn func(tx *sql.Tx) error) error {
	if s.tx != nil {
		return fn(s.tx)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // committed below
	if err := producedby.InTx(ctx, tx); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func exec(ctx context.Context, tx *sql.Tx, what, q string, args ...any) error {
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("could not %s: %w", what, err)
	}
	return nil
}

// Groups is every group with its attributes and their options, in order.
func (s *Store) Groups(ctx context.Context) ([]attribute.Group, error) {
	options := map[string][]attribute.Option{}
	if err := s.each(ctx, "attribute options", `
		SELECT attribute_id, id, key, label, aliases, position, retired FROM attribute_options ORDER BY attribute_id, position, key`,
		func(scan scanner) error {
			var of string
			var o attribute.Option
			if err := scan(&of, &o.ID, &o.Key, &o.Label, pq.Array(&o.Aliases), &o.Position, &o.Retired); err != nil {
				return err
			}
			options[of] = append(options[of], o)
			return nil
		}); err != nil {
		return nil, err
	}
	attributes := map[string][]attribute.Attribute{}
	if err := s.each(ctx, "attributes", `
		SELECT id, group_id, key, label, help, type, visibility, multiple, required, unit, currency, show_in_lists, position, retired, updated_at
		  FROM attributes ORDER BY group_id, position, key`,
		func(scan scanner) error {
			a := attribute.Attribute{Options: []attribute.Option{}}
			if err := scan(&a.ID, &a.GroupID, &a.Key, &a.Label, &a.Help, &a.Type, &a.Visibility, &a.Multiple, &a.Required, &a.Unit,
				&a.Currency, &a.ShowInLists, &a.Position, &a.Retired, &a.UpdatedAt); err != nil {
				return err
			}
			if o := options[a.ID]; o != nil {
				a.Options = o
			}
			attributes[a.GroupID] = append(attributes[a.GroupID], a)
			return nil
		}); err != nil {
		return nil, err
	}
	out := []attribute.Group{}
	err := s.each(ctx, "attribute groups", `
		SELECT id, key, label, description, visibility, kinds, every_project, every_epic, every_work_item, position, updated_at, builtin
		  FROM attribute_groups WHERE is_log = $1 ORDER BY position, key`,
		func(scan scanner) error {
			g := attribute.Group{Attributes: []attribute.Attribute{}}
			if err := scan(&g.ID, &g.Key, &g.Label, &g.Description, &g.Visibility, pq.Array(&g.Kinds), &g.EveryProject,
				&g.EveryEpic, &g.EveryWorkItem, &g.Position, &g.UpdatedAt, &g.Builtin); err != nil {
				return err
			}
			if a := attributes[g.ID]; a != nil {
				g.Attributes = a
			}
			if s.logs {
				asLog(&g)
			}
			out = append(out, g)
			return nil
		}, s.logs)
	return out, err
}

// InsertGroup adds a group.
func (s *Store) InsertGroup(ctx context.Context, g *attribute.Group, by string) error {
	return s.within(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO attribute_groups (id, key, label, description, visibility, kinds, every_project, position, created_by, every_epic, every_work_item, is_log, builtin)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12) RETURNING updated_at`,
			g.ID, s.stored(g.Key), g.Label, g.Description, g.Visibility, pq.Array(g.Kinds), g.EveryProject, g.Position, by,
			g.EveryEpic, g.EveryWorkItem, s.logs).Scan(&g.UpdatedAt); err != nil {
			return fmt.Errorf("record attribute group: %w", err)
		}
		return changed(ctx, tx, groupChange{action: "create", groupID: g.ID, by: by, fields: []string{"label", "description", "kinds"}})
	})
}

// UpdateGroup writes a group's own fields.
func (s *Store) UpdateGroup(ctx context.Context, g *attribute.Group) error {
	return s.within(ctx, func(tx *sql.Tx) error {
		if err := opened(ctx, tx, g.ID); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, updateGroup,
			g.ID, g.Label, g.Description, g.Visibility, pq.Array(g.Kinds), g.EveryProject,
			g.EveryEpic, g.EveryWorkItem, configlog.Author(ctx)).Scan(&g.UpdatedAt); err != nil {
			return changing("change attribute group", err)
		}
		return nil
	})
}

// foreignKey is PostgreSQL's code for a row naming one that is not there.
const foreignKey = "23503"

// Gone reports whether a write failed for naming a row that is not there.
func Gone(err error) bool {
	pqErr, ok := errors.AsType[*pq.Error](err)
	return ok && pqErr.Code == foreignKey
}

// changing is what failed about a definition, ErrNotFound when the group it is
// of was deleted meanwhile.
func changing(what string, err error) error {
	if errors.Is(err, sql.ErrNoRows) || Gone(err) {
		return attribute.ErrNotFound
	}
	return fmt.Errorf("failed to %s: %w", what, err)
}

// DeleteGroup deletes a group nothing uses, and answers what does when
// something does (#3206). The group is locked first, which waits for every
// write to an item that names the group (lockGroups) and holds off the next,
// so what is counted is what the delete would take.
func (s *Store) DeleteGroup(ctx context.Context, id string) (usecount.Usage, error) {
	used := usecount.Usage{Added: map[string]int{}, Holding: map[string]int{}}
	err := s.within(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT id FROM attribute_groups WHERE id = $1 FOR UPDATE`, id).Scan(&id); err != nil {
			return changing("lock attribute group", err)
		}
		if err := opened(ctx, tx, id); err != nil {
			return err
		}
		if err := countUsage(ctx, tx, id, used); err != nil || len(used.Added)+len(used.Holding) > 0 {
			return err
		}
		if err := changed(ctx, tx, groupChange{action: "delete", groupID: id, by: configlog.Author(ctx)}); err != nil {
			return err
		}
		return exec(ctx, tx, "delete attribute group", `DELETE FROM attribute_groups WHERE id = $1`, id)
	})
	return used, err
}

// usageSQL counts the items of a group. It is put together from the text of
// this package alone: the group is the parameter $1.
func usageSQL() string {
	return `
		SELECT TRUE, c.item_kind, COUNT(*) FROM item_attribute_groups c WHERE c.group_id = $1 AND` + outOfTrash("c") + `
		   AND` + ofPages("c", "c.group_id") + ` GROUP BY c.item_kind
		UNION ALL
		SELECT FALSE, v.item_kind, COUNT(DISTINCT v.item_id)
		  FROM item_attribute_values v JOIN attributes a ON a.id = v.attribute_id
		 WHERE a.group_id = $1 AND` + outOfTrash(valueRow) + ` AND` + ofPages(valueRow, "a.group_id") + `
		   AND NOT EXISTS (SELECT 1 FROM item_attribute_groups g WHERE g.group_id = $1 AND g.item_kind = v.item_kind AND g.item_id = v.item_id)
		 GROUP BY v.item_kind`
}

// countUsage counts into used the items a group was added to, and the others
// that hold a value of one of its attributes.
func countUsage(ctx context.Context, tx *sql.Tx, id string, used usecount.Usage) error {
	rows, err := tx.QueryContext(ctx, usageSQL(), id)
	if err != nil {
		return fmt.Errorf("count what uses the attribute group: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return everyRow(rows, "what uses the attribute group", func(scan scanner) error {
		var added bool
		var kind string
		var n int
		err := scan(&added, &kind, &n)
		if added {
			used.Added[kind] = n
		} else {
			used.Holding[kind] = n
		}
		return err
	})
}

// InsertAttribute adds an attribute with its options.
func (s *Store) InsertAttribute(ctx context.Context, a *attribute.Attribute, by string) error {
	return s.within(ctx, func(tx *sql.Tx) error {
		if err := changedAttributes(ctx, tx, a.GroupID, by); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO attributes (id, group_id, key, label, help, type, visibility, multiple, required, unit, currency, show_in_lists, position, retired, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15) RETURNING updated_at`,
			a.ID, a.GroupID, a.Key, a.Label, a.Help, a.Type, a.Visibility, a.Multiple, a.Required, a.Unit, a.Currency, a.ShowInLists,
			a.Position, a.Retired, by).Scan(&a.UpdatedAt); err != nil {
			return changing("record attribute", err)
		}
		return saveOptions(ctx, tx, a)
	})
}

// UpdateAttribute writes an attribute and its options. A change of who reads
// it moves its values into or out of what a text search reads.
func (s *Store) UpdateAttribute(ctx context.Context, a *attribute.Attribute, moved []attribute.Moved) error {
	return s.within(ctx, func(tx *sql.Tx) error {
		if err := changedAttributes(ctx, tx, a.GroupID, configlog.Author(ctx)); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `
			UPDATE attributes SET label = $2, help = $3, type = $4, visibility = $5, multiple = $6, required = $7, unit = $8, currency = $9,
			       show_in_lists = $10, retired = $11, updated_at = NOW()
			 WHERE id = $1 RETURNING updated_at`,
			a.ID, a.Label, a.Help, a.Type, a.Visibility, a.Multiple, a.Required, a.Unit, a.Currency, a.ShowInLists, a.Retired).Scan(&a.UpdatedAt); err != nil {
			return changing("change attribute", err)
		}
		for _, m := range moved {
			if err := merge(ctx, tx, a.ID, m.From, m.Into); err != nil {
				return err
			}
		}
		if err := saveOptions(ctx, tx, a); err != nil {
			return err
		}
		return exec(ctx, tx, "change what search reads", searchText+` AND v.attribute_id = $1`, a.ID)
	})
}

func saveOptions(ctx context.Context, tx *sql.Tx, a *attribute.Attribute) error {
	for _, o := range a.Options {
		if err := exec(ctx, tx, "record attribute option", `
			INSERT INTO attribute_options (id, attribute_id, key, label, aliases, position, retired) VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (id) DO UPDATE SET label = EXCLUDED.label, aliases = EXCLUDED.aliases, position = EXCLUDED.position, retired = EXCLUDED.retired`,
			o.ID, a.ID, o.Key, o.Label, pq.Array(o.Aliases), o.Position, o.Retired); err != nil {
			return err
		}
	}
	return nil
}

// searchText sets what a text search reads of a value: its text, and a phone
// number as it was typed, for an attribute every reader sees; nothing for a
// managers-only one, for a type a search has no words of, or in an entry of a
// log. It is the one
// place a value reaches a text index.
const searchText = `
	UPDATE item_attribute_values v
	   SET search_text = CASE WHEN a.visibility = 'readers' AND a.type IN ('text', 'long_text', 'email', 'phone', 'link', 'person', 'connection')
	                          THEN trim(v.text_value || ' ' || v.display) ELSE '' END
	  FROM attributes a
	 WHERE a.id = v.attribute_id AND v.item_kind <> 'log_entry'`

// Merge moves every value of option from to into, and removes from.
func (s *Store) Merge(ctx context.Context, attributeID, from string, into attribute.Option) error {
	return s.within(ctx, func(tx *sql.Tx) error {
		var groupID string
		if err := tx.QueryRowContext(ctx, `SELECT group_id FROM attributes WHERE id = $1`, attributeID).Scan(&groupID); err != nil {
			return changing("read the attribute's group", err)
		}
		if err := changedAttributes(ctx, tx, groupID, configlog.Author(ctx)); err != nil {
			return err
		}
		if err := merge(ctx, tx, attributeID, from, into.ID); err != nil {
			return err
		}
		return exec(ctx, tx, "record the option's spellings", `
			UPDATE attribute_options SET aliases = $2 WHERE id = $1`, into.ID, pq.Array(into.Aliases))
	})
}

// merge makes every value of from one of into, and removes from. An item that
// held both holds into once.
func merge(ctx context.Context, tx *sql.Tx, attributeID, from, into string) error {
	if err := exec(ctx, tx, "drop values held twice", `
		DELETE FROM item_attribute_values v WHERE v.attribute_id = $1 AND v.text_value = $2
		   AND EXISTS (SELECT 1 FROM item_attribute_values w WHERE w.attribute_id = $1 AND w.text_value = $3
		                  AND w.item_kind = v.item_kind AND w.item_id = v.item_id)`, attributeID, from, into); err != nil {
		return err
	}
	if err := exec(ctx, tx, "move values to the option", `
		UPDATE item_attribute_values SET text_value = $3, match_text = $3 WHERE attribute_id = $1 AND text_value = $2`,
		attributeID, from, into); err != nil {
		return err
	}
	return exec(ctx, tx, "remove the merged option", `DELETE FROM attribute_options WHERE id = $1 AND attribute_id = $2`, from, attributeID)
}

// OrderGroups places the named groups first, in this order.
func (s *Store) OrderGroups(ctx context.Context, ids []string) error {
	return s.within(ctx, func(tx *sql.Tx) error {
		if err := configlog.Compare(ctx, tx, configlog.KindSetting, groupKey+orderKey); err != nil {
			return fmt.Errorf("order attribute groups: %w", err)
		}
		if err := exec(ctx, tx, "record the order", `
			INSERT INTO config_changelog (kind, key, action, fields, changed_by) VALUES ('setting', $1, 'update', '{position}', $2)`,
			groupKey+orderKey, configlog.Author(ctx)); err != nil {
			return err
		}
		return exec(ctx, tx, "order attribute groups", `
			UPDATE attribute_groups g SET position = COALESCE(array_position($1::text[], g.id), $2 + g.position)`, pq.Array(ids), len(ids)+1)
	})
}

// OrderAttributes places a group's named attributes first, in this order.
func (s *Store) OrderAttributes(ctx context.Context, groupID string, ids []string) error {
	return s.within(ctx, func(tx *sql.Tx) error {
		if err := changedAttributes(ctx, tx, groupID, configlog.Author(ctx)); err != nil {
			return err
		}
		return exec(ctx, tx, "order attributes", `
			UPDATE attributes a SET position = COALESCE(array_position($2::text[], a.id), $3 + a.position) WHERE a.group_id = $1`,
			groupID, pq.Array(ids), len(ids)+1)
	})
}

var (
	groupCountsSQL = countsSQL(`a.group_id, v.item_kind, COUNT(DISTINCT v.item_id)`,
		`JOIN attributes a ON a.id = v.attribute_id`, "a.group_id", `a.group_id, v.item_kind`)
	attributeCountsSQL = countsSQL(`v.attribute_id, COUNT(DISTINCT (v.item_kind, v.item_id))`, "", groupOfValue, `v.attribute_id`)
	optionCountsSQL    = countsSQL(`o.id, COUNT(DISTINCT (v.item_kind, v.item_id))`,
		`JOIN attribute_options o ON o.attribute_id = v.attribute_id AND o.id = v.text_value`, groupOfValue, `o.id`)
)

// valueRow is what the statements here call item_attribute_values.
const valueRow = "v"

// countsSQL counts the items that hold a value: the entries of logs, or
// everything else.
func countsSQL(columns, joined, group, by string) string {
	return `SELECT ` + columns + ` FROM item_attribute_values v ` + joined +
		` WHERE (v.item_kind = 'log_entry') = $1 AND` + outOfTrash(valueRow) + ` AND` + ofPages(valueRow, group) + ` GROUP BY ` + by
}

// Counts is how many items hold a value.
func (s *Store) Counts(ctx context.Context) (attribute.Counts, error) {
	out := attribute.Counts{Groups: map[string]map[string]int{}, Attributes: map[string]int{}, Options: map[string]int{}}
	err := s.each(ctx, "attribute group counts", groupCountsSQL,
		func(scan scanner) error {
			var id, kind string
			var n int
			err := scan(&id, &kind, &n)
			if out.Groups[id] == nil {
				out.Groups[id] = map[string]int{}
			}
			out.Groups[id][kind] = n
			return err
		}, s.logs)
	if err != nil {
		return out, err
	}
	err = s.each(ctx, "attribute counts", attributeCountsSQL, counted(out.Attributes), s.logs)
	if err != nil {
		return out, err
	}
	return out, s.each(ctx, "attribute option counts", optionCountsSQL, counted(out.Options), s.logs)
}

func counted(into map[string]int) func(scanner) error {
	return func(scan scanner) error {
		var id string
		var n int
		err := scan(&id, &n)
		into[id] = n
		return err
	}
}

// Entry is one stored value, ErrNotFound when none has the id.
func (s *Store) Entry(ctx context.Context, id string) (*attribute.Entry, error) {
	e, err := scanEntry(s.db.QueryRowContext(ctx, `SELECT `+entryColumns+` FROM item_attribute_values v WHERE v.id = $1`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, attribute.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read attribute value: %w", err)
	}
	return &e, nil
}
