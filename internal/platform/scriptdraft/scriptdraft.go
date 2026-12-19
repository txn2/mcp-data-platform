// Package scriptdraft executes a managed script's draft under the identity of
// the person asking for it.
//
// It introduces no authority. The run opens an in-memory MCP session carrying
// the caller's own identity, so every platform call it makes is authenticated,
// authorized, rate limited, and audited exactly as the same call typed by that
// person directly would be: there is nothing reachable through a draft run that
// its caller could not already reach by calling the tools themselves. What it
// adds is the loop — real interpreter errors, real rows, real shapes — so a
// script is finished before it is saved as the version that runs.
//
// It is deliberately NOT a way around the execution gate. It runs under tighter
// limits than a platform run will, and by default it persists nothing: the
// three named helpers preview, and every other write a script makes goes
// through platform.call and is stopped by the engine's write barrier (#1664).
// A caller who wants the writes asks for them: the barrier lifts, platform.export
// writes through the writer a platform run uses (#1822), and the outcome lists
// what the run persisted.
//
// The package exists because there are two surfaces that ask for a draft run —
// the manage_script tool an agent calls and the editor its owner works in
// (#1364) — and exactly one of them may decide what a draft run is. The
// identity is the caller's in both cases; the difference between them is only
// where that identity was read from.
package scriptdraft

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptdialect"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlive"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptopts"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptprofile"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptres"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsrc"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/script"
	pkgsession "github.com/txn2/mcp-data-platform/pkg/session"
)

// clientLabel names the draft's client in the MCP handshake, so a draft run and
// a platform one are distinguishable in logs.
const clientLabel = "script-draft"

// Concurrency bound.
//
// A run holds a Starlark heap the interpreter cannot cap, so the number of
// concurrent runs is the one lever that bounds the memory a pathological script
// can reach. The platform-run worker takes that lever by executing one run at a
// time per replica; a draft run has no queue in front of it, and since #1364 it
// is reachable from a form in a browser rather than only from a tool call.
//
// The bound here is therefore small rather than one: an author iterating is
// interactive work, and serializing every author in a deployment behind one
// interpreter would make the loop unusable for the second person to press the
// button. A request that cannot get a slot within the wait answers rather than
// queueing, because the person is waiting on it.
const (
	maxConcurrentDrafts = 4
	slotWait            = 5 * time.Second
)

// ErrBusy marks a draft refused because this replica is already running as many
// as it will. It is a sentinel so an HTTP surface can answer 503 with a retry
// rather than reporting the platform as broken.
var ErrBusy = errors.New("too many draft runs are already executing; try again in a moment")

// Identity is the person a draft executes as. It is copied from a caller the
// platform has already authenticated — never synthesized here — which is what
// makes the no-new-authority property structural rather than a promise.
type Identity struct {
	UserID   string
	Email    string
	Roles    []string
	AuthType string
	Claims   map[string]any
	// Resources is the caller as the managed-resource rules read them, which
	// a res: load reads its file under (#2113). Nil reads it under the roles
	// above, with no persona.
	Resources *resource.Claims
}

// Request is one draft execution: the code, what to call it, and the values it
// binds.
type Request struct {
	// Source is the Starlark to execute. It is passed explicitly rather than
	// read from a record because the editor's whole purpose is running an edit
	// that has not been saved.
	Source string
	// Name labels the script in tracebacks.
	Name string
	// Script is the record the draft runs as, which an export allowed to write
	// files its outputs under: the saved script, or for a draft of one not yet
	// saved, a record carrying only the name it will be saved under (#1822).
	// Nil previews every export whatever AllowWrites says.
	Script *script.Script
	// Params is the already-bound parameter set. Binding is the domain's
	// (script.BindParams) and happens before a Runner is involved, so a draft
	// and a platform run bind by one rule.
	Params map[string]any
	// State is the script's live state, read by the caller, handed to the
	// draft as run.state (#1537). A draft reads what a platform run created
	// now would read, and writes nothing back: what it would have saved is on
	// the outcome's result.
	State    map[string]any
	Identity Identity
	// AllowWrites lifts the engine's write barrier, letting the draft persist
	// through platform.call for real (#1664).
	//
	// It is off by default because a draft is a rehearsal: an author drafting
	// an ingestion script wants to exercise the landing pipeline without
	// landing, and a draft that forgot to ask for it left resources,
	// registrations and assets behind with no run record. It exists because the
	// rehearsal has a limit — a pipeline whose next step reads what the last
	// one created cannot be exercised without the create — and the person
	// making that call is the one who owns what it writes.
	AllowWrites bool
	// Application and ApplicationConnection are the application a draft of a
	// script not yet its part runs in, and the connection its schema is on
	// (#2709): its statements there log in as the application's run role in
	// its first environment. Empty leaves it to the script's own application.
	Application, ApplicationConnection string
	// Long is a background draft (#2117): the id it was started under, the
	// reporter get_run reads its log and progress from, and how long it may
	// run. The zero value is an inline draft held to scriptrun.DraftTimeout.
	Long Long
	// Handler calls one of the script's functions in place of main(): a
	// form's preview calls form_spec(req) and form_submit(req, values)
	// (#2494). Nil runs main(). A draft calling a handler is not recorded:
	// its arguments are a submission, which can carry sensitive values.
	Handler *scriptdialect.Handler
}

