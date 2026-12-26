// Package changesets is what the portal's page of changes to shared knowledge
// reads and undoes (#3340): each change with the name of what it changed, how,
// what was there before and after, the insights behind it, and whether it can
// be undone.
package changesets

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/sentence"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Store reads changes.
type Store struct{ DB *sql.DB }

// Reader is who asks.
type Reader struct {
	Email string
	// All reads every change.
	All bool
	// Reaches reports whether a reference is on a connection of theirs.
	Reaches func(reference string) bool
}

// change is one changeset as it is stored, with what it wrote as it is now.
type change struct {
	id                   string
	at                   time.Time
	by, approvedBy       string
	byName, approvedName string
	undone               bool
	undoneBy, undoneWhy  string
	undoneAt             *time.Time
	insightIDs           []string
	places               []place
	insights             []Insight
}

// place is one thing a change wrote.
type place struct {
	urn, kind  string // kind is the kind of change, such as create_page
	prev, next map[string]any
	// textChanged is set when the text of a page is different: the texts are
	// not read for a list.
	textChanged bool
	page        *pageNow
	entity      *entityNow
	rules       *rulesNow
	writes      []write
}

type pageNow struct {
	id, title string
	version   int
	deletedAt *time.Time
	updatedBy string
	updatedAt time.Time
	readable  bool
	// fixed is set when the caller may read the page and not change it.
	fixed bool
}

type entityNow struct {
	reference, name string
	kind            catalog.Kind
	removedAt       *time.Time
}

// rulesNow is the instructions for assistants.
type rulesNow struct {
	different bool
	updatedBy string
	updatedAt time.Time
}

// write is one part of a catalog entry that a change wrote.
type write struct {
	entity          entityNow
	column          string
	aspect          catalog.AspectName
	prev, value     json.RawMessage
	version, latest int
	latestBy        string
	latestAt        time.Time
}

// Insight is an insight behind a change.
type Insight struct {
	ID string `json:"id" example:"c4f1"`
	// Name is its first sentence.
	Name string `json:"name" example:"Gift cards count when they are used"`
	// Status is what became of it: waiting, approved, applied, declined or
	// outdated.
	Status string `json:"status" example:"applied"`
	// Gone is set for one that was taken back or deleted since.
	Gone bool `json:"gone"`
}

// eachPlace lists what each change wrote, one place or several. The texts of
// pages are most of what is stored, so a list leaves them out before anything
// else is done with a change, and only notes whether they are different.
func eachPlace(whole bool) string {
	prev, next := "c.previous_value", "c.new_value"
	if !whole {
		prev, next = withoutBody(prev), withoutBody(next)
	}
	return `knowledge_changesets c CROSS JOIN LATERAL jsonb_array_elements(
	CASE WHEN jsonb_array_length(c.targets) > 0 THEN c.targets ELSE jsonb_build_array(jsonb_build_object(
		'target_urn', c.target_urn, 'change_type', c.change_type, 'previous_value', ` + prev + `, 'new_value', ` + next + `,
		'body_changed', c.previous_value->>'body' IS DISTINCT FROM c.new_value->>'body')) END
	) WITH ORDINALITY x(t, n)`
}

func withoutBody(value string) string {
	return "(CASE WHEN jsonb_typeof(" + value + ") = 'object' THEN " + value + " - 'body' ELSE " + value + " END)"
}

// bodyChanged is whether the text of a page is different. One place of several
// has not been asked yet.
const bodyChanged = `COALESCE((x.t->>'body_changed')::boolean, x.t->'previous_value'->>'body' IS DISTINCT FROM x.t->'new_value'->>'body')`

// bodies are the texts a list does not read.
const bodies = ` - 'body' - 'text'`

// object is one of the values of a place, NULL when nothing was there before:
// that is stored as a JSON null, which has no texts to leave out.
func object(value string) string {
	v := "x.t->'" + value + "'"
	return "(CASE WHEN jsonb_typeof(" + v + ") = 'object' THEN " + v + " END)"
}

