// Package granthttp serves a managed script's run grants on its portal page
// (#1846): who other than the owner may run it, and the owner's adding and
// withdrawing of them.
//
// It is mounted by scripthttp, which resolves the caller and the script and
// refuses everybody but the script's owner and an administrator before any
// handler here runs. Every grant and withdrawal is audited.
package granthttp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptgrant"
)

// Audited act names, the tool name each is filtered by in the audit log.
// logKeyError is the field a log line gives a failure in.
const logKeyError = "error"

const (
	auditToolGrant  = "script_grant"
	auditToolRevoke = "script_revoke"
)

// maxGrants is how many can be given access in one request, and
// maxGrantBodyBytes bounds a request that names as many.
const (
	maxGrants         = 200
	maxGrantBodyBytes = 64 << 10
)

// Deps carries the grant store, the ownership gate and the audit writer.
type Deps struct {
	Grants scriptgrant.Store
	// Owned resolves the script in the path for a caller who owns it, or
	// writes the refusal and reports false. actor is who the caller is.
	Owned func(w http.ResponseWriter, r *http.Request) (scriptID, actor string, ok bool)
	// Known are the personas, API keys and roles there are. Nil leaves out what
	// is known about each, and refuses no name.
	Known func(ctx context.Context) ([]scriptgrant.Principal, error)
	// Audit records one act on the script. Nil records nothing.
	Audit func(r *http.Request, tool, scriptID string, params map[string]any, opErr error)
}

// Handler serves the grant routes.
type Handler struct {
	deps Deps
}

// New builds the handler.
func New(deps Deps) *Handler { return &Handler{deps: deps} }

// Register mounts the grant routes, each wrapped in the portal authentication
// middleware.
func (h *Handler) Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/portal/scripts/{id}/grants", wrap(http.HandlerFunc(h.list)))
	mux.Handle("POST /api/v1/portal/scripts/{id}/grants", wrap(http.HandlerFunc(h.add)))
	mux.Handle("DELETE /api/v1/portal/scripts/{id}/grants/{kind}/{principal}", wrap(http.HandlerFunc(h.remove)))
	if h.deps.Known != nil {
		mux.Handle("GET /api/v1/portal/scripts/{id}/principals", wrap(http.HandlerFunc(h.principals)))
	}
}

// principalName names one persona, role or API key.
type principalName struct {
	Kind      string `json:"principal_kind" example:"api_key"`
	Principal string `json:"principal" example:"reporting-app"`
}

// grantRequest names the principal a grant is for, or several of them.
type grantRequest struct {
	principalName
	Principals []principalName `json:"principals,omitempty"`
}

func (r grantRequest) grants(scriptID, actor string) ([]scriptgrant.Grant, error) {
	named := r.Principals
	if len(named) == 0 {
		named = []principalName{r.principalName}
	}
	if len(named) > maxGrants {
		return nil, fmt.Errorf("at most %d can be given access at once", maxGrants)
	}
	out := make([]scriptgrant.Grant, len(named))
	for i, n := range named {
		out[i] = scriptgrant.Grant{ScriptID: scriptID, Kind: n.Kind, Principal: n.Principal, GrantedBy: actor}
		if err := out[i].Validate(); err != nil {
			return nil, fmt.Errorf("invalid grant: %w", err)
		}
	}
	return out, nil
}

