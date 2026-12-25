// Package eprun runs a bound script inline on each request to its endpoint
// (#2172): handle(req) is called on the replica that received the request,
// in an in-memory MCP session presenting the roles its version's author held
// at the save, as a scheduled run presents them. Every platform call the
// handler makes is authorized, rate limited and audited as a script's. A
// request writes one audit row and its metrics, a failed one is kept for the
// script's owner to read, and no script_runs row is written.
//
// The compiled module is kept per script version on each replica. Before a
// request runs, one read of when its binding and its script were last written
// (epbinding.Stamp) says whether what the replica holds is current, so the
// first request after a save, on any replica, runs the new version.
package eprun

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/application/appsecret"
	"github.com/txn2/mcp-data-platform/internal/auditredact"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epcollect"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptdialect"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptguard"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptopts"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/observability"
	"github.com/txn2/mcp-data-platform/pkg/script"
	pkgsession "github.com/txn2/mcp-data-platform/pkg/session"
)

// SourceEndpoint is the audit source of the one row a request writes. The
// tool-call rows its handler's calls produce are the script source's, which
// is what every rule a script's calls answer to keys on.
const SourceEndpoint = "endpoint"

// maxCached bounds the endpoints a replica keeps compiled; past it the cache
// is emptied and refilled by the requests that follow.
const maxCached = 1024

// MaxConcurrent is how many requests a replica runs handlers for at once,
// across every endpoint: a burst inside every endpoint's rate limit could
// otherwise hold as many executions as it sends, each with its own memory
// budget. A request past it waits up to SlotWait for a handler to finish,
// holding no execution while it waits, and is answered 503 with Retry-After
// only when none does (#2682): a stall of a few hundred milliseconds under a
// steady load put more than 32 requests in flight at once, and the requests
// past them were refused though a slot came free a moment later.
const MaxConcurrent = 32

// SlotWait is how long a request waits for a free handler slot by default.
const SlotWait = time.Second

// maxErrorLen bounds the error a failed request is kept with.
const maxErrorLen = 8 << 10

// clientLabel names the in-memory session a request's calls go through.
const clientLabel = "script-endpoint"

// Scripts reads the script a binding binds and its saved versions.
type Scripts interface {
	GetByID(ctx context.Context, id string) (*script.Script, error)
	GetVersion(ctx context.Context, scriptID string, version int) (*script.Version, error)
}

// Runner runs bound scripts.
type Runner struct {
	Bindings epbinding.Store
	Scripts  Scripts
	// Server is the assembled MCP server a request's session opens against.
	Server  *mcp.Server
	Audit   middleware.AuditLogger
	Metrics *observability.Metrics
	// Subjects resolves the subject the version's author authenticates as,
	// for where a request's managed resources land; nil leaves it empty.
	Subjects interface {
		ForRun(ctx context.Context, address, saved string) string
	}
	// Access refuses a request to an endpoint whose owner or author is set to
	// No access (#2269); nil answers every request.
	Access interface {
		RunRefusal(address string) string
	}
	// Limits are a platform run's ceilings; a binding's timeout and memory
	// budget replace those two.
	Limits       scriptrun.PlatformLimits
	Destinations []script.Destination
	// Libraries is where the libraries a version loads are read from, given
	// the version; nil refuses every load.
	Libraries func(ctx context.Context, v *script.Version) (scriptlib.Source, error)
	// Tokens answers platform.mint_token and platform.verify_token, bound to
	// the endpoint a request reached (#2175); nil refuses them.
	Tokens *scripttoken.Issuer
	// Scanner is the deployment's file scanner (#3032): it answers
	// platform.scan and checks a form's file fields that ask for it.
	Scanner *filescan.Scanner
	// FormKey signs a form's token (epform.Key, #2176); nil answers every
	// request to a form 503.
	FormKey []byte
	// Sent recognizes a form's answers sent twice and keeps the name a form
	// gives itself (#3534); nil does neither.
	Sent Sent
	// Now is the clock a form's token is signed and checked by; nil is
	// time.Now.
	Now func() time.Time
	// SlotWait is how long a request past MaxConcurrent waits for a slot;
	// zero is the package's SlotWait.
	SlotWait time.Duration
	// Classifier tells a request's reads from its writes where the request
	// may write nothing: the page a capture draws (#2949, #3070). Such a
	// request fails without one.
	Classifier *toolwrite.Classifier
	// Environments resolves an application endpoint's environment, the
	// version it runs there and its variables (#2696); nil serves every
	// endpoint outside any environment.
	Environments appenv.Resolver

	mu    sync.Mutex
	cache map[string]*Target
	// titles is the last name each form was kept under (named).
	titles sync.Map
	// forms stores accepted submissions (SetCollector); nil stores none.
	forms *epcollect.Collector
	// slots holds one token per handler running on this replica.
	slots     chan struct{}
	slotsOnce sync.Once
	// unit is what a binding's timeout_seconds counts; zero is a second.
	unit time.Duration
	// noteEvery is the wait before a sending's end is noted again; zero is the
	// package's noteEvery.
	noteEvery time.Duration
}

