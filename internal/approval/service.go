package approval

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// diffContext is the lines of context the changes diff keeps.
const diffContext = 3

// logKeyError is the attribute a failure is logged under.
const logKeyError = "error"

// Scripts reads the scripts and versions a request names.
type Scripts interface {
	GetByID(ctx context.Context, id string) (*script.Script, error)
	GetByName(ctx context.Context, ownerEmail, name string) (*script.Script, error)
	GetVersion(ctx context.Context, scriptID string, version int) (*script.Version, error)
}

// Notifier tells those a request waits on that it does and a requester how theirs
// was decided, and withdraws the approvers' notices of a decided request that
// were not sent yet (#2725). Its failures are its own: a request stands
// whether or not the mail went out.
type Notifier interface {
	Requested(ctx context.Context, r *Request, approvers []string)
	Decided(ctx context.Context, r *Request)
	Withdraw(ctx context.Context, r *Request)
}

// WaitingRuns are the runs that wait on requests.
type WaitingRuns interface {
	// Settle moves every run waiting on a decided request on: started again
	// when it was approved, ended when it was not.
	Settle(ctx context.Context, requestID string)
}

// Actor is who is asking.
type Actor struct {
	Email   string
	Persona string
	Admin   bool
	// Roles are the actor's roles: what a handler version an administrator
	// approves runs with.
	Roles []string
	// Agent is true when an agent acts for the person (an MCP tool call, or
	// the platform's own API reached from one), false in the portal.
	Agent bool
}

// Service is the queue's operations.
type Service struct {
	Store   Store
	Scripts Scripts
	// IsForm reports whether a version's source defines a form; a
	// form_public request names a form's version.
	IsForm func(source string) bool
	// Asked is who is told that a request actor filed waits (#3600,
	// apprwaits); nil tells nobody.
	Asked func(ctx context.Context, actor Actor, r *Request) []string
	// Tell fills in who each request that waits is waiting on and where it
	// opens, for an agent of actor (#3710, apprwaits.Teller); nil tells
	// nothing. Changes is who took, handed over and put back a request; nil
	// knows of none.
	Tell    func(ctx context.Context, actor Actor, of ...*Request)
	Changes func(ctx context.Context, id string) ([]holding.Change, error)
	// Opens is the file a reference or an address names, by its reference,
	// when the caller ctx carries may read it at version (0 is the one they
	// are served), and ErrNotFound when they may not; nil opens nothing.
	Opens func(ctx context.Context, reference string, version int) (string, error)
	// Notifier sends the two notices; nil sends none.
	Notifier Notifier
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Allowances spends approved call allowances; nil spends none.
	Allowances AllowanceStore
	// Runs is told when a request a run waits on has been decided (#2438);
	// nil leaves the run to its own check.
	Runs WaitingRuns
	// Plans reads a plan's recorded calls (#2438); nil has none.
	Plans PlanReader
	// Connections names the connections the platform has, nil when they cannot
	// be read; without it no connection counts as deleted.
	Connections func(ctx context.Context) map[string]bool
}

// Submit is what a requester asks for.
type Submit struct {
	// Script is the script's id, or the name of one of the requester's own.
	Script  string
	Version int
	Purpose string
	Reason  string
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// ResolveScript reads the script a request names: by id, or by the name of
// one of the actor's own scripts.
func (s *Service) ResolveScript(ctx context.Context, actor Actor, ref string) (*script.Script, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, refused("name the script: its id, or the name of one of your scripts")
	}
	sc, err := s.Scripts.GetByID(ctx, ref)
	if (err != nil || sc == nil) && actor.Email != "" {
		sc, err = s.Scripts.GetByName(ctx, actor.Email, ref)
	}
	if err != nil || sc == nil {
		return nil, refused("no script %q: name it by id, or by the name of one of your scripts", ref)
	}
	return sc, nil
}

