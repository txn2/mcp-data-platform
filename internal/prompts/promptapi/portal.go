package promptapi

import (
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/prompts/promptedit"
	"github.com/txn2/mcp-data-platform/internal/prompts/promptlist"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// What an answer says when the database failed.
const (
	failedList = "The prompts could not be loaded."
	failedPage = "The prompt could not be loaded."
	failedSave = "Your changes could not be saved."
	failedAsk  = "The request could not be sent."
)

// Name is whether a name is free.
type Name struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty" example:"You already have a prompt with this name. Enter another name."`
}

// list handles GET /api/v1/portal/prompts/list.
//
// @Summary      List the prompts the caller can use
// @Description  Their own, those shared with them, and the library, with a search, filters, orders and pages (#3426, #3427). The numbers count only prompts the caller can open; an administrator without show has every prompt. The text is not in the answer.
// @Tags         Prompts
// @Produce      json
// @Param        show          query  string  false  "mine for their own and shared ones, library for the library; without it both"
// @Param        usable        query  bool    false  "true leaves out prompts that are off, replaced, outdated or waiting for approval, and those an administrator only administers"
// @Param        q             query  string  false  "Words of the name, description, tags or text"
// @Param        f.collection  query  []string  false  "Collection id, empty for none"
// @Param        f.status      query  []string  false  "draft, approved, deprecated, superseded, waiting"
// @Param        f.owner       query  []string  false  "Address, or portal"
// @Param        f.for         query  []string  false  "owner, shared, everyone, or the name of a persona"
// @Param        f.use         query  []string  false  "never, new, old (not in 60 days), recent"
// @Param        f.project     query  []string  false  "Project id, only:<id>, or none"
// @Param        f.tag         query  []string  false  "Tag, empty for none"
// @Param        f.category    query  []string  false  "Category, empty for none"
// @Param        attr          query  []string  false  "Filter by an attribute"
// @Param        sort          query  string  false  "name, status, runs, last_run, owner, for, collection, changed, tags; with - in front the other way round. Where runs are not recorded, runs is the order of changed"
// @Param        group         query  string  false  "collection keeps the prompts of one collection together"
// @Param        page          query  int  false  "Page, from 1"
// @Param        per_page      query  int  false  "Prompts on a page"
// @Success      200  {object}  promptlist.Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/prompts/list [get]
func (a *API) list(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	in, err := promptlist.ReadAsked(r, false, a.Lists.Runs)
	if err != nil {
		fail(w, r, err, failedList)
		return
	}
	page, err := a.Lists.List(r.Context(), a.viewer(who), false, in)
	answer(w, r, page, err, failedList)
}

// nameAvailable handles GET /api/v1/portal/prompts/name-available.
//
// @Summary      Whether a name for assistants is free among the caller's prompts
// @Description  The rule the save applies (#3429). For a prompt of the library, id names it and the library is searched.
// @Tags         Prompts
// @Produce      json
// @Param        name  query  string  true   "Name for assistants"
// @Param        id    query  string  false  "The prompt that is changed"
// @Success      200  {object}  Name
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/prompts/name-available [get]
func (a *API) nameAvailable(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	owner, library := who.Email, false
	id := r.URL.Query().Get(pathID)
	if id != "" && who.Admin {
		row, err := a.Lists.Row(r.Context(), a.viewer(who), id)
		if err != nil {
			fail(w, r, err, "The name could not be checked.")
			return
		}
		if row != nil {
			owner, library = row.Owner, row.Scope != "personal"
		}
	}
	a.available(w, r, who, owner, library)
}

func (a *API) available(w http.ResponseWriter, r *http.Request, who promptedit.Actor, owner string, library bool) {
	q := r.URL.Query()
	named := &prompt.Prompt{ID: q.Get(pathID), Name: q.Get("name"), OwnerEmail: owner, Scope: prompt.ScopePersonal}
	if library {
		named.Scope = prompt.ScopeGlobal
	}
	reason, err := a.Edits.Available(r.Context(), who, named)
	answer(w, r, Name{Available: reason == "", Reason: reason}, err, "The name could not be checked.")
}

// detail handles GET /api/v1/portal/prompts/{id}/detail.
//
// @Summary      One prompt
// @Description  The prompt with its text, its use, its collection and projects, what waits for an administrator, the automations it refers to, what took its place, and what the caller may do (#3428). A prompt the caller cannot open answers 404 as one that does not exist.
// @Tags         Prompts
// @Produce      json
// @Param        id  path  string  true  "Prompt id"
// @Success      200  {object}  promptlist.Detail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/prompts/{id}/detail [get]
func (a *API) detail(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	a.one(w, r, who, r.PathValue(pathID))
}

