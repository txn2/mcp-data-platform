package accessreq

import (
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
)

// portalName is what a request for the portal asks for, in a sentence.
const portalName = "the portal"

// Asking for the portal, or for one of its sections (#3434). An account that
// nobody gave a persona reaches these routes and no others: it reads whether
// it has access and what it asked, about itself alone.

// wantedPortal reads which section a route is about, "" for the portal, and
// the caller. It writes the refusal and reports false otherwise.
func (h *handler) wantedPortal(w http.ResponseWriter, r *http.Request, section string) (about Request, has, ok bool) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuth)
		return about, false, false
	}
	perms, assigned := h.d.Portal(user)
	about = Request{TargetType: TargetPortal, TargetID: TargetPortal, RequesterID: user.UserID, RequesterEmail: user.Email}
	if section == "" {
		return about, assigned, true
	}
	switch {
	case sectionNames[section] == "":
		httpjson.WriteError(w, http.StatusNotFound, "this section does not exist")
		return about, false, false
	case !assigned:
		httpjson.WriteError(w, http.StatusForbidden, "this account does not have access to the portal yet; request access to the portal first")
		return about, false, false
	case perms.External:
		httpjson.WriteError(w, http.StatusForbidden, "this is not available to external accounts")
		return about, false, false
	}
	about.TargetType, about.TargetID = TargetSection, section
	return about, hasSection(perms, section), true
}

// portalPage handles GET /api/v1/portal/access-requests/portal.
//
// @Summary      Read what I asked of the portal
// @Description  Whether the caller has access to the portal, or to one section of it, and what they asked for before (#3434): the request that waits, the last one when it was declined or ended without an answer, and whether they can ask now. An account without a persona reaches it for the portal: has_access turns true once somebody gave it access. Sections: assets, resources, knowledge, catalog, apis, scratch_tables, feedback, prompts, automations, sites, search, memory.
// @Tags         Access requests
// @Produce      json
// @Param        section  query  string  false  "A section, or nothing for the portal itself"
// @Success      200  {object}  Page
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/access-requests/portal [get]
func (h *handler) portalPage(w http.ResponseWriter, r *http.Request) {
	about, has, ok := h.wantedPortal(w, r, r.URL.Query().Get("section"))
	if !ok {
		return
	}
	h.writePage(w, r, Page{HasAccess: has, Name: sectionNames[about.TargetID]}, about)
}

// openPortal handles POST /api/v1/portal/access-requests/portal.
//
// @Summary      Ask for access to the portal or a section
// @Description  Asks the administrators for access to the portal, by an account nobody gave any, or to one section (#3434). Somebody with access who names no section asks for more, and says in the message what they need. The message holds up to 1,000 characters. One request waits at a time for each: a second one answers 200 with it and tells nobody. 409 for a section the caller has, 429 after three in a day.
// @Tags         Access requests
// @Accept       json
// @Produce      json
// @Param        body  body  PortalRequest  false  "The section and the message"
// @Success      201  {object}  Request
// @Success      200  {object}  Request
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      429  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/access-requests/portal [post]
func (h *handler) openPortal(w http.ResponseWriter, r *http.Request) {
	var in PortalRequest
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	about, has, ok := h.wantedPortal(w, r, in.Section)
	if !ok {
		return
	}
	var err error
	name := portalName
	about.Message, err = CleanMessage(in.Message)
	switch {
	case about.TargetType == TargetSection:
		name = sectionNames[about.TargetID]
		if has {
			writeAsked(w, r, outcome{err: ErrHasAccess})
			return
		}
	case has:
		about.Wanted = WantMore
		if err == nil && about.Message == "" {
			err = errors.New("say what you need, so that an administrator knows what to give you")
		}
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	req, created, err := h.d.record(r.Context(), about, Target{Name: name})
	writeAsked(w, r, outcome{req, created, err})
}
