package admin

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/admin/connsave"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
	gatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/gateway"
)

// registerGatewayRoutes registers admin endpoints specific to the gateway
// toolkit kind. Connection CRUD is handled by the generic connection-instance
// endpoints in connection_handler.go; these routes cover operations that
// only make sense for gateway connections.
func (h *Handler) registerGatewayRoutes() {
	if !h.isMutable() {
		return
	}
	h.mux.HandleFunc("POST /api/v1/admin/gateway/connections/{name}/test", h.testGatewayConnection)
	h.mux.HandleFunc("GET /api/v1/admin/gateway/connections/{name}/status", h.getGatewayConnectionStatus)
	if h.deps.ConnectionStore != nil {
		h.mux.HandleFunc("POST /api/v1/admin/gateway/connections/{name}/refresh", h.refreshGatewayConnection)
		h.mux.HandleFunc("POST /api/v1/admin/gateway/connections/{name}/reacquire-oauth", h.reacquireGatewayOAuth)
	}
}

// getGatewayConnectionStatus handles GET /api/v1/admin/gateway/connections/{name}/status.
//
// @Summary      Get a gateway connection's runtime status
// @Description  Reports whether the connection is healthy, its tool count, and (when AuthMode=oauth) the current token state — expiry, last refreshed, last error.
// @Tags         Connections
// @Produce      json
// @Param        name  path  string  true  "Gateway connection name"
// @Success      200  {object}  gatewaykit.ConnectionStatus
// @Failure      404  {object}  problemDetail
// @Failure      409  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/gateway/connections/{name}/status [get]
func (h *Handler) getGatewayConnectionStatus(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue(pathKeyName)
	tk := h.findGatewayToolkit()
	if tk == nil {
		writeError(w, http.StatusConflict, "gateway toolkit is not registered")
		return
	}
	status := tk.Status(r.Context(), name)
	if status == nil {
		writeError(w, http.StatusNotFound, "gateway connection not found")
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// reacquireGatewayOAuth handles POST /api/v1/admin/gateway/connections/{name}/reacquire-oauth.
//
// @Summary      Force a fresh OAuth token exchange
// @Description  Triggers a client_credentials grant against the configured OAuth token URL, replacing the cached token. Used to recover from upstream-side credential rotations or to verify the configured client_id/client_secret without waiting for token expiry.
// @Tags         Connections
// @Produce      json
// @Param        name  path  string  true  "Gateway connection name"
// @Success      200  {object}  gatewaykit.ConnectionStatus
// @Failure      404  {object}  problemDetail
// @Failure      409  {object}  problemDetail
// @Failure      503  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/gateway/connections/{name}/reacquire-oauth [post]
func (h *Handler) reacquireGatewayOAuth(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue(pathKeyName)
	tk := h.findGatewayToolkit()
	if tk == nil {
		writeError(w, http.StatusConflict, "gateway toolkit is not registered")
		return
	}
	if err := tk.ReacquireOAuthToken(r.Context(), name); err != nil {
		if errors.Is(err, gatewaykit.ErrConnectionNotFound) {
			writeError(w, http.StatusNotFound, "gateway connection not found")
			return
		}
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	status := tk.Status(r.Context(), name)
	writeJSON(w, http.StatusOK, status)
}

// findGatewayToolkit returns the live *gatewaykit.Toolkit (if any) so the
// status / reacquire endpoints can call its methods directly. Returns nil
// when no gateway toolkit is registered.
func (h *Handler) findGatewayToolkit() *gatewaykit.Toolkit {
	if h.deps.ToolkitRegistry == nil {
		return nil
	}
	for _, tk := range h.deps.ToolkitRegistry.All() {
		if gw, ok := tk.(*gatewaykit.Toolkit); ok {
			return gw
		}
	}
	return nil
}

// testGatewayConnectionRequest is the JSON body for the test endpoint.
type testGatewayConnectionRequest struct {
	Config map[string]any `json:"config"`
}

// testGatewayConnectionResponse reports the outcome of a test dial.
type testGatewayConnectionResponse struct {
	Healthy bool                   `json:"healthy"`
	Tools   []gatewaykit.ProbeTool `json:"tools,omitempty"`
	Error   string                 `json:"error,omitempty"`
}

// testGatewayConnection handles POST /api/v1/admin/gateway/connections/{name}/test.
//
// @Summary      Test a gateway connection config
// @Description  Tests a gateway connection by listing its tools. When a connection with this name is already registered in the live toolkit AND has an active upstreamClient, the request body is IGNORED and the live client (with its loaded TokenStore + auth round-tripper) is exercised — green proves real tool calls would work right now. When no live client exists for this name (the connection is unregistered, OR it's a placeholder awaiting first OAuth Connect, OR a prior dial left it without a client), falls back to a one-shot dial against the submitted config (preview-before-save semantics). A redacted field is filled from the stored config for the fallback path only, and only while the config names the same address: with another one the secret has to be sent again. Does not persist anything.
// @Tags         Connections
// @Accept       json
// @Produce      json
// @Param        name  path  string                        true  "Gateway connection name"
// @Param        body  body  testGatewayConnectionRequest  true  "Config to test"
// @Success      200   {object}  testGatewayConnectionResponse
// @Failure      400   {object}  connsave.RefusalBody
// @Failure      503   {object}  testGatewayConnectionResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/gateway/connections/{name}/test [post]
func (h *Handler) testGatewayConnection(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue(pathKeyName)

	// Path 1: connection is wired into the live toolkit. Test what the user
	// actually has — exercise the live upstreamClient (which carries the
	// toolkit's TokenStore, OAuth refresh logic, and auth round-tripper) by
	// issuing a tools/list. This is what tool calls go through, so a green
	// here means real tool invocations work right now.
	if h.tryTestLiveConnection(w, r, name) {
		return
	}

	// Path 2: connection is NOT live (new connection being previewed before
	// save, or a placeholder awaiting first authorization_code Connect). The
	// submitted config is tried as the editor's check tries it (#3470).
	var req testGatewayConnectionRequest
	if err := decodeStrict(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := h.saver().Try(r.Context(), gatewaykit.Kind, name, req.Config, h.deps.PlatformDB)
	var refused *connsave.RefusedError
	switch {
	case errors.As(err, &refused):
		refused.Write(w)
	case err != nil:
		writeError(w, http.StatusInternalServerError, "the settings could not be judged")
	case out.State == connsave.Works:
		writeJSON(w, http.StatusOK, testGatewayConnectionResponse{Healthy: true, Tools: out.Tools})
	case out.State == connsave.SignIn:
		writeJSON(w, http.StatusOK, testGatewayConnectionResponse{Error: notConnected})
	default:
		writeJSON(w, http.StatusServiceUnavailable, testGatewayConnectionResponse{Error: cmp.Or(out.Error, out.Detail)})
	}
}

// notConnected answers a test of a connection nobody signed in to yet.
const notConnected = "Not connected: this OAuth connection needs browser sign-in before it can be tested. Choose Sign in on the connection's Sign-in tab, then test again."

// tryTestLiveConnection runs a tools/list against the live upstreamClient
// for name. Returns true when it wrote a response (caller must stop).
// Returns false when no live client exists for this name, signaling the
// caller to fall through to the config-based Probe path.
//
// A placeholder connection (registered but client == nil — typical for
// authorization_code awaiting Connect) is treated as "not live": false is
// returned so trying the submitted config can
// surface the friendly "click Connect" message based on the parsed
// config, instead of a generic upstream error.
func (h *Handler) tryTestLiveConnection(w http.ResponseWriter, r *http.Request, name string) bool {
	tk := h.findGatewayToolkit()
	if tk == nil || !tk.HasConnection(name) {
		return false
	}
	// listTools has no inner deadline of its own — the upstreamClient's
	// CallTimeout is enforced only on tool-call paths, not on tools/list.
	// This ctx is therefore the SOLE bound on the call; if it's removed
	// or extended, a hung upstream will hold the admin endpoint open.
	ctx, cancel := context.WithTimeout(r.Context(), gatewaykit.DefaultConnectTimeout)
	defer cancel()

	tools, err := tk.TestLiveConnection(ctx, name)
	if err != nil {
		if errors.Is(err, gatewaykit.ErrConnectionNotLive) {
			// Placeholder — let the Probe-path's short-circuit produce the
			// "click Connect" message it was built for.
			return false
		}
		writeJSON(w, http.StatusServiceUnavailable, testGatewayConnectionResponse{
			Healthy: false,
			Error:   gatewayTestProblem(err),
		})
		return true
	}
	writeJSON(w, http.StatusOK, testGatewayConnectionResponse{
		Healthy: true,
		Tools:   tools,
	})
	return true
}

// refreshGatewayConnectionResponse reports the post-refresh tool set.
type refreshGatewayConnectionResponse struct {
	Healthy bool     `json:"healthy"`
	Tools   []string `json:"tools,omitempty"`
	Error   string   `json:"error,omitempty"`
	// Added and Removed are what this read changed.
	Added   []string `json:"added,omitempty"`
	Removed []string `json:"removed,omitempty"`
}

// refreshGatewayConnection handles POST /api/v1/admin/gateway/connections/{name}/refresh.
//
// @Summary      Refresh a live gateway connection
// @Description  Re-dials a configured gateway connection using the stored config, re-discovers its tool set, and swaps the live connection atomically. Used after an upstream adds, removes, or changes tools.
// @Tags         Connections
// @Produce      json
// @Param        name  path  string  true  "Gateway connection name"
// @Success      200   {object}  refreshGatewayConnectionResponse
// @Failure      404   {object}  problemDetail
// @Failure      503   {object}  refreshGatewayConnectionResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/gateway/connections/{name}/refresh [post]
func (h *Handler) refreshGatewayConnection(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue(pathKeyName)

	inst, err := h.deps.ConnectionStore.Get(r.Context(), gatewaykit.Kind, name)
	if err != nil {
		if errors.Is(err, platform.ErrConnectionNotFound) {
			writeError(w, http.StatusNotFound, "gateway connection not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load connection config")
		return
	}

	cm := h.findConnectionManager(gatewaykit.Kind)
	if cm == nil {
		writeError(w, http.StatusConflict, "gateway toolkit is not registered")
		return
	}

	// Swap: remove if present, then add. The Remove is best-effort so a
	// connection that went unhealthy (dial failed at last AddConnection and
	// wasn't stored in the live toolkit) can still be refreshed.
	before := connectionTools(cm, name)
	if cm.HasConnection(name) {
		if rerr := cm.RemoveConnection(name); rerr != nil {
			writeError(w, http.StatusInternalServerError, "failed to remove existing connection")
			return
		}
	}
	if aerr := cm.AddConnection(name, inst.Config); aerr != nil {
		writeJSON(w, http.StatusServiceUnavailable, refreshGatewayConnectionResponse{
			Healthy: false,
			Error:   aerr.Error(),
		})
		return
	}
	out := refreshGatewayConnectionResponse{Healthy: true, Tools: connectionTools(cm, name)}
	out.Added, out.Removed = toolsChanged(before, out.Tools)
	writeJSON(w, http.StatusOK, out)
}

// toolsChanged is which tools a connection has that it did not have before,
// and which it has no more (#3462).
func toolsChanged(before, now []string) (added, removed []string) {
	has := func(in []string) func(string) bool { return func(t string) bool { return slices.Contains(in, t) } }
	return slices.DeleteFunc(slices.Clone(now), has(before)), slices.DeleteFunc(slices.Clone(before), has(now))
}

// connectionTools returns the current tool names for a named connection, if
// the live toolkit exposes a ConnectionLister.
func connectionTools(cm toolkit.ConnectionManager, name string) []string {
	lister, ok := cm.(toolkit.ConnectionLister)
	if !ok {
		return nil
	}
	// The ConnectionLister interface doesn't expose tools per-connection, so
	// we fall back to the whole toolkit's Tools() by casting to a minimal
	// shape. We only use this for presentation.
	type toolLister interface {
		Tools() []string
	}
	tl, ok := cm.(toolLister)
	if !ok {
		_ = lister
		return nil
	}
	prefix := name + gatewaykit.NamespaceSeparator
	var out []string
	for _, t := range tl.Tools() {
		if len(t) > len(prefix) && t[:len(prefix)] == prefix {
			out = append(out, t)
		}
	}
	return out
}
