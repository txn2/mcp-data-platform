package portalsearch

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/persona"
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

// failing is a source that does not answer.
type failing struct{ stubProvider }

func (failing) Search(context.Context, knowledge.Query) ([]knowledge.Hit, error) {
	return nil, errors.New("down")
}

// The sources that did not answer are named to somebody who uses them, and to
// nobody else (#3699).
func TestPortalSearchAdapter_NamesWhatDidNotAnswer(t *testing.T) {
	router := knowledge.NewRouter(nil, nil,
		failing{stubProvider{name: "memory"}}, failing{stubProvider{name: "scripts"}}, failing{stubProvider{name: "resources"}}, stubProvider{name: "assets"},
	)
	off := false
	limited := persona.FullPortalAccess()
	limited.Memory = &off
	for _, c := range []struct {
		access persona.PortalAccess
		want   []string
	}{
		{persona.FullPortalAccess(), []string{"memory", "scripts", "resources"}},
		{limited, []string{"scripts", "resources"}},
	} {
		res, err := Adapter{Router: router}.Search(portalperm.WithAccess(context.Background(), c.access), portal.SearchQuery{Intent: "orders"})
		if err != nil {
			t.Fatalf("Search: %v", err)
		}
		if !slices.Equal(res.Failed, c.want) {
			t.Errorf("failed = %v, want %v", res.Failed, c.want)
		}
	}
}

// asking records the query a source was asked.
type asking struct {
	stubProvider
	got *knowledge.Query
}

func (a asking) Search(_ context.Context, q knowledge.Query) ([]knowledge.Hit, error) {
	*a.got = q
	return nil, nil
}

func TestPortalSearchAdapter_AsksAsAPersonWithTheirAuthority(t *testing.T) {
	var got knowledge.Query
	router := knowledge.NewRouter(nil, nil, asking{stubProvider{name: "assets"}, &got})
	_, err := Adapter{Router: router}.Search(context.Background(), portal.SearchQuery{
		Intent: "orders", ByWords: true, Caller: portal.SearchCaller{Email: "a@example.com", Roles: []string{"staff"}, Admin: true},
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if !got.ByWords || !got.Person || !got.Caller.IsAdmin || !slices.Equal(got.Caller.Roles, []string{"staff"}) {
		t.Errorf("asked %+v", got)
	}
}