func statements() sq.StatementBuilderType { return sq.StatementBuilder.PlaceholderFormat(sq.Dollar) }

// load reads the change id, whole, or every change without the texts for an
// empty id. The newest is first.
func (s *Store) load(ctx context.Context, who Reader, id string) ([]*change, error) {
	only := sq.Expr("TRUE")
	without := bodies
	if id != "" {
		only, without = sq.Eq{"c.id": id}, ""
	}
	var all []*change
	places := map[string]map[int]*place{}
	var writes []func(map[string]map[int]*place)
	insights := map[string]Insight{}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { all, err = s.changes(gctx, only); return err })
	g.Go(func() error { return s.places(gctx, only, without, places) })
	g.Go(func() (err error) { writes, err = s.writes(gctx, only); return err })
	g.Go(func() error { return s.insights(gctx, only, insights) })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading what was changed: %w", err)
	}
	for _, put := range writes {
		put(places)
	}
	out := make([]*change, 0, len(all))
	for _, c := range all {
		of := places[c.id]
		for n := 1; n <= len(of); n++ {
			c.places = append(c.places, *of[n])
		}
		for _, id := range c.insightIDs {
			in, ok := insights[id]
			if !ok {
				in = Insight{ID: id, Gone: true}
			}
			c.insights = append(c.insights, in)
		}
		if c.shownTo(who) {
			out = append(out, c)
		}
	}
	return out, nil
}

// shownTo reports whether the caller may open everything the change wrote. A
// page that was deleted for good can no longer be judged, so only whoever
// changed it sees what was in it.
func (c *change) shownTo(who Reader) bool {
	if who.All {
		return true
	}
	for i := range c.places {
		if !c.places[i].shownTo(who, c.by) {
			return false
		}
	}
	return true
}

func (p *place) shownTo(who Reader, by string) bool {
	switch {
	case p.page != nil && !p.page.readable, p.page == nil && strings.HasPrefix(p.urn, pagePrefix) && !user.SameAddress(by, who.Email), !who.Reaches(p.urn):
		return false
	}
	return !slices.ContainsFunc(p.writes, func(w write) bool { return !who.Reaches(w.entity.reference) })
}

// The prefixes of what a change names beside catalog references.
const (
	pagePrefix  = "kp:"
	rulesPrefix = "ai:"
)

func (s *Store) changes(ctx context.Context, only sq.Sqlizer) ([]*change, error) {
	const approved = `COALESCE(NULLIF(c.approved_by, ''), CASE WHEN NOT c.rolled_back THEN (SELECT m.metadata->>'reviewed_by' FROM memory_records m
		WHERE m.id = c.source_insight_ids->>0) END, '')`
	q := statements().Select("c.id", "c.created_at", "c.applied_by", approved, listquery.NameOf("c.applied_by"), listquery.NameOf(approved),
		"c.rolled_back", "c.rolled_back_by", "c.rolled_back_at", "c.rolled_back_reason",
		"ARRAY(SELECT jsonb_array_elements_text(CASE WHEN jsonb_typeof(c.source_insight_ids) = 'array' THEN c.source_insight_ids ELSE '[]' END))").
		From("knowledge_changesets c").Where(only).OrderBy("c.created_at DESC", "c.id")
	var out []*change
	err := s.each(ctx, q, func(rows *sql.Rows) error {
		c := &change{}
		out = append(out, c)
		return rows.Scan(&c.id, &c.at, &c.by, &c.approvedBy, &c.byName, &c.approvedName,
			&c.undone, &c.undoneBy, &c.undoneAt, &c.undoneWhy, pq.Array(&c.insightIDs))
	})
	return out, err
}

