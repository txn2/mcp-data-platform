// Package scriptexec executes managed scripts: the run worker that claims due
// runs off the queue, the per-run script principal it executes them under, and
// the writer that turns a script's output into a portal asset.
//
// It is the half of the managed-script feature that runs with nobody present.
// The authoring half (internal/platform/scriptlayer) is interactive and runs
// as whoever is typing; everything here runs later, unattended, which is why
// the run gate is re-read on every run rather than trusted from the queue row
// that got here:
//
//   - code comes from the version the run was queued against, the latest saved
//     version at the moment of the request, so a run always executes an
//     immutable snapshot a person saved;
//   - authority is the roles that version's AUTHOR held when they saved it, so
//     an unattended run can never exceed what the person who wrote the code
//     could do;
//   - every capability call goes through the assembled MCP server over an
//     in-memory session, so persona and connection authorization, rate limiting,
//     and audit apply to a script exactly as they apply to an agent.
//
// The package must not import pkg/platform. The composition root passes in the
// stores, the assembled server, and the portal dependencies it already holds.
package scriptexec

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyalert"
	"github.com/txn2/mcp-data-platform/internal/notification/notifychannel"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyprefs"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyqueue"
	"github.com/txn2/mcp-data-platform/internal/pglisten"
	"github.com/txn2/mcp-data-platform/internal/platform/schedulefire/firestore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptadmit"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptalert"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptgate"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptincident"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptqueue"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsrc"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/platform/sqllineage"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/observability"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Structured-logging keys.
const (
	logKeyError = "error"
	logKeyRunID = "run_id"
	// spanAttrRunID names the run on its root span (#1897), so a trace is
	// found from the run it belongs to.
	spanAttrRunID = "mcp_platform.script.run_id"
	// logKeyAttempt is the run attempt a log line is about.
	logKeyAttempt = "attempt"
)

// DefaultRunRetention is how long a terminal run row is kept when the
// deployment names no retention.
//
// It is a year, an order of magnitude beyond the notification queue's thirty
// days, because these rows are not queue bookkeeping. A scheduled script's run
// history is its refresh history — the record of what a dashboard was showing
// and when it last succeeded — which is product surface a person reads, not
// residue a sweep should be eager to remove.
const DefaultRunRetention = 365 * 24 * time.Hour

