package scripthandler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/automation/handlerfacts"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epcmd"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/platform/schedulefire"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents/sourcerule"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// The ways a handler operation is refused, which each surface reads by
// identity: an MCP error, or the HTTP status a portal route answers.
var (
	// ErrNotFound is a handler, or a script, that does not exist.
	ErrNotFound = errors.New("not found")
	// ErrNotAllowed is a caller who may not do what they asked.
	ErrNotAllowed = errors.New("not allowed")
	// ErrInvalid is a request that names something wrongly.
	ErrInvalid = errors.New("invalid request")
	// ErrStore is a store that could not be read or written.
	ErrStore = errors.New("the handler store failed")
)

// Refused reports whether err is a caller not allowed to do what they asked,
// by any kind's rule.
func Refused(err error) bool {
	return errors.Is(err, ErrNotAllowed) || errors.Is(err, epbinding.ErrNotAllowed) || errors.Is(err, sourcerule.ErrSourceRefused)
}

// Missing reports whether err is a handler or script that does not exist.
func Missing(err error) bool {
	return errors.Is(err, ErrNotFound) || errors.Is(err, epbinding.ErrNotFound) ||
		errors.Is(err, script.ErrScheduleNotFound) || errors.Is(err, scriptevents.ErrHandlerNotFound)
}

// Failed reports whether err is the platform's failure rather than the
// caller's.
func Failed(err error) bool { return errors.Is(err, ErrStore) || errors.Is(err, epcmd.ErrStore) }

// kindError is err carrying one of the sentinels above: a surface reads the
// sentinel by identity, and the caller reads err's own text, or, for a store
// failure, only that the store failed.
type kindError struct {
	err  error
	kind error
}

func (e *kindError) Error() string   { return e.err.Error() }
func (e *kindError) Unwrap() []error { return []error{e.err, e.kind} }

// storeErr is err as the store's failure.
func storeErr(err error) error { return &kindError{err: err, kind: ErrStore} }

// invalid is err as a request that names something wrongly.
func invalid(err error) error { return &kindError{err: err, kind: ErrInvalid} }

// The keys a handler's id, its kind and its script's name are reported under.
const (
	fieldHandler     = "handler"
	fieldKind        = "kind"
	fieldName        = "name"
	fieldEnabled     = "enabled"
	fieldConnection  = "connection"
	fieldCreatedBy   = "created_by"
	fieldEnvironment = "environment"
)

// Caller is who asks.
type Caller struct {
	Email string
	Admin bool
	// Persona and Roles are the caller's: what a handler version an
	// administrator approves runs with.
	Persona string
	Roles   []string
	// Agent is true when an agent acts for the caller, and Run when an
	// automation does.
	Agent bool
	Run   bool
}

// Service carries out every handler operation, for every surface.
type Service struct {
	View    Reader
	Scripts Scripts
	// Endpoints is the endpoint kind; nil on a deployment that cannot bind
	// a script to an endpoint.
	Endpoints *epcmd.Handler
	Schedules ScheduleStore
	Webhooks  Webhooks
	// Data keeps the data event handlers; nil on a deployment without them.
	Data DataEvents
	// Sources decides which webhook source a caller may name; nil refuses
	// every source. SourceList lists them for a picker.
	Sources    SourceRule
	SourceList SourceLister
	// Now is the clock a new schedule's first fire is computed from.
	Now func() time.Time
	// Calls keeps the tool-call handlers (policy, transform, watch); nil on
	// a deployment that cannot keep them. Versions approves their versions.
	Calls    CallStore
	Versions VersionApprover
	// Approvals is the queue a saved handler version is approved or asked
	// for through; nil approves nothing.
	Approvals *approval.Service
	// OnCallChange is told when a tool-call handler changes, so this
	// replica's index reads it for the next call; nil tells nothing.
	OnCallChange func()
	// CallNames is the name the calls of a connection carry, and whether
	// name is a connection stored under another one (#2649,
	// connid.Resolver.CallName); nil takes every name as its calls' own.
	CallNames func(name string) (bound string, stored bool)
	// Environments checks the application environment a schedule or
	// webhook handler names (#2696); nil refuses naming one.
	Environments appenv.Resolver
	// Saved reads the version a schedule's fire or a webhook's event runs,
	// whose parameters the schedule's arguments must fit and an event gives
	// no value; nil leaves them unchecked.
	Saved schedulefire.Versions
	// Facts reads what each handler did, and checks the version a change of
	// one began from (#3409); nil reads and checks nothing.
	Facts *handlerfacts.Reader
}

