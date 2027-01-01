// Package projectlist is the list of projects a person sees (#3315): one row a
// project with its place, its Leads, its work and what its attributes hold,
// and a search, filters, orders and numbers over all of it.
package projectlist

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
)

// roleAdmin is the role of an administrator who is on no team.
const roleAdmin = "admin"

// Values of the filter on the project above.
const (
	onTop       = ""
	underHidden = "hidden"
)

// Lead is one who leads a project.
type Lead struct {
	Email   string `json:"email,omitempty" example:"priya@example.com"`
	Persona string `json:"persona,omitempty" example:"web-team"`
	// Name is what the people directory calls them.
	Name string `json:"name,omitempty" example:"Priya Shah"`
	// From is set for a Lead of a project above, where the project has none of
	// its own: the name of that project, and "" with inherited for one the
	// reader cannot open.
	From      string `json:"from,omitempty" example:"Store openings"`
	Inherited bool   `json:"inherited,omitempty"`
}

// Row is a project in the list.
type Row struct {
	project.Summary
	// Key is what the numbers of the project's work items start with.
	Key string `json:"key" example:"OPS"`
	// Path is the projects above it that the reader opens, the top one first.
	Path []Above `json:"path"`
	// Level is how deep it is among the projects the reader opens, from 0.
	Level int `json:"level"`
	// Depth is how many projects are above it, whether or not the reader opens
	// them: at 2 it takes no sub-project.
	Depth int `json:"depth"`
	// ParentHidden is a project inside one the reader cannot open.
	ParentHidden bool   `json:"parent_hidden,omitempty"`
	Leads        []Lead `json:"leads"`
	// People is how many people are on it, named or through a persona, its own
	// team and those above.
	People int `json:"people" example:"14"`
	Open   int `json:"open" example:"11"`
	Late   int `json:"late" example:"2"`

	groups []attribute.GroupView
	place  string
	// opened is when the reader last opened it, read for the order by it alone.
	opened time.Time
}

// Above is a project above another.
type Above struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Page is the answer of the list.
type Page struct {
	Items []Row `json:"items"`
	listquery.Counts
	// Attributes are the ones the list can be filtered and sorted by, as
	// a:<group>.<attribute>.
	Attributes []Column `json:"attributes"`
	// Removed are attribute filters the request asked for that the reader does
	// not have: the list is answered without them.
	Removed []string `json:"removed_filters"`
}

// Attributes is what the list reads of what projects hold.
type Attributes interface {
	Definitions(ctx context.Context, who attribute.Who, kind string) ([]attribute.Group, error)
	Views(ctx context.Context, who attribute.Who, kind string, ids []string) (map[string][]attribute.GroupView, error)
}

// Lister answers the list.
type Lister struct {
	Projects interface {
		List(ctx context.Context, actor project.Actor, f project.ListFilter) ([]project.Summary, error)
	}
	Members func(ctx context.Context, ids []string) (map[string][]project.Member, error)
	Facts   func(ctx context.Context, ids []string, today string) (map[string]Fact, error)
	People  roster.Read
	// Opened is when actor last opened each project, those never opened left
	// out (#3663). It is asked only for the order by it.
	Opened func(ctx context.Context, actor project.Actor) (map[string]time.Time, error)
	// Topics counts the topics of a project actor opens, and says whether actor
	// reads them (#3597). It is asked only for the header of one project.
	Topics func(ctx context.Context, actor project.Actor, id string) (counted Topics, reads bool, err error)
	// Attributes is nil on a deployment without any.
	Attributes Attributes
	Now        func() time.Time
}

// read is everything the list is made of.
type read struct {
	summaries []project.Summary
	facts     map[string]Fact
	members   map[string][]project.Member
	people    *roster.Roster
	groups    map[string][]attribute.GroupView
	defs      []attribute.Group
}

// List answers r for actor.
func (l *Lister) List(ctx context.Context, actor project.Actor, r *http.Request) (*Page, error) {
	summaries, err := l.Projects.List(ctx, actor, project.ListFilter{Status: project.StatusAny})
	if err != nil {
		return nil, fmt.Errorf("the list of projects: %w", err)
	}
	got, err := l.read(ctx, actor, summaries)
	if err != nil {
		return nil, err
	}
	rows := got.rows(actor)
	cols := columns(got.defs, rows)
	asked, removed := withoutUnknown(r, cols)
	list := memory(cols, rows)
	req, err := listquery.Read(asked, list.Fields())
	if err != nil {
		return nil, fmt.Errorf("the list of projects: %w", err)
	}
	if req.Sort == sortOpened {
		if err := l.opened(ctx, actor, rows); err != nil {
			return nil, err
		}
	}
	list = list.reading(&req)
	page, counts := list.Of(rows, req)
	return &Page{Items: page, Counts: counts, Attributes: columnsOf(cols), Removed: removed}, nil
}