// Config carries everything the execution side needs. No platform types.
type Config struct {
	// DB backs the run, script, and version stores. A nil DB with no stores
	// supplied disables the feature: New returns nil and every method on the
	// nil handle is a no-op.
	DB *sql.DB

	// Runs, Scripts, Versions and Schedules, when non-nil, are used directly
	// instead of building PostgreSQL stores from DB. Production passes DB and
	// leaves them nil; they exist so the execution side can be assembled over
	// in-memory stores, which is the only way to exercise the worker, the
	// engine, and the middleware chain together without a database. The same
	// shape as scriptlayer.Config.Store.
	Runs      script.RunStore
	Scripts   ScriptReader
	Versions  VersionReader
	Schedules script.ScheduleStore
	// Environments resolves a run's application environment (#2696).
	Environments appenv.Resolver

	// DSN is the raw database DSN for the LISTEN connection that wakes the
	// worker the moment a run is enqueued. Empty degrades to poll-only.
	DSN string

	// Server is the assembled MCP server a run drives over an in-memory
	// session. A nil server leaves the worker running but every run fails with
	// "script execution is unavailable", which is the honest report.
	Server *mcp.Server

	// Export carries the portal dependencies platform.export writes through. An
	// incomplete set leaves scripts able to query and unable to persist, which
	// each affected run reports.
	Export ExportDeps

	// PortalURL is the deployment's public portal address, from which a run's
	// own page is built: the link a platform.notify post carries when the
	// script names none (#1723). Empty omits the link.
	PortalURL string
	// Destinations is the deployment's configured bucket destinations, which a
	// run resolves platform.export names against at run time.
	Destinations []script.Destination

	// Metrics records what the run queue is doing: runs by script, trigger and
	// status, their duration, how many are executing on this replica, and the
	// fires the misfire policy stepped over (#1307). Optional — every method on
	// it is nil-safe — but without it the automations are invisible to an
	// operator watching the platform rather than reading the run table.
	Metrics *observability.Metrics

	// Audit records the script_run lifecycle event. Optional.
	Audit middleware.AuditLogger

	// Subjects tells a run the subject its author's own session authenticates
	// as, so the run files managed resources in the library that session files
	// in rather than one keyed by the author's address (#1677). Nil leaves a
	// run keyed by address.
	Subjects SubjectResolver

	// Access refuses a run of a person set to No access (#2269); nil runs
	// every run.
	Access AccessChecker

	// FailureChannels posts the alert a failed scheduled run raises to the
	// people, personas and channels the operator named. Optional.
	FailureChannels FailurePoster
	// Personas is whether a persona exists and who it reaches, for a
	// run-failure alert routed to one (#2909).
	Personas notifyalert.Personas

	// Incidents holds each script's open failure incident, so a script that
	// keeps failing alerts once and its recovery alerts once (#2041). When nil
	// and DB is set, the Postgres store is used; with neither, every failed
	// scheduled run alerts and no recovery does.
	Incidents scriptincident.Store

	// Notifier queues the alert a failed SCHEDULED run raises. When nil and DB
	// is set, one is built over the notification queue unless
	// NotificationsDisabled says the deployment turned notifications off.
	Notifier Notifier

	// NotificationsDisabled mirrors notifications.enabled: false in YAML.
	NotificationsDisabled bool

	// Daily is when daily digests are scheduled for, for a recipient whose
	// delivery mode is daily.
	Daily notification.DailyAt

	// RunRetention overrides DefaultRunRetention.
	RunRetention time.Duration

	// Recordings keeps each run's host calls and their answers (#1939), and
	// is swept at RunRetention with the runs. Nil keeps none.
	Recordings scriptrec.Store

	// CallArguments decides what a recording keeps of an API call's arguments
	// (#3183). Nil keeps none.
	CallArguments callargs.Policy

	// Lineage records what each run read and wrote as catalog lineage
	// (#1922). Nil records none.
	Lineage *sqllineage.Scripts
	// Gate holds a run to the file versions approved for it (#2439), and the
	// writes of one a policy plans until an approval covers them (#2438). Nil
	// does neither.
	Gate *scriptgate.Manager
	// DataEvents enqueues a run for each new version of a file a data event
	// handler watches (#2439). Nil enqueues none.
	DataEvents eventLoop
	// Tokens answers the tokens a run mints and verifies, bound to the script
	// (#2175); nil refuses them.
	Tokens *scripttoken.Issuer
	// Scanner answers platform.scan (#3032).
	Scanner *filescan.Scanner

	// Libraries is where the libraries a run's source loads are read from
	// (#1941). Nil falls back to PostgreSQL over DB, and with no DB every
	// load is refused.
	Libraries scriptlib.Source

	// Sources reads the managed-resource files a run's version loads as
	// text, at the versions it pinned (#2113). Nil refuses such a load.
	Sources *scriptsrc.Reader

	// Limits are a platform run's ceilings: its wall-clock timeout, its
	// interpreter steps, and the rows one platform.query may return. Zero
	// fields take scriptrun's defaults. The claim lease is derived from the
	// timeout (LeaseFor), so a longer run is never claimed a second time
	// while it is still executing (#1843).
	Limits scriptrun.PlatformLimits

	// Admission is how many runs this replica executes at once: adaptive to
	// its memory and CPU by default, or a fixed number (#1843).
	Admission scriptadmit.Admission

	// MaxReclaims is how many times a run is taken over from a worker whose
	// lease expired before it is failed instead (#1860); zero is
	// runstate.DefaultMaxReclaims.
	MaxReclaims int

	// WorkerDisabled leaves this replica serving without ever claiming from the
	// run queue. run_script still enqueues and still waits on the result, which
	// a separate deployment of the same binary with the worker on produces, so
	// script execution scales apart from serving and a pathological script
	// reaches no pod an agent is talking to. The zero value runs the worker,
	// which is the single-binary default.
	WorkerDisabled bool
	// Ready closes when the platform has attached every dependency a run's
	// calls go through (#2982): the worker claims no run and the scheduler
	// fires no schedule before it does. A run released by a rollout waits
	// in the queue at exactly the moment a new replica starts, and a run
	// claimed before stored secrets are attached fails against a script
	// that did nothing wrong. Nil is ready at once.
	Ready <-chan struct{}
}

// SubjectResolver answers the subject a run acting for an address presents.
type AccessChecker interface {
	// RunRefusal is why a run acting for address may not run, or "".
	RunRefusal(address string) string
}

