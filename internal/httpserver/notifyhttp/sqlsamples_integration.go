//go:build integration

package notifyhttp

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
	r := httptest.NewRequest(http.MethodGet, "/api/v1/portal/notifications/list", http.NoBody)
	sqlrecord.Into(out, "items", func(ctx context.Context, db *sql.DB) error {
		l := notifications(r.Context(), "ann@example.com")
		_, err := (&ListAPI{DB: db}).items(ctx, l, l.SampleRequest())
		return err
	})
	sqlrecord.Into(out, "markAll", func(ctx context.Context, db *sql.DB) error {
		_, err := (&ListAPI{DB: db, UserEmail: func(*http.Request) string { return "ann@example.com" }}).markAll(r.WithContext(ctx), "ann@example.com")
		return err
	})
	r = httptest.NewRequest(http.MethodGet, "/api/v1/portal/my-timeline/lines?kind=share&who=ann@example.com&q=till&cursor=1.1", http.NoBody)
	sqlrecord.Into(out, "lines", func(ctx context.Context, db *sql.DB) error {
		_, err := (&MyTimeline{DB: db}).page(r.WithContext(ctx), "ann@example.com")
		return err
	})
	r = httptest.NewRequest(http.MethodGet, "/api/v1/portal/my-timeline/table?from=2026-12-01&kind=share&who=ann@example.com&q=till", http.NoBody)
	sqlrecord.Into(out, "drawing", func(ctx context.Context, db *sql.DB) error {
		_, err := (&MyTimeline{DB: db}).drawing(r.WithContext(ctx), "ann@example.com")
		return err
	})
	sqlrecord.Into(out, "choices", func(ctx context.Context, db *sql.DB) error {
		_, err := (&MyTimeline{DB: db, NextDay: func(context.Context, string) (string, error) { return "", nil }}).choices(r.WithContext(ctx), "ann@example.com")
		return err
	})
	return out
}
