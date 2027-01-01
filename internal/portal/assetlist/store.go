package assetlist

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"github.com/pgvector/pgvector-go"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/ftsquery"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/opranking"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/filekind"
	"github.com/txn2/mcp-data-platform/internal/portal/ownership"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/reachstore"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/thumbtypes"
)

// Row is an asset in the list. The fields of the asset are the ones GET
// /assets/{id} answers, without its provenance.
type Row struct {
	portaldomain.Asset
	// Kind is what the asset is, and KindLabel its name for a person.
	Kind      string `json:"kind" example:"csv"`
	KindLabel string `json:"kind_label" example:"Table (CSV)"`
	Mine      bool   `json:"mine"`
	// Permission is what the caller may do: owner, editor or viewer.
	Permission string `json:"permission" example:"owner"`
	MayChange  bool   `json:"may_change"`
	Starred    bool   `json:"starred"`
	// Incomplete is an export that was cut at a limit.
	Incomplete bool `json:"incomplete"`
	// Shared is who else can open it, to its owner and an administrator only.
	Shared *Shared `json:"shared,omitempty"`
	// Opens and LastOpened count everybody's opens, to the same two only.
	Opens      *int64  `json:"opens,omitempty" example:"12"`
	LastOpened *string `json:"last_opened,omitempty" example:"2026-12-01T09:30:00Z"`
	// OwnerState is left, key or person, in the administrator's list only.
	OwnerState string `json:"owner_state,omitempty" example:"left"`
	// Projects are those of the caller's projects it is in, and Attributes the
	// ones lists show.
	Projects   []project.Ref             `json:"projects"`
	Attributes []linkfilter.RowAttribute `json:"attributes"`
}

// Shared is who can open an asset besides its owner.
type Shared struct {
	People   int  `json:"people" example:"3"`
	Personas int  `json:"personas" example:"1"`
	SignedIn bool `json:"signed_in"`
	Link     bool `json:"link"`
	// Person is the one person it is shared with, when it is only one, and
	// Persona the one persona.
	Person  string `json:"person,omitempty" example:"jordan@example.com"`
	Persona string `json:"persona,omitempty" example:"finance"`
}

// Page is a page of the list.
type Page struct {
	Items []Row `json:"items"`
	listquery.Counts
	// SizeBytes is the size of every asset that matches, on all pages.
	SizeBytes int64 `json:"size_bytes" example:"48210344"`
	// Removed are the filters left out because the caller cannot open what they
	// name, such as a project.
	Removed []string `json:"removed_filters"`
}

// Store reads the list.
type Store struct {
	DB *sql.DB
	// Versions shows a row its caller only reads at its published version (#2510).
	Versions portaldomain.VersionReader
	// Embed turns the search into a vector; nil finds by words alone.
	Embed func(ctx context.Context, text string) []float32
	// Views reads the view whose hidden collections a saved filter names.
	Views ViewReader
}

// Asked is one request for the list.
type Asked struct {
	listquery.Request
	// Attributes is the condition of the filters by attribute, nil without any.
	Attributes sq.Sqlizer
	// OnlyRows leaves out the numbers beside the filters and the size of all.
	OnlyRows bool
}

// Fields are the filters and orders c can use.
func Fields(c Caller) listquery.Fields {
	f := c.list(nil).Fields()
	f.Filters = append(f.Filters, linkfilter.ProjectFilter)
	f.MaxSearch = views.MaxQueryLen
	return f
}

// matched bounds how many assets one search finds.
const matched = 10_000

