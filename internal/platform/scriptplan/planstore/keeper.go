// Package planstore keeps the plan a planned automation run waits on (#2438):
// what it would send, sealed to the request that asks for its approval, until
// the run that sends it has ended.
package planstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planbody"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Approvals is the queue a plan's request is filed in.
type Approvals interface {
	SubmitPlan(ctx context.Context, in approval.SubmitPlan) (*approval.Request, error)
	Abandon(ctx context.Context, id, by, comment string) error
	RecordPlanResult(ctx context.Context, id string, result approval.PlanResult) error
	Expire(ctx context.Context)
	Request(ctx context.Context, id string) (*approval.Request, error)
}

// Sealer encrypts a plan bound to its request. A deployment with no key seals
// nothing, and keeps no plan.
type Sealer interface {
	Enabled() bool
	SealBound(binding, plaintext string) (string, error)
	OpenBound(binding, sealed string) (string, error)
}

// Keeper keeps plans, and moves the runs that wait on a request, for a plan or
// for a file's version (#2439), once it is decided. A nil Keeper keeps none.
type Keeper struct {
	store     Store
	seal      Sealer
	approvals Approvals
	every     time.Duration
	stop      chan struct{}
	done      chan struct{}
}

// New is a keeper over db, sealing with seal. Nil with no database or no
// approvals queue: a plan nobody can approve is not made.
func New(db *sql.DB, approvals Approvals, seal Sealer) *Keeper {
	if db == nil || approvals == nil {
		return nil
	}
	return On(NewStore(db), approvals, seal)
}

// On is a keeper over any store.
func On(store Store, approvals Approvals, seal Sealer) *Keeper {
	return &Keeper{store: store, seal: seal, approvals: approvals, every: sweepEvery}
}

// NoKey is why nothing can be kept on a deployment with no encryption key.
const NoKey = "this deployment has no encryption key to keep what a run would send with"

// Seals reports whether the deployment has a key to keep a plan with.
func (k *Keeper) Seals() bool { return k.seal != nil && k.seal.Enabled() }

// Submit keeps a plan and files its request: the plan first, sealed to the id
// its request will have, so no request is ever without what it is about. body
// is stored only when the request says it is kept.
func (k *Keeper) Submit(ctx context.Context, l planbody.Limits, body *planbody.Payload, in approval.SubmitPlan) (string, error) {
	in.ID = approval.NewID()
	r := &Plan{RequestID: in.ID, RunID: in.RunID, Mode: in.Plan.Mode, Limits: l}
	var text []byte
	if in.Plan.Kept {
		var err error
		if text, err = json.Marshal(body); err != nil {
			return "", fmt.Errorf("encoding the plan: %w", err)
		}
		if r.Sealed, err = k.seal.SealBound(r.RequestID, string(text)); err != nil {
			return "", fmt.Errorf("sealing the plan: %w", err)
		}
	}
	var err error
	if r.sha256, err = planbody.Digest(r.Mode, r.Limits, text); err != nil {
		return "", err
	}
	for _, a := range in.Handlers {
		r.handlers = append(r.handlers, a.ID)
	}
	if err := k.store.Save(ctx, r); err != nil {
		return "", err
	}
	in.SHA256 = r.sha256
	if _, err := k.approvals.SubmitPlan(ctx, in); err != nil {
		k.end(ctx, r.RequestID)
		return "", err
	}
	return r.RequestID, nil
}

// Mark records how far an approved plan has been sent.
func (k *Keeper) Mark(ctx context.Context, requestID string, sending, sent int) error {
	return k.store.Mark(ctx, requestID, sending, sent)
}

// StateRevision is the revision a script's saved state is at.
func (k *Keeper) StateRevision(ctx context.Context, scriptID string) (int64, error) {
	return k.store.StateRevision(ctx, scriptID)
}

// WaitedOnPlan reports whether the run that run continues waited on its plan,
// rather than on a file's version (#2439), which leaves nothing to send: the
// script runs again as any run of it does.
func (k *Keeper) WaitedOnPlan(ctx context.Context, run *script.Run) (bool, error) {
	subject, err := k.store.WaitedOn(ctx, run.ContinuesRunID)
	return subject != approval.SubjectFile, err
}