// SubjectResolver resolves the subject a run files under.
type SubjectResolver interface {
	// ForRun returns saved, the subject the version was saved as, or when it
	// is "" the subject the address most recently authenticated as ("" when
	// the platform has not seen the person), with what that address filed
	// folded into the subject's library first.
	ForRun(ctx context.Context, address, saved string) string
}

// ExportDeps is what turning a script's rows into a portal asset needs.
type ExportDeps struct {
	Assets   portal.AssetStore
	Versions portal.VersionStore
	S3       portal.S3Client
	Bucket   string
	Prefix   string
	// FollowTables, when set, is called after every version an output writes,
	// so the tables registered over the output's file follow it (#1536). It
	// returns what happened to each table, which the run records on the
	// output and prints into its log. Nil on a deployment that cannot
	// register tables.
	FollowTables func(ctx context.Context, assetID string, version int) []string
	// Lander writes an output into the managed resource at a path, creating the
	// file the first time and recording a new version of it after (#1663). It is
	// what the built-in "resources" destination writes through. Nil leaves that
	// destination reporting that this deployment has no library, which is what a
	// deployment without one should say.
	Lander ResourceLander
	// Authority resolves the persona a set of roles acts as and whether that
	// persona is the administrator's (#2080), the resolution the run's own
	// session gets from the persona layer. A library write is checked against
	// it, so platform.export reaches the libraries platform.call
	// ("manage_resource") does. Nil resolves none: the roles alone decide.
	Authority Authority
}

// Authority resolves the persona roles act as and whether it is the
// administrator's.
type Authority func(roles []string) (persona string, admin bool)

// resolve applies a, or resolves nothing when a is nil.
func (a Authority) resolve(roles []string) (string, bool) {
	if a == nil {
		return "", false
	}
	return a(roles)
}

// ResourceLander lands one output in the managed resource at a path. It is the
// platform's managed-resource writer, narrowed to the one call this package
// makes, and it takes the acting identity explicitly: a run's writes go through
// the platform's own funnels rather than across the MCP middleware that would
// have put a principal on the context.
type ResourceLander interface {
	Land(
		ctx context.Context, dest toolkit.ResourceDestination,
		content io.Reader, contentType string, claims resource.Claims,
	) (*toolkit.ResourceLanding, error)
}

// ready reports whether an output can actually be written.
func (d ExportDeps) ready() bool {
	return d.Assets != nil && d.Versions != nil && d.S3 != nil && d.Bucket != ""
}

// Notifier queues one notification. It is the enqueue half of the email
// substrate, narrowed to the one call this package makes.
type Notifier interface {
	Notify(ctx context.Context, recipient, category string, p notification.Payload) (bool, error)
}

// FailurePoster sends a failed scheduled run's alert to the people,
// personas and channels the operator named (#1724, #2909), telling nobody in
// told again. scriptalert.Poster implements it.
type FailurePoster interface {
	Post(ctx context.Context, key string, p notification.Payload, told []string) (int, error)
}

// newNotifier builds the enqueue side of the notification substrate over db.
//
// It is built here rather than handed in because of when this package is
// assembled. The substrate's running handle (internal/platform/notifydelivery)
// belongs to the HTTP composition root and is constructed after the platform
// has started — by which time the run worker is already claiming — and a
// worker-only deployment may never build one at all. The enqueue side is
// stateless over the pool, so it is constructed where it is used; the rows it
// writes are drained by whichever replica runs the send worker, which is the
// same arrangement every other producer of notifications relies on.
func newNotifier(cfg Config) Notifier {
	if cfg.Notifier != nil {
		return cfg.Notifier
	}
	if cfg.DB == nil || cfg.NotificationsDisabled {
		return nil
	}
	return notification.NewEnqueuer(
		notifyprefs.NewPostgresStore(cfg.DB),
		notifyqueue.NewPostgresStore(cfg.DB),
		cfg.Daily)
}

// failureChannels is the poster a failed scheduled run's alert reaches the
// operator's channels through: the one supplied, or one built over the
// database and the same enqueuer the owner's email goes through.
func failureChannels(cfg Config, notifier Notifier) FailurePoster {
	if cfg.FailureChannels != nil {
		return cfg.FailureChannels
	}
	enq, ok := notifier.(*notification.Enqueuer)
	if !ok || cfg.DB == nil {
		return nil
	}
	return scriptalert.NewPoster(scriptalert.NewPostgresStore(cfg.DB),
		notifyalert.New(notifychannel.NewPostgresStore(cfg.DB), enq, cfg.Personas))
}

