package opranking

import (
	"context"
	"log/slog"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// LogByWords says in the log which connections a search ranked by words alone
// because their operations have no vectors yet, once for the search (#3684):
// the answer ranks the others by meaning, and the two scales differ.
func LogByWords(ctx context.Context, kind string, connections []string) {
	if len(connections) == 0 {
		return
	}
	slog.WarnContext(ctx, kind+": a search ranked some connections by words alone; their operations are not indexed",
		"count", len(connections), "connections", logsan.SanitizeForLog(strings.Join(connections, ", ")))
}
