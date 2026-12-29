package graphql

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
)

func TestSearchOperationsRanksAcrossEveryConnection(t *testing.T) {
	u := newUpstream(t)
	tk := newToolkit(t, u, "namespaced", nil)
	if err := tk.AddConnection("second", map[string]any{"endpoint_url": u.server.URL}); err != nil {
		t.Fatalf("add: %v", err)
	}
	if err := tk.SetSchema(context.Background(), "second", fixtureSDL(t, "flat")); err != nil {
		t.Fatalf("schema: %v", err)
	}

	got := tk.SearchOperations(context.Background(), "dataset", nil, 10)

	if len(got) == 0 {
		t.Fatal("nothing was federated")
	}
	seen := map[string]bool{}
	for _, r := range got {
		seen[r.Connection] = true
		if r.Score <= 0 {
			t.Errorf("%s carries no relevance signal", r.Operation.ID)
		}
	}
	if !seen["second"] {
		t.Errorf("the second connection was not searched: %+v", got)
	}
}

func TestSearchOperationsIsScopedByTheRoutePolicy(t *testing.T) {
	u := newUpstream(t)
	tk := newToolkit(t, u, "namespaced", nil)
	tk.SetRoutePolicy(denyPolicy{deny: func(method, _ string) bool { return method == "MUTATION" }})

	for _, r := range tk.SearchOperations(context.Background(), "sales order", nil, 10) {
		if r.Operation.Kind == "MUTATION" {
			t.Errorf("%s reached a federated search for a persona that cannot run it", r.Operation.ID)
		}
	}
}

func TestSearchOperationsOnAnEmptyQueryOrNoVisibleOperations(t *testing.T) {
	u := newUpstream(t)
	tk := newToolkit(t, u, "namespaced", nil)
	if got := tk.SearchOperations(context.Background(), "   ", nil, 10); got != nil {
		t.Errorf("an empty query returned %+v", got)
	}
	tk.SetRoutePolicy(denyPolicy{deny: func(string, string) bool { return true }})
	if got := tk.SearchOperations(context.Background(), "product", nil, 10); got != nil {
		t.Errorf("a persona that can run nothing got %+v", got)
	}
}

func TestSearchOperationsUsesTheSemanticPathWhenIndexed(t *testing.T) {
	u := newUpstream(t)
	tk := newToolkit(t, u, "namespaced", nil)
	indexed(t, tk)
	queryVec, err := wordEmbedder{dim: 32}.Embed(context.Background(), "purchase requisition")
	if err != nil {
		t.Fatal(err)
	}
	got := tk.SearchOperations(context.Background(), "purchase requisition", queryVec, 3)
	if len(got) == 0 || len(got) > 3 {
		t.Fatalf("results = %d; want a bounded, non-empty intent match", len(got))
	}
}

func TestSearchOperationsAppliesADefaultLimit(t *testing.T) {
	u := newUpstream(t)
	tk := newToolkit(t, u, "namespaced", nil)
	if got := tk.SearchOperations(context.Background(), "query", nil, 0); len(got) == 0 {
		t.Error("a zero limit returned nothing")
	}
}

// A search embeds nothing itself: it ranks with the vector it was given, in
// one order however often it is asked (#3684).
func TestSearchOperationsUsesTheGivenVectorInAFixedOrder(t *testing.T) {
	u := newUpstream(t)
	tk := newToolkit(t, u, "namespaced", nil)
	for _, name := range []string{"zebra", "alpha", "middle"} {
		if err := tk.AddConnection(name, map[string]any{"endpoint_url": u.server.URL}); err != nil {
			t.Fatalf("add: %v", err)
		}
		if err := tk.SetSchema(context.Background(), name, fixtureSDL(t, "flat")); err != nil {
			t.Fatalf("schema: %v", err)
		}
	}
	indexed(t, tk)
	vec, err := wordEmbedder{dim: 32}.Embed(context.Background(), "purchase requisition")
	if err != nil {
		t.Fatal(err)
	}
	tk.SetEmbeddingProvider(wordEmbedder{dim: 32, err: errors.New("the search embedded the query again")})
	first := tk.SearchOperations(context.Background(), "purchase requisition", vec, 3)
	if len(first) == 0 {
		t.Fatal("nothing was ranked by meaning")
	}
	var order []string
	for _, r := range first {
		if len(order) == 0 || order[len(order)-1] != r.Connection {
			order = append(order, r.Connection)
		}
	}
	if !slices.IsSorted(order) {
		t.Errorf("connections were read in the order %v", order)
	}
	for range 10 {
		if again := tk.SearchOperations(context.Background(), "purchase requisition", vec, 3); !reflect.DeepEqual(first, again) {
			t.Fatal("two equal searches differ")
		}
	}
}
