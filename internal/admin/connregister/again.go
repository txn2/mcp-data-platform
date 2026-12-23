package connregister

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	gatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/gateway"
)

// Routes is what the admin API gives the route.
type Routes struct {
	// Mutable reports database config mode; false registers no route.
	Mutable bool
	// FileDeclares reports a connection the configuration file owns.
	FileDeclares func(kind, name string) bool
	// Activate puts a stored connection in service.
	Activate func(inst platform.ConnectionInstance)
	// Author names the acting administrator.
	Author func(ctx context.Context) string
}

// Register mounts the route on the admin mux.
func (s *Service) Register(mux *http.ServeMux, routes Routes) {
	if s == nil || !routes.Mutable || s.cfg.Connections == nil {
		return
	}
	mux.HandleFunc("POST /api/v1/admin/connections/{kind}/{name}/register-oauth", func(w http.ResponseWriter, r *http.Request) {
		s.registerAgain(w, r, routes)
	})
}

// registerAgain handles POST /connections/{kind}/{name}/register-oauth.
//
// @Summary      Register an MCP connection's client again
// @Description  For an mcp connection saved with oauth_registration automatic: reads the server's sign-in details again, registers a new client there, deletes the one it had and the connection's sign-in, and returns the new registration. The connection's calls fail until an administrator signs in again (oauth-start). A connection whose client id and secret were entered by hand is refused with 409, and a server that cannot be registered with leaves the connection as it was.
// @Tags         Connections
// @Produce      json
// @Param        kind  path  string  true  "Connection kind (mcp)"
// @Param        name  path  string  true  "Connection name"
// @Success      200   {object}  connoauth.RegistrationStatus
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  httpjson.ProblemDetail
// @Failure      500   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connections/{kind}/{name}/register-oauth [post]
func (s *Service) registerAgain(w http.ResponseWriter, r *http.Request, routes Routes) {
	kind, name := r.PathValue("kind"), r.PathValue("name")
	inst, ok := s.automatic(w, r, routes, kind, name)
	if !ok {
		return
	}
	by := routes.Author(r.Context())
	save := &Save{s: s, kind: kind, name: name, before: s.registered(r.Context(), kind, name), needed: true}
	next := *inst
	next.Config, next.UpdatedAt = maps.Clone(gatewaykit.FlattenOAuth(inst.Config)), time.Now()
	if !save.Complete(w, r, next.Config, by) {
		return
	}
	err := s.cfg.Connections.Set(r.Context(), next)
	save.Settle(r.Context(), err == nil, by)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to save the connection")
		return
	}
	routes.Activate(next)
	httpjson.WriteJSON(w, http.StatusOK, save.client.RegistrationStatus(time.Now()))
}

// automatic loads the connection, answering w itself when it is not one the
// platform registers.
func (s *Service) automatic(w http.ResponseWriter, r *http.Request, routes Routes, kind, name string) (*platform.ConnectionInstance, bool) {
	if routes.FileDeclares(kind, name) {
		httpjson.WriteError(w, http.StatusConflict, "this connection is declared in the platform configuration file; edit it there")
		return nil, false
	}
	inst, err := s.cfg.Connections.Get(r.Context(), kind, name)
	switch {
	case errors.Is(err, platform.ErrConnectionNotFound) || (err == nil && inst == nil):
		httpjson.WriteError(w, http.StatusNotFound, "connection not found")
	case err != nil:
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to load connection")
	case kind != connoauth.KindMCP || !connoauth.Automatic(gatewaykit.FlattenOAuth(inst.Config)):
		httpjson.WriteError(w, http.StatusConflict, "this connection's client id and secret were entered by hand, so there is no registration to repeat")
	default:
		return inst, true
	}
	return nil, false
}
