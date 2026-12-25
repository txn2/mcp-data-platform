package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/admin/catalogapi"
	"github.com/txn2/mcp-data-platform/internal/apicatalogs"
	"github.com/txn2/mcp-data-platform/internal/apichange"
	"github.com/txn2/mcp-data-platform/internal/connredacted"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/connserved/connread"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

// APICatalogStore is the subset of apigateway/catalog.Store that the admin
// API needs. Aliased to the seam's declaration rather than restated so the
// two cannot drift; see internal/admin/catalogapi for the rationale behind
// depending on a narrowed interface instead of the concrete store.
type APICatalogStore = catalogapi.CatalogStore

// registerCatalogRoutes mounts the API-catalog surface, implemented in the
// catalogapi subpackage.
func (h *Handler) registerCatalogRoutes() {
	cfg := catalogapi.Config{
		Catalogs:    h.deps.APICatalogStore,
		EmbedJobs:   h.deps.EmbedJobs,
		Reload:      h.deps.ReloadNotifier,
		Toolkits:    h.deps.ToolkitRegistry,
		Mutable:     h.isMutable(),
		Author:      requestAuthor,
		Decode:      decodeStrict,
		DecodeLimit: decodeStrictLimit,
		Connections: h.catalogUsers,
	}
	if db := h.deps.PlatformDB; db != nil {
		cfg.Settle = func(ctx context.Context, catalog, spec, content, by string) error {
			return apicatalogs.Settle(ctx, db, apichange.SpecKey{CatalogID: catalog, SpecName: spec}, content, by)
		}
	}
	if h.deps.ConnectionStore != nil {
		cfg.OldDescription = h.oldDescription
	}
	catalogapi.Register(h.mux, cfg)
}

// oldDescription is the OpenAPI text an api connection of an early release has
// in its settings, where nothing reads it any more (#3477).
func (h *Handler) oldDescription(ctx context.Context, name string) (string, error) {
	inst, err := h.deps.ConnectionStore.Get(ctx, connectionKindAPI, name)
	if errors.Is(err, platform.ErrConnectionNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading the connection: %w", err)
	}
	text, _ := inst.Config["openapi_spec"].(string)
	return text, nil
}

// catalogUsers is the connections that use each API catalog, with what each
// runs on: the file's settings for one the file declares (#3457).
func (h *Handler) catalogUsers(ctx context.Context) (map[string][]apicatalog.UsingConnection, error) {
	var stored []platform.ConnectionInstance
	if h.deps.ConnectionStore != nil {
		var err error
		if stored, err = connread.NewStore(h.deps.ConnectionStore, h.deps.Config.ServedConfig).List(ctx); err != nil {
			return nil, fmt.Errorf("listing the connections of the catalogs: %w", err)
		}
	}
	var toolkits []registry.Toolkit
	if h.deps.ToolkitRegistry != nil {
		toolkits = h.deps.ToolkitRegistry.All()
	}
	conns := connserved.Merge(h.collectLiveConnections(), stored)
	return connserved.ByCatalog(ctx, conns, toolkits, h.fileDeclaresConnection), nil
}

// catalogChoice is the catalog a connection is moved to.
type catalogChoice struct {
	CatalogID string `json:"catalog_id" example:"shop-3" validate:"required"`
}

// setConnectionCatalog handles PUT /api/v1/admin/connection-instances/{kind}/{name}/catalog.
//
// @Summary      Move a connection to another API catalog
// @Description  Sets the API catalog of an api or graphql connection and saves it by the rules of any other save (#3457). The other settings stay as they are, and people and assistants use the operations of the other catalog at once. Answers the saved connection.
// @Tags         Connections
// @Accept       json
// @Produce      json
// @Param        kind      path    string         true   "Kind (api, graphql)"
// @Param        name      path    string         true   "Connection name"
// @Param        If-Match  header  string         false  "Version of the connection this began from"
// @Param        body      body    catalogChoice  true   "The catalog"
// @Success      200  {object}  connectionSaveResponse
// @Failure      400  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      409  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/{kind}/{name}/catalog [put]
func (h *Handler) setConnectionCatalog(w http.ResponseWriter, r *http.Request) {
	kind, name := r.PathValue("kind"), r.PathValue(pathKeyName)
	var in catalogChoice
	if err := decodeStrict(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if kind != connectionKindAPI && kind != connectionKindGQL || in.CatalogID == "" {
		writeError(w, http.StatusBadRequest, "Name a catalog, and a connection of the kind api or graphql.")
		return
	}
	if h.fileDeclaresConnection(kind, name) {
		writeError(w, http.StatusConflict, "It is set in the configuration file of the server.")
		return
	}
	inst, err := h.deps.ConnectionStore.Get(r.Context(), kind, name)
	if errors.Is(err, platform.ErrConnectionNotFound) {
		writeError(w, http.StatusNotFound, "There is no such connection.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read the connection")
		return
	}
	config := connredacted.Redact(inst.Config)
	config["catalog_id"] = in.CatalogID
	h.saveAndAnswer(w, r, platform.ConnectionInstance{
		Kind: kind, Name: name, Config: config, Description: inst.Description, CreatedBy: authorEmailOrID(r.Context()),
	}, nil)
}
