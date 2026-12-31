// Package secretapi is the admin REST surface for stored secrets (#2051):
// list, read, create or change, and delete, and an authenticator seed's
// current code (#2065). The value is write-only: a PUT carries it, and no
// response ever does.
package secretapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
)

// secretsPath is the collection route.
const secretsPath = "/api/v1/admin/secrets" // #nosec G101 -- a route, not a credential

const pathName = "name"

// maxBodyBytes bounds a request body: the largest value a secret may hold,
// with room for its scope and description.
const maxBodyBytes = secretstore.MaxValueBytes + 16<<10

// Store is what the routes act through. *secretstore.Store satisfies it.
type Store interface {
	List(ctx context.Context) ([]secretstore.Secret, error)
	Get(ctx context.Context, name string) (secretstore.Secret, error)
	Put(ctx context.Context, w secretstore.Write) (secretstore.Secret, secretstore.Outcome, error)
	Delete(ctx context.Context, name string) error
	Code(ctx context.Context, name string) (secretstore.CurrentCode, error)
}

// Config carries the store and the parent-owned helpers.
type Config struct {
	// Store holds the secrets. nil mounts nothing.
	Store Store
	// Author resolves the acting admin.
	Author func(*http.Request) string
	// Changed is told that a secret's value or scope changed, before the write
	// is answered, so the connections that name it are in service with it when
	// the administrator reads that it was saved (#3199); filled is a waiting
	// secret that now has its value. nil tells nobody.
	Changed func(ctx context.Context, name string, filled bool)
	// Trail records every change, without the value.
	Trail adminchange.Trail
	// Pages is what the portal's pages need besides; nil mounts none of them.
	Pages *Pages
}

// The names a change of a secret is audited under.
const (
	toolSave   = "secret_save"
	toolChange = "secret_change"
	toolDelete = "secret_delete"
	toolCode   = "secret_code_shown"
)

// SecretList is the list response.
type SecretList struct {
	Secrets []secretstore.Secret `json:"secrets"`
}

// SecretInput is a create or a change. Value is omitted on a change that
// keeps the stored value, and on a create that says the secret waits for one.
type SecretInput struct {
	Description string `json:"description"`
	// Kind is "value" (the default on a create) or "totp", an authenticator
	// seed given as its otpauth://totp URI or bare base32 seed. Omitted on a
	// change, the stored kind is kept.
	Kind  string  `json:"kind,omitempty" enums:"value,totp"`
	Value *string `json:"value,omitempty"`
	// Waiting creates the secret with no value, for an administrator to enter later. Sent with a value, or for a secret that already has one, it is refused.
	Waiting          bool     `json:"waiting,omitempty"`
	AllowConnections []string `json:"allow_connections"`
	AllowPersonas    []string `json:"allow_personas"`
	// ValueEndsOn is the last day the value works. It counts only with a value.
	ValueEndsOn string `json:"value_ends_on,omitempty" example:"2027-03-31"`
}

// Saved is a secret after a write.
type Saved struct {
	secretstore.Secret
	// Version goes with the next change in If-Match.
	Version string `json:"version" example:"1798112000000000"`
}

type handler struct{ cfg Config }

// Register mounts the secret routes, each behind wrap, the admin API's
// authentication.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, cfg Config) {
	if cfg.Store == nil {
		return
	}
	h := &handler{cfg: cfg}
	mux.Handle("GET "+secretsPath, wrap(http.HandlerFunc(h.list)))
	mux.Handle("GET "+secretsPath+"/{name}", wrap(http.HandlerFunc(h.get)))
	mux.Handle("PUT "+secretsPath+"/{name}", wrap(http.HandlerFunc(h.put)))
	mux.Handle("DELETE "+secretsPath+"/{name}", wrap(http.HandlerFunc(h.remove)))
	mux.Handle("GET "+secretsPath+"/{name}/code", wrap(http.HandlerFunc(h.code)))
	if cfg.Pages != nil {
		h.pages(mux, wrap)
	}
}

// list handles GET /api/v1/admin/secrets.
//
// @Summary      List stored secrets
// @Description  Returns every stored secret: its name, description, the connections it may be sent through, the personas that may use it, who wrote it when, and whether it is waiting for its value. A value is never returned.
// @Tags         Secrets
// @Produce      json
// @Success      200  {object}  SecretList
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/secrets [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.cfg.Store.List(r.Context())
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading secrets failed")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, SecretList{Secrets: list})
}

// get handles GET /api/v1/admin/secrets/{name}.
//
// @Summary      Get a stored secret
// @Description  Returns one secret's name, description and scope. The value is never returned.
// @Tags         Secrets
// @Produce      json
// @Param        name  path  string  true  "Secret name"
// @Success      200  {object}  secretstore.Secret
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/secrets/{name} [get]
func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	sec, err := h.cfg.Store.Get(r.Context(), r.PathValue(pathName))
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, sec)
}