// CallName is the name the calls of the connection name names carry, the one
// a tool-call handler matches: an MCP connection's connection_name for the
// instance it is stored under (#2649).
func (s *Service) CallName(name string) string {
	if s == nil || s.CallNames == nil {
		return name
	}
	bound, _ := s.CallNames(name)
	return bound
}

// New is the service over the platform's database, nil without one: there
// is nowhere to keep a handler. callNames is what CallNames says, of the live
// toolkits (connid.CallNamesOver).
func New(db *sql.DB, endpoints *epcmd.Handler, scripts Scripts, callNames func(name string) (string, bool)) *Service {
	if db == nil {
		return nil
	}
	s := &Service{
		View: View{DB: db}, Scripts: scripts, Endpoints: endpoints,
		Schedules: scriptstore.New(db), Webhooks: scriptevents.NewStore(db), Data: scriptevents.NewStore(db), Now: time.Now,
		Calls: callhandler.NewStore(db), CallNames: callNames,
		Environments: appstore.New(db), Saved: scriptstore.New(db), Facts: &handlerfacts.Reader{DB: db},
	}
	if rule := sourcerule.NewRule(db, scripts.GetByID); rule != nil {
		s.Sources, s.SourceList = rule, whsource.NewStore(db, nil)
	}
	return s
}

// SetRequest is one handler_set: the script, the kind, the handler it
// changes ("" adds one, or for an endpoint finds it by name) and the kind's
// settings.
type SetRequest struct {
	Caller
	Script  *script.Script
	Kind    string
	Handler string
	// Endpoint and TimeoutSeconds are an endpoint's settings.
	Endpoint       epcmd.Input
	TimeoutSeconds int
	// Cron, Timezone and Args are a schedule's.
	Cron     string
	Timezone string
	Args     map[string]any
	// EndsOn is the last day a schedule fires, empty for no end: nil keeps a
	// handler's (#3410).
	EndsOn *string
	// EventSource is a webhook handler's.
	EventSource string
	// File is the file a data event handler watches, by its reference or a
	// resource's address, and Approvers who a version is put to when the
	// script needs it approved: nil keeps a handler's.
	File      string
	Approvers *[]string
	// Project is the project a project handler runs for, "" for every one,
	// SubProjects whether for the ones under it too, Events what it runs for and
	// OnlyWhen what a change has to meet: nil keeps a handler's.
	Project     *string
	SubProjects *bool
	Events      []string
	OnlyWhen    *[]ProjectCondition
	// Enabled turns the handler on or off in the write that sets it: nil keeps
	// a handler's, and a new one is on (#3688).
	Enabled *bool
	// Environment is the application environment a schedule's, webhook, data
	// event or project handler's runs execute in (#2696): empty keeps a handler's, and a
	// new one runs in the last.
	Environment string
	// Call is a tool-call handler's match and settings (Args are its
	// script's parameters); Approve approves Version of the script for
	// handlers as the administrator setting it.
	Call    callhandler.Patch
	Approve bool
	// Version is the one whose code was read, for Approve and for a form an
	// administrator opens to callers with no session: another latest one is a
	// basedon.NewerError. Both need it, a form only when none is approved.
	Version int
	// Unapproved sets an endpoint that opens a form no version of which is
	// approved, and leaves the approval to be asked for: an application's
	// import (#3584). The form answers nobody without a session until then.
	Unapproved bool
}

// actsOn reports whether c is the script's owner or an administrator.
func actsOn(sc *script.Script, c Caller) bool { return c.Admin || sc.OwnedBy(c.Email) }

// mayAct refuses a caller who is neither the script's owner nor an
// administrator: a script's handlers are its owner's.
func mayAct(sc *script.Script, c Caller) error {
	if actsOn(sc, c) {
		return nil
	}
	return fmt.Errorf("the script %s is not yours: its owner or an administrator acts on its handlers: %w", sc.Name, ErrNotAllowed)
}

