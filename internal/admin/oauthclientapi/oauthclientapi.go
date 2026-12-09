// Package oauthclientapi is the admin REST surface for the OAuth clients that
// sign people in to the platform (#2958): list, register, change, give a new
// secret, revoke. A secret is in the answer to the request that made it and
// nowhere else; every change is audited without it.
package oauthclientapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/oauthclient"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const (
	route   = "/api/v1/admin/oauth-clients"
	oneOf   = route + "/{id}"
	pathID  = "id"
	maxBody = 64 << 10
)

// The tool names a change is audited under.
const (
	toolRegister = "oauth_client_register"
	toolUpdate   = "oauth_client_update"
	toolSecret   = "oauth_client_new_secret" // #nosec G101 -- an audit name, not a credential
	toolRevoke   = "oauth_client_revoke"
)

// Clients is the stored clients (*oauthclient.Store).
type Clients interface {
	List(ctx context.Context) ([]oauthclient.Client, error)
	Register(ctx context.Context, in oauthclient.Input, by string) (*oauthclient.Secret, error)
	Update(ctx context.Context, id string, in oauthclient.Input) (*oauthclient.Client, error)
	NewSecret(ctx context.Context, id string) (*oauthclient.Secret, error)
	Revoke(ctx context.Context, id, by string) (*oauthclient.Client, error)
}

// Config is what the routes read and write.
type Config struct {
	Clients Clients
	// Enabled is whether the deployment runs the OAuth server. Off, the list
	// says so and nothing is registered.
	Enabled bool
	Author  func(*http.Request) string
	Audit   middleware.AuditLogger
}

// Listing is every OAuth client.
type Listing struct {
	// Enabled is false when the deployment does not run the OAuth server.
	Enabled bool                 `json:"enabled"`
	Clients []oauthclient.Client `json:"clients"`
}

type handler struct{ cfg Config }

// Register mounts the routes behind wrap, the admin API's authentication.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	h := &handler{cfg: cfg}
	mux.Handle("GET "+route, wrap(http.HandlerFunc(h.list)))
	mux.Handle("POST "+route, wrap(h.on(h.register)))
	mux.Handle("PUT "+oneOf, wrap(h.on(h.update)))
	mux.Handle("POST "+oneOf+"/secret", wrap(h.on(h.newSecret)))
	mux.Handle("DELETE "+oneOf, wrap(h.on(h.revoke)))
}

// on refuses a change while there is no OAuth server for it to act on.
func (h *handler) on(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.cfg.Enabled {
			httpjson.WriteError(w, http.StatusConflict, "this platform's OAuth server is off: an operator turns it on with oauth.enabled")
			return
		}
		next(w, r)
	})
}

// list handles GET /api/v1/admin/oauth-clients.
//
// @Summary      List OAuth clients
// @Description  Returns the programs that sign people in to this platform: the ones registered in the portal, defined in the configuration file (source configuration, read-only), left by an earlier configuration, or that registered themselves, and the ones revoked. A secret is never returned.
// @Tags         OAuth clients
// @Produce      json
// @Success      200  {object}  Listing
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/oauth-clients [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	clients, err := h.cfg.Clients.List(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Listing{Enabled: h.cfg.Enabled, Clients: clients})
}

// register handles POST /api/v1/admin/oauth-clients.
//
// @Summary      Register an OAuth client
// @Description  Registers a program that signs people in to this platform, on every replica at once. Each redirect URI is matched exactly, with no patterns. The answer holds the client's secret, which is stored only as a hash and never returned again. An agent's tool call is refused: what a tool answers is recorded.
// @Tags         OAuth clients
// @Accept       json
// @Produce      json
// @Param        body  body  oauthclient.Input  true  "The client"
// @Success      201  {object}  oauthclient.Secret
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/oauth-clients [post]
func (h *handler) register(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r)
	if !ok || !person(w, r) {
		return
	}
	made, err := h.cfg.Clients.Register(r.Context(), in, h.author(r))
	id := ""
	if made != nil {
		id = made.ClientID
	}
	h.record(r, toolRegister, id, &in, err)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeSecret(w, http.StatusCreated, made)
}

