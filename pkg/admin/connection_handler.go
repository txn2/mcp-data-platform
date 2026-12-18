package admin

import (
	"cmp"
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/connsecretref"
	"github.com/txn2/mcp-data-platform/internal/conntrim"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/platform/configenv"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/googlekey"
	"github.com/txn2/mcp-data-platform/pkg/connid"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	"github.com/txn2/mcp-data-platform/pkg/connreconcile"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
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

// connectionCreatorSystem is the created_by attribution for connections
// provisioned by the platform itself (YAML config or a built-in
// registration) rather than authored by a portal user.
const connectionCreatorSystem = "system"

// validateConnectionCatalog rejects an api-kind connection whose
// config.catalog_id names a catalog that doesn't exist. Called from
// setConnectionInstance before the connection is persisted so the
// operator gets a clean 400 instead of a connection that registers
// with zero ops and confuses the model. When no catalog store is
// wired the check is skipped — the toolkit's runtime path already
// warns and proceeds, which is the right behavior for catalog-less
// deployments.
//
// The catalog routes themselves live in internal/admin/catalogapi; this
// stayed behind because its only caller is the connection write path.
func (h *Handler) validateConnectionCatalog(ctx context.Context, kind string, config map[string]any) (string, bool) {
	if kind != connectionKindAPI {
		return "", true
	}
	if h.deps.APICatalogStore == nil {
		return "", true
	}
	raw, ok := config["catalog_id"]
	if !ok {
		return "", true
	}
	id, ok := raw.(string)
	if !ok || id == "" {
		return "", true
	}
	_, err := h.deps.APICatalogStore.GetCatalog(ctx, id)
	if errors.Is(err, apicatalog.ErrNotFound) {
		return "catalog_id references a catalog that does not exist: " + id, false
	}
	if err != nil {
		slog.WarnContext(ctx, "validateConnectionCatalog: lookup failed",
			"catalog_id", logsan.SanitizeForLog(id), logKeyError, err)
		return "failed to validate catalog_id", false
	}
	return "", true
}

// noCatalogWarning is what a save of an api connection with no catalog answers
// with (#2271): the connection works by method and path, and nothing about
// its operations can be found.
const noCatalogWarning = "No catalog is linked: api_discover returns no operations for this connection and " +
	"search finds none of them. Create a catalog from the vendor's OpenAPI spec (POST /api/v1/admin/api-catalogs, " +
	"or Admin > Catalogs) and set config.catalog_id, or link an existing one. A connection used only by method " +
	"and path can stay as it is."

// connectionWarnings are what a save answers with besides the connection,
// without refusing it.
func connectionWarnings(kind string, config map[string]any) []string {
	if kind != connectionKindAPI {
		return nil
	}
	if id, _ := config["catalog_id"].(string); strings.TrimSpace(id) != "" {
		return nil
	}
	return []string{noCatalogWarning}
}

// connectionSaveResponse is a saved connection and the warnings its save
// carries.
type connectionSaveResponse struct {
	platform.ConnectionInstance
	// Warnings name what the connection will not do as saved, without
	// refusing it: an api connection with no catalog (#2271).
	Warnings []string `json:"warnings,omitempty"`
}

// knownConnectionKinds lists the toolkit kinds that support multiple configurable
// connection instances.
var knownConnectionKinds = map[string]bool{
	connectionKindTrino: true,
	connectionKindS3:    true,
	connectionKindMCP:   true,
	connectionKindAPI:   true,
	connectionKindGQL:   true,
	connectionKindPG:    true,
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
	}
	// Testing a connection reads it and writes nothing, and it answers for
	// what this PROCESS serves rather than for what the store holds, so it
	// needs neither database config mode nor a connection store: a
	// file-declared connection is as testable as a saved one (#1805).
	h.mux.HandleFunc("POST /api/v1/admin/connection-instances/{kind}/{name}/test", h.testConnectionInstance)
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
		instances[i].Config = redactConnectionConfig(instances[i].Config)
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
// @Success      200   {object}  platform.ConnectionInstance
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
	inst.Config = redactConnectionConfig(inst.Config)
	writeJSON(w, http.StatusOK, inst)
}

