package reachstore

import (
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// NarrowPredicates renders a view's further filters (#2505) over portal_assets
// in the outer statement, one condition each. r is the person the listing is
// for: a collection filter matches only when the collection is one r can open,
// so a filter naming another person's collection reveals nothing of what it
// holds. A nil reach (the administrator's every-owner listing) opens every
// live collection.
func NarrowPredicates(r *portaldomain.Reach, n portaldomain.AssetNarrow) []sq.Sqlizer {
	var out []sq.Sqlizer
	if len(n.ContentTypes) > 0 {
		out = append(out, sq.Expr("portal_assets.content_type = ANY(?)", pq.Array(n.ContentTypes)))
	}
	if n.CollectionID != "" {
		out = append(out, collectionMember(r, n.CollectionID))
	}
	for _, b := range []struct {
		cond string
		at   *time.Time
	}{
		{"portal_assets.created_at >= ?", n.CreatedFrom},
		{"portal_assets.created_at < ?", n.CreatedTo},
		{"portal_assets.updated_at >= ?", n.UpdatedFrom},
		{"portal_assets.updated_at < ?", n.UpdatedTo},
	} {
		if b.at != nil {
			out = append(out, sq.Expr(b.cond, *b.at))
		}
	}
	if n.SourceConnection != "" || n.SourceTarget != "" {
		out = append(out, sourcePredicate(n.SourceConnection, n.SourceTarget))
	}
	return out
}

// collectionMember matches an asset in a live collection the reach can open.
func collectionMember(r *portaldomain.Reach, collectionID string) sq.Sqlizer {
	member := sq.Expr("EXISTS (SELECT 1 FROM portal_collection_items ci"+
		" JOIN portal_collection_sections cs ON cs.id = ci.section_id"+
		" JOIN portal_collections pc ON pc.id = cs.collection_id AND pc.deleted_at IS NULL"+
		" WHERE cs.collection_id = ? AND ci.asset_id = portal_assets.id)", collectionID)
	if r == nil {
		return member
	}
	all := *r
	all.Scope = portaldomain.ScopeAll
	cond, args, err := CollectionPredicate(&all).ToSql()
	if err != nil {
		return sq.Expr(matchNothing)
	}
	opens := sq.Expr("EXISTS (SELECT 1 FROM portal_collections WHERE portal_collections.id = ? AND "+
		"portal_collections.deleted_at IS NULL AND ("+cond+"))", append([]any{collectionID}, args...)...)
	return sq.And{member, opens}
}

// sourcePredicate matches an asset built from the connection and target
// (either may be blank). A target matches as written or by its trailing
// dotted parts, case-insensitively, the way a table is named with or without
// its catalog and schema.
func sourcePredicate(connection, target string) sq.Sqlizer {
	conds := sq.And{sq.Expr("s.asset_id = portal_assets.id")}
	if connection != "" {
		conds = append(conds, sq.Expr("s.connection = ?", strings.TrimSpace(connection)))
	}
	if t := strings.ToLower(strings.TrimSpace(target)); t != "" {
		conds = append(conds, sq.Or{sq.Expr("s.target = ?", t), sq.Expr("s.target LIKE ?", "%."+escapeLike(t))})
	}
	cond, args, err := conds.ToSql()
	if err != nil {
		return sq.Expr(matchNothing)
	}
	return sq.Expr("EXISTS (SELECT 1 FROM portal_asset_sources s WHERE "+cond+")", args...)
}

// escapeLike escapes LIKE's wildcards in a literal.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
