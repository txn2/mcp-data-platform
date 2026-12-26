package apicatalogapi

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/apicatalogs"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// ReadInput is a description to read, and the one it is to replace.
type ReadInput struct {
	apicatalogs.Source
	Catalog string `json:"catalog,omitempty" example:"shop-3"`
	Spec    string `json:"spec,omitempty" example:"default"`
}

// read handles POST /api/v1/admin/api-catalogs/read-description.
//
// @Summary      Read an API description without saving it
// @Description  Reads a description from a web address, a file or a pasted text and answers what it says of itself, its format and how many operations it has (#3457). The format is found from the text. With catalog and spec it also says what is different from the description in use, and what uses the operations concerned. Nothing is stored; the audit log keeps who asked and the host.
// @Tags         API Catalogs
// @Accept       json
// @Produce      json
// @Param        body  body  ReadInput  true  "Where the description is"
// @Success      200  {object}  apicatalogs.Told
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      413  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/read-description [post]
func (h *handler) read(w http.ResponseWriter, r *http.Request) {
	var in ReadInput
	if !decode(w, r, &in, maxTextBody) {
		return
	}
	out, err := h.cfg.Service.Tell(r.Context(), in.Source, in.Catalog, in.Spec)
	if in.Content == "" {
		h.cfg.Trail.Record(r.Context(), h.cfg.Author(r), toolRead, map[string]any{"host": hostOf(in.URL)}, err)
	}
	if err != nil {
		failed(w, r, "the description", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// addSpec handles POST /api/v1/admin/api-catalogs/{id}/specs.
//
// @Summary      Add an API description to a catalog
// @Description  Adds a description from a web address, a file or a pasted text (#3458). Its name is "default" when it has none, and cannot be changed later. The connections of the catalog offer its operations at once. To take it back, delete it.
// @Tags         API Catalogs
// @Accept       json
// @Produce      json
// @Param        id    path  string                      true  "Catalog ID"
// @Param        body  body  apicatalogs.NewDescription  true  "The description"
// @Success      201  {object}  apicatalogs.Detail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      413  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/specs [post]
func (h *handler) addSpec(w http.ResponseWriter, r *http.Request) {
	var in apicatalogs.NewDescription
	if !decode(w, r, &in, maxTextBody) {
		return
	}
	id := r.PathValue(pathID)
	name, err := h.cfg.Service.AddDescription(r.Context(), id, in, h.cfg.Author(r))
	h.changed(w, r, change{tool: toolAddSpec, id: id, params: map[string]any{pathSpec: name}, status: http.StatusCreated, err: err})
}

// setSpec handles PATCH /api/v1/admin/api-catalogs/{id}/specs/{spec}.
//
// @Summary      Change the settings of an API description
// @Description  Changes the start of every path, the title, the description and how the portal looks for changes of the vendor, those the body has (#3458). With If-Match a description that changed since is not changed: 409 names who and when. To take a change back, send the values from before.
// @Tags         API Catalogs
// @Accept       json
// @Produce      json
// @Param        id        path    string                true   "Catalog ID"
// @Param        spec      path    string                true   "Name of the description"
// @Param        If-Match  header  string                false  "The revision of the description this began from"
// @Param        body      body    apicatalogs.Settings  true   "The settings to change"
// @Success      200  {object}  apicatalogs.Detail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/specs/{spec} [patch]
func (h *handler) setSpec(w http.ResponseWriter, r *http.Request) {
	var in apicatalogs.Settings
	if !decode(w, r, &in, maxBody) {
		return
	}
	id, spec := r.PathValue(pathID), r.PathValue(pathSpec)
	err := h.cfg.Service.Set(r.Context(), id, spec, in, h.cfg.Author(r))
	h.changed(w, r, change{tool: toolSetSpec, id: id, params: map[string]any{pathSpec: spec}, status: http.StatusOK, err: err})
}

// Replaced is the catalog after one of its descriptions was replaced.
type Replaced struct {
	apicatalogs.Detail
	Undo *undo.Ticket `json:"undo"`
}

// replace handles POST /api/v1/admin/api-catalogs/{id}/specs/{spec}/replace.
//
// @Summary      Replace the text of an API description
// @Description  Puts another text in use, from a web address, a file or pasted (#3458). The settings stay; one that came from a web address and does not any more is not looked at for changes, and a change that waits is settled. The answer has an undo for 10 minutes. With If-Match a description that changed since is not replaced.
// @Tags         API Catalogs
// @Accept       json
// @Produce      json
// @Param        id        path    string              true   "Catalog ID"
// @Param        spec      path    string              true   "Name of the description"
// @Param        If-Match  header  string              false  "The revision of the description this began from"
// @Param        body      body    apicatalogs.Source  true   "Where the new text is"
// @Success      200  {object}  Replaced
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  basedon.Conflict
// @Failure      413  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/specs/{spec}/replace [post]
func (h *handler) replace(w http.ResponseWriter, r *http.Request) {
	var in apicatalogs.Source
	if !decode(w, r, &in, maxTextBody) {
		return
	}
	id, spec, by := r.PathValue(pathID), r.PathValue(pathSpec), h.cfg.Author(r)
	ticket, err := h.cfg.Service.Replace(r.Context(), id, spec, in, by)
	h.cfg.Trail.Record(r.Context(), by, toolReplace, map[string]any{"catalog": id, pathSpec: spec}, err)
	if err != nil {
		failed(w, r, "the description", err)
		return
	}
	d, err := h.cfg.Service.Detail(r.Context(), id, wholeList)
	if err != nil {
		failed(w, r, "the catalog", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Replaced{Detail: d, Undo: ticket})
}

// usedBy handles GET /api/v1/admin/api-catalogs/{id}/specs/{spec}/used-by.
//
// @Summary      List what uses the operations of an API description
// @Description  The automations, endpoints and prompts that use operations of the description through the connections of its catalog, and how many operations each uses (#3458).
// @Tags         API Catalogs
// @Produce      json
// @Param        id    path  string  true  "Catalog ID"
// @Param        spec  path  string  true  "Name of the description"
// @Success      200  {object}  apicatalogs.Uses
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/api-catalogs/{id}/specs/{spec}/used-by [get]
func (h *handler) usedBy(w http.ResponseWriter, r *http.Request) {
	out, err := h.cfg.Service.UsedBy(r.Context(), r.PathValue(pathID), r.PathValue(pathSpec))
	if err != nil {
		failed(w, r, "where the description is used", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}
