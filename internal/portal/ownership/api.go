package ownership

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// Request gives items to someone else.
type Request struct {
	IDs []string `json:"ids" validate:"required"`
	// Email is the new owner, someone who has signed in at least once.
	Email string `json:"email" example:"lena@example.com" validate:"required"`
	// KeepAccess leaves the present owner able to open the items; it is yes
	// when left out.
	KeepAccess *bool `json:"keep_access,omitempty"`
}

func (in Request) keeps() bool { return in.KeepAccess == nil || *in.KeepAccess }

// Answer is what became of each item.
type Answer struct {
	bulkroute.Result
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// Recorder writes an administrator's change to the audit log.
type Recorder interface {
	Record(ctx context.Context, by, tool string, params map[string]any, changeErr error)
}

// Admin is what the routes work with.
type Admin struct {
	Service *Service
	Author  func(*http.Request) string
	Trail   Recorder
}

// Register mounts the routes behind wrap, the admin API's authentication.
func Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, a Admin) {
	a.Service.Register(undo.Behind(wrap))
	mux.Handle("POST /api/v1/admin/assets/owner", wrap(http.HandlerFunc(a.assets)))
	mux.Handle("POST /api/v1/admin/collections/owner", wrap(http.HandlerFunc(a.collections)))
}

// assets handles POST /api/v1/admin/assets/owner.
//
// @Summary      Change the owner of assets
// @Description  Gives up to 500 assets to someone else (#3449). The new owner is a person who has signed in at least once and is not external. The present owner can still open them unless keep_access is false; one who has left, or is an API key, is not kept. applied and skipped say what became of each. undo.id takes the change back for ten minutes. Administrators only; the change is in the audit log.
// @Tags         Assets
// @Accept       json
// @Produce      json
// @Param        body  body  Request  true  "The assets and their new owner"
// @Success      200  {object}  Answer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/assets/owner [post]
func (a Admin) assets(w http.ResponseWriter, r *http.Request) { a.change(w, r, Asset) }

// collections handles POST /api/v1/admin/collections/owner.
//
// @Summary      Change the owner of collections
// @Description  As for assets (#3450). The new owner may view every asset inside; the assets keep their own owners.
// @Tags         Collections
// @Accept       json
// @Produce      json
// @Param        body  body  Request  true  "The collections and their new owner"
// @Success      200  {object}  Answer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/collections/owner [post]
func (a Admin) collections(w http.ResponseWriter, r *http.Request) { a.change(w, r, Collection) }

func (a Admin) change(w http.ResponseWriter, r *http.Request, kind Kind) {
	var in Request
	if err := httpjson.DecodeBody(w, r, &in, httpjson.MaxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(in.IDs) == 0 || len(in.IDs) > bulkroute.MaxItems {
		httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("ids names from 1 to %d items", bulkroute.MaxItems))
		return
	}
	to, err := a.Service.Find(r.Context(), in.Email)
	if errors.Is(err, ErrNobody) {
		httpjson.WriteError(w, http.StatusBadRequest, ErrNobody.Error())
		return
	}
	by := a.Author(r)
	var out Answer
	if err == nil {
		out.Result, out.Undo, err = a.Service.Change(r.Context(), kind, in, to, by)
		a.Trail.Record(r.Context(), by, "change_"+string(kind)+"_owner", map[string]any{
			"to": to.Email, "keep_access": in.keeps(), "changed": out.Applied, "not_changed": len(out.Skipped),
		}, err)
	}
	if err != nil {
		reqlog.Failed(r, "changing owners failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "not every owner was changed; look at the list again")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}
