package conneditapi

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
)

// CatalogChoice is an API catalog a connection can use.
type CatalogChoice struct {
	ID         string `json:"id" example:"shop-v1"`
	Name       string `json:"name" example:"Shop API"`
	Version    string `json:"version,omitempty" example:"1"`
	Operations int    `json:"operations" example:"42"`
	// Fits is that the catalog's descriptions name the host of the address.
	Fits bool `json:"fits"`
}

// CatalogChoices are the catalogs, those for the address first.
type CatalogChoices struct {
	Items []CatalogChoice `json:"items"`
}

// catalogsSQL is every catalog with a description the kind can use: a GraphQL
// schema for a graphql connection, any other for an api one.
const catalogsSQL = `SELECT c.id, c.display_name, c.version, SUM(s.operation_count),
		$2 <> '' AND BOOL_OR(position('//' || $2 IN lower(s.source_url)) > 0 OR position('//' || $2 IN lower(s.content)) > 0
			OR position('"host": "' || $2 || '"' IN lower(s.content)) > 0) AS fits
	FROM api_catalogs c JOIN api_catalog_specs s ON s.catalog_id = c.id AND (s.spec_format = 'graphql') = $1
	GROUP BY c.id ORDER BY fits DESC, lower(c.display_name), c.version, c.id`

func catalogChoices(ctx context.Context, db *sql.DB, graphQL bool, host string) ([]CatalogChoice, error) {
	out := []CatalogChoice{}
	if db == nil {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, catalogsSQL, graphQL, host)
	if err != nil {
		return nil, fmt.Errorf("reading the API catalogs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var c CatalogChoice
		if err := rows.Scan(&c.ID, &c.Name, &c.Version, &c.Operations, &c.Fits); err != nil {
			return nil, fmt.Errorf("reading the API catalogs: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the API catalogs: %w", err)
	}
	return out, nil
}

// catalogs handles GET /api/v1/admin/connection-instances/catalog-choices.
//
// @Summary      List the API catalogs a connection can use
// @Description  Returns every catalog with a description the kind can use, first those whose descriptions name the host of the address, then by name (#3476, #3477).
// @Tags         Connections
// @Produce      json
// @Param        kind     query  string  true   "Kind (api, graphql)"
// @Param        address  query  string  false  "Address of the connection as it is typed"
// @Success      200  {object}  CatalogChoices
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/catalog-choices [get]
func (h *handler) catalogs(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if kind != "api" && kind != "graphql" {
		httpjson.WriteError(w, http.StatusBadRequest, "Only an API and a GraphQL connection use an API catalog.")
		return
	}
	host := ""
	if u, err := url.Parse(r.URL.Query().Get("address")); err == nil {
		host = strings.ToLower(u.Hostname())
	}
	list, err := catalogChoices(r.Context(), h.cfg.DB, kind == "graphql", host)
	if err != nil {
		listanswer.Failed(w, r, "the API catalogs", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, CatalogChoices{Items: list})
}
