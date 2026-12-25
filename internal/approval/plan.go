package approval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

const (
	// SubjectPlan is what a script's run would send (#2438), by the run that
	// planned it: SourceSHA256 is the hash of what was recorded.
	SubjectPlan = "plan"
	// PurposePlanSend sends a plan: exactly what was recorded, or, for a
	// script that needs its calls' answers, the script run again under the
	// planned counts.
	PurposePlanSend = "plan_send"
	// PlanLife is how long a request runs wait on, a plan or a file version,
	// waits to be decided before it expires.
	PlanLife = 7 * 24 * time.Hour
)

// The two ways an approved plan is sent.
const (
	// PlanExact sends the recorded calls, in order, unchanged.
	PlanExact = "exact"
	// PlanRerun runs the script again, up to the plan's limits.
	PlanRerun = "rerun"
)

// PlanSubject is a plan request's subject. It carries counts and never a
// body: the recorded calls are kept sealed beside the request and deleted
// when it ends.
type PlanSubject struct {
	// RunID is the run that waits on the request.
	RunID string `json:"run_id,omitempty" example:"sr_7d02c1"`
	Plan  *Plan  `json:"plan,omitempty"`
	// ExpiresAt is when a request nobody decided ends.
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// Plan is what a run would send.
type Plan struct {
	// Mode is exact or rerun.
	Mode string `json:"mode" example:"exact"`
	// Calls and Items total the calls to connections, and Groups counts what
	// the run would do by operation, in the order it first does each.
	Calls  int         `json:"calls" example:"5"`
	Items  int         `json:"items" example:"2500"`
	Groups []PlanGroup `json:"groups"`
	// MaxCalls and MaxItems are what a rerun may send.
	MaxCalls int `json:"max_calls,omitempty" example:"5"`
	MaxItems int `json:"max_items,omitempty" example:"2750"`
	// Kept is whether the recorded calls can be read while the request
	// waits; NotKept says why when they cannot.
	Kept    bool   `json:"kept"`
	NotKept string `json:"not_kept,omitempty"`
	// Result is what came of an approved plan, once its run has ended.
	Result *PlanResult `json:"result,omitempty"`
}

// GroupOutput is the kind of a group of outputs in a plan.
const GroupOutput = "output"

// PlanGroup is one operation's share of a plan.
type PlanGroup struct {
	// Kind is call, database, output, message, state or other. An output's
	// Connection is where it is written: resources, a bucket or a table.
	Kind       string `json:"kind" example:"call"`
	Operation  string `json:"operation" example:"addMembers"`
	Route      string `json:"route,omitempty" example:"POST /lists/{id}/members"`
	Connection string `json:"connection,omitempty" example:"acme-mailing"`
	Calls      int    `json:"calls" example:"5"`
	Items      int    `json:"items" example:"2500"`
}

// PlanResult is what the run that sent a plan did.
type PlanResult struct {
	RunID string `json:"run_id" example:"sr_90ab3e"`
	// Sent and Of count the calls that went out and those there were to send.
	Sent int `json:"sent" example:"3"`
	Of   int `json:"of" example:"5"`
	// Error is why it stopped, empty when it sent everything.
	Error string `json:"error,omitempty" example:"call 4 of 5, addMembers on acme-mailing, failed: the upstream answered 422"`
	// NextRequestID is the request it filed for what the approval did not
	// cover.
	NextRequestID string `json:"next_request_id,omitempty"`
}

// SubmitPlan is a plan to file.
type SubmitPlan struct {
	// ID is the request's, minted before its recorded calls were sealed to it.
	ID                 string
	ScriptID, Script   string
	Version            int
	RunID              string
	SHA256             string
	Connection         string
	Plan               Plan
	Handlers           []HandlerAsk
	Approvers          []string
	RequesterEmail     string
	RequesterPersona   string
	RequesterIsAnAdmin bool
}

// SubmitPlan files the request a run's plan waits on.
func (s *Service) SubmitPlan(ctx context.Context, in SubmitPlan) (*Request, error) {
	if in.RequesterEmail == "" {
		return nil, refused("a plan belongs to a person: its automation has no owner with an email")
	}
	until := s.now().Add(PlanLife)
	r := &Request{
		ID: in.ID, SubjectKind: SubjectPlan, Purpose: PurposePlanSend, ScriptID: in.ScriptID, ScriptName: in.Script,
		Version: in.Version, SourceSHA256: in.SHA256, RequesterEmail: in.RequesterEmail, RequesterPersona: in.RequesterPersona,
	}
	r.CallConnection, r.Handlers, r.Approvers = in.Connection, in.Handlers, in.Approvers
	r.RunID, r.Plan, r.ExpiresAt = in.RunID, &in.Plan, &until
	if err := s.Store.Insert(ctx, r); err != nil {
		return nil, fmt.Errorf("filing the plan: %w", err)
	}
	actor := Actor{Email: in.RequesterEmail, Persona: in.RequesterPersona, Admin: in.RequesterIsAnAdmin}
	s.notifyRequested(ctx, actor, r, func(ctx context.Context) []string { return s.callApprovers(ctx, r) })
	return r, nil
}

// holdsRuns reports whether runs wait on the request: a plan, or a version of a
// file.
func (r *Request) holdsRuns() bool {
	return r.SubjectKind == SubjectPlan || r.SubjectKind == SubjectFile
}

// decideWaited records a decision on a request runs wait on, a plan or a file
// version: approved or declined by the approvers it names or an administrator,
// withdrawn by its requester. Every run waiting on it is moved on at once.
func (s *Service) decideWaited(ctx context.Context, actor Actor, cur *Request, decision, comment string) (*Request, error) {
	d := Decision{By: actor.Email, Comment: comment, At: s.now(), AsAdmin: actor.Admin}
	var err error
	if d.Status, err = waitedStatus(actor, cur, decision); err != nil {
		return nil, err
	}
	if d.Status == StatusApproved {
		if err := s.stillConnected(ctx, cur); err != nil {
			return nil, err
		}
	}
	d.SelfApproved = d.Status == StatusApproved && strings.EqualFold(cur.RequesterEmail, actor.Email)
	if cur.Status == StatusPending && cur.ExpiresAt != nil && !cur.ExpiresAt.After(s.now()) {
		s.Expire(ctx)
		return nil, refused("the request expired on %s. %s Run the automation again", cur.ExpiresAt.UTC().Format("January 2"), undone(cur))
	}
	r, err := s.record(ctx, actor, cur, d)
	if err != nil {
		return nil, err
	}
	if s.Runs != nil {
		s.Runs.Settle(ctx, r.ID)
	}
	r.hideOthers(actor)
	return r, nil
}

// waitedNoun names a request runs wait on.
var waitedNoun = map[string]string{SubjectPlan: "plan", SubjectFile: "file request"}

// waitedStatus is the status a decision by actor moves a request runs wait on
// to, or why they may not make it.
func waitedStatus(actor Actor, cur *Request, decision string) (string, error) {
	if decision == DecisionWithdraw {
		if !actor.Admin && !strings.EqualFold(actor.Email, cur.RequesterEmail) {
			return "", fmt.Errorf("the person who asked withdraws a %s; approve it or decline it: %w", waitedNoun[cur.SubjectKind], ErrNotAllowed)
		}
		return StatusWithdrawn, withdrawsFile(actor, cur)
	}
	status, err := statusOf(decision)
	if err != nil {
		return "", err
	}
	if err := mayDecideNamed(actor, cur); err != nil {
		return "", err
	}
	if status == StatusApproved && cur.SubjectKind == SubjectFile {
		return status, checkFile(cur)
	}
	return status, nil
}

// undone says what a request that ended without an approval left undone.
func undone(r *Request) string {
	if r.SubjectKind == SubjectFile {
		return "The version was not read."
	}
	return "Nothing was sent."
}

// Abandon withdraws a request nobody has decided and no run waits on: a
// waiting run that was canceled, or one its worker replaced.
func (s *Service) Abandon(ctx context.Context, id, by, comment string) error {
	r, err := s.Store.Decide(ctx, id, Decision{Status: StatusWithdrawn, By: by, Comment: comment, At: s.now()})
	if errors.Is(err, ErrDecided) || errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if s.Notifier != nil {
		s.Notifier.Withdraw(ctx, r)
	}
	return nil
}

// Request is one request, read by the platform itself to act on a decision.
func (s *Service) Request(ctx context.Context, id string) (*Request, error) {
	return s.Store.Get(ctx, id)
}

// planStore is the half of the store plans need beside a request's own.
type planStore interface {
	Expire(ctx context.Context, now time.Time) ([]Request, error)
	RecordPlanResult(ctx context.Context, id string, result PlanResult) error
}

// Expire ends every request past its ExpiresAt and tells its requester.
func (s *Service) Expire(ctx context.Context) {
	st, ok := s.Store.(planStore)
	if !ok {
		return
	}
	expired, err := st.Expire(ctx, s.now())
	if err != nil {
		slog.WarnContext(ctx, "approvals: expiring requests failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		return
	}
	for i := range expired {
		if s.Notifier != nil {
			s.Notifier.Withdraw(ctx, &expired[i])
			s.Notifier.Decided(ctx, &expired[i])
		}
		if s.Runs != nil {
			s.Runs.Settle(ctx, expired[i].ID)
		}
	}
}

// RecordPlanResult keeps what the run that sent a plan did on its request.
func (s *Service) RecordPlanResult(ctx context.Context, id string, result PlanResult) error {
	st, ok := s.Store.(planStore)
	if !ok {
		return nil
	}
	return st.RecordPlanResult(ctx, id, result)
}

// describePlan is a plan request's sentence.
func describePlan(r *Request) string {
	calls, items := 0, 0
	if r.Plan != nil {
		calls, items = r.Plan.Calls, r.Plan.Items
	}
	return fmt.Sprintf("the automation %s to send %s, %s, to %s, which a policy held",
		r.ScriptName, Count(calls, "call"), Count(items, "item"), r.CallConnection)
}

// Count is n of a thing in words: "1 call", "2,500 items".
func Count(n int, thing string) string {
	s := grouped(n) + " " + thing
	if n != 1 {
		s += "s"
	}
	return s
}

// digitGroup is how many digits a thousands separator sets apart.
const digitGroup = 3

// grouped is n with its thousands set apart.
func grouped(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - digitGroup; i > 0; i -= digitGroup {
		s = s[:i] + "," + s[i:]
	}
	return s
}

const (
	expireSQL = `UPDATE approval_requests SET status = 'expired', decided_at = $1
	WHERE status = 'pending' AND expires_at IS NOT NULL AND expires_at <= $1
	RETURNING id`
	planResultSQL = `UPDATE approval_requests SET plan = jsonb_set(plan, '{result}', $2::jsonb)
	WHERE id = $1 AND plan IS NOT NULL`
)

// Expire ends the pending requests past their time and returns them.
func (p *PostgresStore) Expire(ctx context.Context, now time.Time) ([]Request, error) {
	ids, err := p.expired(ctx, now)
	if err != nil {
		return nil, err
	}
	out := make([]Request, 0, len(ids))
	for _, id := range ids {
		r, err := p.Get(ctx, id)
		if err != nil {
			return out, err
		}
		out = append(out, *r)
	}
	return out, nil
}

// expired marks what is past its time and returns the ids.
func (p *PostgresStore) expired(ctx context.Context, now time.Time) ([]string, error) {
	rows, err := p.db.QueryContext(ctx, expireSQL, now)
	if err != nil {
		return nil, fmt.Errorf("expiring requests: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("expiring requests: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("expiring requests: %w", err)
	}
	return ids, nil
}

// RecordPlanResult keeps what came of an approved plan.
func (p *PostgresStore) RecordPlanResult(ctx context.Context, id string, result PlanResult) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("encoding the plan's result: %w", err)
	}
	if _, err := p.db.ExecContext(ctx, planResultSQL, id, raw); err != nil {
		return fmt.Errorf("recording the plan's result: %w", err)
	}
	return nil
}

// encodePlan is a plan as stored, nil for a request that has none.
func encodePlan(p *Plan) ([]byte, error) {
	if p == nil {
		return nil, nil
	}
	if p.Groups == nil {
		p.Groups = []PlanGroup{}
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("encoding the plan: %w", err)
	}
	return raw, nil
}

// Decided is what came of a request, as its requester is told.
func Decided(r *Request) string {
	if r.Status == StatusExpired {
		return fmt.Sprintf("Nobody decided it in %d days. %s", int(PlanLife.Hours()/hoursInDay), undone(r))
	}
	msg := fmt.Sprintf("%s %s it.", r.DecidedBy, Said(r.Status))
	switch {
	case !r.holdsRuns():
	case r.Status != StatusApproved:
		msg += " " + undone(r)
	case r.SubjectKind == SubjectPlan:
		msg += " Its calls are being sent now."
	default:
		msg += " The runs that waited for it are starting now."
	}
	if r.DecisionComment != "" {
		msg += " " + r.DecisionComment
	}
	return msg
}

const hoursInDay = 24
