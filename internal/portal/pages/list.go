// Package pages serves what the portal's Knowledge pages need beside the routes
// that read and write one page (#3334, #3336, #3337): the list with its filters
// and numbers, what a page's own page says about it, its earlier versions, its
// Trash, and its references one at a time.
//
// Every statement narrows to the pages the caller may read by the rule the page
// store reads by, knowledgepage.ReadableJoined: a page of a project or a vendor
// the caller does not reach is neither listed nor counted.
package pages

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/ftsquery"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// Where a page comes from. A vendor's page is VendorFrom and the vendor.
const (
	FromHere    = "here"
	FromProject = "project"
	FromBuiltin = "builtin"
	VendorFrom  = "vendor:"
	// byPortal is the author of a page nobody here wrote.
	byPortal = "portal"
)

const (
	filterTag       = "tag"
	filterFrom      = "from"
	filterFeedback  = "open_feedback"
	filterChangedBy = "changed_by"
	filterUpdated   = "updated"
	yes             = "yes"
)

// Expressions over portal_knowledge_pages p.
const (
	fromExpr = `CASE WHEN p.vendor_catalog IS NOT NULL THEN 'vendor:' || p.vendor_catalog
		WHEN p.builtin THEN 'builtin' WHEN p.project_id IS NOT NULL THEN 'project' ELSE 'here' END`
	authorExpr = `CASE WHEN p.builtin THEN 'portal' ELSE p.updated_by END`
	// authorName is who a page was last changed by as the page shows them.
	authorName = `lower(CASE WHEN p.builtin THEN 'the portal' ELSE COALESCE(
		(SELECT NULLIF(trim(concat_ws(' ', u.first_name, u.last_name)), '') FROM users u WHERE u.email = lower(p.updated_by)), p.updated_by) END)`
	vendorExpr = `COALESCE((SELECT NULLIF(k.vendor_name, '') FROM api_catalog_knowledge k WHERE k.catalog_id = p.vendor_catalog), p.vendor_catalog, '')`
	// feedbackExpr counts the open feedback of a page. A person of an external
	// persona reaches no knowledge page, so there is no reader it hides from.
	feedbackExpr = "(SELECT COUNT(*) FROM portal_threads t WHERE t.knowledge_page_id = p.id AND t.status = 'open' AND t.deleted_at IS NULL)"
	// livePages leaves out the epics and work items, which are read on their
	// project's own page.
	livePages = "p.deleted_at IS NULL AND p." + knowledgepage.OrdinaryPages
	// around is what the page says around the first word of a search, empty
	// when the word stands in the title or the tags alone.
	around = `CASE WHEN strpos(lower(p.body), lower(?)) > 0
		THEN substr(p.body, greatest(1, strpos(lower(p.body), lower(?)) - 80), 320) ELSE '' END`
)

// Row is a page in the list.
type Row struct {
	ID      string   `json:"id" example:"kp_01HK7R8Z"`
	Slug    string   `json:"slug,omitempty" example:"how-we-count-a-sale"`
	Title   string   `json:"title" example:"How we count a sale"`
	Summary string   `json:"summary" example:"When a sale counts, and when it does not."`
	Tags    []string `json:"tags" example:"sales"`
	// Passage is what the page says around the words that were searched for,
	// when the text holds them.
	Passage string `json:"passage,omitempty" example:"… A sale counts on the day it is paid …"`
	// From is here, project, builtin, or vendor: and the vendor's catalog, and
	// Vendor that vendor's name.
	From   string `json:"from" example:"here"`
	Vendor string `json:"vendor,omitempty" example:"Vectorline"`
	// Project is the project it was written in, and Projects the caller's
	// projects it is in, that one included.
	Project      *project.Ref              `json:"project,omitempty"`
	Projects     []project.Ref             `json:"projects"`
	Attributes   []linkfilter.RowAttribute `json:"attributes"`
	OpenFeedback int                       `json:"open_feedback" example:"2"`
	// UpdatedBy is empty for a page that comes with the portal or a vendor.
	UpdatedBy string    `json:"updated_by" example:"lena@example.com"`
	UpdatedAt time.Time `json:"updated_at"`
	Version   int       `json:"version" example:"7"`
}

// Page is a page of the list.
type Page struct {
	Items []Row `json:"items"`
	listquery.Counts
	// Removed are the filters left out because the caller cannot open what they
	// name, such as a project.
	Removed []string `json:"removed_filters"`
	// HiddenBuiltin is how many pages of the portal were hidden, which
	// POST /knowledge-pages/restore-builtin brings back; only for who may.
	HiddenBuiltin int `json:"hidden_builtin" example:"0"`
}

// Store reads and changes pages beside the page store.
type Store struct {
	DB    *sql.DB
	Pages knowledgepage.Store
	// Retention is how long a deleted page can be brought back.
	Retention time.Duration
}

