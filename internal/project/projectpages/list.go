// Package projectpages is the Knowledge tab of a project (#3323, #3324): the
// pages the project keeps, as the tree its team put in order, and the pages
// kept elsewhere that were added to it. The first are read by whoever opens the
// project and changed by its Leads and Members; the others follow their own
// access and are only listed here.
package projectpages

import (
	"cmp"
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
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// Service reads and changes the pages of projects.
type Service struct {
	DB       *sql.DB
	Projects *project.Service
	Store    knowledgepage.Store
	Steps    *undo.Steps
	// Actor is the caller of a request.
	Actor func(ctx context.Context) (project.Actor, bool)
	// Within marks a request as one that was let into a project, whose pages
	// the page store then reads and writes for it.
	Within func(ctx context.Context, projectID string) context.Context
	// Revisions is the versions of a page the caller may read, the newest first.
	Revisions func(ctx context.Context, page string, limit, skip int) ([]Revision, int, error)
}

// Row is a page in the list.
type Row struct {
	ID      string   `json:"id" example:"kp_01HK7R8Z"`
	Title   string   `json:"title" example:"How we count a sale"`
	Summary string   `json:"summary" example:"When a sale counts, and when it does not."`
	Tags    []string `json:"tags" example:"sales"`
	// ParentPageID is the page it stands under, and Depth how many it is under.
	ParentPageID string    `json:"parent_page_id,omitempty" example:"kp_01HK7R8Y"`
	Depth        int       `json:"depth" example:"1"`
	UpdatedBy    string    `json:"updated_by" example:"priya@example.com"`
	UpdatedAt    time.Time `json:"updated_at"`
	Version      int       `json:"version" example:"12"`
	// Passage is what the text says around the first word searched for, when the
	// text holds it.
	Passage string `json:"passage,omitempty" example:"… when a card is refused, ask for another …"`
	// Path is where a page kept elsewhere opens, Section the pages above it there
	// that the reader opens, the top one first, and KeptBy the project that keeps
	// it, where one does.
	Path    string  `json:"path,omitempty" example:"/portal/knowledge/kp_01HK7R8Z"`
	Section []Above `json:"section,omitempty"`
	KeptBy  string  `json:"kept_by,omitempty" example:"Store openings"`
}

// Above is a page another one stands under.
type Above struct {
	ID    string `json:"id" example:"kp_01HK7R8Y"`
	Title string `json:"title" example:"How we work"`
}

// List is the pages of a project.
type List struct {
	// Own is the pages the project keeps, each before the ones under it, and
	// Linked the ones kept elsewhere, both in the order the team gave them.
	Own    []Row `json:"own"`
	Linked []Row `json:"linked"`
	// Hidden is how many pages kept elsewhere the reader cannot open.
	Hidden int `json:"hidden" example:"0"`
	// Brief is the page about the project, which stands first, empty when it has none.
	Brief string `json:"brief_page_id,omitempty" example:"kp_01HK7R8X"`
	// Pinned is the page of Linked that stands first.
	Pinned string `json:"pinned_page_id,omitempty"`
	// CanWrite is whether the reader writes, moves and deletes the project's own
	// pages, and CanArrange whether they order, pin and take out the ones kept
	// elsewhere, which a Lead does.
	CanWrite   bool `json:"can_write"`
	CanArrange bool `json:"can_arrange"`
}

// List is the pages of a project, of a search those with every word of it in
// the title, the summary, the tags or the text.
func (s *Service) List(ctx context.Context, actor project.Actor, id, search string) (*List, error) {
	ctx = project.WithReadMemo(ctx)
	p, err := s.Projects.Open(ctx, actor, id, project.RoleViewer, "reading its pages")
	if err != nil {
		return nil, err
	}
	out := &List{
		Pinned: p.Project.PinnedPage, CanWrite: actor.Admin || project.AtLeast(p.Role, project.RoleMember),
		CanArrange: actor.Admin || project.AtLeast(p.Role, project.RoleLead),
	}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		own, err := s.tree(gctx, p, search)
		out.Own = own
		return err
	})
	g.Go(func() (err error) {
		out.Linked, out.Hidden, err = s.linked(gctx, actor, p, search)
		return err
	})
	g.Go(func() (err error) {
		out.Brief, err = s.brief(gctx, p)
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the pages of a project: %w", err)
	}
	return out, nil
}

// brief is the project's brief, "" when it was deleted.
func (s *Service) brief(ctx context.Context, p *project.Opened) (string, error) {
	rows, err := s.rows(ctx, sq.Expr("p.id = ? AND p.project_id = ?", p.Project.BriefPageID, p.Project.ID), "")
	if err != nil || len(rows) == 0 {
		return "", err
	}
	return rows[0].ID, nil
}

// tree is the project's own pages at their places, of a search the ones it
// found.
func (s *Service) tree(ctx context.Context, p *project.Opened, search string) ([]Row, error) {
	order, err := ownOrder(ctx, s.DB, p.Project.ID)
	if err != nil {
		return nil, err
	}
	which := sq.Expr("p.project_id = ?", p.Project.ID)
	own, err := s.rows(ctx, which, "")
	if err != nil {
		return nil, err
	}
	all := placed(own, p.Project.BriefPageID, order)
	if strings.TrimSpace(search) == "" {
		return all, nil
	}
	found, err := s.rows(ctx, which, search)
	return matching(all, found), err
}

