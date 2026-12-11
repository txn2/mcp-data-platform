package project

import "testing"

// TestConnectionIDAndLinkedUse: a connection is named "<kind>/<name>"
// where its kind is known, and a project that linked it by its name alone,
// before connections were told apart by kind, still links it (#2999).
func TestConnectionIDAndLinkedUse(t *testing.T) {
	id := ConnectionID("trino", "warehouse")
	if k, n := SplitConnectionID(id); k != "trino" || n != "warehouse" || id != "trino/warehouse" {
		t.Fatalf("ConnectionID round trip = %q %q %q", id, k, n)
	}
	if k, n := SplitConnectionID("warehouse"); k != "" || n != "warehouse" {
		t.Fatalf("a name alone = %q %q", k, n)
	}
	use := Use{Kind: KindConnection, ID: id}
	for name, c := range map[string]struct {
		links []Link
		want  bool
	}{
		"by kind and name": {[]Link{{Kind: KindConnection, ItemID: "trino/warehouse"}}, true},
		"by name alone":    {[]Link{{Kind: KindConnection, ItemID: "warehouse"}}, true},
		"another kind":     {[]Link{{Kind: KindConnection, ItemID: "s3/warehouse"}}, false},
		"not linked":       {nil, false},
	} {
		if got := linkedUse(linkedKeys(c.links), use); got != c.want {
			t.Errorf("%s: linkedUse = %v", name, got)
		}
	}
	if linkedUse(linkedKeys([]Link{{Kind: KindPrompt, ItemID: "warehouse"}}), Use{Kind: KindPrompt, ID: "other"}) {
		t.Error("another kind's use is linked only by its id")
	}
}
