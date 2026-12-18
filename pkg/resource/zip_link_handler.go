package resource

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/zipout"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// The portal's Download and Copy link for several selected files (#3089): one
// link to a zip of the selected files and of everything beneath the selected
// folders, holding only what the caller could download one at a time.

// maxZipFiles is the most files selected one by one a zip holds, as the zip
// link's minter holds it. A selected folder adds every file beneath it at any
// count, bounded by bytes when the link is minted (#3153).
const maxZipFiles = 1000

// zipLinkBody is a POST /api/v1/resources/zip-links request.
type zipLinkBody struct {
	// Scope, ScopeID and Path are the folder in view, which names the zip and
	// which the selected folders are in.
	Scope   string `json:"scope" example:"user"`
	ScopeID string `json:"scope_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Path    string `json:"path" example:"exports/2026-q3"`
	// IDs are the selected files.
	IDs []string `json:"ids"`
	// Folders are the selected folders, as paths in the library in view;
	// each is taken with everything beneath it.
	Folders []string `json:"folders"`
	Expires string   `json:"expires,omitempty" example:"single_download"`
}

// zipLeftOut is a selected file the zip does not hold.
type zipLeftOut struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// zipLinkResponse is a minted zip link.
type zipLinkResponse struct {
	URL       string       `json:"url" example:"https://data.example.com/api/v1/resources/zips/AQ...Q/2026-q3.zip"`
	Expires   string       `json:"expires" example:"single_download"`
	ExpiresAt time.Time    `json:"expires_at"`
	Name      string       `json:"name" example:"2026-q3.zip"`
	Files     int          `json:"files" example:"6"`
	LeftOut   []zipLeftOut `json:"left_out"`
}

// maxZipBody bounds a zip link request: 1,000 ids and folder paths fit well
// inside it.
const maxZipBody = 256 << 10

// msgNotDownloadable is why a selected file is left out of a zip; it says
// nothing about whether the file exists.
const msgNotDownloadable = "you cannot download this file"

// handleZipLink handles POST /api/v1/resources/zip-links.
//
// @Summary      Get one download link to several files
// @Description  Returns one short-lived link anybody holding it can download a zip from with no sign-in (#3089): the selected files, up to 1,000, and every file beneath the selected folders, up to 100,000 (#3153). The files added up may be at most the zip limit in Admin > Settings > Resources (10 GiB by default); past it the refusal names their size and the limit. A file is in it only when the caller could get a download link to it alone; any other selected file is listed in left_out. The link holds the files and their content as they are now: a file added to a folder later is never in it. expires is single_download (the default), which ends after the first download or an hour, or 6h.
// @Tags         Resources
// @Accept       json
// @Produce      json
// @Param        body  body  resource.zipLinkBody  true  "The selection"
// @Success      200  {object}  resource.zipLinkResponse
// @Failure      400  {object}  resource.errorResponse
// @Failure      401  {object}  resource.errorResponse
// @Failure      503  {object}  resource.errorResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /resources/zip-links [post]
func (h *Handler) handleZipLink(w http.ResponseWriter, r *http.Request) {
	claims, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if h.deps.ZipLink == nil {
		writeError(w, http.StatusServiceUnavailable, "this deployment cannot give out download links")
		return
	}
	var body zipLinkBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxZipBody)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "the selection could not be read")
		return
	}
	scopes, _ := ListScopes(*claims, body.Scope, body.ScopeID)
	files, leftOut, refusal := h.zipSelection(r.Context(), *claims, scopes, body)
	if refusal != "" {
		writeError(w, http.StatusBadRequest, refusal)
		return
	}
	name := zipName(body.Path)
	whole := len(body.Folders) > 0
	url, expiresAt, err := h.deps.ZipLink(r.Context(), cmp.Or(claims.Sub, claims.Email), name, libraryInView(files, body.Scope, body.ScopeID), body.Path, files, whole, body.Expires)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	kind := body.Expires
	if kind == "" {
		kind = "single_download"
	}
	writeJSON(w, http.StatusOK, zipLinkResponse{URL: url, Expires: kind, ExpiresAt: expiresAt, Name: name, Files: len(files), LeftOut: leftOut})
}

// zipName is the zip's name for the folder in view.
func zipName(folder string) string {
	folder = strings.Trim(folder, "/")
	if folder == "" {
		return "files.zip"
	}
	return path.Base(folder) + ".zip"
}

// zipSelection is the files a selection holds that the caller may download,
// the selected files left out, or the refusal.
func (h *Handler) zipSelection(ctx context.Context, claims Claims, scopes []ScopeFilter, body zipLinkBody) ([]*Resource, []zipLeftOut, string) {
	if len(body.IDs) > maxZipFiles {
		return nil, nil, tooManyFiles(len(body.IDs))
	}
	seen := map[string]bool{}
	files, leftOut := h.selectedByID(ctx, claims, body.IDs, seen)
	for _, folder := range body.Folders {
		under, refusal := h.folderFiles(ctx, claims, scopes, folder)
		if refusal != "" {
			return nil, nil, refusal
		}
		for _, res := range under {
			if !seen[res.ID] {
				seen[res.ID] = true
				files = append(files, res)
			}
		}
	}
	if len(files) == 0 {
		return nil, nil, "none of the selected files can be downloaded"
	}
	return files, leftOut, ""
}

// selectedByID is the files ids name that the caller may download, each
// once, and the ids left out; seen records every id taken.
func (h *Handler) selectedByID(ctx context.Context, claims Claims, ids []string, seen map[string]bool) (files []*Resource, leftOut []zipLeftOut) {
	files = make([]*Resource, 0, len(ids))
	leftOut = []zipLeftOut{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		res, err := h.deps.Store.Get(ctx, id)
		if err != nil || res == nil || !CanAccessResource(claims, res) {
			leftOut = append(leftOut, zipLeftOut{ID: id, Reason: msgNotDownloadable})
			continue
		}
		files = append(files, res)
	}
	return files, leftOut
}

// libraryInView is the library the folder in view is in, which entry names
// are taken below: the one named, or, when the scope is named without an id
// (the caller's own of that kind, which may be several), the library of the
// first selected file of that kind.
func libraryInView(files []*Resource, scope, scopeID string) ScopeFilter {
	named := ScopeFilter{Scope: Scope(scope), ScopeID: scopeID}
	if scopeID != "" {
		return named
	}
	for _, f := range files {
		if f.Scope == named.Scope {
			return ScopeFilter{Scope: f.Scope, ScopeID: f.ScopeID}
		}
	}
	return named
}

// tooManyFiles refuses a selection of more files, picked one by one, than a
// zip holds.
func tooManyFiles(n int) string {
	return fmt.Sprintf("A download holds up to 1,000 files picked one by one. This selection has %d. Select fewer, or download their folder.", n)
}

// folderFiles is every file beneath a folder of the library in view the
// caller may download, or the refusal.
func (h *Handler) folderFiles(ctx context.Context, claims Claims, scopes []ScopeFilter, folder string) (files []*Resource, refusal string) {
	if len(scopes) == 0 {
		return nil, "you cannot read that library"
	}
	folder = strings.Trim(folder, "/")
	out := []*Resource{}
	for offset := 0; ; {
		page, total, err := h.deps.Store.List(ctx, Filter{Scopes: scopes, Path: folder, Limit: MaxListLimit, Offset: offset})
		if err != nil {
			slog.ErrorContext(ctx, "zip link: listing a folder failed", msgError, logsan.SanitizeForLog(err.Error()))
			return nil, "the folder could not be listed"
		}
		for i := range page {
			if CanAccessResource(claims, &page[i]) {
				out = append(out, &page[i])
			}
		}
		if len(out) > zipout.MaxFolderFiles {
			return nil, zipout.FolderTooLarge(folder, total)
		}
		offset += len(page)
		if len(page) == 0 || offset >= total {
			return out, ""
		}
	}
}
