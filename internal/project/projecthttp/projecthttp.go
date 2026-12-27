// Package projecthttp serves projects (#2892) to the portal under
// /api/v1/portal/projects, over the one service manage_project uses.
package projecthttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectsecret"
	"github.com/txn2/mcp-data-platform/internal/project/projecttool"
	"github.com/txn2/mcp-data-platform/internal/project/workarchive"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/workundo"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// pathID is the project id's name in a route pattern.
const pathID = "id"

// queryKind is the query parameter naming an item kind.
const queryKind = "kind"

// maxBody bounds a request body; a long-text attribute is 10000 characters.
const maxBody = 64 << 10

// API serves the routes.
type API struct {
	Service *project.Service
	// Actor is the signed-in caller, false when there is none.
	Actor func(r *http.Request) (project.Actor, bool)
	// External reports whether an address is a person of an external persona.
	External func(r *http.Request, email string) bool
	// Connections is the connections the caller reaches, as items a project
	// can link (#2988); nil lists none.
	Connections func(r *http.Request, actor project.Actor) []project.Item
	// WebhookSources is every webhook source, as items a project can link,
	// for an administrator (#2996); anyone else, and nil, lists none.
	WebhookSources func(r *http.Request, actor project.Actor) []project.Item
	// Secrets works out a project's related secrets (#3158).
	Secrets Secrets
	// Timeline reads a project's history (#3159).
	Timeline Timeline
	// Work is a project's epics and work items (#3259); nil serves none.
	Work *workitem.Service
	// UndoNew takes back an epic or a work item just made, and UndoArchive
	// what was archived (#3318); nil offers neither.
	UndoNew     *workundo.Service
	UndoArchive *workarchive.Undo
	// routes serves the routes of one item to the ones for several.
	routes http.Handler
}

// Secrets is the secrets that relate to projects, each named only to a reader
// who may see its name.
type Secrets interface {
	Of(ctx context.Context, actor project.Actor, id string, sub bool) (*projectsecret.View, error)
	Counts(ctx context.Context, actor project.Actor, sub bool) (map[string]int, error)
	ProjectsOf(ctx context.Context, actor project.Actor, names []string) (map[string][]project.Ref, error)
}

const base = "/api/v1/portal/projects"

// Register mounts the routes behind wrap.
func (a *API) Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	a.routes = mux
	route := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, wrap(h)) }
	route("GET "+base, a.list)
	route("POST "+base, a.create)
	route("GET "+base+"/{id}", a.get)
	route("PATCH "+base+"/{id}", a.update)
	route("DELETE "+base+"/{id}", a.remove)
	route("PUT "+base+"/{id}/members", a.setMember)
	route("DELETE "+base+"/{id}/members", a.removeMember)
	route("GET "+base+"/{id}/items", a.items)
	route("GET "+base+"/{id}/uses", a.uses)
	route("GET "+base+"/{id}/secrets", a.secrets)
	route("GET "+base+"/{id}/timeline", a.timeline)
	route("GET "+base+"/{id}/timeline/marks", a.timelineMarks)
	route("GET "+base+"/{id}/timeline/runs", a.timelineRuns)
	route("GET "+base+"/{id}/timeline/filters", a.timelineFilters)
	route("GET "+base+"/{id}/timeline/lines", a.timelineLines)
	route("GET "+base+"/{id}/timeline/table", a.timelineTable)
	route("GET "+base+"/{id}/timeline/offered", a.timelineOffered)
	route("POST "+base+"/{id}/links", a.link)
	route("DELETE "+base+"/{id}/links", a.unlink)
	route("POST "+base+"/{id}/relations", a.relate)
	route("DELETE "+base+"/{id}/relations/{other}", a.unrelate)
	route("GET "+base+"/{id}/knowledge", a.knowledge)
	route("POST "+base+"/{id}/knowledge", a.addPage)
	route("GET "+base+"/{id}/knowledge/{page}", a.readPage)
	route("PUT "+base+"/{id}/page-arrangement", a.arrangePages)
	route("GET /api/v1/portal/item-projects", a.projectsOf)
	route("GET /api/v1/portal/project-counts", a.counts)
	route("GET /api/v1/portal/project-connections", a.connections)
	route("GET /api/v1/portal/project-webhook-sources", a.webhookSources)
	a.registerWork(route)
}

// actor reads the caller, answering 401 when there is none.
func (a *API) actor(w http.ResponseWriter, r *http.Request) (project.Actor, bool) {
	actor, ok := a.Actor(r)
	if !ok {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
	}
	return actor, ok
}