// Submit files a request for actor: the script's owner, or an
// administrator, asking for one of its versions.
func (s *Service) Submit(ctx context.Context, actor Actor, in Submit) (*Request, error) {
	reason, err := checkSubmit(actor, &in)
	if err != nil {
		return nil, err
	}
	sc, v, err := s.subject(ctx, actor, in)
	if err != nil {
		return nil, err
	}
	r := &Request{
		ID: NewID(), SubjectKind: SubjectScriptVersion, Purpose: in.Purpose, ScriptID: sc.ID, ScriptName: sc.Name,
		Version: v.Version, SourceSHA256: SourceHash(v.Source), RequesterEmail: actor.Email,
		RequesterPersona: actor.Persona, Reason: reason, ByAgent: actor.Agent,
	}
	if r.Changes, err = s.changesSince(ctx, sc.ID, in.Purpose, v); err != nil {
		return nil, err
	}
	if err := s.Store.Insert(ctx, r); err != nil {
		if errors.Is(err, ErrPending) {
			return nil, refused("a request for version %d of %s is already waiting for an administrator", v.Version, sc.Name)
		}
		return nil, fmt.Errorf("filing the request: %w", err)
	}
	s.notifyRequested(ctx, actor, r)
	return s.filed(ctx, actor, r), nil
}

// checkSubmit refuses a request that names no person or no purpose this
// platform decides, defaulting the purpose, and returns its reason trimmed.
func checkSubmit(actor Actor, in *Submit) (string, error) {
	if in.Purpose == "" {
		in.Purpose = PurposeFormPublic
	}
	if in.Purpose != PurposeFormPublic && in.Purpose != PurposeCallHandler {
		return "", refused("purpose %q is not one a script version is asked for: %s or %s", in.Purpose, PurposeFormPublic, PurposeCallHandler)
	}
	return requesterReason(actor, in.Reason)
}

// requesterReason refuses a request that names no person and returns its
// reason trimmed.
func requesterReason(actor Actor, reason string) (string, error) {
	if actor.Email == "" {
		return "", refused("a request belongs to a person: sign in with an account that has an email")
	}
	out, err := limitReason(reason)
	if err != nil {
		return "", refused("reason: %s", err.Error())
	}
	return out, nil
}

// file stores r and tells the approvers, answering the request already
// waiting through pending when one is.
func (s *Service) file(ctx context.Context, actor Actor, r *Request, pending func() (*Request, error)) (*Request, error) {
	r.ByAgent = actor.Agent
	if err := s.Store.Insert(ctx, r); err != nil {
		if !errors.Is(err, ErrPending) {
			return nil, fmt.Errorf("filing the request: %w", err)
		}
		waits, err := pending()
		if err != nil {
			return nil, err
		}
		return s.filed(ctx, actor, waits), nil
	}
	s.notifyRequested(ctx, actor, r)
	return s.filed(ctx, actor, r), nil
}

// filed is r, which waits now, with who it waits on for the agent that asked.
// Who owns what it is about is read with the request.
func (s *Service) filed(ctx context.Context, actor Actor, r *Request) *Request {
	if s.Tell == nil || !actor.Agent {
		return r
	}
	read, err := s.Store.Get(ctx, r.ID)
	if err != nil || !mayRead(actor, read) {
		return r // it is filed, and says no more than that
	}
	s.Tell(ctx, actor, read)
	r.WaitsOn, r.URL = read.WaitsOn, read.URL
	return r
}

