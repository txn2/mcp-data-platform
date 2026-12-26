package assetlist

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/filekind"
	"github.com/txn2/mcp-data-platform/internal/portal/ownership"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/reachstore"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
)

// The collections of the portal as one list (#3360, #3450), as the assets are.

const collectionsPath = "/api/v1/portal/collections/list"

// CollectionRow is a collection in the list.
type CollectionRow struct {
	ID         string `json:"id" example:"col_01HK7R8Z"`
	Name       string `json:"name" example:"Monday pack"`
	OwnerID    string `json:"owner_id"`
	OwnerEmail string `json:"owner_email" example:"jordan@example.com"`
	// Description is the start of the purpose, at most 500 characters.
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	// UpdatedAt is the version a change is based on (If-Match).
	UpdatedAt time.Time `json:"updated_at"`
	Sections  int       `json:"sections" example:"4"`
	// Assets is how many assets in it the caller can open, and First the
	// first four of them, for its picture.
	Assets int     `json:"assets" example:"10"`
	First  []First `json:"first"`
	// Tags are the tags of its assets.
	Tags       []string `json:"tags"`
	Mine       bool     `json:"mine"`
	Permission string   `json:"permission" example:"owner"`
	MayChange  bool     `json:"may_change"`
	Starred    bool     `json:"starred"`
	// Shared is who else can open it, to its owner and an administrator only.
	Shared     *Shared                   `json:"shared,omitempty"`
	OwnerState string                    `json:"owner_state,omitempty" example:"left"`
	Projects   []project.Ref             `json:"projects"`
	Attributes []linkfilter.RowAttribute `json:"attributes"`
}

// First is an asset in the picture of a collection. The two versions go into
// the address of its thumbnail, as in the list of assets.
type First struct {
	ID                   string `json:"id"`
	Name                 string `json:"name" example:"Weekly sales by store"`
	Kind                 string `json:"kind" example:"csv"`
	ContentType          string `json:"content_type" example:"text/csv"`
	ThumbnailVersion     int    `json:"thumbnail_version"`
	ThumbnailDarkVersion int    `json:"thumbnail_dark_version"`
	HasThumbnail         bool   `json:"has_thumbnail"`
}

// CollectionPage is a page of the list.
type CollectionPage struct {
	Items []CollectionRow `json:"items"`
	listquery.Counts
	Removed []string `json:"removed_filters"`
}

const (
	collectionsFrom = `portal_collections LEFT JOIN users own ON own.email = LOWER(portal_collections.owner_email)`
	collectionOwner = "COALESCE(NULLIF(TRIM(concat_ws(' ', own.first_name, own.last_name)), ''), portal_collections.owner_email)"
	sharesOfColl    = `FROM portal_shares ps WHERE NOT ps.revoked AND (ps.expires_at IS NULL OR ps.expires_at > NOW()) AND ps.collection_id = portal_collections.id`

	filterAssets = "assets"
	noAssets     = "none"
)

// opened is the condition that an asset is live and one the caller can open.
func (c Caller) opened() sq.Sqlizer {
	live := sq.Expr("portal_assets.deleted_at IS NULL")
	if c.Everyone {
		return live
	}
	all := *c.Reach
	all.Scope = portaldomain.ScopeAll
	return sq.And{live, reachstore.AssetPredicate(&all)}
}

func (c Caller) ownsCollection() sq.Sqlizer {
	if c.Reach.Owner.UserID == "" {
		return sq.Expr(nothing)
	}
	return sq.Expr("(portal_collections.owner_id = ?)", c.Reach.Owner.UserID)
}

// collectionTerms are the conditions the list of collections writes as text.
type collectionTerms struct {
	terms
	// inside is the assets of a collection the caller can open, in its order.
	mine, inside string
}

func (c Caller) collectionTerms() collectionTerms {
	var t collectionTerms
	t.mine = t.text(c.ownsCollection())
	t.inside = "FROM portal_collection_sections cs JOIN portal_collection_items ci ON ci.section_id = cs.id JOIN portal_assets ON portal_assets.id = ci.asset_id" +
		" WHERE cs.collection_id = portal_collections.id AND " + t.text(c.opened())
	return t
}

