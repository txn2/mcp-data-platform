package worklog

import (
	"context"
	"database/sql"
	"net/url"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
)

// Place is what an entry is on: a project, an epic or a work item.
type Place struct {
	Kind, ID string
	Project  string
	// Epic is the epic a work item is in, "" for none.
	Epic string
	// Archived is a work item in the archive, which is only read.
	Archived  bool
	Reference string
	Title     string
}

// page is the id of the epic's or the work item's page, "" for a project.
func (p *Place) page() string {
	if p.Kind == attribute.KindProject {
		return ""
	}
	return p.ID
}

// name is what a refusal and an answer call it.
func (p *Place) name() string {
	if p.Reference != "" {
		return p.Reference
	}
	return p.Title
}

const placesSQL = `
	SELECT w.page_id, w.kind, w.project_id, COALESCE(w.epic_id, ''), w.archived_at IS NOT NULL, pr.work_key, w.number, pg.title
	  FROM project_work w
	  JOIN projects pr ON pr.id = w.project_id
	  JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL
	 WHERE w.page_id = ANY($1) AND w.project_id = ANY($2)`

// places is what the ids name of what r opens: the projects, epics and work
// items among them, by id. One that is not there and one in a project they do
// not open are both left out.
func (r *Reader) places(ctx context.Context, db querier, ids []string) (map[string]*Place, error) {
	out := map[string]*Place{}
	pages := []string{}
	for _, id := range ids {
		if r.Opens(id) {
			out[id] = &Place{Kind: attribute.KindProject, ID: id, Project: id, Title: r.Name(id)}
			continue
		}
		pages = append(pages, id)
	}
	if len(pages) == 0 {
		return out, nil
	}
	err := Reading{db, "what the entries are on"}.Each(ctx, placesSQL, func(scan scanner) error {
		var p Place
		var key string
		var number int
		err := scan(&p.ID, &p.Kind, &p.Project, &p.Epic, &p.Archived, &key, &number, &p.Title)
		p.Reference = workref.New(key, number)
		out[p.ID] = &p
		return err
	}, pq.Array(pages), pq.Array(r.ids))
	return out, err
}

// Place is one project, epic or work item r opens, ErrNotFound otherwise.
func (s *Service) Place(ctx context.Context, r *Reader, kind, id string) (*Place, error) {
	of, err := r.places(ctx, s.DB, []string{id})
	if err != nil {
		return nil, err
	}
	p := of[id]
	if p == nil || p.Kind != kind {
		return nil, ErrNotFound
	}
	return p, nil
}

// Titles is what the epics and work items with ids are, by id, as an entry
// names them: the ones r opens.
func (s *Service) Titles(ctx context.Context, r *Reader, ids []string) (map[string]On, error) {
	of, err := r.places(ctx, s.DB, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]On, len(of))
	for id, p := range of {
		out[id] = r.on(p)
	}
	return out, nil
}

// hold keeps the epics and work items as they are until tx ends, in the order
// every change of work takes its locks in: epics come first, then work items.
func hold(ctx context.Context, tx *sql.Tx, ids []string) error {
	return Reading{tx, "what the entries are on"}.Each(ctx, `
		SELECT page_id FROM project_work WHERE page_id = ANY($1) ORDER BY kind, page_id FOR SHARE`,
		func(scan scanner) error { var id string; return scan(&id) }, pq.Array(ids))
}

// On is a place as an entry shows it.
type On struct {
	Kind      string    `json:"kind" example:"work_item"`
	ID        string    `json:"id" example:"kp_9a10..."`
	Reference string    `json:"reference,omitempty" example:"WEB-42"`
	Title     string    `json:"title" example:"Send the survey text after the sale"`
	Project   InProject `json:"project"`
	URL       string    `json:"url" example:"/portal/projects/prj_7c1f/work/WEB-42"`
}

// InProject is the project an entry counts in.
type InProject struct {
	ID   string `json:"id" example:"prj_7c1f..."`
	Name string `json:"name" example:"Acme website"`
}

// Path is where the portal shows a place.
func (p *Place) Path() string {
	at := "/projects/" + url.PathEscape(p.Project)
	if p.Reference != "" {
		at += "/work/" + url.PathEscape(p.Reference)
	}
	return at
}

func (r *Reader) on(p *Place) On {
	return On{Kind: p.Kind, ID: p.ID, Reference: p.Reference, Title: p.Title, URL: "/portal" + p.Path(), Project: InProject{ID: p.Project, Name: r.Name(p.Project)}}
}