// setConnectionInstanceRequest is the JSON body for creating/updating a connection instance.
type setConnectionInstanceRequest struct {
	Config      map[string]any `json:"config"`
	Description string         `json:"description" example:"Production data warehouse"`
}

// setConnectionInstance handles PUT /api/v1/admin/connection-instances/{kind}/{name}.
//
// @Summary      Create or update connection instance
// @Description  Creates or updates a database-managed connection instance. A connection the platform configuration file declares is refused with 409: the file owns it. An api connection is set up in two steps: a catalog from the vendor's OpenAPI spec (POST /api/v1/admin/api-catalogs, or an existing catalog), then this connection with config.catalog_id naming it. Saved without a catalog, the connection still works by method and path, and the response carries a warning that api_discover and search find none of its operations; if no spec can be found, say so to the person rather than reporting the setup done.
// @Tags         Connections
// @Accept       json
// @Produce      json
// @Param        kind  path  string                        true  "Toolkit kind (trino, s3, mcp, api, graphql, postgres)"
// @Param        name  path  string                        true  "Instance name"
// @Param        body  body  setConnectionInstanceRequest  true  "Connection instance data"
// @Success      200   {object}  connectionSaveResponse
// @Failure      400   {object}  problemDetail
// @Failure      409   {object}  problemDetail
// @Failure      500   {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/{kind}/{name} [put]
func (h *Handler) setConnectionInstance(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	name := r.PathValue("name")

	if !knownConnectionKinds[kind] {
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

	author := ""
	if user := GetUser(r.Context()); user != nil {
		author = user.Email
		if author == "" {
			author = user.UserID
		}
	}

	if req.Config == nil {
		req.Config = map[string]any{}
	}

	// Drop server-derived fields from the incoming body so a UI that
	// loads the GET response into its form (with mtls_cert_not_after
	// present) and POSTs it back does NOT persist the snapshot. The
	// expiry is recomputed from the leaf cert on every GET; storing
	// it would let a stale value survive a cert removal.
	for _, key := range platformInternalKeys {
		delete(req.Config, key)
	}

	// A Google key file sent as a JSON object is stored as its text, which
	// is the form the at-rest encryption encrypts (#2061).
	normalized, err := googlekey.Normalize(req.Config)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid connection config: "+err.Error())
		return
	}
	req.Config = normalized

	// Fold any legacy oauth2_* key onto its canonical oauth_* sibling so
	// one vocabulary, and only one, is ever persisted. Migration 000050
	// canonicalized what existed when it ran; without this every later
	// write could put the legacy shape back, and a row holding both
	// authenticated with the canonical value while the portal displayed
	// the operator's own entry beside it as an equal (#1682). Pasted whitespace is trimmed first (#2467).
	canonical, err := connoauth.Canonicalize(conntrim.Values(req.Config))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid connection config: "+err.Error())
		return
	}
	req.Config = canonical

	connsecretref.DropCarriedSessionSecret(req.Config, redactedValue)

	// If any sensitive field is "[REDACTED]", preserve the existing value from the store.
	if hasRedactedValues(req.Config) {
		existing, err := h.deps.ConnectionStore.Get(r.Context(), kind, name)
		if err == nil && existing != nil {
			// The stored config is canonicalized for the merge too: a row
			// still holding oauth2_client_secret has no oauth_client_secret
			// for the submitted placeholder to resolve against, and the
			// literal "[REDACTED]" would be saved as the secret.
			stored, storedErr := connoauth.Canonicalize(existing.Config)
			if storedErr != nil {
				stored = existing.Config
			}
			req.Config = mergeRedactedFields(req.Config, stored)
		}
	}

	if msg, ok := h.validateConnectionCatalog(r.Context(), kind, req.Config); !ok {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	if err := registry.ValidateConnectionConfig(kind, req.Config); err != nil {
		writeError(w, http.StatusBadRequest, "invalid connection config: "+err.Error())
		return
	}
	if msg := postgreskit.NameClash(kind, name, func(other string) bool {
		held, err := h.deps.ConnectionStore.Get(r.Context(), other, name)
		return err == nil && held != nil && held.Kind == other
	}); msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}

	// Checked after the redaction merge, so a "[REDACTED]" placeholder that
	// resolves to a stored value is judged on the value it resolves to.
	if err := configenv.CheckNoPlaceholders(req.Config); err != nil {
		writeError(w, http.StatusBadRequest, "invalid connection config: "+err.Error())
		return
	}
	if err := h.checkSecretReferences(r.Context(), kind, name, req.Config); err != nil {
		writeError(w, http.StatusBadRequest, "invalid connection config: "+err.Error())
		return
	}
	// A connection its client refuses to open is refused here, not stored
	// and then dropped at every start (#2014).
	if err := connreconcile.New(h.deps.ToolkitRegistry).Validate(kind, name, req.Config); err != nil {
		writeError(w, http.StatusBadRequest, "invalid connection config: "+err.Error())
		return
	}

	inst := platform.ConnectionInstance{
		Kind:        kind,
		Name:        name,
		Config:      req.Config,
		Description: req.Description,
		CreatedBy:   author,
		UpdatedAt:   time.Now(),
	}

	if err := h.deps.ConnectionStore.Set(r.Context(), inst); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save connection instance")
		return
	}

	h.activateConnection(inst)

	warnings := connectionWarnings(kind, inst.Config)
	inst.Config = redactConnectionConfig(inst.Config)
	writeJSON(w, http.StatusOK, connectionSaveResponse{ConnectionInstance: inst, Warnings: warnings})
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

	if err := h.deps.ConnectionStore.Delete(r.Context(), kind, name); err != nil {
		if errors.Is(err, platform.ErrConnectionNotFound) {
			writeError(w, http.StatusNotFound, "connection instance not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete connection instance")
		return
	}

	// Hot-remove: if the toolkit supports dynamic connections, remove it live.
	h.hotRemoveConnection(kind, name)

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

// effectiveConnection merges a live toolkit connection with its DB instance (if any).
type effectiveConnection struct {
	Kind        string                        `json:"kind" example:"trino"`
	Name        string                        `json:"name" example:"acme-warehouse"`
	Connection  string                        `json:"connection" example:"acme-warehouse"`
	Description string                        `json:"description,omitempty" example:"Production data warehouse"`
	Source      string                        `json:"source" example:"file"` // "file", "database", or "both"
	Tools       []string                      `json:"tools" example:"trino_query,trino_describe_table"`
	Config      map[string]any                `json:"config,omitempty"`
	CreatedBy   string                        `json:"created_by,omitempty" example:"admin@example.com"`
	UpdatedAt   *time.Time                    `json:"updated_at,omitempty"`
	Health      *toolkit.ConnectionHealthWire `json:"health,omitempty"`
	// StatementLimits are how long one statement may run and how many rows it may return on an application database this replica serves, and whether each is set on the connection ("connection") or the kind's default ("default"). Absent for every other kind.
	*toolkit.StatementLimits
	// FileDeclared marks a connection the platform configuration file declares, which cannot be deleted through this API. Source cannot answer it: the connection backfill gives a file-configured connection a stored row too, so it reports "both" as well.
	FileDeclared bool `json:"file_declared,omitempty" example:"true"`
}

// listEffectiveConnections returns the merged view of file-configured and DB-managed connections.
//
// @Summary      List effective connections
// @Description  Returns the merged view of file-configured (live) and database-managed connection instances, with secrets redacted.
// @Tags         Connections
// @Produce      json
// @Success      200  {array}   effectiveConnection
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

	result := mergeConnections(live, dbInstances)
	for i := range result {
		result[i].Config = redactConnectionConfig(result[i].Config)
		result[i].FileDeclared = h.fileDeclaresConnection(result[i].Kind, result[i].Name)
	}
	writeJSON(w, http.StatusOK, result)
}