// List answers a request for c.
func (s *Store) List(ctx context.Context, c Caller, in Asked) (*Page, error) {
	ask, err := s.questionOf(ctx, c, in)
	if err != nil {
		return nil, err
	}
	out := &Page{Items: []Row{}, Removed: ask.removed}
	if in.OnlyRows {
		req := ask.req.PastPage()
		rows, err := s.rows(ctx, c, ask.list, req)
		out.Items, out.Counts = listquery.Cut(rows, req)
		return out, err
	}
	var byProject []listquery.Value
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { out.Items, err = s.rows(gctx, c, ask.list, ask.req); return err })
	g.Go(func() (err error) { out.Counts, err = ask.list.Count(gctx, s.DB, ask.req); return wrapped(err) })
	g.Go(func() (err error) {
		byProject, err = ask.projects.Count(gctx, s.DB, ask.list, ask.req)
		return wrapped(err)
	})
	g.Go(func() (err error) { out.SizeBytes, err = s.size(gctx, ask.list, ask.req); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the list: %w", err)
	}
	out.Filters[linkfilter.ProjectFilter] = byProject
	filekind.Labels(out.Filters[filterKind])
	if c.Everyone {
		ownership.Labels(out.Filters[filterOwnerState])
	}
	return out, s.nameCollections(ctx, out.Filters[filterCollection])
}

func wrapped(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("listing assets: %w", err)
}

// question is a list and a request as the statements run them, with the
// projects it can be narrowed by and the filters that were left out of it.
type question struct {
	req      listquery.Request
	list     listquery.SQL
	projects *linkfilter.Projects
	removed  []string
}

// questionOf is the list and the request as the statements run them: the search
// is run once and its results are what every number is counted over.
func (s *Store) questionOf(ctx context.Context, c Caller, in Asked) (*question, error) {
	req, removed := in.Request, []string{}
	req.Filters = map[string][]string{}
	maps.Copy(req.Filters, in.Filters)
	if tags := req.Filters[filterTag]; len(tags) > 0 {
		req.Filters[filterTag] = lowered(tags)
	}
	if owners := req.Filters[filterOwner]; len(owners) > 0 {
		req.Filters[filterOwner] = lowered(owners)
	}
	l := c.list(req.Filters)
	if in.Attributes != nil {
		l.Reach = sq.And{l.Reach, in.Attributes}
	}
	p, err := linkfilter.ProjectsOf(ctx, linkfilter.KindAsset, "portal_assets.id")
	if err != nil {
		return nil, wrapped(err)
	}
	l.Filters[linkfilter.ProjectFilter] = p.Filter()
	if p.Keep(&req) {
		removed = append(removed, linkfilter.ProjectFilter)
	}
	out := &question{req: req, list: l, projects: p, removed: removed}
	if req.Query == "" {
		return out, nil
	}
	ids, err := s.found(ctx, l.Reach, req.Query)
	if err != nil {
		return nil, err
	}
	out.list.Search = func(string) sq.Sqlizer { return sq.Expr("portal_assets.id = ANY(?::text[])", pq.Array(ids)) }
	out.list.Best = func(string) sq.Sqlizer { return sq.Expr("array_position(?::text[], portal_assets.id)", pq.Array(ids)) }
	return out, nil
}

// found is the assets the words find, the best match first: every word in the
// name, the description, a tag or the owner, or what the asset says near
// enough to them in meaning, as the portal's ranked search decides it.
func (s *Store) found(ctx context.Context, reach sq.Sqlizer, text string) ([]string, error) {
	rows, err := s.foundSQL(ctx, reach, text).RunWith(s.DB).QueryContext(ctx)
	return idsOf(rows, err)
}

