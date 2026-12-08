// Package scriptlayer is the MCP surface of the managed-script feature: the
// manage_script tool and everything it needs to resolve, authorize, edit,
// validate, and dry-run a script.
//
// It owns the assembly (the Postgres-backed script store) and the tool, and it
// depends on pkg/script for the domain rules and internal/platform/scriptrun
// for the engine. Nothing here decides what Starlark means and nothing here
// re-implements the edit gate; both live one layer down, so the tool is a
// translation from MCP arguments into domain calls.
//
// The MCP server is captured at RegisterTool rather than at construction: the
// store must exist early, while the server exists only once the platform has
// assembled it, and run_draft needs that server to open its in-memory session.
package scriptlayer

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/apireadop"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epcmd"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epwire"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/notifylayer"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptbgdraft"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptdraft"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptfind"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptindex"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/handlercmd"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptpending"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec/recstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrename"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptshare"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsrc"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/toolanswer"
	"github.com/txn2/mcp-data-platform/pkg/indexjobs"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Config carries the resolved values the owner needs to assemble the script
// layer. The caller translates its own config into this shape so this package
// stays free of the platform's config types.
type Config struct {
	// DB backs the script store; nil leaves the store nil and manage_script
	// unregistered (there is nowhere to keep a script).
	DB *sql.DB
	// Store, when non-nil, is used directly instead of building a Postgres
	// store from DB. Production passes DB and leaves this nil.
	Store script.Store
	// Runs is the run queue run_script enqueues onto and the run history the
	// run commands read. nil leaves run_script unregistered, which is the
	// correct shape for a deployment that cannot execute scripts at all.
	Runs script.RunStore
	// Destinations is the deployment's configured bucket destinations, which a
	// draft run resolves platform.export names against exactly as a platform
	// run does.
	Destinations []script.Destination
	// Toolkits is the live toolkit registry a draft's write barrier reads the
	// api gateway's operation ids and an MCP gateway's proxied-tool
	// declarations through (#1664). Nil leaves the barrier classifying from
	// its declared table alone, which refuses both of those forms.
	Toolkits scriptdraft.ToolkitLister
	// DraftExports builds the writer a draft run with allow_writes persists
	// its exports through (#1822). Nil leaves every draft export a preview.
	DraftExports scriptdraft.Exports
	// RunLimits are the ceilings a platform run executes under on this
	// deployment, which the help reports so an author sizes a script against
	// the limits it will actually meet (#1843). Zero fields are the defaults.
	RunLimits scriptrun.PlatformLimits
	// Recordings keeps what each run and draft's host calls were answered, for
	// a script's tests and a save's replay (#1939, #1942). Nil builds one over
	// DB.
	Recordings scriptrec.Store
	// Sources reads the managed-resource text a save names by source_ref and
	// a script loads with load("res:...") (#2113, #2114). Nil refuses both.
	Sources *scriptsrc.Reader
	// Pending keeps a refused create to patch (#2114). Nil builds one over DB.
	Pending scriptpending.Store
	// Changes keeps refused changes to saved scripts (#2919) and Names finds
	// a script by name whoever owns it (#2941); nil builds each over DB.
	Changes scriptpending.Changes
	Names   scriptfind.Names
	// DraftLimit is scripts.draft (#2117): how long an administrator's draft
	// may run, a long one kept in the background over DB.
	DraftLimit scriptbgdraft.Config
	// Endpoints is the assembled endpoint feature (#2170): its commands carry
	// manage_script's endpoint commands out and name a script's endpoint to
	// the save gate, and the rest is what Endpoints hands the HTTP surface.
	// Nil answers the commands as unavailable.
	Endpoints *epwire.Endpoints
}

