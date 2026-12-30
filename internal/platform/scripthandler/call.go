package scripthandler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// CallStore keeps tool-call handlers (callhandler.Store).
type CallStore interface {
	Insert(ctx context.Context, h *callhandler.Handler) error
	Update(ctx context.Context, h *callhandler.Handler) error
	Get(ctx context.Context, id string) (*callhandler.Handler, error)
	ByScript(ctx context.Context, scriptID string) ([]callhandler.Handler, error)
	SetEnabled(ctx context.Context, id string, enabled bool, by string) error
	Delete(ctx context.Context, id string) error
	Failures(ctx context.Context, handlerID string, limit int) ([]callhandler.Failure, error)
}

// VersionApprover is what a tool-call handler's version approval is read and
// recorded through (approval.Service).
type VersionApprover interface {
	// ApproveFor records an administrator's approval of version of sc for its
	// tool-call handlers, with their roles.
	ApproveFor(ctx context.Context, c Caller, sc *script.Script, version int) error
	// State is the version sc's handlers run, who approved it, and the
	// newest version waiting for approval (0 for none).
	State(ctx context.Context, sc *script.Script) (running int, approver string, waiting int)
	// Looked refuses version of sc when it is not the latest (0 is not said).
	Looked(ctx context.Context, sc *script.Script, version int) error
	// Source is the source of version of sc, false when it cannot be read.
	Source(ctx context.Context, sc *script.Script, version int) (string, bool)
}

// recentFailures is how many failures handler_get shows an administrator.
const recentFailures = 10

// errCallAdmin refuses someone other than an administrator acting on a
// tool-call handler.
func errCallAdmin(kind string) error {
	return fmt.Errorf("an administrator adds, changes, turns on and off, and deletes a %s: it runs with an administrator's "+
		"authority on other people's calls: %w", kind, ErrNotAllowed)
}

// setCall adds a tool-call handler to req's script, or changes the one req
// names, and returns it as handler_get reports it.
func (s *Service) setCall(ctx context.Context, req SetRequest) (map[string]any, error) {
	if !req.Admin {
		return nil, errCallAdmin(req.Kind)
	}
	if s.Calls == nil {
		return nil, fmt.Errorf("this deployment cannot keep tool-call handlers: %w", ErrInvalid)
	}
	h, err := s.callFor(ctx, req)
	if err != nil {
		return nil, err
	}
	adding := h.ID == ""
	req.Call.Apply(h)
	if req.Enabled != nil {
		h.Enabled = *req.Enabled
	}
	h.Normalize()
	if err := h.Validate(); err != nil {
		return nil, invalid(err)
	}
	if err := s.checkCall(ctx, req, h, adding); err != nil {
		return nil, err
	}
	if h.ID == "" {
		h.CreatedBy = req.Email
		err = s.Calls.Insert(ctx, h)
	} else {
		h.UpdatedBy = req.Email
		err = s.Calls.Update(ctx, h)
	}
	if err != nil {
		return nil, storeOr(err)
	}
	s.changed()
	if req.Approve && s.Versions != nil {
		if err := s.Versions.ApproveFor(ctx, req.Caller, req.Script, req.Version); err != nil {
			return nil, storeOr(err)
		}
	}
	return s.callFields(ctx, req.Script, *h, req.Caller), nil
}

// checkCall refuses a tool-call handler no call would meet as it is set
// (#2649), one that applies to everyone without the administrator choosing
// that (#2650), and one whose script's version could not serve its kind
// (#2650), and an approval of a version that is not the latest (#3584): the refusal the save gate gives that version.
func (s *Service) checkCall(ctx context.Context, req SetRequest, h *callhandler.Handler, adding bool) error {
	if s.CallNames != nil {
		if bound, stored := s.CallNames(h.Connection); stored {
			return fmt.Errorf("connection %q is stored under that name, and its calls carry %q, the name a %s matches: "+
				"name %q: %w", h.Connection, bound, h.Kind, bound, ErrInvalid)
		}
	}
	if err := req.Call.CheckWho(h, adding); err != nil {
		return invalid(err)
	}
	if req.Approve && s.Versions != nil {
		if err := s.Versions.Looked(ctx, req.Script, req.Version); err != nil {
			return err
		}
	}
	version, source := s.runSource(ctx, req)
	if k, ok := KindOf(h.Kind); ok && k.Check != nil {
		if err := k.Check(source); err != nil {
			return fmt.Errorf("version %d of script %s cannot be a %s: %w: %w", version, req.Script.Name, h.Kind, err, ErrInvalid)
		}
	}
	if req.Approve && s.Versions != nil && req.Version <= 0 {
		return s.versionAsked(ctx, req.Script)
	}
	return nil
}

// versionAsked refuses an approval that names no version, saying which one there
// is to read (#3584): what runs is the version that an administrator has read.
func (s *Service) versionAsked(ctx context.Context, sc *script.Script) error {
	waits := fmt.Sprintf("version %d of %s is the latest", sc.Version, sc.Name)
	if running, _, waiting := s.Versions.State(ctx, sc); waiting > running {
		waits = fmt.Sprintf("%s, and version %d waits for approval", waits, waiting)
	}
	return fmt.Errorf("approve needs version, the one whose code you read: %s; read it, then send approve=true with version=%d: %w",
		waits, sc.Version, ErrInvalid)
}

