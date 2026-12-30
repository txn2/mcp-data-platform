// Package sitewire assembles sites (#2518) from the stores the platform holds
// and registers manage_site. The serving layer is built later, once the
// endpoint routes exist, by internal/httpserver/sitehttp.
package sitewire

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/procload"

	"github.com/txn2/mcp-data-platform/internal/capturegate"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/internal/site/sitetypecheck"

	"github.com/txn2/mcp-data-platform/pkg/notification"
	sgpostgres "github.com/txn2/mcp-data-platform/pkg/searchgate/postgres"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"

	"github.com/txn2/mcp-data-platform/internal/site/siterouting"

	"github.com/txn2/mcp-data-platform/internal/site/sitecert"
	"github.com/txn2/mcp-data-platform/internal/site/sitecompare"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitecontent"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/application/envfacts"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/bucketsource"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcewrite"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsrc"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebranch"
	"github.com/txn2/mcp-data-platform/internal/site/sitebuild/modfetch"
	"github.com/txn2/mcp-data-platform/internal/site/sitebuild/tailwind"
	"github.com/txn2/mcp-data-platform/internal/site/sitecontract"
	"github.com/txn2/mcp-data-platform/internal/site/sitecrawl"
	"github.com/txn2/mcp-data-platform/internal/site/sitedomain"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitefiles"
	"github.com/txn2/mcp-data-platform/internal/site/sitegw"
	"github.com/txn2/mcp-data-platform/internal/site/sitehistory"
	"github.com/txn2/mcp-data-platform/internal/site/sitemounts"
	"github.com/txn2/mcp-data-platform/internal/site/sitenames"
	"github.com/txn2/mcp-data-platform/internal/site/sitepaths"
	"github.com/txn2/mcp-data-platform/internal/site/siteprune"
	"github.com/txn2/mcp-data-platform/internal/site/siterequests"
	"github.com/txn2/mcp-data-platform/internal/site/siteshots"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
	"github.com/txn2/mcp-data-platform/internal/site/siteundo"
	"github.com/txn2/mcp-data-platform/internal/site/siteupload"
	"github.com/txn2/mcp-data-platform/internal/unarchive"
	"github.com/txn2/mcp-data-platform/pkg/blobserve"
	"github.com/txn2/mcp-data-platform/pkg/portal/s3adapter"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Deps is what sites are assembled from.
type Deps struct {
	DB        *sql.DB
	Objects   sitesvc.Objects
	Bucket    string
	Config    siteconfig.Config
	PortalURL string
	// CookieDomain is the browser session cookie's Domain, empty for none.
	CookieDomain string
	// ReservedURLs are the other addresses the platform answers on itself; a
	// domain may not claim their hostnames.
	ReservedURLs []string
	Approvals    *approval.Service
	Sources      *scriptsrc.Reader
	// Buckets reads a bucket prefix on an S3 connection as the caller, the
	// source a publish names with from_bucket (#2593); nil refuses it.
	Buckets *bucketsource.Access
	// Lander files a captured page's picture (#2949); nil files none.
	Lander toolkit.ResourceLander
}