// Decode reads a JSON body into v, answering 400 when it cannot.
func Decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the body is not the JSON this route reads")
		return false
	}
	return true
}

// Fail answers a service error.
func Fail(w http.ResponseWriter, r *http.Request, err error) {
	var refused *project.RefusedError
	var of *attribute.RefusedError
	switch {
	case errors.As(err, &refused), errors.As(err, &of):
		httpjson.WriteError(w, http.StatusBadRequest, projecttool.Message(err, ""))
	case errors.Is(err, project.ErrNotFound), errors.Is(err, attribute.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "no such project")
	case errors.Is(err, project.ErrNotAllowed), errors.Is(err, attribute.ErrNotAllowed):
		httpjson.WriteError(w, http.StatusForbidden, projecttool.Message(err, r.PathValue(pathID)))
	default:
		reqlog.Failed(r, "project request failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "the project could not be read or changed")
	}
}

// Answer writes v, or the answer to err.
func Answer(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	if err != nil {
		Fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, status, v)
}

// ProjectList is the body of GET /api/v1/portal/projects.
type ProjectList struct {
	Projects []project.Summary `json:"projects"`
}

// list handles GET /api/v1/portal/projects.
//
// @Summary      List projects
// @Description  The projects the caller is on the team of, directly or through a parent project or a persona, each with the caller's role and the attribute values it holds that the caller sees (#2892, #3156). Archived projects are listed only with status=archived or status=any.
// @Tags         Projects
// @Produce      json
// @Param        q       query  string  false  "Name or description holds this"
// @Param        status  query  string  false  "active (default), archived or any"
// @Param        parent  query  string  false  "Only this project's sub-projects"
// @Success      200  {object}  ProjectList
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects [get]
func (a *API) list(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	list, err := a.Service.ListWithAttributes(r.Context(), actor, project.ListFilter{Query: q.Get("q"), Status: q.Get("status"), Parent: q.Get("parent")})
	Answer(w, r, http.StatusOK, ProjectList{Projects: list}, err)
}

// CreateRequest is the body of POST /api/v1/portal/projects.
type CreateRequest struct {
	Name        string `json:"name" example:"Acme website" validate:"required"`
	Description string `json:"description" example:"Replace the public site and add booking."`
	Parent      string `json:"parent,omitempty"`
	// Attributes is the values it starts with, by group key and attribute key,
	// and AddGroup a group to add to it.
	Attributes json.RawMessage `json:"attributes,omitempty" swaggertype:"object"`
	AddGroup   string          `json:"add_group,omitempty" example:"client-project"`
}

// create handles POST /api/v1/portal/projects.
//
// @Summary      Create a project
// @Description  Creates a project with the caller its first Lead and a first knowledge page titled About and its name (#2892, #3590). Under a parent the caller is Member or Lead of; three levels at most. It carries every group marked on every project and starts with the values in attributes; a value holding a credential is refused naming the attribute.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        body  body  CreateRequest  true  "The project"
// @Success      201  {object}  project.Project
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects [post]
func (a *API) create(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	var in CreateRequest
	if !ok || !Decode(w, r, &in) {
		return
	}
	p, err := a.Service.Create(r.Context(), actor, project.CreateInput{Name: in.Name, Description: in.Description, Parent: in.Parent, Attributes: attribute.Edit{Attributes: in.Attributes, AddGroup: in.AddGroup}})
	Answer(w, r, http.StatusCreated, p, err)
}

// get handles GET /api/v1/portal/projects/{id}.
//
// @Summary      Read a project
// @Description  A project as the caller sees it (#2892): the caller's role, the parent when they see it, the attribute groups it carries with the values they may see (a managers-only attribute is left out for anyone but a Lead; a connection they do not see reads as set, without its name), the team and the members it inherits, sub-projects, related projects, the page about the project as brief, and the linked items they may open, by kind. What the project's work uses is read from GET /portal/projects/{id}/uses (#3000). A project the caller is on no team of is 404.
// @Tags         Projects
// @Produce      json
// @Param        id  path  string  true  "Project id"
// @Success      200  {object}  project.View
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id} [get]
func (a *API) get(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	if !ok {
		return
	}
	v, err := a.Service.Get(r.Context(), actor, r.PathValue(pathID))
	Answer(w, r, http.StatusOK, v, err)
}