// Target is one endpoint as a replica holds it: the binding, the script and
// version it runs, and the module compiled for that version.
type Target struct {
	Binding *epbinding.Binding
	Script  *script.Script
	Version *script.Version
	program *scriptdialect.Program
	stamp   epbinding.Stamp
	// Form is whether the version defines form_spec and form_submit (#2176).
	Form bool
	// public is what a public or bot_check form serves a caller with no
	// session (#2494): the version approved for it, which may be older than
	// Version. Nil on a form with no approved version, which serves such a
	// caller nothing, and on everything that is not such a form.
	public *Target
	// Environment and Variables are the application environment this
	// request runs in and its variables (#2696), empty outside one.
	Environment string
	variables   map[string]string
	// earlier is an environment before its application's last.
	earlier bool
	// atOnce is Preview.AtOnce.
	atOnce bool
}

// ServesPublicly reports whether the target is a public or bot_check form,
// whose callers with no session are served its approved version. A binding
// with an approved version stays one when a later version is not a form: a
// form's owner cannot get a version approved and then serve a handler of
// their own publicly in its place.
func (t *Target) ServesPublicly() bool {
	return t.Binding.AuthMode != epbinding.AuthAuthenticated && (t.Form || t.stamp.ApprovedVersion > 0)
}

// For is the target a request from caller runs: on a public or bot_check
// form, a caller with no session gets the approved version (nil when none
// is), and a signed-in caller the version the script runs (#2494).
func (t *Target) For(caller *Caller) *Target {
	if caller != nil || !t.ServesPublicly() {
		return t
	}
	return t.public
}

// ApplicationID is the application the endpoint's script is a part of, "" for
// none, read with this request's stamp.
func (t *Target) ApplicationID() string { return t.stamp.Application }

// PublicVersion is the version a public form serves a caller with no
// session, 0 for none.
func (t *Target) PublicVersion() int {
	if t.public == nil {
		return 0
	}
	return t.public.Version.Version
}

// ErrNoEnvironment is a request to an environment the endpoint's
// application does not have, or that runs no release holding its script.
var ErrNoEnvironment = errors.New("the endpoint has no such environment")

// Resolve is the endpoint a name serves in its application's last
// environment, current as of this call. epbinding.ErrNotFound when no
// binding has the name.
func (r *Runner) Resolve(ctx context.Context, name string) (*Target, error) {
	return r.ResolveIn(ctx, name, "")
}

// ResolveIn is the endpoint a name serves in env, "" for its application's
// last (#2696): the version that environment's release pins, with its
// variables read for this request. An endpoint whose script no application
// holds answers only for "", and env must be one its application has with
// a release holding the script; ErrNoEnvironment otherwise.
func (r *Runner) ResolveIn(ctx context.Context, name, env string) (*Target, error) {
	t, err := r.lookup(ctx, name)
	if err != nil {
		return nil, err
	}
	res, err := r.environmentOf(ctx, t, env)
	if err != nil || res == nil {
		return t, err
	}
	out := t.in(res)
	if err := r.publicIn(ctx, t, out, res); err != nil {
		return nil, err
	}
	// An application's only environment runs each save at once; once it has
	// several, every environment, the last included, runs its pin (#3244).
	if res.Version == t.Version.Version || (!res.ReleasedOnly && res.Last && res.Single) {
		return out, nil
	}
	if res.Version == 0 {
		return nil, ErrNoEnvironment
	}
	return r.inEnvironment(ctx, out, res.Environment, res.Version)
}

