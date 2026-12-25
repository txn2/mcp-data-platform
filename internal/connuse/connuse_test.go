package connuse

import (
	"slices"
	"testing"
)

func TestWhatASourceDoesWithAConnection(t *testing.T) {
	const source = `
rows = platform.query("SELECT * FROM shop.orders", connection="warehouse")
platform.call("s3_list", {"connection": "files"})
`
	for _, tc := range []struct {
		kind, name string
		uses       bool
	}{
		{"trino", "warehouse", true}, {"s3", "files", true}, {"trino", "ware", false}, {"mcp", "shop", false},
	} {
		if _, got := inSource(Connection{Kind: tc.kind, Name: tc.name}, source, nil); got != tc.uses {
			t.Errorf("%s/%s: uses %v", tc.kind, tc.name, got)
		}
	}
	plain := `rows = platform.query("SELECT * FROM shop.orders")`
	if _, uses := inSource(Connection{Kind: "trino", Name: "warehouse"}, plain, nil); uses {
		t.Error("a step that names no connection uses the default one only")
	}
	if use, uses := inSource(Connection{Kind: "trino", Name: "warehouse", Default: true}, plain, nil); !uses || !use.Reads {
		t.Errorf("the default connection: %+v %v", use, uses)
	}
	use, uses := inSource(Connection{Kind: "api", Name: "shipping"}, "", []string{"createLabel", "createLabel"})
	if !uses || !slices.Equal(use.Operations, []string{"createLabel"}) {
		t.Errorf("an operation a run called counts without the source: %+v %v", use, uses)
	}
}

func TestAPromptNamesAConnectionNotJustAWord(t *testing.T) {
	names := inText("maps")
	for text, want := range map[string]bool{
		"Use the `maps` connection.": true, "Look it up on connection maps": true, "Ask the maps connection": true,
		"Draw maps of the region": false, "Use the roadmaps connection": false,
	} {
		if got := names.MatchString(text); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}
