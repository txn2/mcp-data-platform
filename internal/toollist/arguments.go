package toollist

import (
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// PlatformArguments are the arguments the platform adds to a tool and takes
// out of a call again.
var PlatformArguments = []string{"session_id", "purpose"}

// Arguments are the names of the arguments in a tool's schema.
func Arguments(t *mcp.Tool) []string {
	schema, _ := t.InputSchema.(map[string]any)
	props, _ := schema["properties"].(map[string]any)
	out := make([]string, 0, len(props))
	for name := range props {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}
