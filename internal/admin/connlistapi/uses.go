package connlistapi

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/connuse"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
)

// uses handles GET /api/v1/admin/connection-instances/{kind}/{name}/uses.
//
// @Summary      Get what uses a connection
// @Description  Lists what uses a connection of any kind: automations with the operations they call or whether they read and write, their endpoints, handlers, webhook sources, applications, tables, enrichment rules and prompts. Another person's own prompt is counted under hidden and named nowhere. For the default connection the automations that name none are listed too. An automation that computes the name of its connection is not found before it runs.
// @Tags         Connections
// @Produce      json
// @Param        kind  path  string  true  "Kind (trino, s3, mcp, api, graphql, appdb)"
// @Param        name  path  string  true  "Name"
// @Success      200  {object}  connuse.Answer
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/{kind}/{name}/uses [get]
func (h *handler) uses(w http.ResponseWriter, r *http.Request) {
	conn, ok := h.named(w, r)
	if !ok {
		return
	}
	found, err := connuse.Finder{DB: h.cfg.DB}.Of(r.Context(), connuse.Connection{
		Kind: conn.Kind, Name: conn.Name, Default: conn.Default,
	}, h.cfg.Author(r))
	if err != nil {
		listanswer.Failed(w, r, "where the connection is used", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, found)
}