// environmentOf is env of the application holding t's script; nil for a
// script no application holds asked for its last environment.
func (r *Runner) environmentOf(ctx context.Context, t *Target, env string) (*appenv.Script, error) {
	if t.stamp.Application == "" || r.Environments == nil {
		if env != "" {
			return nil, ErrNoEnvironment
		}
		return nil, nil //nolint:nilnil // no environment, and no refusal
	}
	res, err := r.Environments.ForScript(ctx, t.Script.ID, env)
	switch {
	case errors.Is(err, appenv.ErrNoEnvironment):
		return nil, ErrNoEnvironment
	case err != nil:
		return nil, fmt.Errorf("reading the endpoint's environment: %w", err)
	case !res.OK && env != "":
		return nil, ErrNoEnvironment
	case !res.OK:
		return nil, nil //nolint:nilnil // no environment, and no refusal
	}
	return res, nil
}

// in is t running in res's environment with its variables; a caller with no
// session on a public form runs its approved version in the same one.
func (t *Target) in(res *appenv.Script) *Target {
	out := *t
	out.Environment, out.variables, out.earlier = res.Environment, res.Variables, !res.Last
	if t.public != nil {
		pub := *t.public
		pub.Environment, pub.variables, pub.earlier = res.Environment, res.Variables, !res.Last
		out.public = &pub
		if res.ReleasedOnly && res.Admit(pub.Version.Version) != nil {
			out.public = nil
		}
	}
	return &out
}

// publicIn gives out the newest approved version that res's release holds, when
// the one approved last is ahead of it: approving the next version takes the form
// from nobody (#3584).
func (r *Runner) publicIn(ctx context.Context, t, out *Target, res *appenv.Script) error {
	if t.public == nil || out.public != nil {
		return nil
	}
	for version := range t.stamp.Approved() {
		if res.Admit(version) != nil {
			continue
		}
		pub := *t.public
		pub.Environment, pub.variables, pub.earlier = res.Environment, res.Variables, !res.Last
		held, err := r.inEnvironment(ctx, &pub, "approved\x00"+res.Environment, version)
		if err != nil && !errors.Is(err, ErrNoEnvironment) {
			return err
		}
		out.public = held
		return nil
	}
	return nil
}

// inEnvironment is t running version, the one env's release pins, its
// compiled module kept per environment while the version holds.
func (r *Runner) inEnvironment(ctx context.Context, t *Target, env string, version int) (*Target, error) {
	key := env + "\x00" + t.Binding.Name
	r.mu.Lock()
	held := r.cache[key]
	r.mu.Unlock()
	if held != nil && held.Version.Version == version && held.Script.ID == t.Script.ID {
		t.Version, t.program, t.Form = held.Version, held.program, held.Form
		return t, nil
	}
	v, err := r.Scripts.GetVersion(ctx, t.Script.ID, version)
	if err != nil {
		return nil, fmt.Errorf("reading the endpoint's script version: %w", err)
	}
	if v == nil {
		return nil, ErrNoEnvironment
	}
	t.Version, t.program, t.Form = v, &scriptdialect.Program{}, epform.DefinesSource(v.Source)
	r.mu.Lock()
	if r.cache == nil || len(r.cache) >= maxCached {
		r.cache = map[string]*Target{}
	}
	r.cache[key] = t
	r.mu.Unlock()
	return t, nil
}

// lookup is the endpoint a name serves, current as of this call.
func (r *Runner) lookup(ctx context.Context, name string) (*Target, error) {
	stamp, err := r.Bindings.Stamp(ctx, name)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	held := r.cache[name]
	r.mu.Unlock()
	if held != nil && held.stamp == stamp {
		return held, nil
	}
	t, err := r.load(ctx, name, stamp, held)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	if r.cache == nil || len(r.cache) >= maxCached {
		r.cache = map[string]*Target{}
	}
	r.cache[name] = t
	r.mu.Unlock()
	return t, nil
}

