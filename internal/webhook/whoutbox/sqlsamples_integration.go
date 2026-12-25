//go:build integration

package whoutbox

import (
	"context"
	"errors"

	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	asked := asks{}
	_, _, listErr := List(context.Background(), &asked, "orders")
	_, countErr := Count(context.Background(), &asked, "orders", []string{"public.notifications", "public.script_runs"})
	if err := errors.Join(listErr, countErr); err != nil {
		return map[string]string{"reads": "cannot be built: " + err.Error()}
	}
	return map[string]string{"list": asked[0], "count": asked[1]}
}

// asks records the statements asked, and answers an empty list to each.
type asks []string

func (a *asks) Query(_ context.Context, s postgres.Statement) (*postgres.Result, error) {
	*a = append(*a, s.SQL)
	return &postgres.Result{Rows: [][]any{{"[]"}}}, nil
}
