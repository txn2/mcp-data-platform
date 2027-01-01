// Package assetlist is the one list of assets the portal shows (#3354): the
// Assets page, what nobody opens (#3355), a saved view (#3359) and the
// administrator's list (#3449) are the same list with another reach, so every
// filter works beside every other one, on every page.
//
// Who may see a row is the portal's reach rule (internal/portal/reachstore),
// part of every statement, the numbers beside the filters included. Two
// filters say more than that somebody can open an asset, who else can open it
// and how often it was opened, and read only the caller's own rows unless the
// caller administers the portal.
package assetlist

import (
	"slices"
	"strconv"
	"strings"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/filekind"
	"github.com/txn2/mcp-data-platform/internal/portal/ownership"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/reachstore"
)

// The filters of the list, as f.<name> names them.
const (
	filterScope      = "scope"
	filterKind       = "kind"
	filterType       = "content_type"
	filterTag        = "tag"
	filterEveryTag   = "every_tag"
	filterOwner      = "owner"
	filterOwnerState = "owner_state"
	filterStatus     = "status"
	filterVerified   = "verified"
	filterStarred    = "starred"
	filterIncomplete = "incomplete"
	filterCollection = "collection"
	filterAccess     = "access"
	filterCreated    = "created"
	filterUpdated    = "updated"
	filterConnection = "connection"
	filterSource     = "source"
	filterUnopened   = "unopened"
)

// yes is the one value of a filter that is on or off.
const yes = "yes"

const (
	from = `portal_assets LEFT JOIN portal_asset_status st ON st.asset_id = portal_assets.id
		LEFT JOIN users own ON own.email = LOWER(portal_assets.owner_email)`
	ownerName = "COALESCE(NULLIF(TRIM(concat_ws(' ', own.first_name, own.last_name)), ''), portal_assets.owner_email)"
	opens     = "FROM portal_opens o WHERE o.target_type = 'asset' AND o.target_id = portal_assets.id"
	inItems   = `FROM portal_collection_items ci JOIN portal_collection_sections cs ON cs.id = ci.section_id
		WHERE ci.asset_id = portal_assets.id`
)

// assetTags is the tags of an asset as a list.
var assetTags = listquery.JSONList("portal_assets.tags")

// Caller is who the list is for.
type Caller struct {
	// Reach is what they can open, in every scope.
	Reach *portaldomain.Reach
	// Everyone lists the assets of all people, for an administrator who asked.
	Everyone bool
	// Key is whose stars are read (library.UserKey).
	Key string
	// OwnedOnly keeps the assets the caller owns: the lists an owner tidies from.
	OwnedOnly bool
}

const (
	// nothing is a condition no row meets.
	nothing      = "FALSE"
	collectionID = "portal_collections.id"
)

// owned is the condition that a row is the caller's own, or is read by an
// administrator who asked for everyone's.
func (c Caller) owned() sq.Sqlizer {
	if c.Everyone {
		return sq.Expr("TRUE")
	}
	return c.mine()
}

func (c Caller) mine() sq.Sqlizer {
	arms := c.Reach.Owner.Arms()
	or := sq.Or{sq.Expr(nothing)}
	if arms.UserID != "" {
		or = append(or, sq.Expr("portal_assets.owner_id = ?", arms.UserID))
	}
	if arms.Email != "" {
		or = append(or, sq.Expr("LOWER(portal_assets.owner_email) = LOWER(?)", arms.Email))
	}
	return or
}

// reach is the condition every statement of the list carries.
func (c Caller) reach() sq.Sqlizer {
	live := sq.Expr("portal_assets.deleted_at IS NULL")
	switch {
	case c.Everyone:
		return live
	case c.OwnedOnly:
		return sq.And{live, c.owned()}
	default:
		all := *c.Reach
		all.Scope = portaldomain.ScopeAll
		return sq.And{live, reachstore.AssetPredicate(&all)}
	}
}

// collections is the condition that a collection is one the caller can open: a
// filter by another person's collection says nothing of what it holds.
func (c Caller) collections() sq.Sqlizer {
	live := sq.Expr("portal_collections.deleted_at IS NULL")
	if c.Everyone {
		return live
	}
	all := *c.Reach
	all.Scope = portaldomain.ScopeAll
	return sq.And{live, reachstore.CollectionPredicate(&all)}
}