// liveConnectionInfo holds metadata from a running toolkit instance.
type liveConnectionInfo struct {
	kind, name, connection string
	description            string
	tools                  []string
	config                 map[string]any
	health                 *toolkit.ConnectionHealthWire
	statement              *toolkit.StatementLimits
}

// collectLiveConnections returns info for running data toolkit instances (trino, s3).
// Built-in toolkits like knowledge and portal are excluded.
// Config is populated from the raw toolkits YAML when available.
// Multi-connection toolkits (those implementing toolkit.ConnectionLister) are
// expanded into one entry per connection so the admin UI shows all of them.
func (h *Handler) collectLiveConnections() []liveConnectionInfo {
	if h.deps.ToolkitRegistry == nil {
		return nil
	}
	var live []liveConnectionInfo
	for _, tk := range h.deps.ToolkitRegistry.All() {
		if !knownConnectionKinds[tk.Kind()] {
			continue
		}
		if lister, ok := tk.(toolkit.ConnectionLister); ok {
			live = h.expandMultiConnections(live, tk, lister)
		} else {
			info := liveConnectionInfo{
				kind: tk.Kind(), name: tk.Name(), connection: tk.Connection(), tools: tk.Tools(),
			}
			info.config = h.lookupToolkitInstanceConfig(tk.Kind(), tk.Name())
			live = append(live, info)
		}
	}
	return live
}