// Set creates or changes one of a script's handlers and returns it as
// handler_get reports it.
func (s *Service) Set(ctx context.Context, req SetRequest) (map[string]any, error) {
	k, err := s.checkSet(ctx, req)
	if err != nil {
		return nil, err
	}
	if req.Handler != "" && req.Enabled != nil && req.onlyEnabled() {
		return s.Enable(ctx, req.Handler, *req.Enabled, req.Caller)
	}
	switch k.Name {
	case KindIntegration:
		return nil, errIntegration("chosen")
	case KindEndpoint:
		return s.setEndpoint(ctx, req)
	case KindSchedule:
		return s.setSchedule(ctx, req)
	case KindPolicy, KindTransform, KindWatch:
		req.Call.Args = req.Args
		return s.setCall(ctx, req)
	case KindData:
		return s.setData(ctx, req)
	case KindProject:
		return s.setProject(ctx, req)
	}
	return s.setWebhook(ctx, req)
}

// onlyEnabled reports whether req names nothing to change but whether its
// handler is on, so that the settings it leaves out are not asked for.
func (req SetRequest) onlyEnabled() bool {
	return reflect.ValueOf(SetRequest{
		Endpoint: req.Endpoint, TimeoutSeconds: req.TimeoutSeconds, Cron: req.Cron, Timezone: req.Timezone, Args: req.Args, EndsOn: req.EndsOn,
		EventSource: req.EventSource, File: req.File, Approvers: req.Approvers, Environment: req.Environment,
		Project: req.Project, SubProjects: req.SubProjects, Events: req.Events, OnlyWhen: req.OnlyWhen,
		Call: req.Call, Approve: req.Approve, Version: req.Version,
	}).IsZero()
}

// checkSet is req's kind once the caller may set it: the script is named,
// theirs, not a library, and holds the handler req changes.
func (s *Service) checkSet(ctx context.Context, req SetRequest) (Kind, error) {
	k, err := checkKind(req.Kind)
	if err != nil {
		return Kind{}, err
	}
	if req.Script == nil {
		return Kind{}, fmt.Errorf("a handler names its script: %w", ErrInvalid)
	}
	if err := mayAct(req.Script, req.Caller); err != nil {
		return Kind{}, err
	}
	if req.Script.Library {
		return Kind{}, libraryRefusal(req.Script)
	}
	if req.Environment != "" && !slices.Contains([]string{KindSchedule, KindWebhook, KindData, KindProject}, k.Name) {
		return Kind{}, fmt.Errorf("a %s handler takes no environment; only a schedule, webhook, data or project handler runs in one: %w", k.Name, ErrInvalid)
	}
	return k, s.holds(ctx, req, k)
}

// libraryRefusal is why a handler cannot be set on a library. A library whose
// source defines a function the platform calls, saved before that function
// made a script one (#2852), becomes a script on its next save unless another
// script loads it, and the refusal says so.
func libraryRefusal(sc *script.Script) error {
	if !scriptlib.SourceIsLibrary(sc.Source) {
		return fmt.Errorf("script %s is stored as a library, though its source defines a function the platform calls; "+
			"save it again (manage_script update) and it becomes a script, unless another script loads it, then set the handler: %w",
			sc.Name, ErrInvalid)
	}
	return fmt.Errorf("script %s is a library, which other scripts load and which never runs, so nothing starts it: %w", sc.Name, ErrInvalid)
}

// holds refuses a handler req names that is not one of its script's
// handlers of its kind.
func (s *Service) holds(ctx context.Context, req SetRequest, k Kind) error {
	if req.Handler == "" {
		return nil
	}
	h, err := s.View.Get(ctx, req.Handler)
	if err != nil {
		return storeOr(err)
	}
	if h.ScriptID != req.Script.ID || h.Kind != k.Name {
		return fmt.Errorf("script %s has no %s handler %s: %w", req.Script.Name, k.Name, req.Handler, ErrNotFound)
	}
	return nil
}

