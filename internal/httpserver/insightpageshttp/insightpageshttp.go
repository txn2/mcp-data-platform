// Package insightpageshttp serves the knowledge pages an insight could change
// (#3042) under /api/v1/admin/knowledge/insights/{id}/candidate-pages: what a
// reviewer reads in the portal beside the insight, and what an agent reads in
// an itemized bulk_review.
package insightpageshttp

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/pkg/admin"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	knowledge "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

const (
	path          = "/api/v1/admin/knowledge/insights/{id}/candidate-pages"
	knowledgeKind = "knowledge"
)

// Pages reads the pages one insight could change as the caller on ctx may
// read them: the knowledge toolkit. A nil review is no such insight.
type Pages interface {
	InsightPages(ctx context.Context, id string) (*knowledge.CandidateReview, error)
}

// Answer is the pages an insight could change, best first, and the part of
// each it would change. Both are [] when no page looks related.
type Answer struct {
	CandidatePages []knowledge.CandidatePage `json:"candidate_pages"`
	Sections       []knowledge.PageSection   `json:"sections"`
}

// Mount serves the route with the platform's knowledge toolkit, behind wrap,
// the admin API's authentication. A nil wrap (no admin API) or a platform with
// no knowledge toolkit mounts nothing.
func Mount(mux *http.ServeMux, p *platform.Platform, wrap func(http.Handler) http.Handler) {
	Register(mux, find(p.ToolkitRegistry()), wrap)
}

// find is the registered toolkit that reads an insight's pages, nil for none.
func find(reg *registry.Registry) Pages {
	if reg == nil {
		return nil
	}
	for _, tk := range reg.GetByKind(knowledgeKind) {
		if pages, ok := tk.(Pages); ok {
			return pages
		}
	}
	return nil
}

// Register mounts the route for pages behind wrap, nothing when either is nil.
func Register(mux *http.ServeMux, pages Pages, wrap func(http.Handler) http.Handler) {
	if pages == nil || wrap == nil {
		return
	}
	mux.Handle("GET "+path, wrap(serve(pages)))
}

// serve handles GET /api/v1/admin/knowledge/insights/{id}/candidate-pages.
//
// The page store narrows what it reads to the portal user on the context and
// reads every page for a request naming none, as the platform's own work does.
// The admin API names its caller under a key of its own, so the caller is
// named here before any page is read, and a request with no caller is refused.
//
// @Summary      List the pages an insight could change
// @Description  Returns up to three knowledge pages the insight is closest to, best first, each with its version, its size and the key of the section the insight would change, and those sections with their heading and text (#3042). Only pages the caller can read are listed. Both lists are empty when no page looks related or no embedding provider is configured.
// @Tags         Knowledge
// @Produce      json
// @Param        id  path  string  true  "Insight ID"
// @Success      200  {object}  Answer
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/knowledge/insights/{id}/candidate-pages [get]
func serve(pages Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := admin.GetUser(r.Context())
		if u == nil {
			httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		ctx := access.ContextWithUser(r.Context(), &access.User{UserID: u.UserID, Email: u.Email, Roles: u.Roles, FromCookie: u.FromCookie})
		review, err := pages.InsightPages(ctx, r.PathValue("id"))
		if err != nil {
			slog.DebugContext(ctx, "reading an insight's pages failed", "error", logsan.SanitizeForLog(err.Error())) // #nosec G706 -- sanitized
		}
		if err != nil || review == nil {
			httpjson.WriteError(w, http.StatusNotFound, "insight not found")
			return
		}
		answer := Answer{CandidatePages: []knowledge.CandidatePage{}, Sections: review.Sections}
		for _, found := range review.Pages { // one insight, so one entry
			answer.CandidatePages = append(answer.CandidatePages, found...)
		}
		httpjson.WriteJSON(w, http.StatusOK, answer)
	}
}
