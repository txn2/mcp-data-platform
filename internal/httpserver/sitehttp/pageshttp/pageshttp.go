// Package pageshttp puts together the routes that the pages of a site read.
package pageshttp

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/accesshttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/addresshttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/buckethttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/domainhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/facthttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/filehttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/historyhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/listhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/mounthttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/releasehttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/requesthttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/shothttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitereq"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/traffichttp"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitedomain"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitefacts"
	"github.com/txn2/mcp-data-platform/internal/site/sitelist"
	"github.com/txn2/mcp-data-platform/internal/site/sitenames"
	"github.com/txn2/mcp-data-platform/internal/site/siteopeners"
	"github.com/txn2/mcp-data-platform/internal/site/sitereleases"
	"github.com/txn2/mcp-data-platform/internal/site/siteshare"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
	"github.com/txn2/mcp-data-platform/internal/site/siteundo"
	"github.com/txn2/mcp-data-platform/internal/site/sitewire"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// Deps is what the pages of a site act through.
type Deps struct {
	// Deps resolve the caller and the site of a request.
	sitereq.Deps
	Runtime *sitewire.Runtime
	DB      *sql.DB
	// Steps keeps what a change replaced; nil keeps nothing.
	Steps *undo.Steps
	// Directory reads everyone who has signed in, with their personas, and
	// Administers whether a persona administers the platform.
	Directory   roster.Read
	Administers func(persona string) bool
	// Forms lists the endpoints that are forms; nil offers none.
	Forms  func(ctx context.Context) ([]string, error)
	Undoer domainhttp.Undoer
	// Tell emails a person the address of what was shared with them.
	Tell func(ctx context.Context, actor sitesvc.Actor, st *site.Site, g *site.Grant, message string) error
}

// Register mounts the routes the pages of a site read (#3584), one package for
// each page.
func Register(mux *http.ServeMux, d Deps) {
	rt, base := d.Runtime, d.Deps
	if rt.Domains == nil {
		return // a runtime with no database
	}
	d.undoable()
	listhttp.Register(mux, listhttp.Deps{Deps: base, Lister: d.lister(), PagesDomain: func() string { return rt.Live.Get().PagesDomain }})
	historyhttp.Register(mux, historyhttp.Deps{Deps: base, History: rt.History, Teams: rt.Teams})
	requesthttp.Register(mux, requesthttp.Deps{Deps: base, Requests: rt.Requests})
	facthttp.Register(mux, facthttp.Deps{Deps: base, Facts: &sitefacts.Service{Sites: d.Sites, Store: rt.Store, Internal: d.internalPeople}})
	openers := &siteopeners.Service{Store: rt.Store, Teams: rt.Teams, People: d.Directory, Admin: d.Administers}
	accesshttp.Register(mux, accesshttp.Deps{
		Deps: base, Openers: openers, Undo: rt.Undo,
		Share: &siteshare.Service{Sites: d.Sites, Teams: rt.Teams, Openers: openers, Tell: d.Tell},
	})
	traffichttp.Register(mux, traffichttp.Deps{Deps: base, Store: rt.TrafficStore, Recording: func() bool { return rt.Live.Get().Traffic.IsEnabled() }})
	d.releasePages(mux)
	d.filePages(mux)
	domainhttp.Register(mux, domainhttp.Deps{Deps: base, Domains: rt.Domains, Runtime: rt, Requests: rt.Requests})
}

// releasePages mounts the routes about releases.
func (d Deps) releasePages(mux *http.ServeMux) {
	rt, svc := d.Runtime, d.Sites
	out := releasehttp.Deps{Deps: d.Deps, Bucket: svc.Bucket, Releases: &sitereleases.Service{
		DB: d.DB, Store: rt.Store,
		Default: func(ctx context.Context, st *site.Site, env *site.Environment) (int, error) {
			return svc.RollbackRelease(ctx, st, env, 0)
		},
		NextSweep: func(ctx context.Context) (time.Time, error) {
			if rt.Prune == nil {
				return time.Time{}, nil
			}
			return rt.Prune.Next(ctx)
		},
		Names: func(ctx context.Context, emails []string) (map[string]string, error) {
			return sitenames.Of(ctx, rt.People, emails)
		},
	}}
	if svc.Objects != nil {
		out.Objects, out.Exports = svc.Objects, &sitetool.Exports{Service: svc}
	}
	releasehttp.Register(mux, out)
}