func (s *Store) places(ctx context.Context, only sq.Sqlizer, without string, into map[string]map[int]*place) error {
	readable := knowledgepage.ReadableJoined(ctx, "p.id")
	if readable == nil {
		readable = sq.Expr("TRUE")
	}
	q := statements().Select("c.id", "x.n", "x.t->>'target_urn'", "x.t->>'change_type'",
		object("previous_value")+without, object("new_value")+without,
		bodyChanged,
		"p.id", "p.title", "p.current_version", "p.deleted_at", "p.updated_by", "p.updated_at", "COALESCE(p.project_id, '')").
		Column(sq.Expr("(?)", readable)).
		Columns("e.reference", "e.name", "e.kind", "e.removed_at",
			"g.value_text IS DISTINCT FROM x.t->'new_value'->>'text'", "g.updated_by", "g.updated_at").
		From(eachPlace(without == "") + `
		LEFT JOIN LATERAL (SELECT q.* FROM portal_knowledge_pages q
			WHERE x.t->>'target_urn' LIKE 'kp:%' AND (q.slug = substr(x.t->>'target_urn', 4) OR q.id = substr(x.t->>'target_urn', 4))
			  AND q.created_at <= c.created_at + INTERVAL '1 minute' ORDER BY q.created_at DESC LIMIT 1) p ON TRUE
		LEFT JOIN catalog_entities e ON e.reference = x.t->>'target_urn'
		LEFT JOIN config_entries g ON x.t->>'target_urn' LIKE 'ai:%' AND g.key = 'server.agent_instructions'`).
		Where(only)
	return s.each(ctx, q, func(rows *sql.Rows) error {
		var id string
		var n int
		p := &place{}
		var prev, next []byte
		var page struct {
			id, title, by sql.NullString
			project       string
			version       sql.NullInt64
			at            sql.NullTime
		}
		var entity struct{ reference, name, kind sql.NullString }
		var rules struct {
			by sql.NullString
			at sql.NullTime
		}
		var deleted, removed *time.Time
		var readable, different bool
		if err := rows.Scan(&id, &n, &p.urn, &p.kind, &prev, &next, &p.textChanged,
			&page.id, &page.title, &page.version, &deleted, &page.by, &page.at, &page.project, &readable,
			&entity.reference, &entity.name, &entity.kind, &removed, &different, &rules.by, &rules.at); err != nil {
			return fmt.Errorf("reading a place: %w", err)
		}
		_ = json.Unmarshal(prev, &p.prev) // the column holds an object
		_ = json.Unmarshal(next, &p.next)
		if page.id.Valid {
			p.page = &pageNow{
				id: page.id.String, title: page.title.String, version: int(page.version.Int64), deletedAt: deleted,
				updatedBy: page.by.String, updatedAt: page.at.Time, readable: readable,
				fixed: !knowledgepage.MayChange(ctx, page.project),
			}
		}
		if entity.reference.Valid {
			p.entity = &entityNow{reference: entity.reference.String, name: entity.name.String, kind: catalog.Kind(entity.kind.String), removedAt: removed}
		}
		if strings.HasPrefix(p.urn, rulesPrefix) {
			p.rules = &rulesNow{different: different, updatedBy: rules.by.String, updatedAt: rules.at.Time}
		}
		if into[id] == nil {
			into[id] = map[int]*place{}
		}
		into[id][n] = p
		return nil
	})
}

// anID is the form of the ids of the catalog. A change that names something
// else has written nothing that is still there.
const anID = `^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`