// Runtime is the assembled feature.
type Runtime struct {
	Service *sitesvc.Service
	Store   *sitestore.Store
	Config  siteconfig.Config
	Apps    *appstore.Store
	// Live is the configuration in force: the file's until a saved section
	// replaces it.
	Live *siteconfig.Live
	// Settings is the section an administrator saves.
	Settings *settingsjson.Section[siteconfig.Settings]
	// Sources reads what a publish names by reference, and Crawler copies a
	// site; nil where the deployment cannot.
	Sources sitetool.Sources
	Crawler sitetool.Crawler
	// Teams is the grants to a project's team (#2910).
	Teams *siteteam.Service
	// Branches starts, compares, releases and closes branches of a site (#2893).
	Branches *sitebranch.Service
	// Exports files a release's zip in a library (#3093), for manage_site
	// export and the portal's Download release; nil with no library.
	Exports *sitetool.Exports
	// Paths checks a list of paths against an environment (#3150); its
	// Router is the gateway's, set where the gateway is built.
	Paths *sitepaths.Checker
	// Compare compares what two releases serve (#3571).
	Compare *sitecompare.Service
	// Prune is the release sweep (#2602), run on a schedule by the serving
	// layer and on an administrator's request.
	Prune *siteprune.Runner
	// Media is what a site's mounted resource folders serve (#2591); nil
	// where the deployment has no managed-resource library.
	Media sitegw.Media
	// ContentPages renders pages from content folders (#2955); nil where there is
	// no library to hold them or no bucket to serve them from.
	ContentPages *sitecontent.Loop
	// PortalURL and CookieDomain are what a saved pages domain is checked against.
	PortalURL    string
	CookieDomain string
	// Traffic is this replica's tally of each site's requests, and
	// TrafficStore the shared rows it is flushed into and read from (#2647).
	Traffic      *sitetraffic.Tally
	TrafficStore *sitetraffic.Store
	// Tiles is each environment's tile, drawn by the tile worker (#2658).
	Tiles *sitetile.Store
	// Typechecks runs the type checks releases ask for (#2793); nil where the
	// deployment has no bucket to keep the compiler in, or turned checks off.
	Typechecks *sitetypecheck.Queue
	// Undo takes back releases moved, statuses set and access changed (#3584).
	Undo *siteundo.Service
	// Files and Uploads are what the pages about files do (#3383, #3388).
	Files   *sitefiles.Service
	Uploads *siteupload.Service
	// Folders are the folders of Resources a site shows (#3390); nil where
	// there is no library to hold them.
	Folders *sitemounts.Service
	// Buckets are what a site can be published from (#3383).
	Buckets *bucketsource.Access
	// Shots takes and keeps pictures of pages (#3385).
	Shots *siteshots.Service
	// Captures draws pages of sites (#2949); the HTTP server binds its renderer.
	Captures *sitecapture.Service
	// Routing is the Site routing integration's statuses (#2659); its Service
	// is set where the deployment has integrations.
	Routing *siterouting.Lookup
	// Certificates reads the certificate each domain serves (#3114).
	Certificates *sitecert.Service
	// History is everything that happened to a site (#3398).
	History *sitehistory.Store
	// Domains adds, changes, moves and removes domains for the portal, each
	// change with a way back (#3397).
	Domains *sitedomain.Service
	// Requests is a site's requests for approval, carried out from the
	// request (#3380).
	Requests *siterequests.Service
	// People gives the names lists search and order by.
	People sitenames.Reader
}

// Refresh reads the saved settings into the configuration in force. A
// deployment that has saved none keeps the file's values.
func (rt *Runtime) Refresh(ctx context.Context) error {
	stored, err := rt.Settings.Get(ctx)
	if errors.Is(err, settingsjson.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading the sites settings: %w", err)
	}
	next := rt.Config.With(stored.Value)
	if rt.Live.Get().PagesDomain != next.PagesDomain && rt.Service.Invalidate != nil {
		defer rt.Service.Invalidate("")
	}
	rt.Live.Set(next)
	return nil
}

// Save checks and stores the settings and applies them on this replica at once;
// the others read them within their refresh interval. A save that leaves the
// DNS instructions or the Domain addresses out keeps the ones saved.
func (rt *Runtime) Save(ctx context.Context, s siteconfig.Settings, by string) error {
	if u, err := url.Parse(rt.PortalURL); err == nil {
		if msg := s.Refused(site.NormalizeHost(u.Hostname())); msg != "" {
			return &sitesvc.RefusedError{Msg: msg}
		}
	}
	next := rt.Config.With(s)
	if err := next.Check(rt.PortalURL, rt.CookieDomain); err != nil {
		if errors.Is(err, siteconfig.ErrDNSInstructionsTooLong) {
			err = siteconfig.ErrDNSInstructionsTooLong
		}
		return &sitesvc.RefusedError{Msg: err.Error()}
	}
	if err := rt.keepSaved(ctx, &s); err != nil {
		return err
	}
	if err := rt.Settings.Set(ctx, s, by); err != nil {
		return fmt.Errorf("saving the sites settings: %w", err)
	}
	return rt.Refresh(ctx)
}

