package catalogcuration

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// part is one entry of an aspect that holds several: a tag, a term, an owner,
// a fact by its name, a note by its id.
type part struct {
	key string
	val json.RawMessage
}

// keyFields are what tells the entries of an aspect of objects apart.
var keyFields = map[catalog.AspectName][]string{
	catalog.AspectOwners:             {"owner", "type"},
	catalog.AspectDocumentationLinks: {"url"},
	catalog.AspectCuratedQueries:     {fieldName},
	catalog.AspectIncidents:          {"id"},
	catalog.AspectContextDocuments:   {"id"},
}

// holdsParts reports whether an aspect is a list or a set of named values.
func holdsParts(name catalog.AspectName) bool {
	return keyFields[name] != nil || name == catalog.AspectTags || name == catalog.AspectGlossaryTerms || isFacts(name)
}

func isFacts(name catalog.AspectName) bool {
	return name == catalog.AspectCustomProperties || name == catalog.AspectStructuredProperties
}

func keyOf(name catalog.AspectName, val json.RawMessage) string {
	fields := keyFields[name]
	if fields == nil {
		var s string
		_ = json.Unmarshal(val, &s) // anything else has no key and equals nothing
		return s
	}
	var m map[string]any
	_ = json.Unmarshal(val, &m) // as above
	key := make([]string, 0, len(fields))
	for _, f := range fields {
		s, _ := m[f].(string)
		key = append(key, s)
	}
	return strings.Join(key, "\x00")
}

// split takes an aspect's value apart.
func split(name catalog.AspectName, value json.RawMessage) ([]part, error) {
	if len(value) == 0 {
		return nil, nil
	}
	if isFacts(name) {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(value, &m); err != nil {
			return nil, fmt.Errorf("reading the stored %s: %w", name, err)
		}
		out := make([]part, 0, len(m))
		for k, v := range m {
			out = append(out, part{k, v})
		}
		slices.SortFunc(out, func(a, b part) int { return strings.Compare(a.key, b.key) })
		return out, nil
	}
	var l []json.RawMessage
	if err := json.Unmarshal(value, &l); err != nil {
		return nil, fmt.Errorf("reading the stored %s: %w", name, err)
	}
	out := make([]part, 0, len(l))
	for _, v := range l {
		out = append(out, part{keyOf(name, v), v})
	}
	return out, nil
}

// join is the opposite of split. Nothing left is an aspect that is cleared.
func join(name catalog.AspectName, parts []part) (json.RawMessage, error) {
	if len(parts) == 0 {
		return nil, nil
	}
	var v any
	if isFacts(name) {
		m := make(map[string]json.RawMessage, len(parts))
		for _, p := range parts {
			m[p.key] = p.val
		}
		v = m
	} else {
		l := make([]json.RawMessage, 0, len(parts))
		for _, p := range parts {
			l = append(l, p.val)
		}
		v = l
	}
	out, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encoding %s: %w", name, err)
	}
	return out, nil
}

func at(parts []part, key string) int {
	return slices.IndexFunc(parts, func(p part) bool { return p.key == key })
}