// Handle owns the assembled script layer. All accessors are nil-safe, so a
// deployment without a database holds a Handle that registers nothing.
type Handle struct {
	// draftIn resolves the application a draft of a script not yet its part
	// runs in (#2709): its id and connection. Nil refuses the argument.
	draftIn func(ctx context.Context, ref, email string, admin bool) (id, connection string, err error)
	// partFindings is what a save newly gives its application to find (#2540).
	partFindings func(ctx context.Context, scriptID string, before int) []string
	// renamer renames a script for update rename_to (#2875); nil refuses it.
	renamer *scriptrename.Renamer
	store   script.Store
	// sources reads resource text (#2113, #2114); pending keeps a refused
	// create to patch (#2114). Either may be nil.
	sources    *scriptsrc.Reader
	pending    scriptpending.Store
	changes    scriptpending.Changes
	names      scriptfind.Names
	readOps    *apireadop.Store // api operations a draft may make (#2921)
	longDrafts *scriptbgdraft.Launcher
	// versions is the same store narrowed to its version contract, held
	// separately because run_script must load the code the execution gate
	// points at and a store without versioning cannot answer that.
	versions script.VersionStore
	// schedules is the same store narrowed to its schedule contract, nil where
	// the deployment has no database and so nothing to schedule with.
	schedules script.ScheduleStore
	// states is the same store narrowed to its state contract (#1537), nil
	// where the deployment has no database and so nothing to carry between
	// runs.
	states script.StateStore
	runs   script.RunStore
	// server is the assembled MCP server, captured at RegisterTool. run_draft
	// opens an in-memory session against it so a draft's platform calls cross
	// the same middleware chain an agent's calls cross.
	server *mcp.Server
	// destinations is the configured bucket destination set draft runs resolve
	// export names against.
	destinations []script.Destination
	// toolkits is the live toolkit registry a draft's write barrier reads the
	// connection-dependent half of its classification through.
	toolkits scriptdraft.ToolkitLister
	// draftExports builds the writer a draft allowed to write exports through.
	draftExports scriptdraft.Exports
	// runLimits are a platform run's ceilings, reported by the help.
	runLimits scriptrun.PlatformLimits
	// indexProducer is the write-path index-job producer the Postgres script
	// store was built with, so a created or re-described script enters ranked
	// search without waiting for the reconciler (#1370). Nil when the layer was
	// handed a store rather than building one, since that store's write path is
	// the caller's to wire.
	indexProducer *indexjobs.Producer
	// recordings keeps runs' and drafts' recordings, and gate is what every
	// save of a script's source crosses (#1939, #1940, #1942).
	recordings scriptrec.Store
	gate       *scriptsave.Gate
	endpoints  *epwire.Endpoints
	// handlers carries out the handler commands (#2441); nil with no
	// database.
	handlers *scripthandler.Service
	// callTester answers handler_test (#2436); nil until the tool-call
	// handlers are wired.
	callTester handlercmd.Tester
	// callHandlers is the tool-call handlers' runtime (#2436).
	callHandlers *callrun.Runtime
}

// SetCallHandlers keeps the tool-call handlers' runtime, which the platform
// places in the tools/call chain and starts with its lifecycle (#2436).
func (h *Handle) SetCallHandlers(rt *callrun.Runtime) {
	if h != nil {
		h.callHandlers = rt
	}
}

// CallHandlers is the tool-call handlers' runtime, nil with none.
func (h *Handle) CallHandlers() *callrun.Runtime {
	if h == nil {
		return nil
	}
	return h.callHandlers
}

// SetCallTester installs what handler_test asks.
func (h *Handle) SetCallTester(t handlercmd.Tester) {
	if h != nil {
		h.callTester = t
	}
}