// Long is what a draft longer than the inline wait runs with (#2117).
type Long struct {
	RunID   string
	Live    *scriptlive.Live
	Timeout time.Duration
}

// Outcome is what one draft execution did. Failure is a normal outcome and is
// carried here rather than returned as an error: a failed draft's log is the
// whole reason to have run it.
type Outcome struct {
	// RunID identifies the run, and is also the session id every audit row the
	// run produced carries.
	RunID string
	// Result is the engine's record of the execution, present even when the
	// script failed.
	Result *scriptrun.Result
	// Err is the script's own failure — a Starlark error, a refused host call,
	// or a limit — and nil when it succeeded.
	Err error
	// AllowWrites is whether the draft was run with its writes allowed, which
	// decides what Persisted says it did.
	AllowWrites bool
	// Environment is the application environment the draft ran in, the first
	// one of its application (#3068); empty outside an application.
	Environment string
	// Recorded is true when the draft's host calls and their answers were
	// kept (#1939): a test replays it as testing.replay(RunID).
	Recorded bool
	// Stored is true for a background draft, whose report is kept for get_run.
	Stored bool
}

// Failed reports whether the script itself failed.
func (o *Outcome) Failed() bool { return o != nil && o.Err != nil }

// Runner executes drafts against an assembled MCP server.
type Runner struct {
	server *mcp.Server
	// destinations is the configured bucket destination set export names
	// resolve against.
	destinations []script.Destination
	// classifier decides which of a draft's platform.call calls persist
	// (livewrite.Classifier); no draft runs without one.
	classifier *toolwrite.Classifier
	// environments resolves the application environment a draft runs in.
	environments appenv.DraftResolver
	// slots bounds concurrent executions on this replica. A buffered channel
	// rather than a mutex because a caller must be able to give up waiting.
	slots chan struct{}
	// now pins the fire time handed to the script. It is a field so a test can
	// assert on what a draft reads as run.fire_time.
	now func() time.Time
	// exports builds the writer a draft allowed to write exports through
	// (#1822). Nil previews every export, which is what a deployment with no
	// store for outputs can honestly do.
	exports Exports
	// memoryBudget is the memory one draft may hold (#1861), the same budget a
	// platform run on this replica meets: a draft runs on a serving replica,
	// where an out-of-memory kill costs every session on it. Zero sets none.
	memoryBudget int64
	// statementCeiling is the most a draft's statement may ask for with
	// timeout_seconds (scripts.sql.max_timeout_seconds, #2073); zero is the
	// tools' own cap.
	statementCeiling time.Duration
	// tokens answers platform.mint_token and platform.verify_token (#2175).
	tokens *scripttoken.Issuer
	// scanner answers platform.scan (#3032).
	scanner *filescan.Scanner
	// recordings keeps what each draft's host calls were answered, for the
	// script's tests to replay (#1939). Nil keeps nothing.
	recordings scriptrec.Store
	// keeps decides what a recording keeps of an API call's arguments (#3183);
	// nil keeps none.
	keeps callargs.Policy
	// libraries is where a draft's loads are read from (#1941).
	libraries scriptlib.Source
	// resources reads the files a draft loads as text (#2113); nil refuses them.
	resources *scriptsrc.Reader
}

// WithResources returns the Runner reading the files a draft loads with
// load("res:...") (#2113), as they are now under the caller's access.
func (r *Runner) WithResources(src *scriptsrc.Reader) *Runner {
	r.resources = src
	return r
}