// runSource is the version of req's script its tool-call handlers will run
// once req is set, and its source: the latest when req approves it or none is
// approved, else the one approved.
func (s *Service) runSource(ctx context.Context, req SetRequest) (version int, source string) {
	sc := req.Script
	if req.Approve || s.Versions == nil {
		return sc.Version, sc.Source
	}
	running, _, _ := s.Versions.State(ctx, sc)
	if running == 0 || running == sc.Version {
		return sc.Version, sc.Source
	}
	if src, ok := s.Versions.Source(ctx, sc, running); ok {
		return running, src
	}
	return sc.Version, sc.Source
}

// callFor is the handler req changes, or a new one of its kind for its
// script, refusing a script already holding the most of a kind.
func (s *Service) callFor(ctx context.Context, req SetRequest) (*callhandler.Handler, error) {
	if req.Handler != "" {
		return s.existingCall(ctx, req)
	}
	held, err := s.Calls.ByScript(ctx, req.Script.ID)
	if err != nil {
		return nil, storeErr(err)
	}
	n := 0
	for _, h := range held {
		if h.Kind == req.Kind {
			n++
		}
	}
	if n >= MaxPerKind {
		return nil, fmt.Errorf("script %s already holds %d %s handlers, the most a script may: %w", req.Script.Name, n, req.Kind, ErrInvalid)
	}
	return &callhandler.Handler{ScriptID: req.Script.ID, Kind: req.Kind, Enabled: true}, nil
}

// failuresListed is how many of a handler's recent failures its page lists.
const failuresListed = 100

// existingCall is the handler req names, when it is one of req's script's
// handlers of req's kind.
func (s *Service) existingCall(ctx context.Context, req SetRequest) (*callhandler.Handler, error) {
	h, err := s.Calls.Get(ctx, req.Handler)
	if errors.Is(err, callhandler.ErrNotFound) || (err == nil && (h.ScriptID != req.Script.ID || h.Kind != req.Kind)) {
		return nil, fmt.Errorf("script %s has no %s handler %s: %w", req.Script.Name, req.Kind, req.Handler, ErrNotFound)
	}
	if err != nil {
		return nil, storeErr(err)
	}
	return h, nil
}

// enableCall turns a tool-call handler on or off: an administrator's.
func (s *Service) enableCall(ctx context.Context, h Handler, enabled bool, c Caller) error {
	if !c.Admin {
		return errCallAdmin(h.Kind)
	}
	if err := s.Calls.SetEnabled(ctx, h.ID, enabled, c.Email); err != nil {
		return storeOr(callErr(err))
	}
	s.changed()
	return nil
}

// deleteCall removes a tool-call handler: an administrator's.
func (s *Service) deleteCall(ctx context.Context, h Handler, c Caller) error {
	if !c.Admin {
		return errCallAdmin(h.Kind)
	}
	if err := callErr(s.Calls.Delete(ctx, h.ID)); err != nil {
		return err
	}
	s.changed()
	return nil
}

// changed tells this replica's index a tool-call handler changed, before
// the database's notice reaches it.
func (s *Service) changed() {
	if s.OnCallChange != nil {
		s.OnCallChange()
	}
}

// callErr is a store's not-found as the service's.
func callErr(err error) error {
	if errors.Is(err, callhandler.ErrNotFound) {
		return fmt.Errorf("handler %w: %w", ErrNotFound, err)
	}
	return err
}

// describeCall is one tool-call handler as handler_get reports it.
func (s *Service) describeCall(ctx context.Context, h Handler, sc *script.Script, c Caller) (map[string]any, error) {
	ch, err := s.Calls.Get(ctx, h.ID)
	if err != nil {
		return nil, storeOr(callErr(err))
	}
	return s.callFields(ctx, sc, *ch, c), nil
}

// callFields is a tool-call handler's fields: its match and settings, the
// version it runs and the one waiting, and, for an administrator, its recent
// failures. What a failure holds (another person's call, what the script
// printed for it) is an administrator's only.
func (s *Service) callFields(ctx context.Context, sc *script.Script, h callhandler.Handler, c Caller) map[string]any {
	out := map[string]any{
		fieldHandler: h.ID, fieldKind: h.Kind, fieldName: sc.Name, "script_id": sc.ID,
		fieldConnection: h.Connection, "operations": h.Operations, "personas": h.Personas, "users": h.Users,
		"everyone":   h.Everyone(),
		"conditions": nonNilConds(h.Conditions), settingArgs: h.Args, "timeout_ms": h.TimeoutMS, "on_failure": h.OnFailure,
		"items_path": h.ItemsPath, "writes": h.Writes, "protected": h.Protected, "order": h.Order,
		"plan": h.Plan, "plan_margin": h.PlanMargin,
		fieldEnabled: h.Enabled, "contract": callhandler.Contract(h.Kind), fieldCreatedBy: h.CreatedBy,
	}
	if s.Versions != nil {
		running, approver, waiting := s.Versions.State(ctx, sc)
		out["running_version"], out["approved_by"], out["waiting_version"] = running, approver, waiting
	}
	if c.Admin {
		failures, err := s.Calls.Failures(ctx, h.ID, recentFailures)
		if err == nil {
			out["recent_failures"] = failures
		}
	}
	return out
}