// New assembles the script layer.
func New(cfg Config) *Handle {
	h := &Handle{
		store: cfg.Store, runs: cfg.Runs,
		destinations: cfg.Destinations,
		toolkits:     cfg.Toolkits, draftExports: cfg.DraftExports,
		runLimits: cfg.RunLimits.WithDefaults(),
	}
	if h.store == nil && cfg.DB != nil {
		h.indexProducer = indexjobs.NewProducer(scriptindex.SourceKind)
		h.store = scriptstore.New(cfg.DB, indexjobs.WithProducer(h.indexProducer))
	}
	h.recordings = cfg.Recordings
	if h.recordings == nil && cfg.DB != nil {
		h.recordings = recstore.New(cfg.DB)
	}
	h.sources, h.pending = cfg.Sources, cfg.Pending
	h.longDrafts = scriptbgdraft.NewLauncher(scriptbgdraft.NewStore(cfg.DB), cfg.DraftLimit)
	h.names, h.changes, h.readOps = cfg.Names, cfg.Changes, &apireadop.Store{DB: cfg.DB}
	if cfg.DB != nil {
		kept := scriptpending.NewPostgres(cfg.DB)
		if h.pending == nil {
			h.pending = kept
		}
		h.names, h.changes = scriptfind.Postgres{DB: cfg.DB}, kept
	}
	h.gate = &scriptsave.Gate{
		Recordings: h.recordings, Destinations: cfg.Destinations, MaxMemoryBytes: h.runLimits.MaxMemoryBytes,
		Contracts:   toolanswer.Live{Kits: cfg.Toolkits, Extra: notifylayer.AnswerContracts()},
		CannotServe: scriptsave.PassthroughConnections{Kits: cfg.Toolkits}.CannotServe, Resources: cfg.Sources,
	}
	h.endpoints = cfg.Endpoints
	var commands *epcmd.Handler
	if h.endpoints != nil {
		commands = h.endpoints.Commands
	}
	if h.handlers = scripthandler.New(cfg.DB, commands, h.store, cfg.Toolkits); h.handlers != nil {
		h.gate.Handlers = h.handlers.Check
		h.gate.HandlersSaved = h.handlers.VersionSaved
		if h.endpoints != nil && h.endpoints.Approvals != nil {
			h.handlers.Approvals = h.endpoints.Approvals
			h.handlers.Versions = scripthandler.ApprovalVersions{Approvals: h.endpoints.Approvals}
		}
	}
	h.gate.Libraries, _ = h.store.(scriptlib.Source)
	h.gate.Shared, _ = h.store.(scriptshare.Sources)
	h.versions, _ = h.store.(script.VersionStore)
	h.schedules, _ = h.store.(script.ScheduleStore)
	h.states, _ = h.store.(script.StateStore)
	return h
}

// Handlers is the handler service the handler commands carry out (#2441),
// which the portal and an application import act through too; nil with no
// database.
func (h *Handle) Handlers() *scripthandler.Service { return h.handlers }

// SaveGate is the gate sources are saved through; an import uses it too (#2476).
func (h *Handle) SaveGate() *scriptsave.Gate { return h.gate }

// HasStore reports whether the layer has a script store, which is the condition
// under which it registers manage_script and run_script. Callers
// enumerating the platform's own tools ask this rather than assuming the tools
// exist, so a no-database deployment is not credited with them.
func (h *Handle) HasStore() bool {
	return h != nil && h.store != nil
}

// IndexProducer returns the write-path index-job producer behind the managed-
// script store, or nil on a deployment with no database. The composition root
// hands it to the index queue, which binds it once the scripts consumer is
// registered; until then, and forever where no worker runs, NotifyWrite is a
// no-op and the reconciler is the only route to the index.
func (h *Handle) IndexProducer() *indexjobs.Producer {
	if h == nil {
		return nil
	}
	return h.indexProducer
}

// resolveEmail returns the identity a script is owned by and compared against:
// the caller's email, their user id when the credential carries no email, and
// "anonymous" only when there is no identity at all.
//
// The user-id fallback is load-bearing: an OIDC token with no email claim
// would otherwise give every such caller the same "anonymous" owner string,
// and two people would read, edit and run each other's scripts.
//
// "anonymous" means no identity was presented (a deployment with no
// authenticator); a script owned by it matches nobody but an admin once callers
// are identified, which fails closed.
func resolveEmail(ctx context.Context) string {
	pc := middleware.GetPlatformContext(ctx)
	if pc != nil && pc.UserEmail != "" {
		return pc.UserEmail
	}
	if pc != nil && pc.UserID != "" {
		return pc.UserID
	}
	return "anonymous"
}

// callerAuthor resolves who is writing a version and the authority they hold
// while writing it.
//
// The roles half is the load-bearing part. Every version records the roles its
// author held, and a run of that version presents exactly those roles — so
// what a script can do unattended is capped, at authoring time, by what the
// person writing it could do. A caller with no PlatformContext (a store-level
// test, an unauthenticated path) authors with no roles, which produces a
// version whose runs resolve to the deny-all persona rather than one that
// quietly inherits someone else's authority.
func callerAuthor(ctx context.Context) script.Author {
	author := script.Author{Email: resolveEmail(ctx), Roles: []string{}}
	if pc := middleware.GetPlatformContext(ctx); pc != nil {
		author.Subject, author.Roles = pc.UserID, append(author.Roles, pc.Roles...)
	}
	return author
}