// expandMultiConnections appends one liveConnectionInfo per connection from a
// multi-connection toolkit. Each entry gets its own config from the YAML map.
func (h *Handler) expandMultiConnections(live []liveConnectionInfo, tk registry.Toolkit, lister toolkit.ConnectionLister) []liveConnectionInfo {
	tools := tk.Tools()
	for _, conn := range lister.ListConnections() {
		live = append(live, liveConnectionInfo{
			kind: tk.Kind(), name: conn.Name, connection: conn.Name,
			description: conn.Description, tools: tools,
			config: h.lookupToolkitInstanceConfig(tk.Kind(), conn.Name),
			health: conn.Health.Wire(), statement: conn.Statement,
		})
	}
	return live
}

// lookupToolkitInstanceConfig extracts an instance's config from the raw toolkits map.
// Returns a shallow copy to avoid mutating the live platform config.
func (h *Handler) lookupToolkitInstanceConfig(kind, name string) map[string]any {
	if h.deps.ToolkitsConfig == nil {
		return nil
	}
	kindVal, ok := h.deps.ToolkitsConfig[kind]
	if !ok {
		return nil
	}
	kindMap, ok := kindVal.(map[string]any)
	if !ok {
		return nil
	}
	instancesVal, ok := kindMap["instances"]
	if !ok {
		return nil
	}
	instances, ok := instancesVal.(map[string]any)
	if !ok {
		return nil
	}
	instVal, ok := instances[name]
	if !ok {
		return nil
	}
	instMap, ok := instVal.(map[string]any)
	if !ok {
		return nil
	}
	result := make(map[string]any, len(instMap))
	maps.Copy(result, instMap)
	return result
}