// resourceClaims is the caller a draft's res: loads are read under.
func resourceClaims(id Identity) *resource.Claims {
	if id.Resources != nil {
		return id.Resources
	}
	c := resource.BuildClaims(id.UserID, id.Email, "", id.Roles, false)
	return &c
}

// draftLibraries is where a draft reads its loads: each file at the version
// it has as the draft starts, which its recording keeps, under the caller's
// access.
func (r *Runner) draftLibraries(ctx context.Context, req Request) scriptlib.Source {
	claims := resourceClaims(req.Identity)
	return scriptres.With(r.libraries, r.resources, scriptres.Current(ctx, r.resources, req.Source, *claims), claims)
}

// WithLibraries returns the Runner reading the libraries a draft loads from
// src, the source a run and a test read.
func (r *Runner) WithLibraries(src scriptlib.Source) *Runner {
	if r != nil {
		r.libraries = src
	}
	return r
}

// WithTokens returns the Runner answering the tokens a draft mints and
// verifies (#2175); without it the two members refuse.
func (r *Runner) WithTokens(tokens *scripttoken.Issuer) *Runner {
	if r != nil {
		r.tokens = tokens
	}
	return r
}

// WithScanner returns the Runner answering platform.scan with the deployment's
// file scanner (#3032); without it there is none.
func (r *Runner) WithScanner(scanner *filescan.Scanner) *Runner {
	if r != nil {
		r.scanner = scanner
	}
	return r
}

// WithRecordings returns the Runner keeping each draft's recording in store.
func (r *Runner) WithRecordings(store scriptrec.Store) *Runner {
	if r != nil {
		r.recordings = store
	}
	return r
}

// WithCallArguments returns the Runner keeping in a draft's recording what
// keeps answers of an API call's arguments (#3183); without it none are kept.
func (r *Runner) WithCallArguments(keeps callargs.Policy) *Runner {
	if r != nil {
		r.keeps = keeps
	}
	return r
}

// WithMemoryBudget returns the Runner with the memory one draft may hold.
func (r *Runner) WithMemoryBudget(budget int64) *Runner {
	if r != nil {
		r.memoryBudget = budget
	}
	return r
}

// WithStatementCeiling returns the Runner with the most a draft's statement
// may ask for with timeout_seconds.
func (r *Runner) WithStatementCeiling(ceiling time.Duration) *Runner {
	if r != nil {
		r.statementCeiling = ceiling
	}
	return r
}

// Exports builds the writer one draft's outputs are persisted through when its
// caller asked for the writes. The composition root supplies it, over the
// same stores a platform run writes to.
type Exports func(Target) scriptrun.Exporter

// Target is the draft an Exports writer serves.
type Target struct {
	Script   *script.Script
	RunID    string
	Identity Identity
	Caller   scriptrun.Caller
}

// WithExports returns the Runner with the writer a draft allowed to write
// persists its outputs through. Both surfaces that reach a draft pass through
// here, so whether an allowed draft writes its exports is one decision.
func (r *Runner) WithExports(exports Exports) *Runner {
	if r != nil {
		r.exports = exports
	}
	return r
}

// New builds a Runner over the assembled server. destinations is the
// deployment's configured bucket destination set, resolved by a draft exactly
// as a platform run resolves it, so a destination a real run would refuse
// fails while the author is iterating. A nil server yields a Runner that
// refuses every request, which is the honest shape for a deployment with no
// server to run against. classifier is what its write barrier decides with,
// the one every execution that refuses writes is given (livewrite.Classifier);
// a Runner with none refuses every draft (#3070).
func New(server *mcp.Server, destinations []script.Destination, classifier *toolwrite.Classifier) *Runner {
	return &Runner{
		server:       server,
		destinations: destinations,
		classifier:   classifier,
		slots:        make(chan struct{}, maxConcurrentDrafts),
		now:          func() time.Time { return time.Now().UTC() },
	}
}

// WithEnvironments returns the Runner resolving the application environment a
// draft runs in (#3068); nil, for a deployment that keeps no applications,
// runs every draft in none.
func (r *Runner) WithEnvironments(environments appenv.DraftResolver) *Runner {
	if r != nil {
		r.environments = environments
	}
	return r
}

