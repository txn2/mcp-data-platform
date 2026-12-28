package portalsearch

import (
	"context"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// stubProvider is a knowledge.Provider that returns canned hits, so the adapter
// can be exercised against a real *knowledge.Router without external stores.
type stubProvider struct {
	name string
	hits []knowledge.Hit
}

func (s stubProvider) Name() string         { return s.name }
func (stubProvider) Scope() knowledge.Scope { return knowledge.ScopeShared }
func (s stubProvider) Search(context.Context, knowledge.Query) ([]knowledge.Hit, error) {
	return s.hits, nil
}

func TestPortalSearchAdapter_MapsRequestAndResponse(t *testing.T) {
	router := knowledge.NewRouter(nil, nil,
		stubProvider{name: "catalog", hits: []knowledge.Hit{
			{Text: "daily_sales", Source: "catalog", Ref: "mcp:dataset:(trino,acme,sales.daily_sales)", Score: 0.9, Names: []string{"daily_sales"}, EntityURNs: []string{"mcp:dataset:(trino,acme,sales.daily_sales)"}, Dimension: "knowledge"},
		}},
		stubProvider{name: "memory", hits: []knowledge.Hit{
			{Text: "prefers UTC", Source: "memory", Ref: "mem1", Score: 0.5, Status: "active"},
		}},
	)
	adapter := Adapter{Router: router}

	res, err := adapter.Search(context.Background(), portal.SearchQuery{
		Intent: "sales",
		Caller: portal.SearchCaller{Email: "a@example.com", Persona: "analyst"},
		Limit:  10,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if res.Ranking != "lexical" {
		t.Errorf("ranking = %q, want lexical (nil embedder)", res.Ranking)
	}
	if len(res.Groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(res.Groups))
	}
	// Find the catalog group and verify the hit fields survive the mapping.
	var found bool
	for _, g := range res.Groups {
		if g.Source != "catalog" {
			continue
		}
		found = true
		if len(g.Hits) != 1 {
			t.Fatalf("catalog hits = %d, want 1", len(g.Hits))
		}
		// Score is normalized/fused by the router, so assert it carried a value
		// rather than the raw provider score.
		h := g.Hits[0]
		if h.Text != "daily_sales" || h.Ref != "mcp:dataset:(trino,acme,sales.daily_sales)" || h.Score <= 0 ||
			h.Dimension != "knowledge" || len(h.EntityURNs) != 1 {
			t.Errorf("hit not mapped faithfully: %+v", h)
		}
		if h.Match != knowledge.MatchNamePart && h.Match != knowledge.MatchName || h.Rank != 1 {
			t.Errorf("match %q and rank %d, want the table named for the word first", h.Match, h.Rank)
		}
	}
	if !found {
		t.Error("catalog group missing")
	}
	if len(res.Coverage) == 0 {
		t.Error("coverage should be populated")
	}
}

func TestPortalSearchAdapter_PropagatesError(t *testing.T) {
	// A router with a single failing provider returns an error (all providers
	// failed), which the adapter surfaces unchanged.
	router := knowledge.NewRouter(nil, nil, errProvider{})
	adapter := Adapter{Router: router}
	if _, err := adapter.Search(context.Background(), portal.SearchQuery{Intent: "x"}); err == nil {
		t.Fatal("expected error when all providers fail")
	}
}

type errProvider struct{}

func (errProvider) Name() string           { return "boom" }
func (errProvider) Scope() knowledge.Scope { return knowledge.ScopeShared }
func (errProvider) Search(context.Context, knowledge.Query) ([]knowledge.Hit, error) {
	return nil, context.DeadlineExceeded
}