func (c Caller) collectionList() listquery.SQL {
	t := c.collectionTerms()
	inside := t.inside
	l := listquery.SQL{
		From:    collectionsFrom,
		Join:    t.join(),
		Reach:   c.collections(),
		Default: "portal_collections.updated_at DESC",
		Tie:     collectionID,
		Search: func(text string) sq.Sqlizer {
			return listquery.Contains(text, "portal_collections.name", "portal_collections.description", "portal_collections.owner_email", collectionOwner,
				"(SELECT string_agg(portal_assets.tags::text, ' ') "+inside+")")
		},
		Best: func(text string) sq.Sqlizer {
			return sq.Expr("CASE WHEN ? THEN 0 ELSE 1 END", listquery.Contains(text, "portal_collections.name"))
		},
		Filters: map[string]listquery.Filter{
			filterScope: scopeFilter(c.ownsCollection()),
			filterTag: {Array: true, Column: "ARRAY(SELECT DISTINCT LOWER(t) FROM (SELECT portal_assets.tags AS tags " + inside +
				") held, jsonb_array_elements_text(held.tags) t WHERE t <> '' AND NOT starts_with(t, '_sys-'))"},
			filterOwner: {Column: "LOWER(portal_collections.owner_email)"},
			filterStarred: flag("EXISTS (SELECT 1 FROM portal_favorites fav WHERE fav.target_type = 'collection' AND fav.target_id = portal_collections.id AND fav.user_id = ?)",
				c.Key),
			filterAssets: {Fixed: []string{noAssets}, Match: func(values []string) (sq.Sqlizer, error) {
				for _, v := range values {
					if v != noAssets {
						return nil, &listquery.RefusedError{Msg: "f.assets is none, for collections without assets"}
					}
				}
				return sq.Expr("NOT EXISTS (SELECT 1 " + inside + ")"), nil
			}},
			filterCreated: {Time: "portal_collections.created_at"},
			filterUpdated: {Time: "portal_collections.updated_at"},
		},
		Sorts: map[string]string{
			"name":    "LOWER(portal_collections.name)",
			"owner":   "LOWER(" + collectionOwner + ")",
			"assets":  "(SELECT COUNT(DISTINCT portal_assets.id) " + inside + ")",
			"updated": "portal_collections.updated_at",
			"created": "portal_collections.created_at",
		},
	}
	if c.Everyone {
		l.Filters[filterOwnerState] = listquery.Filter{Column: ownership.State("portal_collections")}
	}
	return l
}

// collectionsOf is the list and the request as the statements run them.
func collectionsOf(ctx context.Context, c Caller, in Asked) (*question, error) {
	req, l, removed := in.Request, c.collectionList(), []string{}
	req.Filters = map[string][]string{}
	for name, values := range in.Filters {
		req.Filters[name] = values
		if name == filterTag || name == filterOwner {
			req.Filters[name] = lowered(values)
		}
	}
	if in.Attributes != nil {
		l.Reach = sq.And{l.Reach, in.Attributes}
	}
	p, err := linkfilter.ProjectsOf(ctx, linkfilter.KindCollection, collectionID)
	if err != nil {
		return nil, wrappedCollections(err)
	}
	l.Filters[linkfilter.ProjectFilter] = p.Filter()
	if p.Keep(&req) {
		removed = append(removed, linkfilter.ProjectFilter)
	}
	return &question{req: req, list: l, projects: p, removed: removed}, nil
}