// Resolve is the handler with the id and its script, once the caller may act
// on the script's handlers.
func (s *Service) Resolve(ctx context.Context, id string, c Caller) (Handler, *script.Script, error) {
	if id == "" {
		return Handler{}, nil, fmt.Errorf("handler is required: the id handler_list and handler_set report: %w", ErrInvalid)
	}
	h, err := s.View.Get(ctx, id)
	if err != nil {
		return Handler{}, nil, storeOr(err)
	}
	sc, err := s.Scripts.GetByID(ctx, h.ScriptID)
	if err != nil {
		return Handler{}, nil, storeErr(fmt.Errorf("reading handler %s's script: %w", id, err))
	}
	if sc == nil {
		return Handler{}, nil, fmt.Errorf("no handler %s: %w", id, ErrNotFound)
	}
	if err := mayAct(sc, c); err != nil {
		return Handler{}, nil, err
	}
	return h, sc, nil
}

// Get is one handler, as its kind describes it.
func (s *Service) Get(ctx context.Context, id string, c Caller) (map[string]any, error) {
	h, sc, err := s.Resolve(ctx, id, c)
	if err != nil {
		return nil, err
	}
	if callhandler.IsKind(h.Kind) {
		return s.describeCall(ctx, h, sc, c)
	}
	return s.describe(ctx, h, sc)
}

// Enable turns one handler on or off and returns it as Get does.
func (s *Service) Enable(ctx context.Context, id string, enabled bool, c Caller) (map[string]any, error) {
	h, sc, err := s.Resolve(ctx, id, c)
	if err != nil {
		return nil, err
	}
	switch h.Kind {
	case KindIntegration:
		return nil, errIntegration("turned off by clearing it")
	case KindEndpoint:
		err = s.enableEndpoint(ctx, h, sc, enabled, c)
	case KindSchedule:
		err = s.enableSchedule(ctx, h, enabled, c)
	case KindPolicy, KindTransform, KindWatch:
		if err := s.enableCall(ctx, h, enabled, c); err != nil {
			return nil, err
		}
		return s.describeCall(ctx, h, sc, c)
	case KindData:
		err = s.enableData(ctx, h, enabled, c)
	case KindProject:
		err = inProject(func(p Projects) error { return p.Enable(ctx, h.ID, enabled, c) })
	default:
		err = s.enableWebhook(ctx, h, enabled, c)
	}
	if err != nil {
		return nil, err
	}
	return s.describe(ctx, h, sc)
}

// enableSchedule turns a schedule handler on or off.
func (s *Service) enableSchedule(ctx context.Context, h Handler, enabled bool, c Caller) error {
	if err := s.Schedules.EnableSchedule(ctx, h.ID, enabled, c.Email); err != nil {
		return storeOr(err)
	}
	return nil
}

// enableWebhook turns a webhook handler on or off.
func (s *Service) enableWebhook(ctx context.Context, h Handler, enabled bool, c Caller) error {
	if err := s.mayRunFor(ctx, h, enabled, c); err != nil {
		return err
	}
	if err := s.Webhooks.EnableHandler(ctx, h.ID, enabled, c.Email); err != nil {
		return storeOr(err)
	}
	return nil
}

// mayRunFor holds turning a webhook handler on to the rule adding one is held
// to: someone other than an administrator turns on only a handler for the
// source of a form they own, so a handler an administrator added for any
// other source, then turned off, stays off. Turning one off is anyone's who
// may act on the script.
func (s *Service) mayRunFor(ctx context.Context, h Handler, enabled bool, c Caller) error {
	if !enabled || c.Admin {
		return nil
	}
	if s.Sources == nil {
		return errNoSources
	}
	return s.checkSource(ctx, h.Target, c)
}