// Versions are the versions of a prompt.
type Versions struct {
	Items []promptlist.VersionRow `json:"items"`
}

func (a *API) versions(w http.ResponseWriter, r *http.Request, who promptedit.Actor, number int) ([]promptlist.VersionText, bool) {
	found, err := a.Lists.Versions(r.Context(), a.viewer(who), r.PathValue(pathID), number)
	switch {
	case errors.Is(err, promptlist.ErrNoHistory):
		err = &promptedit.RefusedError{Status: http.StatusForbidden, Msg: "Only the owner can view the versions of this prompt."}
	case err == nil && found == nil:
		err = promptedit.ErrNotFound
	}
	if err != nil {
		fail(w, r, err, "The versions could not be loaded.")
		return nil, false
	}
	return found, true
}

// history handles GET /api/v1/portal/prompts/{id}/history.
//
// @Summary      The versions of a prompt
// @Description  Each version without its text: who made it, what it changed, and who approved or refused it and why (#3428). A refused version is for the owner and administrators, and one that waits says no more than that to anyone else.
// @Tags         Prompts
// @Produce      json
// @Param        id  path  string  true  "Prompt id"
// @Success      200  {object}  Versions
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/prompts/{id}/history [get]
func (a *API) history(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	found, ok := a.versions(w, r, who, 0)
	if !ok {
		return
	}
	out := Versions{Items: make([]promptlist.VersionRow, len(found))}
	for i := range found {
		out.Items[i] = found[i].VersionRow
	}
	answer(w, r, out, nil, "")
}

// version handles GET /api/v1/portal/prompts/{id}/history/{version}.
//
// @Summary      The text of one version
// @Description  What a version tells an assistant and the values it asks for, to compare it with another (#3428).
// @Tags         Prompts
// @Produce      json
// @Param        id       path  string  true  "Prompt id"
// @Param        version  path  int     true  "Version"
// @Success      200  {object}  promptlist.VersionText
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/prompts/{id}/history/{version} [get]
func (a *API) version(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	found, ok := a.versions(w, r, who, versionOf(r))
	if !ok {
		return
	}
	if len(found) == 0 || !found[0].Readable {
		fail(w, r, &promptedit.RefusedError{Status: http.StatusNotFound, Msg: "This version does not exist or has not been approved yet."}, "")
		return
	}
	answer(w, r, found[0], nil, "")
}

// create handles POST /api/v1/portal/prompts/create.
//
// @Summary      Write a prompt
// @Description  Makes a prompt of the caller with its collection and its files in one request (#3429). The name for assistants has to be free among the caller's prompts. A refusal names the field it is about.
// @Tags         Prompts
// @Accept       json
// @Produce      json
// @Param        body  body  promptedit.Input  true  "The prompt"
// @Success      200  {object}  promptlist.Detail
// @Failure      400  {object}  refusal
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  refusal
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/prompts/create [post]
func (a *API) create(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	in, ok := read[promptedit.Input](w, r)
	if !ok {
		return
	}
	member := who
	member.Admin = false // for others, an administrator writes it in the administration
	pr, err := a.Edits.Create(r.Context(), member, promptedit.AdminInput{Input: in})
	if err != nil {
		fail(w, r, err, failedSave)
		return
	}
	a.one(w, r, who, pr.ID)
}

// Saved is a prompt after a change, and what of it waits.
type Saved struct {
	*promptlist.Detail
	// PendingVersion is the new text that waits for an administrator, and Waits
	// what is new in it: text, values.
	PendingVersion int      `json:"pending_version,omitempty" example:"5"`
	Waits          []string `json:"waits,omitempty" example:"text"`
	// Approved is a new text that is in use at once.
	Approved bool `json:"approved,omitempty"`
}

func (a *API) saved(w http.ResponseWriter, r *http.Request, who promptedit.Actor, out *promptedit.Saved, err error) {
	if err != nil {
		fail(w, r, err, failedSave)
		return
	}
	d, err := a.page(r.Context(), who, out.Prompt.ID)
	answer(w, r, Saved{Detail: d, PendingVersion: out.PendingVersion, Waits: out.Waits, Approved: out.Approved}, err, failedPage)
}

