package promptapi

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/prompts/promptedit"
	"github.com/txn2/mcp-data-platform/internal/prompts/promptlist"
)

// adminList handles GET /api/v1/admin/prompts/list.
//
// @Summary      List every prompt
// @Description  The prompts of all people with their owner, their use, and what waits for a decision (#3451). shows holds the numbers of the requests and of the prompts whose owner can no longer sign in.
// @Tags         Prompts
// @Produce      json
// @Param        show          query  string  false  "requests, owner-left; without it all"
// @Param        q             query  string  false  "Words of the name, description, owner, persona, status, collection, tags or text"
// @Param        f.collection  query  []string  false  "Collection id, empty for none"
// @Param        f.status      query  []string  false  "draft, approved, deprecated, superseded, off"
// @Param        f.owner       query  []string  false  "Address, or portal"
// @Param        f.for         query  []string  false  "owner, people, everyone, or the name of a persona"
// @Param        f.use         query  []string  false  "never, new, old (not in 60 days), recent"
// @Param        f.project     query  []string  false  "Project id, only:<id>, or none"
// @Param        f.tag         query  []string  false  "Tag, empty for none"
// @Param        f.category    query  []string  false  "Category, empty for none"
// @Param        attr          query  []string  false  "Filter by an attribute"
// @Param        sort          query  string  false  "name, owner, for, status, runs, last_run, collection, changed, asked, tags; with - in front the other way round"
// @Param        page          query  int  false  "Page, from 1"
// @Param        per_page      query  int  false  "Prompts on a page"
// @Success      200  {object}  promptlist.Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/prompts/list [get]
func (a *API) adminList(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	in, err := promptlist.ReadAsked(r, true, a.Lists.Runs)
	if err != nil {
		listanswer.Failed(w, r, "the prompts", err)
		return
	}
	page, err := a.Lists.List(r.Context(), a.viewer(who), true, in)
	if err != nil {
		listanswer.Failed(w, r, "the prompts", err)
		return
	}
	answer(w, r, page, nil, "")
}

// adminNameAvailable handles GET /api/v1/admin/prompts/name-available.
//
// @Summary      Whether a name for assistants is free
// @Description  In the library, or among the prompts of owner for a personal prompt: the rule the save applies (#3451).
// @Tags         Prompts
// @Produce      json
// @Param        name   query  string  true   "Name for assistants"
// @Param        id     query  string  false  "The prompt that is changed"
// @Param        scope  query  string  false  "personal, persona or global; global without it"
// @Param        owner  query  string  false  "The owner, for a personal prompt"
// @Success      200  {object}  Name
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/prompts/name-available [get]
func (a *API) adminNameAvailable(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	q := r.URL.Query()
	owner := q.Get("owner")
	if owner == "" {
		owner = who.Email
	}
	a.available(w, r, who, owner, q.Get("scope") != "personal")
}

// adminDetail handles GET /api/v1/admin/prompts/{id}/detail.
//
// @Summary      One prompt with what waits for it
// @Description  What an administrator reads before a decision (#3451): the text and the values, the new text that waits, the message, a name that is taken, and the files that stand in the way.
// @Tags         Prompts
// @Produce      json
// @Param        id  path  string  true  "Prompt id"
// @Success      200  {object}  promptlist.Detail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/prompts/{id}/detail [get]
func (a *API) adminDetail(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	a.one(w, r, who, r.PathValue(pathID))
}

// adminCreate handles POST /api/v1/admin/prompts/create.
//
// @Summary      Write a prompt for others
// @Description  Makes a prompt for everyone, for personas or for its owner, with its collection and files (#3451). One for others is approved by the administrator who writes it.
// @Tags         Prompts
// @Accept       json
// @Produce      json
// @Param        body  body  promptedit.AdminInput  true  "The prompt"
// @Success      200  {object}  promptlist.Detail
// @Failure      400  {object}  refusal
// @Failure      409  {object}  refusal
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/prompts/create [post]
func (a *API) adminCreate(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	in, ok := read[promptedit.AdminInput](w, r)
	if !ok {
		return
	}
	pr, err := a.Edits.Create(r.Context(), who, in)
	if err != nil {
		fail(w, r, err, failedSave)
		return
	}
	a.one(w, r, who, pr.ID)
}