// Collections answers a request for the list of collections for c.
func (s *Store) Collections(ctx context.Context, c Caller, in Asked) (*CollectionPage, error) {
	ask, err := collectionsOf(ctx, c, in)
	if err != nil {
		return nil, err
	}
	out := &CollectionPage{Items: []CollectionRow{}, Removed: ask.removed}
	var byProject []listquery.Value
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { out.Items, err = s.collectionRows(gctx, c, ask.list, ask.req); return err })
	g.Go(func() (err error) {
		out.Counts, err = ask.list.Count(gctx, s.DB, ask.req)
		return wrappedCollections(err)
	})
	g.Go(func() (err error) {
		byProject, err = ask.projects.Count(gctx, s.DB, ask.list, ask.req)
		return wrappedCollections(err)
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the list: %w", err)
	}
	out.Filters[linkfilter.ProjectFilter] = byProject
	if c.Everyone {
		ownership.Labels(out.Filters[filterOwnerState])
	}
	return out, nil
}

func wrappedCollections(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("listing collections: %w", err)
}

// firsts is how many assets a collection's picture shows.
const firsts = "4"

func (c Caller) collectionFacts() string {
	t := c.collectionTerms()
	inside, told := t.inside, t.mine
	if c.Everyone {
		told = "TRUE"
	}
	return `json_build_object(
		'sections', (SELECT COUNT(*) FROM portal_collection_sections cs WHERE cs.collection_id = portal_collections.id),
		'assets', (SELECT COUNT(DISTINCT portal_assets.id) ` + inside + `),
		'first', (SELECT COALESCE(json_agg(f.one), '[]') FROM (SELECT json_build_object('id', portal_assets.id, 'name', portal_assets.name,
			'content_type', portal_assets.content_type, 'thumbnail_version', portal_assets.thumbnail_version,
			'thumbnail_dark_version', portal_assets.thumbnail_dark_version, 'has_thumbnail', portal_assets.thumbnail_s3_key <> '') AS one ` +
		inside + ` ORDER BY cs.position, ci.position, ci.id LIMIT ` + firsts + `) f),
		'tags', (SELECT COALESCE(json_agg(DISTINCT t), '[]') FROM (SELECT portal_assets.tags AS tags ` + inside + `) held,
			jsonb_array_elements_text(held.tags) t WHERE t <> '' AND NOT starts_with(t, '_sys-')),
		'owner_state', ` + ownership.State("portal_collections") + `,
		'mine', ` + t.mine + `, 'told', ` + told + `,
		'shared', (SELECT json_build_object('people', COUNT(DISTINCT p.person), 'personas', COUNT(DISTINCT p.persona),
			'signed_in', COALESCE(BOOL_OR(p.access_mode = 'authenticated'), FALSE), 'link', COALESCE(BOOL_OR(p.access_mode = 'public'), FALSE),
			'person', CASE WHEN COUNT(DISTINCT p.person) = 1 THEN MAX(p.email) END,
			'persona', CASE WHEN COUNT(DISTINCT p.persona) = 1 THEN MAX(p.persona) END)
			FROM (SELECT ps.access_mode, LOWER(ps.shared_with_email) AS email, NULLIF(ps.shared_with_persona, '') AS persona,
				COALESCE(LOWER(NULLIF(ps.shared_with_email, '')), NULLIF(ps.shared_with_user_id, '')) AS person ` + sharesOfColl + `) p))`
}

func (s *Store) collectionRows(ctx context.Context, c Caller, l listquery.SQL, req listquery.Request) ([]CollectionRow, error) {
	q, err := l.Rows(req, collectionID, "portal_collections.name", "portal_collections.owner_id", "portal_collections.owner_email",
		"LEFT(portal_collections.description, 500)", "portal_collections.created_at", "portal_collections.updated_at", c.collectionFacts())
	if err != nil {
		return nil, wrappedCollections(err)
	}
	q = q.Column("EXISTS (SELECT 1 FROM portal_favorites fav WHERE fav.target_type = 'collection' AND fav.target_id = portal_collections.id AND fav.user_id = ?)", c.Key)
	out := []CollectionRow{}
	err = l.Read(ctx, s.DB, q, func(rows *sql.Rows) error {
		r, err := scanCollection(rows, c)
		out = append(out, r)
		return err
	})
	if err != nil {
		return nil, wrappedCollections(err)
	}
	return out, s.finishCollections(ctx, c, out)
}