// load reads the endpoint afresh, keeping the compiled module of held when
// the version is the same one.
func (r *Runner) load(ctx context.Context, name string, stamp epbinding.Stamp, held *Target) (*Target, error) {
	b, err := r.Bindings.GetByName(ctx, name)
	if err != nil {
		return nil, err
	}
	sc, err := r.Scripts.GetByID(ctx, b.ScriptID)
	if err != nil {
		return nil, fmt.Errorf("reading the endpoint's script: %w", err)
	}
	if sc == nil {
		return nil, epbinding.ErrNotFound
	}
	v, err := r.Scripts.GetVersion(ctx, sc.ID, sc.RunVersion())
	if err != nil {
		return nil, fmt.Errorf("reading the endpoint's script version: %w", err)
	}
	if v == nil {
		return nil, fmt.Errorf("the endpoint's script has no version %d", sc.Version)
	}
	t := &Target{Binding: b, Script: sc, Version: v, program: &scriptdialect.Program{}, stamp: stamp}
	if held != nil && held.Version.ID == v.ID {
		t.program, t.Form = held.program, held.Form
	} else {
		t.Form = epform.DefinesSource(v.Source)
	}
	if err := r.loadPublic(ctx, t, held); err != nil {
		return nil, err
	}
	return t, nil
}

// loadPublic gives a public or bot_check form the version approved for
// callers with no session (#2494), keeping a held module of that version.
func (r *Runner) loadPublic(ctx context.Context, t, held *Target) error {
	approved := t.stamp.ApprovedVersion
	if !t.ServesPublicly() || approved <= 0 {
		return nil
	}
	if approved == t.Version.Version {
		t.public = t
		return nil
	}
	if held != nil && held.public != nil && held.public.Version.Version == approved && held.public.Script.ID == t.Script.ID {
		pub := *held.public
		pub.Binding, pub.Script, pub.stamp, pub.public = t.Binding, t.Script, t.stamp, nil
		t.public = &pub
		return nil
	}
	v, err := r.Scripts.GetVersion(ctx, t.Script.ID, approved)
	if err != nil {
		return fmt.Errorf("reading the endpoint's approved version: %w", err)
	}
	if v == nil {
		return nil
	}
	t.public = &Target{
		Binding: t.Binding, Script: t.Script, Version: v, program: &scriptdialect.Program{},
		stamp: t.stamp, Form: epform.DefinesSource(v.Source),
	}
	return nil
}

// takeSlot takes one of the replica's handler slots, waiting up to SlotWait
// for one to come free, and reports whether it got one. The caller gives it
// back.
func (r *Runner) takeSlot(ctx context.Context) bool {
	r.slotsOnce.Do(func() { r.slots = make(chan struct{}, MaxConcurrent) })
	select {
	case r.slots <- struct{}{}:
		return true
	default:
	}
	wait := r.SlotWait
	if wait <= 0 {
		wait = SlotWait
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case r.slots <- struct{}{}:
		return true
	case <-timer.C:
		return false
	case <-ctx.Done():
		return false
	}
}

// Serve runs t's handler for req and returns its response. It never fails:
// a request the script could not answer is answered with the status that
// says why, and recorded.
func (r *Runner) Serve(ctx context.Context, t *Target, req Request) Response {
	if !r.takeSlot(ctx) {
		resp := errorResponse(http.StatusServiceUnavailable, "the platform is running as many endpoint requests as it takes; send it again")
		resp.Header.Set("Retry-After", "1")
		r.Metrics.RecordEndpointRequest(ctx, t.Binding.Name, observability.HTTPStatusClass(resp.Status), 0)
		return resp
	}
	defer func() { <-r.slots }()
	started := time.Now()
	run := t.For(req.Caller)
	if run == nil {
		resp := errorResponse(http.StatusNotFound, "this form is waiting for an administrator's approval before it is served without signing in")
		r.Metrics.RecordEndpointRequest(ctx, t.Binding.Name, observability.HTTPStatusClass(resp.Status), 0)
		return resp
	}
	t = run
	// The request's cookie values reach no audit row, the request's own or a
	// platform call the handler makes, and no kept failure (#2555).
	red := cookieRedactor(req.Cookies)
	ctx = auditredact.With(ctx, red)
	var resp Response
	var failure error
	sessionID, err := pkgsession.GenerateScriptSessionID()
	switch {
	case err != nil:
		resp, failure = errorResponse(http.StatusInternalServerError, "the endpoint could not start"), err
	case script.RefuseRun(t.Script) != nil:
		resp, failure = errorResponse(http.StatusServiceUnavailable, "this endpoint is not available"), script.RefuseRun(t.Script)
	case t.Form && r.FormKey == nil:
		resp, failure = errorResponse(http.StatusServiceUnavailable, "this form is not available"), errNoForm
	default:
		resp, failure = r.run(ctx, t, req, sessionID)
	}
	failure = redactFailure(red, failure)
	if !errors.Is(failure, context.Canceled) {
		// What went wrong is kept though whoever asked has gone.
		ctx = context.WithoutCancel(ctx)
	}
	o := outcome{sessionID: sessionID, status: resp.Status, failure: failure, elapsed: time.Since(started)}
	if failure != nil && !scriptsession.NoWrites(ctx) {
		r.recordFailure(ctx, t, req.Method, o)
	}
	r.recordAudit(ctx, t, req, o)
	r.Metrics.RecordEndpointRequest(ctx, t.Binding.Name, observability.HTTPStatusClass(o.status), o.elapsed)
	return resp
}