// Asked is a request for the list by one caller.
type Asked struct {
	listquery.Request
	// Attributes is the condition of the filters by attribute.
	Attributes sq.Sqlizer
	// Writer may bring hidden pages back.
	Writer bool
	// OnlyRows leaves out every number beside the rows.
	OnlyRows bool
}

func list(ctx context.Context) listquery.SQL {
	return listquery.SQL{
		From:  "portal_knowledge_pages p",
		Reach: readable(ctx, livePages),
		Search: func(text string) sq.Sqlizer {
			found := sq.Or{listquery.Contains(text, "p.title", "p.summary", "p.tags::text")}
			if prefixes := ftsquery.Prefixes(text); prefixes != "" {
				found = append(found, sq.Expr("p.search_fts @@ "+ftsquery.PrefixQuery("?"), prefixes))
			}
			return found
		},
		Named: []string{"p.title"},
		Best: func(text string) sq.Sqlizer {
			prefixes := ftsquery.Prefixes(text)
			if prefixes == "" {
				return nil
			}
			return sq.Expr("ts_rank_cd(p.search_fts, "+ftsquery.PrefixQuery("?")+", 33) DESC", prefixes)
		},
		Filters: map[string]listquery.Filter{
			filterTag:  {Column: "ARRAY(SELECT jsonb_array_elements_text(" + listquery.JSONList("p.tags") + "))", Array: true},
			filterFrom: {Column: fromExpr},
			filterFeedback: {Fixed: []string{yes}, Match: func(values []string) (sq.Sqlizer, error) {
				for _, v := range values {
					if v != yes {
						return nil, &listquery.RefusedError{Msg: "open_feedback can only be yes"}
					}
				}
				return sq.Expr(feedbackExpr + " > 0"), nil
			}},
			filterChangedBy: {Column: authorExpr},
			filterUpdated:   {Time: "p.updated_at"},
		},
		Sorts: map[string]string{
			"title": "lower(p.title)", "updated": "p.updated_at", "created": "p.created_at",
			filterFeedback: feedbackExpr, filterFrom: fromExpr, filterChangedBy: authorName,
		},
		Default: "p.updated_at DESC",
		Tie:     columnID,
	}
}

// columnID is the id of the page p.
const columnID = "p.id"

// readable is the condition that p is a page the caller may read.
func readable(ctx context.Context, and string) sq.Sqlizer {
	all := sq.And{sq.Expr(and)}
	if rule := knowledgepage.ReadableJoined(ctx, columnID); rule != nil {
		all = append(all, rule)
	}
	return all
}

// Fields are the filters and orders of the list.
func Fields() listquery.Fields {
	f := list(context.Background()).Fields()
	f.Filters = append(f.Filters, linkfilter.ProjectFilter)
	return f
}

// narrowed is the list as a request narrows it for its caller.
type narrowed struct {
	sql      listquery.SQL
	req      listquery.Request
	projects *linkfilter.Projects
	// removed are the filters that were left out.
	removed []string
}

func asked(ctx context.Context, in Asked) (*narrowed, error) {
	projects, err := linkfilter.ProjectsOf(ctx, project.KindKnowledgePage, columnID)
	if err != nil {
		return nil, wrapped(err)
	}
	n := &narrowed{sql: list(ctx), req: in.Request, projects: projects.WithOwn("p.project_id", "(SELECT own.id FROM portal_knowledge_pages own WHERE own.project_id = ANY(?::text[]))"), removed: []string{}}
	if in.Attributes != nil {
		n.sql.Reach = sq.And{n.sql.Reach, in.Attributes}
	}
	n.sql.Filters[linkfilter.ProjectFilter] = n.projects.Filter()
	if n.projects.Keep(&n.req) {
		n.removed = append(n.removed, linkfilter.ProjectFilter)
	}
	return n, nil
}

// List answers a request for the caller on ctx.
func (s *Store) List(ctx context.Context, in Asked) (*Page, error) {
	n, err := asked(ctx, in)
	if err != nil {
		return nil, err
	}
	out := &Page{Items: []Row{}, Removed: n.removed}
	if in.OnlyRows {
		n.req = n.req.PastPage()
		rows, err := s.rows(ctx, n)
		out.Items, out.Counts = listquery.Cut(rows, n.req)
		return out, err
	}
	var byProject []listquery.Value
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { out.Items, err = s.rows(gctx, n); return err })
	g.Go(func() (err error) { out.Counts, err = n.sql.Count(gctx, s.DB, n.req); return wrapped(err) })
	g.Go(func() (err error) { byProject, err = n.projects.Count(gctx, s.DB, n.sql, n.req); return wrapped(err) })
	if in.Writer {
		g.Go(func() (err error) { out.HiddenBuiltin, err = s.hiddenBuiltin(gctx); return err })
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("answering a list: %w", err)
	}
	out.Filters[linkfilter.ProjectFilter] = byProject
	return out, s.label(ctx, out.Filters)
}