// ErrNoIdentity marks a draft request carrying nobody to run as. A draft has no
// identity of its own, so there is nothing to fall back to.
var ErrNoIdentity = errors.New("a draft run needs an authenticated caller to run as")

// Run executes one draft and returns its outcome.
//
// The returned error is the platform's — no server, no identity, a session that
// could not be opened. The script's own failure is in the outcome.
func (r *Runner) Run(ctx context.Context, req Request) (*Outcome, error) {
	if r == nil || r.server == nil {
		return nil, errors.New("script execution is unavailable on this deployment")
	}
	if req.Application != "" {
		ctx = scriptsession.WithRunAs(ctx, req.Application, req.ApplicationConnection)
	}
	if req.Identity.UserID == "" {
		return nil, ErrNoIdentity
	}
	// The run id is minted BEFORE the session, because it IS the session: it is
	// threaded onto the session context so every platform call the run makes
	// records the same session id in audit. Without it a run issuing three
	// queries would write three unrelated ids and nothing would group them, and
	// the id handed back would appear in no audit row at all.
	runID := req.Long.RunID
	if runID == "" {
		var err error
		if runID, err = pkgsession.GenerateScriptSessionID(); err != nil {
			return nil, fmt.Errorf("minting a run id: %w", err)
		}
	}
	environment, variables, err := appenv.ForDraft(ctx, r.environments, draftScriptID(req), req.Application)
	if err != nil {
		return nil, fmt.Errorf("a draft runs in its application's first environment: %w", err)
	}
	release, err := r.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	// A draft of a saved script runs as the script does on an application
	// database: as its application's run role (#2539).
	if !req.AllowWrites {
		ctx = scriptsession.WithNoWrites(ctx)
	}
	caller, cleanup, err := r.connect(scriptsession.WithScript(ctx, draftScriptID(req)), runID, req.Identity)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	opts, err := r.options(ctx, req, runID, caller, scriptopts.In(environment, variables))
	if err != nil {
		return nil, err
	}
	var rec *scriptrec.Recorder
	if req.Handler != nil {
		opts.Handler = req.Handler
	} else {
		rec = r.record(&opts)
	}
	result, runErr := scriptrun.Run(ctx, opts)
	out := &Outcome{RunID: runID, Result: result, Err: runErr, AllowWrites: req.AllowWrites, Environment: environment, Stored: req.Long.RunID != ""}
	if rec != nil {
		meta := scriptrec.Meta{
			RunID: runID, ScriptName: req.Name, Kind: scriptrec.KindDraft,
			RecordedBy: req.Identity.Email, SourceSHA256: scriptrec.SourceHash(req.Source), Succeeded: runErr == nil,
		}
		if req.Script != nil {
			meta.ScriptID = req.Script.ID
		}
		out.Recorded = rec.SaveTo(ctx, r.recordings, meta)
	}
	return out, nil
}

// options is what a draft runs with: a draft's limits, the writer and the
// barrier its caller asked for, and the environment it runs in.
func (r *Runner) options(ctx context.Context, req Request, runID string, caller scriptrun.Caller, env scriptopts.Environment) (scriptrun.Options, error) {
	limits := scriptrun.Options{
		MaxMemoryBytes: r.memoryBudget, MaxStatementTimeout: r.statementCeiling, Timeout: req.Long.Timeout,
	}
	if req.Long.Timeout > scriptrun.DraftTimeout {
		// A long draft is held to a platform run's step budget, which is what
		// lets it get as far as its time limit does.
		limits.MaxSteps = scriptrun.RunMaxSteps
	}
	opts, err := scriptopts.Compose(limits, scriptopts.Execution{
		Source: req.Source, Name: req.Name, RunID: runID,
		// The fire time is pinned here, once, and handed to the script as
		// run.fire_time: even a draft never reads a clock, so what an author
		// verifies in the loop is what a scheduled run will do.
		FireTime: r.now(), Params: req.Params, State: req.State, Caller: caller,
		Destinations: r.destinations, Environment: env,
		// The barrier is on unless the caller asked for the writes, and a
		// caller who asked is owed the list. Both surfaces that reach a draft
		// pass the request through here, so this is one decision rather than
		// one per surface.
		Writes: barrierFor(req.AllowWrites), Classifier: r.classifier, Scanner: r.scanner,
	})
	if err != nil {
		return opts, fmt.Errorf("building the draft's run: %w", err)
	}
	opts.Exporter = r.exporterFor(req, runID, caller)
	opts.Libraries = r.draftLibraries(ctx, req)
	opts.Live = req.Long.Live
	// A draft is not an endpoint request, even a draft of a handler: a token
	// it mints is bound to the script, under the drafting person's persona.
	opts.Tokens = r.tokens.Bind(scripttoken.Binding{ScriptID: draftScriptID(req), Script: draftScriptID(req), Application: req.Application, Actor: req.Identity.Email}, req.Identity.Roles)
	opts.HeadBytes = exportHeadBytes
	// A draft reports which functions spent its steps (#3010).
	opts.Profile = scriptprofile.New(req.Name)
	return opts, nil
}