// mergeConnections combines live connections with DB instances, marking each with its source.
func mergeConnections(live []liveConnectionInfo, dbInstances []platform.ConnectionInstance) []effectiveConnection {
	dbMap := make(map[string]platform.ConnectionInstance, len(dbInstances))
	for _, inst := range dbInstances {
		dbMap[inst.Kind+"/"+inst.Name] = inst
	}

	seen := make(map[string]bool)
	var result []effectiveConnection
	for _, l := range live {
		key := l.kind + "/" + l.name
		seen[key] = true
		// A live connection with no DB instance is provisioned by the
		// platform itself (YAML config or a built-in registration such as
		// the platform-admin self-connection), never authored by a portal
		// user. Attribute it to "system" rather than leaving created_by
		// empty, which the UI renders as "unknown". A matching DB instance
		// below overrides this with the real author.
		ec := effectiveConnection{
			Kind: l.kind, Name: l.name, Connection: l.connection, Source: platform.SourceFile, Tools: l.tools,
			Description: l.description, Config: l.config, CreatedBy: connectionCreatorSystem,
			// Health reflects the live runtime session; a DB-only instance
			// (handled in the loop below) has no session, so health stays nil.
			Health: l.health, StatementLimits: l.statement,
		}
		if inst, ok := dbMap[key]; ok {
			ec.Source = platform.SourceBoth
			ec.Description = inst.Description
			ec.Config = inst.Config
			ec.CreatedBy = inst.CreatedBy
			ec.UpdatedAt = &inst.UpdatedAt
		}
		result = append(result, ec)
	}

	for _, inst := range dbInstances {
		if seen[inst.Kind+"/"+inst.Name] {
			continue
		}
		result = append(result, effectiveConnection{
			Kind: inst.Kind, Name: inst.Name, Connection: inst.Name, Source: platform.SourceDatabase,
			Description: inst.Description, Config: inst.Config, CreatedBy: inst.CreatedBy,
			UpdatedAt: &inst.UpdatedAt,
		})
	}

	if result == nil {
		result = []effectiveConnection{}
	}
	// By name, then kind: the order a person scans a list of connections in,
	// whatever order the toolkits were registered and the rows stored (#2389).
	slices.SortStableFunc(result, func(a, b effectiveConnection) int {
		return cmp.Or(namesort.Compare(a.Name, b.Name), namesort.Compare(a.Kind, b.Kind))
	})
	// Normalize Tools to a non-nil slice so the JSON wire shape is
	// always [] for "no tools" instead of null. Some toolkits (notably
	// the mcp gateway kind, which discovers tools per session) return
	// a nil Tools() slice; without this, clients written against the
	// documented []string shape break on the null.
	for i := range result {
		if result[i].Tools == nil {
			result[i].Tools = []string{}
		}
	}
	return result
}

// redactedValue is the placeholder used for sensitive config fields in API responses.
const redactedValue = "[REDACTED]"

// Field-name constants for legacy or connection-specific sensitive keys
// kept distinct from the shared sensitive-key set in config_handler.go so
// the connection schema can evolve independently.
const (
	sensKeyOAuthClientSecret  = "oauth_client_secret"  // #nosec G101 -- field name, not a credential
	sensKeyOAuth2ClientSecret = "oauth2_client_secret" // #nosec G101 -- field name, not a credential
	sensKeySecretKey          = "secret_key"           // #nosec G101 -- field name, not a credential
	sensKeyAccessToken        = "access_token"         // #nosec G101 -- field name, not a credential
	sensKeyRefreshToken       = "refresh_token"        // #nosec G101 -- field name, not a credential
	sensKeyMTLSClientKeyPEM   = "mtls_client_key_pem"  // #nosec G101 -- field name, not a credential
	sensKeyJWTClientSecret    = "jwt_client_secret"    // #nosec G101 -- field name, not a credential
	sensKeyJWTPrivateKeyPEM   = "jwt_private_key_pem"  // #nosec G101 -- field name, not a credential
	sensKeyPathSecret         = "path_secret"          // #nosec G101 -- field name, not a credential
	sensKeySessionLoginSecret = "session_login_secret" // #nosec G101 -- field name, not a credential
	// sensKeyGoogleServiceAccountJSON is a Google service account's whole
	// key file (#2061).
	sensKeyGoogleServiceAccountJSON = "google_service_account_json" // #nosec G101 -- field name, not a credential
)

