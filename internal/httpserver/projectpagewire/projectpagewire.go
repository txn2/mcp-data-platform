// Package projectpagewire assembles what the pages of projects read beside the
// project itself (#3584): the list, the header, the team, and who a change
// would let in.
package projectpagewire

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpserver/peoplewire"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/topics"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/itemlist"
	"github.com/txn2/mcp-data-platform/internal/project/linkundo"
	"github.com/txn2/mcp-data-platform/internal/project/pagehttp"
	"github.com/txn2/mcp-data-platform/internal/project/projectlist"
	"github.com/txn2/mcp-data-platform/internal/project/projectpages"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/internal/project/team"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklist"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// Deps is what projects were assembled with.
type Deps struct {
	Service  *project.Service
	Store    *projectstore.Store
	Actor    func(ctx context.Context) (project.Actor, bool)
	External func(ctx context.Context, email string) bool
	Work     *workitem.Service
	// Links takes items out of a project.
	Links *linkundo.Service
	// Pages is the pages of a project, nil without a knowledge store.
	Pages *projectpages.Service
	// Discusses is who reads the discussions of a project (#3597), nil for nobody.
	Discusses func(actor project.Actor) (reads, sharedOnly bool)
}

// Mount serves the routes behind wrap.
func Mount(mux *http.ServeMux, p *platform.Platform, wrap func(http.Handler) http.Handler, d Deps) {
	read := Directory(p)
	reader := func(a project.Actor) string { return library.UserKey(a.Subject, a.Email) }
	list := &projectlist.Lister{
		Projects: d.Service, Members: d.Store.Members, People: read, Now: time.Now,
		Facts: func(ctx context.Context, ids []string, today string) (map[string]projectlist.Fact, error) {
			return projectlist.Facts(ctx, p.DB(), ids, today)
		},
		Opened: func(ctx context.Context, actor project.Actor) (map[string]time.Time, error) {
			return projectlist.Opened(ctx, p.DB(), reader(actor))
		},
		Topics: topicsOf(p.DB(), d.Discusses),
	}
	if d.Service.Attributes != nil {
		list.Attributes = d.Service.Attributes
	}
	(&pagehttp.API{
		Service: d.Service, List: list, Below: d.Store.Children, Deleted: d.Store.Deleted,
		Team:     &team.Service{Projects: d.Service, People: read, Persona: d.Service.Persona},
		Actor:    func(r *http.Request) (project.Actor, bool) { return d.Actor(r.Context()) },
		External: d.External,
		Links:    d.Links,
		Pages:    d.Pages,
		Items:    &itemlist.Service{DB: p.DB(), Projects: d.Service, Reader: reader},
		Work:     &worklist.Service{DB: p.DB(), Work: d.Work, Now: time.Now},
	}).Register(mux, wrap)
}

// topicsOf counts the topics of a project for whoever reads them: nobody of an
// external persona, who is shown only what was opened to them, as no topic is.
func topicsOf(db *sql.DB, discusses func(project.Actor) (reads, sharedOnly bool)) func(context.Context, project.Actor, string) (projectlist.Topics, bool, error) {
	if discusses == nil {
		return nil
	}
	return func(ctx context.Context, actor project.Actor, id string) (projectlist.Topics, bool, error) {
		if reads, sharedOnly := discusses(actor); !reads || sharedOnly {
			return projectlist.Topics{}, false, nil
		}
		isOpen, isNew, err := topics.Counted(ctx, db, id, strings.ToLower(actor.Email))
		return projectlist.Topics{Open: isOpen, New: isNew}, err == nil, err
	}
}

// Directory reads everyone who has signed in, with the personas they would hold
// on their next request, by the rule a sign-in is resolved with.
func Directory(p *platform.Platform) roster.Read {
	rolesOf := func(who people.Person) []string { return who.Roles }
	if svc := peoplewire.Service(p); svc != nil {
		rolesOf = svc.RolesOf
	}
	return confirmedPeople(people.NewStore(p.DB()), rolesOf, p.PersonaRegistry())
}

// confirmedPeople reads those of the store who have signed in.
func confirmedPeople(store *people.Store, rolesOf func(people.Person) []string, reg *persona.Registry) roster.Read {
	return func(ctx context.Context) ([]roster.Person, error) {
		entries, err := store.Directory(ctx, "")
		if err != nil {
			return nil, err
		}
		out := make([]roster.Person, 0, len(entries))
		for i := range entries {
			e := &entries[i]
			if !e.Confirmed {
				continue
			}
			who := roster.Person{Email: e.Email, Name: strings.TrimSpace(e.FirstName + " " + e.LastName), Personas: []string{}, Out: e.NoAccess, Closed: e.NoAccess}
			for _, held := range reg.HeldForRoles(rolesOf(e.Person())) {
				who.Personas = append(who.Personas, held.Name)
				who.Out = who.Out || held.External
			}
			out = append(out, who)
		}
		return out, nil
	}
}
