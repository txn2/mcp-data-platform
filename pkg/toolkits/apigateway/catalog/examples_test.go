package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// An endpoint has no catalog entity of its own, so what a proven API call
// becomes is an example on the endpoint (#1321). The in-memory store is what a
// deployment running the gateway from file configuration alone gets.
func TestMemoryExampleStoreKeepsOnePerName(t *testing.T) {
	t.Parallel()

	store := NewMemoryExampleStore()
	ctx := context.Background()

	first, err := store.SaveExample(ctx, Example{
		Connection: "acme", OperationID: "listOrders", Name: "Listing open orders.",
		Method: "GET", Path: "/v1/orders",
	})
	if err != nil {
		t.Fatalf("SaveExample: %v", err)
	}

	// Promoting the same purpose twice refreshes the example rather than
	// accumulating near-duplicates the reader has to choose between.
	second, err := store.SaveExample(ctx, Example{
		Connection: "acme", OperationID: "listOrders", Name: "  Listing open orders.  ",
		Method: "GET", Path: "/v1/orders?status=open",
	})
	if err != nil {
		t.Fatalf("SaveExample: %v", err)
	}
	if first != second {
		t.Errorf("second save = %q, want the same example %q refreshed", second, first)
	}

	got, err := store.ListExamples(ctx, "acme", "listOrders")
	if err != nil {
		t.Fatalf("ListExamples: %v", err)
	}
	if len(got) != 1 || got[0].ID != first {
		t.Fatalf("examples = %+v", got)
	}
}

// An example whose values nobody chose to publish shows none, also one that an
// earlier release named by its request.
func TestAnExampleWithoutItsValuesShowsNone(t *testing.T) {
	t.Parallel()
	long := "/orders/" + strings.Repeat("7", 200)
	kept := json.RawMessage(`{"call":"c1"}`)
	for name, tc := range map[string]struct{ in, want Example }{
		"named by its request":          {Example{Name: "GET /orders/10482", Path: "/orders/10482"}, Example{Name: "getOrder"}},
		"named by the start of it":      {Example{Name: ("GET " + long)[:119] + "…", Path: long}, Example{Name: "getOrder"}},
		"named by its purpose":          {Example{Name: "Get one order", Path: "/orders/10482"}, Example{Name: "Get one order"}},
		"published with its values":     {Example{Name: "Get one order", Path: "/orders/10482", Sent: kept}, Example{Name: "Get one order", Path: "/orders/10482", Sent: kept}},
		"without a path from the start": {Example{Name: "Get one order"}, Example{Name: "Get one order"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := NewMemoryExampleStore()
			tc.in.Connection, tc.in.OperationID, tc.in.Method = "shop", "getOrder", "GET"
			if _, err := store.SaveExample(t.Context(), tc.in); err != nil {
				t.Fatalf("SaveExample: %v", err)
			}
			got, err := store.ListExamples(t.Context(), "shop", "getOrder")
			if err != nil || len(got) != 1 {
				t.Fatalf("ListExamples: %v, %v", got, err)
			}
			if got[0].Name != tc.want.Name || got[0].Path != tc.want.Path || string(got[0].Sent) != string(tc.want.Sent) {
				t.Errorf("shown as %+v", got[0])
			}
		})
	}
}

func TestMemoryExampleStoreScopesByConnection(t *testing.T) {
	t.Parallel()

	store := NewMemoryExampleStore()
	ctx := context.Background()
	if _, err := store.SaveExample(ctx, Example{
		Connection: "acme", OperationID: "listOrders", Name: "Listing open orders.",
	}); err != nil {
		t.Fatalf("SaveExample: %v", err)
	}

	// A spec is shared; evidence is not. An example promoted against one
	// upstream says nothing about another.
	got, err := store.ListExamples(ctx, "acme-staging", "listOrders")
	if err != nil {
		t.Fatalf("ListExamples: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("examples = %+v, want none for another connection", got)
	}
}

func TestExampleNeedsAnEndpointToBelongTo(t *testing.T) {
	t.Parallel()

	store := NewMemoryExampleStore()
	for _, ex := range []Example{
		{OperationID: "listOrders", Name: "Listing."},
		{Connection: "acme", OperationID: "listOrders", Name: "   "},
	} {
		if _, err := store.SaveExample(context.Background(), ex); !errors.Is(err, ErrInvalidExample) {
			t.Errorf("SaveExample(%+v) = %v, want ErrInvalidExample", ex, err)
		}
	}
}

func TestMemoryExampleStoreBoundsWhatAnEndpointCarries(t *testing.T) {
	t.Parallel()

	store := NewMemoryExampleStore()
	ctx := context.Background()
	for i := range maxExamplesPerEndpoint + 3 {
		if _, err := store.SaveExample(ctx, Example{
			Connection: "acme", OperationID: "listOrders",
			Name: string(rune('a'+i)) + " purpose",
		}); err != nil {
			t.Fatalf("SaveExample: %v", err)
		}
	}

	// The examples are read into an agent's context beside the endpoint's
	// schema, which is already the largest thing that tool returns.
	got, err := store.ListExamples(ctx, "acme", "listOrders")
	if err != nil {
		t.Fatalf("ListExamples: %v", err)
	}
	if len(got) != maxExamplesPerEndpoint {
		t.Errorf("examples = %d, want the cap %d", len(got), maxExamplesPerEndpoint)
	}
}

// Taking a published call back removes the example it became, and no other
// (#3314). An example another call replaced since is that call's.
func TestDeleteExampleRemovesTheCallsOwn(t *testing.T) {
	t.Parallel()
	store, ctx := NewMemoryExampleStore(), context.Background()
	for call, name := range map[string]string{"c1": "Open orders.", "c2": "Late orders."} {
		if _, err := store.SaveExample(ctx, Example{Connection: "acme", OperationID: "listOrders", Name: name, CallRecordID: call}); err != nil {
			t.Fatalf("SaveExample: %v", err)
		}
	}
	for _, call := range []string{"c1", "c1", "never"} {
		if err := store.DeleteExample(ctx, call); err != nil {
			t.Fatalf("DeleteExample: %v", err)
		}
	}
	got, err := store.ListExamples(ctx, "acme", "listOrders")
	if err != nil || len(got) != 1 || got[0].CallRecordID != "c2" {
		t.Fatalf("examples = %+v, %v", got, err)
	}
}
