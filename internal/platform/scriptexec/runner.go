package scriptexec

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/platform/integration"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptgate"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptguard"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptincident"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlive"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptopts"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsrc"
	"github.com/txn2/mcp-data-platform/internal/platform/sqllineage"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
	pkgsession "github.com/txn2/mcp-data-platform/pkg/session"
)

// surfaceRunScript is what a platform run records as its tool name in audit,
// alongside the script_run event kind. It names the surface that asked for the
// run, matching how a served prompt records prompts/get or manage_prompt.
const surfaceRunScript = "run_script"

// workerTokenBytes is the entropy in a worker's fencing name.
const workerTokenBytes = 8

// liveReportEvery is how often a running run's progress and log reach its row,
// and so how soon a cancel requested for it takes effect (#1847).
const liveReportEvery = 2 * time.Second

// generateWorkerToken returns a random per-process worker name.
func generateWorkerToken() (string, error) {
	b := make([]byte, workerTokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating a worker id: %w", err)
	}
	return "worker-" + hex.EncodeToString(b), nil
}

// runner executes one platform run end to end.
type runner struct {
	runs         script.RunStore
	server       *mcp.Server
	export       ExportDeps
	audit        middleware.AuditLogger
	destinations []script.Destination
	subjects     SubjectResolver
	// portalURL is the deployment's public address, from which a run's own
	// page is built: the link a platform.notify post carries when the script
	// names none (#1723).
	portalURL string
	// limits are the ceilings a platform run executes under (#1843).
	limits scriptrun.PlatformLimits
	// reportEvery is liveReportEvery, shortened by tests.
	reportEvery time.Duration
	// recordings keeps what each run's host calls were answered (#1939);
	// nil keeps nothing.
	recordings scriptrec.Store
	// keeps decides what a recording keeps of an API call's arguments (#3183);
	// nil keeps none.
	keeps callargs.Policy
	// libraries is where a run's loads are read from (#1941), and sources
	// the files a version loads as text (#2113).
	libraries scriptlib.Source
	sources   *scriptsrc.Reader
	// lineage records an edge from each table a run read to each file it
	// wrote (#1922); nil records none.
	lineage *sqllineage.Scripts
	// tokens answers platform.mint_token and platform.verify_token (#2175).
	tokens       *scripttoken.Issuer
	scanner      *filescan.Scanner
	environments appenv.Resolver // #2696; nil runs outside any
	access       AccessChecker   // #2269; nil runs every run
	// gate holds a run to the versions approved for it (#2439), and its writes
	// where a policy plans them (#2438); nil does neither.
	gate *scriptgate.Manager
}

// newRunner builds the executor the worker drives.
func newRunner(runs script.RunStore, cfg Config) *runner {
	return &runner{
		runs: runs, server: cfg.Server, export: cfg.Export,
		audit: cfg.Audit, destinations: cfg.Destinations, subjects: cfg.Subjects,
		portalURL: cfg.PortalURL, limits: cfg.Limits.WithDefaults(),
		reportEvery: liveReportEvery, recordings: cfg.Recordings, keeps: cfg.CallArguments, libraries: cfg.libraries(), sources: cfg.Sources,
		lineage: cfg.Lineage, tokens: cfg.Tokens, scanner: cfg.Scanner, environments: cfg.Environments, access: cfg.Access, gate: cfg.Gate,
	}
}

// authorSubject is the subject that keys the user library the run files in:
// the one the version's saving session authenticated as (#2450), so a run
// writes where the session that saved it reads. A version saved before that
// was recorded resolves its author's address to the subject they sign in as
// (#1677), empty when the platform has not seen them authenticate. Either way
// what the author's address filed is folded into that library first (#1677).
func (r *runner) authorSubject(ctx context.Context, v *script.Version) string {
	if v == nil {
		return ""
	}
	if r.subjects == nil {
		return v.AuthorSubject
	}
	return r.subjects.ForRun(ctx, v.Author, v.AuthorSubject)
}

// refusal is why the run may not run for the people it acts for: the owner
// who may trigger it and the person whose roles it presents.
func (r *runner) refusal(run *script.Run, sc *script.Script, v *script.Version) string {
	if r.access == nil {
		return ""
	}
	author := v.Author
	if run.RunAs != nil {
		author = run.RunAs.Email
	}
	for _, address := range []string{sc.OwnerEmail, author} {
		if address == "" {
			continue
		}
		if why := r.access.RunRefusal(address); why != "" {
			return "Not run: " + why
		}
	}
	return ""
}