// linked is the pages kept elsewhere that the reader opens, in the order a Lead
// gave them, and how many more there are.
func (s *Service) linked(ctx context.Context, actor project.Actor, p *project.Opened, search string) ([]Row, int, error) {
	links, err := s.Projects.Repo.Links(ctx, []string{p.Project.ID})
	if err != nil {
		return nil, 0, err
	}
	ids := []string{}
	for _, l := range links {
		if l.Kind == project.KindKnowledgePage {
			ids = append(ids, l.ItemID)
		}
	}
	opens, err := s.Projects.Items.Resolve(project.WithLinked(ctx), actor, project.KindKnowledgePage, ids)
	if err != nil {
		return nil, 0, fmt.Errorf("reading linked pages: %w", err)
	}
	hidden := 0
	ids = slices.DeleteFunc(ids, func(id string) bool {
		_, ok := opens[id]
		if !ok {
			hidden++
		}
		return !ok
	})
	var rows []Row
	var above map[string][]Above
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		rows, err = s.rows(gctx, sq.Expr("p.id = ANY(?::text[])", pq.Array(ids)), search)
		return err
	})
	g.Go(func() (err error) { above, err = s.sections(gctx, ids); return err })
	if err := g.Wait(); err != nil {
		return nil, 0, fmt.Errorf("reading linked pages: %w", err)
	}
	for i := range rows {
		rows[i].Path, rows[i].ParentPageID, rows[i].Section = opens[rows[i].ID].Path, "", above[rows[i].ID]
	}
	inOrder(rows, p.Project.PinnedPage, p.Project.PageOrder)
	return rows, hidden, nil
}

// listing is the error of a list that could not be read.
const listing = "list pages: %w"

// around is the text around the first word of a search.
const around = `CASE WHEN strpos(lower(p.body), lower(?)) > 0 THEN substr(p.body, greatest(1, strpos(lower(p.body), lower(?)) - 80), 320) ELSE '' END`

// rowsSQL selects the live pages which holds, without their text. An epic and a
// work item have pages of their own.
func rowsSQL(which sq.Sqlizer, search string) (stmt string, args []any, err error) {
	q := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select("p.id", "p.title", "p.summary", "p.tags", "COALESCE(p.parent_page_id, '')", "p.updated_by", "p.updated_at", "p.current_version",
			"COALESCE((SELECT k.name FROM projects k WHERE k.id = p.project_id), '')").
		From("portal_knowledge_pages p").Where(which).Where("p.deleted_at IS NULL AND p.work_kind IS NULL")
	word, _, _ := strings.Cut(strings.TrimSpace(search), " ")
	if word == "" {
		q = q.Column("''")
	} else {
		q = q.Column(around, word, word).Where(listquery.Contains(search, "p.title", "p.summary", "p.tags::text", "p.body"))
	}
	if stmt, args, err = q.ToSql(); err != nil {
		return "", nil, fmt.Errorf(listing, err)
	}
	return stmt, args, nil
}

func (s *Service) rows(ctx context.Context, which sq.Sqlizer, search string) ([]Row, error) {
	stmt, args, err := rowsSQL(which, search)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, fmt.Errorf(listing, err)
	}
	defer func() { _ = rows.Close() }()
	out := []Row{}
	for rows.Next() {
		var r Row
		var tags []byte
		if err := rows.Scan(&r.ID, &r.Title, &r.Summary, &tags, &r.ParentPageID, &r.UpdatedBy, &r.UpdatedAt, &r.Version, &r.KeptBy, &r.Passage); err != nil {
			return nil, fmt.Errorf(listing, err)
		}
		if err := json.Unmarshal(tags, &r.Tags); err != nil {
			return nil, fmt.Errorf(listing, err)
		}
		r.UpdatedAt, r.Passage = r.UpdatedAt.UTC(), strings.Join(strings.Fields(r.Passage), " ")
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(listing, err)
	}
	return out, nil
}

func ownOrder(ctx context.Context, db interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, id string,
) ([]string, error) {
	order := []string{}
	if err := db.QueryRowContext(ctx, `SELECT own_page_order FROM projects WHERE id = $1`, id).Scan(pq.Array(&order)); err != nil {
		return nil, fmt.Errorf("read the order of pages: %w", err)
	}
	return order, nil
}

// inOrder sorts rows: first, then as order names them, then by title.
func inOrder(rows []Row, first string, order []string) {
	at := func(r Row) int {
		if r.ID == first {
			return -1
		}
		if n := slices.Index(order, r.ID); n >= 0 {
			return n
		}
		return len(order)
	}
	slices.SortFunc(rows, func(a, b Row) int {
		return cmp.Or(at(a)-at(b), strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)), strings.Compare(a.ID, b.ID))
	})
}

// placed is rows with each page before the ones under it. A page whose own place
// is gone stands at the top.
func placed(rows []Row, brief string, order []string) []Row {
	inOrder(rows, brief, order)
	under, held := map[string][]Row{}, map[string]bool{}
	for _, r := range rows {
		held[r.ID] = true
	}
	for _, r := range rows {
		if !held[r.ParentPageID] || r.ID == brief {
			r.ParentPageID = ""
		}
		under[r.ParentPageID] = append(under[r.ParentPageID], r)
	}
	out := make([]Row, 0, len(rows))
	var add func(parent string, depth int)
	add = func(parent string, depth int) {
		for _, r := range under[parent] {
			r.Depth, r.KeptBy = depth, ""
			out = append(out, r)
			add(r.ID, depth+1)
		}
	}
	add("", 0)
	return out
}

// matching is the rows a search found, in the order and at the place of rows.
func matching(rows, found []Row) []Row {
	passages := map[string]string{}
	for _, f := range found {
		passages[f.ID] = f.Passage
	}
	out := []Row{}
	for _, r := range rows {
		if p, ok := passages[r.ID]; ok {
			r.Passage = p
			out = append(out, r)
		}
	}
	return out
}
