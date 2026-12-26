package admin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/admin/conneditapi"
	"github.com/txn2/mcp-data-platform/internal/admin/connlistapi"
	"github.com/txn2/mcp-data-platform/internal/admin/connoauthapi"
	"github.com/txn2/mcp-data-platform/internal/admin/connsave"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/configlog"

	"github.com/txn2/mcp-data-platform/internal/connkeys"
	"github.com/txn2/mcp-data-platform/internal/connredacted"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/connid"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	"github.com/txn2/mcp-data-platform/pkg/connreconcile"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// ConnectionStore abstracts platform.ConnectionStore for testability.
type ConnectionStore interface {
	List(ctx context.Context) ([]platform.ConnectionInstance, error)
	Get(ctx context.Context, kind, name string) (*platform.ConnectionInstance, error)
	Set(ctx context.Context, inst platform.ConnectionInstance) error
	Delete(ctx context.Context, kind, name string) error
}

// Structured log field name constants.
const (
	logKeyKind  = "kind"
	logKeyName  = "name"
	logKeyError = "error"
)

// Connection kind discriminators identifying which toolkit family a
// connection instance targets.
const (
	connectionKindMCP   = "mcp"
	connectionKindTrino = "trino"
	connectionKindS3    = "s3"
	connectionKindAPI   = "api"
	connectionKindGQL   = "graphql"
	connectionKindPG    = "appdb"
)

// connectionSaveResponse is a saved connection and the warnings its save
// carries.
type connectionSaveResponse struct {
	connectionDetail
	// Warnings name what the connection will not do as saved, without
	// refusing it: an api connection with no catalog (#2271), a key the kind
	// does not read (#3248).
	Warnings []string `json:"warnings,omitempty"`
	// Version is what the next change sends in If-Match.
	Version string `json:"version,omitempty" example:"413"`
}

// registerConnectionRoutes registers connection instance CRUD endpoints.
func (h *Handler) registerConnectionRoutes() {
	// Effective view: merges file connections with DB instances.
	h.mux.HandleFunc("GET /api/v1/admin/connection-instances/effective", h.listEffectiveConnections)
	if h.deps.ConnectionStore != nil {
		h.mux.HandleFunc("GET /api/v1/admin/connection-instances", h.listConnectionInstances)
		h.mux.HandleFunc("GET /api/v1/admin/connection-instances/{kind}/{name}", h.getConnectionInstance)
	}
	if h.isMutable() && h.deps.ConnectionStore != nil {
		h.mux.HandleFunc("PUT /api/v1/admin/connection-instances/{kind}/{name}", h.setConnectionInstance)
		h.mux.HandleFunc("DELETE /api/v1/admin/connection-instances/{kind}/{name}", h.deleteConnectionInstance)
		h.mux.HandleFunc("POST /api/v1/admin/connection-instances/{kind}/{name}/remove-unused", h.removeUnusedSettings)
		h.mux.HandleFunc("PUT /api/v1/admin/connection-instances/{kind}/{name}/catalog", h.setConnectionCatalog)
	}
	// Testing a connection reads it and writes nothing, and it answers for
	// what this PROCESS serves rather than for what the store holds, so it
	// needs neither database config mode nor a connection store: a
	// file-declared connection is as testable as a saved one (#1805).
	h.mux.HandleFunc("POST /api/v1/admin/connection-instances/{kind}/{name}/test", h.testConnectionInstance)
	h.mux.HandleFunc("POST /api/v1/admin/connection-instances/bulk", h.testConnections())
	if h.isMutable() && h.deps.ConnectionStore != nil {
		conneditapi.Register(h.mux, conneditapi.Config{
			Save: h.saver(), Live: h.collectLiveConnections, DB: h.deps.PlatformDB, Trail: adminchange.Trail{Audit: h.deps.AuditLogger},
			Decode: decodeStrict, Author: authorEmailOrID,
			Redirect: func(r *http.Request) string { return connoauthapi.CallbackURL(r, h.deps.PublicBaseURL) },
		})
	}
}