// begin reads the file versions (#2439) and the plan (#2438) the run goes on
// with. The attempt is what a run that cannot came to.
func (r *runner) begin(ctx context.Context, run *script.Run, sc *script.Script, v *script.Version) (*scriptgate.Pass, *attempt) {
	pass, err := r.gate.Begin(ctx, run, sc, v)
	if gone := (*scriptgate.GoneError)(nil); errors.As(err, &gone) {
		return nil, terminal(gone.Error(), runstate.CauseRefused)
	} else if err != nil {
		return nil, retryable(err.Error())
	}
	return pass, nil
}

// notInEnvironment is what a run whose environment could not be read came to.
func notInEnvironment(run *script.Run, err error) *attempt {
	if errors.Is(err, appenv.ErrNotReleased) {
		return terminal("Not run: "+err.Error(), runstate.CauseRefused)
	}
	return retryable("reading the run's environment " + run.Environment + " failed: " + err.Error())
}

// execute runs one claimed run: open a session as the script principal,
// execute the queued version's source, and report the outcome.
func (r *runner) execute(ctx context.Context, run *script.Run, sc *script.Script, v *script.Version) attempt {
	if refusal := r.refusal(run, sc, v); refusal != "" {
		return *terminal(refusal, runstate.CauseRefused)
	}
	subject := r.authorSubject(ctx, v)
	pass, stopped := r.begin(ctx, run, sc, v)
	if stopped != nil {
		return *stopped
	}
	caller, cleanup, err := r.connect(pass.In(ctx), run, sc, v, subject)
	if err != nil {
		// The session is platform machinery, not the script: failing to open one
		// says nothing about the code and everything about this replica.
		return *retryable("opening the run's platform session failed: " + err.Error())
	}
	defer cleanup()

	// Read when the run executes, so a variable changed since it was queued is
	// the one it sees (#2696).
	environment, variables, err := appenv.ForRun(ctx, r.environments, run)
	if err != nil {
		return *notInEnvironment(run, err)
	}
	opts, err := scriptopts.Compose(scriptrun.RunLimits(r.limits), scriptopts.Execution{
		Source: v.Source, Name: sc.Name, RunID: run.ID,
		// The fire time is what the run was created to compute against, not the
		// moment a worker got to it and not the moment it became due again after
		// a retry. A run delayed either way must produce the same report it would
		// have produced on time, or the delay would silently change the answer.
		FireTime: run.FireTime, Params: run.Params,
		// The state as the run's own row recorded it, when the run was created
		// or, for one that waited its turn, claimed (#1537, #2913): a run
		// executes against what it recorded, never against a fresh read, so a
		// reset between creation and execution fails the run at its write
		// instead of silently changing what it computed.
		State: run.StateRead, Caller: caller, Destinations: r.destinations,
		Environment: scriptopts.In(environment, variables), Writes: scriptrun.WritesMade, Scanner: r.scanner,
	})
	if err != nil {
		return *terminal(err.Error(), runstate.CausePlatform)
	}
	opts.ClampStatementTimeout = v.PredatesStatementCap
	// What started the run, from its own row: an event (#2332), a call a watch saw
	// (#2635), a file's version (#2439), or what happened in a project (#3740).
	opts.Event, opts.Call, opts.Data, opts.ProjectEvent = run.Event, run.Call, run.Data, run.ProjectEvent
	finish, err := integration.Prepare(run.Trigger, &opts) // an integration's run calls its operation's function (#2659)
	if err != nil {
		return *terminal(err.Error(), runstate.CausePlatform)
	}
	opts.Tokens = r.tokens.Bind(scripttoken.Binding{ScriptID: sc.ID, Script: sc.ID, Actor: v.Author}, v.AuthorRoles)
	if opts.Libraries, err = scriptopts.Libraries(ctx, r.libraries, r.sources, v.ID); err != nil {
		return *retryable("reading the files the version loads failed: " + err.Error())
	}
	opts.RunURL = r.runURL(sc.ID, run.ID)
	opts.Exporter = r.exporter(claimedRun{run: run, script: sc, version: v, subject: subject}, caller)
	opts.Live = scriptlive.New(opts.MaxLogBytes, r.limits.ResultMaxBytes)
	rec := r.record(&opts)
	reads := r.lineage.Begin()
	opts.OnCall = reads.Observe(opts.OnCall)

	// The reporter writes what the run has reported so far to its row while
	// it executes, and stops it when a cancel is requested (#1847).
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	rep := newReporter(r.runs, run.Lease(), opts.Live, stop, r.reportEvery)
	go rep.run(ctx)
	result, runErr := pass.Run(runCtx, opts)
	rep.finish()

	// A watch's run is not recorded (#2635): it holds another person's call,
	// which its owner never reads, and a save's comparison of recent runs
	// never replays it. Nor is one that waits: a plan's calls are deleted with
	// it (#2438), and a run that needs a version approved runs again (#2439).
	if !runstate.AdminsOnly(run.Trigger) && !pass.Unrecorded() {
		rec.SaveTo(ctx, r.recordings, scriptrec.Meta{
			RunID: run.ID, ScriptID: sc.ID, ScriptName: sc.Name, Kind: scriptrec.KindRun,
			RecordedBy: sc.OwnerEmail, Version: v.Version, SourceSHA256: scriptrec.SourceHash(v.Source),
			Succeeded: runErr == nil,
		})
	}
	if runErr == nil && result != nil {
		reads.Record(ctx, sc.ID, sc.OwnerEmail, result.Exports)
	}
	outcome := attemptFrom(result, runErr)
	finish(&outcome.result)
	// A run stopped on request ends canceled, not failed. One that reported
	// success as the request landed finished, and the request decided nothing.
	if rep.canceled && outcome.result.Status != script.RunStatusSucceeded {
		outcome.result.Status = script.RunStatusCanceled
		outcome.result.Error = runstate.CanceledError(rep.by)
	}
	pass.Finish(ctx, &outcome.result)
	r.recordAudit(ctx, run, sc, v, outcome.result)
	return outcome
}