func (s *Store) foundSQL(ctx context.Context, reach sq.Sqlizer, text string) sq.SelectBuilder {
	words := sq.Or{listquery.Owned(text, []listquery.Owner{{Address: "portal_assets.owner_email", Name: ownerName}},
		"portal_assets.name", "portal_assets.description", "portal_assets.tags::text")}
	score := []sq.Sqlizer{sq.Expr("0")}
	if prefixes := ftsquery.Prefixes(text); prefixes != "" {
		words = append(words, sq.Expr("portal_assets.search_fts @@ "+ftsquery.PrefixQuery("?"), prefixes))
		score = append(score, sq.Expr("ts_rank_cd(portal_assets.search_fts, "+ftsquery.PrefixQuery("?")+", 33)", prefixes))
	}
	if s.Embed != nil {
		if v := s.Embed(ctx, text); len(v) > 0 {
			near := "(2 - (portal_assets.embedding <=> ?)) / 2"
			words = append(words, sq.Expr(fmt.Sprintf("%g * %s >= %g", opranking.SemanticWeight, near, opranking.Floor(text)), pgvector.NewVector(v)))
			score = append(score, sq.Expr("COALESCE("+near+", 0)", pgvector.NewVector(v)))
		}
	}
	by := sq.ConcatExpr("(", score[0])
	for _, part := range score[1:] {
		by = sq.ConcatExpr(by, " + ", part)
	}
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("portal_assets.id").From(from).
		Where(reach).Where(words).OrderByClause(listquery.BestNamed(text, "portal_assets.name")).OrderByClause(sq.ConcatExpr(by, ") DESC")).OrderBy("portal_assets.name", "portal_assets.id").
		Limit(matched)
}

func idsOf(rows *sql.Rows, err error) ([]string, error) {
	if err != nil {
		return nil, fmt.Errorf("searching assets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("searching assets: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("searching assets: %w", err)
	}
	return ids, nil
}

// all is a request for every item in any order.
func all(req listquery.Request) listquery.Request {
	req.Page, req.PerPage, req.Sort = 1, matched*matched, ""
	return req
}

func (s *Store) size(ctx context.Context, l listquery.SQL, req listquery.Request) (n int64, err error) {
	l.Default, l.Tie, l.Best = "", "", nil
	q, err := l.Rows(all(req), "portal_assets.size_bytes AS size")
	if err != nil {
		return 0, wrapped(err)
	}
	err = sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("COALESCE(SUM(x.size), 0)::bigint").FromSelect(q, "x").
		RunWith(s.DB).QueryRowContext(ctx).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("adding up the size of the list: %w", err)
	}
	return n, nil
}

// rowColumns are the columns of an asset as the list shows it.
const rowColumns = `portal_assets.id, portal_assets.owner_id, portal_assets.owner_email, portal_assets.name, portal_assets.description,
	portal_assets.content_type, portal_assets.thumbnail_s3_key, portal_assets.thumbnail_dark_s3_key, portal_assets.thumbnail_version,
	portal_assets.thumbnail_dark_version, portal_assets.thumbnail_renderer, portal_assets.thumbnail_failure, portal_assets.thumbnail_failed_version,
	portal_assets.size_bytes, portal_assets.tags, portal_assets.current_version, COALESCE(portal_assets.released_version, 0),
	COALESCE(portal_assets.published_version, 0), portal_assets.max_versions, portal_assets.created_at, portal_assets.updated_at,
	CASE WHEN st.asset_id IS NOT NULL THEN json_build_object('value', st.status, 'note', st.note, 'set_by', st.set_by, 'set_at', st.set_at) END,
	(SELECT json_build_object('verified_by', v.verified_by, 'verified_at', v.verified_at, 'verified_version', v.verified_version,
		'note', v.note, 'expires_at', v.expires_at) FROM portal_asset_verifications v
		WHERE v.asset_id = portal_assets.id AND (v.expires_at IS NULL OR v.expires_at > NOW()))`

// facts are what the list says beside the asset, as one object.
func (c Caller) facts() string {
	t := c.assetTerms()
	return "json_build_object('mine', " + t.mine + ", 'told', " + t.owned + `,
		'incomplete', portal_assets.metadata @> '{"truncated": true}',
		'collections', (SELECT COALESCE(json_agg(json_build_object('id', portal_collections.id, 'name', portal_collections.name)
			ORDER BY portal_collections.name), '[]') FROM portal_collections WHERE ` + t.collections + ` AND portal_collections.id IN (SELECT cs.collection_id ` + inItems + `)),
		'opens', (SELECT COALESCE(SUM(o.open_count), 0) ` + opens + `), 'last_opened', (SELECT MAX(o.last_opened_at) ` + opens + `),
		'owner_state', ` + ownership.State("portal_assets") + `,
		'shared', (SELECT json_build_object('people', COUNT(DISTINCT p.person), 'personas', COUNT(DISTINCT p.persona),
			'signed_in', COALESCE(BOOL_OR(p.access_mode = 'authenticated'), FALSE), 'link', COALESCE(BOOL_OR(p.access_mode = 'public'), FALSE),
			'person', CASE WHEN COUNT(DISTINCT p.person) = 1 THEN MAX(p.email) END,
			'persona', CASE WHEN COUNT(DISTINCT p.persona) = 1 THEN MAX(p.persona) END)
			FROM (SELECT ps.access_mode, LOWER(ps.shared_with_email) AS email, NULLIF(ps.shared_with_persona, '') AS persona,
				COALESCE(LOWER(NULLIF(ps.shared_with_email, '')), NULLIF(ps.shared_with_user_id, '')) AS person ` + sharesOf + `) p))`
}

