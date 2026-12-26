package catalogcuration

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// Change is one entry of a definition's history.
type Change struct {
	// ID takes the change back through the put-back route. It is empty for a
	// change of where the definition is used: added and removed, sent to the
	// uses route the other way round, take that back.
	ID string `json:"id,omitempty"`
	// What is name, parent, merged, uses, or an aspect such as description.
	What     string          `json:"what" example:"description"`
	Previous json.RawMessage `json:"previous,omitempty" swaggertype:"object"`
	Value    json.RawMessage `json:"value,omitempty" swaggertype:"object"`
	// Added and Removed are the tables and columns it was put on and taken off.
	Added   []Place `json:"added,omitempty"`
	Removed []Place `json:"removed,omitempty"`
	// Hidden is how many more tables the change was made on that the caller
	// does not reach.
	Hidden int `json:"hidden,omitempty"`
	// Merged is the tag that was put together with this one.
	Merged    *MergedTag `json:"merged,omitempty"`
	Reverts   string     `json:"reverts,omitempty"`
	WrittenBy string     `json:"written_by"`
	WrittenAt time.Time  `json:"written_at"`
}

// Place is a table or column in a definition's history.
type Place struct {
	Reference string `json:"reference"`
	Name      string `json:"name"`
	Column    string `json:"column,omitempty"`
	// From is the domain a table was in before.
	From string `json:"from,omitempty"`
}

// MergedTag is a tag as it was when it was put together with another one.
type MergedTag struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Back is set when the tag is there again.
	Back bool `json:"back"`
	// Changed is how many tables and columns got this tag by it, and Same how
	// many had both.
	Changed int `json:"changed"`
	Same    int `json:"same"`
}

// maxHistory bounds what one history shows.
const maxHistory = 500

// History is what was changed of a definition, the newest first, with where it
// was put on and taken off as far as the caller reaches.
func (s *Store) History(ctx context.Context, ref catalog.Ref, reach Reach) ([]Change, error) {
	def, err := s.catalog.GetDefinition(ctx, ref)
	if err != nil {
		return nil, err
	}
	e := entry{id: def.ID, reference: def.Reference, name: def.Name, kind: def.Kind}
	out, err := s.ownChanges(ctx, e, reach)
	if err != nil {
		return nil, err
	}
	uses, err := s.useChanges(ctx, e, reach)
	if err != nil {
		return nil, err
	}
	out = append(out, uses...)
	slices.SortStableFunc(out, func(a, b Change) int { return b.WrittenAt.Compare(a.WrittenAt) })
	return out[:min(len(out), maxHistory)], nil
}

