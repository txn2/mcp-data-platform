package pagehttp

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projecthttp"
	"github.com/txn2/mcp-data-platform/internal/project/team"
)

// team handles GET /api/v1/portal/projects/{id}/team.
//
// @Summary      The team of a project
// @Description  Who is on a project (#3327): the lines of its own team and of the teams above it, each person with their name and each persona with how many people it brings. Where another line decides what a person may do, counts names the role and the line. The nearest project naming a person decides, and within one project the highest role.
// @Tags         Projects
// @Produce      json
// @Param        id  path  string  true  "Project id"
// @Success      200  {object}  team.View
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/team [get]
func (a *API) team(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	v, err := a.Team.Of(project.WithReadMemo(r.Context()), actor, r.PathValue(pathID))
	answer(w, r, v, err)
}

// people handles GET /api/v1/portal/projects/{id}/people.
//
// @Summary      The people on a project
// @Description  The people who can open a project, named on a team or through a persona, with the role that counts (#3327): who work can be given to. persona narrows them to the people a persona of the team brings. At most 200 are named; total says how many there are.
// @Tags         Projects
// @Produce      json
// @Param        id       path   string  true   "Project id"
// @Param        persona  query  string  false  "A persona on the team"
// @Param        q        query  string  false  "Name or address holds this"
// @Success      200  {object}  team.People
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/people [get]
func (a *API) people(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	q := r.URL.Query()
	p, err := a.Team.On(project.WithReadMemo(r.Context()), actor, r.PathValue(pathID), q.Get("persona"), q.Get("q"))
	answer(w, r, p, err)
}

// MembersRequest is lines to add to a team.
type MembersRequest struct {
	Members []projecthttp.MemberRequest `json:"members"`
}

// MembersAnswer is the lines as they are stored.
type MembersAnswer struct {
	Members []project.Member `json:"members"`
}

func inputs(list []projecthttp.MemberRequest) []project.MemberInput {
	out := make([]project.MemberInput, 0, len(list))
	for _, m := range list {
		out = append(out, project.MemberInput{Email: m.Email, Persona: m.Persona, Role: m.Role})
	}
	return out
}

// addMembers handles POST /api/v1/portal/projects/{id}/members.
//
// @Summary      Add people and personas to a team
// @Description  Adds up to 200 people and personas with their roles, or changes the roles of ones already on it, all of them or none (Lead; #3327). One refused, such as a person of an external persona, refuses the call and says who.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string          true  "Project id"
// @Param        body  body  MembersRequest  true  "Who, and as what"
// @Success      200  {object}  MembersAnswer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/members [post]
func (a *API) addMembers(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	var in MembersRequest
	if !projecthttp.Decode(w, r, &in) {
		return
	}
	external := func(email string) bool { return a.External(r.Context(), email) }
	out, err := a.Service.SetMembers(r.Context(), actor, r.PathValue(pathID), inputs(in.Members), external)
	answer(w, r, MembersAnswer{Members: out}, err)
}

// PreviewRequest is a change to a team that is not made.
type PreviewRequest struct {
	Set    []projecthttp.MemberRequest `json:"set,omitempty"`
	Remove []projecthttp.MemberRequest `json:"remove,omitempty"`
}

// previewMembers handles POST /api/v1/portal/projects/{id}/members/preview.
//
// @Summary      What a change to a team would do
// @Description  Who could do less or more after lines are set or taken off, how many people would get in and how many no longer, and the caller's own role then (#3327), by the rule that opens a project. Nothing is changed. A Lead asks for any change, and everyone for taking off their own line.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        id    path  string          true  "Project id"
// @Param        body  body  PreviewRequest  true  "The change"
// @Success      200  {object}  team.Effect
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/members/preview [post]
func (a *API) previewMembers(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	var in PreviewRequest
	if !projecthttp.Decode(w, r, &in) {
		return
	}
	out, err := a.Team.Preview(project.WithReadMemo(r.Context()), actor, r.PathValue(pathID), team.Change{Set: inputs(in.Set), Remove: inputs(in.Remove)})
	answer(w, r, out, err)
}

// previewMove handles GET /api/v1/portal/projects/{id}/move-preview.
//
// @Summary      What moving a project would do
// @Description  Who would get in and who no longer would if the project stood under another one, or on its own (Lead; #3328), by the rule that opens a project. A move the server would refuse is refused here with the same words. Nothing is changed.
// @Tags         Projects
// @Produce      json
// @Param        id      path   string  true   "Project id"
// @Param        parent  query  string  false  "The project it would stand under; empty for none"
// @Success      200  {object}  team.Move
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/move-preview [get]
func (a *API) previewMove(w http.ResponseWriter, r *http.Request, actor project.Actor) {
	out, err := a.Team.PreviewMove(project.WithReadMemo(r.Context()), actor, r.PathValue(pathID), r.URL.Query().Get("parent"))
	answer(w, r, out, err)
}