// put handles PUT /api/v1/admin/secrets/{name}.
//
// @Summary      Create or change a stored secret
// @Description  Creates the secret, or changes it. A value secret (kind value, the default) is referenced as {{secret:<name>}} in an api_invoke_endpoint or api_export request's body, query_params, path_params, path or headers, and in an api, graphql or mcp connection's credential fields; the platform fills in the value as it sends the request and redacts it from the response. An authenticator seed (kind totp) is given as value in the otpauth://totp URI form a provider's QR code encodes, or as the bare base32 seed, and a request references its current one-time code as {{totp:<name>}}; the seed is never sent. allow_connections is required and names the connections it may be used by; allow_personas, when not empty, names the personas that may use it besides the administrator persona. value is required to create, unless waiting is true, and may be omitted to change the rest and keep the stored value; a value must be at least 6 characters. It is encrypted at rest and never returned. A secret created with waiting true has no value yet: connections may name it and save, every use of it is refused before anything is sent, and an administrator enters the value later in the portal or here, by sending value; the connections that name it then work with no other change. value_ends_on, sent with a value, is the last day it works. Send the version of a secret in If-Match, or 0 to create one only when nobody saved the name since.
// @Tags         Secrets
// @Accept       json
// @Produce      json
// @Param        name  path  string       true  "Secret name"
// @Param        body  body  SecretInput  true  "The secret"
// @Success      200  {object}  Saved  "Changed"
// @Success      201  {object}  Saved  "Created"
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/secrets/{name} [put]
func (h *handler) put(w http.ResponseWriter, r *http.Request) {
	var in SecretInput
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("the body is not a valid secret: %v", err))
		return
	}
	if dec.More() {
		httpjson.WriteError(w, http.StatusBadRequest, "the body holds more than one JSON value")
		return
	}
	name := r.PathValue(pathName)
	if reserved[name] {
		// One from before the name was reserved can still be changed.
		if _, err := h.cfg.Store.Get(r.Context(), name); errors.Is(err, secretstore.ErrNotFound) {
			httpjson.WriteError(w, http.StatusBadRequest, nameReserved)
			return
		}
	}
	sec, outcome, err := h.save(r, secretstore.Write{
		Name: name, Description: in.Description, Kind: in.Kind, Value: in.Value, Waiting: in.Waiting,
		AllowConnections: in.AllowConnections, AllowPersonas: in.AllowPersonas, ValueEndsOn: in.ValueEndsOn,
	})
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	status := http.StatusOK
	if outcome.Created {
		status = http.StatusCreated
	}
	httpjson.WriteJSON(w, status, Saved{Secret: sec, Version: sec.Version()})
}

// save writes a secret, records it and puts the connections that name it into
// service.
func (h *handler) save(r *http.Request, write secretstore.Write) (secretstore.Secret, secretstore.Outcome, error) {
	write.Actor = h.cfg.Author(r)
	sec, out, err := h.cfg.Store.Put(r.Context(), write)
	h.record(r, toolSave, write.Name, map[string]any{
		"new_value": write.Value != nil, "waiting": write.Waiting, "kind": write.Kind, "description": write.Description,
		"allow_connections": write.AllowConnections, "allow_personas": write.AllowPersonas, "value_ends_on": write.ValueEndsOn,
	}, err)
	if err == nil && !sec.Waiting {
		h.changed(r, sec.Name, out.Filled)
	}
	return sec, out, err
}

func (h *handler) changed(r *http.Request, name string, filled bool) {
	if h.cfg.Changed != nil {
		// The change is stored whether or not the caller waits for the rest.
		h.cfg.Changed(context.WithoutCancel(r.Context()), name, filled)
	}
}

// record writes the audit entry of a change. A refusal may quote what was
// sent, so it is kept without its text.
func (h *handler) record(r *http.Request, tool, name string, params map[string]any, err error) {
	if errors.Is(err, secretstore.ErrInvalid) {
		err = errNotValid
	}
	params[pathName] = name
	h.cfg.Trail.Record(r.Context(), h.cfg.Author(r), tool, params, err)
}

var errNotValid = errors.New("what was sent is not a valid secret")

// remove handles DELETE /api/v1/admin/secrets/{name}.
//
// @Summary      Delete a stored secret
// @Description  Deletes the secret. A request that still references it is refused by name and sends nothing.
// @Tags         Secrets
// @Param        name  path  string  true  "Secret name"
// @Success      204
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/secrets/{name} [delete]
func (h *handler) remove(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue(pathName)
	err := h.cfg.Store.Delete(r.Context(), name)
	h.record(r, toolDelete, name, map[string]any{}, err)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	h.changed(r, name, false)
	w.WriteHeader(http.StatusNoContent)
}

// code handles GET /api/v1/admin/secrets/{name}/code.
//
// @Summary      Get an authenticator seed's current code
// @Description  Returns a totp secret's one-time code for this moment, the seconds left in its period, and its parameters, for an administrator to compare with the authenticator app before an automation depends on it. Showing it does not count as issuing a code: the next request that fills {{totp:<name>}} may send the same one. A value secret, and a seed not entered yet, has no code and is answered 409.
// @Tags         Secrets
// @Produce      json
// @Param        name  path  string  true  "Secret name"
// @Success      200  {object}  secretstore.CurrentCode
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/secrets/{name}/code [get]
func (h *handler) code(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue(pathName)
	current, err := h.cfg.Store.Code(r.Context(), name)
	h.record(r, toolCode, name, map[string]any{}, err)
	if errors.Is(err, secretstore.ErrNotTOTP) {
		httpjson.WriteError(w, http.StatusConflict, "this secret holds a value, not an authenticator seed, so it has no code")
		return
	}
	if waiting := secretref.Waiting(err); waiting != nil {
		httpjson.WriteError(w, http.StatusConflict, waiting.Error())
		return
	}
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, current)
}

// writeStoreError maps the store's refusals to their status. A refusal's
// text names what to change and is returned as written; any other failure is
// not.
func writeStoreError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case basedon.Write(w, err):
	case errors.Is(err, secretstore.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "secret not found")
	case errors.Is(err, secretstore.ErrInvalid):
		httpjson.WriteError(w, http.StatusBadRequest, strings.TrimSuffix(err.Error(), ": "+secretstore.ErrInvalid.Error()))
	case r.Method == http.MethodGet:
		httpjson.WriteError(w, http.StatusInternalServerError, "the secret could not be read; see the server log")
	default:
		httpjson.WriteError(w, http.StatusInternalServerError, "the secret could not be saved; see the server log")
	}
}
