package foldermove

import (
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Handler serves the folder move of the Resources page.
type Handler struct {
	Mover  Mover
	Claims resource.ClaimsExtractor
}

// folderMoveRequest names a folder in one library and where it is going.
//
// The library is on the request rather than derived from the folder, because a
// path is only unique inside one.
type folderMoveRequest struct {
	Scope   resource.Scope `json:"scope" example:"user"`
	ScopeID string         `json:"scope_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	From    string         `json:"from" example:"drafts/brand-guide"`
	To      string         `json:"to" example:"drafts/brand-guide"`
	// ToScope and ToScopeID are the library the folder moves to; omitted, it
	// stays in its own.
	ToScope   resource.Scope `json:"to_scope,omitempty" example:"persona"`
	ToScopeID string         `json:"to_scope_id,omitempty" example:"marketing"`
	// DryRun answers what the move would do and moves nothing.
	DryRun bool `json:"dry_run,omitempty"`
	// Confirm is the confirm value of the answer or the refusal that named the
	// sites serving the folder.
	Confirm string `json:"confirm,omitempty"`
}

// refusedMove is a refused move: why, and the plan it was refused on where
// there is one.
type refusedMove struct {
	Error string  `json:"error"`
	Plan  *Answer `json:"plan,omitempty"`
	// TooLarge comes with the refusal of a folder with more files than one
	// move carries: what can be moved instead.
	TooLarge *TooLarge `json:"too_large,omitempty"`
}

// Register mounts the route.
func (h Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/resources/folders/move", h.move)
}

// move handles POST /api/v1/resources/folders/move.
//
// @Summary      Move or rename a folder
// @Description  Moves a folder and everything in it, empty folders included, to another path or another library, in a single transaction. Every file keeps its id, versions and references, and its previous URI keeps answering for people who may read the file where it now is. dry_run answers the number of files and their size, the names already taken, the sites that serve the folder and who can open the files before and after, and moves nothing. One name taken refuses the whole move. A folder a site serves is refused until the call passes back the confirm value of the plan. One move carries up to 20,000 files: a folder with more is refused, for a dry run too, with too_large, which names up to 20 of the folders directly in it with their number of files, counts the files that are in none of them and says how many one call moves by naming them (#3730). The caller must be able to change every file in the folder and to write where it goes.
// @Tags         Resources
// @Accept       json
// @Produce      json
// @Param        body body  foldermove.folderMoveRequest  true  "The folder and where it goes"
// @Success      200  {object}  foldermove.Answer
// @Failure      400  {object}  foldermove.refusedMove
// @Failure      401  {object}  foldermove.refusedMove
// @Failure      403  {object}  foldermove.refusedMove
// @Failure      404  {object}  foldermove.refusedMove
// @Failure      409  {object}  foldermove.refusedMove
// @Failure      500  {object}  foldermove.refusedMove
// @Failure      503  {object}  foldermove.refusedMove
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources/folders/move [post]
func (h Handler) move(w http.ResponseWriter, r *http.Request) {
	claims, ok := resource.Authenticate(w, r, h.Claims)
	if !ok {
		return
	}
	var req folderMoveRequest
	if err := httpjson.DecodeBody(w, r, &req, httpjson.MaxBody); err != nil {
		httpjson.WriteJSON(w, http.StatusBadRequest, refusedMove{Error: "invalid request body"})
		return
	}
	from := resource.ScopeFilter{Scope: req.Scope, ScopeID: req.ScopeID}
	to := from
	if req.ToScope != "" || req.ToScopeID != "" {
		to = resource.ScopeFilter{Scope: req.ToScope, ScopeID: req.ToScopeID}
	}
	out, err := h.Mover.Move(r.Context(), claims, Request{
		From: Place{Library: from, Path: req.From}, To: Place{Library: to, Path: req.To},
		DryRun: req.DryRun, Confirm: req.Confirm,
	})
	if err != nil {
		writeRefusal(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// writeRefusal answers a refusal with its own status and words, and a failure
// with neither.
func writeRefusal(w http.ResponseWriter, r *http.Request, err error) {
	if refused, ok := errors.AsType[*RefusedError](err); ok {
		httpjson.WriteJSON(w, refused.Status, refusedMove{Error: refused.Error(), Plan: refused.Plan, TooLarge: refused.TooLarge})
		return
	}
	reqlog.Failed(r, "resource folder move failed", err)
	httpjson.WriteJSON(w, http.StatusInternalServerError, refusedMove{Error: "the folder could not be moved"})
}