// uses handles GET /api/v1/portal/projects/{id}/uses.
//
// @Summary      What a project's work uses
// @Description  What the project's linked automations and applications use that the project does not link (#2996), read apart from the project so the page opens without waiting for it (#3000): each dependency the caller may open, with the work using it, and how many more they may not. A project the caller is on no team of is 404.
// @Tags         Projects
// @Produce      json
// @Param        id  path  string  true  "Project id"
// @Success      200  {object}  project.Uses
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/uses [get]
func (a *API) uses(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	if !ok {
		return
	}
	u, err := a.Service.UsesOf(r.Context(), actor, r.PathValue(pathID))
	Answer(w, r, http.StatusOK, u, err)
}

// secrets handles GET /api/v1/portal/projects/{id}/secrets.
//
// @Summary      The stored secrets a project's work relies on
// @Description  The secrets that relate to the project and why (#3158): the ones a linked application stores, the ones its variables and its sign-in name, the ones a connection the work uses sends or is allowed, and the ones an administrator linked. An administrator sees every one by name; whoever may change a linked application sees that application's own by name; the rest, and for anyone else all of them, are only counted, in hidden. No value is read or returned, and a secret relating to a project grants nothing on it. A project the caller is on no team of is 404.
// @Tags         Projects
// @Produce      json
// @Param        id  path  string  true  "Project id"
// @Param        include_sub_projects  query  bool  false  "Also what every sub-project's work relies on, each reason naming the sub-project it comes from"
// @Success      200  {object}  projectsecret.View
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/secrets [get]
func (a *API) secrets(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	if !ok {
		return
	}
	v, err := a.Secrets.Of(r.Context(), actor, r.PathValue(pathID), withSubProjects(r))
	Answer(w, r, http.StatusOK, v, err)
}

// withSubProjects reports whether a request asks for the sub-projects too.
func withSubProjects(r *http.Request) bool {
	return r.URL.Query().Get("include_sub_projects") == wordTrue
}

// PatchRequest is the body of PATCH /api/v1/portal/projects/{id}; an omitted
// member is left as it is.
type PatchRequest struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Status      *string `json:"status,omitempty" example:"archived"`
	Parent      *string `json:"parent,omitempty"`
}

// update handles PATCH /api/v1/portal/projects/{id}.
//
// @Summary      Change a project
// @Description  The description takes Member; the name, status (archive or reopen) and parent take Lead (#2892). A move that would put a project under itself or past three levels is refused. Attributes are set on PATCH /portal/item-attributes.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string        true  "Project id"
// @Param        body  body  PatchRequest  true  "The change"
// @Success      200  {object}  project.Project
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id} [patch]
func (a *API) update(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	var in PatchRequest
	if !ok || !Decode(w, r, &in) {
		return
	}
	p, err := a.Service.Update(r.Context(), actor, r.PathValue(pathID), project.Patch{
		Name: in.Name, Description: in.Description, Status: in.Status, Parent: in.Parent,
	})
	Answer(w, r, http.StatusOK, p, err)
}

