package resource

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// folderRequest names one folder in one library.
type folderRequest struct {
	Scope   Scope  `json:"scope" example:"user"`
	ScopeID string `json:"scope_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Path    string `json:"path" example:"data/weekly"`
}

// readFolderRequest decodes a folder request, answering 400 on a bad body.
func readFolderRequest(w http.ResponseWriter, r *http.Request) (NewFolder, bool) {
	var req folderRequest
	if err := httpjson.DecodeBody(w, r, &req, httpjson.MaxBody); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return NewFolder{}, false
	}
	return NewFolder{Library: ScopeFilter{Scope: req.Scope, ScopeID: req.ScopeID}, Path: req.Path}, true
}

// handleFolderCreate handles POST /api/v1/resources/folders.
//
// @Summary      Create a folder
// @Description  Records an empty folder, and any ancestor it lacks, in one library. The folder stays until it is deleted, whether or not anything is filed in it. Requires the authority to add files to the library.
// @Tags         Resources
// @Accept       json
// @Produce      json
// @Param        body body  resource.folderRequest  true  "The library and the folder's path"
// @Success      201  {object}  resource.folderRequest
// @Failure      400  {object}  resource.errorResponse
// @Failure      401  {object}  resource.errorResponse
// @Failure      403  {object}  resource.errorResponse
// @Failure      409  {object}  resource.errorResponse
// @Failure      503  {object}  resource.errorResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources/folders [post]
func (h *Handler) handleFolderCreate(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	f, ok := readFolderRequest(w, r)
	if !ok {
		return
	}
	if err := CreateFolder(r.Context(), h.deps, claims, f); err != nil {
		writeFolderError(w, err, "creating folder")
		return
	}
	writeJSON(w, http.StatusCreated, folderRequest{Scope: f.Library.Scope, ScopeID: f.Library.ScopeID, Path: f.Path})
}

// handleFolderDelete handles DELETE /api/v1/resources/folders.
//
// @Summary      Delete an empty folder
// @Description  Removes a folder and the folders beneath it. Refused with 409 while any resource is filed at or beneath it: each file is deleted through its own route first, which removes its stored object and its versions.
// @Tags         Resources
// @Accept       json
// @Param        body body  resource.folderRequest  true  "The library and the folder's path"
// @Success      204
// @Failure      400  {object}  resource.errorResponse
// @Failure      401  {object}  resource.errorResponse
// @Failure      403  {object}  resource.errorResponse
// @Failure      404  {object}  resource.errorResponse
// @Failure      409  {object}  resource.errorResponse
// @Failure      503  {object}  resource.errorResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources/folders [delete]
func (h *Handler) handleFolderDelete(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	f, ok := readFolderRequest(w, r)
	if !ok {
		return
	}
	if err := DeleteFolder(r.Context(), h.deps, claims, f); err != nil {
		writeFolderError(w, err, "deleting folder")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeFolderError maps a refused folder create or delete onto the status that
// says why.
func writeFolderError(w http.ResponseWriter, err error, what string) {
	switch {
	case IsInvalidScope(err), IsInvalidPath(err):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrMoveForbidden):
		writeError(w, http.StatusForbidden, "you may not change folders in that library")
	case errors.Is(err, ErrFolderEmpty):
		writeError(w, http.StatusNotFound, "no folder at that path")
	case errors.Is(err, ErrFolderExists):
		writeError(w, http.StatusConflict, "a folder already exists at that path")
	case errors.Is(err, ErrFolderNotEmpty):
		writeError(w, http.StatusConflict, "the folder still holds files; delete or move them first")
	case errors.Is(err, ErrFoldersUnsupported):
		writeError(w, http.StatusServiceUnavailable, err.Error())
	default:
		slog.Error("resource folder write failed", msgError, logsan.SanitizeForLog(err.Error()))
		writeError(w, http.StatusInternalServerError, what)
	}
}

// peopleResponse is every person's library an administrator can browse.
type peopleResponse struct {
	People []Person `json:"people"`
}

// handlePeople handles GET /api/v1/resources/people.
//
// @Summary      List people's libraries
// @Description  Every person's library that holds a resource or a folder, with the address it belongs to and how many resources it holds. It is the People folder a platform administrator's Resources tree shows; anyone else is refused.
// @Tags         Resources
// @Produce      json
// @Success      200  {object}  resource.peopleResponse
// @Failure      401  {object}  resource.errorResponse
// @Failure      403  {object}  resource.errorResponse
// @Failure      500  {object}  resource.errorResponse
// @Failure      503  {object}  resource.errorResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources/people [get]
func (h *Handler) handlePeople(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if !isPlatformAdmin(*claims) {
		writeError(w, http.StatusForbidden, "only a platform administrator can browse other people's resources")
		return
	}
	if h.deps.People == nil {
		writeError(w, http.StatusServiceUnavailable, "this deployment cannot list people's resources")
		return
	}
	people, err := h.deps.People.People(r.Context())
	if err != nil {
		slog.Error("resource people list failed", msgError, err)
		writeError(w, http.StatusInternalServerError, "listing people")
		return
	}
	writeJSON(w, http.StatusOK, peopleResponse{People: people})
}
