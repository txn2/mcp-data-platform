package attrstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/archivedwork"
	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/ftsquery"
)

const entryColumns = `v.id, v.item_kind, v.item_id, v.attribute_id, v.position, v.text_value, COALESCE(v.number_value::text, ''), v.currency,
	v.display, v.label, v.set_by, v.set_at`

func scanEntry(scan scanner) (attribute.Entry, error) {
	var e attribute.Entry
	err := scan(&e.ID, &e.Kind, &e.ItemID, &e.AttributeID, &e.Position, &e.Text, &e.Number, &e.Currency, &e.Display, &e.Label, &e.SetBy, &e.SetAt)
	return e, err
}

// entriesSQL is the statement reading the entries that where, a WHERE and an
// ORDER BY, leaves.
func entriesSQL(where string) string {
	return `SELECT ` + entryColumns + ` FROM item_attribute_values v ` + where
}

func (s *Store) read(ctx context.Context, q string, args ...any) ([]attribute.Entry, error) {
	out := []attribute.Entry{}
	err := s.each(ctx, "attribute values", entriesSQL(q), func(scan scanner) error {
		e, err := scanEntry(scan)
		out = append(out, e)
		return err
	}, args...)
	return out, err
}

// outOfTrash leaves the rows of an item in Trash, and of an epic or a work item
// whose page was deleted, out, row being the table's
// alias: the item keeps its attributes for a restore, and until then no list,
// search, count or filter finds it by them (#3357).
func outOfTrash(row string) string {
	return ` NOT EXISTS (SELECT 1 FROM portal_assets d WHERE ` + row + `.item_kind = 'asset' AND d.id = ` + row + `.item_id AND d.deleted_at IS NOT NULL)
	   AND NOT EXISTS (SELECT 1 FROM portal_collections d WHERE ` + row + `.item_kind = 'collection' AND d.id = ` + row + `.item_id AND d.deleted_at IS NOT NULL)
	   AND NOT EXISTS (SELECT 1 FROM resources d WHERE ` + row + `.item_kind = 'resource' AND d.id = ` + row + `.item_id AND d.deleted_at IS NOT NULL)
	   AND NOT EXISTS (SELECT 1 FROM portal_knowledge_pages d WHERE ` + row + `.item_kind = 'knowledge_page' AND d.id = ` + row + `.item_id AND d.deleted_at IS NOT NULL)
	   AND (` + row + `.item_kind NOT IN ('epic', 'work_item') OR EXISTS (SELECT 1 FROM project_work d WHERE d.page_id = ` + row + `.item_id))`
}

var carriersSQL = `SELECT g.item_kind, g.item_id FROM item_attribute_groups g WHERE g.group_id = $1 AND` + outOfTrash("g") + `
	  AND` + ofPages("g", "g.group_id") + ` ORDER BY g.item_kind, g.item_id`

// Carriers is the items a group was added to, by kind.
func (s *Store) Carriers(ctx context.Context, groupID string) (map[string][]string, error) {
	return s.pairs(ctx, carriersSQL, groupID)
}

// pairs reads two columns as the second's values by the first.
func (s *Store) pairs(ctx context.Context, q string, args ...any) (map[string][]string, error) {
	out := map[string][]string{}
	err := s.each(ctx, "attribute groups of items", q, func(scan scanner) error {
		var by, v string
		err := scan(&by, &v)
		out[by] = append(out[by], v)
		return err
	}, args...)
	return out, err
}

const heldQuery = `WHERE v.item_kind = $1 AND v.item_id = ANY($2) ORDER BY v.item_id, v.attribute_id, v.position`

