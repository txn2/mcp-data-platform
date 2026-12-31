// Package accesshttp serves a site's Access page and its Share dialog (#3387,
// #3396). Every route is for the people who manage the site.
package accesshttp

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitereq"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteopeners"
	"github.com/txn2/mcp-data-platform/internal/site/siteshare"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteundo"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

const pageBase = base + "/access"

// base is one site.
const base = "/api/v1/portal/sites/{site}"

// Deps is what the routes act through.
type Deps struct {
	sitereq.Deps
	Openers *siteopeners.Service
	Share   *siteshare.Service
	Undo    *siteundo.Service
}

// Register mounts the routes.
func Register(mux *http.ServeMux, d Deps) {
	mux.HandleFunc("GET "+pageBase+"/list", d.list)
	mux.HandleFunc("GET "+pageBase+"/person", d.person)
	mux.HandleFunc("GET "+pageBase+"/team", d.team)
	mux.HandleFunc("GET "+pageBase+"/without", d.without)
	mux.HandleFunc("POST "+pageBase+"/share", d.share)
	mux.HandleFunc("POST "+pageBase+"/change", d.change)
	mux.HandleFunc("POST "+pageBase+"/remove", d.remove)
}

func (d Deps) audience(w http.ResponseWriter, r *http.Request) (*siteopeners.Audience, *http.Request, bool) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return nil, nil, false
	}
	a, err := d.Openers.Of(r.Context(), s.Actor, s.Site)
	if err != nil {
		d.Refuse(w, r, err)
		return nil, nil, false
	}
	return a, r, true
}

// List is who has access.
type List struct {
	Items []siteopeners.Entry `json:"items"`
	listquery.Counts
}

// shown is what the list calls an entry.
func shown(e siteopeners.Entry) string {
	return cmp.Or(e.Name(), e.ProjectName, e.Persona, e.Email, e.Kind)
}

// factLevel names a level, in the filter and in the record of a change.
const factLevel = "level"

// access is how the list is searched, filtered and ordered.
func access() listquery.Memory[siteopeners.Entry] {
	return listquery.Memory[siteopeners.Entry]{
		Default: func(_, _ siteopeners.Entry) int { return 0 }, // the order Entries gives
		Sorts: map[string]func(a, b siteopeners.Entry) int{
			"name": func(a, b siteopeners.Entry) int { return namesort.Compare(shown(a), shown(b)) },
		},
		Text: func(e siteopeners.Entry) []string {
			return []string{e.Name(), e.Email, e.Persona, e.ProjectName}
		},
		Name: func(e siteopeners.Entry) []string { return []string{shown(e)} },
		Filters: map[string]func(siteopeners.Entry) []string{
			factLevel:     func(e siteopeners.Entry) []string { return []string{e.Level} },
			"environment": func(e siteopeners.Entry) []string { return e.Environments },
			"state":       states,
		},
	}
}

func states(e siteopeners.Entry) []string {
	out := []string{}
	for _, s := range []struct {
		is   bool
		name string
	}{{e.NotSignedIn, "not_signed_in"}, {e.External, "external"}, {e.Closed, "closed"}} {
		if s.is {
			out = append(out, s.name)
		}
	}
	return out
}

// list handles GET /api/v1/portal/sites/{site}/access/list.
//
// @Summary      Who has access to a site, and how
// @Description  The owner, the people who manage the site, the organization, teams of projects, personas and people, in this order, each with what they can open. A person also has the other ways they have access. A team of a project the caller cannot open has no name.
// @Tags         Sites
// @Produce      json
// @Param        site           path   string  true   "Site name or id"
// @Param        q              query  string  false  "A name, an address, a persona or a project"
// @Param        f.level        query  string  false  "manage or view"
// @Param        f.environment  query  string  false  "An environment they can open"
// @Param        f.state        query  string  false  "not_signed_in, external or closed"
// @Param        sort           query  string  false  "name or -name; without it the owner first, then the others by kind"
// @Param        page           query  int     false  "Page, from 1"
// @Param        per_page       query  int     false  "Up to 200"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/access/list [get]
func (d Deps) list(w http.ResponseWriter, r *http.Request) {
	a, r, ok := d.audience(w, r)
	if !ok {
		return
	}
	m := access()
	req, err := listquery.Read(r, m.Fields())
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	rows, counts := m.Of(a.Entries(), req)
	sitereq.WriteJSON(w, http.StatusOK, List{Items: rows, Counts: counts})
}