// adminSave handles PATCH /api/v1/admin/prompts/{id}.
//
// @Summary      Change any prompt
// @Description  Changes the fields that are sent, who can use the prompt and who owns it included, in one request (#3451). The new text of a prompt of the library waits for approval unless approve_text is set. keep_access shares a personal prompt with the owner it had. Giving a personal prompt to others needs If-Match, so that nobody approves a text they have not read: 409 newer-version (basedon.Newer) without it.
// @Tags         Prompts
// @Accept       json
// @Produce      json
// @Param        id        path    string                 true   "Prompt id"
// @Param        If-Match  header  string                 false  "base_version the change began from"
// @Param        body      body    promptedit.AdminInput  true   "What changes"
// @Success      200  {object}  Saved
// @Failure      400  {object}  refusal
// @Failure      403  {object}  refusal
// @Failure      404  {object}  refusal
// @Failure      409  {object}  basedon.Conflict
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/prompts/{id} [patch]
func (a *API) adminSave(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	in, ok := read[promptedit.AdminInput](w, r)
	if !ok {
		return
	}
	out, err := a.Edits.Save(r.Context(), who, r.PathValue(pathID), in)
	a.saved(w, r, who, out, err)
}

// decide handles POST /api/v1/admin/prompts/{id}/decide.
//
// @Summary      Answer a request
// @Description  Approves or refuses the request to offer a prompt to others, or with version a new text of a prompt of the library (#3451). A refusal needs a reason, which the owner reads. A request somebody answered first says who and how. If-Match takes the base_version of the prompt, so that a text saved since it was read is not offered: 409 changed-since (basedon.Conflict), and nothing is decided. An approval needs it: 409 newer-version (basedon.Newer) without it.
// @Tags         Prompts
// @Accept       json
// @Produce      json
// @Param        id        path    string               true   "Prompt id"
// @Param        If-Match  header  string               false  "The prompt's base_version"
// @Param        body      body    promptedit.Decision  true   "The answer"
// @Success      200  {object}  promptlist.Detail
// @Failure      400  {object}  refusal
// @Failure      404  {object}  refusal
// @Failure      409  {object}  Decided
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/prompts/{id}/decide [post]
func (a *API) decide(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	in, ok := read[promptedit.Decision](w, r)
	if !ok {
		return
	}
	_, err := a.Edits.Decide(r.Context(), who, r.PathValue(pathID), in)
	if err != nil {
		fail(w, r, err, "Your decision could not be saved.")
		return
	}
	a.one(w, r, who, r.PathValue(pathID))
}

// adminBulk handles POST /api/v1/admin/prompts/bulk.
//
// @Summary      Do one thing to several prompts of anyone
// @Description  owner gives them to args.owner; people gives them to args.scope and args.personas; collection moves them; off and on; outdated; replace puts args.by in their place; again brings outdated and replaced ones back; approve approves a draft; delete (#3451). args.versions is the base_version of each prompt as it was read, by its id. approve, again, and people for a personal prompt need it: a prompt without it, or one that was changed since, is skipped with a reason, and when it is the only one the answer is 409 changed-since (basedon.Conflict) or newer-version (basedon.Newer). Each prompt has its own result, and everything but delete answers an undo id.
// @Tags         Prompts
// @Accept       json
// @Produce      json
// @Param        body  body  Bulk  true  "What to do"
// @Success      200  {object}  promptedit.Changed
// @Failure      400  {object}  refusal
// @Failure      409  {object}  basedon.Conflict
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/prompts/bulk [post]
func (a *API) adminBulk(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	in, ok := read[Bulk](w, r)
	if !ok {
		return
	}
	a.change(w, r, who, in)
}