// listConnectionInstances handles GET /api/v1/admin/connection-instances.
//
// @Summary      List connection instances
// @Description  Returns all database-managed connection instances.
// @Tags         Connections
// @Produce      json
// @Success      200  {array}   platform.ConnectionInstance
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances [get]
func (h *Handler) listConnectionInstances(w http.ResponseWriter, r *http.Request) {
	instances, err := h.deps.ConnectionStore.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list connection instances")
		return
	}
	if instances == nil {
		instances = []platform.ConnectionInstance{}
	}
	for i := range instances {
		instances[i].Config = connredacted.Redact(instances[i].Config)
	}
	writeJSON(w, http.StatusOK, instances)
}

// getConnectionInstance handles GET /api/v1/admin/connection-instances/{kind}/{name}.
//
// @Summary      Get connection instance
// @Description  Returns a single database-managed connection instance by kind and name.
// @Tags         Connections
// @Produce      json
// @Param        kind  path  string  true  "Toolkit kind (trino, s3, mcp, api, graphql, postgres)"
// @Param        name  path  string  true  "Instance name"
// @Success      200   {object}  connectionDetail
// @Failure      404   {object}  problemDetail
// @Failure      500   {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/{kind}/{name} [get]
func (h *Handler) getConnectionInstance(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	name := r.PathValue("name")

	inst, err := h.deps.ConnectionStore.Get(r.Context(), kind, name)
	if err != nil {
		if errors.Is(err, platform.ErrConnectionNotFound) {
			writeError(w, http.StatusNotFound, "connection instance not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to get connection instance")
		return
	}
	waits, err := h.saver().Waits(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, connsave.ErrReadWaits.Error())
		return
	}
	detail := connectionDetail{ConnectionInstance: *inst, WaitingFor: waits.For(inst.Config)}
	detail.Config = connredacted.Redact(inst.Config)
	writeJSON(w, http.StatusOK, detail)
}

// setConnectionInstanceRequest is the JSON body for creating/updating a connection instance.
type setConnectionInstanceRequest struct {
	Config      map[string]any `json:"config"`
	Description string         `json:"description" example:"Production data warehouse"`
	// AllowSecrets names stored secrets the settings use that this connection may not send yet: saving allows it.
	AllowSecrets []string `json:"allow_secrets,omitempty" example:"warehouse-password"`
}