// filePages mounts the routes about files.
func (d Deps) filePages(mux *http.ServeMux) {
	rt, base := d.Runtime, d.Deps
	filehttp.Register(mux, filehttp.Deps{
		Deps: base, Files: rt.Files, Uploads: rt.Uploads, Jobs: rt.Store, Ops: d.ops, Undo: rt.Undo, PortalURL: rt.PortalURL, Forms: d.Forms,
	})
	addresshttp.Register(mux, addresshttp.Deps{Deps: base, Paths: rt.Paths, Branches: rt.Branches, Ops: d.ops, Undo: rt.Undo, Newer: rt.Files.Newer})
	buckethttp.Register(mux, buckethttp.Deps{Deps: base, Buckets: rt.Buckets})
	if rt.Folders != nil {
		mounthttp.Register(mux, mounthttp.Deps{Deps: base, Folders: rt.Folders, Undo: rt.Undo})
	}
	shothttp.Register(mux, shothttp.Deps{Deps: base, Shots: rt.Shots})
}

// internalPeople is how many people of the organization can sign in.
func (d Deps) internalPeople(ctx context.Context) (int, error) {
	people, err := d.Directory(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, p := range people {
		if !p.Out && len(p.Personas) > 0 {
			n++
		}
	}
	return n, nil
}

func (d Deps) lister() *sitelist.Lister {
	rt := d.Runtime
	l := &sitelist.Lister{Sites: rt.Service, Store: rt.Store, People: rt.People, Decorate: func(ctx context.Context, domains []site.Domain) []site.Domain {
		return rt.Certificates.Decorate(ctx, rt.Routing.Domains(ctx, false, domains))
	}}
	l.Traffic = func(ctx context.Context, kind string, since time.Time) (map[string]map[string]sitetraffic.Counts, error) {
		if live := rt.Live.Get(); !live.Traffic.IsEnabled() {
			var unrecorded map[string]map[string]sitetraffic.Counts // nil: the list shows no numbers, not zeros
			return unrecorded, nil
		}
		return rt.TrafficStore.BySubject(ctx, kind, since)
	}
	return l
}

// sitePath is the route that changes a site.
const sitePath = "/api/v1/portal/sites/{site}"

// undoable registers how each change of a site is taken back.
func (d Deps) undoable() {
	if d.Steps == nil || d.DB == nil {
		return
	}
	rt := d.Runtime
	d.Steps.Register(sitedomain.UndoKind, undo.Route("POST", sitePath+"/domains/{hostname}/change"), domainhttp.As(d.Undoer, rt.Domains.MayRestore), domainhttp.As(d.Undoer, rt.Domains.Restore))
	d.Steps.Register(sitedomain.UndoApplicationKind, undo.Route("POST", "/api/v1/admin/sites/domains/{hostname}/remove"), domainhttp.As(d.Undoer, rt.Domains.MayRestoreApplication), domainhttp.As(d.Undoer, rt.Domains.RestoreApplication))
	rt.Domains.Keep = d.keep
	d.Steps.Register(siteundo.Kind, undo.Route("PATCH", sitePath), domainhttp.As(d.Undoer, rt.Undo.MayRestore), domainhttp.As(d.Undoer, rt.Undo.Restore))
	rt.Undo.Keep = d.keep
}

func (d Deps) keep(ctx context.Context, step undo.Step) (*undo.Ticket, error) {
	return d.Steps.Keep(ctx, d.DB, step)
}

func (d Deps) ops() siteenv.Ops { return siteenv.New(d.Runtime.Service) }