// Place is where a page stands in the list the request asks for.
func (s *Store) Place(ctx context.Context, in Asked, id string) (listquery.Place, error) {
	n, err := asked(ctx, in)
	if err != nil {
		return listquery.Place{}, err
	}
	out, err := n.sql.Place(ctx, s.DB, n.req, columnID, id)
	return out, wrapped(err)
}

func wrapped(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("listing knowledge pages: %w", err)
}

// hiddenBuiltin counts what RestoreHidden brings back.
func (s *Store) hiddenBuiltin(ctx context.Context) (n int, err error) {
	err = s.DB.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM portal_knowledge_pages t WHERE t.builtin AND t.vendor_catalog IS NULL AND t.slug IS NOT NULL AND t.deleted_at IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM portal_knowledge_pages l WHERE l.slug = t.slug AND l.deleted_at IS NULL)`).Scan(&n)
	return n, wrapped(err)
}

func (s *Store) rows(ctx context.Context, n *narrowed) ([]Row, error) {
	q, err := n.sql.Rows(n.req, columnID, "COALESCE(p.slug, '')", "p.title", "p.summary", "p.tags", fromExpr, vendorExpr,
		"COALESCE(p.project_id, '')", feedbackExpr, "CASE WHEN p.builtin THEN '' ELSE p.updated_by END", "p.updated_at", "p.current_version")
	if err != nil {
		return nil, wrapped(err)
	}
	word, _, _ := strings.Cut(strings.TrimSpace(n.req.Query), " ")
	if word == "" {
		q = q.Column("''")
	} else {
		q = q.Column(around, word, word)
	}
	out, own := []Row{}, []string{}
	err = n.sql.Read(ctx, s.DB, q, func(rows *sql.Rows) error {
		var r Row
		var tags []byte
		var of string
		if err := rows.Scan(&r.ID, &r.Slug, &r.Title, &r.Summary, &tags, &r.From, &r.Vendor, &of,
			&r.OpenFeedback, &r.UpdatedBy, &r.UpdatedAt, &r.Version, &r.Passage); err != nil {
			return wrapped(err)
		}
		if err := json.Unmarshal(tags, &r.Tags); err != nil {
			return wrapped(err)
		}
		if r.Tags == nil {
			r.Tags = []string{}
		}
		r.Passage = oneLine(r.Passage)
		if of != "" {
			r.Project = &project.Ref{ID: of, Name: n.projects.Label(of)}
		}
		out, own = append(out, r), append(own, r.ID)
		return nil
	})
	if err != nil {
		return nil, wrapped(err)
	}
	return out, addProjects(ctx, out, own)
}

// addProjects names the projects and attributes of each row.
func addProjects(ctx context.Context, out []Row, ids []string) error {
	rows, err := linkfilter.Rows(ctx, project.KindKnowledgePage, ids)
	if err != nil {
		return wrapped(err)
	}
	for i := range out {
		row := rows[out[i].ID]
		out[i].Projects, out[i].Attributes = []project.Ref{}, []linkfilter.RowAttribute{}
		if out[i].Project != nil {
			out[i].Projects = append(out[i].Projects, *out[i].Project)
		}
		out[i].Projects = append(out[i].Projects, row.Projects...)
		out[i].Attributes = append(out[i].Attributes, row.Attributes...)
	}
	return nil
}

// oneLine is a passage of Markdown as one line, marked as a part of more.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
	if s == "" {
		return ""
	}
	return "… " + s + " …"
}

// vendors puts the names of the makers of API catalogs into names.
func (s *Store) vendors(ctx context.Context, catalogs []string, names map[string]string) error {
	if len(catalogs) == 0 {
		return nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT catalog_id, vendor_name FROM api_catalog_knowledge WHERE catalog_id = ANY($1) AND vendor_name <> ''`, pq.Array(catalogs))
	if err != nil {
		return wrapped(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return wrapped(err)
		}
		names[VendorFrom+id] = name
	}
	if err := rows.Err(); err != nil {
		return wrapped(err)
	}
	return nil
}

// label names the values of the filters that are not their own name.
func (s *Store) label(ctx context.Context, filters map[string][]listquery.Value) error {
	names, catalogs := map[string]string{FromHere: "Created here", FromProject: "A project", FromBuiltin: "Built-in"}, []string{}
	for _, v := range filters[filterFrom] {
		if c, ok := strings.CutPrefix(v.Value, VendorFrom); ok {
			catalogs = append(catalogs, c)
			names[v.Value] = c
		}
	}
	if err := s.vendors(ctx, catalogs, names); err != nil {
		return err
	}
	for i, v := range filters[filterFrom] {
		filters[filterFrom][i].Label = names[v.Value]
	}
	for i, v := range filters[filterChangedBy] {
		if v.Value == byPortal {
			filters[filterChangedBy][i].Label = "Built-in"
		}
	}
	for i := range filters[filterFeedback] {
		filters[filterFeedback][i].Label = "With open feedback"
	}
	return nil
}
