package library

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	sq "github.com/Masterminds/squirrel"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/reachstore"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
)

// The orders of favorites.
const (
	// ByAdded is the last starred first.
	ByAdded = "added"
	// ByName is by name, in any letters.
	ByName = "name"
)

// Query is which entries are read: of which kinds, all of them when it names
// none, how many, and in which order.
type Query struct {
	Kinds []Kind
	Limit int
	// Sort is ByAdded, which is also the default, or ByName.
	Sort string
}

// Opener says which items of the other sections a person opens, each by its
// own section's rule (#3654). The person is the one on ctx.
type Opener interface {
	// Reaches reports whether they have the section a kind is in. Of a section
	// they do not have, nothing is read.
	Reaches(ctx context.Context, kind Kind) bool
	// Open is those among ids they can open, by id, with what the rule's own
	// read says of each: its name, its owner and when it changed.
	Open(ctx context.Context, kind Kind, ids []string) (map[string]Item, error)
	// Describe adds what a row shows of its kind and Open did not say.
	Describe(ctx context.Context, items []Item) error
}

// RecentEntries lists the items of q's kinds the person opened, newest first,
// that they can still open.
func (s *Store) RecentEntries(ctx context.Context, userID string, reach *portaldomain.Reach, q Query, by Opener) ([]Item, error) {
	return s.items(ctx, person{opens, userID, reach}, q, by)
}

// FavoriteEntries lists the items of q's kinds the person starred that they can
// still open.
func (s *Store) FavoriteEntries(ctx context.Context, userID string, reach *portaldomain.Reach, q Query, by Opener) ([]Item, error) {
	return s.items(ctx, person{stars, userID, reach}, q, by)
}

// StarredIDs is the ids of the items of one kind the person starred, however
// many they are. An application and a site have their name as the id, so of the
// kinds with an Opener only those they can still open are named.
func (s *Store) StarredIDs(ctx context.Context, userID string, kind Kind, by Opener) ([]string, error) {
	ids := []string{}
	if userID == "" || len(reached(ctx, []Kind{kind}, by)) == 0 {
		return ids, nil
	}
	starred, err := s.Starred(ctx, userID, kind)
	if err != nil || len(starred) == 0 {
		return ids, err
	}
	for id := range starred {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	if slices.Contains(assetKinds, kind) {
		return ids, nil
	}
	found, err := by.Open(ctx, kind, ids)
	if err != nil {
		return nil, fmt.Errorf("reading the items a person starred: %w", err)
	}
	return slices.DeleteFunc(ids, func(id string) bool { _, ok := found[id]; return !ok }), nil
}

// perPerson is one of the two per-person tables and the column it is
// ordered by.
type perPerson struct {
	table, at string
}

var (
	opens = perPerson{"portal_opens", "last_opened_at"}
	stars = perPerson{"portal_favorites", "created_at"}
)

// person is whose entries of which table are read, and what they can open.
type person struct {
	from  perPerson
	of    string
	reach *portaldomain.Reach
}

// maxRead is the most entries of a person one statement reads.
const maxRead = 500

// items reads the first q.Limit entries the person can open. The kinds whose
// rule is not part of the statement are judged after it, so where some are
// refused the next ones are read in their place.
func (s *Store) items(ctx context.Context, who person, q Query, by Opener) ([]Item, error) {
	kinds := reached(ctx, q.Kinds, by)
	if who.of == "" || !who.reach.Identified() || len(kinds) == 0 {
		return []Item{}, nil
	}
	all := *who.reach
	all.Scope = portaldomain.ScopeAll
	who.reach = &all
	list := entries{person: who, kinds: kinds, sort: q.Sort}
	limit := ClampLimit(q.Limit)
	out, seen := []Item{}, map[string]bool{}
	for size, skip := limit, 0; len(out) < limit; size, skip = min(size*4, maxRead), skip+size {
		read, err := s.read(ctx, list, size, skip)
		if err != nil {
			return nil, err
		}
		opened, err := judged(ctx, read, by)
		if err != nil {
			return nil, err
		}
		for _, it := range opened {
			// An item opened again between two reads is in both.
			if key := string(it.Kind) + ":" + it.ID; !seen[key] {
				seen[key] = true
				out = append(out, it)
			}
		}
		if len(read) < size {
			break
		}
	}
	out = out[:min(len(out), limit)]
	return out, s.describe(ctx, out, by)
}

// reached is the kinds among asked, or of all, whose section the person has.
func reached(ctx context.Context, asked []Kind, by Opener) []Kind {
	if len(asked) == 0 {
		asked = Kinds
	}
	out := []Kind{}
	for _, k := range Kinds {
		if slices.Contains(asked, k) && (slices.Contains(assetKinds, k) || by != nil && by.Reaches(ctx, k)) {
			out = append(out, k)
		}
	}
	return out
}

// judged is the entries the person can open, in their order.
func judged(ctx context.Context, read []Item, by Opener) ([]Item, error) {
	ids := map[Kind][]string{}
	for _, it := range read {
		if !slices.Contains(assetKinds, it.Kind) {
			ids[it.Kind] = append(ids[it.Kind], it.ID)
		}
	}
	found := make([]map[string]Item, len(Kinds))
	g, gctx := errgroup.WithContext(ctx)
	for n, kind := range Kinds {
		if len(ids[kind]) > 0 {
			g.Go(func() (err error) { found[n], err = by.Open(gctx, kind, ids[kind]); return err })
		}
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the items of a library: %w", err)
	}
	out := make([]Item, 0, len(read))
	for _, it := range read {
		if slices.Contains(assetKinds, it.Kind) {
			out = append(out, it)
			continue
		}
		if o, ok := found[slices.Index(Kinds, it.Kind)][it.ID]; ok {
			o.Kind, o.ID, o.At = it.Kind, it.ID, it.At
			out = append(out, o)
		}
	}
	return out, nil
}

// describe adds what the rows of each kind show.
func (s *Store) describe(ctx context.Context, items []Item, by Opener) error {
	if len(items) == 0 {
		return nil
	}
	if err := s.facts(ctx, items); err != nil {
		return err
	}
	if by == nil {
		return nil
	}
	if err := by.Describe(ctx, items); err != nil {
		return fmt.Errorf("reading what a library's items are: %w", err)
	}
	return nil
}

// entries is a person's rows in one of the two tables, of some kinds, in an
// order.
type entries struct {
	person
	kinds []Kind
	sort  string
}

func (s *Store) read(ctx context.Context, e entries, limit, skip int) ([]Item, error) {
	query, args, err := e.sql(limit, skip)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("reading the library: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Item{}
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.Kind, &it.ID, &it.Name, &it.ContentType, &it.OwnerEmail, &it.At, &it.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scanning a library entry: %w", err)
		}
		out = append(out, it)
	}
	return out, ended(rows)
}