// keepSaved fills in what a save leaves out with what is already saved: the
// DNS instructions (#3045), with blank text as none, and the Domain addresses
// (#3137), each address in its canonical form. A client that writes the
// other settings never reverts them to the configuration file's.
func (rt *Runtime) keepSaved(ctx context.Context, s *siteconfig.Settings) error {
	if s.DNSInstructions != nil && strings.TrimSpace(*s.DNSInstructions) == "" {
		s.DNSInstructions = new(string)
	}
	if s.DomainAddresses != nil {
		s.DomainAddresses = sitecert.CanonicalAddresses(s.DomainAddresses)
	}
	if s.DNSInstructions != nil && s.DomainAddresses != nil && s.DomainTarget != nil {
		return nil
	}
	stored, err := rt.Settings.Get(ctx)
	if errors.Is(err, settingsjson.ErrNotFound) {
		return nil // nothing saved: the configuration file's stay in force
	}
	if err != nil {
		return fmt.Errorf("reading the sites settings: %w", err)
	}
	s.DNSInstructions = cmp.Or(s.DNSInstructions, stored.Value.DNSInstructions)
	s.DomainTarget = cmp.Or(s.DomainTarget, stored.Value.DomainTarget)
	if s.DomainAddresses == nil {
		s.DomainAddresses = stored.Value.DomainAddresses
	}
	return nil
}

// Contracts reads what a site part serves and the contract a release
// declares (#2679), for every surface that builds the application service.
func (rt *Runtime) Contracts() sitecontract.Reader {
	return sitecontract.Reader{Store: rt.Store, Find: rt.Service.Find}
}

// Serving reports whether sites run here: the section is on, and there is a
// bucket to hold releases.
func (rt *Runtime) Serving() bool {
	return rt.Config.IsEnabled() && rt.Service.Objects != nil && rt.Service.Bucket != ""
}

