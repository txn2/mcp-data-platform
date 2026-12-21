package storedfile

import "testing"

func TestVersions(t *testing.T) {
	for name, tc := range map[string]struct {
		meta map[string]any
		want map[string]int
	}{
		"none":          {nil, nil},
		"over the wire": {map[string]any{MetaVersions: map[string]any{"mcp:asset:a": float64(3)}}, map[string]int{"mcp:asset:a": 3}},
		"in process":    {map[string]any{MetaVersions: map[string]int{"mcp:asset:a": 3}}, map[string]int{"mcp:asset:a": 3}},
		"not a map":     {map[string]any{MetaVersions: "3"}, nil},
		"not versions":  {map[string]any{MetaVersions: map[string]any{"mcp:asset:a": "three"}}, nil},
		"not even JSON": {map[string]any{MetaVersions: make(chan int)}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := Versions(tc.meta)
			if len(got) != len(tc.want) || got["mcp:asset:a"] != tc.want["mcp:asset:a"] {
				t.Errorf("Versions = %v, want %v", got, tc.want)
			}
		})
	}
}
