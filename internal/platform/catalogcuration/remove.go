package catalogcuration

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// HiddenUsesError refuses taking a definition off tables the caller does not
// reach, and putting it back on them.
type HiddenUsesError struct {
	N    int
	Kind catalog.Kind
}

func (e *HiddenUsesError) Error() string {
	tables := "tables"
	if e.N == 1 {
		tables = "table"
	}
	return fmt.Sprintf("It is also on %d %s you may not use. An administrator can do this.", e.N, tables)
}

// Snapshot is everything of a definition that is deleted or merged, so that it
// can be put back as it was, with its history.
type Snapshot struct {
	Reference string          `json:"reference"`
	Name      string          `json:"name"`
	Kind      catalog.Kind    `json:"kind"`
	Entity    json.RawMessage `json:"entity"`
	Aspects   json.RawMessage `json:"aspects"`
	History   json.RawMessage `json:"history"`
	Changes   json.RawMessage `json:"changes"`
	Former    json.RawMessage `json:"former"`
	// Uses are the ids of the tables and columns that had it.
	Uses []string `json:"uses"`
	// Added are those of them that did not have the one it was merged into.
	Added []string `json:"added,omitempty"`
	// Children are the ids of the entries that moved up, and MovedTo is where.
	Children []string `json:"children,omitempty"`
	MovedTo  string   `json:"moved_to,omitempty"`
	// Namesakes are the ids of those that had the same name beside it, in the
	// same group or as a tag in another spelling, and Spellings are those that
	// tables had of a tag: they do not keep it from being put back.
	Namesakes []string `json:"namesakes,omitempty"`
	Spellings []string `json:"spellings,omitempty"`
}

func (s *Store) snapshot(ctx context.Context, e entry) (*Snapshot, error) {
	out := &Snapshot{Reference: e.reference, Name: e.name, Kind: e.kind}
	err := s.db.QueryRowContext(ctx, `
		SELECT to_jsonb(e),
		       (SELECT COALESCE(jsonb_agg(to_jsonb(a)), '[]') FROM catalog_aspects a WHERE a.entity_id = e.id),
		       (SELECT COALESCE(jsonb_agg(to_jsonb(h) ORDER BY h.written_at), '[]') FROM catalog_aspect_history h WHERE h.entity_id = e.id),
		       (SELECT COALESCE(jsonb_agg(to_jsonb(c) ORDER BY c.written_at), '[]') FROM catalog_definition_changes c WHERE c.entity_id = e.id),
		       (SELECT COALESCE(jsonb_agg(to_jsonb(f)), '[]') FROM catalog_former_keys f WHERE f.entity_id = e.id)
		  FROM catalog_entities e WHERE e.id = $1`, e.id).Scan(
		(*[]byte)(&out.Entity), (*[]byte)(&out.Aspects), (*[]byte)(&out.History), (*[]byte)(&out.Changes), (*[]byte)(&out.Former))
	if err != nil {
		return nil, fmt.Errorf("reading %s to be able to put it back: %w", e.reference, err)
	}
	out.Namesakes, err = s.column(ctx, `SELECT id::text FROM catalog_entities WHERE kind = $1 AND lower(name) = lower($2) AND id <> $3
		   AND (kind NOT IN ('glossary_term', 'glossary_node') OR parent_id IS NOT DISTINCT FROM $4)`, string(e.kind), e.name, e.id, e.parent)
	if err == nil && e.kind == catalog.KindTag {
		out.Spellings, err = s.column(ctx, `SELECT DISTINCT tag FROM (`+carriedTags+` AND lower(t.tag) = lower($1)) c`, e.name)
	}
	return out, err
}

// Delete deletes a definition. It is taken off every table and column that has
// it, and what is in a group moves up into the group around it. keep stores
// what is needed to put it back, as part of the change.
func (s *Store) Delete(ctx context.Context, ref catalog.Ref, reach Reach, by string, keep func(context.Context, *Snapshot) error) error {
	return s.run(ctx, func(ctx context.Context) error {
		e, err := s.findOrDeclare(ctx, ref, by)
		if err != nil {
			return err
		}
		snap, err := s.takeOut(ctx, e, reach, by, nil)
		if err != nil {
			return err
		}
		return keep(ctx, snap)
	})
}