type facts struct {
	Mine        bool                              `json:"mine"`
	Told        bool                              `json:"told"`
	Incomplete  bool                              `json:"incomplete"`
	Collections []portaldomain.AssetCollectionRef `json:"collections"`
	Opens       int64                             `json:"opens"`
	LastOpened  *string                           `json:"last_opened"`
	OwnerState  string                            `json:"owner_state"`
	Shared      Shared                            `json:"shared"`
}

func (s *Store) rows(ctx context.Context, c Caller, l listquery.SQL, req listquery.Request) ([]Row, error) {
	q, err := l.Rows(req, rowColumns, c.facts())
	if err != nil {
		return nil, wrapped(err)
	}
	q = q.Column("EXISTS (SELECT 1 FROM portal_favorites fav WHERE fav.target_type = 'asset' AND fav.target_id = portal_assets.id AND fav.user_id = ?)", c.Key)
	found, err := q.RunWith(s.DB).QueryContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing assets: %w", err)
	}
	defer func() { _ = found.Close() }()
	out := []Row{}
	for found.Next() {
		row, err := scan(found, c)
		if err != nil {
			return nil, err
		}
		out = append(out, *row)
	}
	if err := found.Err(); err != nil {
		return nil, fmt.Errorf("listing assets: %w", err)
	}
	return out, s.finish(ctx, c, out)
}

func scan(rows *sql.Rows, c Caller) (*Row, error) {
	var (
		r                                Row
		tags, status, verified, rawFacts []byte
		keep                             sql.NullInt64
		f                                facts
	)
	a := &r.Asset
	if err := rows.Scan(&a.ID, &a.OwnerID, &a.OwnerEmail, &a.Name, &a.Description, &a.ContentType, &a.ThumbnailS3Key, &a.ThumbnailDarkS3Key,
		&a.ThumbnailVersion, &a.ThumbnailDarkVersion, &a.ThumbnailRenderer, &a.ThumbnailFailure, &a.ThumbnailFailedVersion, &a.SizeBytes,
		&tags, &a.CurrentVersion, &a.ReleasedVersion, &a.PublishedVersion, &keep, &a.CreatedAt, &a.UpdatedAt, &status, &verified, &rawFacts, &r.Starred); err != nil {
		return nil, fmt.Errorf("reading an asset of the list: %w", err)
	}
	for _, part := range []struct {
		raw  []byte
		into any
	}{{tags, &a.Tags}, {status, &a.Status}, {verified, &a.Verification}, {rawFacts, &f}} {
		if len(part.raw) == 0 {
			continue
		}
		if err := json.Unmarshal(part.raw, part.into); err != nil {
			return nil, fmt.Errorf("reading an asset of the list: %w", err)
		}
	}
	if keep.Valid {
		n := int(keep.Int64)
		a.MaxVersions = &n
	}
	a.Tags = orEmpty(a.Tags)
	a.FinishMarks()
	a.ThumbnailSkipped, a.ThumbnailSourceLimit = thumbtypes.Skipped(a.ContentType, a.SizeBytes)
	a.Collections, r.Mine, r.Incomplete = f.Collections, f.Mine, f.Incomplete
	if f.Told {
		r.Shared, r.Opens, r.LastOpened = &f.Shared, &f.Opens, f.LastOpened
	}
	if c.Everyone {
		r.OwnerState = f.OwnerState
	}
	return &r, nil
}

