package apphttp

import (
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/application/apptool"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
)

// An application environment's own identity provider and its sessions
// (#2878), for the application's owner and administrators.

const pathSession = "id"

func (h *handler) mountIdentity(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	mux.Handle("GET "+Prefix+"/{app}/identity", wrap(http.HandlerFunc(h.identity)))
	mux.Handle("PUT "+Prefix+"/{app}/environments/{env}/identity", wrap(http.HandlerFunc(h.setIdentity)))
	mux.Handle("DELETE "+Prefix+"/{app}/environments/{env}/identity", wrap(http.HandlerFunc(h.removeIdentity)))
	mux.Handle("GET "+Prefix+"/{app}/environments/{env}/sessions", wrap(http.HandlerFunc(h.sessions)))
	mux.Handle("DELETE "+Prefix+"/{app}/environments/{env}/sessions", wrap(http.HandlerFunc(h.endSessions)))
	mux.Handle("DELETE "+Prefix+"/{app}/environments/{env}/sessions/{id}", wrap(http.HandlerFunc(h.endSession)))
}

// The documented request and response forms.
type (
	identityRequest struct {
		Issuer   string `json:"issuer" example:"https://auth.example.com/realms/staff"`
		ClientID string `json:"client_id" example:"partner-portal"`
		// ClientSecret is the name of the stored secret holding the client
		// secret; the secret itself is never sent.
		ClientSecret         string   `json:"client_secret" example:"partner-portal-oidc"`
		Scopes               []string `json:"scopes" example:"openid,email,profile"`
		ClaimSubject         string   `json:"claim_subject" example:"sub"`
		ClaimEmail           string   `json:"claim_email" example:"email"`
		ClaimName            string   `json:"claim_name" example:"name"`
		ClaimRoles           string   `json:"claim_roles" example:"realm_access.roles"`
		RequireVerifiedEmail *bool    `json:"require_verified_email"`
		SessionSeconds       int      `json:"session_seconds" example:"28800"`
		IdleSeconds          int      `json:"idle_seconds" example:"3600"`
		SignedOutRedirect    string   `json:"signed_out_redirect" example:"/"`
		// Reason is for the person who approves it, where the environment
		// requires approval.
		Reason string `json:"reason"`
	}
	identityResponse struct {
		Providers []appidentity.Provider `json:"identity_providers"`
		// Sessions is how many live sessions each environment has.
		Sessions map[string]int `json:"sessions"`
	}
	sessionsResponse struct {
		Sessions []appidentity.Session `json:"sessions"`
	}
	endedResponse struct {
		Ended int `json:"ended"`
	}
)

func (h *handler) manager(w http.ResponseWriter) (appsvc.IdentityManager, bool) {
	if h.cfg.Service.Identity == nil {
		httpjson.WriteError(w, http.StatusNotFound, "this deployment signs no one in through an application's own identity provider")
		return nil, false
	}
	return h.cfg.Service.Identity, true
}

// identity answers an application's identity providers.
//
// @Summary      Read an application's identity providers
// @Description  Each environment that names its own OpenID Connect provider (#2878): the issuer, client, the stored secret's name (never its value), the claims mapped and the session lifetimes, with how many live sessions each environment has. The application's owner and administrators.
// @Param        app  path  string  true  "Application name or id"
// @Success      200  {object}  identityResponse
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/identity [get]
func (h *handler) identity(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	m, ok2 := h.manager(w)
	if !ok || !ok2 {
		return
	}
	list, err := m.Providers(r.Context(), actor, r.PathValue(pathApp))
	if err != nil {
		h.answer(w, nil, err)
		return
	}
	counts, err := m.SessionCounts(r.Context(), actor, r.PathValue(pathApp))
	h.answer(w, identityResponse{Providers: list, Sessions: counts}, err)
}

