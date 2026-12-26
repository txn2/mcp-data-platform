package approval

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/personaname"
)

// Bounds on a call request's allowance.
const (
	// MaxCalls is the most calls one allowance holds.
	MaxCalls = 10000
	// DefaultAllowance is how long an approved allowance lasts when the
	// approver sets no deadline.
	DefaultAllowance = 24 * time.Hour
	// MaxAllowance is the furthest deadline an approver may set.
	MaxAllowance = 90 * 24 * time.Hour
	// Administrators is how a policy names every administrator as its
	// approver.
	Administrators = "administrators"
)

// CallRequest is a held call to file (#2437): what the platform read of it and
// what its policies asked.
type CallRequest struct {
	Tool       string
	Connection string
	Operation  string
	// Arguments are the call's arguments as the caller sent them, before
	// any stored secret is filled.
	Arguments map[string]any
	Rendering string
	Handlers  []HandlerAsk
	Approvers []string
	Calls     int
	Reason    string
}

// HeldCall is a call a person was told is held, as manage_approval submit
// names it: who made it, under which persona, the tool and its arguments as
// the call was made, how many calls to ask for and why.
type HeldCall struct {
	User, Persona, Tool string
	Arguments           map[string]any
	Calls               int
	Reason              string
}

// Ruling is one decision on a request: approve or deny, a comment for the
// requester, and on a call request what an approval grants.
type Ruling struct {
	Decision, Comment string
	Allowance         Allowance
}

// Allowance is what an approver grants: a number of calls until a deadline.
// Zero values take what was asked and DefaultAllowance.
type Allowance struct {
	Calls int
	Until *time.Time
}

// AllowanceStore spends approved allowances (PostgresStore).
type AllowanceStore interface {
	// Spend uses one call of the oldest approved allowance requester holds
	// for operation on connection that has calls left and has not passed
	// its deadline, returning its id; ok is false when none does.
	Spend(ctx context.Context, requester, connection, operation string) (id string, ok bool, err error)
}

// SubmitCall files a held call for actor, who made it. A request is frozen
// when filed: nothing changes its arguments afterward.
func (s *Service) SubmitCall(ctx context.Context, actor Actor, in CallRequest) (*Request, error) {
	if actor.Email == "" {
		return nil, refused("a request belongs to a person: sign in with an account that has an email")
	}
	if in.Tool == "" || in.Connection == "" {
		return nil, refused("a call request names the tool and the connection it calls")
	}
	if in.Calls <= 0 {
		in.Calls = 1
	}
	if in.Calls > MaxCalls {
		return nil, refused("calls: at most %d", MaxCalls)
	}
	reason, err := limitReason(in.Reason)
	if err != nil {
		return nil, refused("reason: %s", err.Error())
	}
	r := &Request{
		ID: NewID(), SubjectKind: SubjectCall, Purpose: PurposeCallAllowance, RequesterEmail: actor.Email,
		RequesterPersona: actor.Persona, Reason: reason, ByAgent: actor.Agent,
		CallTool: in.Tool, CallConnection: in.Connection, CallOperation: in.Operation, CallArguments: in.Arguments,
		Rendering: in.Rendering, Handlers: in.Handlers, Approvers: in.Approvers, CallsAsked: in.Calls,
	}
	if err := s.Store.Insert(ctx, r); err != nil {
		return nil, fmt.Errorf("filing the request: %w", err)
	}
	s.notifyRequested(ctx, actor, r, func(ctx context.Context) []string { return s.callApprovers(ctx, r) })
	return r, nil
}