// cfgKeyGoogleIdentity is the non-secret identity read out of a Google key
// file and returned beside the redacted file: which account and which key the
// connection uses, without the key (#2061). Derived on every read, never
// stored.
const cfgKeyGoogleIdentity = "google_service_account_identity"

// connectionSensitiveKeys lists config keys that contain secrets and must be
// redacted when returning connection instances via the API. It is the
// encryption layer's own set, so a key encrypted at rest is always redacted on
// read (#2359).
var connectionSensitiveKeys = fieldcrypt.SensitiveConfigKeyList()

// nestedMapSensitiveKeys lists config keys whose value is itself a
// map of strings; the inner values must be redacted while the inner
// names remain visible. It is the encryption layer's nested-map set.
var nestedMapSensitiveKeys = fieldcrypt.SensitiveNestedMapKeyList()

// platformInternalKeys lists config keys injected by the platform at runtime
// (e.g., elicitation, progress) that should not be exposed in admin API
// responses. mtls_cert_not_after is also here because it is a server-derived
// view of the leaf certificate's NotAfter, not operator config: a PUT must
// never store it and a GET must always recompute it.
var platformInternalKeys = []string{
	"elicitation", "progress_enabled", "mtls_cert_not_after", cfgKeyGoogleIdentity,
	"self_dispatch", // the platform-admin connection's own; no stored connection may claim it (#2086)
}

// redactConnectionConfig returns a copy of config with sensitive fields replaced
// by "[REDACTED]" and platform-internal keys removed. Non-sensitive fields are
// copied as-is. Derived metadata that the portal benefits from (the
// mTLS leaf certificate's NotAfter, surfaced as mtls_cert_not_after) is
// computed from the public cert PEM and added to the response so the
// portal can render an expiry badge without re-parsing the cert client-side.
func redactConnectionConfig(config map[string]any) map[string]any {
	if config == nil {
		return nil
	}
	result := make(map[string]any, len(config))
	maps.Copy(result, config)
	for _, key := range connectionSensitiveKeys {
		// An empty value hides nothing and is read as it is, so a field saved
		// before its value is known reads "Not set" (#3016).
		if v, ok := result[key]; ok && v != "" && !connsecretref.NamesStoredSecret(v) {
			result[key] = redactedValue
		}
	}
	for _, key := range nestedMapSensitiveKeys {
		if raw, ok := result[key]; ok {
			result[key] = redactNestedMapValues(raw)
		}
	}
	// platformInternalKeys is applied BEFORE recomputing
	// mtls_cert_not_after so a stale persisted value (left over from
	// a pre-fix deployment that round-tripped the field through PUT)
	// is dropped, and only the fresh server-computed value survives
	// to the response. Without this ordering, removing the cert from
	// a connection would leave the stale expiry in place and the
	// portal would falsely report the connection still had a valid
	// cert.
	for _, key := range platformInternalKeys {
		delete(result, key)
	}
	if expiry := mtlsCertNotAfter(config); !expiry.IsZero() {
		result["mtls_cert_not_after"] = expiry.UTC().Format(time.RFC3339)
	}
	if id, ok := googlekey.IdentityOf(config); ok {
		result[cfgKeyGoogleIdentity] = id
	}
	return result
}

// mtlsCertNotAfter parses the apigateway connection's leaf
// certificate (when present) and returns its NotAfter timestamp.
// Returns the zero time when no cert is configured or the PEM is
// unparseable; callers MUST treat a zero return as "expiry unknown"
// rather than "expires at the Unix epoch". Kept here (not pulled
// from pkg/toolkits/apigateway) so the admin handler does not take
// a transitive import on the full apigateway toolkit; the parse
// logic is five lines and the duplication is intentional.
func mtlsCertNotAfter(config map[string]any) time.Time {
	raw, ok := config["mtls_client_cert_pem"].(string)
	if !ok || raw == "" {
		return time.Time{}
	}
	block, _ := pem.Decode([]byte(raw))
	if block == nil || block.Type != "CERTIFICATE" {
		return time.Time{}
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return time.Time{}
	}
	return leaf.NotAfter
}

