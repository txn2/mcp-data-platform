// Package webhooklistapi answers the administrators' list of webhook sources
// (#3490) and what a source's own page asks beside its settings (#3494 to
// #3497): what is wrong and why, turning a source off, when people are told that
// it is silent, a reminder to the person with a mailbox's password, and the
// requests that were refused.
//
// The settings, their changes and the status by time are
// internal/admin/webhookapi.
package webhooklistapi

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/internal/webhook/whalert"
	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
)

// Service is what the routes ask of the sources. *whadmin.Service satisfies it.
type Service interface {
	List(ctx context.Context) ([]whsource.Source, error)
	SetEnabled(ctx context.Context, name string, on bool) (whsource.Source, error)
	Remind(ctx context.Context, name, by string) (string, error)
	LastReminded(ctx context.Context, name string) (time.Time, error)
	StopReread(ctx context.Context, name string) (whimap.Reread, error)
	CountSince(ctx context.Context, name string, req whadmin.RereadRequest) (int, error)
	NameFree(ctx context.Context, name, connection string) (string, error)
	Waiting(ctx context.Context, src whsource.Source) (whadmin.OutboxWaiting, bool, error)
}

// Facts reads what sources received and hold. *whstore.Store satisfies it.
type Facts interface {
	Facts(ctx context.Context, source string, now time.Time) (map[string]whstore.Facts, error)
	OutcomeCounts(ctx context.Context, sources []string, from, to time.Time) (map[string]int64, error)
}

// Config is what the routes are served from.
type Config struct {
	Service Service
	Facts   Facts
	// Rules are the levels of the webhook alerts, which hold after how long
	// people are told that a source is silent.
	Rules whalert.SettingsStore
	DB    *sql.DB
	// Trail records what an administrator changed.
	Trail adminchange.Trail
	// Author names the administrator who asks.
	Author func(*http.Request) string
	Now    func() time.Time
}

type handler struct{ cfg Config }

const sourcePath = "/api/v1/admin/webhooks/sources/{name}/"

// Register adds the routes to mux, each behind the administrators' sign-in.
func Register(mux *http.ServeMux, auth func(http.Handler) http.Handler, cfg Config) {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	h := &handler{cfg: cfg}
	mux.Handle("GET /api/v1/admin/webhooks/list", auth(http.HandlerFunc(h.list)))
	mux.Handle("GET /api/v1/admin/webhooks/refused", auth(http.HandlerFunc(h.refused)))
	mux.Handle("GET /api/v1/admin/webhooks/name-available", auth(http.HandlerFunc(h.nameAvailable)))
	mux.Handle("GET "+sourcePath+"page", auth(http.HandlerFunc(h.page)))
	mux.Handle("PUT "+sourcePath+"enabled", auth(http.HandlerFunc(h.enabled)))
	mux.Handle("PUT "+sourcePath+"silence", auth(http.HandlerFunc(h.silence)))
	mux.Handle("POST "+sourcePath+"remind", auth(http.HandlerFunc(h.remind)))
	mux.Handle("GET "+sourcePath+"reread/count", auth(http.HandlerFunc(h.countReread)))
	mux.Handle("POST "+sourcePath+"reread/stop", auth(http.HandlerFunc(h.stopReread)))
}