// run executes the handler in the request's own session. A form submission
// the spec refuses is answered before a session is opened.
func (r *Runner) run(ctx context.Context, t *Target, req Request, sessionID string) (Response, error) {
	reqValue, err := requestValue(req)
	if err != nil {
		return errorResponse(http.StatusBadRequest, "the request could not be read"), err
	}
	call, refusal, err := r.invocationFor(ctx, t, req, reqValue)
	if refusal != nil {
		return *refusal, err
	}
	call.caller = req.Caller
	if call.ended != nil {
		// A sending that began is brought to its end though the browser has
		// gone: it is sent again under the same name, and counts once.
		ctx = context.WithoutCancel(ctx)
	}
	resp, err := r.invoke(ctx, t, sessionID, call)
	if call.ended != nil {
		call.ended(ctx, endOf(resp, err))
	}
	return resp, redactFailure(call.sensitive, err)
}

// invoke runs call in the request's own session.
func (r *Runner) invoke(ctx context.Context, t *Target, sessionID string, call *invocation) (Response, error) {
	if r.Access != nil {
		for _, address := range []string{t.Script.OwnerEmail, t.Version.Author} {
			if address != "" && r.Access.RunRefusal(address) != "" {
				return errorResponse(http.StatusServiceUnavailable, "this endpoint is not available"), nil
			}
		}
	}
	caller, cleanup, err := r.connect(ctx, t, sessionID, call.caller)
	if err != nil {
		return errorResponse(http.StatusInternalServerError, "the endpoint could not start"), err
	}
	defer cleanup()
	opts, err := r.options(ctx, t, sessionID, caller)
	if err != nil {
		return errorResponse(http.StatusInternalServerError, "the endpoint could not start"), err
	}
	var watch *secretWatch
	// A request that may write nothing is refused a token too: verifying one
	// spends its single use.
	if scriptsession.NoWrites(ctx) {
		opts.Tokens = nil
	} else if tokens := r.Tokens.Bind(scripttoken.Binding{Endpoint: t.Binding.Name, Application: t.stamp.Application, Script: t.Script.ID, Person: personOf(call.caller), Actor: t.Version.Author}, t.Version.AuthorRoles); tokens != nil {
		watch = &secretWatch{Caller: tokens}
		opts.Tokens = watch
	}
	if r.Libraries != nil {
		if opts.Libraries, err = r.Libraries(ctx, t.Version); err != nil {
			return errorResponse(http.StatusInternalServerError, "the endpoint could not start"), err
		}
	}
	var returned starlark.Value
	opts.Handler = &scriptdialect.Handler{
		Name: call.name, Args: call.args, Program: t.program,
		Returned: func(v starlark.Value) error { returned = v; return nil },
	}
	if _, err = scriptrun.Run(ctx, opts); err != nil {
		noteRefused(ctx, err)
		return failedRun(err), err
	}
	resp, err := call.respond(returned)
	resp.Secret = resp.Secret || watch.used()
	return resp, err
}