// failureIncidents is the store a script's failure incident is kept in: the
// one supplied, or the Postgres one over the database.
func failureIncidents(cfg Config) scriptincident.Store {
	if cfg.Incidents != nil {
		return cfg.Incidents
	}
	if cfg.DB == nil {
		return nil
	}
	return scriptincident.NewPostgresStore(cfg.DB)
}

// listenerControl narrows the LISTEN adapter to the two calls the handle makes,
// so the degraded-startup path is testable without a live Postgres. It mirrors
// notifydelivery, which needs the same seam for the same reason.
type listenerControl interface {
	Start(ctx context.Context) error
	Stop()
}

// Handle owns the running execution side.
//
// A handle with no worker is the split deployment's serving half: it still owns
// the queue, so run_script enqueues and waits exactly as it does on a
// single-binary replica, and nothing here ever claims. The listener goes with
// the worker, because waking a replica that will not claim buys nothing but a
// database connection.
type Handle struct {
	runs script.RunStore
	// export is what a draft allowed to write persists its outputs through
	// (#1822), the same dependencies a platform run's writer is built over.
	export    ExportDeps
	worker    *worker
	scheduler *scheduler
	listener  listenerControl
	// gate moves on the runs that wait on an approval (#2438).
	gate *scriptgate.Manager
	data eventLoop
	// closer releases the notification enqueuer this handle built, and is nil
	// when the notifier was supplied by the caller (whose lifecycle it is).
	closer func()
}

// New composes the execution side. It returns nil when there is nowhere to keep
// runs, because a run queue with no storage is not a degraded feature, it is no
// feature; every method here is nil-safe so the caller wires it unconditionally.
func New(cfg Config) *Handle {
	stores := cfg.stores()
	if stores.runs == nil {
		return nil
	}
	h := &Handle{runs: stores.runs, export: cfg.Export}
	scriptqueue.RegisterGauges(cfg.Metrics, stores.runs, stores.schedules)
	if cfg.WorkerDisabled {
		slog.Info("scripts: the run worker is off on this replica; queued runs wait for a worker deployment")
		return h
	}
	notifier := newNotifier(cfg)
	if enq, ok := notifier.(*notification.Enqueuer); ok && cfg.Notifier == nil {
		h.closer = enq.Close
	}
	h.gate, h.data = cfg.Gate, cfg.DataEvents
	h.worker = newWorker(workerConfig{
		runs:        stores.runs,
		scripts:     stores.scripts,
		versions:    stores.versions,
		runner:      newRunner(stores.runs, cfg),
		retention:   orDefaultRetention(cfg.RunRetention),
		recordings:  cfg.Recordings,
		notifier:    notifier,
		channels:    failureChannels(cfg, notifier),
		incidents:   failureIncidents(cfg),
		schedules:   stores.schedules,
		portalURL:   cfg.PortalURL,
		metrics:     cfg.Metrics,
		lease:       LeaseFor(cfg.Limits.WithDefaults().Timeout),
		admission:   cfg.Admission,
		maxReclaims: cfg.MaxReclaims,
		ready:       cfg.Ready,
	})
	// Materializing where the worker runs, for the same reason the listener
	// does: a replica that will not claim gains nothing by producing rows for
	// one that will.
	sched := schedulerConfig{
		schedules:    stores.schedules,
		scripts:      stores.scripts,
		versions:     stores.versions,
		environments: cfg.Environments,
		wake:         h.worker.Notify,
		metrics:      cfg.Metrics,
		interval:     materializeEvery(),
		told:         h.worker.notifyOutcome,
		ready:        cfg.Ready,
	}
	if cfg.DB != nil {
		sched.refusals = firestore.NewStore(cfg.DB)
	}
	h.scheduler = newScheduler(sched)
	if cfg.DSN != "" {
		h.listener = pglisten.New(cfg.DSN, scriptstore.NotifyChannel, h)
	}
	return h
}

// libraries is where a run's loads are read from: the configured source, or
// PostgreSQL over DB.
func (c Config) libraries() scriptlib.Source {
	if c.Libraries == nil && c.DB != nil {
		return scriptstore.New(c.DB)
	}
	return c.Libraries
}