// terms are the caller's conditions as text, for the columns, filters and
// orders of a list, which take no parameters. Their values are the columns of
// one row, join, that the list is joined to; the same caller always gets the
// same names, so what terms writes fits every list of that caller.
type terms struct {
	names  []string
	values []any
}

// text is cond with the columns of the joined row for its values. A condition
// that cannot be written is one no row meets.
func (t *terms) text(cond sq.Sqlizer) string {
	q, args, err := cond.ToSql()
	if err != nil || strings.Count(q, "?") != len(args) {
		return nothing
	}
	var out strings.Builder
	for _, value := range args {
		before, after, _ := strings.Cut(q, "?")
		name := "v" + strconv.Itoa(len(t.names)+1)
		t.names, t.values = append(t.names, "?::text AS "+name), append(t.values, value)
		_, _ = out.WriteString(before + "me." + name)
		q = after
	}
	return "(" + out.String() + q + ")"
}

// join is the row of the values, nothing without any.
func (t *terms) join() sq.Sqlizer {
	if len(t.names) == 0 {
		return sq.Expr("")
	}
	return sq.Expr("CROSS JOIN (SELECT "+strings.Join(t.names, ", ")+") me", t.values...)
}

// assetTerms are the conditions the list of assets writes as text.
type assetTerms struct {
	terms
	mine, owned, collections string
}

func (c Caller) assetTerms() assetTerms {
	var t assetTerms
	t.mine, t.owned, t.collections = t.text(c.mine()), t.text(c.owned()), t.text(c.collections())
	return t
}

// access is who can open an asset, for a reader who may know: the owner and an
// administrator. Anyone else is told only that it is shared with them.
func (t *assetTerms) access() string {
	return "CASE WHEN " + t.owned + ` THEN COALESCE(NULLIF(ARRAY(SELECT DISTINCT CASE
			WHEN ps.access_mode = 'public' THEN 'link' WHEN ps.access_mode = 'authenticated' THEN 'signed_in'
			WHEN ps.shared_with_persona <> '' THEN 'persona' ELSE 'people' END ` + sharesOf + `), '{}'), ARRAY['owner'])
		ELSE ARRAY['shared_with_you'] END`
}

// sharesOf is every live share that opens an asset, its own and those of the
// collections it is in.
const sharesOf = `FROM portal_shares ps WHERE NOT ps.revoked AND (ps.expires_at IS NULL OR ps.expires_at > NOW())
	AND (ps.asset_id = portal_assets.id OR ps.collection_id IN (SELECT cs.collection_id ` + inItems +
	` AND EXISTS (SELECT 1 FROM portal_collections pc WHERE pc.id = cs.collection_id AND pc.deleted_at IS NULL)))`

// flag is a filter that is on or off.
func flag(cond string, args ...any) listquery.Filter {
	return listquery.Filter{Fixed: []string{yes}, Match: func([]string) (sq.Sqlizer, error) { return sq.Expr(cond, args...), nil }}
}