// record starts the recording of the run opts describe and routes its host
// calls and writes through it, or returns nil when this deployment keeps
// none.
func (r *runner) record(opts *scriptrun.Options) *scriptrec.Recorder {
	if r.recordings == nil {
		return nil
	}
	rec := scriptrec.NewRecorder(scriptrec.Header{
		RunID: opts.RunID, FireTime: opts.FireTime, Params: opts.Params, State: opts.State, Event: opts.Event,
		RunURL: opts.RunURL, MaxRows: opts.MaxRows, Preview: opts.Exporter == nil,
		Files: scriptopts.Pins(*opts),
	}).WithArguments(r.keeps)
	opts.OnCall = rec.OnCall
	opts.Exporter = rec.Exporter(opts.Exporter)
	return rec
}

// reporter writes one running run's progress and log to its row every
// interval, and stops the run when the row says a cancel was requested. The
// cancel check rides on the same fenced write, so it reaches whichever replica
// holds the run with no channel of its own; a write refused because the lease
// moved to another worker stops the run too, since its every later write would
// be refused and a second execution is already under way.
type reporter struct {
	runs  script.RunStore
	lease script.RunLease
	live  *scriptlive.Live
	stop  context.CancelFunc
	every time.Duration
	quit  chan struct{}
	done  chan struct{}
	// Written by run, read after finish: finish waits for run to return.
	sent     bool
	last     uint64
	canceled bool
	by       string
}

func newReporter(runs script.RunStore, lease script.RunLease, live *scriptlive.Live, stop context.CancelFunc, every time.Duration) *reporter {
	return &reporter{
		runs: runs, lease: lease, live: live, stop: stop, every: every,
		quit: make(chan struct{}), done: make(chan struct{}),
	}
}

// run reports on every tick until finish is called.
func (p *reporter) run(ctx context.Context) {
	defer close(p.done)
	bgloop.Run(ctx, bgloop.Loop{
		Name: bgloop.NameScriptProgress, Every: p.every, Stop: p.quit, Child: true,
		Body: func(ctx context.Context) error { p.report(ctx); return nil },
	})
}

// finish stops reporting and waits for the last report to land.
func (p *reporter) finish() {
	close(p.quit)
	<-p.done
}