// Approved is the plan a run was started to send.
type Approved struct {
	Request  *approval.Request
	Row      *Plan
	handlers map[string]bool
	Payload  planbody.Payload
}

// Covers reports whether the approval answers every policy in asks.
func (a *Approved) Covers(asks []approval.HandlerAsk) bool {
	if a == nil {
		return false
	}
	for _, ask := range asks {
		if !a.handlers[ask.ID] {
			return false
		}
	}
	return true
}

// Interrupted says why a send an earlier attempt of the run began cannot go
// on: a call that may have gone out is never made twice.
func (a *Approved) Interrupted() string {
	switch {
	case a.Row.Sending == 0:
		return ""
	case a.Row.Mode == approval.PlanRerun:
		return fmt.Sprintf("the run was interrupted after it had begun %s, and is not run again", approval.Count(a.Row.Sending, "write"))
	case a.Row.Sending > a.Row.Sent && a.Row.Sending <= len(a.Payload.Effects):
		return fmt.Sprintf("the run was interrupted while it made call %d of the plan's %d, %s: it may or may not have gone out, so nothing more is sent",
			a.Row.Sending, len(a.Payload.Effects), a.Payload.Effects[a.Row.Sending-1].Title())
	case a.Payload.NamesLost(a.Row.Sent):
		return fmt.Sprintf("the run was interrupted after it had sent %d of the plan's %d, and what is left names a file it wrote before that, so nothing more is sent",
			a.Row.Sent, len(a.Payload.Effects))
	}
	return ""
}

// Open is the plan an approved run is to send, checked to be the one that was
// approved.
func (k *Keeper) Open(ctx context.Context, run *script.Run) (*Approved, error) {
	r, err := k.store.Of(ctx, run.ContinuesRunID)
	if err != nil {
		return nil, err
	}
	if r.Ended {
		return nil, ErrNoPlan
	}
	req, err := k.approvals.Request(ctx, r.RequestID)
	if err != nil {
		return nil, fmt.Errorf("reading the approval: %w", err)
	}
	if req.Status != approval.StatusApproved {
		return nil, errors.New("the plan is not approved, and nothing was sent")
	}
	body, err := k.unseal(r)
	if err != nil {
		return nil, err
	}
	if r.Mode == approval.PlanExact && r.Sealed == "" {
		return nil, ErrNoPlan
	}
	if req.SourceSHA256 != r.sha256 {
		return nil, errors.New("the plan is not the one that was approved, and nothing was sent")
	}
	a := &Approved{Request: req, Row: r, Payload: *body, handlers: map[string]bool{}}
	for _, id := range r.handlers {
		a.handlers[id] = true
	}
	return a, nil
}

// unseal opens what a plan holds and checks it against its hash.
func (k *Keeper) unseal(r *Plan) (*planbody.Payload, error) {
	text := ""
	if r.Sealed != "" {
		if !k.Seals() {
			return nil, errors.New(NoKey)
		}
		var err error
		if text, err = k.seal.OpenBound(r.RequestID, r.Sealed); err != nil {
			return nil, errors.New("the plan could not be opened with this deployment's key, and nothing was sent")
		}
	}
	sum, err := planbody.Digest(r.Mode, r.Limits, []byte(text))
	if err != nil {
		return nil, err
	}
	if sum != r.sha256 {
		return nil, errors.New("the plan was changed after it was made, and nothing was sent")
	}
	body := &planbody.Payload{}
	if text == "" {
		return body, nil
	}
	return body, planbody.Decode([]byte(text), body)
}

// Conclude ends a plan that was sent, and says on its request what came of it.
func (k *Keeper) Conclude(ctx context.Context, requestID string, result approval.PlanResult) {
	k.end(ctx, requestID)
	if err := k.approvals.RecordPlanResult(ctx, requestID, result); err != nil {
		slog.WarnContext(ctx, "scripts: recording what came of a plan failed", "error", logsan.SanitizeForLog(err.Error()))
	}
}

// end deletes what a plan holds. One it cannot is ended by the next sweep.
func (k *Keeper) end(ctx context.Context, requestID string) {
	if err := k.store.End(ctx, requestID); err != nil {
		slog.WarnContext(ctx, "scripts: ending a plan failed", "error", logsan.SanitizeForLog(err.Error()))
	}
}