// Register assembles the service and registers manage_site wherever there is
// a database, so a deployment that cannot serve sites says so when asked; nil
// with no database.
func Register(server *mcp.Server, d Deps) (*Runtime, error) {
	if d.DB == nil {
		return nil, nil //nolint:nilnil // a deployment with no database
	}
	portal := parsePortal(d.PortalURL)
	if err := d.Config.Validate(portal.Hostname(), d.CookieDomain); err != nil {
		return nil, err
	}
	store := sitestore.New(d.DB)
	apps := appstore.New(d.DB)
	live := siteconfig.NewLive(d.Config)
	store.KeepDefault = func() int { return live.Get().Releases.Keep() }
	svc := &sitesvc.Service{
		Store: store, Bucket: d.Bucket, Config: d.Config, Live: live, Apps: apps,
		PortalHost: site.NormalizeHost(portal.Hostname()), ReservedHosts: append(reservedHosts(d.ReservedURLs), d.Config.ReservedHostnames...), CookieDomain: d.CookieDomain,
		PublicScheme: scheme(portal), PublicPort: portal.Port(),
	}
	svc.Lag = func(ctx context.Context, p application.EnvPlaces) (application.EnvLag, error) {
		return envfacts.LagOf(ctx, d.DB, p)
	}
	if d.Objects != nil && d.Config.IsEnabled() {
		svc.Objects = d.Objects
	}
	parts := partContract(apps)
	svc.CheckPromote = func(ctx context.Context, st *site.Site, env string, rel *site.Release) error {
		return sitecontract.Check(ctx, parts, st.Name, env, rel)
	}
	if d.Approvals != nil {
		svc.Approvals = d.Approvals
	}
	if d.Sources != nil {
		svc.MediaFolders, svc.MediaStore = mediaFolders{reader: d.Sources}, store
	}
	routing := &siterouting.Lookup{Addressing: svc.Addressing}
	captures := sitecapture.New(svc, store)
	capturegate.Shared().SetPerMinute(d.Config.CapturesPerMinute)
	history := &sitehistory.Store{DB: d.DB}
	svc.Changes = history.Record
	teams := &siteteam.Service{Sites: svc, Store: store, Changes: history.Record}
	branches := &sitebranch.Service{Sites: svc, Store: store, TeamNames: teams.Names}
	certs := &sitecert.Service{
		Store: store, Checker: &sitecert.Checker{}, DB: d.DB, BaseURL: d.PortalURL,
		Addresses: func() []string { return live.Get().DomainAddresses },
	}
	paths, compare := &sitepaths.Checker{Sites: svc}, sitecompare.New(svc, store)
	tool := &sitetool.Tool{Service: svc, PortalURL: d.PortalURL, Routing: routing, Captures: captures, Lander: d.Lander, Teams: teams, Branches: branches, Certificates: certs, Paths: paths, Compare: compare}
	if d.Lander != nil {
		tool.Exports = &sitetool.Exports{Service: svc, Lander: d.Lander}
	}
	if d.Sources != nil {
		tool.Sources = sources{reader: d.Sources, live: live, buckets: d.Buckets}
	}
	crawler, err := sitecrawl.New(d.Config.Crawl)
	if err != nil {
		return nil, fmt.Errorf("sites: %w", err)
	}
	tool.Crawler = crawler
	fetcher, err := modfetch.NewGuardedFetcher()
	if err != nil {
		return nil, fmt.Errorf("sites: %w", err)
	}
	svc.Fetch = fetcher
	svc.Stylesheets = (&tailwind.Loader{Fetch: fetcher.Fetch}).Factory(tailwind.Limits{})
	typechecks := typecheckQueue(d, svc)
	if typechecks != nil {
		svc.AfterPublish = sitetypecheck.AfterPublish(typechecks, svc)
		// Left unset without one: a nil queue in the interface is not nil, and a
		// publish then failed after it had released.
		tool.Typechecks = typechecks
	}
	sitetool.UseGuideStore(sgpostgres.Shared(d.DB, 24*time.Hour))
	tool.Register(server)
	rt := &Runtime{
		Service: svc, Store: store, Config: d.Config, Apps: apps, Live: live,
		Settings: settingsjson.New[siteconfig.Settings](d.DB, siteconfig.SettingsSection),
		Sources:  tool.Sources, Crawler: crawler, PortalURL: d.PortalURL, CookieDomain: d.CookieDomain,
		Prune:   pruner(d, store, svc, live),
		Traffic: sitetraffic.NewTally(), TrafficStore: &sitetraffic.Store{DB: d.DB}, Tiles: sitetile.NewStore(d.DB),
		Routing: routing, Typechecks: typechecks, Captures: captures, Teams: teams, Branches: branches, Exports: tool.Exports,
		Certificates: certs, Paths: paths, Compare: compare,
		History: history, People: user.NewPostgresStore(d.DB),
		Domains: &sitedomain.Service{
			Ops: siteenv.New(svc), Rows: store,
			Target: func() string { return live.Get().DomainTarget }, Addresses: func() []string { return live.Get().DomainAddresses },
		},
		Undo:     &siteundo.Service{Ops: siteenv.New(svc), Store: store, Teams: teams},
		Requests: &siterequests.Service{Approvals: approval.NewPostgresStore(d.DB), Domains: store, DB: d.DB, Ops: siteenv.New(svc)},
	}
	tool.Traffic = rt.TrafficStore
	if d.Sources != nil {
		rt.Media = mediaSource{store: store, reader: d.Sources}
		rt.ContentPages = contentPages(d, store, svc)
		pages, _ := svc.Content.(sitemounts.Pages) // none where no page is made
		rt.Folders = &sitemounts.Service{Ops: siteenv.New(svc), Library: mediaFolders{reader: d.Sources}, Pages: pages, Changed: history.LastFolders}
	}
	rt.pages(d, captures)
	ctx := context.Background()
	err = rt.Refresh(ctx)
	warnReservedLabels(ctx, store, live.Get().PagesDomain)
	return rt, err
}

