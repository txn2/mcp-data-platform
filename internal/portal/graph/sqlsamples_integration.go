//go:build integration

package graph

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"

	"github.com/txn2/mcp-data-platform/internal/sqlgate/sqlrecord"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/portal/knowledge/graph", http.NoBody)
	sqlrecord.Into(out, "network", func(ctx context.Context, db *sql.DB) error {
		_, err := (&Store{DB: db}).Network(r.WithContext(ctx), Caller{UserID: "u1"}, "")
		return err
	})
	sqlrecord.Into(out, "pages", func(ctx context.Context, db *sql.DB) error {
		return (&reading{Store: &Store{DB: db}, r: r.WithContext(ctx), who: Caller{UserID: "u1"}}).pages([]string{"kp_1"}, map[string]Node{})
	})
	return out
}