// subject reads the script and version a request names, refusing anyone but
// its owner or an administrator and a version that is not a form.
func (s *Service) subject(ctx context.Context, actor Actor, in Submit) (*script.Script, *script.Version, error) {
	sc, err := s.ResolveScript(ctx, actor, in.Script)
	if err != nil {
		return nil, nil, err
	}
	if !actor.Admin && !sc.OwnedBy(actor.Email) {
		return nil, nil, fmt.Errorf("only the script's owner or an administrator asks for one of its versions: %w", ErrNotAllowed)
	}
	version := in.Version
	if version <= 0 {
		version = sc.Version
	}
	v, err := s.Scripts.GetVersion(ctx, sc.ID, version)
	if err != nil || v == nil {
		return nil, nil, refused("%s has no version %d", sc.Name, version)
	}
	if in.Purpose == PurposeFormPublic && s.IsForm != nil && !s.IsForm(v.Source) {
		return nil, nil, refused("version %d of %s is not a form: a form defines form_spec(req) and form_submit(req, values)", v.Version, sc.Name)
	}
	return sc, v, nil
}

// changesSince is what changed from the version last approved for purpose to
// v.
func (s *Service) changesSince(ctx context.Context, scriptID, purpose string, v *script.Version) (Changes, error) {
	prev, err := s.Store.LatestApproved(ctx, scriptID, purpose)
	if errors.Is(err, ErrNotFound) {
		return Changes{}, nil
	}
	if err != nil {
		return Changes{}, fmt.Errorf("reading the version approved before: %w", err)
	}
	c := Changes{ApprovedVersion: prev.Version}
	old, err := s.Scripts.GetVersion(ctx, scriptID, prev.Version)
	if err != nil || old == nil {
		// The approved version was deleted with its history: say which it
		// was and show no diff rather than refuse the request.
		return c, nil //nolint:nilerr // reported as a change with no diff
	}
	diff := textpatch.UnifiedDiffLabeled(old.Source, v.Source,
		fmt.Sprintf("version %d (approved)", old.Version), fmt.Sprintf("version %d", v.Version), diffContext)
	for line := range strings.SplitSeq(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
		case strings.HasPrefix(line, "+"):
			c.Added++
		case strings.HasPrefix(line, "-"):
			c.Removed++
		}
	}
	if len(diff) > maxDiff {
		diff, c.Truncated = diff[:maxDiff], true
	}
	c.Diff = diff
	return c, nil
}

// List is the requests actor may read: an administrator's every one, anyone
// else's their own.
func (s *Service) List(ctx context.Context, actor Actor, f Filter) ([]Request, error) {
	f, err := readableBy(actor, f)
	if err != nil {
		return nil, err
	}
	return s.shown(ctx, actor, f)
}

// shown is the requests f finds, as actor is shown them.
func (s *Service) shown(ctx context.Context, actor Actor, f Filter) ([]Request, error) {
	list, err := s.Store.List(ctx, f)
	for i := range list {
		list[i].hideOthers(actor)
	}
	return list, err
}

// Page is one page of the requests actor may read and how many f finds in all.
func (s *Service) Page(ctx context.Context, actor Actor, f Filter) (list []Request, total int, err error) {
	if f, err = readableBy(actor, f); err != nil {
		return nil, 0, err
	}
	if total, err = s.Store.Count(ctx, f); err != nil {
		return nil, 0, err
	}
	list, err = s.shown(ctx, actor, f)
	return list, total, err
}

// readableBy is f narrowed to the requests actor may read.
func readableBy(actor Actor, f Filter) (Filter, error) {
	if actor.Email == "" {
		return f, refused("sign in with an account that has an email to read requests")
	}
	if !actor.Admin {
		f.Requester, f.Approver, f.ApproverPersona = actor.Email, actor.Email, actor.Persona
	}
	return f, nil
}

// Get is one request actor may read.
func (s *Service) Get(ctx context.Context, actor Actor, id string) (*Request, error) {
	r, err := s.Store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !mayRead(actor, r) {
		return nil, ErrNotFound
	}
	r.hideOthers(actor)
	return r, nil
}

// Decide records an administrator's decision. A non-administrator is refused
// whatever the request, their own included; an administrator deciding their
// own request is recorded as self-approved.
func (s *Service) Decide(ctx context.Context, actor Actor, id, decision, comment string) (*Request, error) {
	return s.DecideAllowance(ctx, actor, id, Ruling{Decision: decision, Comment: comment})
}