// takeOut removes a definition from where it is used, or puts into in its
// place, and deletes it.
func (s *Store) takeOut(ctx context.Context, e entry, reach Reach, by string, into *entry) (*Snapshot, error) {
	ids, hidden, err := s.carriers(ctx, e, reach)
	if err != nil {
		return nil, err
	}
	if hidden > 0 {
		return nil, &HiddenUsesError{N: hidden, Kind: e.kind}
	}
	snap, err := s.snapshot(ctx, e)
	if err != nil {
		return nil, err
	}
	snap.Uses = ids
	if err := s.replaceIn(ctx, e, snap, by, into); err != nil {
		return nil, err
	}
	if err := s.moveUp(ctx, e, snap, by); err != nil {
		return nil, err
	}
	return snap, s.exec(ctx, "deleting it", `DELETE FROM catalog_entities WHERE id = $1`, e.id)
}

// replaceIn takes the definition off what uses it, or puts into in its place,
// and keeps in snap what did not have into before.
func (s *Store) replaceIn(ctx context.Context, e entry, snap *Snapshot, by string, into *entry) error {
	name, value := carriedIn(e)
	if name == "" {
		return nil
	}
	next := ""
	if into != nil {
		_, next = carriedIn(*into)
	}
	_, err := s.rewrite(ctx, rewriting{aspect: name, ids: snap.Uses, by: by}, func(c carrier) (json.RawMessage, error) {
		if next == "" {
			return swap(name, c.was, value, "")
		}
		parts, err := split(name, c.was)
		if err != nil {
			return nil, err
		}
		if at(parts, next) < 0 {
			snap.Added = append(snap.Added, c.id)
		}
		return swap(name, c.was, value, next)
	})
	return err
}

// moveUp puts what is in a group into the group around it, where a name can
// then be twice: TwiceWithout says so before.
func (s *Store) moveUp(ctx context.Context, e entry, snap *Snapshot, by string) error {
	if e.kind != catalog.KindGlossaryNode {
		return nil
	}
	up, err := s.referenceOf(ctx, e.parent)
	if err != nil {
		return err
	}
	snap.MovedTo = e.parent.String
	snap.Children, err = s.column(ctx, `
		WITH moved AS (UPDATE catalog_entities SET parent_id = $2, updated_at = NOW()
			WHERE parent_id = $1 AND kind IN ('glossary_term', 'glossary_node') RETURNING id)
		INSERT INTO catalog_definition_changes (entity_id, what, previous, value, written_by)
		SELECT id, 'parent', to_jsonb($3::text), to_jsonb(NULLIF($4::text, '')), $5 FROM moved RETURNING entity_id::text`,
		e.id, e.parent, e.reference, up, by)
	return err
}

// TwiceWithout are the names that would be there twice after a group is
// deleted and what is in it moved into the group around it.
func (s *Store) TwiceWithout(ctx context.Context, group string) ([]string, error) {
	return s.column(ctx, `
		SELECT min(c.name) FROM catalog_entities g
		  JOIN catalog_entities c ON c.parent_id = g.id AND c.kind IN ('glossary_term', 'glossary_node')
		 WHERE g.id::text = $1 AND EXISTS (SELECT 1 FROM catalog_entities o
		       WHERE o.kind = c.kind AND lower(o.name) = lower(c.name) AND o.id NOT IN (c.id, g.id)
		         AND (o.parent_id = g.id OR o.parent_id IS NOT DISTINCT FROM g.parent_id))
		 GROUP BY c.kind, lower(c.name) ORDER BY lower(c.name), c.kind`, group)
}

// Restore puts a deleted definition back: with its history, on what had it,
// and with the entries that moved out of it. What was changed since stays as
// it is now.
func (s *Store) Restore(ctx context.Context, snap *Snapshot, reach Reach, by string) error {
	return s.run(ctx, func(ctx context.Context) error {
		if err := s.reached(ctx, snap.Kind, snap.Uses, reach); err != nil {
			return err
		}
		e, err := s.bringBack(ctx, snap, by)
		if err != nil {
			return err
		}
		if len(snap.Children) == 0 {
			return nil
		}
		_, err = s.column(ctx, `
			WITH back AS (UPDATE catalog_entities SET parent_id = $1, updated_at = NOW()
				WHERE id = ANY($2::uuid[]) AND parent_id IS NOT DISTINCT FROM NULLIF($3, '')::uuid RETURNING id)
			INSERT INTO catalog_definition_changes (entity_id, what, previous, value, written_by)
			SELECT id, 'parent', (SELECT to_jsonb(reference) FROM catalog_entities WHERE id = NULLIF($3, '')::uuid), to_jsonb($4::text), $5
			  FROM back RETURNING entity_id::text`, e.id, pq.Array(snap.Children), snap.MovedTo, e.reference, by)
		return err
	})
}