// setIdentity names or changes an environment's identity provider.
//
// @Summary      Set an application environment's identity provider
// @Description  Names the OpenID Connect provider people with no platform account sign in through on the environment's site environments and the application's page origin (#2878). The issuer must answer its discovery document (a private address only where an administrator listed its range under Admin > Settings > Sites); client_secret names a stored secret whose allow_connections lists application_identity. Changing who signs people in (issuer, client, secret, scopes) on an environment only people release into waits in Approvals (202, status awaiting_approval) unless an administrator makes it. The application's owner and administrators.
// @Param        app   path  string           true  "Application name or id"
// @Param        env   path  string           true  "Environment"
// @Param        body  body  identityRequest  true  "The provider"
// @Success      200  {object}  appidentity.SetResult
// @Success      202  {object}  appidentity.SetResult
// @Tags         Applications
// @Accept       json
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/environments/{env}/identity [put]
func (h *handler) setIdentity(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	req, ok2 := decode[identityRequest](w, r)
	m, ok3 := h.manager(w)
	if !ok || !ok2 || !ok3 {
		return
	}
	p := appidentity.Provider{
		Environment: r.PathValue(pathEnv), Issuer: req.Issuer, ClientID: req.ClientID, ClientSecret: req.ClientSecret, Scopes: req.Scopes,
		ClaimSubject: req.ClaimSubject, ClaimEmail: req.ClaimEmail, ClaimName: req.ClaimName, ClaimRoles: req.ClaimRoles,
		RequireVerifiedEmail: req.RequireVerifiedEmail == nil || *req.RequireVerifiedEmail,
		SessionSeconds:       req.SessionSeconds, IdleSeconds: req.IdleSeconds, SignedOutRedirect: req.SignedOutRedirect,
	}
	res, err := m.Set(r.Context(), actor, r.PathValue(pathApp), p, req.Reason)
	h.record(r, actor, apptool.CmdSetIdentityProvider, map[string]any{
		keyApplication: r.PathValue(pathApp), keyEnv: r.PathValue(pathEnv), "issuer": req.Issuer, "client_id": req.ClientID,
		"client_secret_ref": appidentity.SecretName(req.ClientSecret),
	}, err)
	if err == nil && res.Status == appidentity.StatusAwaitingApproval {
		httpjson.WriteJSON(w, http.StatusAccepted, res)
		return
	}
	h.answer(w, res, err)
}

// removeIdentity removes an environment's identity provider.
//
// @Summary      Remove an application environment's identity provider
// @Description  The environment signs no one in through its own provider any more, and every session of it ends (#2878). The application's owner and administrators.
// @Param        app  path  string  true  "Application name or id"
// @Param        env  path  string  true  "Environment"
// @Success      200  {object}  endedResponse
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/environments/{env}/identity [delete]
func (h *handler) removeIdentity(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	m, ok2 := h.manager(w)
	if !ok || !ok2 {
		return
	}
	err := m.Remove(r.Context(), actor, r.PathValue(pathApp), r.PathValue(pathEnv))
	h.record(r, actor, apptool.CmdRemoveIdentityProvider, map[string]any{keyApplication: r.PathValue(pathApp), keyEnv: r.PathValue(pathEnv)}, err)
	h.answer(w, endedResponse{}, err)
}

// sessions lists an environment's live sessions.
//
// @Summary      List an application environment's sessions
// @Description  The people signed in through the environment's identity provider (#2878): who, when they signed in, their last request and when the session ends. No token is ever kept. The application's owner and administrators.
// @Param        app  path  string  true  "Application name or id"
// @Param        env  path  string  true  "Environment"
// @Success      200  {object}  sessionsResponse
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/environments/{env}/sessions [get]
func (h *handler) sessions(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	m, ok2 := h.manager(w)
	if !ok || !ok2 {
		return
	}
	list, err := m.Sessions(r.Context(), actor, r.PathValue(pathApp), r.PathValue(pathEnv))
	h.answer(w, sessionsResponse{Sessions: list}, err)
}

// endSessions ends every session of an environment.
//
// @Summary      End every session of an application environment
// @Description  Everyone signed in through the environment's identity provider is signed out on their next request, on every replica (#2878). The application's owner and administrators.
// @Param        app  path  string  true  "Application name or id"
// @Param        env  path  string  true  "Environment"
// @Success      200  {object}  endedResponse
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/environments/{env}/sessions [delete]
func (h *handler) endSessions(w http.ResponseWriter, r *http.Request) {
	h.end(w, r, "")
}

// endSession ends one session of an environment.
//
// @Summary      End one session of an application environment
// @Description  The person is signed out on their next request, on every replica (#2878). The application's owner and administrators.
// @Param        app  path  string  true  "Application name or id"
// @Param        env  path  string  true  "Environment"
// @Param        id   path  string  true  "Session id"
// @Success      200  {object}  endedResponse
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/environments/{env}/sessions/{id} [delete]
func (h *handler) endSession(w http.ResponseWriter, r *http.Request) {
	h.end(w, r, r.PathValue(pathSession))
}

func (h *handler) end(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := h.actor(w, r)
	m, ok2 := h.manager(w)
	if !ok || !ok2 {
		return
	}
	n, err := m.EndSession(r.Context(), actor, r.PathValue(pathApp), r.PathValue(pathEnv), id)
	h.record(r, actor, apptool.CmdEndSessions, map[string]any{keyApplication: r.PathValue(pathApp), keyEnv: r.PathValue(pathEnv), "session_id": id}, err)
	h.answer(w, endedResponse{Ended: n}, err)
}

// identityStatus is the HTTP status an identity provider error answers with.
func identityStatus(err error) int {
	var refused *appidentity.RefusedError
	switch {
	case errors.Is(err, appidentity.ErrNotAllowed):
		return http.StatusForbidden
	case errors.Is(err, appidentity.ErrNotFound):
		return http.StatusNotFound
	case errors.As(err, &refused):
		return http.StatusUnprocessableEntity
	}
	if _, ok := errors.AsType[*approval.RefusedError](err); ok {
		return http.StatusUnprocessableEntity
	}
	return http.StatusInternalServerError
}