// Delete removes one handler. A schedule that produced runs is refused: it
// is disabled instead, because its runs name it.
func (s *Service) Delete(ctx context.Context, id string, c Caller) (map[string]any, error) {
	h, sc, err := s.Resolve(ctx, id, c)
	if err != nil {
		return nil, err
	}
	switch h.Kind {
	case KindIntegration:
		return nil, errIntegration("cleared")
	case KindEndpoint:
		err = s.deleteEndpoint(ctx, h, sc, c)
	case KindSchedule:
		err = s.Schedules.DeleteSchedule(ctx, h.ID)
		if errors.Is(err, scriptstore.ErrScheduleHasRuns) {
			return nil, fmt.Errorf("schedule handler %s of %s produced runs, which name it, so it is kept: "+
				"disable it with handler_disable: %w", h.ID, sc.Name, ErrNotAllowed)
		}
	case KindPolicy, KindTransform, KindWatch:
		err = s.deleteCall(ctx, h, c)
	case KindData:
		err = s.Data.DeleteDataHandler(ctx, h.ID)
	case KindProject:
		err = inProject(func(p Projects) error { return p.Delete(ctx, h.ID) })
	default:
		err = s.Webhooks.DeleteHandler(ctx, h.ID)
	}
	if err != nil {
		return nil, storeOr(err)
	}
	return map[string]any{fieldHandler: h.ID, fieldKind: h.Kind, fieldName: sc.Name, "deleted": true}, nil
}

// List is one page of the handlers filter matches: every handler for an
// administrator, and the handlers of the caller's own scripts for anyone
// else.
func (s *Service) List(ctx context.Context, f Filter, c Caller) ([]Handler, int, error) {
	if err := CheckTypes(f.Types); err != nil {
		return nil, 0, err
	}
	if !c.Admin {
		f.OwnerEmail = c.Email
		if f.OwnerEmail == "" {
			return []Handler{}, 0, nil
		}
	}
	out, total, err := s.View.List(ctx, f)
	if err != nil {
		return nil, 0, storeErr(err)
	}
	return out, total, nil
}

// TypesOf is each script's handler types; a script with none is absent.
func (s *Service) TypesOf(ctx context.Context, scriptIDs []string) (map[string][]string, error) {
	out, err := s.View.TypesOf(ctx, scriptIDs)
	if err != nil {
		return nil, storeErr(err)
	}
	return out, nil
}

// Check is the save gate's question of every handler the script holds
// (#2441): why a version with source could not serve one of them, "" when it
// could serve them all. It names the handler refused.
func (s *Service) Check(ctx context.Context, sc *script.Script, source string) string {
	if s == nil || sc == nil || sc.ID == "" {
		return ""
	}
	held, _, err := s.View.List(ctx, Filter{ScriptIDs: []string{sc.ID}})
	if err != nil {
		// The save is not refused over a read that failed: the handlers'
		// own checks still refuse to run a version that cannot serve them.
		slog.WarnContext(ctx, "handlers: reading a script's handlers for its save failed", "error", logsan.SanitizeForLog(err.Error()))
		return ""
	}
	for _, h := range held {
		if refusal := checkOne(h, source); refusal != "" {
			return refusal
		}
	}
	return ""
}

// checkOne is why source could not serve h, "" when it could.
func checkOne(h Handler, source string) string {
	if h.Type == TypeForm && !isForm(source) {
		return fmt.Sprintf("this script is the form %q (endpoint handler %s), and this version defines no form_spec(req) and "+
			"form_submit(req, values), so it was not saved; delete the handler first to make the script something else", h.Target, h.ID)
	}
	k, ok := KindOf(h.Kind)
	if !ok || k.Check == nil {
		return ""
	}
	if err := k.Check(source); err != nil {
		if h.Kind == KindEndpoint {
			return fmt.Sprintf("this script answers the endpoint %q (endpoint handler %s): %s, so it was not saved", h.Target, h.ID, err)
		}
		return fmt.Sprintf("this script holds %s handler %s: %s, so it was not saved", h.Kind, h.ID, err)
	}
	return ""
}

// errIntegration refuses acting on an integration's script through the
// handler commands: it is chosen, changed and cleared where the operation is.
func errIntegration(what string) error {
	return fmt.Errorf("an integration's script is %s by %s: %w", what, integrationCreator, ErrNotAllowed)
}

