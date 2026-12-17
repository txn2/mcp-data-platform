package apphttp

import (
	"context"
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsecret"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
)

// An application's secrets (#3116): the Secrets panel on its page lists what
// its scripts stored, never a value, and lets the owner and administrators
// delete one and declare the connections its secrets may be sent through.

// Secrets is the panel's service. *appsecret.Service satisfies it.
type Secrets interface {
	List(ctx context.Context, actor application.Actor, ref string) (appsecret.Panel, error)
	Remove(ctx context.Context, actor application.Actor, ref, secret, person string) (appsecret.Panel, error)
	SetConnections(ctx context.Context, actor application.Actor, ref string, conns []string) (appsecret.Panel, error)
}

const (
	pathSecret = "secret"
	keyPerson  = "person"
	keySecret  = "secret"
	// The commands the audit rows name.
	cmdDeleteSecret         = "delete_secret"
	cmdSetSecretConnections = "set_secret_connections"
)

// secretConnectionsRequest is the connections an application's secrets may
// be sent through.
type secretConnectionsRequest struct {
	Connections []string `json:"connections" example:"zendesk-api"`
}

func (h *handler) mountSecrets(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	if h.cfg.Secrets == nil {
		return
	}
	mux.Handle("GET "+Prefix+"/{app}/secrets", wrap(http.HandlerFunc(h.secrets)))
	mux.Handle("DELETE "+Prefix+"/{app}/secrets/{secret}", wrap(http.HandlerFunc(h.deleteSecret)))
	mux.Handle("PUT "+Prefix+"/{app}/secret-connections", wrap(http.HandlerFunc(h.setSecretConnections)))
}

// secrets lists an application's secrets.
//
// @Summary      List an application's secrets
// @Description  The secrets the application's scripts stored with platform.secret_put (#3116): each one's name (app/<application>/<name>), the person it was stored for (empty for the application's own), who set it and when. Never a value: nobody reads one back. With the prefix its names start with and the connections it declares they may be sent through. For the owner and administrators.
// @Param        app  path  string  true  "Application name or id"
// @Success      200  {object}  appsecret.Panel
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/secrets [get]
func (h *handler) secrets(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	panel, err := h.cfg.Secrets.List(r.Context(), actor, r.PathValue(pathApp))
	h.answerSecrets(w, panel, err)
}

// deleteSecret removes one of an application's secrets.
//
// @Summary      Delete an application secret
// @Description  Removes the secret NAME (the name its script gave it) stored for a person (?person=) or, without one, the application's own. Runs that use it fail until it is stored again. For the owner and administrators.
// @Param        app     path   string  true   "Application name or id"
// @Param        secret  path   string  true   "The secret's name in the application"
// @Param        person  query  string  false  "Whom it was stored for; the application's own when absent"
// @Success      200  {object}  appsecret.Panel
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/secrets/{secret} [delete]
func (h *handler) deleteSecret(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	person := r.URL.Query().Get(keyPerson)
	panel, err := h.cfg.Secrets.Remove(r.Context(), actor, r.PathValue(pathApp), r.PathValue(pathSecret), person)
	h.record(r, actor, cmdDeleteSecret, map[string]any{keyApplication: r.PathValue(pathApp), keySecret: r.PathValue(pathSecret), keyPerson: person}, err)
	h.answerSecrets(w, panel, err)
}

// setSecretConnections declares where an application's secrets may go.
//
// @Summary      Declare the connections an application's secrets may be sent through
// @Description  Replaces the list of connections the application's secrets may be filled into (at most 20). A script cannot widen it; a secret already stored is sent only through the list as it stands at each request. An empty list stops every use and every new secret_put. For the owner and administrators.
// @Param        app   path  string                    true  "Application name or id"
// @Param        body  body  secretConnectionsRequest  true  "The connections"
// @Success      200  {object}  appsecret.Panel
// @Tags         Applications
// @Accept       json
// @Produce      json
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/secret-connections [put]
func (h *handler) setSecretConnections(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	req, ok := decode[secretConnectionsRequest](w, r)
	if !ok {
		return
	}
	panel, err := h.cfg.Secrets.SetConnections(r.Context(), actor, r.PathValue(pathApp), req.Connections)
	h.record(r, actor, cmdSetSecretConnections, map[string]any{keyApplication: r.PathValue(pathApp), "connections": req.Connections}, err)
	h.answerSecrets(w, panel, err)
}

// answerSecrets answers a panel request; a refusal is the caller's to fix.
func (h *handler) answerSecrets(w http.ResponseWriter, panel appsecret.Panel, err error) {
	switch {
	case errors.Is(err, appsecret.ErrRefused):
		httpjson.WriteError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, secretstore.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "no such secret")
	default:
		h.answer(w, panel, err)
	}
}