// isAdminPersona reports whether the caller holds the admin persona: the
// tool-call middleware's one admin rule, never the persona's name alone
// (#2257).
func (h *Handle) isAdminPersona(ctx context.Context) bool {
	pc := middleware.GetPlatformContext(ctx)
	return pc != nil && pc.IsAdmin
}

// errNotYours refuses a command that acts on a script, or reads its runs or
// state, when the caller named someone else's. Reading a script's definition
// is open to everyone signed in, here and through search and fetch (#1866,
// #2027); acting on it is its owner's and an administrator's.
var errNotYours = errors.New("only a script's owner or an administrator can run, schedule, change or read the runs " +
	"and state of it; its definition is readable by everyone with command=get, get_content, outline, stats, locate, " +
	"diff, versions or list, and through search and fetch")

// refuseReentrantRun refuses a run asked for from inside a run, naming what was
// asked for.
//
// This is a runaway-work guard, not an authorization rule. A script may call
// every tool its author's persona authorizes (#1419), and run_script is one of
// them — but a script that starts a run can start a script that starts a run,
// and while Starlark has no while and no recursion, so a single run cannot
// loop, a cycle ACROSS runs has nothing to stop it. It would also deadlock on
// the way there: a run waiting on a run it queued holds one of the worker's
// slots while it waits (internal/platform/scriptexec/worker.go), and once the
// waiters hold every slot a replica admits, nothing is left to execute the
// runs they wait on.
//
// The signal is PlatformContext.Source, which the run layer sets to
// SourceScript for every call a run makes, so the guard covers a platform run
// and a draft alike and needs nothing threaded through the interpreter.
func refuseReentrantRun(ctx context.Context, what string) *mcp.CallToolResult {
	if !insideRun(ctx) {
		return nil
	}
	return errorResult(what + " cannot be called from inside a script run: a run waiting on a run it started " +
		"holds a worker slot while it waits, and runs waiting on each other can hold every slot there is. " +
		"Do the work in this script, or give the second script its own schedule.")
}

// refuseScriptAuthoring refuses a command that would author, edit, delete or
// schedule a script when it was issued from inside a run. See
// scriptWritingCommands for why the surface is closed to a run rather than
// merely the two execution verbs.
func refuseScriptAuthoring(ctx context.Context, what string) *mcp.CallToolResult {
	if !insideRun(ctx) {
		return nil
	}
	return errorResult(what + " cannot be called from inside a script run: a run may read the script " +
		"surface but never change what exists or what will execute. A script that could write a script " +
		"could schedule unbounded work, and a script that could edit itself would capture the roles it " +
		"is running with as a new version's authority. Make the change from your own session.")
}

// insideRun reports whether the current call is one a managed-script run made.
// The signal is PlatformContext.Source, which the run layer sets to
// SourceScript for every call a run makes, so it covers a platform run and a
// draft alike and needs nothing threaded through the interpreter.
func insideRun(ctx context.Context) bool {
	pc := middleware.GetPlatformContext(ctx)
	return pc != nil && pc.Source == middleware.SourceScript
}

// Endpoints is the assembled endpoint feature, nil on a nil Handle or a
// deployment with no database.
func (h *Handle) Endpoints() *epwire.Endpoints {
	if h == nil {
		return nil
	}
	return h.endpoints
}

// DraftExports is the writer a draft allowed to write persists its exports
// through, for the other surface that runs drafts (the portal editor) to run
// them the way manage_script does (#1822). Nil on a nil Handle.
func (h *Handle) DraftExports() scriptdraft.Exports {
	if h == nil {
		return nil
	}
	return h.draftExports
}

// viewable resolves the script a read of its definition names: get, the
// content verbs, versions and diff. A script is how a resource or asset was
// produced, and knowledge pages cite scripts, so its definition -- the source
// included -- is readable by every authenticated caller (#1866), who need not
// know whose it is (#2941).
func (h *Handle) viewable(ctx context.Context, input manageScriptInput) (*script.Script, *mcp.CallToolResult) {
	sc, _, errResult := h.lookup(ctx, input)
	return sc, errResult
}