// Entries is what each item holds, whether or not it carries the group.
func (s *Store) Entries(ctx context.Context, kind string, ids []string) (map[string][]attribute.Entry, error) {
	list, err := s.read(ctx, heldQuery, kind, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	out := map[string][]attribute.Entry{}
	for _, e := range list {
		out[e.ItemID] = append(out[e.ItemID], e)
	}
	return out, nil
}

// holdersQuery finds the values a test matches. Each condition holds when the
// test leaves it out, so one statement serves every test: $2 equal forms, $3 a
// LIKE pattern over short text, $4 the words of a long text, $5 and $6 the
// bounds of a date, $7 and $8 of a number, $9 whether a bound itself is left
// out, $10 the currency.
var holdersQuery = `
	WHERE v.attribute_id = $1
	  AND ($2::text[] IS NULL OR v.match_text = ANY($2))
	  AND ($3::text = '' OR v.match_text LIKE $3)
	  AND ($4::text = '' OR to_tsvector('simple', v.text_value) @@ ` + ftsquery.AllWordsAsWritten("$4") + `)
	  AND ($5::text = '' OR v.text_value > $5 OR (v.text_value = $5 AND NOT $9))
	  AND ($6::text = '' OR v.text_value < $6 OR (v.text_value = $6 AND NOT $9))
	  AND ($7::numeric IS NULL OR v.number_value > $7 OR (v.number_value = $7 AND NOT $9))
	  AND ($8::numeric IS NULL OR v.number_value < $8 OR (v.number_value = $8 AND NOT $9))
	  AND ($10::text = '' OR v.currency = $10)
	  AND` + outOfTrash("v") + `
	  AND` + ofPages("v", groupOfValue) + `
	ORDER BY v.item_kind, v.item_id, v.position`

// Holders is the values a test matches.
func (s *Store) Holders(ctx context.Context, t attribute.Test) ([]attribute.Entry, error) {
	var like, longWords, dateFrom, dateTo string
	var from, to sql.NullString
	switch t.Type {
	case attribute.TypeLongText:
		longWords = t.Contains
	case attribute.TypeWhole, attribute.TypeNumber, attribute.TypeMoney, attribute.TypeDuration:
		from, to = number(t.From), number(t.To)
	default:
		dateFrom, dateTo = t.From, t.To
		if t.Contains != "" {
			like = "%" + likeEscape.Replace(t.Contains) + "%"
		}
	}
	return s.read(ctx, holdersQuery, t.AttributeID, pq.Array(t.Equal), like, longWords, dateFrom, dateTo, from, to, t.Open, t.Currency)
}

func number(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

var likeEscape = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// minSpoken is the shortest value a search finds inside a longer sentence.
const minSpoken = 3

// foundQuery finds the values a text search matches: $1 the search in lower
// case, $2 the choices it names, $3 the phone number it is, $4 how many and $5
// the shortest value looked for inside a sentence.
var foundQuery = `
	WHERE v.item_kind <> 'log_entry' AND ((v.search_text <> '' AND (v.search_tsv @@ ` + ftsquery.AllWordsAsWritten("$1") + `
	        OR CASE WHEN length(v.match_text) >= $5 AND strpos($1, v.match_text) > 0
	                THEN $1 ~ ('(^|[^[:alnum:]])' ||
	                     regexp_replace(v.match_text, '([^[:alnum:]])', '\\\1', 'g') || '($|[^[:alnum:]])')
	                ELSE FALSE END))
	   OR (v.text_value = ANY($2) AND v.match_text = v.text_value)
	   OR ($3 <> '' AND v.search_text <> '' AND v.match_text = $3))
	  AND` + outOfTrash("v") + `
	  AND` + ofPages("v", groupOfValue) + `
	ORDER BY v.set_at DESC, v.id LIMIT $4`

// Found is the values a text search matches: one holding the search's words,
// one the search names whole among others ("what did we do for ACME-2041"), and
// the choices options names. search_text is empty for a managers-only value.
func (s *Store) Found(ctx context.Context, words string, options []string, limit int) ([]attribute.Entry, error) {
	said := strings.ToLower(words)
	return s.read(ctx, foundQuery, said, pq.Array(options), phoneIn(said), limit, minSpoken)
}

// phoneIn is the phone number a search is, whatever is between its digits, ""
// when it is not one.
func phoneIn(words string) string {
	digits := strings.Map(func(r rune) rune {
		switch {
		case r >= '0' && r <= '9', r == '+':
			return r
		case strings.ContainsRune(" -().", r):
			return -1
		}
		return 'x'
	}, words)
	if !strings.HasPrefix(digits, "+") || strings.Contains(digits, "x") {
		return ""
	}
	return digits
}

// Write applies one change to an item in one transaction. An archived work item
// keeps the attributes it has (#3575).
func (s *Store) Write(ctx context.Context, w attribute.Change) error {
	return s.within(ctx, func(tx *sql.Tx) error { return s.WriteIn(ctx, tx, w) })
}

// WriteIn is Write inside a transaction of the caller's.
func (*Store) WriteIn(ctx context.Context, tx *sql.Tx, w attribute.Change) error {
	for _, step := range []func(context.Context, *sql.Tx, attribute.Change) error{notArchived, unchanged, lockGroups, writeGroups, writeValues} {
		if err := step(ctx, tx, w); err != nil {
			return err
		}
	}
	if w.Then == nil {
		return nil
	}
	return w.Then(ctx, tx)
}

// writeValues writes the entries of each attribute set, and what a search reads
// of them.
func writeValues(ctx context.Context, tx *sql.Tx, w attribute.Change) error {
	for id, entries := range w.Set {
		if err := replace(ctx, tx, w, id, entries); err != nil {
			return err
		}
	}
	return exec(ctx, tx, "record what search reads", searchText+` AND v.item_kind = $1 AND v.item_id = $2`, w.Kind, w.ItemID)
}

// unchanged holds the item's attributes until the change is made, so that two
// people saving them follow each other, and refuses the one whose page showed
// something else than the item holds now (#3328).
func unchanged(ctx context.Context, tx *sql.Tx, w attribute.Change) error {
	if err := exec(ctx, tx, "hold the item's attributes", `SELECT pg_advisory_xact_lock(hashtextextended('attributes:' || $1 || ':' || $2, 0))`,
		w.Kind, w.ItemID); err != nil {
		return err
	}
	if _, ok := basedon.Version(ctx); !ok || w.Current == nil {
		return nil
	}
	held, err := heldFor(ctx, tx, w, "")
	if err != nil {
		return err
	}
	added, err := carriedNow(ctx, tx, w.Kind, w.ItemID)
	if err != nil {
		return err
	}
	version, by, at := w.Current(held, added)
	return basedon.Check(ctx, version, by, at)
}

// kindPage is what an epic and a work item are beneath.
const kindPage = "knowledge_page"

func notArchived(ctx context.Context, tx *sql.Tx, w attribute.Change) error {
	if w.Kind != kindPage && !isWork(w.Kind) {
		return nil
	}
	if isWork(w.Kind) {
		// A change of the item itself holds its row before its attributes
		// (worklock), so this one does too.
		if err := exec(ctx, tx, "hold the work item", `SELECT 1 FROM project_work WHERE page_id = $1 FOR UPDATE`, w.ItemID); err != nil {
			return err
		}
	}
	err := archivedwork.Page(ctx, tx, w.ItemID)
	if errors.Is(err, archivedwork.ErrArchived) {
		return &attribute.RefusedError{Msg: err.Error()}
	}
	return err
}

// errDeleted refuses a change that names a group deleted since it was checked.
var errDeleted = &attribute.RefusedError{Msg: "the attribute group was deleted while this was being saved"}

// lockGroups holds the group a change adds and those of the attributes it sets
// until the change is committed, so a delete of one (#3206) waits for it and
// counts it. In one order, so two changes never wait for each other.
func lockGroups(ctx context.Context, tx *sql.Tx, w attribute.Change) error {
	if w.AddGroup == "" && len(w.Set) == 0 {
		return nil
	}
	set := pq.Array(slices.AppendSeq([]string{}, maps.Keys(w.Set)))
	if err := exec(ctx, tx, "lock attribute groups", `
		SELECT id FROM attribute_groups WHERE id = $1 OR id IN (SELECT group_id FROM attributes WHERE id = ANY($2)) ORDER BY id FOR KEY SHARE`,
		w.AddGroup, set); err != nil {
		return err
	}
	var there bool
	if err := tx.QueryRowContext(ctx, `
		SELECT ($1 = '' OR EXISTS (SELECT 1 FROM attribute_groups WHERE id = $1))
		   AND (SELECT COUNT(*) FROM attributes WHERE id = ANY($2)) = CARDINALITY($2::text[])`, w.AddGroup, set).Scan(&there); err != nil {
		return fmt.Errorf("read the attribute groups set: %w", err)
	}
	if !there {
		return errDeleted
	}
	return nil
}

func writeGroups(ctx context.Context, tx *sql.Tx, w attribute.Change) error {
	if w.AddGroup != "" {
		if err := exec(ctx, tx, "add attribute group", `
			INSERT INTO item_attribute_groups (item_kind, item_id, group_id, added_by) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
			w.Kind, w.ItemID, w.AddGroup, w.By); err != nil {
			return err
		}
	}
	if w.RemoveGroup == "" {
		return nil
	}
	if err := exec(ctx, tx, "remove attribute group", `
		DELETE FROM item_attribute_groups WHERE item_kind = $1 AND item_id = $2 AND group_id = $3`, w.Kind, w.ItemID, w.RemoveGroup); err != nil || !w.Clear {
		return err
	}
	return exec(ctx, tx, "clear the group's values", `
		DELETE FROM item_attribute_values v USING attributes a
		 WHERE a.id = v.attribute_id AND v.item_kind = $1 AND v.item_id = $2 AND a.group_id = $3`, w.Kind, w.ItemID, w.RemoveGroup)
}

// replace writes an attribute's entries in place of the ones held. An entry
// equal to one held keeps its id, who set it and when.
func replace(ctx context.Context, tx *sql.Tx, w attribute.Change, attributeID string, entries []attribute.Entry) error {
	held, err := heldFor(ctx, tx, w, attributeID)
	if err != nil {
		return err
	}
	if err := exec(ctx, tx, "replace attribute values", `
		DELETE FROM item_attribute_values WHERE item_kind = $1 AND item_id = $2 AND attribute_id = $3`, w.Kind, w.ItemID, attributeID); err != nil {
		return err
	}
	var typ string
	if err := tx.QueryRowContext(ctx, `SELECT type FROM attributes WHERE id = $1`, attributeID).Scan(&typ); err != nil {
		return fmt.Errorf("read attribute type: %w", err)
	}
	for _, e := range entries {
		id, by, at := identity(held, e, w.By)
		if err := exec(ctx, tx, "record attribute value", `
			INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, position, text_value, match_text, number_value, currency,
			       display, label, set_by, set_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, COALESCE($13, NOW()))`,
			id, w.Kind, w.ItemID, attributeID, e.Position, e.Text, e.Match(typ), number(e.Number), e.Currency, e.Display, e.Label, by, at); err != nil {
			return err
		}
	}
	return nil
}

// identity is the id, the person and the time a written entry keeps: those of
// the entry held with the same value, and for a value whose label or form
// changed its id alone.
func identity(held []attribute.Entry, e attribute.Entry, writer string) (id, by string, at sql.NullTime) {
	id, by = attribute.NewValueID(), writer
	for _, h := range held {
		if h.Text != e.Text || h.Number != e.Number || h.Currency != e.Currency {
			continue
		}
		id = h.ID
		if h.Label == e.Label && h.Display == e.Display {
			by, at = h.SetBy, sql.NullTime{Time: h.SetAt, Valid: true}
		}
	}
	return id, by, at
}

// heldFor locks and reads what an item holds for an attribute, or with none
// named for all of them.
func heldFor(ctx context.Context, tx *sql.Tx, w attribute.Change, attributeID string) ([]attribute.Entry, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+entryColumns+` FROM item_attribute_values v
		WHERE v.item_kind = $1 AND v.item_id = $2 AND ($3 = '' OR v.attribute_id = $3)
		ORDER BY v.attribute_id, v.position FOR UPDATE`, w.Kind, w.ItemID, attributeID)
	if err != nil {
		return nil, fmt.Errorf("read the values held: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []attribute.Entry{}
	err = everyRow(rows, "the values held", func(scan scanner) error {
		e, err := scanEntry(scan)
		out = append(out, e)
		return err
	})
	return out, err
}