// describe is one handler as its kind reports it.
func (s *Service) describe(ctx context.Context, h Handler, sc *script.Script) (map[string]any, error) {
	switch h.Kind {
	case KindIntegration:
		return map[string]any{
			fieldHandler: h.ID, fieldKind: h.Kind, fieldName: sc.Name, "operation": h.Target,
			"enabled": h.Enabled, "chosen_in": "Admin > Settings > Integrations",
		}, nil
	case KindEndpoint:
		return s.describeEndpoint(ctx, h, sc)
	case KindSchedule:
		sched, err := s.Schedules.ScheduleByID(ctx, h.ID)
		if err != nil {
			return nil, storeOr(err)
		}
		return s.withFire(ctx, scheduleFields(sc, sched), sc, sched), nil
	case KindData:
		return s.describeData(ctx, h, sc)
	case KindProject:
		return s.describeProject(ctx, h, sc)
	}
	w, err := s.Webhooks.HandlerByID(ctx, h.ID)
	if err != nil {
		return nil, storeOr(err)
	}
	return s.withEvent(ctx, webhookFields(sc, w), sc, w.Environment), nil
}

// storeOr is err as a caller reads it: a missing handler, a refusal and an
// invalid request as they are, and anything else the store's failure.
func storeOr(err error) error {
	if Missing(err) || Refused(err) || errors.Is(err, ErrInvalid) {
		return err
	}
	return storeErr(err)
}

// Offer is one kind as adding a handler to a script offers it: whether the
// caller may add one, why not when they may not, and what the script must
// define.
type Offer struct {
	Kind     string `json:"kind"`
	Allowed  bool   `json:"allowed"`
	Reason   string `json:"reason,omitempty"`
	Contract string `json:"contract"`
}

// Offers is every kind as adding a handler to sc offers it to the caller. An
// integration is not offered: its script is chosen where the operation is.
func (s *Service) Offers(ctx context.Context, sc *script.Script, c Caller) ([]Offer, error) {
	out := make([]Offer, 0, len(kinds))
	for _, k := range kinds {
		if k.Name == KindIntegration {
			continue
		}
		reason, err := s.offerRefusal(ctx, sc, c, k.Name)
		if err != nil {
			return nil, err
		}
		out = append(out, Offer{Kind: k.Name, Allowed: reason == "", Reason: reason, Contract: k.Contract})
	}
	return out, nil
}

// offerRefusal is why the caller may not add a handler of kind to sc, ""
// when they may.
func (s *Service) offerRefusal(ctx context.Context, sc *script.Script, c Caller, kind string) (string, error) {
	switch {
	case !actsOn(sc, c):
		return "Only the script's owner or an administrator adds its handlers.", nil
	case sc.Library:
		return "A library is loaded by other scripts and never runs.", nil
	case callhandler.IsKind(kind):
		return s.callOffer(c, kind), nil
	case kind == KindEndpoint:
		return s.endpointOffer(ctx, sc, c)
	}
	return s.notDeployed(kind), nil
}

// notDeployed is what this deployment lacks for a handler of kind, "" for
// nothing.
func (s *Service) notDeployed(kind string) string {
	switch {
	case kind == KindWebhook && s.Sources == nil:
		return "This deployment has no webhook sources."
	case kind == KindData && s.Data == nil:
		return "This deployment keeps no files."
	case kind == KindProject && projects.Load() == nil:
		return "This deployment has no projects."
	}
	return ""
}

// endpointOffer is offerRefusal for an endpoint.
func (s *Service) endpointOffer(ctx context.Context, sc *script.Script, c Caller) (string, error) {
	switch {
	case s.Endpoints == nil:
		return "This deployment cannot bind scripts to endpoints.", nil
	case c.Admin || sc.IsForm:
		return "", nil
	}
	refusal, err := s.Endpoints.Unbindable(ctx, sc.ID, c.Email, c.Run)
	if err != nil || refusal == "" {
		return "", err
	}
	return "An administrator adds an endpoint to a script that is not a form. " + refusal + ".", nil
}

// callOffer is offerRefusal for a tool-call kind.
func (s *Service) callOffer(c Caller, kind string) string {
	switch {
	case !c.Admin:
		return "An administrator adds a " + kind + ": it runs with an administrator's authority on other people's calls."
	case s.Calls == nil:
		return "This deployment cannot keep tool-call handlers."
	}
	return ""
}

