// Package portalsearch bridges the portal's GET /search endpoint to the
// unified knowledge router.
package portalsearch

import (
	"context"
	"fmt"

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
		Caller:     knowledge.Caller{UserID: q.Caller.UserID, Email: q.Caller.Email, Persona: q.Caller.Persona},
		Limit:      q.Limit,
		Attributes: knowledge.AttributeFilter{Address: q.Attributes},
	})
	if err != nil {
		return portal.SearchResult{}, fmt.Errorf("knowledge search: %w", err)
	}
	out := portal.SearchResult{Ranking: res.Ranking, UnknownSources: res.UnknownSources}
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