// options is what t's version runs with for one request: the endpoint's own
// time limit and memory budget, in the environment the request resolved. The
// page a capture draws (#2949) may write nothing.
func (r *Runner) options(ctx context.Context, t *Target, sessionID string, caller scriptrun.Caller) (scriptrun.Options, error) {
	writes := scriptrun.WritesMade
	if scriptsession.NoWrites(ctx) {
		writes = scriptrun.WritesRefused
	}
	opts, err := scriptopts.Compose(scriptrun.RunLimits(r.Limits), scriptopts.Execution{
		Source: t.Version.Source, Name: t.Script.Name, RunID: sessionID, FireTime: time.Now(),
		Caller: caller, Destinations: r.Destinations,
		Environment: scriptopts.In(t.Environment, t.variables),
		Writes:      writes, Classifier: r.Classifier, Scanner: r.Scanner,
	})
	if err != nil {
		return opts, fmt.Errorf("building the request's run: %w", err)
	}
	unit := r.unit
	if unit == 0 {
		unit = time.Second
	}
	opts.Timeout = time.Duration(t.Binding.TimeoutSeconds) * unit
	opts.MaxMemoryBytes = t.Binding.MaxMemoryBytes
	opts.ClampStatementTimeout = t.Version.PredatesStatementCap
	opts.Exporter = refuseExports{}
	return opts, nil
}

// noteRefused leaves the call a run that writes nothing was refused, named in
// the platform's own words, for whoever asked for the capture it answers
// (#3070); the response says only that the endpoint failed.
func noteRefused(ctx context.Context, err error) {
	if refused, ok := errors.AsType[*toolwrite.RefusedError](err); ok {
		scriptsession.NoteRefusal(ctx, refused.Named())
	}
}

// secretWatch records whether a run called a member that hands it a secret,
// platform.mint_token or platform.decrypt, whatever it did with the value, so
// its answer is never sent compressed (#2655).
type secretWatch struct {
	scripttoken.Caller
	called atomic.Bool
}

// CallTool implements scripttoken.Caller.
func (s *secretWatch) CallTool(ctx context.Context, name string, args map[string]any) (map[string]any, error) {
	if name == scripttoken.CapabilityMint || name == scripttoken.CapabilityDecrypt {
		s.called.Store(true)
	}
	return s.Caller.CallTool(ctx, name, args)
}

// used reports whether the run called one; false for no watch.
func (s *secretWatch) used() bool {
	return s != nil && s.called.Load()
}

// failedRun is the response to a handler that did not finish: past its time
// limit 504, past its memory budget 503, anything else 500. A public caller
// is told which of those happened and nothing about the script.
func failedRun(err error) Response {
	switch {
	case errors.Is(err, scriptrun.ErrTimeout):
		return errorResponse(http.StatusGatewayTimeout, "the endpoint did not answer in time")
	case errors.Is(err, scriptguard.ErrMemoryBudget):
		return errorResponse(http.StatusServiceUnavailable, "the endpoint ran out of memory")
	}
	return errorResponse(http.StatusInternalServerError, "the endpoint failed")
}

// connect opens the request's in-memory session as the script principal,
// presenting the version author's roles, exactly as a scheduled run's.
func (r *Runner) connect(ctx context.Context, t *Target, sessionID string, requester *Caller) (scriptrun.Caller, func(), error) {
	// The library the version's saving session files in (#2450), else the
	// subject its author's address resolves to, with what the address filed
	// folded in first, as a scheduled run's.
	subject := t.Version.AuthorSubject
	if r.Subjects != nil {
		subject = r.Subjects.ForRun(ctx, t.Version.Author, subject)
	}
	serverCtx := middleware.WithSource(ctx, middleware.SourceScript)
	serverCtx = pkgsession.WithAwareSessionID(serverCtx, sessionID)
	serverCtx = producedby.With(serverCtx, producedby.Producer{Kind: producedby.KindScript, ID: t.Script.ID, Label: t.Script.Name})
	serverCtx = middleware.WithPreAuthenticatedUser(serverCtx, &middleware.UserInfo{
		UserID: t.Script.Principal(), Email: t.Script.OwnerEmail, Roles: t.Version.AuthorRoles,
		AuthType: middleware.AuthTypeScript, OnBehalfOf: t.Version.Author, OnBehalfOfSub: subject,
	})
	// The request's caller is what its application database statements'
	// claims carry (#2403), never the author: a public endpoint's are empty.
	serverCtx = scriptsession.WithEndpoint(serverCtx, endpointClaims(requester))
	// The stamp read for this request names the script's application, so its
	// statements find their run role without a query of their own (#2539).
	serverCtx = scriptsession.WithRunAs(serverCtx, t.stamp.Application, t.stamp.AppConnection)
	// In the environment the request resolved, whose schema its statements
	// read and write (#2709).
	serverCtx = scriptsession.WithEnvironment(serverCtx, t.Environment)
	caller, cleanup, err := scriptsession.Connect(serverCtx, r.Server, clientLabel)
	if err != nil {
		return nil, nil, fmt.Errorf("opening the request's session: %w", err)
	}
	return caller, cleanup, nil
}