// checkEnvironment refuses an environment the script's application does not
// have, or any for a script no application holds (#2696).
func (s *Service) checkEnvironment(ctx context.Context, sc *script.Script, env string) error {
	if env == "" {
		return nil
	}
	if s.Environments == nil {
		return fmt.Errorf("environment %q: this deployment keeps no application environments: %w", env, ErrInvalid)
	}
	res, err := s.Environments.ForScript(ctx, sc.ID, env)
	if errors.Is(err, appenv.ErrNoEnvironment) {
		return fmt.Errorf("the application holding script %s has no environment %q: %w", sc.Name, env, ErrInvalid)
	}
	if err != nil {
		return storeErr(err)
	}
	if !res.OK {
		return fmt.Errorf("script %s belongs to no application, so its handlers run in no environment: %w", sc.Name, ErrInvalid)
	}
	return nil
}

// RunVersion is the version a run of sc started by hand executes: the one
// its application's last environment runs. A nil service resolves no
// environment.
func (s *Service) RunVersion(ctx context.Context, sc *script.Script) (int, error) {
	if s == nil {
		return sc.RunVersion(), nil
	}
	return appenv.RunVersionIn(ctx, s.Environments, sc, "")
}

// ServedVersion is the version an address of sc serves: the one its
// application's last environment runs or, while no release there holds sc, the
// one sc itself names, so an address can be set before the first promotion.
func (s *Service) ServedVersion(ctx context.Context, sc *script.Script) (int, error) {
	version, err := s.RunVersion(ctx, sc)
	if err != nil && !errors.Is(err, appenv.ErrRead) {
		version, err = sc.RunVersion(), nil
	}
	if err != nil {
		return 0, storeErr(err)
	}
	return version, nil
}

// environmentLister lists the environments of the application holding a
// script (appstore.Store).
type environmentLister interface {
	EnvironmentNames(ctx context.Context, scriptID string) ([]string, error)
}

// EnvironmentNames is the environments a schedule, webhook or data handler of the
// script may run in, in promotion order; empty for a script no application
// holds (#2696).
func (s *Service) EnvironmentNames(ctx context.Context, scriptID string) ([]string, error) {
	if l, ok := s.Environments.(environmentLister); ok {
		names, err := l.EnvironmentNames(ctx, scriptID)
		if err != nil {
			return nil, storeErr(err)
		}
		return names, nil
	}
	return []string{}, nil
}

// SetEnvironment points a schedule, webhook, data or project handler at the application
// environment its runs execute in (#2696) and returns it as Get does.
func (s *Service) SetEnvironment(ctx context.Context, id, env string, c Caller) (map[string]any, error) {
	h, sc, err := s.Resolve(ctx, id, c)
	if err != nil {
		return nil, err
	}
	if env == "" {
		return nil, fmt.Errorf("environment is required: the application environment the handler runs in: %w", ErrInvalid)
	}
	if err := s.checkEnvironment(ctx, sc, env); err != nil {
		return nil, err
	}
	if err := s.move(ctx, h, sc, env, c); err != nil {
		return nil, err
	}
	return s.Get(ctx, id, c)
}

// move points one handler at an environment its runs may execute in.
func (s *Service) move(ctx context.Context, h Handler, sc *script.Script, env string, c Caller) error {
	if h.Kind == KindSchedule {
		return s.moveSchedule(ctx, sc, h.ID, env, c.Email)
	}
	if h.Kind != KindWebhook && h.Kind != KindData && h.Kind != KindProject {
		return fmt.Errorf("handler %s is a %s handler; only a schedule, webhook, data or project handler runs in an environment: %w", h.ID, h.Kind, ErrInvalid)
	}
	if err := s.checkEventRun(ctx, sc, env); err != nil {
		return err
	}
	switch h.Kind {
	case KindData:
		return s.moveData(ctx, h.ID, env, c.Email)
	case KindProject:
		return inProject(func(p Projects) error { return p.Move(ctx, h.ID, env, c.Email) })
	}
	w := scriptevents.Handler{ID: h.ID, Source: h.Target}
	normal, err := s.normalEnvironment(ctx, sc, env)
	if err != nil {
		return err
	}
	return s.moveWebhook(ctx, &w, normal, SetRequest{Caller: c, Environment: env})
}
