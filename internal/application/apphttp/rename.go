package apphttp

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
)

// mountRename mounts the rename preview (#2875).
func (h *handler) mountRename(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	if h.cfg.Renamer == nil {
		return
	}
	mux.Handle("GET "+Prefix+"/{app}/rename", wrap(http.HandlerFunc(h.renamePreview)))
}

// renamePreview says what renaming an application changes.
//
// @Summary      Preview renaming an application
// @Description  What renaming the application to the name in to changes (#2875): its own address before and after, and one sentence for each thing that moves with the name (the old address stops at once and can then be taken, the endpoint its front page serves, site releases whose _application file names it, its sign-in's redirect address, people signed in on the old address) and for what stays as it was (bundles exported before, text that mentions the name). problem says why the rename would be refused, and waits_on_person whether this caller's rename waits on a person. For the owner and administrators.
// @Param        app  path   string  true  "Application name or id"
// @Param        to   query  string  true  "The name asked for"
// @Success      200  {object}  apprename.Preview
// @Tags         Applications
// @Produce      json
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/applications/{app}/rename [get]
func (h *handler) renamePreview(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	p, err := h.cfg.Renamer.Preview(r.Context(), actor, r.PathValue(pathApp), r.URL.Query().Get("to"))
	h.answer(w, p, err)
}

// rename renames ref and returns the application's id, which the rest of the
// update names it by. A person in the portal renames at once; a request an
// agent made through the platform's own API waits on a person when the
// application has an environment only people release into.
func (h *handler) rename(r *http.Request, actor application.Actor, ref, to string) (string, error) {
	if h.cfg.Renamer == nil {
		return "", &appsvc.RefusedError{Msg: "this deployment cannot rename an application"}
	}
	done, err := h.cfg.Renamer.Rename(r.Context(), actor, ref, to, "")
	if err != nil {
		return "", err //nolint:wrapcheck // answered by status
	}
	return done.Application.ID, nil
}