// callApprovers are who a call request is told to: each person its policies
// named, once, and the administrators when they named no person.
func (s *Service) callApprovers(ctx context.Context, r *Request) []string {
	var out []string
	for _, a := range r.Approvers {
		if strings.Contains(a, "@") && !slices.Contains(out, strings.ToLower(a)) && !strings.EqualFold(a, r.RequesterEmail) {
			out = append(out, strings.ToLower(a))
		}
	}
	if len(out) == 0 && s.Approvers != nil {
		for _, a := range s.Approvers(ctx) {
			if !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	return out
}

// mayDecideCall refuses an actor who may not decide a call request: one who is
// neither an administrator nor named by its policies, or a requester deciding
// their own who is not an administrator.
func mayDecideCall(actor Actor, r *Request) error {
	if actor.Admin {
		return nil
	}
	if strings.EqualFold(actor.Email, r.RequesterEmail) {
		return fmt.Errorf("you asked for this %s; someone its policies name, or an administrator, decides it: %w", r.SubjectKind, ErrNotAllowed)
	}
	if !namedApprover(actor, r) {
		return fmt.Errorf("only %s or an administrator decide this request: %w", strings.Join(r.Approvers, ", "), ErrNotAllowed)
	}
	return nil
}

// namedApprover reports whether a call request's policies name actor, by
// address or persona.
func namedApprover(actor Actor, r *Request) bool {
	for _, a := range r.Approvers {
		if (actor.Email != "" && strings.EqualFold(a, actor.Email)) || personaname.Holds(actor.Persona, a) {
			return true
		}
	}
	return false
}

// mayRead reports whether actor may read r: an administrator, its requester,
// someone it names to decide it, or the owner of another automation that needs
// the file version it is about.
func mayRead(actor Actor, r *Request) bool {
	return actor.Admin || strings.EqualFold(r.RequesterEmail, actor.Email) || r.needs(actor.Email) ||
		(approversDecide(r) && namedApprover(actor, r))
}

// decideCall records the decision on a call request: approved, an allowance
// of the calls the approver grants (at most what was asked) until a deadline.
func (s *Service) decideCall(ctx context.Context, actor Actor, cur *Request, r Ruling) (*Request, error) {
	if err := mayDecideCall(actor, cur); err != nil {
		return nil, err
	}
	d := Decision{
		Status: r.Decision, By: actor.Email, Comment: r.Comment, At: s.now(),
		SelfApproved: r.Decision == StatusApproved && strings.EqualFold(cur.RequesterEmail, actor.Email),
	}
	if r.Decision == StatusApproved {
		if err := s.stillConnected(ctx, cur); err != nil {
			return nil, err
		}
		calls, until, err := s.allowance(cur, r.Allowance)
		if err != nil {
			return nil, err
		}
		d.CallsApproved, d.Until = calls, &until
	}
	return s.record(ctx, actor, cur, d)
}

// allowance is the count and deadline an approval grants.
func (s *Service) allowance(cur *Request, a Allowance) (int, time.Time, error) {
	calls := a.Calls
	if calls <= 0 {
		calls = cur.CallsAsked
	}
	if calls > cur.CallsAsked {
		return 0, time.Time{}, refused("%d calls were asked for; an approval grants at most that many", cur.CallsAsked)
	}
	until := s.now().Add(DefaultAllowance)
	if a.Until != nil {
		until = *a.Until
	}
	if !until.After(s.now()) {
		return 0, time.Time{}, refused("until is in the past: an allowance needs a deadline still to come")
	}
	if until.Sub(s.now()) > MaxAllowance {
		return 0, time.Time{}, refused("until: at most %d days from now", int(MaxAllowance.Hours()/24))
	}
	return calls, until, nil
}

// SpendAllowance uses one call of an approved allowance requester holds for
// operation on connection, returning its id; ok is false when none has a
// call left before its deadline, and then the policy decides again.
func (s *Service) SpendAllowance(ctx context.Context, requester, connection, operation string) (string, bool) {
	if s == nil || s.Allowances == nil || requester == "" {
		return "", false
	}
	id, ok, err := s.Allowances.Spend(ctx, requester, connection, operation)
	if err != nil {
		return "", false
	}
	return id, ok
}

// spendSQL takes one call from the oldest usable allowance, under a row lock
// skipped by a concurrent spender, so two calls never spend the last one.
const spendSQL = `UPDATE approval_requests SET calls_used = calls_used + 1
	WHERE id = (SELECT id FROM approval_requests
	             WHERE subject_kind = 'call' AND status = 'approved' AND lower(requester_email) = lower($1)
	               AND call_connection = $2 AND call_operation = $3
	               AND calls_used < calls_approved AND (allowance_until IS NULL OR allowance_until > NOW())
	             ORDER BY decided_at, id LIMIT 1 FOR UPDATE SKIP LOCKED)
	RETURNING id`

// Spend uses one call of an approved allowance.
func (p *PostgresStore) Spend(ctx context.Context, requester, connection, operation string) (id string, ok bool, err error) {
	err = p.db.QueryRowContext(ctx, spendSQL, requester, connection, operation).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("spending an allowance: %w", err)
	}
	return id, true, nil
}

// Describe names what a request asks for, in a sentence's words: one per
// purpose (#2873), from the request's own fields, the subject of the email
// its approvers are sent and the line the Inbox lists it by (#2907). A
// purpose with no sentence of its own is named as it is, never given another
// purpose's words: a site promotion once read as a form opened to callers
// with no session.
func Describe(r *Request) string {
	if say, ok := purposeSentences[r.Purpose]; ok {
		return say(r)
	}
	return fmt.Sprintf("a request of purpose %q", r.Purpose)
}

// purposeSentences are Describe's sentence for each purpose that has one.
var purposeSentences = map[string]func(r *Request) string{
	PurposeCallAllowance: func(r *Request) string {
		op := r.CallOperation
		if op == "" {
			op = r.CallTool
		}
		return fmt.Sprintf("%d %s call(s) on %s, which a policy held", r.CallsAsked, op, r.CallConnection)
	},
	PurposePlanSend: describePlan,
	PurposeFileRead: describeFile,
	PurposeCallHandler: func(r *Request) string {
		return fmt.Sprintf("version %d of %s to run as a policy, transform or watch", r.Version, r.ScriptName)
	},
	PurposeFormPublic: func(r *Request) string {
		return fmt.Sprintf("version %d of the form %s for use without signing in", r.Version, r.ScriptName)
	},
	PurposeSitePromote: func(r *Request) string {
		return fmt.Sprintf("release %d of site %s to be served in %s", r.Version, r.SiteName, r.Target)
	},
	// Target is the domain asked for (sitesvc.requestPublic).
	PurposeSitePublic: func(r *Request) string {
		return fmt.Sprintf("the address %s of site %s to be opened to anyone, without signing in", r.Target, r.SiteName)
	},
	// Target is the environment (siteenv's redirect request).
	PurposeSiteRedirect: func(r *Request) string {
		return fmt.Sprintf("environment %s of site %s to redirect to another website", r.Target, r.SiteName)
	},
	PurposeSiteApplication: func(r *Request) string {
		return fmt.Sprintf("environment %s of site %s to be opened to anyone %s's identity provider signs in", r.Target, r.SiteName, r.ApplicationName)
	},
	PurposeSiteFolder: func(r *Request) string {
		return fmt.Sprintf("environment %s of site %s to serve %s", r.Target, r.SiteName, strings.ReplaceAll(r.Rendering, "\n", "; "))
	},
	PurposeApplicationIdentity: func(r *Request) string {
		return fmt.Sprintf("the identity provider %s for environment %s of application %s", r.Rendering, r.Target, r.ApplicationName)
	},
	// Rendering is the name it had when asked (SubmitRename).
	PurposeApplicationRename: func(r *Request) string {
		return fmt.Sprintf("application %s to be renamed %s", r.Rendering, r.Target)
	},
	PurposeScriptRename: func(r *Request) string {
		return fmt.Sprintf("automation %s to be renamed %s", r.Rendering, r.Target)
	},
	// Rendering is the question the person would have been asked.
	PurposeApplicationRelease: func(r *Request) string {
		return fmt.Sprintf("a release to be moved into environment %s of application %s", r.Target, r.ApplicationName)
	},
}

// approversDecide reports whether the approvers a request names decide it: a
// held call (#2437), a plan (#2438) and a file version (#2439).
func approversDecide(r *Request) bool {
	return r.SubjectKind == SubjectCall || r.holdsRuns()
}

// mayDecideNamed refuses an actor who may not decide a request the approvers
// it names decide.
func mayDecideNamed(actor Actor, r *Request) error {
	if r.SubjectKind == SubjectFile {
		return mayDecideFile(actor, r)
	}
	return mayDecideCall(actor, r)
}

// MayDecide reports whether actor may decide r (#2907): a call, a plan or a
// file version is decided by the approvers it names or an administrator, never
// by its requester unless an administrator (mayDecideNamed); every other
// request by an administrator.
func MayDecide(actor Actor, r *Request) bool {
	if approversDecide(r) {
		return mayDecideNamed(actor, r) == nil
	}
	return actor.Admin
}