// redactNestedMapValues returns a copy of a map[string]any whose inner
// string values are replaced with redactedValue. Inner names are
// preserved so the admin client can see WHICH headers are configured
// without seeing the secret values. Non-map inputs round-trip unchanged.
func redactNestedMapValues(raw any) any {
	switch v := raw.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, val := range v {
			if _, isStr := val.(string); isStr && !connsecretref.NamesStoredSecret(val) {
				out[k] = redactedValue
			} else {
				out[k] = val
			}
		}
		return out
	case map[string]string:
		out := make(map[string]any, len(v))
		for k, val := range v {
			if connsecretref.NamesStoredSecret(val) {
				out[k] = val
			} else {
				out[k] = redactedValue
			}
		}
		return out
	}
	return raw
}

// hasRedactedValues returns true if any sensitive key has the "[REDACTED]" placeholder.
func hasRedactedValues(config map[string]any) bool {
	for _, key := range connectionSensitiveKeys {
		if v, ok := config[key]; ok {
			if s, isStr := v.(string); isStr && s == redactedValue {
				return true
			}
		}
	}
	for _, key := range nestedMapSensitiveKeys {
		if nestedMapHasRedacted(config[key]) {
			return true
		}
	}
	return false
}

// nestedMapHasRedacted reports whether any inner string value equals
// redactedValue. Used so an update that only re-asserts the existing
// (redacted) header values triggers mergeRedactedFields and preserves
// the stored secret instead of overwriting it with "[REDACTED]".
func nestedMapHasRedacted(raw any) bool {
	switch v := raw.(type) {
	case map[string]any:
		for _, val := range v {
			if s, ok := val.(string); ok && s == redactedValue {
				return true
			}
		}
	case map[string]string:
		for _, s := range v {
			if s == redactedValue {
				return true
			}
		}
	}
	return false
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

// mergeRedactedFields replaces "[REDACTED]" values in submitted config with
// their existing counterparts from the stored config.
func mergeRedactedFields(submitted, existing map[string]any) map[string]any {
	for _, key := range connectionSensitiveKeys {
		if v, ok := submitted[key]; ok {
			if s, isStr := v.(string); isStr && s == redactedValue {
				if existingVal, found := existing[key]; found {
					submitted[key] = existingVal
				}
			}
		}
	}
	for _, key := range nestedMapSensitiveKeys {
		if _, present := submitted[key]; !present {
			continue
		}
		submitted[key] = mergeRedactedNestedMap(submitted[key], existing[key])
	}
	return submitted
}

// mergeRedactedNestedMap merges a submitted nested map with the stored
// one: any inner string value equal to redactedValue is replaced with
// the stored counterpart. Inner names absent from submitted are
// dropped (operator deleted that header); names absent from existing
// are kept (operator added a new header). Returns the submitted value
// unchanged when it is not a map (defensive passthrough — a non-map
// shape under a sensitive nested key is an upstream bug, not this
// function's to silently rewrite).
func mergeRedactedNestedMap(submitted, existing any) any {
	subMap := nestedMapAsAny(submitted)
	if subMap == nil {
		return submitted
	}
	existMap := nestedMapAsAny(existing)
	for k, v := range subMap {
		s, isStr := v.(string)
		if !isStr || s != redactedValue {
			continue
		}
		if existVal, ok := existMap[k]; ok {
			subMap[k] = existVal
		}
	}
	return subMap
}

// nestedMapAsAny coerces a value into map[string]any if it's a map,
// or returns nil. map[string]string is upcast for uniform handling.
func nestedMapAsAny(raw any) map[string]any {
	switch v := raw.(type) {
	case map[string]any:
		return v
	case map[string]string:
		out := make(map[string]any, len(v))
		for k, s := range v {
			out[k] = s
		}
		return out
	}
	return nil
}
