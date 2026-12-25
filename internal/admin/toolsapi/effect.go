package toolsapi

import "github.com/modelcontextprotocol/go-sdk/mcp"

// What a tool may do to data, by what it says of itself.
const (
	effectReads    = "reads"
	effectAdds     = "adds"
	effectChanges  = "changes"
	effectUnstated = "unstated"
)

// effect is what a tool may do. A tool that says nothing about changing data
// is not taken for one that only reads.
func effect(t *mcp.Tool) string {
	switch a := t.Annotations; {
	case a == nil:
		return effectUnstated
	case a.ReadOnlyHint:
		return effectReads
	case a.DestructiveHint == nil:
		return effectUnstated
	case *a.DestructiveHint:
		return effectChanges
	default:
		return effectAdds
	}
}