func ended(rows *sql.Rows) error {
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading the library: %w", err)
	}
	return nil
}

// orders are the ways the entries are put in order. The kind and the id settle
// a tie, so that a later read goes on where this one stopped.
var orders = map[string]string{
	"":      "e.at DESC, e.kind, e.id",
	ByAdded: "e.at DESC, e.kind, e.id",
	ByName:  "lower(e.name), e.kind, e.id",
}

// sql renders the entries of every kind as one list.
func (e entries) sql(limit, skip int) (query string, args []any, err error) {
	parts := make([]sq.SelectBuilder, 0, len(e.kinds))
	for _, k := range e.kinds {
		parts = append(parts, e.part(k))
	}
	query, args, err = union(") e ORDER BY "+orders[e.sort]+" LIMIT ? OFFSET ?", []any{limit, skip}, parts...)
	return "SELECT * FROM (" + query, args, err
}

// live is where a kind's items are, the column an entry names one by, and the
// expression of its name. It leaves out the deleted ones.
type live struct{ table, id, name, content, owner, there string }

const (
	notDeleted  = "deleted_at IS NULL"
	always      = "TRUE"
	nameColumn  = "name"
	ownerColumn = "owner_email"
	titleColumn = "display_name"
)

var tables = map[Kind]live{
	KindAsset:       {"portal_assets", "id", nameColumn, "content_type", ownerColumn, notDeleted},
	KindCollection:  {"portal_collections", "id", nameColumn, "''", ownerColumn, notDeleted},
	KindView:        {"portal_views", "id", nameColumn, "''", ownerColumn, always},
	KindProject:     {"projects", "id", nameColumn, "''", "''", always},
	KindPage:        {"portal_knowledge_pages", "id", "title", "''", "''", notDeleted},
	KindFile:        {"resources", "id", titleColumn, "''", "''", notDeleted},
	KindPrompt:      {"prompts", "id::text", titleColumn, "''", "''", always},
	KindAutomation:  {"scripts", "id::text", titleColumn, "''", "''", always},
	KindApplication: {"applications", nameColumn, nameColumn, "''", "''", always},
	KindSite:        {"sites", nameColumn, nameColumn, "''", "''", always},
}

// part is the person's entries of one kind that are still there, and for an
// asset, a collection and a view only those they can open.
func (e entries) part(kind Kind) sq.SelectBuilder {
	t := tables[kind]
	column := func(c string) string {
		if c == "''" || c == always {
			return c
		}
		return t.table + "." + c
	}
	name := column(t.name)
	if t.name == titleColumn && kind != KindFile {
		name = "COALESCE(NULLIF(" + name + ", ''), " + t.table + ".name)"
	}
	q := sq.Select("'"+string(kind)+"' AS kind", column(t.id)+" AS id", name+" AS name", column(t.content)+" AS content_type",
		column(t.owner)+" AS owner_email", "l."+e.from.at+" AS at", t.table+".updated_at AS updated_at").
		From(e.from.table + " l").
		Join(t.table + " ON " + column(t.id) + " = l.target_id").
		Where(sq.Eq{"l.user_id": e.of, "l.target_type": kind.stored()}).
		Where(column(t.there))
	switch kind {
	case KindAsset:
		return q.Where(opened(e.reach, reachstore.AssetPredicate))
	case KindCollection:
		return q.Where(opened(e.reach, reachstore.CollectionPredicate))
	case KindView:
		return q.Where(views.VisiblePredicate(e.reach)) // while it is shared with them (#2505)
	default:
		return q
	}
}
