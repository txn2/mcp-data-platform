// Package portalsearch bridges the portal's GET /search endpoint to the
// unified knowledge router.
package portalsearch

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/namesearch"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// Adapter bridges the portal's GET /search endpoint to the unified
// knowledge router. It lives under internal/httpserver (not pkg/portal) because pkg/knowledge
// already imports pkg/portal for the asset and knowledge-page stores; the
// adapter maps the portal-local search types to and from the knowledge types so
// neither package needs to import the other.
type Adapter struct {
	Router *knowledge.Router
}

// Search forwards a portal search to the knowledge router, mapping the request
// and response across the two type sets. No ranking or scope logic is added: the
// router owns identity scoping, fusion, and allocation.
func (a Adapter) Search(ctx context.Context, q portal.SearchQuery) (portal.SearchResult, error) {
	res, err := a.Router.Search(ctx, knowledge.Query{
		Intent:     q.Intent,
		EntityURNs: q.EntityURNs,
		Status:     q.Status,
		Sources:    q.Sources,
		Caller: knowledge.Caller{
			UserID: q.Caller.UserID, Email: q.Caller.Email, Persona: q.Caller.Persona, Roles: q.Caller.Roles, IsAdmin: q.Caller.Admin,
		},
		Limit:      q.Limit,
		Attributes: knowledge.AttributeFilter{Address: q.Attributes},
		ByWords:    q.ByWords,
		Person:     true,
	})
	if err != nil {
		return portal.SearchResult{}, fmt.Errorf("knowledge search: %w", err)
	}
	out := portal.SearchResult{Ranking: res.Ranking, UnknownSources: res.UnknownSources, Failed: named(ctx, res.Failed), NoMeaning: res.NoMeaning}
	for _, g := range res.Groups {
		hits := make([]portal.SearchHit, 0, len(g.Hits))
		for _, hit := range g.Hits {
			hits = append(hits, portal.SearchHit{
				Text:       hit.Text,
				Source:     hit.Source,
				Ref:        hit.Ref,
				Score:      hit.Score,
				Match:      hit.Match,
				Rank:       hit.Rank,
				Status:     hit.Status,
				EntityURNs: hit.EntityURNs,
				Dimension:  hit.Dimension,
				Matched:    hit.Matched,
				PortalURL:  hit.PortalURL,
			})
		}
		out.Groups = append(out.Groups, portal.SearchGroup{Source: g.Source, Hits: hits})
	}
	for _, c := range res.Coverage {
		out.Coverage = append(out.Coverage, portal.SearchCoverage{
			Source: c.Source, Matched: c.Matched, Shown: c.Shown,
			MatchedCapped: c.MatchedCapped, Withheld: c.Withheld,
		})
	}
	// The notice is rendered here, from the knowledge package, so the portal and the
	// MCP search tool explain a persona-withheld result with identical copy.
	out.WithheldNotice = knowledge.WithheldNotice(res.Coverage, q.Caller.Persona)
	return out, nil
}

// lists is the portal route of what a source answers, for the sources an area
// of the portal governs. A source that is not here is everyone's.
var lists = map[string]string{
	knowledge.SourceAssets:         "/api/v1/portal/assets",
	namesearch.Collections:         "/api/v1/portal/collections",
	knowledge.SourceKnowledgePages: "/api/v1/portal/knowledge-pages",
	knowledge.SourceCatalog:        "/api/v1/portal/catalog",
	knowledge.SourceGovernance:     "/api/v1/portal/catalog",
	knowledge.SourcePrompts:        "/api/v1/portal/prompts",
	knowledge.SourceScripts:        "/api/v1/portal/scripts",
	namesearch.Applications:        "/api/v1/portal/applications",
	namesearch.Sites:               "/api/v1/portal/sites",
	namesearch.Projects:            "/api/v1/portal/projects",
	knowledge.SourceWork:           "/api/v1/portal/projects",
	knowledge.SourceMemory:         "/api/v1/portal/memory",
	knowledge.SourceInsights:       "/api/v1/portal/knowledge",
	knowledge.SourceFeedback:       portalperm.ThreadsRoute,
	knowledge.SourceEndpoints:      "/api/v1/apis",
}

// named is the sources that did not answer and that the caller may use: one of
// an area their persona does not open is not said to be missing (#3699).
func named(ctx context.Context, failed []string) []string {
	return slices.DeleteFunc(slices.Clone(failed), func(source string) bool {
		list, governed := lists[source]
		return governed && !portalperm.Admits(ctx, http.MethodGet, list)
	})
}