// writes reads the history of the catalog that belongs to the changes, each as
// a function that adds it to its place.
func (s *Store) writes(ctx context.Context, only sq.Sqlizer) ([]func(map[string]map[int]*place), error) {
	q := statements().Select("c.id", "x.n", "COALESCE(t.reference, e.reference)", "COALESCE(t.name, e.name)", "COALESCE(t.kind, e.kind)",
		"COALESCE(t.removed_at, e.removed_at)", "e.column_name", "h.aspect", "h.previous", "h.value", "h.version",
		"l.version", "l.written_by", "l.written_at").
		From(eachPlace(false)+`
		CROSS JOIN LATERAL jsonb_array_elements_text(CASE WHEN jsonb_typeof(x.t->'new_value'->'catalog_changes') = 'array'
			THEN x.t->'new_value'->'catalog_changes' ELSE '[]' END) WITH ORDINALITY w(id, m)
		JOIN catalog_aspect_history h ON h.id = CASE WHEN w.id ~ '`+anID+`' THEN w.id::uuid END
		JOIN catalog_entities e ON e.id = h.entity_id
		LEFT JOIN catalog_entities t ON t.id = e.parent_id AND e.kind = 'column'
		CROSS JOIN LATERAL (SELECT version, written_by, written_at FROM catalog_aspect_history
			WHERE entity_id = h.entity_id AND aspect = h.aspect ORDER BY version DESC LIMIT 1) l`).
		Where(only).OrderBy("c.id", "x.n", "w.m")
	var out []func(map[string]map[int]*place)
	err := s.each(ctx, q, func(rows *sql.Rows) error {
		var id string
		var n int
		var w write
		if err := rows.Scan(&id, &n, &w.entity.reference, &w.entity.name, &w.entity.kind, &w.entity.removedAt, &w.column, &w.aspect,
			(*[]byte)(&w.prev), (*[]byte)(&w.value), &w.version, &w.latest, &w.latestBy, &w.latestAt); err != nil {
			return fmt.Errorf("reading what was written: %w", err)
		}
		out = append(out, func(places map[string]map[int]*place) {
			if p := places[id][n]; p != nil {
				p.writes = append(p.writes, w)
			}
		})
		return nil
	})
	return out, err
}

// StatusOf is the status of the insight that a row of memory_records under
// alias m holds, in the words of the pages.
const StatusOf = `(CASE COALESCE(NULLIF(m.metadata->>'insight_status', ''), NULLIF(m.metadata->>'legacy_status', ''),
	CASE m.status WHEN 'archived' THEN 'rejected' WHEN 'superseded' THEN 'superseded' ELSE 'pending' END)
	WHEN 'approved' THEN 'approved' WHEN 'applied' THEN 'applied' WHEN 'rejected' THEN 'declined' WHEN 'superseded' THEN 'outdated' ELSE 'waiting' END)`

// TakenBack is the condition that whoever wrote the insight under alias m took
// it back: a review's decline archives it too, and says so.
const TakenBack = `(m.status = 'archived' AND COALESCE(NULLIF(m.metadata->>'insight_status', ''), NULLIF(m.metadata->>'legacy_status', ''), '') <> 'rejected')`

func (s *Store) insights(ctx context.Context, only sq.Sqlizer, into map[string]Insight) error {
	q := statements().Select("m.id", "left(m.content, 600)", StatusOf).From("memory_records m").
		Where("m.dimension = 'knowledge' AND NOT " + TakenBack).
		Where(sq.Expr("m.id IN (SELECT jsonb_array_elements_text(CASE WHEN jsonb_typeof(c.source_insight_ids) = 'array' THEN c.source_insight_ids ELSE '[]' END) FROM knowledge_changesets c WHERE ?)", only))
	return s.each(ctx, q, func(rows *sql.Rows) error {
		var in Insight
		var text string
		if err := rows.Scan(&in.ID, &text, &in.Status); err != nil {
			return fmt.Errorf("reading an insight: %w", err)
		}
		in.Name, _ = sentence.First(text)
		into[in.ID] = in
		return nil
	})
}

// each reads a statement without compiling it: the database takes longer over
// that than over the changes themselves.
func (s *Store) each(ctx context.Context, q sq.SelectBuilder, row func(*sql.Rows) error) error {
	if err := (listquery.SQL{Interpreted: true}).Read(ctx, s.DB, q, row); err != nil {
		return fmt.Errorf("reading the changes: %w", err)
	}
	return nil
}