// Failures is a tool-call handler's newest failures: an administrator's
// only, ErrNotFound for anyone else, as if there were none to name.
func (s *Service) Failures(ctx context.Context, id string, c Caller) ([]callhandler.Failure, error) {
	if !c.Admin {
		return nil, fmt.Errorf("no handler %s: %w", id, ErrNotFound)
	}
	h, _, err := s.Resolve(ctx, id, c)
	if err != nil {
		return nil, err
	}
	if !callhandler.IsKind(h.Kind) {
		return nil, fmt.Errorf("handler %s is a %s, which keeps no failures here: %w", id, h.Kind, ErrInvalid)
	}
	out, err := s.Calls.Failures(ctx, id, failuresListed)
	if err != nil {
		return nil, storeErr(err)
	}
	return out, nil
}

func nonNilConds(c []callhandler.Condition) []callhandler.Condition {
	if c == nil {
		return []callhandler.Condition{}
	}
	return c
}

// ApprovalVersions is the VersionApprover over the Approvals queue: a
// tool-call handler runs the highest version approved for call_handler, with
// the roles of the administrator who approved it.
type ApprovalVersions struct {
	Approvals *approval.Service
}

// ApproveFor records an administrator's approval of a version for handlers.
func (a ApprovalVersions) ApproveFor(ctx context.Context, c Caller, sc *script.Script, version int) error {
	return a.Approvals.ApproveForHandlers(ctx, actorOf(c), sc, version)
}

// Looked refuses version of sc when another one is the latest.
func (a ApprovalVersions) Looked(ctx context.Context, sc *script.Script, version int) error {
	return a.Approvals.Looked(ctx, sc, version)
}

// State is the version sc's handlers run, who approved it, and the version
// waiting.
func (a ApprovalVersions) State(ctx context.Context, sc *script.Script) (running int, approver string, waiting int) {
	if run, ok := a.Approvals.HandlerRunAs(ctx, sc.ID); ok {
		running, approver = run.Version, run.Approver
	}
	return running, approver, a.Approvals.PendingHandlerVersion(ctx, sc.ID)
}

// Source is the source of version of sc, false when it cannot be read.
func (a ApprovalVersions) Source(ctx context.Context, sc *script.Script, version int) (string, bool) {
	if a.Approvals == nil || a.Approvals.Scripts == nil {
		return "", false
	}
	v, err := a.Approvals.Scripts.GetVersion(ctx, sc.ID, version)
	if err != nil || v == nil {
		return "", false
	}
	return v.Source, true
}

func actorOf(c Caller) approval.Actor {
	return approval.Actor{Email: c.Email, Persona: c.Persona, Admin: c.Admin, Roles: c.Roles, Agent: c.Agent}
}

// VersionSaved is what a landed save of sc does to its tool-call handlers:
// with none it does nothing; otherwise an administrator's save approves the
// version, unless it holds code of somebody else nobody approved, and any
// other save files a request an administrator decides, the approved version
// running meanwhile. It is the save gate's HandlersSaved.
func (s *Service) VersionSaved(ctx context.Context, sc *script.Script, caller scriptsave.Caller, base int) *scriptsave.HandlerSave {
	if s == nil || s.Calls == nil || s.Approvals == nil || sc == nil {
		return nil
	}
	held, err := s.Calls.ByScript(ctx, sc.ID)
	if err != nil || len(held) == 0 {
		return nil
	}
	actor := approval.Actor{Email: caller.Email, Persona: caller.Persona, Admin: caller.Admin, Roles: caller.Roles, Agent: caller.Agent}
	did, err := s.Approvals.HandlerVersionSaved(ctx, actor, sc, sc.Version, base)
	if err != nil {
		slog.WarnContext(ctx, "handlers: recording a handler version's approval failed", "script", sc.Name,
			"error", logsan.SanitizeForLog(err.Error()))
		return &scriptsave.HandlerSave{Version: sc.Version, Message: fmt.Sprintf("Version %d is saved, but not approved for the script's tool-call handlers "+
			"and no request for it could be filed: they keep the version approved before. An administrator approves it with handler_set approve=true version=%d.", sc.Version, sc.Version)}
	}
	out := &scriptsave.HandlerSave{
		Approved: did.Approved, Version: did.Version, RunningVersion: did.RunningVersion, Request: did.Request, Message: did.Message,
	}
	for _, l := range did.Unapproved {
		out.Unapproved = append(out.Unapproved, scriptsave.UnapprovedCode(l))
	}
	return out
}