// person handles GET /api/v1/portal/sites/{site}/access/person.
//
// @Summary      What one person can do on a site, and why
// @Description  Every reason for a person's access: they own the site, administer the platform, were given access, have a persona or are on a team that was, or the site is open to the organization. A closed account has none.
// @Tags         Sites
// @Produce      json
// @Param        site   path   string  true  "Site name or id"
// @Param        email  query  string  true  "Their email"
// @Success      200  {object}  siteopeners.Person
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/access/person [get]
func (d Deps) person(w http.ResponseWriter, r *http.Request) {
	a, r, ok := d.audience(w, r)
	if !ok {
		return
	}
	email := r.URL.Query().Get("email")
	if !strings.Contains(email, "@") {
		d.Refuse(w, r, &sitesvc.RefusedError{Msg: "Enter an email address."})
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, a.Person(email))
}

// Members are the people of a team.
type Members struct {
	Items []siteopeners.Member `json:"items"`
	Total int                  `json:"total" example:"14"`
}

// team handles GET /api/v1/portal/sites/{site}/access/team.
//
// @Summary      The people of a team that has access to a site
// @Description  Everyone on the team by name, with their role, those of its personas too. A project the caller cannot open answers 404.
// @Tags         Sites
// @Produce      json
// @Param        site     path   string  true  "Site name or id"
// @Param        project  query  string  true  "The project's id"
// @Success      200  {object}  Members
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/access/team [get]
func (d Deps) team(w http.ResponseWriter, r *http.Request) {
	a, r, ok := d.audience(w, r)
	if !ok {
		return
	}
	people, ok := a.Members(r.URL.Query().Get("project"))
	if !ok {
		d.Refuse(w, r, site.ErrNoGrant)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, Members{Items: people, Total: len(people)})
}

// without handles GET /api/v1/portal/sites/{site}/access/without.
//
// @Summary      What taking one access away would do
// @Description  How many people could then no longer open an environment, and how many have access another way. For a person, the other ways.
// @Tags         Sites
// @Produce      json
// @Param        site  path   string  true   "Site name or id"
// @Param        kind  query  string  true   "person, persona, team or organization"
// @Param        id    query  string  false  "The email, the persona or the project's id"
// @Success      200  {object}  siteopeners.Loss
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/access/without [get]
func (d Deps) without(w http.ResponseWriter, r *http.Request) {
	a, r, ok := d.audience(w, r)
	if !ok {
		return
	}
	loss, ok := a.Without(r.URL.Query().Get("kind"), r.URL.Query().Get("id"))
	if !ok {
		d.Refuse(w, r, site.ErrNoGrant)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, loss)
}

// Shared is what became of each one a site was shared with.
type Shared struct {
	Items []siteshare.Result `json:"items"`
	Undo  *undo.Ticket       `json:"undo,omitempty"`
}

// share handles POST /api/v1/portal/sites/{site}/access/share.
//
// @Summary      Share a site with several people, personas or a team
// @Description  Gives up to 50 people and personas, or the team of one project, access in addition to what they have, and says for each whether it worked. With notify, each person gets an email with the address and the message (up to 500 characters). The undo id takes all of it back.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path  string             true  "Site name or id"
// @Param        body  body  siteshare.Request  true  "Who, and what they get"
// @Success      200  {object}  Shared
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/access/share [post]
func (d Deps) share(w http.ResponseWriter, r *http.Request) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	var in siteshare.Request
	if !sitereq.Decode(w, r, &in) {
		return
	}
	before := d.Undo.Read(r.Context(), s.Site.ID)
	results, err := d.Share.Share(r.Context(), s.Actor, s.Site, in)
	s.Record(r.Context(), "grant", map[string]any{
		"site": s.Site.Name, "emails": in.Emails, "personas": in.Personas, "project": in.Project, factLevel: in.Level, "environments": in.Environments,
	}, err)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, Shared{Items: results, Undo: d.Undo.Changed(r.Context(), s.Actor, s.Site.ID, before, sharedWith(results))})
}

// Changed is a change of access that can be taken back.
type Changed struct {
	// Item is the row of the list as it is now, absent for access that was
	// taken away.
	Item *siteopeners.Entry `json:"item,omitempty"`
	Undo *undo.Ticket       `json:"undo,omitempty"`
}

