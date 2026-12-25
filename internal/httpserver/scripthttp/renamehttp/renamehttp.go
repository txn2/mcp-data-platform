// Package renamehttp serves renaming a managed script from the portal
// (#2875): what a rename changes, said before it is made, and the rename. The
// owner and administrators rename; anybody else is answered as if the script
// did not exist, as the other owner routes answer. A request a tool call made
// to the platform's own API is an agent's, and its rename of a part of a
// released application waits on a person (409 APPROVAL_REQUIRED).
package renamehttp

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrename"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// maxBodyBytes bounds the one-field body of a rename.
const maxBodyBytes = 1 << 10

// Deps is what the routes use.
type Deps struct {
	Renamer *scriptrename.Renamer
	// Caller is who made the request, nil for nobody signed in.
	Caller func(r *http.Request) *scriptrename.Actor
	// Edit applies mutate to the automation in the path for its owner or an
	// administrator, writing any refusal itself (names.go).
	Edit func(w http.ResponseWriter, r *http.Request, mutate func(*script.Script)) (*script.Script, bool)
}

// Handler serves the routes.
type Handler struct{ deps Deps }

// ForPortal is the handler over renamer for the portal's callers.
func ForPortal(renamer *scriptrename.Renamer, scripts *scripthttp.Handler, user func(*http.Request) *scripthttp.PortalIdentity) *Handler {
	return New(Deps{Renamer: renamer, Edit: scripts.EditOwned, Caller: func(r *http.Request) *scriptrename.Actor {
		u := user(r)
		if u == nil {
			return nil
		}
		email := u.Email
		if email == "" {
			email = u.UserID
		}
		return &scriptrename.Actor{Email: email, Admin: u.IsAdmin, Roles: u.Roles, Persona: u.Persona}
	}})
}

// New builds the handler.
func New(deps Deps) *Handler { return &Handler{deps: deps} }

// Register mounts the routes behind wrap, the portal's authentication.
func (h *Handler) Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	if h.deps.Renamer == nil || h.deps.Caller == nil {
		return
	}
	mux.Handle("GET /api/v1/portal/scripts/{id}/rename", wrap(http.HandlerFunc(h.preview)))
	mux.Handle("PUT /api/v1/portal/scripts/{id}/name", wrap(http.HandlerFunc(h.rename)))
	mux.Handle("PUT /api/v1/portal/scripts/{id}/names", wrap(http.HandlerFunc(h.names)))
}

// renameRequest renames a script.
type renameRequest struct {
	// Name is the script's new name.
	Name string `json:"name" example:"sync-invoices" validate:"required"`
}

// refusal is a rename refused (RFC 9457 problem details), with the versions
// that load a library it was refused for.
type refusal struct {
	Type    string                `json:"type" example:"about:blank"`
	Title   string                `json:"title" example:"Unprocessable Entity"`
	Status  int                   `json:"status" example:"422"`
	Detail  string                `json:"detail"`
	Loaders []scriptrename.Loader `json:"loaders"`
}

// preview says what renaming a script changes.
//
// @Summary      Preview renaming an automation
// @Description  What renaming the script to the name in to changes (#2875): what stays (its versions, runs, state, grants, handlers at the same addresses, and how many output files move with it), what changes (the name manage_script and run_script take, the name its runs are recorded under, the name a library is loaded by) and what stays as it was (bundles exported before, text that mentions the name). problem says why the rename would be refused, with loaders naming each version that can still run and loads a library, and waits_on_person whether this caller's rename waits on a person. For the owner and administrators.
// @Param        id  path   string  true  "Script id"
// @Param        to  query  string  true  "The name asked for"
// @Success      200  {object}  scriptrename.Preview
// @Tags         Scripts
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/rename [get]
func (h *Handler) preview(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.caller(w, r)
	if !ok {
		return
	}
	sc, err := h.deps.Renamer.Script(r.Context(), *actor, r.PathValue("id"))
	if err != nil {
		answer(w, nil, err)
		return
	}
	p, err := h.deps.Renamer.Preview(r.Context(), *actor, sc, r.URL.Query().Get("to"))
	answer(w, p, err)
}

// rename renames a script.
//
// @Summary      Rename an automation
// @Description  Renames the script (#2875), for the owner and administrators. Its id, versions, handlers (endpoint names and addresses included), run history, state, grants and release pins stay, the same version keeps running, and the files its runs created move with it so the next run adds versions to them. A name another script holds, whoever owns it, is refused (422), and so is a library a version that can still run loads (422, loaders names each), and a script with a run running. A rename made through an agent of a part of a released application answers 409 APPROVAL_REQUIRED.
// @Accept       json
// @Param        id    path  string         true  "Script id"
// @Param        body  body  renameRequest  true  "The new name"
// @Success      200  {object}  scriptrename.Result
// @Tags         Scripts
// @Produce      json
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  refusal
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/name [put]
func (h *Handler) rename(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req renameRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	sc, err := h.deps.Renamer.Script(r.Context(), *actor, r.PathValue("id"))
	if err != nil {
		answer(w, nil, err)
		return
	}
	done, err := h.deps.Renamer.Rename(r.Context(), *actor, sc, req.Name, "")
	answer(w, done, err)
}

func (h *Handler) caller(w http.ResponseWriter, r *http.Request) (*scriptrename.Actor, bool) {
	actor := h.deps.Caller(r)
	if actor == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return nil, false
	}
	actor.Agent = selfcall.ByTool(r.Context())
	return actor, true
}

// answer writes v, or the error as the status it reads as.
func answer(w http.ResponseWriter, v any, err error) {
	var refused *scriptrename.RefusedError
	switch {
	case err == nil:
		httpjson.WriteJSON(w, http.StatusOK, v)
	case errors.Is(err, scriptrename.ErrNotFound), errors.Is(err, scriptrename.ErrNotAllowed):
		httpjson.WriteError(w, http.StatusNotFound, "script not found")
	case errors.As(err, &refused):
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = wirejson.Encode(w, refusal{
			Type: "about:blank", Title: http.StatusText(http.StatusUnprocessableEntity), Status: http.StatusUnprocessableEntity,
			Detail: refused.Msg, Loaders: nonNil(refused.Loaders),
		})
	default:
		if _, waits := errors.AsType[*scriptrename.WaitingError](err); waits {
			httpjson.WriteError(w, http.StatusConflict, err.Error())
			return
		}
		httpjson.WriteError(w, http.StatusInternalServerError, "the automation could not be renamed")
	}
}

func nonNil(l []scriptrename.Loader) []scriptrename.Loader {
	if l == nil {
		return []scriptrename.Loader{}
	}
	return l
}