// reached refuses a change of what has these ids when some are beyond reach.
func (s *Store) reached(ctx context.Context, kind catalog.Kind, ids []string, reach Reach) error {
	if reach.All {
		return nil
	}
	hidden := 0
	err := s.each(ctx, `SELECT connection_kind, connection_name FROM catalog_entities WHERE id = ANY($1::uuid[])`, func(rows *sql.Rows) error {
		var kind, connection string
		if err := rows.Scan(&kind, &connection); err != nil {
			return fmt.Errorf("reading where it was: %w", err)
		}
		if !reach.has(kind, connection) {
			hidden++
		}
		return nil
	}, pq.Array(ids))
	if err == nil && hidden > 0 {
		return &HiddenUsesError{N: hidden, Kind: kind}
	}
	return err
}

// Beyond is how many tables and columns that have a tag are beyond reach. A
// tag is one thing for all of them, so renaming it changes those too.
func (s *Store) Beyond(ctx context.Context, tag string, reach Reach) (int, error) {
	_, hidden, err := s.carriers(ctx, entry{kind: catalog.KindTag, name: tag}, reach)
	return hidden, err
}

// bringBack stores a definition again as it was, and puts it on what had it.
func (s *Store) bringBack(ctx context.Context, snap *Snapshot, by string) (entry, error) {
	var e entry
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO catalog_entities SELECT (jsonb_populate_record(NULL::catalog_entities, $1::jsonb ||
		       jsonb_build_object('parent_id', (SELECT id FROM catalog_entities WHERE id = ($1::jsonb ->> 'parent_id')::uuid)))).*
		 WHERE NOT EXISTS (SELECT 1 FROM catalog_entities e WHERE e.kind = $1::jsonb ->> 'kind' AND
		       (e.slug = $1::jsonb ->> 'slug' OR e.id = ($1::jsonb ->> 'id')::uuid OR (lower(e.name) = lower($1::jsonb ->> 'name') AND e.id <> ALL(COALESCE($2::uuid[], '{}'))
		        AND NOT (e.kind = 'tag' AND e.name = ANY(COALESCE($3::text[], '{}')))
		        AND (e.kind NOT IN ('glossary_term', 'glossary_node') OR e.parent_id IS NOT DISTINCT FROM ($1::jsonb ->> 'parent_id')::uuid))))
		RETURNING id, reference, slug, name, parent_id, kind`, string(snap.Entity), pq.Array(snap.Namesakes), pq.Array(snap.Spellings)).Scan(
		&e.id, &e.reference, &e.slug, &e.name, &e.parent, &e.kind)
	if errors.Is(err, sql.ErrNoRows) {
		return e, undo.ErrChanged // another one has its name by now
	}
	if err != nil {
		return e, fmt.Errorf("putting %s back: %w", snap.Reference, err)
	}
	if err := s.takeKey(ctx, e.kind, e.slug); err != nil {
		return e, err
	}
	for _, t := range []struct{ query, rows string }{
		{`INSERT INTO catalog_aspects SELECT * FROM jsonb_populate_recordset(NULL::catalog_aspects, $1::jsonb)`, string(snap.Aspects)},
		{`INSERT INTO catalog_aspect_history SELECT * FROM jsonb_populate_recordset(NULL::catalog_aspect_history, $1::jsonb)`, string(snap.History)},
		{`INSERT INTO catalog_definition_changes SELECT * FROM jsonb_populate_recordset(NULL::catalog_definition_changes, $1::jsonb)`, string(snap.Changes)},
		{`INSERT INTO catalog_former_keys SELECT * FROM jsonb_populate_recordset(NULL::catalog_former_keys, $1::jsonb)
			ON CONFLICT (kind, key) DO UPDATE SET reference = EXCLUDED.reference, entity_id = EXCLUDED.entity_id`, string(snap.Former)},
	} {
		if err := s.exec(ctx, "putting "+snap.Reference+" back", t.query, t.rows); err != nil {
			return e, err
		}
	}
	if e.kind == catalog.KindDataProduct {
		_, err := s.members(ctx, e, snap.Uses, true, by)
		return e, err
	}
	name, value := carriedIn(e)
	if name == "" {
		return e, nil
	}
	_, err = s.rewrite(ctx, rewriting{aspect: name, ids: snap.Uses, by: by}, func(c carrier) (json.RawMessage, error) {
		if name == catalog.AspectDomain && len(c.was) > 0 {
			return c.was, nil // it was put into another domain since
		}
		return swap(name, c.was, "", value)
	})
	return e, err
}

// Merged is what a merge did.
type Merged struct {
	Definition *catalog.Definition `json:"definition"`
	// ChangeID takes it back through the put-back route.
	ChangeID string `json:"change_id"`
	// Changed is how many tables and columns have the tag now that did not
	// have it, and Same how many had both.
	Changed int `json:"changed"`
	Same    int `json:"same"`
}

// Merge puts the tag from together with the tag into: whatever has the first
// has the second instead, and links to the first lead to the second.
func (s *Store) Merge(ctx context.Context, from, into catalog.Ref, reach Reach, by string) (*Merged, error) {
	out := &Merged{}
	err := s.run(ctx, func(ctx context.Context) error {
		a, err := s.findOrDeclare(ctx, from, by)
		if err != nil {
			return err
		}
		b, err := s.findOrDeclare(ctx, into, by)
		if err != nil {
			return err
		}
		if a.kind != catalog.KindTag || b.kind != catalog.KindTag || a.id == b.id {
			return fmt.Errorf("two different tags can be put together: %w", catalog.ErrInvalidDefinition)
		}
		snap, err := s.takeOut(ctx, a, reach, by, &b)
		if err != nil {
			return err
		}
		if err := s.inheritKeys(ctx, a, b, snap); err != nil {
			return err
		}
		if err := s.record(ctx, b, ownChange{what: whatMerged, value: snap, by: by}); err != nil {
			return err
		}
		got, err := s.column(ctx, `SELECT id::text FROM catalog_definition_changes WHERE entity_id = $1 AND what = 'merged'
			ORDER BY written_at DESC, id LIMIT 1`, b.id)
		if err != nil {
			return err
		}
		out.ChangeID, out.Changed, out.Same = got[0], len(snap.Added), len(snap.Uses)-len(snap.Added)
		out.Definition, err = s.catalog.GetDefinition(ctx, catalog.KeyRef(catalog.KindTag, b.name))
		return err
	})
	return out, err
}

// inheritKeys has the names of a tag that was merged lead to the other one.
func (s *Store) inheritKeys(ctx context.Context, from, into entry, snap *Snapshot) error {
	if err := s.keepKey(ctx, into, from.slug, from.reference); err != nil {
		return err
	}
	return s.exec(ctx, "keeping the former names", `
		INSERT INTO catalog_former_keys (kind, key, reference, entity_id)
		SELECT f.kind, f.key, f.reference, $2 FROM jsonb_populate_recordset(NULL::catalog_former_keys, $1::jsonb) f WHERE f.key <> $3
		ON CONFLICT (kind, key) DO UPDATE SET entity_id = EXCLUDED.entity_id`, string(snap.Former), into.id, into.slug)
}

// unmerge brings a merged tag back onto what had it. Everything also takes the
// other tag off what got it by the merge, which leaves all as it was before.
func (s *Store) unmerge(ctx context.Context, into entry, value json.RawMessage, in PutBackInput) error {
	var snap Snapshot
	if err := json.Unmarshal(value, &snap); err != nil {
		return fmt.Errorf("reading the merge: %w", err)
	}
	// What got the other tag had this one, so Added is among Uses.
	if err := s.reached(ctx, into.kind, snap.Uses, in.Reach); err != nil {
		return err
	}
	if _, err := s.bringBack(ctx, &snap, in.By); err != nil {
		return err
	}
	if !in.Everything {
		return nil
	}
	_, err := s.rewrite(ctx, rewriting{aspect: catalog.AspectTags, ids: slices.Clone(snap.Added), by: in.By}, func(c carrier) (json.RawMessage, error) {
		return swap(catalog.AspectTags, c.was, into.name, "")
	})
	return err
}