// pages adds what the pages of the portal alone use.
func (rt *Runtime) pages(d Deps, captures *sitecapture.Service) {
	svc, store := rt.Service, rt.Store
	rt.Buckets = d.Buckets
	rt.Files = &sitefiles.Service{Sites: svc, DB: d.DB}
	rt.Uploads = &siteupload.Service{Sites: svc, DB: d.DB}
	rt.Shots = &siteshots.Service{Sites: svc, Capture: captures, DB: d.DB}
	if svc.Objects != nil {
		rt.Prune.Expire = func(ctx context.Context) error {
			return errors.Join(rt.Uploads.Expire(ctx), rt.Shots.Expire(ctx), store.ExpireOwnJobs(ctx))
		}
	}
}

// contentPages renders pages from content folders, read from the library's
// bucket and stored in the sites' own.
func contentPages(d Deps, store *sitestore.Store, svc *sitesvc.Service) *sitecontent.Loop {
	objects, ok := svc.Objects.(sitecontent.Objects)
	if !ok || svc.Bucket == "" {
		return nil
	}
	blobs, bucket := d.Sources.Blobs()
	r := &sitecontent.Renderer{
		Store: store, Service: svc, Objects: objects, Bucket: svc.Bucket, MaxFiles: func() int { return svc.Limits().MaxFiles },
		Read: func(ctx context.Context, key string) ([]byte, error) {
			body, _, err := blobs.GetObject(ctx, bucket, key)
			return body, err
		},
		Invalidate: func(name string) {
			if svc.Invalidate != nil {
				svc.Invalidate(name)
			}
		},
	}
	svc.Content = r
	return sitecontent.NewLoop(d.DB, r)
}

// typecheckQueue is the type check queue (#2793) over the deployment's
// bucket, which keeps the compiler and the package types it fetched; nil
// where there is no bucket, or checks are off.
func typecheckQueue(d Deps, svc *sitesvc.Service) *sitetypecheck.Queue {
	cfg := d.Config.Typecheck
	if svc.Objects == nil || d.Bucket == "" || !cfg.IsEnabled() {
		return nil
	}
	getter, err := sitetypecheck.NewGuardedGetter()
	if err != nil {
		slog.Warn("sites: type checks are off: the egress guard could not be built", "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	container := procload.ContainerLimit()
	memoryLimit := cfg.MemoryLimit
	if memoryLimit <= 0 {
		memoryLimit = sitetypecheck.DefaultMemoryLimitFor(container)
	}
	if warning := sitetypecheck.CeilingWarning(memoryLimit, container); warning != "" {
		slog.Warn("sites: " + warning)
	}
	checker := sitetypecheck.NewChecker(sitetypecheck.Config{MemoryLimit: memoryLimit, Timeout: cfg.Timeout, Registry: cfg.Registry, Dir: cfg.Dir, CompileCache: cfg.CompileCache},
		getter, sitetypecheck.Cache{Objects: svc.Objects, Bucket: d.Bucket, Prefix: "sites/_typecheck"})
	return sitetypecheck.NewQueue(d.DB, checker, sitetypecheck.ReleaseSource(svc))
}

// pruner is the release sweep over the store and the bucket sites are stored
// in; it lists the bucket for orphans where the client can.
func pruner(d Deps, store *sitestore.Store, svc *sitesvc.Service, live *siteconfig.Live) *siteprune.Runner {
	r := &siteprune.Runner{DB: d.DB, Store: store, Bucket: d.Bucket, Config: live.Get}
	if svc.Objects != nil {
		r.Objects = svc.Objects
		if w, ok := svc.Objects.(interface {
			Walk(ctx context.Context, bucket, prefix string, fn func(s3adapter.WalkedObject) error) error
		}); ok {
			r.Walker = w
		}
	}
	return r
}

// reservedHosts are the hostnames of the platform's other addresses.
func reservedHosts(urls []string) []string {
	out := make([]string, 0, len(urls))
	for _, raw := range urls {
		if u, err := url.Parse(strings.TrimSpace(raw)); err == nil && u.Hostname() != "" {
			out = append(out, site.NormalizeHost(u.Hostname()))
		}
	}
	return out
}

func parsePortal(raw string) *url.URL {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return &url.URL{Scheme: "https"}
	}
	return u
}

func scheme(u *url.URL) string {
	if u.Scheme == "" {
		return "https"
	}
	return u.Scheme
}

// PageAllowed reports why a script's endpoint cannot be a browser page.
func (rt *Runtime) PageAllowed(ctx context.Context, scriptID string) error {
	if rt.Live.Get().PagesDomain == "" {
		return errors.New("this deployment serves no browser pages: it has no pages domain")
	}
	_, err := rt.Apps.Owning(ctx, "script", scriptID)
	if err != nil {
		return fmt.Errorf("a page belongs to an application, and this script is a part of none: add it with manage_application add_part: %w", epbinding.ErrNotAllowed)
	}
	return nil
}

// PageAddress is where a script's browser page answers: its application's page
// origin, "" for a script in no application or with no pages domain.
func (rt *Runtime) PageAddress(ctx context.Context, scriptID string) string {
	a, err := rt.Apps.Owning(ctx, "script", scriptID)
	if err != nil {
		return ""
	}
	return rt.Service.Addressing().PageOrigin(a.Name)
}

// ApplicationAddresses is where an application answers: its page origin and the
// domains mapped to it.
func (rt *Runtime) ApplicationAddresses(ctx context.Context, name string) (origin string, domains []string, err error) {
	if _, err := rt.Apps.GetByName(ctx, name); err != nil {
		return "", nil, fmt.Errorf("application %q: %w", name, err)
	}
	all, err := rt.Store.Domains(ctx)
	if err != nil {
		return "", nil, fmt.Errorf("listing domains: %w", err)
	}
	domains = []string{}
	for _, d := range all {
		if d.Application == name {
			domains = append(domains, d.Hostname)
		}
	}
	return rt.Service.Addressing().PageOrigin(name), domains, nil
}

// SiteOrigins are the browser origins of the sites an application holds: its
// site parts' domains and own addresses, which its endpoints answer without
// being listed in allowed_origins.
func (rt *Runtime) SiteOrigins(ctx context.Context, applicationID string) []string {
	if applicationID == "" {
		return nil
	}
	hosts, err := rt.Store.ApplicationHosts(ctx, applicationID, rt.Live.Get().PagesDomain)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		out = append(out, rt.Service.Addressing().Origin(h))
	}
	return out
}