// update handles PUT /api/v1/admin/oauth-clients/{id}.
//
// @Summary      Change an OAuth client
// @Description  Replaces the name and redirect URIs of a client registered in the portal.
// @Tags         OAuth clients
// @Accept       json
// @Produce      json
// @Param        id    path  string             true  "Client ID"
// @Param        body  body  oauthclient.Input  true  "The client"
// @Success      200  {object}  oauthclient.Client
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/oauth-clients/{id} [put]
func (h *handler) update(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r)
	if !ok {
		return
	}
	id := r.PathValue(pathID)
	c, err := h.cfg.Clients.Update(r.Context(), id, in)
	h.record(r, toolUpdate, id, &in, err)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, c)
}

// newSecret handles POST /api/v1/admin/oauth-clients/{id}/secret.
//
// @Summary      Give an OAuth client a new secret
// @Description  The secret the client had stops working at once; people already signed in through it stay signed in. The answer holds the new secret, which is never returned again. An agent's tool call is refused: what a tool answers is recorded.
// @Tags         OAuth clients
// @Produce      json
// @Param        id  path  string  true  "Client ID"
// @Success      200  {object}  oauthclient.Secret
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/oauth-clients/{id}/secret [post]
func (h *handler) newSecret(w http.ResponseWriter, r *http.Request) {
	if !person(w, r) {
		return
	}
	id := r.PathValue(pathID)
	made, err := h.cfg.Clients.NewSecret(r.Context(), id)
	h.record(r, toolSecret, id, nil, err)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeSecret(w, http.StatusOK, made)
}

// revoke handles DELETE /api/v1/admin/oauth-clients/{id}.
//
// @Summary      Revoke an OAuth client
// @Description  The client signs no one in again, and everyone signed in through it is signed out of it at once. It cannot be undone.
// @Tags         OAuth clients
// @Produce      json
// @Param        id  path  string  true  "Client ID"
// @Success      200  {object}  oauthclient.Client
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/oauth-clients/{id} [delete]
func (h *handler) revoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue(pathID)
	c, err := h.cfg.Clients.Revoke(r.Context(), id, h.author(r))
	h.record(r, toolRevoke, id, nil, err)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, c)
}

// person refuses a request that answers with a secret when a tool call made
// it: what a tool answers is kept in the conversation, and in a script's
// recording.
func person(w http.ResponseWriter, r *http.Request) bool {
	if selfcall.ByTool(r.Context()) {
		httpjson.WriteError(w, http.StatusForbidden, "a client's secret is shown once, so an administrator makes it in the portal, on Admin > OAuth clients")
		return false
	}
	return true
}

func decode(w http.ResponseWriter, r *http.Request) (oauthclient.Input, bool) {
	var in oauthclient.Input
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "send the client's name and redirect_uris")
		return in, false
	}
	return in, true
}

// writeSecret answers with a secret no cache may hold.
func writeSecret(w http.ResponseWriter, status int, made *oauthclient.Secret) {
	w.Header().Set("Cache-Control", "no-store")
	httpjson.WriteJSON(w, status, made)
}

func (*handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var bad *oauthclient.InvalidError
	switch {
	case errors.As(err, &bad):
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, oauthclient.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, oauthclient.ErrReadOnly), errors.Is(err, oauthclient.ErrNotManaged):
		httpjson.WriteError(w, http.StatusConflict, err.Error())
	default:
		reqlog.Failed(r, "oauth clients", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "the OAuth clients could not be read or changed")
	}
}

func (h *handler) author(r *http.Request) string {
	if h.cfg.Author == nil {
		return ""
	}
	return h.cfg.Author(r)
}

// record writes one admin audit row for a change, refused or made.
func (h *handler) record(r *http.Request, tool, id string, in *oauthclient.Input, opErr error) {
	if h.cfg.Audit == nil {
		return
	}
	actor := h.author(r)
	params := map[string]any{"client_id": id}
	if in != nil {
		params["name"], params["redirect_uris"] = in.Name, in.RedirectURIs
	}
	ev := middleware.AuditEvent{
		ID: audit.NewEventID(), Timestamp: time.Now().UTC(), ToolName: tool, ToolkitKind: "admin",
		Source: "admin", Transport: "http", EventKind: string(audit.EventTypeAdmin),
		Authorized: true, Success: opErr == nil, UserID: actor, UserEmail: actor, Parameters: params,
	}
	if opErr != nil {
		ev.ErrorMessage = opErr.Error()
	}
	if err := h.cfg.Audit.Log(r.Context(), ev); err != nil {
		slog.WarnContext(r.Context(), "oauth clients: audit failed", "tool", tool, "error", logsan.SanitizeForLog(err.Error())) // #nosec G706 -- structured slog call; error sanitized
	}
}
