package catalogapi

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalogindex"
)

const (
	// oldSpecName is the description's name in the catalog made of it.
	oldSpecName = "default"
	// oldVersions is how many catalogs are made of one connection's.
	oldVersions = 20
)

// fromConnection handles POST /api/v1/admin/connection-instances/api/{name}/description-to-catalog.
//
// @Summary      Make a catalog of a connection's old API description
// @Description  Makes an API catalog of the OpenAPI description an early release kept in the settings of a connection, where nothing reads it any more (#3477). The connection is not changed: choose the catalog in it and save. The catalog has the name of the connection, and the next free version.
// @Tags         API Catalogs
// @Produce      json
// @Param        name  path  string  true  "Connection name"
// @Success      201  {object}  catalogResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/api/{name}/description-to-catalog [post]
func (h *handler) fromConnection(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	text, err := h.cfg.OldDescription(r.Context(), name)
	if err != nil {
		h.notMade(w, r, err)
		return
	}
	if strings.TrimSpace(text) == "" {
		httpjson.WriteError(w, http.StatusNotFound, "This connection has no earlier API description.")
		return
	}
	spec := apicatalog.SpecEntry{SpecName: oldSpecName, Content: text, SourceKind: apicatalog.SourceInline, SpecFormat: apicatalog.FormatOpenAPI}
	if err := prepareSpec(&spec); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The earlier API description cannot be used: "+err.Error())
		return
	}
	made, err := h.makeFrom(r, name, spec)
	if errors.Is(err, apicatalog.ErrConflict) {
		httpjson.WriteError(w, http.StatusConflict, "A catalog with the name of this connection already exists. Use that catalog.")
		return
	}
	if err != nil {
		h.notMade(w, r, err)
		return
	}
	catalogindex.EnqueueBestEffort(r.Context(), h.cfg.EmbedJobs, made.ID, spec.SpecName)
	httpjson.WriteJSON(w, http.StatusCreated, h.catalogToResponse(r.Context(), made))
}

// makeFrom adds the catalog with the first free version, and leaves none
// without its description behind.
func (h *handler) makeFrom(r *http.Request, name string, spec apicatalog.SpecEntry) (apicatalog.Catalog, error) {
	slug := strings.Trim(strings.ToLower(strings.ReplaceAll(name, "_", "-")), "-")
	err := apicatalog.ErrConflict
	for v := 1; v <= oldVersions; v++ {
		c := apicatalog.Catalog{
			ID: fmt.Sprintf("%s-%d", slug, v), Name: slug, Version: fmt.Sprint(v), DisplayName: name, CreatedBy: h.cfg.Author(r),
		}
		if err = h.cfg.Catalogs.CreateCatalog(r.Context(), c); errors.Is(err, apicatalog.ErrConflict) {
			continue
		}
		if err != nil {
			return c, fmt.Errorf("adding the catalog: %w", err)
		}
		if err = h.cfg.Catalogs.UpsertSpec(r.Context(), c.ID, spec); err != nil {
			return c, fmt.Errorf("adding the description: %w", errors.Join(err, h.cfg.Catalogs.DeleteCatalog(r.Context(), c.ID)))
		}
		return c, nil
	}
	return apicatalog.Catalog{}, fmt.Errorf("adding the catalog: %w", err)
}

func (*handler) notMade(w http.ResponseWriter, r *http.Request, err error) {
	slog.WarnContext(r.Context(), "making a catalog of an old description failed", logKeyError, logsan.SanitizeForLog(err.Error()))
	httpjson.WriteError(w, http.StatusInternalServerError, "The catalog could not be created. Try again.")
}