// save handles PATCH /api/v1/portal/prompts/{id}.
//
// @Summary      Change a prompt
// @Description  Changes the fields that are sent; an empty one is emptied (#3429). The owner changes a personal prompt, an administrator any. The new text and values of a prompt of the library wait for approval, and everything else changes at once. With the base_version of the prompt in If-Match, a prompt somebody changed since answers 409 with who and when.
// @Tags         Prompts
// @Accept       json
// @Produce      json
// @Param        id        path    string            true   "Prompt id"
// @Param        If-Match  header  string            false  "base_version the change began from"
// @Param        body      body    promptedit.Input  true   "What changes"
// @Success      200  {object}  Saved
// @Failure      400  {object}  refusal
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  refusal
// @Failure      404  {object}  refusal
// @Failure      409  {object}  basedon.Conflict
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/prompts/{id} [patch]
func (a *API) save(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	in, ok := read[promptedit.Input](w, r)
	if !ok {
		return
	}
	out, err := a.Edits.Save(r.Context(), who, r.PathValue(pathID), promptedit.AdminInput{Input: in})
	a.saved(w, r, who, out, err)
}

// useAgain handles POST /api/v1/portal/prompts/{id}/history/{version}/use.
//
// @Summary      Use an earlier text again
// @Description  Makes the text and the values of a version the newest version (#3428). That of a prompt of the library waits for approval.
// @Tags         Prompts
// @Produce      json
// @Param        id        path    string  true   "Prompt id"
// @Param        version   path    int     true   "Version"
// @Param        If-Match  header  string  false  "base_version the change began from"
// @Success      200  {object}  Saved
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  refusal
// @Failure      404  {object}  refusal
// @Failure      409  {object}  basedon.Conflict
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/prompts/{id}/history/{version}/use [post]
func (a *API) useAgain(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	out, err := a.Edits.UseAgain(r.Context(), who, r.PathValue(pathID), versionOf(r))
	a.saved(w, r, who, out, err)
}

// offer handles POST /api/v1/portal/prompts/{id}/offer.
//
// @Summary      Offer a prompt to others
// @Description  Asks an administrator to put the caller's own prompt in the library, for everyone or for personas, with a message (#3428). A file that not everyone could open refuses it by name.
// @Tags         Prompts
// @Accept       json
// @Produce      json
// @Param        id    path  string            true  "Prompt id"
// @Param        body  body  promptedit.Offer  true  "Who should get it"
// @Success      200  {object}  promptlist.Detail
// @Failure      400  {object}  refusal
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  refusal
// @Failure      404  {object}  refusal
// @Failure      409  {object}  refusal
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/prompts/{id}/offer [post]
func (a *API) offer(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	in, ok := read[promptedit.Offer](w, r)
	if !ok {
		return
	}
	_, err := a.Edits.Offer(r.Context(), who, r.PathValue(pathID), in)
	if err != nil {
		fail(w, r, err, failedAsk)
		return
	}
	a.one(w, r, who, r.PathValue(pathID))
}

// takeBack handles DELETE /api/v1/portal/prompts/{id}/offer.
//
// @Summary      Take a request back
// @Description  Ends the owner's request to offer a prompt to others (#3428). One that was answered meanwhile says by whom.
// @Tags         Prompts
// @Produce      json
// @Param        id  path  string  true  "Prompt id"
// @Success      200  {object}  promptlist.Detail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  refusal
// @Failure      404  {object}  refusal
// @Failure      409  {object}  Decided
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/prompts/{id}/offer [delete]
func (a *API) takeBack(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	_, err := a.Edits.TakeBack(r.Context(), who, r.PathValue(pathID))
	if err != nil {
		fail(w, r, err, "The request could not be withdrawn.")
		return
	}
	a.one(w, r, who, r.PathValue(pathID))
}

// bulk handles POST /api/v1/portal/prompts/bulk.
//
// @Summary      Do one thing to several prompts
// @Description  collection moves them to args.collection_id, or out of their collection when it is empty; delete deletes them; project adds them to args.project_id (#3426). Each prompt the caller may not change is left as it is, with the reason. A move answers an undo id.
// @Tags         Prompts
// @Accept       json
// @Produce      json
// @Param        body  body  Bulk  true  "What to do"
// @Success      200  {object}  promptedit.Changed
// @Failure      400  {object}  refusal
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  refusal
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/prompts/bulk [post]
func (a *API) bulk(w http.ResponseWriter, r *http.Request, who promptedit.Actor) {
	in, ok := read[Bulk](w, r)
	if !ok {
		return
	}
	if in.Action == "project" {
		a.toProject(w, r, in)
		return
	}
	a.change(w, r, who, in)
}

func (a *API) change(w http.ResponseWriter, r *http.Request, who promptedit.Actor, in Bulk) {
	out, err := a.Edits.Change(basedon.Without(r.Context()), who, in.Action, in.IDs, in.Args.Args)
	answer(w, r, out, err, "The change could not be saved.")
}