// sources reads what a publish names by reference, as its caller.
type sources struct {
	reader  *scriptsrc.Reader
	live    *siteconfig.Live
	buckets *bucketsource.Access
}

func (s sources) limits() siteconfig.Config { return s.live.Get().Limits() }

// Archive reads a zip or gzipped tar managed resource's files.
func (s sources) Archive(ctx context.Context, ref string) ([]sitesvc.InputFile, error) {
	limits := s.limits()
	claims := resourcewrite.CallerClaims(ctx)
	res, err := s.reader.Resolve(ctx, ref, claims)
	if err != nil {
		return nil, &sitesvc.RefusedError{Msg: err.Error()}
	}
	src, err := s.archiveSource(ctx, res, limits.MaxReleaseBytes)
	if err != nil {
		return nil, &sitesvc.RefusedError{Msg: err.Error()}
	}
	archive, err := unarchive.Open(ctx, src, "", unarchive.Limits{
		MaxMemberBytes: limits.MaxFileBytes, MaxTotalBytes: limits.MaxReleaseBytes, MaxMembers: limits.MaxFiles + 1,
	})
	if err != nil {
		return nil, &sitesvc.RefusedError{Msg: "the archive cannot be published: " + err.Error()}
	}
	files := make([]sitesvc.InputFile, 0, len(archive.Members()))
	err = archive.Extract(ctx, func(m unarchive.Member, r io.Reader) error {
		data, rerr := io.ReadAll(r)
		if rerr != nil {
			return fmt.Errorf("reading %s: %w", m.Path(), rerr)
		}
		files = append(files, sitesvc.InputFile{Path: path.Clean(m.Path()), Body: data})
		return nil
	})
	if err != nil {
		return nil, &sitesvc.RefusedError{Msg: "the archive cannot be published: " + err.Error()}
	}
	return files, nil
}