// list describes the assets c is shown. chosen are the filters asked for,
// which the tables of a connection are listed by.
func (c Caller) list(chosen map[string][]string) listquery.SQL {
	t := c.assetTerms()
	join := t.join()
	source := "ARRAY(SELECT s.target FROM portal_asset_sources s WHERE s.asset_id = portal_assets.id AND s.target <> ''"
	if conns := chosen[filterConnection]; len(conns) > 0 {
		join = sq.ConcatExpr(join, sq.Expr(" CROSS JOIN (SELECT ?::text[] AS connections) asked", pq.Array(conns)))
		source += " AND s.connection = ANY(asked.connections)"
	}
	l := listquery.SQL{
		From:    from,
		Join:    join,
		Reach:   c.reach(),
		Default: "portal_assets.updated_at DESC",
		Tie:     "portal_assets.id",
		Filters: map[string]listquery.Filter{
			filterScope: scopeFilter(c.mine()),
			filterKind:  {Column: filekind.SQL("portal_assets.content_type")},
			filterType:  {Column: "portal_assets.content_type"},
			filterTag: {Array: true, Column: "ARRAY(SELECT LOWER(t) FROM jsonb_array_elements_text(" + assetTags + ") t" +
				" WHERE t <> '' AND NOT starts_with(t, '_sys-'))"},
			filterEveryTag: {Match: func(tags []string) (sq.Sqlizer, error) {
				return sq.Expr("ARRAY(SELECT LOWER(t) FROM jsonb_array_elements_text("+assetTags+") t) @> ?::text[]", pq.Array(lowered(tags))), nil
			}},
			filterOwner:    {Column: "LOWER(portal_assets.owner_email)"},
			filterStatus:   {Column: "COALESCE(st.status, 'none')"},
			filterVerified: flag("EXISTS (SELECT 1 FROM portal_asset_verifications v WHERE v.asset_id = portal_assets.id AND (v.expires_at IS NULL OR v.expires_at > NOW()))"),
			filterStarred: flag("EXISTS (SELECT 1 FROM portal_favorites fav WHERE fav.target_type = 'asset' AND fav.target_id = portal_assets.id AND fav.user_id = ?)",
				c.Key),
			filterIncomplete: flag(`portal_assets.metadata @> '{"truncated": true}'`),
			filterCollection: {Array: true, Column: "ARRAY(SELECT portal_collections.id FROM portal_collections WHERE " + t.collections +
				" AND portal_collections.id IN (SELECT cs.collection_id " + inItems + "))"},
			filterAccess:     {Array: true, Column: t.access()},
			filterCreated:    {Time: "portal_assets.created_at"},
			filterUpdated:    {Time: "portal_assets.updated_at"},
			filterConnection: {Array: true, Column: "ARRAY(SELECT DISTINCT s.connection FROM portal_asset_sources s WHERE s.asset_id = portal_assets.id AND s.connection <> '')"},
			filterSource:     {Array: true, Column: source + ")"},
			filterUnopened:   {Fixed: []string{"30d", "90d", "180d", never}, Match: c.unopened},
		},
		Sorts: map[string]string{
			"name":        "LOWER(portal_assets.name)",
			"kind":        filekind.SQL("portal_assets.content_type"),
			"owner":       "LOWER(" + ownerName + ")",
			"status":      "st.status",
			"updated":     "portal_assets.updated_at",
			"created":     "portal_assets.created_at",
			"size":        "portal_assets.size_bytes",
			"opens":       "CASE WHEN " + t.owned + " THEN (SELECT SUM(o.open_count) " + opens + ") END",
			"last_opened": "CASE WHEN " + t.owned + " THEN (SELECT MAX(o.last_opened_at) " + opens + ") END",
		},
	}
	if c.Everyone {
		l.Filters[filterOwnerState] = listquery.Filter{Column: ownership.State("portal_assets")}
	}
	return l
}

func scopeFilter(owned sq.Sqlizer) listquery.Filter {
	return listquery.Filter{
		Fixed: []string{string(portaldomain.ScopeMine), string(portaldomain.ScopeShared)},
		Match: func(values []string) (sq.Sqlizer, error) {
			mine, shared := slices.Contains(values, string(portaldomain.ScopeMine)), slices.Contains(values, string(portaldomain.ScopeShared))
			switch {
			case mine == shared:
				return sq.Expr("TRUE"), nil
			case mine:
				return owned, nil
			default:
				return sq.Expr("NOT ?", owned), nil
			}
		},
	}
}

// never is the value of the unopened filter for an asset nobody ever opened.
const never = "never"

// unopened keeps the assets nobody opened in the last days given.
func (c Caller) unopened(values []string) (sq.Sqlizer, error) {
	or := sq.Or{}
	for _, v := range values {
		if v == never {
			or = append(or, sq.Expr("NOT EXISTS (SELECT 1 "+opens+")"))
			continue
		}
		days, err := strconv.Atoi(strings.TrimSuffix(v, "d"))
		if err != nil || days < 1 {
			return nil, &listquery.RefusedError{Msg: "f.unopened is never or a number of days such as 90d"}
		}
		or = append(or, sq.Expr("NOT EXISTS (SELECT 1 "+opens+" AND o.last_opened_at >= NOW() - make_interval(days => ?))", days))
	}
	return sq.And{c.owned(), or}, nil
}

func lowered(values []string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = strings.ToLower(strings.TrimSpace(v))
	}
	return out
}
