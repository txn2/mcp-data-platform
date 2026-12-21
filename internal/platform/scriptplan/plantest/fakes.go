// Package plantest stands in for what a plan is kept in, asked through and
// sealed with (#2438).
package plantest

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planstore"
)

// NewStore is a Store with no plans.
func NewStore() *Store { return &Store{Plans: map[string]*planstore.Plan{}} }

// Store keeps plans in memory.
type Store struct {
	mu       sync.Mutex
	Plans    map[string]*planstore.Plan
	Revision int64
	// Subject is what every run that waited, waited on: a plan when empty.
	Subject string
	SaveErr error
	Settled []string
	Open    []string
	Orphans []string
	Over    []planstore.Swept
	Marks   []string
	Down    error
	MarkErr error
}

// Save implements planstore.Store.
func (s *Store) Save(_ context.Context, r *planstore.Plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.SaveErr != nil {
		return s.SaveErr
	}
	c := *r
	s.Plans[r.RequestID] = &c
	return nil
}

// Of implements planstore.Store.
func (s *Store) Of(_ context.Context, runID string) (*planstore.Plan, error) {
	if s.Down != nil {
		return nil, s.Down
	}
	for _, r := range s.Plans {
		if r.RunID == runID {
			c := *r
			return &c, nil
		}
	}
	return nil, planstore.ErrNoPlan
}

// ByRequest implements planstore.Store.
func (s *Store) ByRequest(_ context.Context, id string) (*planstore.Plan, error) {
	if s.Down != nil {
		return nil, s.Down
	}
	r, ok := s.Plans[id]
	if !ok {
		return nil, planstore.ErrNoPlan
	}
	c := *r
	return &c, nil
}

// Mark implements planstore.Store.
func (s *Store) Mark(_ context.Context, id string, sending, sent int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.MarkErr != nil {
		return s.MarkErr
	}
	s.Marks = append(s.Marks, fmt.Sprintf("%d/%d", sending, sent))
	s.Plans[id].Sending, s.Plans[id].Sent = sending, sent
	return nil
}

// End implements planstore.Store.
func (s *Store) End(_ context.Context, id string) error {
	if r, ok := s.Plans[id]; ok {
		r.Sealed, r.Ended = "", true
	}
	return s.Down
}

// StateRevision implements planstore.Store.
func (s *Store) StateRevision(context.Context, string) (int64, error) { return s.Revision, nil }

// Settle implements planstore.Store.
func (s *Store) Settle(_ context.Context, id string) ([]string, error) {
	s.Settled = append(s.Settled, id)
	return nil, s.Down
}

// WaitedOn implements planstore.Store.
func (s *Store) WaitedOn(context.Context, string) (string, error) {
	return cmp.Or(s.Subject, approval.SubjectPlan), s.Down
}

// Unsettled implements planstore.Store.
func (s *Store) Unsettled(context.Context) ([]string, error) { return s.Open, s.Down }

// Sweep implements planstore.Store.
func (s *Store) Sweep(context.Context) ([]planstore.Swept, error) { return s.Over, nil }

// Abandoned implements planstore.Store.
func (s *Store) Abandoned(context.Context) ([]string, error) { return s.Orphans, nil }

// NewQueue is a Queue whose requests are approved.
func NewQueue() *Queue {
	return &Queue{Status: approval.StatusApproved, Results: map[string]approval.PlanResult{}}
}

// Queue is the approvals queue.
type Queue struct {
	Filed     []approval.SubmitPlan
	Status    string
	Results   map[string]approval.PlanResult
	Withdrawn []string
	Expired   int
	Err       error
}

// SubmitPlan implements planstore.Approvals.
func (q *Queue) SubmitPlan(_ context.Context, in approval.SubmitPlan) (*approval.Request, error) {
	if q.Err != nil {
		return nil, q.Err
	}
	q.Filed = append(q.Filed, in)
	return &approval.Request{ID: in.ID}, nil
}

// Abandon implements planstore.Approvals.
func (q *Queue) Abandon(_ context.Context, id, _, _ string) error {
	q.Withdrawn = append(q.Withdrawn, id)
	return nil
}

// RecordPlanResult implements planstore.Approvals.
func (q *Queue) RecordPlanResult(_ context.Context, id string, r approval.PlanResult) error {
	q.Results[id] = r
	return q.Err
}

// Expire implements planstore.Approvals.
func (q *Queue) Expire(context.Context) { q.Expired++ }

// Request implements planstore.Approvals.
func (q *Queue) Request(_ context.Context, id string) (*approval.Request, error) {
	for _, in := range q.Filed {
		if in.ID == id {
			r := &approval.Request{ID: id, Status: q.Status, SourceSHA256: in.SHA256, Approvers: in.Approvers}
			r.Plan = &in.Plan
			return r, nil
		}
	}
	return nil, errors.New("no such request")
}

// Lock seals by turning text into base64 with its binding in front.
type Lock struct{ Off bool }

// Enabled implements planstore.Sealer.
func (l Lock) Enabled() bool { return !l.Off }

// SealBound implements planstore.Sealer.
func (Lock) SealBound(binding, text string) (string, error) {
	return binding + ":" + base64.StdEncoding.EncodeToString([]byte(text)), nil
}

// OpenBound implements planstore.Sealer.
func (Lock) OpenBound(binding, sealed string) (string, error) {
	raw, ok := strings.CutPrefix(sealed, binding+":")
	if !ok {
		return "", errors.New("sealed for something else")
	}
	text, err := base64.StdEncoding.DecodeString(raw)
	return string(text), err
}

// NewKeeper is a keeper over a store and a queue of its own.
func NewKeeper(key Lock) (*planstore.Keeper, *Store, *Queue) {
	store, queue := NewStore(), NewQueue()
	return planstore.On(store, queue, key), store, queue
}