// owned resolves the script a command that acts on it names -- a run, a
// schedule, its state, its runs -- and checks the caller is its owner or an
// administrator. A script is personal: what it does, it does with its
// author's roles, so acting on it stays with the author.
func (h *Handle) owned(ctx context.Context, input manageScriptInput) (*script.Script, *mcp.CallToolResult) {
	if input.OwnerEmail != "" && input.OwnerEmail != resolveEmail(ctx) && !h.isAdminPersona(ctx) {
		return nil, errorResult(errNotYours.Error())
	}
	sc, _, errResult := h.lookup(ctx, input)
	if errResult != nil {
		return nil, errResult
	}
	if !h.ownsOrAdmin(ctx, sc) {
		return nil, errorResult(scriptfind.NotYours(sc.Name, sc.OwnerEmail, errNotYours.Error()))
	}
	return sc, nil
}

// editable resolves the script a mutation names and checks the caller may
// change it. Someone else's script is changed only when the call names whose
// it is, or the script by reference (#2941): a name alone could be anybody's.
func (h *Handle) editable(ctx context.Context, input manageScriptInput) (*script.Script, *mcp.CallToolResult) {
	sc, byName, errResult := h.lookup(ctx, input)
	if errResult == nil && byName {
		return nil, errorResult(scriptfind.NameOwner(sc.Name, sc.OwnerEmail))
	}
	return h.owned(ctx, input)
}

// lookup resolves the script input names, or answers why it cannot. The
// caller's own script of the name wins; with no owner named, another person's
// is found when one alone has it, and byName is then true (#2941).
func (h *Handle) lookup(ctx context.Context, input manageScriptInput) (sc *script.Script, byName bool, errResult *mcp.CallToolResult) {
	if input.Name == "" {
		return nil, false, errorResult("name is required")
	}
	sc, err := h.named(ctx, input)
	if err == nil && sc == nil && input.OwnerEmail == "" && h.names != nil && !scriptfind.IsReference(input.Name) {
		byName = true
		sc, errResult, err = h.anyones(ctx, input.Name)
	}
	if errResult != nil {
		return nil, false, errResult
	}
	if err != nil {
		slog.ErrorContext(ctx, "failed to look up a script", logKeyError, logsan.SanitizeForLog(err.Error()))
		return nil, false, errorResult("failed to look up the script")
	}
	if sc == nil {
		return nil, false, errorResult(fmt.Sprintf("script %q not found", input.Name))
	}
	return sc, byName, nil
}

// anyones is the one script of a name, whoever owns it: nil for none, and
// refused when several people have one.
func (h *Handle) anyones(ctx context.Context, name string) (*script.Script, *mcp.CallToolResult, error) {
	found, err := h.names.Named(ctx, name)
	if err != nil || len(found) == 0 {
		return nil, nil, err //nolint:wrapcheck // the caller logs it
	}
	if len(found) > 1 {
		return nil, errorResult(scriptfind.Several(name, found)), nil
	}
	sc, err := h.store.GetByID(ctx, found[0].ID)
	return sc, nil, err //nolint:wrapcheck // the caller logs it
}

// named reads the script input names by reference, or under the owner it
// names, the caller when it names none. Nil when nothing matches.
func (h *Handle) named(ctx context.Context, input manageScriptInput) (*script.Script, error) {
	if scriptfind.IsReference(input.Name) {
		id := scriptfind.ID(input.Name)
		if id == "" {
			return nil, nil //nolint:nilnil // a malformed reference names no script
		}
		return h.store.GetByID(ctx, id) //nolint:wrapcheck // the caller logs it
	}
	return h.store.GetByName(ctx, cmp.Or(input.OwnerEmail, resolveEmail(ctx)), input.Name) //nolint:wrapcheck // the caller logs it
}

// ownsOrAdmin reports whether the caller may act on sc, for a read that shows
// the owner more than it shows everyone else.
func (h *Handle) ownsOrAdmin(ctx context.Context, sc *script.Script) bool {
	return h.isAdminPersona(ctx) || sc.OwnedBy(resolveEmail(ctx))
}

// SetPartFindings installs the findings a save of a script over a version
// introduced in its application (#2540).
// SetDraftApplications wires the application a run_draft names (#2709).
func (h *Handle) SetDraftApplications(f func(ctx context.Context, ref, email string, admin bool) (id, connection string, err error)) {
	h.draftIn = f
}

func (h *Handle) SetPartFindings(f func(ctx context.Context, scriptID string, before int) []string) {
	h.partFindings = f
}