// remove handles DELETE /api/v1/portal/projects/{id}.
//
// @Summary      Delete a project
// @Description  Deletes a project with no sub-projects (Lead): its team, attributes, links and relations, and its knowledge pages (#2892). The linked items themselves are untouched.
// @Tags         Projects
// @Param        id  path  string  true  "Project id"
// @Success      204
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id} [delete]
func (a *API) remove(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	if !ok {
		return
	}
	if err := a.Service.Delete(r.Context(), actor, r.PathValue(pathID)); err != nil {
		Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MemberRequest names a person or a persona and, for PUT, the role.
type MemberRequest struct {
	Email   string `json:"email,omitempty" example:"sam@example.com"`
	Persona string `json:"persona,omitempty" example:"web-team"`
	Role    string `json:"role,omitempty" example:"member"`
}

// setMember handles PUT /api/v1/portal/projects/{id}/members.
//
// @Summary      Add a team member or change their role
// @Description  Adds a person (email) or a persona to the project's own team as lead, member or viewer, or changes their role (Lead; #2892). A person of an external persona is refused, and so is taking the Lead role from the last named Lead.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string         true  "Project id"
// @Param        body  body  MemberRequest  true  "The member"
// @Success      200  {object}  project.Member
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/members [put]
func (a *API) setMember(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	var in MemberRequest
	if !ok || !Decode(w, r, &in) {
		return
	}
	var external func(string) bool
	if a.External != nil {
		external = func(email string) bool { return a.External(r, email) }
	}
	m, err := a.Service.SetMember(r.Context(), actor, r.PathValue(pathID), project.MemberInput{Email: in.Email, Persona: in.Persona, Role: in.Role}, external)
	Answer(w, r, http.StatusOK, m, err)
}

// removeMember handles DELETE /api/v1/portal/projects/{id}/members.
//
// @Summary      Remove a team member
// @Description  Removes a person or persona from the project's own team (Lead; #2892). A member inherited from a parent is removed on the parent.
// @Tags         Projects
// @Param        id       path   string  true   "Project id"
// @Param        email    query  string  false  "The person"
// @Param        persona  query  string  false  "The persona"
// @Success      204
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/members [delete]
func (a *API) removeMember(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	if err := a.Service.RemoveMember(r.Context(), actor, r.PathValue(pathID), q.Get("email"), q.Get("persona")); err != nil {
		Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ItemList is the linked items the caller may open, by kind.
type ItemList struct {
	Items map[string][]project.Item `json:"items"`
}

// WithinList is a project's linked work and its sub-projects', by kind, each
// item labeled with its project.
type WithinList struct {
	Items map[string][]project.LinkedItem `json:"items"`
}

// items handles GET /api/v1/portal/projects/{id}/items.
//
// @Summary      List a project's linked work
// @Description  The items linked to the project that the caller may open by each item's own rules, by kind, with the facts each kind's section shows (#2892). An item the caller cannot open is absent, not counted.
// @Tags         Projects
// @Produce      json
// @Param        id    path   string  true   "Project id"
// @Param        kind  query  string  false  "Only this kind"
// @Param        q     query  string  false  "Name or facts hold this"
// @Param        include_sub_projects  query  bool  false  "Also every sub-project's items, each labeled with its project (#2987)"
// @Success      200  {object}  ItemList
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/items [get]
func (a *API) items(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	if withSubProjects(r) {
		items, err := a.Service.ItemsWithin(r.Context(), actor, r.PathValue(pathID), q.Get(queryKind), q.Get("q"))
		Answer(w, r, http.StatusOK, WithinList{Items: items}, err)
		return
	}
	items, err := a.Service.ItemsOf(r.Context(), actor, r.PathValue(pathID), q.Get(queryKind), q.Get("q"))
	Answer(w, r, http.StatusOK, ItemList{Items: items}, err)
}

// ConnectionList is the connections a caller may link to a project.
type ConnectionList struct {
	Connections []project.Item `json:"connections"`
}

// connections handles GET /api/v1/portal/project-connections.
//
// @Summary      List the connections the caller can link
// @Description  The connections the caller's personas reach, as the items Link existing offers (#2988). A connection the caller does not reach is absent.
// @Tags         Projects
// @Produce      json
// @Success      200  {object}  ConnectionList
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/project-connections [get]
func (a *API) connections(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	if !ok {
		return
	}
	out := ConnectionList{Connections: []project.Item{}}
	if a.Connections != nil {
		out.Connections = append(out.Connections, a.Connections(r, actor)...)
	}
	Answer(w, r, http.StatusOK, out, nil)
}

// WebhookSourceList is the webhook sources a caller may link to a project.
type WebhookSourceList struct {
	Sources []project.Item `json:"sources"`
}

// webhookSources handles GET /api/v1/portal/project-webhook-sources.
//
// @Summary      List the webhook sources the caller can link
// @Description  Every webhook source, with its input and status, as the items Link existing offers an administrator (#2996). Only an administrator links a source; anyone else gets an empty list. No source's secrets are read.
// @Tags         Projects
// @Produce      json
// @Success      200  {object}  WebhookSourceList
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/project-webhook-sources [get]
func (a *API) webhookSources(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	if !ok {
		return
	}
	out := WebhookSourceList{Sources: []project.Item{}}
	if a.WebhookSources != nil && actor.Admin {
		out.Sources = append(out.Sources, a.WebhookSources(r, actor)...)
	}
	Answer(w, r, http.StatusOK, out, nil)
}

// LinkRequest names an item.
type LinkRequest struct {
	Kind string `json:"kind,omitempty" example:"site"`
	Item string `json:"item,omitempty" example:"acme-web"`
	// Items is up to 200 items in place of one, and Unlink takes them out again.
	Items  []project.LinkItem `json:"items,omitempty"`
	Unlink bool               `json:"unlink,omitempty"`
}

// link handles POST /api/v1/portal/projects/{id}/links.
//
// @Summary      Link items to a project
// @Description  Links an item the caller can open (Member or Lead; #2892). Linking opens the item to nobody. With items it links up to 200 (#3317), or with unlink takes them out, each checked as on its own, and answers 200 with what was applied and what was not, and why. A page kept elsewhere in Knowledge is a Lead's to take out and a webhook source an administrator's, except that whoever added a page takes it out again for ten minutes.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string       true  "Project id"
// @Param        body  body  LinkRequest  true  "The item, or several"
// @Success      200  {object}  project.BulkResult
// @Success      204
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/links [post]
func (a *API) link(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	var in LinkRequest
	if !ok || !Decode(w, r, &in) {
		return
	}
	if in.Items != nil {
		out, err := a.Service.LinkMany(r.Context(), actor, r.PathValue(pathID), in.Items, in.Unlink)
		Answer(w, r, http.StatusOK, out, err)
		return
	}
	if err := a.Service.Link(r.Context(), actor, r.PathValue(pathID), in.Kind, in.Item); err != nil {
		Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// unlink handles DELETE /api/v1/portal/projects/{id}/links.
//
// @Summary      Unlink an item
// @Description  Removes an item from the project (Member or Lead; #2892); the item itself is untouched. A page kept elsewhere in Knowledge is a Lead's to take out and a webhook source an administrator's, except that whoever added a page takes it out again for ten minutes.
// @Tags         Projects
// @Param        id    path   string  true  "Project id"
// @Param        kind  query  string  true  "The item's kind"
// @Param        item  query  string  true  "The item's id"
// @Success      204
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/links [delete]
func (a *API) unlink(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	if err := a.Service.Unlink(r.Context(), actor, r.PathValue(pathID), q.Get(queryKind), q.Get("item")); err != nil {
		Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RelateRequest names the other project.
type RelateRequest struct {
	Other string `json:"other"`
	// Label is what this project says of the other, and LabelOther what the
	// other says of this one; without it both say the same.
	Label      string `json:"label,omitempty" example:"Needs"`
	LabelOther string `json:"label_other,omitempty" example:"Is needed by"`
}

// relate handles POST /api/v1/portal/projects/{id}/relations.
//
// @Summary      Relate two projects
// @Description  Relates the project to another the caller sees, with what each of the two says of the other, or changes those words (Member or Lead; #2892, #3328). It gives nobody access.
// @Tags         Projects
// @Accept       json
// @Param        id    path  string         true  "Project id"
// @Param        body  body  RelateRequest  true  "The other project"
// @Success      204
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/relations [post]
func (a *API) relate(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	var in RelateRequest
	if !ok || !Decode(w, r, &in) {
		return
	}
	if err := a.Service.Relate(r.Context(), actor, project.Relation{A: r.PathValue(pathID), B: in.Other, Label: in.Label, LabelOther: in.LabelOther}); err != nil {
		Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// unrelate handles DELETE /api/v1/portal/projects/{id}/relations/{other}.
//
// @Summary      Remove a relation
// @Description  Removes the relation between two projects (Member or Lead; #2892).
// @Tags         Projects
// @Param        id     path  string  true  "Project id"
// @Param        other  path  string  true  "The other project's id"
// @Success      204
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/relations/{other} [delete]
func (a *API) unrelate(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	if !ok {
		return
	}
	if err := a.Service.Unrelate(r.Context(), actor, r.PathValue(pathID), r.PathValue("other")); err != nil {
		Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PageList is a project's knowledge pages.
type PageList struct {
	Pages []project.Page `json:"pages"`
}

// knowledge handles GET /api/v1/portal/projects/{id}/knowledge.
//
// @Summary      List a project's knowledge pages
// @Description  The project's pages, the one about the project first (#2892). They are knowledge pages: search finds them for the project's team, and nobody else.
// @Tags         Projects
// @Produce      json
// @Param        id  path  string  true  "Project id"
// @Success      200  {object}  PageList
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/knowledge [get]
func (a *API) knowledge(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	if !ok {
		return
	}
	pages, err := a.Service.Knowledge(r.Context(), actor, r.PathValue(pathID))
	Answer(w, r, http.StatusOK, PageList{Pages: pages}, err)
}

// PageRequest is a new page.
type PageRequest struct {
	Title        string `json:"title" example:"Requirements"`
	Body         string `json:"body"`
	ParentPageID string `json:"parent_page_id,omitempty"`
}

// PageCreated names the page made.
type PageCreated struct {
	ID string `json:"id"`
}

// addPage handles POST /api/v1/portal/projects/{id}/knowledge.
//
// @Summary      Add a knowledge page to a project
// @Description  Adds a page owned by the project, under another of its pages when parent_page_id is set (Member or Lead; #2892). It is edited like every knowledge page.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string       true  "Project id"
// @Param        body  body  PageRequest  true  "The page"
// @Success      201  {object}  PageCreated
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/knowledge [post]
func (a *API) addPage(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	var in PageRequest
	if !ok || !Decode(w, r, &in) {
		return
	}
	id, err := a.Service.AddPage(r.Context(), actor, r.PathValue(pathID), project.PageInput{Title: in.Title, Body: in.Body, ParentPageID: in.ParentPageID})
	Answer(w, r, http.StatusCreated, PageCreated{ID: id}, err)
}

// readPage handles GET /api/v1/portal/projects/{id}/knowledge/{page}.
//
// @Summary      Read one of a project's pages
// @Description  One knowledge page the project owns, with its body (#2892).
// @Tags         Projects
// @Produce      json
// @Param        id    path  string  true  "Project id"
// @Param        page  path  string  true  "Page id"
// @Success      200  {object}  project.Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/knowledge/{page} [get]
func (a *API) readPage(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	if !ok {
		return
	}
	p, err := a.Service.ReadPage(r.Context(), actor, r.PathValue(pathID), r.PathValue("page"))
	Answer(w, r, http.StatusOK, p, err)
}

// projectsOf handles GET /api/v1/portal/item-projects.
//
// @Summary      List the projects an item is in
// @Description  The projects an item is linked to that the caller is on the team of (#2892): an item's page shows them.
// @Tags         Projects
// @Produce      json
// @Param        kind  query  string  true  "The item's kind"
// @Param        item  query  string  false  "The item's id"
// @Param        items query  string  false  "Several items' ids, comma-separated: answers each item's projects by id (#2990); for kind secret, the projects whose work it relates to (#3158)"
// @Success      200  {object}  ProjectList
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/item-projects [get]
func (a *API) projectsOf(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	if many := q.Get("items"); many != "" {
		if related(actor, q.Get(queryKind)) {
			byItem, err := a.Secrets.ProjectsOf(r.Context(), actor, strings.Split(many, ","))
			Answer(w, r, http.StatusOK, ItemsProjects{Items: byItem}, err)
			return
		}
		byItem, err := a.Service.ItemsProjects(r.Context(), actor, q.Get(queryKind), strings.Split(many, ","))
		Answer(w, r, http.StatusOK, ItemsProjects{Items: byItem}, err)
		return
	}
	list, err := a.Service.ProjectsOf(r.Context(), actor, q.Get(queryKind), q.Get("item"))
	Answer(w, r, http.StatusOK, ProjectList{Projects: list}, err)
}

// counts handles GET /api/v1/portal/project-counts.
//
// @Summary      Count each project's items of a kind
// @Description  For each active project the caller is on, how many items of the kind linked to it the caller can open, its sub-projects' included unless sub=0 (#2990): the counts the Project filter shows. For kind secret, which an administrator alone may ask for, how many secrets relate to the project's work (#3158).
// @Tags         Projects
// @Produce      json
// @Param        kind  query  string  true   "The kind counted"
// @Param        sub   query  string  false  "0 leaves out sub-projects' items"
// @Success      200  {object}  ProjectCounts
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/project-counts [get]
func (a *API) counts(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	count := a.Service.KindCounts
	if related(actor, q.Get(queryKind)) {
		count = func(ctx context.Context, actor project.Actor, _ string, sub bool) (map[string]int, error) {
			return a.Secrets.Counts(ctx, actor, sub)
		}
	}
	c, err := count(r.Context(), actor, q.Get(queryKind), q.Get("sub") != "0")
	Answer(w, r, http.StatusOK, ProjectCounts{Counts: c}, err)
}

// related reports a question an administrator asks about secrets, which are a
// project's for what its work uses and not only for being linked (#3158).
// Anyone else's is refused by the service.
func related(actor project.Actor, kind string) bool { return kind == project.KindSecret && actor.Admin }

// ProjectCounts is each project's count of the asked kind, by project id.
type ProjectCounts struct {
	Counts map[string]int `json:"counts"`
}

// ItemsProjects is each asked item's projects, by item id.
type ItemsProjects struct {
	Items map[string][]project.Ref `json:"items"`
}