// DecideAllowance is Decide with what an approval of a call request grants
// (#2437): a call request is decided by the approvers its policies named or
// an administrator, never by its requester unless an administrator; every
// other request by an administrator.
func (s *Service) DecideAllowance(ctx context.Context, actor Actor, id string, r Ruling) (*Request, error) {
	comment, err := limitReason(r.Comment)
	if err != nil {
		return nil, refused("comment: %s", err.Error())
	}
	cur, err := s.Store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !mayRead(actor, cur) {
		return nil, ErrNotFound
	}
	if cur.holdsRuns() {
		return s.decideWaited(ctx, actor, cur, r.Decision, comment)
	}
	status, err := statusOf(r.Decision)
	if err != nil {
		return nil, err
	}
	if k := kindOf(cur.SubjectKind, cur.Purpose); actor.Agent && (k == KindSite || k == KindApplication) {
		// #2643: moving an environment people use, making a domain public or
		// redirecting one is a person's decision, made in the portal.
		return nil, refused("A site or application sign-in request is decided by a person in the portal (Approvals), never from an agent's session: " +
			"give the person the request and the dev address to look at.")
	}
	if cur.SubjectKind == SubjectCall {
		return s.decideCall(ctx, actor, cur, Ruling{Decision: status, Comment: comment, Allowance: r.Allowance})
	}
	return s.decideVersion(ctx, actor, cur, status, comment)
}

// decideVersion records an administrator's decision on a request that is not
// a call's: a version, a release or an environment. A handler version keeps
// the deciding administrator's roles, which it runs with.
func (s *Service) decideVersion(ctx context.Context, actor Actor, cur *Request, status, comment string) (*Request, error) {
	if !actor.Admin {
		return nil, fmt.Errorf("administrators decide requests, including a request of your own: %w", ErrNotAllowed)
	}
	if status == StatusApproved {
		if err := s.stillTheSource(ctx, cur); err != nil {
			return nil, err
		}
	}
	d := Decision{
		Status: status, By: actor.Email, Comment: comment,
		SelfApproved: status == StatusApproved && cur.RequesterEmail == actor.Email, At: s.now(),
	}
	if cur.Purpose == PurposeCallHandler {
		d.Roles = actor.Roles
	}
	return s.record(ctx, actor, cur, d)
}

// record stores a decision on cur, withdraws the approvers' notices not sent
// yet (#2725), and tells its requester, unless the requester made it.
func (s *Service) record(ctx context.Context, actor Actor, cur *Request, d Decision) (*Request, error) {
	r, err := s.Store.Decide(ctx, cur.ID, d)
	if err != nil {
		return nil, err
	}
	if s.Notifier == nil {
		return r, nil
	}
	s.Notifier.Withdraw(ctx, r)
	if !strings.EqualFold(r.RequesterEmail, actor.Email) {
		s.Notifier.Decided(ctx, r)
	}
	return r, nil
}

// notifyRequested tells whoever a request waits on that it does.
func (s *Service) notifyRequested(ctx context.Context, actor Actor, r *Request) {
	if s.Notifier == nil || s.Asked == nil {
		return
	}
	filed := r
	// Who owns what it is about, and whose automations need it, is read with
	// the request.
	if read, err := s.Store.Get(ctx, r.ID); err == nil {
		filed = read
	}
	if to := s.Asked(ctx, actor, filed); len(to) > 0 {
		s.Notifier.Requested(ctx, r, to)
	}
}

// statusOf is the status a decision moves a request to.
func statusOf(decision string) (string, error) {
	switch decision {
	case DecisionApprove:
		return StatusApproved, nil
	case DecisionDeny:
		return StatusDenied, nil
	}
	return "", refused("decision %q: approve or deny", decision)
}

