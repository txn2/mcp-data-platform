// Package desktopwire assembles the desktop app's side of the server (#3720)
// from the platform: the sign-in routes beside the portal's own, the pages
// that open without a sign-in, the computers of a person, and the sweep of what
// has ended.
package desktopwire

import (
	"log/slog"
	"net/http"
	"slices"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/desktop"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/guestwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/peoplewire"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/platform/retention"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/ratelimit"
)

// How many requests one address may send to the sign-in routes. An office
// behind one address renews each of its computers every ten minutes.
const (
	requestsPerMinute = 600
	burst             = 200
)

// Desktop is the desktop app's side of one server.
type Desktop struct {
	p       *platform.Platform
	svc     *desktop.Service
	limiter *ratelimit.HTTPLimiter
}

// New assembles it. Without a browser sign-in or a database nobody can sign in
// to the app, and only the lists of computers answer. clients reads a request's
// address over the platform's trusted proxies.
func New(p *platform.Platform, clients func(*platform.Platform) *ratelimit.Resolver) *Desktop {
	d := &Desktop{p: p}
	if p == nil || p.BrowserSessionFlow() == nil || p.DB() == nil {
		return d
	}
	cfg := p.Config()
	lasts := cfg.Auth.DesktopSession.Resolved()
	d.svc = desktop.New(desktop.Config{
		DB: p.DB(), Flow: p.BrowserSessionFlow(), Auth: p.BrowserSessionAuth(), Seal: p.RestEncryptor(),
		Key: guestwire.SigningKey(p), Enabled: cfg.Portal.Desktop.Enabled, PublicURL: cfg.Portal.PublicBaseURL,
		SecureCookie: cfg.Auth.BrowserSession.IsSecure(), Idle: lasts.Idle, Max: lasts.Max,
	})
	d.limiter = ratelimit.NewHTTPLimiter(requestsPerMinute, burst, clients(p))
	p.AddSweeps(retention.DesktopSessions(d.svc.Sweep)...)
	if cfg.Portal.Desktop.Enabled {
		slog.Info("desktop app enabled", "setup_page", cfg.Portal.PublicBaseURL+desktop.SetupPage)
	}
	return d
}

// Callback is the provider's callback: a sign-in of the app's, or next.
func (d *Desktop) Callback(next http.HandlerFunc) http.HandlerFunc {
	if d.svc == nil {
		return next
	}
	return d.svc.Callback(next, d.limited)
}

// Logout signs the app out, or is next.
func (d *Desktop) Logout(next http.HandlerFunc) http.HandlerFunc {
	if d.svc == nil {
		return next
	}
	return d.svc.Logout(next)
}

// MountSignIn registers the routes of the app's sign-in.
func (d *Desktop) MountSignIn(mux *http.ServeMux) {
	if d.svc != nil {
		d.svc.Register(mux, d.limited)
	}
}

// limited answers 429 to an address that asks too often.
func (d *Desktop) limited(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !d.limiter.Allow(r) {
			w.Header().Set("Retry-After", strconv.Itoa(d.limiter.RetryAfter()))
			httpjson.WriteError(w, http.StatusTooManyRequests, "There were too many requests. Try again in a moment.")
			return
		}
		next(w, r)
	}
}

// MountPages serves the setup page and the page that asks about a sign-in to
// everybody, whoever is signed in to the portal in this browser. No other page
// can frame them, since a press of Continue signs a computer in.
func MountPages(mux *http.ServeMux, spa http.Handler) {
	page := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		spa.ServeHTTP(w, r)
	})
	mux.Handle(desktop.SetupPage, page)
	mux.Handle(desktop.SetupPage+"/", page)
}

// MountDevices registers the routes for a person's computers. admin is nil
// without the admin API.
func (d *Desktop) MountDevices(mux *http.ServeMux, person, admin func(http.Handler) http.Handler, administrator func(*http.Request) string) {
	if d == nil {
		return
	}
	desktop.API{
		Service: d.svc, Admin: administrator, Trail: adminchange.Trail{Audit: d.p.Audit().Logger()},
		Addresses: addresses(peoplewire.Service(d.p)),
		Me: func(r *http.Request) (email, id string) {
			if u := portal.GetUser(r.Context()); u != nil {
				return u.Email, u.UserID
			}
			return "", ""
		},
	}.Register(mux, person, admin)
}

// addresses are the addresses under which a person's computers may be kept:
// the ones they sign in with, also those added or made the first one since.
func addresses(svc *people.Service) func(email string) []string {
	return func(email string) []string {
		if svc == nil {
			return []string{email}
		}
		record := svc.Resolver.RecordOf(email)
		all := append([]string{email, record, svc.Resolver.PrimaryOf(record)}, svc.Resolver.AliasesOf(record)...)
		slices.Sort(all)
		return slices.Compact(all)
	}
}