func (s *Store) ownChanges(ctx context.Context, e entry, reach Reach) ([]Change, error) {
	out := []Change{}
	err := s.each(ctx, `
		SELECT id, aspect, previous, value, COALESCE(reverts::text, ''), written_by, written_at FROM catalog_aspect_history WHERE entity_id = $1
		UNION ALL
		SELECT id, what, previous, CASE what WHEN 'merged' THEN value - ARRAY['history', 'changes', 'former'] ELSE value END, '', written_by, written_at
		  FROM catalog_definition_changes WHERE entity_id = $1
		 ORDER BY written_at DESC LIMIT $2`, func(rows *sql.Rows) error {
		var c Change
		if err := rows.Scan(&c.ID, &c.What, (*[]byte)(&c.Previous), (*[]byte)(&c.Value), &c.Reverts, &c.WrittenBy, &c.WrittenAt); err != nil {
			return fmt.Errorf("reading the history: %w", err)
		}
		out = append(out, c)
		return nil
	}, e.id, maxHistory)
	if err != nil {
		return nil, err
	}
	for i := range out {
		switch out[i].What {
		case whatMerged:
			err = s.showMerge(ctx, &out[i])
		case whatMembers:
			err = s.showMembers(ctx, &out[i], reach)
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) showMerge(ctx context.Context, c *Change) error {
	var snap Snapshot
	if err := json.Unmarshal(c.Value, &snap); err != nil {
		return fmt.Errorf("reading a merge: %w", err)
	}
	var aspects []struct {
		Aspect catalog.AspectName `json:"aspect"`
		Value  json.RawMessage    `json:"value"`
	}
	_ = json.Unmarshal(snap.Aspects, &aspects) // a merge without them has no description
	c.Value = nil
	c.Merged = &MergedTag{Name: snap.Name, Changed: len(snap.Added), Same: len(snap.Uses) - len(snap.Added)}
	for _, a := range aspects {
		if a.Aspect == catalog.AspectDescription {
			_ = json.Unmarshal(a.Value, &c.Merged.Description) // stored as a string
		}
	}
	back, err := s.column(ctx, `SELECT reference FROM catalog_entities WHERE reference = $1`, snap.Reference)
	c.Merged.Back = len(back) > 0
	return err
}

// showMembers names the tables a data product got or lost.
func (s *Store) showMembers(ctx context.Context, c *Change, reach Reach) error {
	on := len(c.Value) > 0
	raw := c.Value
	if !on {
		raw = c.Previous
	}
	var refs []string
	if err := json.Unmarshal(raw, &refs); err != nil {
		return fmt.Errorf("reading the tables of a change: %w", err)
	}
	c.ID, c.What, c.Previous, c.Value = "", whatUses, nil, nil
	seen := 0
	err := s.each(ctx, `SELECT reference, name, connection_kind, connection_name FROM catalog_entities WHERE reference = ANY($1) ORDER BY 2, 1`,
		func(rows *sql.Rows) error {
			var p Place
			var kind, connection string
			if err := rows.Scan(&p.Reference, &p.Name, &kind, &connection); err != nil {
				return fmt.Errorf("reading the tables of a change: %w", err)
			}
			if !reach.has(kind, connection) {
				return nil
			}
			seen++
			c.place(p, on)
			return nil
		}, pq.Array(refs))
	c.Hidden = len(refs) - seen
	return err
}

func (c *Change) place(p Place, on bool) {
	if on {
		c.Added = append(c.Added, p)
	} else {
		c.Removed = append(c.Removed, p)
	}
}

// whatUses is a change of where a definition is used.
const whatUses = "uses"

// useChanges reads, from the history of tables and columns, when the
// definition was put on them and taken off. Changes that one person made at
// one time are one entry.
func (s *Store) useChanges(ctx context.Context, e entry, reach Reach) ([]Change, error) {
	name, value := carriedIn(e)
	if name == "" {
		return nil, nil
	}
	// A rename and a merge write the new name on every table. They are entries
	// of their own, so what was called differently before counts as the same.
	called := []string{value}
	if e.kind == catalog.KindTag {
		before, err := s.column(ctx, `SELECT key FROM catalog_former_keys WHERE entity_id = $1`, e.id)
		if err != nil {
			return nil, err
		}
		called = append(called, before...)
	}
	var out []Change
	err := s.each(ctx, `
		SELECT h.written_by, h.written_at, e.reference, COALESCE(p.name, e.name), e.column_name, e.connection_kind, e.connection_name,
		       COALESCE(h.value ?| $2::text[], FALSE), COALESCE(h.previous #>> '{}', '')
		  FROM catalog_aspect_history h
		  JOIN catalog_entities e ON e.id = h.entity_id AND e.kind IN ('dataset', 'column')
		  LEFT JOIN catalog_entities p ON p.id = e.parent_id
		 WHERE h.aspect = $1 AND COALESCE(h.value ?| $2::text[], FALSE) <> COALESCE(h.previous ?| $2::text[], FALSE)
		 ORDER BY h.written_at DESC, h.written_by, 4, e.reference LIMIT $3`, func(rows *sql.Rows) error {
		var by, kind, connection string
		var when time.Time
		var p Place
		var on bool
		if err := rows.Scan(&by, &when, &p.Reference, &p.Name, &p.Column, &kind, &connection, &on, &p.From); err != nil {
			return fmt.Errorf("reading where it was used: %w", err)
		}
		c := entryOf(&out, by, when)
		if !on || name != catalog.AspectDomain {
			p.From = ""
		}
		if reach.has(kind, connection) {
			c.place(p, on)
		} else {
			c.Hidden++
		}
		return nil
	}, string(name), pq.Array(called), maxUseChanges)
	return slices.DeleteFunc(out, func(c Change) bool { return len(c.Added)+len(c.Removed) == 0 }), err
}

// entryOf is the last entry when that person made it at that time, or a new one.
func entryOf(out *[]Change, by string, when time.Time) *Change {
	if n := len(*out); n == 0 || (*out)[n-1].WrittenBy != by || !(*out)[n-1].WrittenAt.Equal(when) {
		*out = append(*out, Change{What: whatUses, WrittenBy: by, WrittenAt: when})
	}
	return &(*out)[len(*out)-1]
}

// maxUseChanges bounds how many changes of tables one history reads.
const maxUseChanges = 5000

// PutBackInput is a change to take back.
type PutBackInput struct {
	Ref      catalog.Ref
	ChangeID string
	// Everything also undoes, for a merge, what the merge put on tables.
	Everything bool
	Reach      Reach
	By         string
}

// storedChange is a change as it was recorded.
type storedChange struct {
	what            string
	previous, value json.RawMessage
}

// PutBack takes one change of a table, a column or a definition back and
// leaves what was changed since as it is: a tag that change added is taken
// off, one it took off is put on again, a text becomes what it was. A merge
// that reached tables beyond reach is refused with a HiddenUsesError.
func (s *Store) PutBack(ctx context.Context, in PutBackInput) error {
	if _, err := uuid.Parse(in.ChangeID); err != nil {
		return catalog.ErrNotFound
	}
	return s.run(ctx, func(ctx context.Context) error {
		id, err := s.entityID(ctx, in.Ref)
		if err != nil {
			return err
		}
		var c storedChange
		var aspect bool
		err = s.db.QueryRowContext(ctx, `
			SELECT aspect, previous, value, TRUE FROM catalog_aspect_history WHERE id = $1 AND entity_id = $2
			UNION ALL SELECT what, previous, value, FALSE FROM catalog_definition_changes WHERE id = $1 AND entity_id = $2`,
			in.ChangeID, id).Scan(&c.what, (*[]byte)(&c.previous), (*[]byte)(&c.value), &aspect)
		if errors.Is(err, sql.ErrNoRows) {
			return catalog.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("reading the change: %w", err)
		}
		if aspect {
			return s.putBackAspect(ctx, id, c, in)
		}
		return s.putBackOwn(ctx, c, in)
	})
}

func (s *Store) putBackAspect(ctx context.Context, id string, change storedChange, in PutBackInput) error {
	name := catalog.AspectName(change.what)
	_, err := s.rewrite(ctx, rewriting{aspect: name, ids: []string{id}, by: in.By, reverts: in.ChangeID}, func(c carrier) (json.RawMessage, error) {
		if !holdsParts(name) {
			return change.previous, nil
		}
		return takeBack(name, c.was, change.previous, change.value)
	})
	return err
}

// takeBack is the current value without what a change from previous to value
// did.
func takeBack(name catalog.AspectName, current, previous, value json.RawMessage) (json.RawMessage, error) {
	var all [3][]part
	for i, raw := range []json.RawMessage{current, previous, value} {
		var err error
		if all[i], err = split(name, raw); err != nil {
			return nil, err
		}
	}
	now, before, after := all[0], all[1], all[2]
	for _, p := range without(after, before) {
		if i := at(now, p.key); i >= 0 {
			now = slices.Delete(now, i, i+1)
		}
	}
	for _, p := range without(before, after) {
		if i := at(now, p.key); i >= 0 {
			now[i] = p
		} else {
			now = append(now, p)
		}
	}
	return join(name, now)
}

// without are the parts that are not in others as they are.
func without(parts, others []part) []part {
	var out []part
	for _, p := range parts {
		if i := at(others, p.key); i < 0 || !same(others[i].val, p.val) {
			out = append(out, p)
		}
	}
	return out
}

func (s *Store) putBackOwn(ctx context.Context, change storedChange, in PutBackInput) error {
	e, err := s.find(ctx, in.Ref)
	if err != nil {
		return err
	}
	if change.what == whatMerged {
		return s.unmerge(ctx, e, change.value, in)
	}
	var was string
	if len(change.previous) > 0 {
		if err := json.Unmarshal(change.previous, &was); err != nil {
			return fmt.Errorf("reading what was before: %w", err)
		}
	}
	edit := Edit{Ref: in.Ref, By: in.By}
	switch {
	case change.what == whatParent:
		edit.Parent = &was
	case change.what == whatName && was != "":
		edit.Name = &was
	default:
		return catalog.ErrNotFound // the first name cannot be taken back
	}
	_, err = s.Edit(ctx, edit)
	return err
}