// report writes one snapshot, sending the log only when it has moved.
func (p *reporter) report(ctx context.Context) {
	snap, version := p.live.Snapshot()
	snap.Unchanged = p.sent && version == p.last
	requested, by, err := p.runs.RecordProgress(ctx, p.lease, snap)
	if errors.Is(err, script.ErrLeaseLost) {
		slog.WarnContext(ctx, "scripts: the run was reclaimed by another worker; stopping this execution", logKeyRunID, p.lease.RunID)
		p.stop()
		return
	}
	if err != nil {
		slog.WarnContext(ctx, "scripts: recording run progress failed", logKeyRunID, p.lease.RunID, logKeyError, err)
		return
	}
	p.sent, p.last = true, version
	if requested && !p.canceled {
		slog.InfoContext(ctx, "scripts: stopping a run on request", logKeyRunID, p.lease.RunID)
		p.canceled, p.by = true, by
		p.stop()
	}
}

// didItsWork reports whether a run that came to res ran to its end: one that
// waits on its plan did (#2438), and what it would send is filed.
func didItsWork(res *script.RunResult) bool {
	return res.Status == script.RunStatusSucceeded || res.RequestID != ""
}

// attemptFrom turns an engine result into the attempt the worker resolves.
//
// Every outcome here is terminal. The interpreter has run, which means the
// script may already have queried, exported, or both, and re-running it would
// repeat those effects. A failure is recorded with its cause (#1859): an
// upstream that did not answer is retryable -- by the next scheduled fire or
// by whoever runs it again, never by the platform re-executing a script that
// may have written half its outputs -- and every other cause is not.
func attemptFrom(result *scriptrun.Result, runErr error) attempt {
	out := attempt{result: script.RunResult{Status: script.RunStatusSucceeded}}
	if result != nil {
		out.result.Log = result.Log
		out.result.LogTruncated = result.LogTruncated
		out.result.Metrics = script.RunMetrics{
			Steps:      result.Steps,
			DurationMS: result.Duration.Milliseconds(),
			Queries:    result.Queries,
			Exports:    len(result.Exports),
			// What the run was measured holding at its peak (#1861).
			PeakMemoryBytes: result.PeakMemory,
			// The statement that came nearest its timeout (#2073).
			SlowestStatement: result.SlowestStatement,
		}
		// Staged state travels with the result whatever the outcome; the store
		// applies it only to a succeeded run, so a failed run leaves the state
		// where it was and a watermark never moves past work that did not
		// happen.
		out.result.State = result.State
		// The checkpoint travels too: the store applies it however the run
		// ends, unless a successful run's save_state replaces it (#2003).
		out.result.Checkpoint = result.Checkpoint
		out.result.Result = result.Return
		out.result.Progress = result.Progress
	}
	if runErr != nil {
		out.result.Status = script.RunStatusFailed
		out.result.Error = runErr.Error()
		out.result.Cause = scriptguard.Cause(runErr)
	}
	return out
}

// connect opens the run's in-memory MCP session as the script principal.
//
// Three things are established here and nowhere else:
//
//   - the identity: script:<name>, a principal of its own so every gate, rate
//     limiter, and audit row can separate a governed automation from the person
//     who owns it, with that person's address carried alongside for
//     accountability;
//   - the authority: the roles the version's AUTHOR held when they saved it.
//     The middleware resolves them to a persona exactly as it does for a human
//     caller, so the persona is the authority of record;
//   - the session: the run id itself, threaded on so all of a run's calls share
//     one session id in audit and none of them touch the owner's own discovery
//     or gate state;
//   - the producer: the script's ID, which every asset and resource this run
//     writes is recorded against (#1569). It is stamped here because this is
//     the only layer that holds the id: the principal carries the script's
//     NAME, and a name does not survive a rename.
func (r *runner) connect(
	ctx context.Context, run *script.Run, sc *script.Script, v *script.Version, subject string,
) (scriptrun.Caller, func(), error) {
	serverCtx := middleware.WithSource(ctx, middleware.SourceScript)
	serverCtx = pkgsession.WithAwareSessionID(serverCtx, run.ID)
	serverCtx = producedby.With(serverCtx, producedby.Producer{
		Kind: producedby.KindScript, ID: sc.ID, Label: sc.Name,
	})
	// Its application database statements log in as the run role of the
	// schema its environment runs in (#2709).
	serverCtx = scriptsession.WithEnvironment(serverCtx, run.Environment)
	roles, author := v.AuthorRoles, v.Author
	if run.RunAs != nil {
		// A watch run acts as the administrator who approved the version
		// for handlers, with the roles they held then (#2635).
		roles, author = run.RunAs.Roles, run.RunAs.Email
	}
	serverCtx = middleware.WithPreAuthenticatedUser(serverCtx, &middleware.UserInfo{
		UserID:   sc.Principal(),
		Email:    sc.OwnerEmail,
		Roles:    roles,
		AuthType: middleware.AuthTypeScript,
		// The AUTHOR, not the owner: the run presents the author's roles, so
		// ownership must follow the same person or a run would combine one
		// person's authority with another's ownership — a pairing neither of
		// them has.
		//
		// The two are frequently different people. A transfer writes the new
		// version authored by the transferring ADMINISTRATOR while the owner
		// becomes somebody else, so a run of it then presents that
		// administrator's roles and acts for them, and the new owner is merely
		// who may trigger it. That is the save's widening, recorded in the
		// version history, not this binding's: roles resolving to the admin
		// persona already reach every asset through each check's admin arm.
		OnBehalfOf: author,
		// The subject the author's own session authenticates as, so the run's
		// managed resources land in the library that session files in
		// (#1677). Empty until the platform has seen the author authenticate.
		OnBehalfOfSub: subject,
	})
	caller, cleanup, err := scriptsession.Connect(serverCtx, r.server, "script-run")
	if err != nil {
		return nil, nil, fmt.Errorf("opening the run's session: %w", err)
	}
	return caller, cleanup, nil
}

