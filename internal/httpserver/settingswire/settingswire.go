// Package settingswire assembles Admin > Settings (#3502 to #3528): every
// section with where its values come from, who saved it last and what is true
// now beside it, the test of each alert, and the checks an administrator runs
// before a save.
package settingswire

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/admin/refusedapi"
	"github.com/txn2/mcp-data-platform/internal/admin/settingchecks"
	"github.com/txn2/mcp-data-platform/internal/admin/settingfacts"
	"github.com/txn2/mcp-data-platform/internal/admin/settingsections"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp"
	"github.com/txn2/mcp-data-platform/internal/platform/integration"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/storagecap"
	"github.com/txn2/mcp-data-platform/internal/portal/embeduse"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/portalproof"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/webhook/whalert"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Parts is what the sections read besides the platform. Any of them may be
// nil, where the platform runs without it.
type Parts struct {
	Auth   func(*platform.Platform) func(http.Handler) http.Handler
	Actor  func(*http.Request) string
	Steps  *undo.Steps
	Notify *notifydelivery.Handle
	// Storage is the storage alerts, and Webhooks the state of the webhook
	// alerts, false where the platform receives none.
	Storage  *storagecap.Service
	Webhooks func(ctx context.Context) (whalert.State, bool, error)
	// Proof recognizes this portal at an address.
	Proof *portalproof.Prover
	// Addresses are the IP addresses the domains of sites point to, as saved.
	Addresses func() []string
}

type wire struct {
	Parts
	p     *platform.Platform
	facts settingfacts.Facts
}

// Mount adds the routes when the admin API is on.
func Mount(mux *http.ServeMux, p *platform.Platform, parts Parts) {
	if p == nil || !p.Config().Admin.IsEnabled() {
		return
	}
	w := &wire{Parts: parts, p: p, facts: settingfacts.Facts{DB: p.DB()}}
	auth := parts.Auth(p)
	trail := adminchange.Trail{Audit: p.Audit().Logger(), Steps: parts.Steps, DB: p.DB()}
	d := settingsections.Deps{
		DB: p.DB(), Routes: mux, Serves: serving(mux), Wrap: auth, Actor: parts.Actor, Trail: trail,
		Channel: parts.Notify.SendChannelTest, Sections: w.sections(),
	}
	if alerts := parts.Notify.AlertChannels(); alerts != nil {
		d.Alerts = alerts
	}
	settingsections.Mount(mux, d)
	refusedapi.Mount(mux, auth, trail, parts.Actor)
	settingchecks.Mount(mux, w.checks(auth, trail))
}

// checks are what an administrator asks before a save. Those of a feature the
// platform runs without are not mounted.
func (w *wire) checks(auth func(http.Handler) http.Handler, trail adminchange.Trail) settingchecks.Deps {
	d := settingchecks.Deps{Wrap: auth, Actor: w.Actor, Trail: trail, Buckets: buckets(w.p.ToolkitRegistry()), Chats: chats(w.p.ToolkitRegistry(), w.Notify.ChatTargets)}
	u, err := url.Parse(w.p.Config().Portal.PublicBaseURL)
	if err != nil {
		u = &url.URL{}
	}
	d.PortalHost = site.NormalizeHost(u.Hostname())
	if w.Storage != nil {
		d.Disks = w.Storage.CheckCluster
	}
	if w.p.DB() != nil && sitehttp.Serving(w.p) {
		d.Resolver, d.Addresses, d.WouldPrune = systemNames, w.Addresses, sitestore.New(w.p.DB()).WouldPrune
		d.Ask = func(ctx context.Context, host string, portal []string) (portalproof.Outcome, error) {
			return w.Proof.Ask(ctx, u.Scheme, host, u.Port(), portal)
		}
	}
	return d
}

// lister is a toolkit that lists the buckets of its connections: the storage
// one, without this package naming it.
type lister interface {
	BucketNames(ctx context.Context, connection string) ([]string, error)
}

func buckets(reg *registry.Registry) func(ctx context.Context, connection string) ([]string, error) {
	return func(ctx context.Context, connection string) ([]string, error) {
		err := errNoStorage
		for _, tk := range reg.All() {
			l, ok := tk.(lister)
			if !ok {
				continue
			}
			var names []string
			if names, err = l.BucketNames(ctx, connection); err == nil {
				return names, nil
			}
		}
		return nil, missing(reg, "s3", connection, fmt.Errorf("listing the buckets of %s: %w", connection, err))
	}
}

type chatTargets func(ctx context.Context, kind, connection string) ([]notification.ChatTarget, error)

func chats(reg *registry.Registry, targets chatTargets) chatTargets {
	return func(ctx context.Context, kind, connection string) ([]notification.ChatTarget, error) {
		found, err := targets(ctx, kind, connection)
		return found, missing(reg, "api", connection, err)
	}
}

// missing is err, or settingchecks.ErrNoConnection when that is why. One that
// waits for the value of a secret is there and not among the served ones.
func missing(reg *registry.Registry, kind, connection string, err error) error {
	if err == nil || secretref.Waiting(err) != nil {
		return err
	}
	for _, tk := range reg.GetByKind(kind) {
		served, ok := tk.(toolkit.ConnectionLister)
		if ok && slices.ContainsFunc(served.ListConnections(), func(c toolkit.ConnectionDetail) bool { return c.Name == connection }) {
			return err
		}
	}
	return settingchecks.ErrNoConnection
}

var errNoStorage = errors.New("there is no storage connection")

// router names the route a request takes, as http.ServeMux does.
type router interface {
	Handler(r *http.Request) (next http.Handler, pattern string)
}

// serving reports whether mux has a route to read path, its own or one of the
// admin API's, which mux knows as one route for all of them.
func serving(mux router) func(path string) bool {
	return func(path string) bool {
		r := &http.Request{Method: http.MethodGet, URL: &url.URL{Path: path}}
		for at, ok := mux, true; ok; {
			next, pattern := at.Handler(r)
			if strings.HasSuffix(pattern, path) {
				return true
			}
			at, ok = next.(router)
		}
		return false
	}
}

// embeds is where assets show websites, nil without a store of their files.
func (w *wire) embeds() func(context.Context) (any, error) {
	objects := w.p.PortalS3Client()
	if objects == nil {
		return nil
	}
	return of((&embeduse.Service{DB: w.p.DB(), Objects: objects}).Read)
}

// sections are all of them. Without a database there is nothing to count.
func (w *wire) sections() []settingsections.Section {
	all := append(append(w.telling(), w.deployment()...), w.access()...)
	if w.p.DB() == nil {
		for i := range all {
			if !all[i].Fixed {
				all[i].Facts, all[i].Attention = nil, nil
			}
		}
	}
	return all
}

// of turns a read into the facts of a section.
func of[T any](read func(ctx context.Context) (T, error)) func(context.Context) (any, error) {
	return func(ctx context.Context) (any, error) { return read(ctx) }
}

// integrations is every operation with the automation chosen for it.
func (w *wire) integrations() *integration.Service {
	if w.p.Endpoints() == nil {
		return nil
	}
	return w.p.Endpoints().Integrations
}

// runFailed says that the last run of an integration's automation failed.
func (w *wire) runFailed(ctx context.Context) (string, error) {
	svc := w.integrations()
	if svc == nil {
		return "", nil
	}
	for _, spec := range integration.Specs() {
		b, err := svc.Store.Binding(ctx, spec.Name)
		if err != nil {
			return "", fmt.Errorf("the integration %s: %w", spec.Name, err)
		}
		if b != nil && b.LastStatus == "failed" {
			return "The last run failed", nil
		}
	}
	return "", nil
}
