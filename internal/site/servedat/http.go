package servedat

import (
	"context"
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Files reads one Resources file.
type Files interface {
	Get(ctx context.Context, id string) (*resource.Resource, error)
}

// Handler serves a file's addresses.
type Handler struct {
	Files  Files
	Finder interface {
		Of(ctx context.Context, claims *resource.Claims, res *resource.Resource) (*Places, error)
	}
	// Claims is the caller, as the Resources API reads them.
	Claims func(r *http.Request) (*resource.Claims, error)
}

// Register mounts the route beside the Resources API's own.
func (h Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/resources/{id}/site-addresses", h.addresses)
}

// addresses handles GET /api/v1/resources/{id}/site-addresses.
//
// @Summary      Where a file answers on sites
// @Description  The address the file answers at on each site environment whose mounted folder holds it (#3568), for the environments the caller can open; others is true when one they cannot open serves it too, and it is not named. The file answers at the name it was given as well. For whoever can read the file.
// @Tags         Resources
// @Produce      json
// @Param        id   path      string  true  "Resource id"
// @Success      200  {object}  servedat.Places
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources/{id}/site-addresses [get]
func (h Handler) addresses(w http.ResponseWriter, r *http.Request) {
	claims, err := h.Claims(r)
	if errors.Is(err, resource.ErrForbidden) {
		httpjson.WriteError(w, http.StatusForbidden, "you do not have permission to do this")
		return
	}
	if err != nil || claims == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	res, err := h.Files.Get(r.Context(), r.PathValue("id"))
	if err != nil && !resource.IsNotFound(err) {
		failed(w, r, err)
		return
	}
	// One answer for a file that is not there and one they may not read.
	if err != nil || res == nil || !resource.CanAccessResource(*claims, res) {
		httpjson.WriteError(w, http.StatusNotFound, "resource not found")
		return
	}
	out, err := h.Finder.Of(r.Context(), claims, res)
	if err != nil {
		failed(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = wirejson.Encode(w, out)
}

func failed(w http.ResponseWriter, r *http.Request, err error) {
	reqlog.Failed(r, "sites: a file's site addresses could not be read", err)
	httpjson.WriteError(w, http.StatusInternalServerError, "the file's addresses on sites could not be read; try again")
}