// same reports whether two stored values are equal, whatever their spacing and
// the order of their fields.
func same(a, b json.RawMessage) bool {
	if len(a) == 0 || len(b) == 0 {
		return len(a) == len(b)
	}
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

// carrier is a table or column whose aspect is about to change.
type carrier struct {
	id, reference string
	kind          catalog.Kind
	was, now      json.RawMessage
}

// rewriting is one aspect of tables and columns that a person changes. reverts
// is the change that is taken back by it, empty for none.
type rewriting struct {
	aspect      catalog.AspectName
	ids         []string
	by, reverts string
}

// rewrite changes one aspect of many tables and columns, each recorded as a
// change by the same person at the same time, in a number of statements that
// does not grow with them. next says what each value becomes; one that stays
// as it is is not written. It returns the ones that changed.
func (s *Store) rewrite(ctx context.Context, in rewriting, next func(carrier) (json.RawMessage, error)) ([]carrier, error) {
	name := in.aspect
	if len(in.ids) == 0 {
		return nil, nil
	}
	if err := s.exec(ctx, "holding the entries", `SELECT id FROM catalog_entities WHERE id = ANY($1::uuid[]) ORDER BY id FOR UPDATE`, pq.Array(in.ids)); err != nil {
		return nil, err
	}
	var changed []carrier
	var idsOut []string
	var was, now []sql.NullString
	err := s.each(ctx, `SELECT e.id, e.reference, e.kind, a.value FROM catalog_entities e
		LEFT JOIN catalog_aspects a ON a.entity_id = e.id AND a.aspect = $2
		WHERE e.id = ANY($1::uuid[]) ORDER BY e.reference`, func(rows *sql.Rows) error {
		var c carrier
		if err := rows.Scan(&c.id, &c.reference, &c.kind, (*[]byte)(&c.was)); err != nil {
			return fmt.Errorf("reading the current %s: %w", name, err)
		}
		value, err := next(c)
		if err != nil {
			return err
		}
		if c.now, err = catalog.NormalizeAspect(c.kind, name, value); err != nil {
			return err
		}
		if same(c.was, c.now) {
			return nil
		}
		if err := catalog.CheckLimits(name, c.was, c.now); err != nil {
			return err
		}
		changed, idsOut = append(changed, c), append(idsOut, c.id)
		was, now = append(was, text(c.was)), append(now, text(c.now))
		return nil
	}, pq.Array(in.ids), string(name))
	if err != nil || len(changed) == 0 {
		return nil, err
	}
	return changed, s.exec(ctx, "writing "+string(name), `
		WITH v AS (
			SELECT n.entity_id, n.previous::jsonb AS previous, n.value::jsonb AS value,
			       COALESCE((SELECT max(h.version) FROM catalog_aspect_history h WHERE h.entity_id = n.entity_id AND h.aspect = $1), 0) + 1 AS version
			  FROM unnest($2::uuid[], $3::text[], $4::text[]) AS n(entity_id, previous, value)
		), put AS (
			INSERT INTO catalog_aspects (entity_id, aspect, value, version, written_by, written_at)
			SELECT entity_id, $1, value, version, $5, NOW() FROM v WHERE value IS NOT NULL
			ON CONFLICT (entity_id, aspect) DO UPDATE SET value = EXCLUDED.value, version = EXCLUDED.version,
			    written_by = EXCLUDED.written_by, written_at = EXCLUDED.written_at
		), gone AS (
			DELETE FROM catalog_aspects a USING v WHERE a.entity_id = v.entity_id AND a.aspect = $1 AND v.value IS NULL
		)
		INSERT INTO catalog_aspect_history (entity_id, aspect, version, previous, value, written_by, reverts)
		SELECT entity_id, $1, version, previous, value, $5, NULLIF($6, '')::uuid FROM v`,
		string(name), pq.Array(idsOut), pq.Array(was), pq.Array(now), in.by, in.reverts)
}

func text(v json.RawMessage) sql.NullString {
	return sql.NullString{String: string(v), Valid: len(v) > 0}
}

// What an item edit does.
const (
	ItemAdd    = "add"
	ItemSet    = "set"
	ItemRemove = "remove"
)

// ItemEdit changes one entry of an aspect and leaves the others as they are,
// so two people who each add a tag both keep theirs (#3343).
type ItemEdit struct {
	Ref    catalog.Ref
	Aspect catalog.AspectName
	Action string
	// Item is the entry: a tag, a term's reference, an owner, a note, or for a
	// fact {"name": ..., "value": ...}.
	Item json.RawMessage
	// Was is the entry as the writer read it. When it is another one now, the
	// change is refused. Setting needs it.
	Was json.RawMessage
	By  string
}

// AlreadyThereError refuses a second fact of the same name.
type AlreadyThereError struct{ Name string }

func (e *AlreadyThereError) Error() string {
	return fmt.Sprintf("%q is there already. Change that one, or choose another name.", e.Name)
}

// errMoved is an entry that is no longer what the writer read.
var errMoved = errors.New("the entry was changed since it was read")

// EditItem changes one entry of an aspect. It returns the aspect's value now.
func (s *Store) EditItem(ctx context.Context, in ItemEdit) (json.RawMessage, error) {
	if !holdsParts(in.Aspect) {
		return nil, fmt.Errorf("the %s has no single entries, write it whole: %w", in.Aspect, catalog.ErrInvalidAspect)
	}
	item, was, err := in.parts()
	if err != nil {
		return nil, err
	}
	var now json.RawMessage
	err = s.run(ctx, func(ctx context.Context) error {
		id, err := s.entityID(ctx, in.Ref)
		if err != nil {
			return err
		}
		_, err = s.rewrite(ctx, rewriting{aspect: in.Aspect, ids: []string{id}, by: in.By}, func(c carrier) (json.RawMessage, error) {
			parts, err := split(in.Aspect, c.was)
			if err != nil {
				return nil, err
			}
			if parts, err = applyItem(in, parts, item, was); err != nil {
				return nil, err
			}
			now, err = join(in.Aspect, parts)
			return now, err
		})
		if errors.Is(err, errMoved) {
			return s.staleBy(ctx, id, in.Aspect)
		}
		return err
	})
	return now, err
}

// parts are the entry as it is sent and as the writer read it, which is the
// same one when nothing says what it was.
func (in ItemEdit) parts() (item, was part, err error) {
	item, err = itemPart(in.Aspect, in.Item, in.Action == ItemAdd)
	if err != nil || len(in.Was) == 0 {
		return item, item, err
	}
	was, err = itemPart(in.Aspect, in.Was, false)
	return item, was, err
}

// itemPart reads an entry as it is sent. A new note gets an id.
func itemPart(name catalog.AspectName, raw json.RawMessage, isNew bool) (part, error) {
	if isFacts(name) {
		var f struct {
			Name  string          `json:"name"`
			Value json.RawMessage `json:"value"`
		}
		if err := json.Unmarshal(raw, &f); err != nil || strings.TrimSpace(f.Name) == "" {
			return part{}, fmt.Errorf("a fact needs a name: %w", catalog.ErrInvalidAspect)
		}
		return part{f.Name, f.Value}, nil
	}
	if name == catalog.AspectContextDocuments && isNew {
		var doc catalog.ContextDocument
		if err := json.Unmarshal(raw, &doc); err != nil {
			return part{}, fmt.Errorf("reading the note: %w: %w", err, catalog.ErrInvalidAspect)
		}
		if doc.ID == "" {
			doc.ID = uuid.NewString()
		}
		raw, _ = json.Marshal(doc) // strings always encode
	}
	key := keyOf(name, raw)
	if strings.Trim(key, "\x00 ") == "" {
		return part{}, fmt.Errorf("the entry is empty: %w", catalog.ErrInvalidAspect)
	}
	return part{key, raw}, nil
}

func applyItem(in ItemEdit, parts []part, item, was part) ([]part, error) {
	i := at(parts, was.key)
	if len(in.Was) > 0 && (i < 0 || !same(parts[i].val, was.val)) {
		return nil, errMoved
	}
	switch in.Action {
	case ItemAdd:
		return addItem(in.Aspect, parts, item)
	case ItemSet:
		if len(in.Was) == 0 {
			i = -1
		}
		return setItem(parts, i, item)
	case ItemRemove:
		if i < 0 {
			return parts, nil
		}
		return slices.Delete(parts, i, i+1), nil
	default:
		return nil, fmt.Errorf("the action is add, set or remove: %w", catalog.ErrInvalidAspect)
	}
}

// setItem puts item in the place of the entry i, which a change has to name.
func setItem(parts []part, i int, item part) ([]part, error) {
	if i < 0 {
		return nil, fmt.Errorf("changing an entry needs the one it was: %w", catalog.ErrInvalidAspect)
	}
	if j := at(parts, item.key); j >= 0 && j != i {
		return nil, &AlreadyThereError{Name: item.key}
	}
	parts[i] = item
	return parts, nil
}

func addItem(name catalog.AspectName, parts []part, item part) ([]part, error) {
	i := at(parts, item.key)
	switch {
	case i < 0:
		return append(parts, item), nil
	case isFacts(name) && !same(parts[i].val, item.val):
		return nil, &AlreadyThereError{Name: item.key}
	default:
		return parts, nil
	}
}

func (s *Store) entityID(ctx context.Context, ref catalog.Ref) (string, error) {
	switch ref.Kind {
	case catalog.KindDataset, catalog.KindColumn:
	default:
		e, err := s.find(ctx, ref)
		return e.id, err
	}
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM catalog_entities WHERE reference = $1`, ref.String()).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", catalog.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", ref, err)
	}
	return id, nil
}

// staleBy names who changed an aspect last.
func (s *Store) staleBy(ctx context.Context, id string, name catalog.AspectName) error {
	var by string
	var when time.Time
	err := s.db.QueryRowContext(ctx, `SELECT written_by, written_at FROM catalog_aspect_history
		WHERE entity_id = $1 AND aspect = $2 ORDER BY version DESC LIMIT 1`, id, string(name)).Scan(&by, &when)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("reading who changed the %s: %w", name, err)
	}
	return &basedon.StaleError{By: by, At: when}
}