// exporter builds the output writer for one run.
//
// A platform run always gets one, whatever this deployment can store. A
// missing dependency is reported by the destination that needs it — a portal
// output on a deployment with no asset store FAILS, and fails the run — rather
// than by refusing every output up front, because a run that only delivers to
// a configured bucket needs no portal at all. What must never happen is the
// third option: a run that quietly previews and is recorded as a success that
// wrote nothing.
//
// (A draft run still previews everywhere: that is decided by the authoring
// path, which passes no exporter at all.)
func (r *runner) exporter(rc claimedRun, caller scriptrun.Caller) scriptrun.Exporter {
	if !r.export.ready() {
		slog.Warn("scripts: this deployment has no portal asset store or object storage; runs that write portal outputs will fail",
			logKeyRunID, rc.run.ID)
	}
	return newOutputWriter(r.export, r.runs, rc, caller)
}

// recordAudit writes the script_run lifecycle event.
//
// It is one event for the whole run, distinct from the per-capability tool-call
// rows the middleware already writes under the script principal: those say what
// the script reached, this says that the platform executed it, for whom, and how
// it ended. Both carry the run id as their session, so the lifecycle event and
// the calls it covers join on one key. A failure to record is logged and never
// fails the run — audit is off the execution path by design.
func (r *runner) recordAudit(ctx context.Context, run *script.Run, sc *script.Script, v *script.Version, res script.RunResult) {
	if r.audit == nil {
		return
	}
	event := middleware.AuditEvent{
		Timestamp: time.Now().UTC(),
		SessionID: run.ID,
		UserID:    sc.Principal(),
		UserEmail: sc.OwnerEmail,
		ToolName:  surfaceRunScript,
		// A run that waits on a plan did its work (#2438).
		Success:    didItsWork(&res),
		Authorized: true,
		Source:     middleware.SourceScript,
		EventKind:  string(audit.EventTypeScriptRun),
		DurationMS: res.Metrics.DurationMS,
		Parameters: map[string]any{
			"script":         sc.Name,
			"script_id":      sc.ID,
			"version":        v.Version,
			"run_id":         run.ID,
			"owner":          sc.OwnerEmail,
			"trigger":        run.Trigger,
			"requested_by":   run.RequestedBy,
			"attempt":        run.Attempt,
			"state_revision": run.StateRevision,
		},
		ErrorMessage: res.Error,
	}
	if err := r.audit.Log(ctx, event); err != nil {
		slog.WarnContext(ctx, "scripts: recording the run audit event failed", logKeyRunID, run.ID, logKeyError, err)
	}
}

// runURL is the page of one run, or nothing when the deployment does not know
// its own public address. A link the reader cannot follow is worse than no
// link, so an unconfigured portal address omits it rather than guessing one.
func (r *runner) runURL(scriptID, runID string) string {
	return scriptincident.RunPage(r.portalURL, scriptID, runID)
}