// stores resolves the stores the execution side reads and writes, preferring
// what the caller supplied and falling back to PostgreSQL over DB. They come
// from one place so a caller cannot end up with a run queue in one store and
// the scripts it names in another.
//
// Schedules is the one that may legitimately be absent: an assembly with
// in-memory run, script, and version stores and no schedule store is the
// execution side with no scheduling, which the materializer reads as "this
// deployment does not schedule" rather than as a broken configuration.
func (c Config) stores() storeSet {
	runs, scripts, versions, schedules := c.Runs, c.Scripts, c.Versions, c.Schedules
	if c.DB != nil {
		store := scriptstore.New(c.DB)
		if runs == nil {
			runs = store
		}
		if scripts == nil {
			scripts = store
		}
		if versions == nil {
			versions = store
		}
		if schedules == nil {
			schedules = store
		}
	}
	if runs == nil || scripts == nil || versions == nil {
		return storeSet{}
	}
	return storeSet{runs: runs, scripts: scripts, versions: versions, schedules: schedules}
}

// storeSet is the resolved set of stores the execution side reads and writes.
// It is one value rather than four returns so a caller cannot pair them up
// wrongly, and so adding the next one does not change every call site.
type storeSet struct {
	runs      script.RunStore
	scripts   ScriptReader
	versions  VersionReader
	schedules script.ScheduleStore
}

// hoursPerDay converts a retention expressed in days to a duration.
const hoursPerDay = 24

// RetentionDays is scripts.run_retention_days as a duration, the default
// when zero or less.
func RetentionDays(days int) time.Duration {
	return orDefaultRetention(time.Duration(days) * hoursPerDay * time.Hour)
}

// orDefaultRetention applies the default when a deployment names no retention.
func orDefaultRetention(d time.Duration) time.Duration {
	if d <= 0 {
		return DefaultRunRetention
	}
	return d
}

// Runs exposes the queue so the tool surface can enqueue and follow runs
// without building a second store over the same table. Nil-safe.
func (h *Handle) Runs() script.RunStore {
	if h == nil {
		return nil
	}
	return h.runs
}

// Notify wakes the run worker without waiting for its poll tick. The queue's
// LISTEN adapter calls it on every pg_notify the store fires, which is how an
// enqueue on any replica reaches a worker on any other; a producer holding this
// handle can call it directly and skip the round trip. Nil-safe.
func (h *Handle) Notify() {
	if h == nil || h.worker == nil {
		return
	}
	h.worker.Notify()
}

// Start launches the run worker and, when configured, the LISTEN adapter that
// wakes it on enqueue. A LISTEN failure degrades to the worker's poll interval
// rather than failing startup: the wakeup is a latency optimization, and the
// poll is what makes the queue correct. Nil-safe.
func (h *Handle) Start(ctx context.Context) error {
	if h == nil || h.worker == nil {
		return nil
	}
	h.worker.Start(ctx)
	h.scheduler.Start(ctx)
	h.gate.Start(ctx)
	if h.data != nil {
		h.data.Start(ctx)
	}
	if h.listener != nil {
		if err := h.listener.Start(ctx); err != nil {
			slog.WarnContext(ctx, "scripts: run queue listener unavailable; falling back to polling", logKeyError, err)
			h.listener = nil
		}
	}
	return nil
}

// eventLoop enqueues runs until it is stopped.
type eventLoop interface {
	Start(ctx context.Context)
	Stop()
}

// Drain stops the worker claiming runs and waits, bounded by ctx, for the runs
// it is executing to finish (#2058). It is the first half of a shutdown, run
// while the HTTP server drains; Stop follows and releases what is still
// executing. Nil-safe.
func (h *Handle) Drain(ctx context.Context) error {
	if h == nil || h.worker == nil {
		return nil
	}
	if !h.worker.Drain(ctx) {
		slog.InfoContext(ctx, "scripts: runs still executing at the end of the drain; the stop releases them")
	}
	return nil
}

// Stop closes the listener and the materializer, then drains the worker inside
// whatever budget ctx carries: the run in flight finishes if it can and is
// released if it cannot.
//
// Both producers stop before the consumer. The listener goes first so nothing
// wakes a worker that is already draining, and the materializer goes with it so
// the shutdown budget is not spent executing a fire that arrived during it —
// the fire is not lost, because the schedule is not advanced until its run
// exists, so the replica that takes over materializes it. Nil-safe.
func (h *Handle) Stop(ctx context.Context) error {
	if h == nil {
		return nil
	}
	if h.listener != nil {
		h.listener.Stop()
	}
	h.scheduler.Stop()
	h.gate.Stop()
	if h.data != nil {
		h.data.Stop()
	}
	if h.worker != nil {
		h.worker.Stop(ctx)
	}
	if h.closer != nil {
		h.closer()
	}
	return nil
}
