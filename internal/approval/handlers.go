package approval

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// RunAs is what a script's tool-call handlers run (#2436): the highest
// version approved for call_handler, and the administrator who approved it,
// whose roles it runs with.
type RunAs struct {
	Version  int
	Approver string
	Roles    []string
	// SelfApproved says the approver saved or bound it themselves.
	SelfApproved bool
}

// HandlerRunAs is what sc's tool-call handlers run; ok is false when no
// version is approved, and then nothing runs. A failure to read is logged
// and reads as none.
func (s *Service) HandlerRunAs(ctx context.Context, scriptID string) (RunAs, bool) {
	if s == nil || s.Store == nil || scriptID == "" {
		return RunAs{}, false
	}
	r, err := s.Store.LatestApproved(ctx, scriptID, PurposeCallHandler)
	if errors.Is(err, ErrNotFound) {
		return RunAs{}, false
	}
	if err != nil {
		slog.WarnContext(ctx, "approvals: reading a handler's approved version failed", "error", logsan.SanitizeForLog(err.Error()))
		return RunAs{}, false
	}
	return RunAs{Version: r.Version, Approver: r.DecidedBy, Roles: r.DecidedRoles, SelfApproved: r.SelfApproved}, true
}

// PendingHandlerVersion is the newest version of a script waiting for an
// administrator's approval for handlers, 0 for none.
func (s *Service) PendingHandlerVersion(ctx context.Context, scriptID string) int {
	if s == nil || s.Store == nil || scriptID == "" {
		return 0
	}
	pending, err := s.Store.List(ctx, Filter{Status: StatusPending, ScriptID: scriptID, Purpose: PurposeCallHandler, Limit: 1})
	if err != nil || len(pending) == 0 {
		return 0
	}
	return pending[0].Version
}

// ApproveForHandlers records an administrator's approval of a version of sc
// for its tool-call handlers, with their roles,
// marked self-approved: an administrator saving or binding a handler's script
// approves what they saved or bound. A version already approved, or older
// than one approved, records nothing.
func (s *Service) ApproveForHandlers(ctx context.Context, actor Actor, sc *script.Script, version int) error {
	if !actor.Admin {
		return fmt.Errorf("an administrator approves a handler's version: %w", ErrNotAllowed)
	}
	if version <= 0 {
		return refused("name the version of %s to approve", sc.Name)
	}
	if cur, ok := s.HandlerRunAs(ctx, sc.ID); ok && cur.Version >= version {
		return nil
	}
	id, err := s.handlerRequest(ctx, actor, sc, version, "approved for handlers by an administrator")
	if err != nil {
		return err
	}
	_, err = s.Store.Decide(ctx, id, Decision{Status: StatusApproved, By: actor.Email, SelfApproved: true, At: s.now(), Roles: actor.Roles})
	return err
}

// Lines is code somebody wrote and nobody approved: the version that first
// had it and that version's author.
type Lines struct {
	Version int
	By      string
}

// HandlerSave is what a save did to the version a script's tool-call handlers
// run.
type HandlerSave struct {
	// Approved is whether the save approved the version it made.
	Approved bool
	Version  int
	// RunningVersion is the version the handlers run now, 0 when they run
	// nothing.
	RunningVersion int
	// Request is the approval request the version waits on.
	Request string
	// Unapproved is the code by other people that kept an administrator's save
	// from approving the version.
	Unapproved []Lines
	Message    string
}

// HandlerVersionSaved is what a save of a script holding tool-call handlers
// does: an administrator's save approves the version, anyone else's files a
// request an administrator decides, and the approved version keeps running
// meanwhile. An administrator's save on top of somebody else's unapproved code
// files a request too (#3584): they may not have read it. base is the version
// a save that sent the whole new code said it replaces, 0 for one that said
// none or changed some lines; a save that replaced the version it names holds
// only what its sender sent.
func (s *Service) HandlerVersionSaved(ctx context.Context, actor Actor, sc *script.Script, version, base int) (HandlerSave, error) {
	out := HandlerSave{Version: version}
	if s == nil || s.Store == nil {
		return out, nil
	}
	if err := s.readUnapproved(ctx, actor, sc.ID, base, &out); err != nil {
		return out, err
	}
	if actor.Admin && len(out.Unapproved) == 0 {
		if err := s.ApproveForHandlers(ctx, actor, sc, version); err != nil {
			return out, err
		}
		out.Approved = true
	} else if err := s.fileSaved(ctx, actor, sc, &out); err != nil {
		return out, err
	}
	if run, ok := s.HandlerRunAs(ctx, sc.ID); ok {
		out.RunningVersion = run.Version
	}
	out.Message = out.say()
	return out, nil
}