func scanCollection(rows *sql.Rows, c Caller) (CollectionRow, error) {
	var r CollectionRow
	var raw []byte
	if err := rows.Scan(&r.ID, &r.Name, &r.OwnerID, &r.OwnerEmail, &r.Description, &r.CreatedAt, &r.UpdatedAt, &raw, &r.Starred); err != nil {
		return r, fmt.Errorf("reading a collection: %w", err)
	}
	f := struct {
		*CollectionRow
		Told   bool   `json:"told"`
		State  string `json:"owner_state"`
		Shared Shared `json:"shared"`
	}{CollectionRow: &r}
	if err := json.Unmarshal(raw, &f); err != nil {
		return r, fmt.Errorf("reading a collection: %w", err)
	}
	if f.Told {
		r.Shared = &f.Shared
	}
	if c.Everyone {
		r.OwnerState = f.State
	}
	for i := range r.First {
		r.First[i].Kind = filekind.Of(r.First[i].ContentType)
	}
	return r, nil
}

func (s *Store) finishCollections(ctx context.Context, c Caller, rows []CollectionRow) error {
	ids, shared := make([]string, len(rows)), []string{}
	for i := range rows {
		if ids[i] = rows[i].ID; !rows[i].Mine && !c.Everyone {
			shared = append(shared, rows[i].ID)
		}
	}
	var may map[string]portaldomain.SharePermission
	var linked map[string]linkfilter.Row
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		may, err = reachstore.CollectionPermissions(gctx, s.DB, shared, c.Reach)
		return wrappedCollections(err)
	})
	g.Go(func() (err error) {
		linked, err = linkfilter.Rows(gctx, linkfilter.KindCollection, ids)
		return wrappedCollections(err)
	})
	if err := g.Wait(); err != nil {
		return fmt.Errorf("reading what is beside the collections: %w", err)
	}
	for i := range rows {
		r := &rows[i]
		r.Permission = permission(c, r.Mine, may[r.ID])
		r.MayChange = r.Permission != string(portaldomain.PermissionViewer)
		r.Projects, r.Attributes = orEmpty(linked[r.ID].Projects), orEmpty(linked[r.ID].Attributes)
	}
	return nil
}

// collections handles GET /api/v1/portal/collections/list.
//
// @Summary      List collections with filters and counts
// @Description  The collections the caller can open, a page at a time (#3360). Each row has the number of assets in it the caller can open, the first four of them, its tags, owner, star, projects and attributes, and for its owner who it is shared with. Every filter works beside every other. q finds words in the name, the purpose, the owner and the tags inside. everyone=true lists every collection, for an administrator. A project the caller cannot open is left out and named in removed_filters.
// @Tags         Collections
// @Produce      json
// @Param        q              query  string    false  "Words to find"
// @Param        f.scope        query  []string  false  "mine, shared"  collectionFormat(multi)
// @Param        f.tag          query  []string  false  "Tags of the assets inside"  collectionFormat(multi)
// @Param        f.owner        query  []string  false  "Owner addresses"  collectionFormat(multi)
// @Param        f.owner_state  query  []string  false  "left, key or person; with everyone=true"  collectionFormat(multi)
// @Param        f.starred      query  string    false  "yes"
// @Param        f.assets       query  string    false  "none: collections without assets"
// @Param        f.project      query  []string  false  "A project id with its sub-projects, only:<id> without them, or none"  collectionFormat(multi)
// @Param        f.created      query  []string  false  "7d, 30d or days such as 2026-12-01..2026-12-05"  collectionFormat(multi)
// @Param        f.updated      query  []string  false  "As f.created"  collectionFormat(multi)
// @Param        attr           query  []string  false  "Attribute filters, at most 10"  collectionFormat(multi)
// @Param        sort           query  string    false  "name, owner, assets, updated or created; a leading minus turns it around"
// @Param        page           query  int       false  "Page, from 1"
// @Param        per_page       query  int       false  "Collections a page, at most 200 (default 50)"
// @Param        tz             query  string    false  "The time zone days are in"
// @Param        everyone       query  bool      false  "Every collection; administrators only"
// @Success      200  {object}  CollectionPage
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections/list [get]
func (a *api) collections(w http.ResponseWriter, r *http.Request) {
	c, ok := CallerOf(w, r, a.access)
	if !ok {
		return
	}
	in, err := readCollections(r, c)
	if err != nil {
		Refuse(w, r, err)
		return
	}
	page, err := a.store.Collections(r.Context(), c, in)
	if err != nil {
		Refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, page)
}