// archiveSource reads an archive where it is stored, by range, so a source
// tree of thousands of files is never held whole as well as member by member
// (#2593); a library whose store cannot read ranges is read whole, within the
// release's byte limit.
func (s sources) archiveSource(ctx context.Context, res *resource.Resource, limit int64) (unarchive.Source, error) {
	blobs, bucket := s.reader.Blobs()
	if ranger, ok := blobs.(blobserve.RangeReader); ok && res.SizeBytes > 0 {
		return unarchive.Source{Name: res.Filename, Size: res.SizeBytes, Fetch: func(ctx context.Context, off, length int64) ([]byte, error) {
			body, _, err := ranger.GetObjectRange(ctx, bucket, res.S3Key, off, length)
			if err != nil {
				return nil, fmt.Errorf("reading %s: %w", res.Filename, err)
			}
			return body, nil
		}}, nil
	}
	body, err := s.reader.Bytes(ctx, res, limit)
	if err != nil {
		return unarchive.Source{}, err
	}
	return unarchive.Source{Name: res.Filename, Size: int64(len(body)), Fetch: func(_ context.Context, off, length int64) ([]byte, error) {
		end := min(off+length, int64(len(body)))
		if off >= end {
			return nil, nil
		}
		return body[off:end], nil
	}}, nil
}

// File reads one managed resource a publish's file names by content_ref
// (#3095), within the per-file limit. A file the caller cannot read is
// refused in the words a missing one is.
func (s sources) File(ctx context.Context, ref string) ([]byte, error) {
	res, err := s.reader.Resolve(ctx, ref, resourcewrite.CallerClaims(ctx))
	if err != nil {
		return nil, err
	}
	return s.reader.Bytes(ctx, res, s.limits().MaxFileBytes)
}

// Folder reads a managed-resource folder's files.
func (s sources) Folder(ctx context.Context, scope, scopeID, folder string) ([]sitesvc.InputFile, error) {
	limits := s.limits()
	claims := resourcewrite.CallerClaims(ctx)
	lib := resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: claims.Sub}
	if scope != "" && scope != string(resource.ScopeUser) {
		lib = resource.ScopeFilter{Scope: resource.Scope(scope), ScopeID: scopeID}
	}
	listed, err := s.reader.Folder(ctx, lib, folder, claims)
	if err != nil {
		return nil, &sitesvc.RefusedError{Msg: err.Error()}
	}
	var total int64
	files := make([]sitesvc.InputFile, 0, len(listed))
	for _, f := range listed {
		var body []byte
		if total+f.Resource.SizeBytes <= limits.MaxReleaseBytes {
			if body, err = s.reader.Bytes(ctx, f.Resource, limits.MaxFileBytes); err != nil {
				return nil, &sitesvc.RefusedError{Msg: err.Error()}
			}
		}
		// Its record says how large it was; what was read says how large it is.
		if total += max(f.Resource.SizeBytes, int64(len(body))); total > limits.MaxReleaseBytes {
			return nil, &sitesvc.RefusedError{Msg: fmt.Sprintf("the folder holds more than the %d bytes sites.max_release_bytes allows", limits.MaxReleaseBytes)}
		}
		files = append(files, sitesvc.InputFile{Path: f.Path, Body: body})
	}
	return files, nil
}

// partContract is the application a site environment is a part of and the
// contract version it declares (#2679), read from the application store.
func partContract(apps *appstore.Store) sitecontract.Parts {
	return func(ctx context.Context, siteName, environment string) (string, int, bool) {
		a, err := apps.Owning(ctx, application.KindSite, application.SitePartID(siteName, environment))
		if err != nil || a == nil {
			return "", 0, false
		}
		return a.Name, a.ContractVersion, true
	}
}

// TellManagersThrough has a site's managers told through n when a domain's
// certificate nears expiry (#3114); a nil n tells no one.
func (rt *Runtime) TellManagersThrough(n *notification.Enqueuer) {
	if rt == nil || rt.Certificates == nil || n == nil {
		return
	}
	rt.Certificates.Notifier = n
}