// readUnapproved is the code by other people under an administrator's save,
// unless the save replaced the version it names.
func (s *Service) readUnapproved(ctx context.Context, actor Actor, scriptID string, base int, out *HandlerSave) (err error) {
	if !actor.Admin || (base > 0 && base == out.Version-1) {
		return nil
	}
	out.Unapproved, err = s.Store.Unapproved(ctx, scriptID, out.Version, actor.Email)
	return err
}

// fileSaved files the request a saved version waits on, and tells the
// approvers.
func (s *Service) fileSaved(ctx context.Context, actor Actor, sc *script.Script, out *HandlerSave) error {
	reason := "a new version of a script that decides, changes or follows other people's calls"
	if len(out.Unapproved) > 0 {
		reason = "saved by an administrator on top of code nobody approved: " + sayLines(out.Unapproved)
	}
	id, err := s.handlerRequest(ctx, actor, sc, out.Version, reason)
	if err != nil {
		return err
	}
	out.Request = id
	if r, err := s.Store.Get(ctx, id); err == nil {
		s.notifyRequested(ctx, actor, r)
	}
	return nil
}

// sayLines names each author with their version.
func sayLines(all []Lines) string {
	said := make([]string, 0, len(all))
	for _, l := range all {
		by := l.By
		if by == "" {
			by = "an unknown author"
		}
		said = append(said, fmt.Sprintf("%s (version %d)", by, l.Version))
	}
	return strings.Join(said, ", ")
}

// say is the save's outcome in a sentence, with what to do about it.
func (h HandlerSave) say() string {
	if h.Approved {
		return fmt.Sprintf("Version %d is approved for the script's tool-call handlers with this save.", h.Version)
	}
	until := "they run nothing until then"
	if h.RunningVersion > 0 {
		until = fmt.Sprintf("they run version %d until then", h.RunningVersion)
	}
	if len(h.Unapproved) == 0 {
		return fmt.Sprintf("Version %d waits for an administrator's approval for the script's tool-call handlers; %s.", h.Version, until)
	}
	return fmt.Sprintf("Version %d is saved but not approved for the script's tool-call handlers; %s. It holds code nobody approved, by %s. "+
		"Read what changed since the approved version (manage_approval command=get id=%s), then approve it "+
		"(manage_approval command=decide id=%s decision=approve). An update that sends the whole source with base_version, "+
		"the version it replaces, is approved with its save.", h.Version, until, sayLines(h.Unapproved), h.Request, h.Request)
}

// handlerRequest files a call_handler request for version of sc, or names the
// one already waiting for it.
func (s *Service) handlerRequest(ctx context.Context, actor Actor, sc *script.Script, version int, reason string) (string, error) {
	v, err := s.Scripts.GetVersion(ctx, sc.ID, version)
	if err != nil || v == nil {
		return "", refused("%s has no version %d", sc.Name, version)
	}
	r := &Request{
		ID: NewID(), SubjectKind: SubjectScriptVersion, Purpose: PurposeCallHandler, ScriptID: sc.ID, ScriptName: sc.Name,
		Version: version, SourceSHA256: SourceHash(v.Source), RequesterEmail: actor.Email, RequesterPersona: actor.Persona,
		Reason: reason, ByAgent: actor.Agent,
	}
	if r.Changes, err = s.changesSince(ctx, sc.ID, PurposeCallHandler, v); err != nil {
		return "", err
	}
	err = s.Store.Insert(ctx, r)
	if !errors.Is(err, ErrPending) {
		return r.ID, err
	}
	pending, err := s.Store.List(ctx, Filter{Status: StatusPending, ScriptID: sc.ID, Purpose: PurposeCallHandler})
	if err != nil {
		return "", err
	}
	for _, p := range pending {
		if p.Version == version {
			return p.ID, nil
		}
	}
	return "", ErrNotFound
}

// Looked is the package's Looked over the scripts the queue reads.
func (s *Service) Looked(ctx context.Context, sc *script.Script, version int) error {
	return Looked(ctx, s.Scripts, sc, version)
}

// VersionReader reads one version of a script.
type VersionReader interface {
	GetVersion(ctx context.Context, scriptID string, version int) (*script.Version, error)
}

// Looked refuses an approval of version of sc when it is not the latest: what
// was saved since has not been looked at. 0 is an approval that does not say.
// A version never changes and the approval is of its number, so one saved
// after this is not approved with it.
func Looked(ctx context.Context, versions VersionReader, sc *script.Script, version int) error {
	if version == 0 || version == sc.Version {
		return nil
	}
	now := basedon.NewerError{Of: sc.Name, Current: sc.Version}
	if v, err := versions.GetVersion(ctx, sc.ID, sc.Version); err == nil && v != nil {
		now.By, now.At = v.Author, v.CreatedAt
	}
	return basedon.Current(version, now)
}
