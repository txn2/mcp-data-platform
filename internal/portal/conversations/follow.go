package conversations

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// MayHear reports whether the caller on ctx may know that something was said in
// one of the threads about item, which is written type:id (#3601). It is the rule
// of the routes the item's conversations are read through: the Feedback area, an
// item they can open, and for a person of an external persona a thread that is
// shared. ctx is the context of a request that the portal's gate admitted.
func (a *API) MayHear(ctx context.Context, item string, ids []string) (bool, error) {
	kind, id, _ := strings.Cut(item, ":")
	u := access.GetUser(ctx)
	if u == nil || !portalperm.Admits(ctx, http.MethodGet, portalperm.ThreadsRoute) {
		return false, nil
	}
	switch a.Reach.Decide(ctx, u, true, kind, id) {
	case threadreach.Open:
	case threadreach.Failed:
		return false, fmt.Errorf("whether %s may be opened could not be checked", kind)
	default:
		return false, nil
	}
	if !a.callerOf(ctx, u).external {
		return true, nil
	}
	var shared bool
	if err := a.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM portal_threads WHERE id = ANY($1) AND visibility = $2)`,
		pq.Array(ids), threads.VisibilityShared).Scan(&shared); err != nil {
		return false, fmt.Errorf("reading whether a conversation is shared: %w", err)
	}
	return shared, nil
}
