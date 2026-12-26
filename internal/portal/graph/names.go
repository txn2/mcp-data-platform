package graph

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/lib/pq"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// byStore is a set of references by what they are stored as.
type byStore struct{ pages, assets, collections, resources []string }

func split(refs []string) byStore {
	out := byStore{}
	for prefix, into := range map[string]*[]string{
		refscheme.KnowledgePage: &out.pages, refscheme.Asset: &out.assets,
		refscheme.Collection: &out.collections, refscheme.Resource: &out.resources,
	} {
		for _, ref := range refs {
			if id, ok := strings.CutPrefix(ref, prefix); ok {
				*into = append(*into, id)
			}
		}
	}
	return out
}

// resolve names the references the caller may open. gone are the ones that
// were deleted and that the caller is told nothing about, not even that there
// is something hidden.
func (rd *reading) resolve(refs []string) (known map[string]Node, gone map[string]bool, err error) {
	f := split(refs)
	known, gone = map[string]Node{}, map[string]bool{}
	if err := rd.pages(f.pages, known); err != nil {
		return nil, nil, err
	}
	others := slices.DeleteFunc(slices.Clone(refs), func(ref string) bool { return strings.HasPrefix(ref, refscheme.KnowledgePage) })
	if len(others) == 0 {
		return known, gone, nil
	}
	named, err := rd.Named(rd.r, others)
	if err != nil {
		return nil, nil, err
	}
	stored, gone, err := rd.stored(rd.r.Context(), others)
	if err != nil {
		return nil, nil, err
	}
	for _, ref := range others {
		if n, ok := named[ref]; ok {
			known[ref] = standing(ref, n, stored)
		} else if n, ok := stored[ref]; ok && n.mine {
			known[ref] = Node{Kind: n.kind, Name: n.name, State: Deleted}
		}
	}
	return known, gone, nil
}

// standing is a named item with what the catalog says of it.
func standing(ref string, n Node, stored map[string]row) Node {
	parsed, err := catalog.ParseRef(ref)
	if err != nil {
		return n
	}
	n.Kind = string(parsed.Kind)
	if parsed.Kind == catalog.KindDataset {
		n.Name = strings.Join(parsed.Path[max(0, len(parsed.Path)-2):], ".")
	}
	at, listed := stored[ref]
	switch {
	case listed && at.removed, !listed && parsed.Connection == "":
		n.State = Deleted
	case !listed && parsed.Kind == catalog.KindDataset:
		n.State = Unknown
	}
	return n
}

// pages adds the pages the caller may read, deleted ones too.
func (rd *reading) pages(ids []string, known map[string]Node) error {
	if len(ids) == 0 {
		return nil
	}
	q := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("p.id", "p.title", "p.deleted_at IS NOT NULL").
		From("portal_knowledge_pages p").Where("p.id = ANY(?) AND p."+knowledgepage.OrdinaryPages, pq.Array(ids))
	if rule := knowledgepage.ReadableJoined(rd.r.Context(), "p.id"); rule != nil {
		q = q.Where(rule)
	}
	rows, err := q.RunWith(rd.DB).QueryContext(rd.r.Context())
	if err != nil {
		return fmt.Errorf("reading the pages of the graph: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var deleted bool
		n := Node{Kind: knowledgepage.RefTargetKnowledgePage}
		if err := rows.Scan(&id, &n.Name, &deleted); err != nil {
			return fmt.Errorf("reading the pages of the graph: %w", err)
		}
		if deleted {
			n.State = Deleted
		}
		known[refscheme.KnowledgePage+id] = n
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading the pages of the graph: %w", err)
	}
	return nil
}

// row is an item as its table has it: removed from where it was, and whether
// the caller had it.
type row struct {
	kind, name    string
	removed, mine bool
}

// selectStored reads the catalog's items in $1, the tags among them that are on
// something and that nobody defined, and the deleted assets,
// collections and files in $5 to $7.
const selectStored = `
SELECT e.reference, e.kind, e.name, e.removed_at IS NOT NULL, false FROM catalog_entities e WHERE e.reference = ANY($1)
UNION ALL
SELECT 'mcp:tag:' || g.name, 'tag', g.name, false, false FROM (SELECT substr(r, 9) AS name FROM unnest($1::text[]) r WHERE r LIKE 'mcp:tag:%') g
WHERE NOT EXISTS (SELECT 1 FROM catalog_entities e WHERE e.reference = 'mcp:tag:' || g.name)
	AND EXISTS (SELECT 1 FROM catalog_aspects a WHERE a.aspect = 'tags' AND a.value @> jsonb_build_array(g.name))
UNION ALL
SELECT 'mcp:asset:' || a.id, 'asset', a.name, true, $4 OR a.owner_id = $2 OR lower(a.owner_email) = lower($3)
FROM portal_assets a WHERE a.id = ANY($5) AND a.deleted_at IS NOT NULL
UNION ALL
SELECT 'mcp:collection:' || c.id, 'collection', c.name, true, $4 OR c.owner_id = $2 OR lower(c.owner_email) = lower($3)
FROM portal_collections c WHERE c.id = ANY($6) AND c.deleted_at IS NOT NULL
UNION ALL
SELECT 'mcp:resource:' || i.id, 'resource', '', true, false FROM unnest($7::text[]) AS i (id)
WHERE NOT EXISTS (SELECT 1 FROM resources r WHERE r.id = i.id AND r.deleted_at IS NULL)`

func (rd *reading) stored(ctx context.Context, refs []string) (found map[string]row, gone map[string]bool, err error) {
	f := split(refs)
	found, gone = map[string]row{}, map[string]bool{}
	rows, err := rd.DB.QueryContext(ctx, selectStored, pq.Array(refs), rd.who.UserID, rd.who.Email, rd.who.Admin,
		pq.Array(f.assets), pq.Array(f.collections), pq.Array(f.resources))
	if err != nil {
		return nil, nil, fmt.Errorf("reading the items of the graph: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var ref string
		var at row
		if err := rows.Scan(&ref, &at.kind, &at.name, &at.removed, &at.mine); err != nil {
			return nil, nil, fmt.Errorf("reading the items of the graph: %w", err)
		}
		found[ref] = at
		if _, err := catalog.ParseRef(ref); err != nil && !at.mine {
			gone[ref] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("reading the items of the graph: %w", err)
	}
	return found, gone, nil
}