// change handles POST /api/v1/portal/sites/{site}/access/change.
//
// @Summary      Change somebody's access to a site
// @Description  Makes the access of a person, a persona, a team or the organization exactly what the body says: a person who manages the site can be set to view in one step.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path  string            true  "Site name or id"
// @Param        body  body  siteshare.Change  true  "Who, and what they get"
// @Success      200  {object}  Changed
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/access/change [post]
func (d Deps) change(w http.ResponseWriter, r *http.Request) {
	d.set(w, r, "grant", d.Share.Set)
}

// remove handles POST /api/v1/portal/sites/{site}/access/remove.
//
// @Summary      Take away somebody's access to a site
// @Description  Of a person, a persona, a team, or the organization in every environment. It takes effect on their next request.
// @Tags         Sites
// @Accept       json
// @Produce      json
// @Param        site  path  string            true  "Site name or id"
// @Param        body  body  siteshare.Change  true  "Who"
// @Success      200  {object}  Changed
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sites/{site}/access/remove [post]
func (d Deps) remove(w http.ResponseWriter, r *http.Request) {
	d.set(w, r, "revoke", d.Share.Remove)
}

func (d Deps) set(w http.ResponseWriter, r *http.Request, command string, do func(context.Context, sitesvc.Actor, *site.Site, siteshare.Change) error) {
	s, r, ok := d.Managed(w, r)
	if !ok {
		return
	}
	var in siteshare.Change
	if !sitereq.Decode(w, r, &in) {
		return
	}
	before := d.Undo.Read(r.Context(), s.Site.ID)
	err := do(r.Context(), s.Actor, s.Site, in)
	s.Record(r.Context(), command, map[string]any{
		"site": s.Site.Name, "email": in.Email, "persona": in.Persona, "project": in.Project, "organization": in.Organization, factLevel: in.Level, "environments": in.Environments,
	}, err)
	if err != nil {
		d.Refuse(w, r, err)
		return
	}
	out := Changed{Undo: d.Undo.Changed(r.Context(), s.Actor, s.Site.ID, before, about(s.Site, in))}
	if err := out.read(r.Context(), d, s.Actor, s.Site.ID, in); err != nil {
		d.Refuse(w, r, err)
		return
	}
	sitereq.WriteJSON(w, http.StatusOK, out)
}

// read fills in the row of the list a change was about, if it has one still.
func (c *Changed) read(ctx context.Context, d Deps, actor sitesvc.Actor, siteID string, in siteshare.Change) error {
	st, err := d.Sites.Find(ctx, siteID)
	if err != nil {
		return err
	}
	a, err := d.Openers.Of(ctx, actor, st)
	if err != nil {
		return err
	}
	rows := a.Entries()
	if i := slices.IndexFunc(rows, func(e siteopeners.Entry) bool { return isAbout(in, e) }); i >= 0 {
		c.Item = &rows[i]
	}
	return nil
}

// sharedWith is everybody the site was shared with.
func sharedWith(results []siteshare.Result) siteundo.Touched {
	var t siteundo.Touched
	for _, r := range results {
		switch {
		case !r.OK:
		case r.Kind == siteopeners.Someone:
			t.People = append(t.People, r.ID)
		case r.Kind == siteopeners.Persona:
			t.Personas = append(t.Personas, r.ID)
		default:
			t.Teams = append(t.Teams, r.ID)
		}
	}
	return t
}

// about is whose access a change was about.
func about(st *site.Site, in siteshare.Change) siteundo.Touched {
	t := siteundo.Touched{People: []string{site.NormalizeEmail(in.Email)}, Personas: []string{strings.TrimSpace(in.Persona)}, Teams: []string{in.Project}}
	if in.Organization {
		for i := range st.Environments {
			t.Internal = append(t.Internal, st.Environments[i].Name)
		}
	}
	return t
}

func isAbout(in siteshare.Change, e siteopeners.Entry) bool {
	switch e.Kind {
	case siteopeners.Organization:
		return in.Organization
	case siteopeners.Someone:
		return e.Email == site.NormalizeEmail(in.Email)
	case siteopeners.Persona:
		return e.Persona == in.Persona
	case siteopeners.Team:
		return e.ProjectID == in.Project
	default:
		return false
	}
}