// stillTheSource refuses approving a version whose source is no longer the
// one requested. Versions are kept as written, so this holds unless the
// history was rewritten under the request.
func (s *Service) stillTheSource(ctx context.Context, r *Request) error {
	switch r.SubjectKind {
	case SubjectSiteRelease, SubjectSiteEnvironment, SubjectApplicationEnvironment, SubjectApplication, SubjectScript:
		// A release is immutable, and promoting compares the digest; making
		// public compares the access stamp; an identity provider is approved
		// for its stamp, which saving it compares (#2878); a rename for its
		// stamp, which renaming compares (#2875).
		return nil
	}
	v, err := s.Scripts.GetVersion(ctx, r.ScriptID, r.Version)
	if err != nil || v == nil {
		return refused("version %d of the script no longer exists; it cannot be approved", r.Version)
	}
	if SourceHash(v.Source) != r.SourceSHA256 {
		return refused("version %d's source is not the source that was requested; it cannot be approved", r.Version)
	}
	return nil
}

// Approved is the version approved for a script and purpose, 0 for none. A
// failure to read is logged and reads as none, which serves nothing publicly.
func (s *Service) Approved(ctx context.Context, scriptID, purpose string) int {
	if s == nil || s.Store == nil {
		return 0
	}
	r, err := s.Store.LatestApproved(ctx, scriptID, purpose)
	if errors.Is(err, ErrNotFound) {
		return 0
	}
	if err != nil {
		slog.WarnContext(ctx, "approvals: reading the approved version failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		return 0
	}
	return r.Version
}

// RecordSelfApproval records an administrator's approval of a version they
// serve publicly without a request: an administrator binding a form public
// approves the version served, and the record says it was self-approved.
// A version already approved records nothing. One older than the version
// approved last is recorded: the release of an application serves it, and the
// approval of a newer one is not of its code (#3584).
func (s *Service) RecordSelfApproval(ctx context.Context, actor Actor, sc *script.Script, version int) error {
	if !actor.Admin {
		return ErrNotAllowed
	}
	if s.approvedItself(ctx, sc.ID, version) {
		return nil
	}
	id, err := s.selfRequest(ctx, actor, sc, version)
	if err != nil {
		return err
	}
	_, err = s.Store.Decide(ctx, id, Decision{Status: StatusApproved, By: actor.Email, SelfApproved: true, At: s.now()})
	return err
}

// approvedItself reports whether version of a form is approved, and not only a
// newer one.
func (s *Service) approvedItself(ctx context.Context, scriptID string, version int) bool {
	if last := s.Approved(ctx, scriptID, PurposeFormPublic); last <= version {
		return last == version
	}
	earlier, err := s.Store.List(ctx, Filter{Status: StatusApproved, Purpose: PurposeFormPublic, ScriptID: scriptID})
	return err == nil && slices.ContainsFunc(earlier, func(r Request) bool { return r.Version == version })
}

// selfRequest files the request an administrator's binding decides, or names
// the one already waiting for the version.
func (s *Service) selfRequest(ctx context.Context, actor Actor, sc *script.Script, version int) (string, error) {
	v, err := s.Scripts.GetVersion(ctx, sc.ID, version)
	if err != nil || v == nil {
		return "", refused("%s has no version %d", sc.Name, version)
	}
	r := &Request{
		ID: NewID(), SubjectKind: SubjectScriptVersion, Purpose: PurposeFormPublic, ScriptID: sc.ID, ScriptName: sc.Name,
		Version: version, SourceSHA256: SourceHash(v.Source), RequesterEmail: actor.Email, RequesterPersona: actor.Persona,
		Reason: "made public by an administrator",
	}
	if r.Changes, err = s.changesSince(ctx, sc.ID, PurposeFormPublic, v); err != nil {
		return "", err
	}
	err = s.Store.Insert(ctx, r)
	if !errors.Is(err, ErrPending) {
		return r.ID, err
	}
	pending, err := s.Store.List(ctx, Filter{Status: StatusPending, ScriptID: sc.ID})
	if err != nil {
		return "", err
	}
	for _, p := range pending {
		if p.Version == version && p.Purpose == PurposeFormPublic {
			return p.ID, nil
		}
	}
	return "", ErrNotFound
}

// SubmitRelease names the site release a promotion waits on.
type SubmitRelease struct {
	ReleaseID string
	Site      string
	Number    int
	Target    string
	Digest    string
	Reason    string
	// Warning is what the requester was told of the site's application (#3707),
	// kept as the request's Rendering.
	Warning string
}

func releaseRequest(actor Actor, in SubmitRelease, reason string) *Request {
	return &Request{
		ID: NewID(), SubjectKind: SubjectSiteRelease, Purpose: PurposeSitePromote, Version: in.Number,
		SourceSHA256: in.Digest, RequesterEmail: actor.Email, RequesterPersona: actor.Persona, Reason: reason,
		SiteReleaseID: in.ReleaseID, Target: in.Target, SiteName: in.Site, Rendering: in.Warning,
	}
}

// SubmitRelease files a request to serve a site release in an environment
// that requires approval (#2518), or returns the one already waiting.
func (s *Service) SubmitRelease(ctx context.Context, actor Actor, in SubmitRelease) (*Request, error) {
	reason, err := requesterReason(actor, in.Reason)
	if err != nil {
		return nil, err
	}
	r := releaseRequest(actor, in, reason)
	return s.file(ctx, actor, r, func() (*Request, error) { return s.pendingRelease(ctx, in) })
}

// pendingRelease is the request already waiting on a release and target.
func (s *Service) pendingRelease(ctx context.Context, in SubmitRelease) (*Request, error) {
	pending, err := s.Store.List(ctx, Filter{Status: StatusPending, SiteReleaseID: in.ReleaseID})
	if err != nil {
		return nil, fmt.Errorf("reading the waiting requests: %w", err)
	}
	for i := range pending {
		if pending[i].SiteReleaseID == in.ReleaseID && pending[i].Target == in.Target {
			return &pending[i], nil
		}
	}
	return nil, ErrPending
}

// SettleRelease withdraws the request waiting on a release that was just
// served in its target without it (#2873): a person promoted it themselves,
// or confirmed an agent's promote, so nobody is left to decide a request for
// what is already live. Its approvers' notices not sent yet are dropped. No
// request waiting is not an error; a failure is logged, since the release is
// served either way.
func (s *Service) SettleRelease(ctx context.Context, by string, in SubmitRelease) {
	pending, err := s.pendingRelease(ctx, in)
	if err != nil {
		if !errors.Is(err, ErrPending) {
			slog.WarnContext(ctx, "approvals: reading a served release's request failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		}
		return
	}
	comment := fmt.Sprintf("Release %d was served in %s without this request", in.Number, in.Target)
	if by != "" {
		comment += ", by " + by
	}
	r, err := s.Store.Decide(ctx, pending.ID, Decision{Status: StatusWithdrawn, By: by, Comment: comment + ".", At: s.now()})
	if err != nil {
		if !errors.Is(err, ErrDecided) {
			slog.WarnContext(ctx, "approvals: withdrawing a served release's request failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		}
		return
	}
	if s.Notifier != nil {
		s.Notifier.Withdraw(ctx, r)
	}
}

// SubmitEnvironment asks to make a site environment that requires approval
// public (#2604).
type SubmitEnvironment struct {
	SiteID string
	Site   string
	Target string
	// Stamp is the environment's access when asked: an approval holds for it
	// alone.
	Stamp  string
	Reason string
	// Purpose is PurposeSitePublic (the default), PurposeSiteRedirect,
	// PurposeSiteApplication or PurposeSiteFolder.
	Purpose string
	// ApplicationID and Rendering are, for PurposeSiteApplication, the
	// application whose provider the environment would open to and the
	// platform's reading of that provider (its issuer and client). For PurposeSiteFolder,
	// Rendering is the folders it changes.
	ApplicationID, Rendering string
}

// SubmitEnvironment files a request to make a site environment's domain
// public, or to redirect the environment (#2632), or returns the one already
// waiting.
func (s *Service) SubmitEnvironment(ctx context.Context, actor Actor, in SubmitEnvironment) (*Request, error) {
	reason, err := requesterReason(actor, in.Reason)
	if err != nil {
		return nil, err
	}
	purpose := in.Purpose
	if purpose == "" {
		purpose = PurposeSitePublic
	}
	r := &Request{
		ID: NewID(), SubjectKind: SubjectSiteEnvironment, Purpose: purpose, SourceSHA256: in.Stamp,
		RequesterEmail: actor.Email, RequesterPersona: actor.Persona, Reason: reason,
		SiteID: in.SiteID, Target: in.Target, SiteName: in.Site, ApplicationID: in.ApplicationID,
	}
	r.Rendering = in.Rendering
	return s.file(ctx, actor, r, func() (*Request, error) { return s.pendingEnvironment(ctx, in) })
}

func (s *Service) pendingEnvironment(ctx context.Context, in SubmitEnvironment) (*Request, error) {
	pending, err := s.Store.List(ctx, Filter{Status: StatusPending, SiteID: in.SiteID})
	if err != nil {
		return nil, fmt.Errorf("reading the waiting requests: %w", err)
	}
	for i := range pending {
		if pending[i].SubjectKind == SubjectSiteEnvironment && pending[i].Target == in.Target && pending[i].Purpose == purposeOr(in.Purpose) {
			return &pending[i], nil
		}
	}
	return nil, ErrPending
}

// purposeOr is a site environment request's purpose, site_public when unset.
func purposeOr(p string) string {
	if p == "" {
		return PurposeSitePublic
	}
	return p
}

// SubmitApplicationIdentity asks to name or change an application
// environment's identity provider (#2878).
type SubmitApplicationIdentity struct {
	// Purpose is PurposeApplicationIdentity when empty, or
	// PurposeApplicationRelease for an agent's move of a release (#2968).
	Purpose                                 string
	ApplicationID, Application, Environment string
	// Rendering is the platform's reading of the provider asked for: its
	// issuer and client, which the approver reads.
	Rendering string
	// Stamp is the provider asked for (appidentity.Provider.Stamp): an
	// approval holds for it alone.
	Stamp  string
	Reason string
	// Release is the release a move is of, 0 for a provider.
	Release int
}

// SettleMove withdraws the request that waits for a move into an environment
// that has just moved without it: what it asks was about the release that ran
// there before.
func (s *Service) SettleMove(ctx context.Context, by, applicationID, environment string, release int) {
	waits, err := s.pendingApplication(ctx, SubmitApplicationIdentity{ApplicationID: applicationID, Environment: environment, Purpose: PurposeApplicationRelease})
	if err != nil {
		if !errors.Is(err, ErrPending) {
			slog.WarnContext(ctx, "approvals: reading the request of a move failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		}
		return
	}
	s.withdraw(ctx, by, waits, fmt.Sprintf("Release %d was promoted to %s without this request, by %s", release, environment, by))
}

// SubmitApplicationIdentity files the request, or returns the one already
// waiting for the environment.
func (s *Service) SubmitApplicationIdentity(ctx context.Context, actor Actor, in SubmitApplicationIdentity) (*Request, error) {
	reason, err := requesterReason(actor, in.Reason)
	if err != nil {
		return nil, err
	}
	purpose := in.Purpose
	if purpose != PurposeApplicationRelease {
		purpose = PurposeApplicationIdentity
	}
	in.Purpose = purpose
	r := &Request{
		ID: NewID(), SubjectKind: SubjectApplicationEnvironment, Purpose: purpose, SourceSHA256: in.Stamp,
		RequesterEmail: actor.Email, RequesterPersona: actor.Persona, Reason: reason,
		ApplicationID: in.ApplicationID, ApplicationName: in.Application, Target: in.Environment, Version: in.Release,
	}
	r.Rendering = in.Rendering
	if purpose == PurposeApplicationRelease {
		// A move asked again is the same request; another move into the
		// environment replaces the one waiting, and the person decides what
		// is asked now.
		if prior, err := s.pendingApplication(ctx, in); err == nil {
			if prior.SourceSHA256 == in.Stamp {
				return prior, nil
			}
			s.withdraw(ctx, actor.Email, prior, "Replaced by another release request for "+in.Environment)
		}
	}
	return s.file(ctx, actor, r, func() (*Request, error) { return s.pendingApplication(ctx, in) })
}

func (s *Service) pendingApplication(ctx context.Context, in SubmitApplicationIdentity) (*Request, error) {
	pending, err := s.Store.List(ctx, Filter{Status: StatusPending, SubjectID: in.ApplicationID})
	if err != nil {
		return nil, fmt.Errorf("reading the waiting requests: %w", err)
	}
	for i := range pending {
		if pending[i].SubjectKind == SubjectApplicationEnvironment && pending[i].ApplicationID == in.ApplicationID &&
			pending[i].Target == in.Environment && pending[i].Purpose == in.Purpose {
			return &pending[i], nil
		}
	}
	return nil, ErrPending
}

// ApplicationIdentityApproved reports whether an application environment's
// provider is approved at the stamp. A failure to read is logged and reads
// as not approved, which changes no one's access.
func (s *Service) ApplicationIdentityApproved(ctx context.Context, appID, env, stamp string) bool {
	reader, ok := s.Store.(interface {
		ApplicationIdentityApproved(ctx context.Context, appID, env, stamp string) (bool, error)
	})
	if !ok {
		return false
	}
	found, err := reader.ApplicationIdentityApproved(ctx, appID, env, stamp)
	if err != nil {
		slog.WarnContext(ctx, "approvals: reading an identity provider's approval failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		return false
	}
	return found
}

// EnvironmentApproved reports whether making a site environment public is
// approved for the stamp. A failure to read is logged and reads as not
// approved, which makes nothing public.
func (s *Service) EnvironmentApproved(ctx context.Context, siteID, target, stamp string) bool {
	ok, err := s.Store.EnvironmentApproved(ctx, siteID, target, stamp)
	if err != nil {
		slog.WarnContext(ctx, "approvals: reading an environment's approval failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		return false
	}
	return ok
}

// ReleaseApproved reports whether a release is approved for a target at the
// digest. A failure to read is logged and reads as not approved, which
// promotes nothing.
func (s *Service) ReleaseApproved(ctx context.Context, releaseID, target, digest string) bool {
	ok, err := s.Store.ReleaseApproved(ctx, releaseID, target, digest)
	if err != nil {
		slog.WarnContext(ctx, "approvals: reading a release's approval failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		return false
	}
	return ok
}

// RecordReleaseSelfApproval records an administrator's approval of a release
// they promote themselves, and the record says it was self-approved.
func (s *Service) RecordReleaseSelfApproval(ctx context.Context, actor Actor, in SubmitRelease) error {
	if !actor.Admin {
		return ErrNotAllowed
	}
	r := releaseRequest(actor, in, "promoted by an administrator")
	id := r.ID
	switch err := s.Store.Insert(ctx, r); {
	case errors.Is(err, ErrPending):
		pending, perr := s.pendingRelease(ctx, in)
		if perr != nil {
			return perr
		}
		id = pending.ID
	case err != nil:
		return fmt.Errorf("recording the approval: %w", err)
	}
	_, err := s.Store.Decide(ctx, id, Decision{Status: StatusApproved, By: actor.Email, SelfApproved: true, At: s.now()})
	return err
}