func readCollections(r *http.Request, c Caller) (Asked, error) {
	fields := c.collectionList().Fields()
	fields.Filters = append(fields.Filters, linkfilter.ProjectFilter)
	req, err := listquery.Read(r, fields)
	if err != nil {
		return Asked{}, wrappedCollections(err)
	}
	cond, err := linkfilter.Attributed(r.Context(), r, linkfilter.KindCollection, collectionID)
	return Asked{Request: req, Attributes: cond}, wrappedCollections(err)
}

// Contents asks for the assets of one collection.
type Contents struct {
	Collection, Section, Query string
	Page, PerPage              int
}

// Item is an asset at its place in a collection.
type Item struct {
	ID        string `json:"id"`
	SectionID string `json:"section_id"`
	Position  int    `json:"position"`
	AssetID   string `json:"asset_id"`
	// Asset is the asset, absent when it was deleted or the caller cannot
	// open it.
	Asset *Row `json:"asset,omitempty"`
}

// Items reads a page of the assets of a collection, in its order, and how many
// there are. The caller has been let into the collection. A search finds names
// and descriptions of the assets the caller can open.
func (s *Store) Items(ctx context.Context, c Caller, in Contents) (items []Item, total int, err error) {
	q := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select("ci.id", "cs.id", "ci.position", "ci.asset_id", "portal_assets.id IS NOT NULL", "COUNT(*) OVER ()").
		From("portal_collection_sections cs").Join("portal_collection_items ci ON ci.section_id = cs.id").
		JoinClause(sq.Expr("LEFT JOIN portal_assets ON portal_assets.id = ci.asset_id AND ?", c.opened())).
		Where(sq.Eq{"cs.collection_id": in.Collection})
	if in.Section != "" {
		q = q.Where(sq.Eq{"cs.id": in.Section})
	}
	if text := strings.TrimSpace(in.Query); text != "" {
		q = q.Where("portal_assets.id IS NOT NULL").Where(listquery.Contains(text, "portal_assets.name", "portal_assets.description"))
	}
	per, from := uint64(max(in.PerPage, 1)), uint64(max(in.Page-1, 0))
	rows, err := q.OrderBy("cs.position", "ci.position", "ci.id").Limit(per).Offset(from * per).RunWith(s.DB).QueryContext(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("reading the assets of a collection: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items, open := []Item{}, []string{}
	for rows.Next() {
		var it Item
		var can bool
		if err := rows.Scan(&it.ID, &it.SectionID, &it.Position, &it.AssetID, &can, &total); err != nil {
			return nil, 0, fmt.Errorf("reading the assets of a collection: %w", err)
		}
		if can {
			open = append(open, it.AssetID)
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("reading the assets of a collection: %w", err)
	}
	found, err := s.ByID(ctx, c, open)
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		items[i].Asset = found[items[i].AssetID]
	}
	return items, total, nil
}

// ByID is the rows of the list for the assets ids names that c can open.
func (s *Store) ByID(ctx context.Context, c Caller, ids []string) (map[string]*Row, error) {
	out := make(map[string]*Row, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	l := c.list(nil)
	l.Reach = sq.And{l.Reach, sq.Eq{"portal_assets.id": ids}}
	rows, err := s.rows(ctx, c, l, listquery.Request{Page: 1, PerPage: len(ids)})
	if err != nil {
		return nil, err
	}
	for i := range rows {
		out[rows[i].ID] = &rows[i]
	}
	return out, nil
}
