package tablesapi

import (
	"context"
	"log/slog"
	"net/http"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

const connectionsPath = "/api/v1/admin/tables/reconcile/connections"

// comparedAtOnce is how many connections are compared at a time.
const comparedAtOnce = 4

// ConnectionFindings is a connection that holds tables, with how much its
// tables and the list differ.
type ConnectionFindings struct {
	Name string `json:"name" example:"warehouse"`
	// Leftover are tables that are not in the list, Missing entries without a
	// table, and Elsewhere tables that read from another place.
	Leftover  int `json:"leftover" example:"5"`
	Missing   int `json:"missing" example:"2"`
	Elsewhere int `json:"elsewhere" example:"1"`
	Findings  int `json:"findings" example:"8"`
	// Failed is a connection that did not answer, so nothing is known of it.
	Failed bool `json:"failed"`
}

// ConnectionList is the connections that hold tables.
type ConnectionList struct {
	Connections []ConnectionFindings `json:"connections"`
}

// connections handles GET /api/v1/admin/tables/reconcile/connections.
//
// @Summary      List the connections that hold tables with what a reconcile finds
// @Description  Every connection with a catalog and a schema for tables, by name, and the number of findings of each (#3431). A connection that did not answer has failed set.
// @Tags         Tables
// @Produce      json
// @Success      200  {object}  ConnectionList
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/tables/reconcile/connections [get]
func (h *handler) connections(w http.ResponseWriter, r *http.Request) {
	names := h.cfg.Connections()
	out := ConnectionList{Connections: make([]ConnectionFindings, len(names))}
	var g errgroup.Group
	g.SetLimit(comparedAtOnce)
	for i, name := range names {
		g.Go(func() error {
			out.Connections[i] = h.findings(r.Context(), name)
			return nil
		})
	}
	_ = g.Wait()
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (h *handler) findings(ctx context.Context, name string) ConnectionFindings {
	got, err := h.cfg.Reconciler.Reconcile(ctx, name)
	if err != nil {
		slog.WarnContext(ctx, "scratch tables: comparing a connection failed", "error", logsan.SanitizeForLog(err.Error()))
		return ConnectionFindings{Name: name, Failed: true}
	}
	return ConnectionFindings{
		Name: name, Leftover: len(got.Orphans), Missing: len(got.Missing), Elsewhere: len(got.Drifted),
		Findings: len(got.Orphans) + len(got.Missing) + len(got.Drifted),
	}
}
