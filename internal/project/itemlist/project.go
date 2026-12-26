package itemlist

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// Service lists the items of projects.
type Service struct {
	DB       *sql.DB
	Projects *project.Service
	// Reader is what a person's recently used items are kept under.
	Reader func(actor project.Actor) string
}

// ProjectPage is what belongs to a project.
type ProjectPage struct {
	Page
	// Hidden is how many items of the project itself the reader cannot open, and
	// HiddenKinds how many of each kind, without the kinds that have none.
	Hidden      int            `json:"hidden" example:"3"`
	HiddenKinds map[string]int `json:"hidden_kinds" example:"resource:2,site:1"`
}

// kindWords is what a kind is called on the page, which a search finds too.
var kindWords = map[string]string{
	project.KindSite: "Sites", project.KindApplication: "Applications", project.KindAutomation: "Automations", project.KindAsset: "Assets",
	project.KindCollection: "Collections", project.KindResource: "Resources", project.KindResourceFolder: "Resource folders",
	project.KindKnowledgePage: "Knowledge pages", project.KindPrompt: "Prompts", project.KindConnection: "Connections",
	project.KindWebhookSource: "Webhook sources", project.KindDataset: "Tables",
}

// searched is the text of a project's item: its name, what is known of it, its
// kind and the sub-project it is in.
func searched(r Row) []string {
	out := []string{r.Name, kindWords[r.Kind]}
	if r.Below {
		out = append(out, r.ProjectName)
	}
	for _, v := range r.Facts {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// gathered is the items of a project and of those below it, the projects they
// are in, and by kind how many items of the project itself were not added.
type gathered struct {
	of       string
	rows     []Row
	projects []string
	hidden   map[string]int
}

// add adds an item that the reader opens; takesOut is whether they may take one
// of its kind out of the project itself.
func (g *gathered) add(kind string, it project.LinkedItem, takesOut bool) {
	own := it.Project == g.of
	g.rows = append(g.rows, Row{Item: it.Item, Project: it.Project, ProjectName: it.ProjectName, Below: !own, CanTakeOut: own && takesOut})
	if own {
		g.hidden[kind]--
	} else if !slices.Contains(g.projects, it.Project) {
		g.projects = append(g.projects, it.Project)
	}
}

// Of is the items of a project and of the projects below it that actor opens,
// project.ErrNotFound for one they do not. The project's secrets have their own
// answer (#3158) and are not among them.
func (s *Service) Of(ctx context.Context, actor project.Actor, id string, r *http.Request) (*ProjectPage, error) {
	ctx = project.WithReadMemo(ctx)
	within, err := s.Projects.ItemsWithin(ctx, actor, id, "", "")
	if err != nil {
		return nil, err
	}
	opened, err := s.Projects.Open(ctx, actor, id, project.RoleViewer, "")
	if err != nil {
		return nil, err
	}
	links, err := s.Projects.Repo.Links(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	all := gathered{of: id, rows: []Row{}, projects: []string{id}, hidden: map[string]int{}}
	for _, l := range links {
		all.hidden[l.Kind]++
	}
	delete(all.hidden, project.KindSecret)
	for _, kind := range project.Kinds {
		if kind == project.KindSecret {
			continue
		}
		for _, it := range within[kind] {
			all.add(kind, it, project.TakesOut(opened.Role, actor.Admin, kind))
		}
	}
	if err := Facts(ctx, s.DB, all.projects, all.rows); err != nil {
		return nil, err
	}
	page, err := List(r, s.DB, all.rows, project.Kinds, searched)
	if err != nil {
		return nil, err
	}
	return all.answer(*page), nil
}

// answer is a page of the items with how many the reader does not open.
func (g *gathered) answer(page Page) *ProjectPage {
	maps.DeleteFunc(g.hidden, func(_ string, n int) bool { return n <= 0 })
	out := &ProjectPage{Page: page, HiddenKinds: g.hidden}
	for _, n := range g.hidden {
		out.Hidden += n
	}
	return out
}

// Here names an item that is in the project already.
type Here struct {
	Kind string `json:"kind" example:"asset"`
	ID   string `json:"id" example:"ast_91b2"`
}

// ToAdd is where the choice of what to add to a project begins.
type ToAdd struct {
	// Recent is what the caller opened or added to a project last, the newest
	// first, that they can still open and that is not in the project.
	Recent []project.Item `json:"recent"`
	// Here is every item of the project the caller opens.
	Here []Here `json:"here"`
}

const (
	recentShown  = 8
	recentLooked = 60
	// recentQuery is what $1 opened and what $2 added to projects, the newest
	// first.
	recentQuery = `
		SELECT kind, id FROM (
			SELECT target_type AS kind, target_id AS id, last_opened_at AS at FROM portal_opens
			 WHERE user_id = $1 AND target_type <> 'view'
			UNION ALL
			SELECT kind, item_id, linked_at FROM project_links WHERE LOWER(linked_by) = $2) used
		 GROUP BY kind, id ORDER BY MAX(at) DESC, kind, id LIMIT $3`
)

// ToAdd is what actor used last and what the project holds already.
func (s *Service) ToAdd(ctx context.Context, actor project.Actor, id string) (*ToAdd, error) {
	ctx = project.WithReadMemo(ctx)
	var held map[string][]project.Item
	var used []Here
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { held, err = s.Projects.ItemsOf(gctx, actor, id, "", ""); return err })
	g.Go(func() (err error) { used, err = s.used(gctx, actor); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading what to add: %w", err)
	}
	out := &ToAdd{Recent: []project.Item{}, Here: []Here{}}
	for _, kind := range project.Kinds {
		for _, it := range held[kind] {
			out.Here = append(out.Here, Here{kind, it.ID})
		}
	}
	used = slices.DeleteFunc(used, func(h Here) bool { return slices.Contains(out.Here, h) })
	items, err := s.open(ctx, actor, used)
	if err != nil {
		return nil, err
	}
	for _, h := range used {
		if it, ok := items[h]; ok && len(out.Recent) < recentShown {
			out.Recent = append(out.Recent, it)
		}
	}
	return out, nil
}

func (s *Service) used(ctx context.Context, actor project.Actor) ([]Here, error) {
	rows, err := s.DB.QueryContext(ctx, recentQuery, s.Reader(actor), strings.ToLower(actor.Email), recentLooked)
	if err != nil {
		return nil, fmt.Errorf("reading what was used last: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Here{}
	for rows.Next() {
		var h Here
		if err := rows.Scan(&h.Kind, &h.ID); err != nil {
			return nil, fmt.Errorf("reading what was used last: %w", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what was used last: %w", err)
	}
	return out, nil
}

// open is the items among named that actor opens, each kind by its own rule.
func (s *Service) open(ctx context.Context, actor project.Actor, named []Here) (map[Here]project.Item, error) {
	byKind := map[string][]string{}
	for _, h := range named {
		byKind[h.Kind] = append(byKind[h.Kind], h.ID)
	}
	found := make([]map[string]project.Item, len(project.Kinds))
	g, gctx := errgroup.WithContext(ctx)
	for i, kind := range project.Kinds {
		if len(byKind[kind]) == 0 || s.Projects.Items == nil {
			continue
		}
		g.Go(func() (err error) {
			found[i], err = s.Projects.Items.Resolve(gctx, actor, kind, byKind[kind])
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("opening what was used last: %w", err)
	}
	out := map[Here]project.Item{}
	for i, kind := range project.Kinds {
		for id, it := range found[i] {
			out[Here{kind, id}] = it
		}
	}
	return out, nil
}