// grantRow is a grant with what is known about whom it names.
type grantRow struct {
	scriptgrant.Grant
	// Missing marks a persona, role or key that no longer exists, which has no
	// access.
	Missing     bool       `json:"missing,omitempty"`
	DisplayName string     `json:"display_name,omitempty" example:"Store managers"`
	People      *int       `json:"people,omitempty" example:"12"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
}

// grantListResponse is a script's grants.
type grantListResponse struct {
	Data  []grantRow `json:"data"`
	Total int        `json:"total" example:"1"`
}

// list returns a script's grants.
//
// @Summary      List a script's run grants
// @Description  Returns who other than the owner may run this script: each persona, role or API key it is granted to, who granted it, and when, with how many people a persona or role has and when a key was last used. One that no longer exists is marked missing, and an API key that was deleted has the kind deleted_key: neither lets anybody in. A grantee may run the script and read the runs it started, with their outputs; it may not read the source or change the script, and the run executes as the script with its author's roles. Restricted to the script's owner and to administrators.
// @Tags         Scripts
// @Produce      json
// @Param        id  path  string  true  "Script ID"
// @Success      200  {object}  grantListResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/grants [get]
func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	scriptID, _, ok := h.deps.Owned(w, r)
	if !ok {
		return
	}
	h.writeList(w, r, scriptID, http.StatusOK)
}

// add grants a principal the right to run the script.
//
// @Summary      Grant a script's runs
// @Description  Lets a persona, a role or an API key (by name) run this script over HTTP and read the runs it started, or with principals up to 200 of them at once, all or none. A name nothing has is refused, and so is the key of a person, which acts as that person. The access of an API key ends when the key is deleted; a new key of the same name starts without it. Granting what is already granted changes nothing. Answers with the script's grants as they now stand. Restricted to the script's owner and to administrators, and audited.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        id     path  string        true  "Script ID"
// @Param        grant  body  grantRequest  true  "The principal to grant"
// @Success      201  {object}  grantListResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/grants [post]
func (h *Handler) add(w http.ResponseWriter, r *http.Request) {
	scriptID, actor, ok := h.deps.Owned(w, r)
	if !ok {
		return
	}
	var req grantRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxGrantBodyBytes)).Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	grants, err := req.grants(scriptID, actor)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !h.exist(w, r, grants) {
		return
	}
	err = h.deps.Grants.Add(r.Context(), grants...)
	for _, g := range grants {
		h.audit(r, auditToolGrant, g, err)
	}
	if err != nil {
		slog.Error("failed to grant a script", "script_id", scriptID, logKeyError, logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to grant the script")
		return
	}
	h.writeList(w, r, scriptID, http.StatusCreated)
}

// exist refuses grants to what does not exist, writing the refusal.
func (h *Handler) exist(w http.ResponseWriter, r *http.Request, grants []scriptgrant.Grant) bool {
	if h.deps.Known == nil {
		return true
	}
	known, err := h.deps.Known(r.Context())
	if err == nil {
		err = scriptgrant.Check(known, grants)
	}
	switch {
	case err == nil:
		return true
	case errors.Is(err, scriptgrant.ErrNoSuchPrincipal):
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
	default:
		slog.Error("failed to read who can be given access", logKeyError, logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to grant the script")
	}
	return false
}

// remove withdraws a grant.
//
// @Summary      Withdraw a script run grant
// @Description  Withdraws one grant; the principal can no longer run the script. Runs it already started are unaffected. Answers with the script's grants as they now stand, or 404 when there was no such grant. Restricted to the script's owner and to administrators, and audited.
// @Tags         Scripts
// @Produce      json
// @Param        id         path  string  true  "Script ID"
// @Param        kind       path  string  true  "persona, role or api_key"
// @Param        principal  path  string  true  "The persona, role or API key name"
// @Success      200  {object}  grantListResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/grants/{kind}/{principal} [delete]
func (h *Handler) remove(w http.ResponseWriter, r *http.Request) {
	scriptID, _, ok := h.deps.Owned(w, r)
	if !ok {
		return
	}
	g := scriptgrant.Grant{ScriptID: scriptID, Kind: r.PathValue("kind"), Principal: r.PathValue("principal")}
	removed, err := h.deps.Grants.Remove(r.Context(), g)
	h.audit(r, auditToolRevoke, g, err)
	if err != nil {
		slog.Error("failed to withdraw a script grant", "script_id", scriptID, logKeyError, logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to withdraw the grant")
		return
	}
	if !removed {
		httpjson.WriteError(w, http.StatusNotFound, "this script has no such grant")
		return
	}
	h.writeList(w, r, scriptID, http.StatusOK)
}

// writeList answers with the script's grants as they stand.
func (h *Handler) writeList(w http.ResponseWriter, r *http.Request, scriptID string, status int) {
	grants, err := h.deps.Grants.List(r.Context(), scriptID)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to list the script's grants")
		return
	}
	httpjson.WriteJSON(w, status, grantListResponse{Data: h.rows(r.Context(), grants), Total: len(grants)})
}

// rows adds what is known about whom each grant names. Where that cannot be
// read the grants are listed without it: they are still the answer.
func (h *Handler) rows(ctx context.Context, grants []scriptgrant.Grant) []grantRow {
	out := make([]grantRow, len(grants))
	var known []scriptgrant.Principal
	var err error
	if h.deps.Known != nil && len(grants) > 0 {
		if known, err = h.deps.Known(ctx); err != nil {
			slog.WarnContext(ctx, "reading who can be given access failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		}
	}
	for i, g := range grants {
		out[i] = grantRow{Grant: g, Missing: g.Kind == scriptgrant.KindDeletedKey}
		if p := scriptgrant.Find(known, g); p != nil {
			out[i].DisplayName, out[i].People, out[i].LastUsedAt = p.DisplayName, p.People, p.LastUsedAt
		} else if known != nil {
			out[i].Missing = true
		}
	}
	return out
}

// principalList is who can be given access.
type principalList struct {
	Items []scriptgrant.Principal `json:"items"`
	listquery.Counts
}

var principalQuery = listquery.Memory[scriptgrant.Principal]{
	Text:    func(p scriptgrant.Principal) []string { return []string{p.Name, p.DisplayName} },
	Name:    func(p scriptgrant.Principal) []string { return []string{p.DisplayName, p.Name} },
	Filters: map[string]func(scriptgrant.Principal) []string{"kind": func(p scriptgrant.Principal) []string { return []string{p.Kind} }},
	Default: func(a, b scriptgrant.Principal) int {
		rank := map[string]int{scriptgrant.KindPersona: 0, scriptgrant.KindAPIKey: 1, scriptgrant.KindRole: 2}
		label := func(p scriptgrant.Principal) string { return strings.ToLower(cmp.Or(p.DisplayName, p.Name)) }
		return cmp.Or(cmp.Compare(rank[a.Kind], rank[b.Kind]), cmp.Compare(label(a), label(b)), cmp.Compare(a.Name, b.Name))
	},
}

// principals lists who can be given access.
//
// @Summary      List who a script can be granted to
// @Description  Returns the personas, API keys and roles a grant can name: a persona with how many people hold it, a role with how many had it when they last signed in, and an API key with when it was last used. A key that acts as a person is left out. Searched with q, filtered with f.kind (persona, api_key, role), in pages. Restricted to the script's owner and to administrators.
// @Tags         Scripts
// @Produce      json
// @Param        id        path   string  true   "Script ID"
// @Param        q         query  string  false  "Words of the name"
// @Param        f.kind    query  string  false  "persona, api_key or role; repeat for several"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "At most 200"
// @Success      200  {object}  principalList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/principals [get]
func (h *Handler) principals(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := h.deps.Owned(w, r); !ok {
		return
	}
	req, err := listquery.Read(r, principalQuery.Fields())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	known, err := h.deps.Known(r.Context())
	if err != nil {
		slog.Error("failed to read who can be given access", logKeyError, logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to list who can be given access")
		return
	}
	items, counts := principalQuery.Of(known, req)
	httpjson.WriteJSON(w, http.StatusOK, principalList{Items: items, Counts: counts})
}

// audit records one grant or withdrawal, whether or not the store took it.
func (h *Handler) audit(r *http.Request, tool string, g scriptgrant.Grant, opErr error) {
	if h.deps.Audit == nil {
		return
	}
	h.deps.Audit(r, tool, g.ScriptID, map[string]any{"principal_kind": g.Kind, "principal": g.Principal}, opErr)
}