// setConnectionInstance handles PUT /api/v1/admin/connection-instances/{kind}/{name}.
//
// @Summary      Add or update a connection: an MCP server, an API, a GraphQL endpoint, a database or a bucket
// @Description  Creates or updates a database-managed connection instance. GET /api/v1/admin/connection-kinds/{kind} lists every key config takes for each kind (trino, s3, mcp, api, graphql, postgres), with its type and what it does: read it before writing config. A refused config names every missing or invalid key it can tell at once, and a key the kind does not read is saved with a warning naming it. A connection the platform configuration file declares is refused with 409: the file owns it. An api connection is set up in two steps: a catalog from the vendor's OpenAPI spec (POST /api/v1/admin/api-catalogs, or an existing catalog), then this connection with config.catalog_id naming it. A credential field may name a stored secret that has no value yet (created with waiting): the connection saves, waiting_for names the secret, and its calls are refused until an administrator enters the value, after which it works with no other change. Saved without a catalog, the connection still works by method and path, and the response carries a warning that api_discover and search find none of its operations; if no spec can be found, say so to the person rather than reporting the setup done. An mcp connection saved with auth_mode oauth, oauth_grant authorization_code and oauth_registration automatic needs only its endpoint: the platform finds the server's sign-in service and registers itself there during the save, and an administrator then signs in once. It is refused with 400 when the server registers no clients (enter oauth_client_id and oauth_client_secret instead) or its sign-in details cannot be trusted. Saving again with the same endpoint keeps the client. With the header If-None-Match: * the connection is added only: one that has the name already is refused with 409. If-Match with the version of the list refuses a save over a change made since. The name of a new connection has 1 to 64 small letters, numbers, dashes and underscores and begins with a letter; a description has up to 4,000 characters. allow_secrets names stored secrets that saving allows this connection to send. A secret read as [REDACTED] and sent back is kept, and only while the connection goes to the same address: with another host or port, or less protection on the way, the save is refused with 400, the type ends in enter-secret-again and fields lists the settings to enter again. Another path at the same host, and https in place of http, keep them. A stored secret the settings name is then sent to the new address, which warnings says and the audit log records, as it does for a stored secret that is new to the connection, and a sign-in is ended. A trino connection without a password takes the default connection's only at that one's address; elsewhere it needs its own, or standalone true. The default one is refused with 409 when another without a password would then send its password to a different address.
// @Tags         Connections
// @Accept       json
// @Produce      json
// @Param        kind  path  string                        true  "Toolkit kind (trino, s3, mcp, api, graphql, postgres)"
// @Param        name  path  string                        true  "Instance name"
// @Param        body  body  setConnectionInstanceRequest  true  "Connection instance data"
// @Success      200   {object}  connectionSaveResponse
// @Failure      400   {object}  connsave.RefusalBody
// @Failure      409   {object}  problemDetail
// @Failure      500   {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/{kind}/{name} [put]
func (h *Handler) setConnectionInstance(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	name := r.PathValue("name")

	if !connserved.Kinds[kind] {
		writeError(w, http.StatusBadRequest, "unknown connection kind: "+kind)
		return
	}

	// The config file owns a connection it declares, for writes as well as for
	// the delete below. Storing a record for one reached the running process
	// but never survived a restart: mergeDBConnectionsIntoConfig skips a name
	// the file already declares, so the file's config came back and the saved
	// record went on describing a state nothing was running (#1400).
	if h.fileDeclaresConnection(kind, name) {
		writeError(w, http.StatusConflict, fmt.Sprintf(
			"%s/%s is declared in the platform configuration file; edit it there", kind, name))
		return
	}

	var req setConnectionInstanceRequest
	if err := decodeStrict(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.saveAndAnswer(w, r, platform.ConnectionInstance{
		Kind: kind, Name: name, Config: req.Config, Description: req.Description, CreatedBy: authorEmailOrID(r.Context()),
	}, req.AllowSecrets)
}

// saveAndAnswer saves inst, puts it in use and answers it as saved.
func (h *Handler) saveAndAnswer(w http.ResponseWriter, r *http.Request, inst platform.ConnectionInstance, allow []string) {
	inst, ready, ok := h.saveConnection(w, r, inst, allow)
	if !ok {
		return
	}
	h.activateConnection(inst)
	kind, name := inst.Kind, inst.Name
	ready.said = append(ready.said, connsave.Warnings(kind, inst.Config)...)
	inst.Config = connredacted.Redact(inst.Config)
	writeJSON(w, http.StatusOK, connectionSaveResponse{
		ConnectionInstance: inst, WaitingFor: ready.WaitingFor, Warnings: ready.said, Version: h.versionOf(r.Context(), kind, name),
	})
}

// removeUnusedSettings handles POST /api/v1/admin/connection-instances/{kind}/{name}/remove-unused.
//
// @Summary      Remove the settings a connection does not use
// @Description  Removes from the connection every setting its kind does not read, and saves it by the rules of any other save (#3462). The other settings stay as they are. Answers the saved connection; with nothing to remove it answers 409.
// @Tags         Connections
// @Produce      json
// @Param        kind      path    string  true   "Kind (trino, s3, mcp, api, graphql, appdb)"
// @Param        name      path    string  true   "Connection name"
// @Param        If-Match  header  string  false  "Version of the connection this began from"
// @Success      200  {object}  connectionSaveResponse
// @Failure      404  {object}  problemDetail
// @Failure      409  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/{kind}/{name}/remove-unused [post]
func (h *Handler) removeUnusedSettings(w http.ResponseWriter, r *http.Request) {
	kind, name := r.PathValue("kind"), r.PathValue(pathKeyName)
	if h.fileDeclaresConnection(kind, name) {
		writeError(w, http.StatusConflict, fmt.Sprintf("%s/%s is declared in the platform configuration file; edit it there", kind, name))
		return
	}
	inst, err := h.deps.ConnectionStore.Get(r.Context(), kind, name)
	if errors.Is(err, platform.ErrConnectionNotFound) {
		writeError(w, http.StatusNotFound, "This connection was not found.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read the connection")
		return
	}
	unused := connkeys.Unknown(kind, inst.Config)
	if len(unused) == 0 {
		writeError(w, http.StatusConflict, "This connection has no unused settings.")
		return
	}
	config := connredacted.Redact(inst.Config)
	for _, key := range unused {
		delete(config, key)
	}
	h.saveAndAnswer(w, r, platform.ConnectionInstance{
		Kind: kind, Name: name, Config: config, Description: inst.Description, CreatedBy: authorEmailOrID(r.Context()),
	}, nil)
}

// versionOf is the version a saved connection has now, so the page changes it
// again without reading it; "" when it cannot be told.
func (h *Handler) versionOf(ctx context.Context, kind, name string) string {
	if h.deps.PlatformDB == nil {
		return ""
	}
	latest, err := configlog.Versions(ctx, h.deps.PlatformDB, configlog.KindConnection, kind+"/"+name)
	if err != nil || len(latest) == 0 {
		return ""
	}
	return latest[0].Version
}

// saver is what judges a connection for a save and for a try (#3470).
func (h *Handler) saver() connsave.Service {
	s := connsave.Service{
		Catalogs: h.deps.APICatalogStore, Secrets: h.deps.Secrets, CallArguments: h.deps.CallArguments, Toolkits: h.deps.ToolkitRegistry,
	}
	if h.deps.ConnectionStore != nil {
		s.Stored = h.deps.ConnectionStore
	}
	return s
}

func writeSaveError(w http.ResponseWriter, err error) {
	if no, ok := errors.AsType[*connsave.RefusedError](err); ok {
		no.Write(w)
		return
	}
	writeError(w, http.StatusInternalServerError, "failed to save connection instance")
}

// logFailedSave logs why a save failed, and the stored secrets that stay
// allowed for the connection when taking that back failed too.
func logFailedSave(ctx context.Context, inst platform.ConnectionInstance, err, undo error) {
	slog.WarnContext(ctx, "connections: a save failed", logKeyName, logsan.SanitizeForLog(inst.Name), logKeyError, logsan.SanitizeForLog(err.Error()))
	if undo != nil {
		slog.ErrorContext(ctx, "connections: stored secrets stay allowed for a connection that was not saved",
			logKeyName, logsan.SanitizeForLog(inst.Name), logKeyError, logsan.SanitizeForLog(undo.Error()))
	}
}

// savedConnection is what a save judged, and what it says besides.
type savedConnection struct {
	connsave.Prepared
	said []string
}

// saveConnection judges inst, stores it and answers a refusal itself.
func (h *Handler) saveConnection(w http.ResponseWriter, r *http.Request, inst platform.ConnectionInstance, allow []string) (
	saved platform.ConnectionInstance, ready savedConnection, ok bool,
) {
	ctx, save := r.Context(), h.saver()
	refused := func(err error) (platform.ConnectionInstance, savedConnection, bool) {
		writeSaveError(w, err)
		return inst, ready, false
	}
	if err := h.mayBeNamed(r, save, inst); err != nil {
		return refused(err)
	}
	config, err := connsave.Normalize(inst.Config)
	if err != nil {
		return refused(err)
	}
	config, registering := h.deps.ClientRegistration.Begin(ctx, inst.Kind, inst.Name, config)
	allowing, err := save.Allowing(inst.Kind, inst.Name, config, allow)
	if err != nil {
		return refused(err)
	}
	if ready.Prepared, err = save.Prepare(ctx, inst.Kind, inst.Name, config); err != nil {
		return refused(err)
	}
	if !registering.Complete(w, r, ready.Config, inst.CreatedBy) {
		return inst, ready, false
	}
	inst.Config, inst.UpdatedAt = ready.Config, time.Now()
	if err = allowing.Apply(ctx, inst.CreatedBy); err == nil {
		ready.said, err = h.storeConnection(ctx, inst, ready.Prepared)
	}
	registering.Settle(ctx, err == nil, inst.CreatedBy)
	if err != nil {
		logFailedSave(ctx, inst, err, allowing.Undo(context.WithoutCancel(ctx), inst.CreatedBy))
		return refused(err)
	}
	if inst.Kind == connectionKindAPI {
		h.deps.CallArguments.Saved(ctx, inst.Name, inst.CreatedBy, ready.Before, inst.Config)
	}
	ready.said = append(ready.said, ready.Told()...)
	h.recordNewPlace(ctx, inst, ready.Prepared)
	return inst, ready, true
}

// storeConnection stores inst. The sign-in of one whose address changes, and
// one that is still kept under the name of a new connection, ends first: when
// that fails nothing is saved. It is ended again once the new address is
// stored, for a sign-in that an older replica kept in between.
func (h *Handler) storeConnection(ctx context.Context, inst platform.ConnectionInstance, ready connsave.Prepared) ([]string, error) {
	signOut := func() (bool, error) {
		if len(ready.Moved) == 0 && !ready.Fresh() {
			return false, nil
		}
		ended, err := h.deps.ClientRegistration.SignOut(ctx, inst.Kind, inst.Name, inst.CreatedBy)
		if err != nil {
			return ended, fmt.Errorf("ending the sign-in: %w", err)
		}
		return ended, nil
	}
	ended, err := signOut()
	if err != nil {
		return nil, err
	}
	if err := h.deps.ConnectionStore.Set(ctx, inst); err != nil {
		return nil, fmt.Errorf("storing the connection: %w", err)
	}
	late, err := signOut()
	if err != nil {
		slog.WarnContext(ctx, "connections: a sign-in may be left from before the save",
			logKeyName, logsan.SanitizeForLog(inst.Name), logKeyError, logsan.SanitizeForLog(err.Error()))
	}
	switch {
	case !ended && !late:
		return nil, nil
	case ready.Fresh():
		return []string{"An earlier sign-in for a connection with this name was ended. Sign in again."}, nil
	}
	return []string{"The address was changed, so the sign-in was ended. Sign in again."}, nil
}

// recordNewPlace keeps in the audit log that a stored secret is sent to
// another address from this save on, and by whom.
func (h *Handler) recordNewPlace(ctx context.Context, inst platform.ConnectionInstance, ready connsave.Prepared) {
	secrets := ready.NewPlaceFor()
	if len(secrets) == 0 {
		return
	}
	adminchange.Trail{Audit: h.deps.AuditLogger}.Record(context.WithoutCancel(ctx), inst.CreatedBy, "connection_secret_new_address", map[string]any{
		"kind": inst.Kind, "name": inst.Name, "address": connlistapi.Address(inst.Kind, inst.Config), "changed": ready.Moved, "secrets": secrets,
	}, nil)
}

// mayBeNamed judges the name of a connection that is not there yet. With
// If-None-Match: * the request adds one, and a name that is taken is refused
// instead of replacing the other's connection (#3470).
func (h *Handler) mayBeNamed(r *http.Request, save connsave.Service, inst platform.ConnectionInstance) error {
	ctx, adds := r.Context(), r.Header.Get("If-None-Match") == "*"
	if adds || !save.Exists(ctx, inst.Kind, inst.Name) {
		if err := save.Name(ctx, inst.Kind, inst.Name, h.collectLiveConnections()); err != nil && (adds || !errors.Is(err, connsave.ErrTaken)) {
			return fmt.Errorf("naming the connection: %w", err)
		}
	}
	if err := save.Description(ctx, inst.Kind, inst.Name, inst.Description); err != nil {
		return fmt.Errorf("describing the connection: %w", err)
	}
	return nil
}

// deleteConnectionInstance handles DELETE /api/v1/admin/connection-instances/{kind}/{name}.
//
// @Summary      Delete connection instance
// @Description  Deletes a database-managed connection instance. A connection the platform configuration file declares is refused with 409: the file owns it.
// @Tags         Connections
// @Param        kind  path  string  true  "Toolkit kind (trino, s3, mcp, api, graphql, postgres)"
// @Param        name  path  string  true  "Instance name"
// @Success      204
// @Failure      404  {object}  problemDetail
// @Failure      409  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/{kind}/{name} [delete]
func (h *Handler) deleteConnectionInstance(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	name := r.PathValue("name")

	// A connection the config file declares is not this API's to delete. The
	// backfill seeds a connection_instances row for every file-configured
	// connection, so a row existing proves nothing about who owns the
	// connection; deleting it would drop a file-configured connection from
	// every live toolkit of its kind, here and on every peer the removal
	// broadcasts to, until each replica restarts and the file put it back
	// (#1400).
	if h.fileDeclaresConnection(kind, name) {
		writeError(w, http.StatusConflict, fmt.Sprintf(
			"%s/%s is declared in the platform configuration file; remove it there to delete it", kind, name))
		return
	}

	// Capture whether a token row existed before the delete so we know
	// whether to emit token_deleted_admin. The ConnectionStore.Delete
	// may cascade-clear the connection_oauth_tokens row depending on
	// FK config; either way we record the operator-initiated delete.
	hadToken := false
	if h.deps.ConnOAuthStore != nil {
		if _, getErr := h.deps.ConnOAuthStore.Get(r.Context(),
			connoauth.Key{Kind: kind, Name: name}); getErr == nil {
			hadToken = true
		}
	}

	deleteClient := h.deps.ClientRegistration.Leaving(r.Context(), kind, name)
	if err := h.deps.ConnectionStore.Delete(configlog.WithAuthor(r.Context(), extractAuthor(r)), kind, name); err != nil {
		if errors.Is(err, platform.ErrConnectionNotFound) {
			writeError(w, http.StatusNotFound, "connection instance not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete connection instance")
		return
	}

	// Hot-remove: if the toolkit supports dynamic connections, remove it live.
	h.hotRemoveConnection(kind, name)
	deleteClient()

	if hadToken {
		// Best-effort: also wipe the token row so a re-created connection
		// with the same name doesn't inherit a dead credential.
		_ = h.deps.ConnOAuthStore.Delete(r.Context(),
			connoauth.Key{Kind: kind, Name: name})
		actor := authorEmailOrID(r.Context())
		if actor == "" {
			// Fallback so the event validates even when an unauthenticated
			// delete makes it past the auth middleware (test paths,
			// future API-key flows that don't populate User). Marker
			// distinct from any real email/UUID so dashboards can find
			// these in the audit history.
			actor = "admin:unattributed"
		}
		h.deps.AuthEvents.TokenDeletedAdmin(r.Context(), kind, name, actor)
	}

	w.WriteHeader(http.StatusNoContent)
}

// listEffectiveConnections returns the merged view of file-configured and DB-managed connections.
//
// @Summary      List effective connections
// @Description  Returns the merged view of file-configured (live) and database-managed connection instances, with secrets redacted.
// @Tags         Connections
// @Produce      json
// @Success      200  {array}   connserved.Connection
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/effective [get]
func (h *Handler) listEffectiveConnections(w http.ResponseWriter, r *http.Request) {
	live := h.collectLiveConnections()

	var dbInstances []platform.ConnectionInstance
	if h.deps.ConnectionStore != nil {
		var err error
		dbInstances, err = h.deps.ConnectionStore.List(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load connection instances")
			return
		}
	}

	waits, err := h.saver().Waits(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, connsave.ErrReadWaits.Error())
		return
	}
	result := connserved.Merge(live, dbInstances)
	for i := range result {
		result[i].WaitingFor = waits.For(result[i].Config)
		result[i].Config = connredacted.Redact(result[i].Config)
		result[i].FileDeclared = h.fileDeclaresConnection(result[i].Kind, result[i].Name)
	}
	if err := h.addCallArguments(r.Context(), result); err != nil {
		slog.WarnContext(r.Context(), "connections: call argument changes", logKeyError, logsan.SanitizeForLog(err.Error()))
		writeError(w, http.StatusInternalServerError, "failed to load when the connections' call arguments were kept")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// addCallArguments gives each API connection its keep_call_arguments and the
// changes of it.
func (h *Handler) addCallArguments(ctx context.Context, conns []connserved.Connection) error {
	configs := map[string]map[string]any{}
	for _, c := range conns {
		if c.Kind == connectionKindAPI {
			configs[c.Name] = c.Config
		}
	}
	states, err := h.deps.CallArguments.States(ctx, configs)
	if err != nil {
		return fmt.Errorf("listing connections: %w", err)
	}
	for i := range conns {
		if conns[i].Kind == connectionKindAPI {
			conns[i].CallArguments = states[conns[i].Name]
		}
	}
	return nil
}

// collectLiveConnections is every connection this process serves.
func (h *Handler) collectLiveConnections() []connserved.Live {
	if h.deps.ToolkitRegistry == nil {
		return nil
	}
	return connserved.Serving(h.deps.ToolkitRegistry.All(), h.deps.ToolkitsConfig)
}

// activateConnection hot-adds the connection to its toolkit. Extracted to
// reduce setConnectionInstance complexity.
func (h *Handler) activateConnection(inst platform.ConnectionInstance) {
	h.hotAddConnection(inst.Kind, inst.Name, inst.Config)
}

// connections builds a resolver over the live toolkits and the file's
// declarations. Every crossing between a stored record's instance name and the
// name a call binds goes through it, and so does every question about which
// half of the configuration owns a connection.
//
// A nil registry or a nil config is tolerated the way the rest of the handler
// tolerates absent wiring: the resolver reports each instance under its own
// name, owned by the store.
func (h *Handler) connections() *connid.Resolver {
	var toolkits []registry.Toolkit
	if h.deps.ToolkitRegistry != nil {
		toolkits = h.deps.ToolkitRegistry.All()
	}
	if h.deps.Config == nil {
		return connid.NewResolver(toolkits, nil)
	}
	return connid.NewResolver(toolkits, h.deps.Config)
}

// fileDeclaresConnection reports whether the config file declares this
// connection, which makes the file its owner: the admin API refuses both to
// save a record for one and to delete it.
func (h *Handler) fileDeclaresConnection(kind, name string) bool {
	return h.connections().ByInstance(kind, connid.Instance(name)).IsFile()
}

// findConnectionManager returns the ConnectionManager for the given toolkit kind,
// or nil if no matching toolkit exists or the toolkit does not implement ConnectionManager.
func (h *Handler) findConnectionManager(kind string) toolkit.ConnectionManager {
	if h.deps.ToolkitRegistry == nil {
		return nil
	}
	for _, tk := range h.deps.ToolkitRegistry.All() {
		if tk.Kind() == kind {
			cm, _ := tk.(toolkit.ConnectionManager)
			return cm
		}
	}
	return nil
}

// hotAddConnection makes the given config the live config for the
// named connection. On CREATE it adds; on UPDATE it removes the
// existing in-memory connection first and re-adds with the new
// config so changes (notably config.catalog_id) take effect without
// a process restart. Without the remove-then-add, the in-memory
// connection retains its registration-time config while the DB row
// has the new one, and list_connections and api_discover
// disagree with the admin UI until restart.
//
// The toolkit-reconcile mechanics are shared with the cross-replica reload bus
// via connreconcile so the two paths cannot drift. The peer broadcast is
// unconditional: peers rebuild from the store (already written by the caller),
// so a local in-memory hiccup must not suppress their notification (#501).
func (h *Handler) hotAddConnection(kind, name string, config map[string]any) {
	safeKind, safeName := logsan.SanitizeForLog(kind), logsan.SanitizeForLog(name)
	for _, f := range connreconcile.New(h.deps.ToolkitRegistry).Upsert(kind, name, config) {
		msg := "failed to hot-add connection"
		if f.Phase == connreconcile.PhaseRemove {
			msg = "failed to hot-remove connection before re-add"
		}
		slog.Warn(msg, logKeyKind, safeKind, logKeyName, safeName, // #nosec G706 -- sanitized
			logKeyError, logsan.SanitizeForLog(f.Err.Error()))
	}
	if h.deps.ReloadNotifier != nil {
		h.deps.ReloadNotifier.PublishConnectionReload(kind, name, platform.ReloadUpsert)
	}
}

// hotRemoveConnection removes the connection from every live toolkit of the
// kind that implements toolkit.ConnectionManager, then broadcasts so peers
// reconcile from the store (now missing this row) and drop their copy (#501).
func (h *Handler) hotRemoveConnection(kind, name string) {
	for _, f := range connreconcile.New(h.deps.ToolkitRegistry).Remove(kind, name) {
		slog.Warn("failed to hot-remove connection", // #nosec G706 -- structured slog call; kind/name sanitized
			logKeyKind, logsan.SanitizeForLog(kind), logKeyName, logsan.SanitizeForLog(name), logKeyError, f.Err)
	}
	if h.deps.ReloadNotifier != nil {
		h.deps.ReloadNotifier.PublishConnectionReload(kind, name, platform.ReloadDelete)
	}
}