// personOf is whom an endpoint request is for, the secrets a run stores for
// a person (#3116): the caller's address, "" on a public endpoint.
func personOf(c *Caller) string {
	if c == nil {
		return ""
	}
	return appsecret.PersonOf(c.Email)
}

// endpointClaims is the caller an endpoint request's statements claim to run
// for: nobody on a public or bot_check endpoint.
func endpointClaims(c *Caller) scriptsession.EndpointCaller {
	if c == nil {
		return scriptsession.EndpointCaller{}
	}
	return scriptsession.EndpointCaller{UserID: c.UserID, Email: c.Email}
}

// outcome is how one request ended.
type outcome struct {
	sessionID string
	status    int
	failure   error
	elapsed   time.Duration
}

func (r *Runner) recordFailure(ctx context.Context, t *Target, method string, o outcome) {
	msg := o.failure.Error()
	if len(msg) > maxErrorLen {
		msg = msg[:maxErrorLen]
	}
	if err := r.Bindings.RecordFailure(ctx, epbinding.Failure{
		EndpointID: t.Binding.ID, Version: t.Version.Version, Method: method, Status: o.status,
		Error: msg, DurationMS: o.elapsed.Milliseconds(),
	}); err != nil {
		slog.WarnContext(ctx, "endpoint: recording a failed request failed",
			"endpoint", t.Binding.Name, keyError, logsan.SanitizeForLog(err.Error()))
	}
}

// recordAudit writes the request's one audit row. The handler's own platform
// calls each have theirs under the script principal and the same session id.
func (r *Runner) recordAudit(ctx context.Context, t *Target, req Request, o outcome) {
	if r.Audit == nil {
		return
	}
	params := map[string]any{
		"endpoint": t.Binding.Name, "script": t.Script.Name, "script_id": t.Script.ID,
		"version": t.Version.Version, "method": req.Method, "status": o.status, "auth_mode": t.Binding.AuthMode,
	}
	if req.Caller != nil {
		params["caller"] = req.Caller.Email
		params["caller_id"] = req.Caller.UserID
		if req.Caller.AuthType == AuthTypeSiteTile {
			params["tile_draw"] = true
		}
		if req.Caller.AuthType == AuthTypeApplication {
			// Named as the application environment's person (#2878), never
			// as a platform user.
			params["caller_issuer"], params["caller_subject"] = req.Caller.Issuer, req.Caller.Subject
		}
	}
	if scriptsession.NoWrites(ctx) {
		params["page_capture"] = true
	}
	if req.Asset != "" {
		params["asset"] = req.Asset
	}
	event := middleware.AuditEvent{
		Timestamp: time.Now().UTC(), SessionID: o.sessionID, UserID: t.Script.Principal(), UserEmail: t.Script.OwnerEmail,
		ToolName: "endpoint:" + t.Binding.Name, Success: o.failure == nil, Authorized: true, Source: SourceEndpoint,
		EventKind: string(audit.EventTypeEndpointRequest), DurationMS: o.elapsed.Milliseconds(), Parameters: params,
		Transport: "http",
	}
	if req.Caller != nil {
		event.KeyName = req.Caller.KeyName
	}
	if o.failure != nil {
		event.ErrorMessage = o.failure.Error()
	}
	if err := r.Audit.Log(ctx, event); err != nil {
		slog.WarnContext(ctx, "endpoint: recording the request audit event failed",
			"endpoint", t.Binding.Name, keyError, logsan.SanitizeForLog(err.Error()))
	}
}

// refuseExports is the output writer a request runs with: a request answers
// with what handle returns, so platform.export and platform.publish_data fail
// rather than preview, which would read as written.
type refuseExports struct{}

var errNoExport = errors.New("platform.export and platform.publish_data are not available to an endpoint: " +
	"a request answers with what handle(req) returns")

// Export refuses the output.
func (refuseExports) Export(context.Context, scriptrun.ExportRequest) (*scriptrun.ExportResult, error) {
	return nil, errNoExport
}

// PublishData refuses the refresh.
func (refuseExports) PublishData(context.Context, scriptrun.PublishRequest) (*scriptrun.ExportResult, error) {
	return nil, errNoExport
}
