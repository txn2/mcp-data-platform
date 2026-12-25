// Package scriptwiring assembles the managed-script feature: the execution
// handle the lifecycle starts, and the tool layer that authors and enqueues
// onto it.
//
// It is a seam rather than a method on the facade for the reason every other
// composition seam here is one, and the reason its own construction comment
// already gave: composition is not behavior the facade should own, and the
// facade is at its size budget.
package scriptwiring

import (
	"context"
	"database/sql"
	"log/slog"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/apireadop"
	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/application/appwire"
	"github.com/txn2/mcp-data-platform/internal/approval/apprtool"
	"github.com/txn2/mcp-data-platform/internal/bucketsource"
	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epwire"
	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyalert"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogstore"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcewrite"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptadmit"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptbgdraft"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptdraft"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptexec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec/recstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsrc"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstmt"
	"github.com/txn2/mcp-data-platform/internal/platform/sqllineage"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
	"github.com/txn2/mcp-data-platform/internal/site/sitewire"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/internal/toolwrite/livewrite"
	"github.com/txn2/mcp-data-platform/pkg/connid"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/observability"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/script"
	portalkit "github.com/txn2/mcp-data-platform/pkg/toolkits/portal"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Wire assembles the managed-script feature and returns its execution
// handle for the lifecycle to start and stop. The handle also owns the schedule
// materializer, which runs wherever the run worker does.
//
// The two halves are wired together here because only one of them can exist
// without the other: the tool layer registers manage_script on any database
// deployment, while run_script appears only where there is a queue to enqueue
// onto, so a deployment that cannot execute scripts still authors them and says
// plainly that nothing will run them.
//
// The handle is built whether or not this replica runs the worker: the serving
// half of a split deployment still owns the queue it enqueues onto.
//
// Wire builds both halves and registers the tool layer, returning the handle.
func Wire(deps Deps) *scriptexec.Handle {
	recordings := recordingsOver(deps.DB, deps.Encryptor)
	// Endpoints (#2170): a bound script answers HTTP requests, inline, under
	// the same limits and the same identity a run has. Built first because
	// its token issuer (#2175) answers runs and drafts as well.
	endpoints := epwire.Build(endpointDeps(deps))
	// Runs that wait: for a file's version to be approved (#2439), and for one
	// approval to cover their planned writes (#2438). Both are filed in the
	// queue the endpoints' approvals are.
	gate := gateOver(deps, endpoints)
	scripts := scriptexec.New(scriptexec.Config{
		DB:           deps.DB,
		Environments: environments(deps.DB),
		DSN:          deps.DSN,
		Server:       deps.Server,
		Export: scriptexec.ExportDeps{
			Assets:   deps.Assets,
			Versions: deps.Versions,
			S3:       deps.S3,
			Bucket:   deps.Bucket,
			Prefix:   deps.Prefix,
			// A version a script writes moves the tables that follow its
			// asset (#1536). The registrar does not exist yet; the portal
			// layer reaches it through the toolkit it is bound to later.
			FollowTables: deps.FollowTables,
			// The same managed-resource destination the export tools land in
			// (#1663), which is how a script's output becomes one rolling file
			// with a version history rather than an asset series only it owns.
			Lander: deps.Lander,
			// What the run's author's roles resolve to, so a library write is
			// held to the authority the run's own session has (#2080).
			Authority: deps.Authority,
		},
		Audit:   deps.Audit,
		Sources: deps.Sources,
		Gate:    gate,
		// The runs each new version of a file starts (#2439).
		DataEvents: dataEvents(deps.DB),
		// The subject a run's author authenticates as, so the run files
		// managed resources where that person's own session does (#1677).
		Subjects:              deps.Subjects,
		Access:                deps.Access,
		Personas:              personasOf(deps),
		Metrics:               deps.Metrics,
		Destinations:          deps.Destinations,
		PortalURL:             deps.PortalURL,
		RunRetention:          deps.RunRetention,
		Recordings:            recordings,
		CallArguments:         callArguments(deps.Toolkits),
		Lineage:               scriptLineage(deps),
		Tokens:                endpoints.TokenIssuer(),
		Scanner:               endpoints.FileScanner(),
		Limits:                runLimits(deps.Worker, deps.SQL),
		Admission:             admission(deps.Worker),
		MaxReclaims:           deps.Worker.MaxReclaims,
		WorkerDisabled:        !deps.WorkerEnabled,
		Ready:                 deps.Ready,
		NotificationsDisabled: !deps.NotificationsEnabled,
		Daily:                 deps.Daily,
	})
	sites, err := wireSites(deps, endpoints)
	if err != nil {
		slog.Error("sites are off: their configuration was refused", "error", logsan.SanitizeForLog(err.Error()))
	}
	if endpoints != nil {
		endpoints.Sites = sites
	}
	layer := scriptlayer.New(scriptlayer.Config{
		DB:           deps.DB,
		Runs:         scripts.Runs(),
		Destinations: deps.Destinations,
		// The ceilings a platform run executes under, which the help reports
		// beside the draft limits (#1843).
		RunLimits: runLimits(deps.Worker, deps.SQL),
		Toolkits:  deps.Toolkits,
		CallNames: connid.CallNamesOver(deps.Toolkits),
		// What a draft's write barrier reads an api_invoke_endpoint call
		// with, rather than refusing it (#1664), and the application
		// environment a draft runs in (#3068).
		Classifier:   classifier(deps),
		Environments: draftEnvironments(deps.DB),
		// A draft allowed to write persists its exports through the writer a
		// platform run uses, over the same stores (#1822).
		DraftExports: draftExports(scripts),
		Recordings:   recordings,
		Sources:      deps.Sources,
		DraftLimit:   deps.Draft,
		Endpoints:    endpoints,
	})
	layer.RegisterTool(deps.Server)
	// Tool-call handlers (#2436, #2634, #2635): policies, transforms and
	// watches an administrator binds to a connection's calls.
	callHandlers := wireCallHandlers(deps, endpoints, layer)
	if callHandlers != nil {
		gate.PlansWhile(callHandlers.Evaluator.Index.Plans)
	}
	// Integrations (#2659): an operation's script, chosen by an
	// administrator, called when its items change and on a timer.
	wireIntegrations(deps, endpoints, sites)
	// Applications (#2411): scripts, assets, sources and a schema released
	// together, over the same stores.
	// The save gate refuses an edit adding SQL naming the schema of the
	// application holding the script (#2709).
	layer.SaveGate().AppSchemas = appstore.SchemasOfScript(deps.DB)
	// A draft of a script not yet an application's part runs in the
	// application it names (#2709).
	layer.SetDraftApplications(appstore.DraftIn(deps.DB))
	// locate over an application's scripts (#3200).
	layer.SetApplicationScripts(appstore.ScriptsOf(deps.DB))
	// update rename_to renames a script (#2875).
	renamer := ScriptRenamer(deps.DB, endpoints, deps.Audit, deps.Authority)
	if renamer != nil {
		renamer.PortalURL = deps.PortalURL
	}
	layer.SetRenamer(renamer)
	appDeps := applicationDeps(deps, endpoints, layer.SaveGate(), sites)
	appDeps.Handlers = layer.Handlers()
	if svc := appwire.Register(deps.Server, appDeps); svc != nil {
		// A save of an application's script reports what it newly gives the
		// application's diagram to find (#2540).
		layer.SetPartFindings(svc.FindingsIntroduced)
	}
	// Approvals (#2437, #2494): a form's version approved before callers
	// with no session are served it.
	if endpoints != nil {
		tool := &apprtool.Tool{Service: endpoints.Approvals}
		if callHandlers != nil {
			tool.Calls = callHandlers.Evaluator
		}
		if deps.Authority != nil {
			tool.Persona = func(roles []string) string { name, _ := deps.Authority(roles); return name }
		}
		tool.Register(deps.Server)
	}
	deps.Bind(layer)
	return scripts
}

// endpointDeps is what endpoints are assembled from.
func endpointDeps(deps Deps) epwire.Deps {
	return epwire.Deps{
		DB: deps.DB, Server: deps.Server, Audit: deps.Audit, Metrics: deps.Metrics, Subjects: deps.Subjects, Access: deps.Access,
		Limits: runLimits(deps.Worker, deps.SQL), Destinations: deps.Destinations, Sources: deps.Sources,
		Key: deps.BotCheckKey, Encryptor: deps.Encryptor, BaseURL: deps.PortalURL,
		Authority: scripttoken.Authority(deps.Authority), Classifier: classifier(deps), FileScan: deps.FileScan,
	}
}

// classifier tells reads from writes for every execution that refuses writes:
// a draft, the endpoints of a page a capture draws, and the tool-call handlers
// (#3070). It reads the live toolkits and the operations an administrator
// marked as only reading.
func classifier(deps Deps) *toolwrite.Classifier {
	if deps.Toolkits == nil {
		return livewrite.Classifier(nil, nil)
	}
	return livewrite.Classifier(deps.Toolkits, &apireadop.Store{DB: deps.DB})
}

// wireSites assembles static sites and pages (#2517, #2518) and registers
// manage_site; a nil runtime is a deployment with no sites.
func wireSites(deps Deps, endpoints *epwire.Endpoints) (*sitewire.Runtime, error) {
	if endpoints == nil {
		return nil, nil //nolint:nilnil // no database, no sites
	}
	rt, err := sitewire.Register(deps.Server, sitewire.Deps{
		DB: deps.DB, Objects: objectsOf(deps), Bucket: deps.Bucket, Config: deps.Sites, PortalURL: deps.PortalURL,
		CookieDomain: deps.CookieDomain, ReservedURLs: deps.ReservedURLs, Approvals: endpoints.Approvals, Sources: deps.Sources, Lander: deps.Lander,
		Buckets: bucketsource.FromToolkits(deps.Toolkits, deps.Personas),
	})
	if err != nil {
		return nil, err
	}
	if rt != nil && endpoints.Commands != nil {
		endpoints.Commands.PageAllowed = rt.PageAllowed
		endpoints.Commands.PageAddress = rt.PageAddress
	}
	if rt != nil && endpoints.Identity != nil {
		// A site environment opened to its application's people reads the
		// application environment's provider (#2878).
		id := endpoints.Identity
		rt.Service.IdentityOf = func(ctx context.Context, appID, env string) (string, string, bool) {
			p, err := id.Store.Provider(ctx, appID, env)
			if err != nil {
				return "", "", false
			}
			return p.Issuer, p.ClientID, true
		}
		// A capture of such an environment is drawn as the account the person
		// asking confirmed there (#3006).
		rt.Captures.People = id
	}
	if rt != nil && deps.BindSiteContent != nil {
		deps.BindSiteContent(&sitetool.Content{Service: rt.Service, Compare: rt.Compare, ToolAllowed: func(name string) bool {
			return deps.Personas.ToolAllowed(name, ToolManageSite)
		}})
	}
	return rt, nil
}

// objectsOf is the bucket client as sites read it, nil for none: a nil
// portal.S3Client must not become a non-nil interface.
func objectsOf(deps Deps) sitesvc.Objects {
	if deps.S3 == nil {
		return nil
	}
	return deps.S3
}

// ToolManageSite is the sites tool's name, for the platform's listing.
const ToolManageSite = sitetool.ToolName

// SitesConfig is the sites: configuration section.
type SitesConfig = siteconfig.Config

// applicationDeps is what applications are assembled from (#2411, #2412):
// the portal's stores and bucket, the managed-resource library a bundle is
// written to and read from, and the endpoint commands an import binds with.
func applicationDeps(deps Deps, endpoints *epwire.Endpoints, gate *scriptsave.Gate, sites *sitewire.Runtime) appwire.Deps {
	d := appwire.Deps{
		DB: deps.DB, Toolkits: deps.Toolkits, Bucket: deps.Bucket, Prefix: deps.Prefix,
		Lander: deps.Lander, Reader: deps.Sources, Claims: resourcewrite.CallerClaims,
		Reach: deps.AppDBReach, PortalURL: deps.PortalURL,
	}
	if sealer, ok := deps.Encryptor.(appsvc.Sealer); ok && sealer != nil {
		d.Sealer = sealer
	}
	if gate != nil {
		d.SaveGate, d.Recordings = gate, gate.Recordings
	}
	if deps.Assets != nil {
		d.Assets = deps.Assets
	}
	if deps.Versions != nil {
		d.AssetVersions = deps.Versions
	}
	if deps.S3 != nil {
		d.Blobs = deps.S3
	}
	if sites != nil {
		d.Sites, d.Contracts = sites.Service, sites.Contracts()
	}
	if endpoints != nil && endpoints.Identity != nil {
		d.Identity, d.IdentityApprovals = endpoints.Identity, endpoints.Approvals
	}
	if endpoints != nil && endpoints.Approvals != nil {
		d.RenameApprovals = endpoints.Approvals
	}
	if deps.Audit != nil {
		d.Audit = deps.Audit
	}
	if deps.Authority != nil {
		d.PersonaOf = func(roles []string) string { name, _ := deps.Authority(roles); return name }
	}
	return d
}

// callArguments decides what is kept of an API call's arguments (#3183); nil,
// which keeps none, for a deployment with no toolkits.
func callArguments(toolkits *registry.Registry) callargs.Policy {
	if toolkits == nil {
		return nil
	}
	return callargs.Among(toolkits)
}

// recordingsOver is the store of every run's and draft's host calls and their
// answers, which a script's tests and a save's replay are answered from
// (#1939, #1942): one store, so what a run records a save reads. Nil with no
// database, which keeps nothing.
func recordingsOver(db *sql.DB, enc secretstore.Encryptor) scriptrec.Store {
	if db == nil {
		return nil
	}
	store := recstore.New(db)
	// Sealed whole, bound to the run, when the deployment holds a key
	// (#2402): a recording keeps bound values and returned rows.
	if sealer, ok := enc.(recstore.Sealer); ok {
		store.Sealed(sealer)
	}
	return store
}

// draftExports adapts the execution handle's draft writer to the draft
// runner's hook. A deployment with nowhere to keep runs has no handle, and its
// drafts preview every export.
func draftExports(scripts *scriptexec.Handle) scriptdraft.Exports {
	if scripts == nil {
		return nil
	}
	return func(t scriptdraft.Target) scriptrun.Exporter {
		return scripts.DraftExporter(scriptexec.Draft{
			Script: t.Script, RunID: t.RunID, Caller: t.Caller,
			Email: t.Identity.Email, Subject: t.Identity.UserID, Roles: t.Identity.Roles,
		})
	}
}

// Deps are what the facade hands over: values it already holds, and one
// callback for the handle it keeps.
type Deps struct {
	// Ready closes when the platform has finished its runtime wiring
	// (#2982): no run is claimed and no schedule fired before it.
	Ready    <-chan struct{}
	DB       *sql.DB
	DSN      string
	Server   *mcp.Server
	Assets   portal.AssetStore
	Versions portal.VersionStore
	S3       portal.S3Client
	// FileScan is the file_scan: section (#3032).
	FileScan filescan.Config
	// Sites is the sites: section, and CookieDomain the browser session
	// cookie's Domain (#2517, #2518).
	Sites        siteconfig.Config
	CookieDomain string
	// ReservedURLs are the platform's other addresses, which no domain may claim.
	ReservedURLs []string
	Bucket       string
	Prefix       string
	FollowTables func(ctx context.Context, assetID string, version int) []string
	Lander       *resourcewrite.Ref
	// Sources reads managed-resource text a script is saved from or loads
	// (#2113, #2114). Nil refuses both.
	Sources *scriptsrc.Reader
	// Files finds a stored file a call names, as its caller (#3201): what a
	// planned call's files are held at (#2438).
	Files storedfile.Finder
	// Authority resolves what the roles a run presents act as (#2080).
	Authority scriptexec.Authority

	Audit    middleware.AuditLogger
	Subjects scriptexec.SubjectResolver
	Access   scriptexec.AccessChecker
	Metrics  *observability.Metrics

	Destinations []script.Destination
	RunRetention time.Duration
	// Worker is the scripts.worker capacity settings: admission and a
	// platform run's ceilings (#1843).
	Worker scriptadmit.Config
	// SQL is the scripts.sql section: the most a statement may run (#2073).
	SQL scriptstmt.Config
	// Draft is the scripts.draft section: how long an administrator's draft
	// may run (#2117).
	Draft                scriptbgdraft.Config
	WorkerEnabled        bool
	NotificationsEnabled bool
	Daily                notification.DailyAt
	PortalURL            string
	Toolkits             *registry.Registry
	// BindSiteContent hands manage_asset what answers a site reference.
	BindSiteContent func(portalkit.SiteContent)
	// Personas says which personas hold manage_site (#2588) and, with
	// Users, who a persona a run-failure alert names reaches (#2909).
	Personas *persona.Registry
	Users    user.Store

	// BotCheckKey signs a bot_check endpoint's proof-of-work challenges
	// (botcheck.Key), and Encryptor decrypts the stored secret a bot check
	// provider's key is kept in (#2173).
	BotCheckKey []byte
	Encryptor   secretstore.Encryptor
	// AppDBReach lists the application database connections an actor may
	// hold an application's schema on (#2539); nil adds no schema.
	AppDBReach func(ctx context.Context, actor application.Actor) ([]string, error)

	// Bind hands the assembled tool layer back to the facade, which keeps it
	// because the index queue binds its write-path producer (#1370).
	Bind func(*scriptlayer.Handle)
}

// runLimits is a platform run's configured ceilings; unset fields take the
// engine's defaults where the limits are applied. The memory budget is
// resolved against this process's memory limit (#1861), which a draft on this
// replica and a run on it share.
func runLimits(c scriptadmit.Config, sqlCfg scriptstmt.Config) scriptrun.PlatformLimits {
	return scriptrun.PlatformLimits{
		Timeout: c.RunTimeout, MaxSteps: uint64(max(c.MaxSteps, 0)), MaxRows: c.MaxQueryRows,
		ResultMaxBytes: c.ResultMaxBytes, MaxMemoryBytes: c.ProcessRunMemoryBudget(),
		MaxStatementTimeout: sqlCfg.MaxTimeout(),
	}
}

// admission is the configured admission. Config.Validate refuses a value
// scriptadmit cannot read before the platform is built, so one that arrives
// here unread (a platform assembled without validating its config) runs
// adaptive.
func admission(c scriptadmit.Config) scriptadmit.Admission {
	adm, err := c.Admission()
	if err != nil {
		return scriptadmit.Admission{}
	}
	return adm
}

// scriptLineage records the lineage of script runs in the platform catalog,
// or nothing with no database.
func scriptLineage(deps Deps) *sqllineage.Scripts {
	if deps.DB == nil || deps.Toolkits == nil {
		return nil
	}
	return sqllineage.NewScripts(catalogstore.New(deps.DB), sqllineage.TrinoResolver(deps.Toolkits))
}

// draftEnvironments resolves the application environment a draft runs in over
// db (#3068), nil without one.
func draftEnvironments(db *sql.DB) appenv.DraftResolver {
	if db == nil {
		return nil
	}
	return appstore.New(db)
}

// environments resolves a run's application environment over db (#2696),
// nil without one.
func environments(db *sql.DB) appenv.Resolver {
	if db == nil {
		return nil
	}
	return appstore.New(db)
}

// personasOf is who a persona a run-failure alert names reaches (#2909), by the
// personas people hold now, and who has left (#3503).
func personasOf(deps Deps) notifyalert.Personas {
	resolver, _ := deps.Access.(*people.Resolver)
	users := people.SignedIn(deps.Users, resolver)
	out := notifyalert.Personas{Members: func(ctx context.Context, name string) []string {
		return deps.Personas.Members(ctx, users, name)
	}}
	if resolver != nil {
		out.Left = resolver.Left
	}
	return out
}