// draftScriptID is the script a draft runs as, empty for one not yet saved.
func draftScriptID(req Request) string {
	if req.Script == nil {
		return ""
	}
	return req.Script.ID
}

// record starts the recording of the draft opts describe, or returns nil when
// this deployment keeps none.
func (r *Runner) record(opts *scriptrun.Options) *scriptrec.Recorder {
	if r.recordings == nil {
		return nil
	}
	rec := scriptrec.NewRecorder(scriptrec.Header{
		RunID: opts.RunID, FireTime: opts.FireTime, Params: opts.Params, State: opts.State,
		MaxRows: scriptrun.DraftMaxRows, Preview: opts.Exporter == nil,
		Environment: opts.Environment, Variables: opts.Variables,
		Files: scriptres.PinsOf(opts.Libraries),
	}).WithArguments(r.keeps)
	opts.OnCall = rec.OnCall
	opts.Exporter = rec.Exporter(opts.Exporter)
	return rec
}

// exporterFor is the writer a draft's exports go through: none, so every export
// previews, unless the caller asked for the writes and there is a writer and a
// record to file the outputs under.
func (r *Runner) exporterFor(req Request, runID string, caller scriptrun.Caller) scriptrun.Exporter {
	if !req.AllowWrites || r.exports == nil || req.Script == nil {
		return nil
	}
	return r.exports(Target{Script: req.Script, RunID: runID, Identity: req.Identity, Caller: caller})
}

// barrierFor is what a draft does about a write, from the one thing its caller
// said about it.
func barrierFor(allowWrites bool) scriptrun.WriteBarrier {
	if allowWrites {
		return scriptrun.WritesReported
	}
	return scriptrun.WritesRefused
}

// acquire takes one of this replica's execution slots, giving up rather than
// queueing indefinitely: the person who pressed the button is waiting on the
// answer, and a request held open past their patience is worse than one that
// says to try again.
func (r *Runner) acquire(ctx context.Context) (func(), error) {
	timer := time.NewTimer(slotWait)
	defer timer.Stop()
	select {
	case r.slots <- struct{}{}:
		return func() { <-r.slots }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting for a draft execution slot: %w", ctx.Err())
	case <-timer.C:
		return nil, ErrBusy
	}
}

// connect opens the in-memory session the draft's platform calls travel over,
// carrying the caller's identity and tagged as a script run.
//
// The source tag buys exactly two things, neither of them authority: audit rows
// that say a script ran, and the per-run session identity that keeps the run
// out of the caller's own discovery and gate state.
//
// A platform run differs from this in exactly one respect — it authenticates
// as the script principal with the version author's captured roles — which is why the
// session plumbing itself lives in scriptrun and only the identity is decided
// here.
func (r *Runner) connect(ctx context.Context, runID string, id Identity) (scriptrun.Caller, func(), error) {
	serverCtx := middleware.WithSource(ctx, middleware.SourceScript)
	serverCtx = pkgsession.WithAwareSessionID(serverCtx, runID)
	// A draft of an application's part runs in its first environment, so
	// trying a change never writes the last environment's rows (#2709).
	serverCtx = scriptsession.WithEnvironment(serverCtx, appenv.First)
	serverCtx = middleware.WithPreAuthenticatedUser(serverCtx, &middleware.UserInfo{
		UserID:   id.UserID,
		Email:    id.Email,
		Claims:   id.Claims,
		Roles:    id.Roles,
		AuthType: id.AuthType,
	})
	caller, cleanup, err := scriptsession.Connect(serverCtx, r.server, clientLabel)
	if err != nil {
		return nil, nil, fmt.Errorf("opening the draft's session: %w", err)
	}
	return caller, cleanup, nil
}