// opened writes into rows when actor last opened each.
func (l *Lister) opened(ctx context.Context, actor project.Actor, rows []Row) error {
	at, err := l.Opened(ctx, actor)
	if err != nil {
		return fmt.Errorf("the list of projects: %w", err)
	}
	for i := range rows {
		rows[i].opened = at[rows[i].ID]
	}
	return nil
}

// read reads what the rows of some projects are made of, side by side.
func (l *Lister) read(ctx context.Context, actor project.Actor, summaries []project.Summary) (*read, error) {
	ids := make([]string, 0, len(summaries))
	for _, p := range summaries {
		ids = append(ids, p.ID)
	}
	out := &read{summaries: summaries}
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		if out.facts, err = l.Facts(ctx, ids, l.Now().UTC().Format(time.DateOnly)); err != nil {
			return err
		}
		every := make([]string, 0, len(out.facts))
		for id := range out.facts {
			every = append(every, id)
		}
		out.members, err = l.Members(ctx, every)
		return err
	})
	g.Go(func() error {
		people, err := l.People(ctx)
		out.people = roster.Of(people)
		return err
	})
	if l.Attributes != nil {
		who := attribute.Who(actor)
		g.Go(func() (err error) {
			out.groups, err = l.Attributes.Views(ctx, who, attribute.KindProject, ids)
			return err
		})
		g.Go(func() (err error) {
			out.defs, err = l.Attributes.Definitions(ctx, who, attribute.KindProject)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("the list of projects: %w", err)
	}
	return out, nil
}

// rows are the projects in the order of their places.
func (g *read) rows(actor project.Actor) []Row {
	byID := map[string]*project.Summary{}
	for i := range g.summaries {
		byID[g.summaries[i].ID] = &g.summaries[i]
	}
	out := make([]Row, 0, len(g.summaries))
	for _, p := range g.summaries {
		row := Row{Summary: p, Path: []Above{}, Leads: []Lead{}, groups: g.groups[p.ID]}
		row.Attributes = attribute.Held(row.groups)
		if row.Role == "" && actor.Admin {
			row.Role = roleAdmin
		}
		f := g.facts[p.ID]
		row.Key, row.Open, row.Late = f.Key, f.Open, f.Late
		chain := g.chain(p.ID)
		row.Depth = len(chain) - 1
		places := []string{place(&p)}
		for _, id := range chain[1:] {
			above := byID[id]
			if above == nil {
				row.ParentHidden = len(row.Path) == 0
				if row.ParentHidden {
					row.ParentID = ""
				}
				break
			}
			row.Path = append(row.Path, Above{ID: id, Name: above.Name})
			places = append(places, place(above))
		}
		slices.Reverse(row.Path)
		slices.Reverse(places)
		row.Level, row.place = len(row.Path), strings.Join(places, "\x01")
		row.Leads = g.leads(chain, byID)
		row.People = len(g.people.On(lines(chain, g.members)))
		out = append(out, row)
	}
	return out
}

func place(p *project.Summary) string { return strings.ToLower(p.Name) + "\x02" + p.ID }

// chain is a project and the ones above it, nearest first.
func (g *read) chain(id string) []string {
	out := []string{}
	for id != "" && !slices.Contains(out, id) {
		out = append(out, id)
		id = g.facts[id].Parent
	}
	return out
}

func lines(chain []string, members map[string][]project.Member) []project.Member {
	out := []project.Member{}
	for _, id := range chain {
		out = append(out, members[id]...)
	}
	return out
}

// leads are the Leads a project names, and where it names none those of the
// nearest project above that does.
func (g *read) leads(chain []string, opens map[string]*project.Summary) []Lead {
	for i, id := range chain {
		out := []Lead{}
		for _, m := range g.members[id] {
			if m.Role != project.RoleLead {
				continue
			}
			lead := Lead{Email: m.Email, Persona: m.Persona, Inherited: i > 0}
			if m.Email != "" {
				lead.Name = g.people.Person(m.Email).Name
			}
			if p := opens[id]; i > 0 && p != nil {
				lead.From = p.Name
			}
			out = append(out, lead)
		}
		if len(out) > 0 {
			return out
		}
	}
	return []Lead{}
}