// finish adds what is not in the asset's own tables: what the caller may do,
// the projects and the attributes, each read once for the page.
func (s *Store) finish(ctx context.Context, c Caller, rows []Row) error {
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
		may, err = reachstore.Permissions(gctx, s.DB, shared, c.Reach)
		return wrapped(err)
	})
	g.Go(func() (err error) {
		linked, err = linkfilter.Rows(gctx, linkfilter.KindAsset, ids)
		return wrapped(err)
	})
	if err := g.Wait(); err != nil {
		return fmt.Errorf("reading what is beside the assets: %w", err)
	}
	assets := make([]portaldomain.Asset, len(rows))
	for i := range rows {
		r := &rows[i]
		r.Permission = permission(c, r.Mine, may[r.ID])
		r.MayChange = r.Permission != string(portaldomain.PermissionViewer)
		r.Projects, r.Attributes = orEmpty(linked[r.ID].Projects), orEmpty(linked[r.ID].Attributes)
		assets[i] = r.Asset
	}
	portaldomain.ShowPublished(ctx, s.Versions, assets, func(a *portaldomain.Asset) bool {
		return c.Everyone || rows[indexOf(ids, a.ID)].MayChange
	})
	for i := range rows {
		rows[i].Asset = assets[i]
		rows[i].Kind = filekind.Of(assets[i].ContentType)
		rows[i].KindLabel = filekind.Label(rows[i].Kind)
	}
	return nil
}

// permissionOwner is what the owner and an administrator may do: everything.
const permissionOwner = "owner"

// permission is what c may do with an item, by the rule its page applies: a
// person of an external persona never changes what was shared with them (#2092).
func permission(c Caller, mine bool, shared portaldomain.SharePermission) string {
	switch {
	case mine || c.Everyone:
		return permissionOwner
	case access.GrantsEdit(shared) && !c.Reach.External:
		return string(portaldomain.PermissionEditor)
	default:
		return string(portaldomain.PermissionViewer)
	}
}

func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

func indexOf(ids []string, id string) int {
	for i, x := range ids {
		if x == id {
			return i
		}
	}
	return 0
}

// nameCollections names the collections of the filter, which are ones the
// caller can open.
func (s *Store) nameCollections(ctx context.Context, values []listquery.Value) error {
	return Names(ctx, s.DB, `SELECT id, name FROM portal_collections WHERE id = ANY($1) AND deleted_at IS NULL`, values, func(v *listquery.Value) bool {
		// A chosen collection nothing matched may be one the caller cannot open.
		return v.Count > 0
	})
}

// Names fills in the label of each value from a statement answering an id and
// a name, for the values named says may be named.
func Names(ctx context.Context, db *sql.DB, query string, values []listquery.Value, named func(*listquery.Value) bool) error {
	ids := []string{}
	for i := range values {
		if named(&values[i]) {
			ids = append(ids, values[i].Value)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := db.QueryContext(ctx, query, pq.Array(ids))
	if err != nil {
		return fmt.Errorf("naming the values of a filter: %w", err)
	}
	defer func() { _ = rows.Close() }()
	names := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return fmt.Errorf("naming the values of a filter: %w", err)
		}
		names[id] = name
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("naming the values of a filter: %w", err)
	}
	for i := range values {
		values[i].Label = strings.TrimSpace(names[values[i].Value])
	}
	return nil
}

// Since is the day opens were first counted, nil while nothing was opened.
func (s *Store) Since(ctx context.Context) (*string, error) {
	var at *string
	err := s.DB.QueryRowContext(ctx, `SELECT to_char(MIN(first_opened_at) AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"') FROM portal_opens WHERE target_type <> 'resource'`).Scan(&at)
	if err != nil {
		return nil, fmt.Errorf("reading since when opens are counted: %w", err)
	}
	return at, nil
}
