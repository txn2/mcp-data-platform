package approval

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// planNotices records what the queue told people about plans.
type planNotices struct {
	requested [][]string
	decided   []string
	withdrawn []string
}

func (n *planNotices) Requested(_ context.Context, _ *Request, to []string) {
	n.requested = append(n.requested, to)
}

func (n *planNotices) Decided(_ context.Context, r *Request) {
	n.decided = append(n.decided, Decided(r))
}

func (n *planNotices) Withdraw(_ context.Context, r *Request) {
	n.withdrawn = append(n.withdrawn, r.ID)
}

// waiting records the requests whose runs were moved on.
type waiting struct{ settled []string }

func (w *waiting) Settle(_ context.Context, id string) { w.settled = append(w.settled, id) }

// planQueue is a memory store that expires.
type planQueue struct {
	*memStore
	results map[string]PlanResult
	err     error
}

func (q *planQueue) Expire(_ context.Context, now time.Time) ([]Request, error) {
	if q.err != nil {
		return nil, q.err
	}
	out := []Request{}
	for _, r := range q.rows {
		if r.Status == StatusPending && r.ExpiresAt != nil && !r.ExpiresAt.After(now) {
			r.Status = StatusExpired
			out = append(out, *r)
		}
	}
	return out, nil
}

func (q *planQueue) RecordPlanResult(_ context.Context, id string, res PlanResult) error {
	q.results[id] = res
	return nil
}

var fiveCalls = Plan{
	Mode: PlanExact, Calls: 5, Items: 2500, Kept: true,
	Groups: []PlanGroup{{Kind: "call", Operation: "addMembers", Connection: "acme-mailing", Calls: 5, Items: 2500}},
}

// planned is an approval service over fakes, with what each was told.
type planned struct {
	*Service
	queue   *planQueue
	notices *planNotices
	runs    *waiting
}

func planService(t *testing.T) planned {
	t.Helper()
	q := &planQueue{memStore: newMem(), results: map[string]PlanResult{}}
	n, w := &planNotices{}, &waiting{}
	s := &Service{
		Store: q, Notifier: n, Runs: w, Now: func() time.Time { return at },
		Approvers: func(context.Context) []string { return []string{"admin@example.com"} },
	}
	return planned{Service: s, queue: q, notices: n, runs: w}
}

func filePlan(t *testing.T, s *Service) *Request {
	t.Helper()
	r, err := s.SubmitPlan(context.Background(), SubmitPlan{
		ID: NewID(), ScriptID: "s1", Script: "audience-export", Version: 5, RunID: "sr_1", SHA256: "abc",
		Connection: "acme-mailing", Plan: fiveCalls, Approvers: []string{"dana@example.com"},
		Handlers:       []HandlerAsk{{ID: "h1", Script: "audience-limit", Summary: "2,500 is over the limit"}},
		RequesterEmail: "sam@example.com", RequesterPersona: "marketing",
	})
	require.NoError(t, err)
	return r
}

func TestAPlanIsFiledForItsNamedApproversAndExpires(t *testing.T) {
	p := planService(t)
	s, n := p.Service, p.notices
	r := filePlan(t, s)
	assert.Equal(t, KindPlan, kindOf(r.SubjectKind, r.Purpose))
	assert.Equal(t, at.Add(PlanLife), *r.ExpiresAt)
	assert.Equal(t, [][]string{{"dana@example.com"}}, n.requested)
	assert.Equal(t, "the automation audience-export to send 5 calls, 2,500 items, to acme-mailing, which a policy held", Describe(r))

	_, err := s.SubmitPlan(context.Background(), SubmitPlan{ID: "x"})
	var refusedErr *RefusedError
	assert.ErrorAs(t, err, &refusedErr, "a plan with no requester is refused")
}

func TestWhoDecidesAPlan(t *testing.T) {
	sam := Actor{Email: "sam@example.com", Persona: "marketing"}
	dana := Actor{Email: "Dana@example.com"}
	stranger := Actor{Email: "eve@example.com"}
	admin := Actor{Email: "admin@example.com", Admin: true}
	for name, c := range map[string]struct {
		actor    Actor
		decision string
		want     string
		err      error
	}{
		"the named approver approves":             {dana, DecisionApprove, StatusApproved, nil},
		"an administrator declines":               {admin, DecisionDeny, StatusDenied, nil},
		"its requester does not approve it":       {sam, DecisionApprove, "", ErrNotAllowed},
		"its requester withdraws it":              {sam, DecisionWithdraw, StatusWithdrawn, nil},
		"an approver does not withdraw it":        {dana, DecisionWithdraw, "", ErrNotAllowed},
		"someone it does not name cannot find it": {stranger, DecisionApprove, "", ErrNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			p := planService(t)
			s, w := p.Service, p.runs
			r := filePlan(t, s)
			got, err := s.Decide(context.Background(), c.actor, r.ID, c.decision, "")
			if c.err != nil {
				require.ErrorIs(t, err, c.err)
				assert.Empty(t, w.settled)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, c.want, got.Status)
			assert.Equal(t, []string{r.ID}, w.settled, "the waiting run is moved on")
		})
	}
	s := planService(t).Service
	r := filePlan(t, s)
	_, err := s.Decide(context.Background(), admin, r.ID, "maybe", "")
	assert.ErrorContains(t, err, "approve or deny")
	assert.True(t, MayDecide(dana, r))
	assert.False(t, MayDecide(sam, r))
}

func TestAPlanNobodyDecidedExpires(t *testing.T) {
	p := planService(t)
	s, n, w := p.Service, p.notices, p.runs
	r := filePlan(t, s)
	s.Expire(context.Background())
	assert.Empty(t, w.settled, "a plan still in time is left alone")

	s.Now = func() time.Time { return at.Add(PlanLife) }
	_, err := s.Decide(context.Background(), Actor{Email: "dana@example.com"}, r.ID, DecisionApprove, "")
	assert.ErrorContains(t, err, "expired")
	got, err := s.Store.Get(context.Background(), r.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusExpired, got.Status)
	assert.Equal(t, []string{r.ID}, w.settled)
	assert.Equal(t, []string{"The request expired after 7 days. No calls were made."}, n.decided)
}

func TestExpireLeavesAStoreThatFailsOrCannot(t *testing.T) {
	p := planService(t)
	s, q, n := p.Service, p.queue, p.notices
	filePlan(t, s)
	s.Now = func() time.Time { return at.Add(PlanLife) }
	q.err = errors.New("down")
	s.Expire(context.Background())
	assert.Empty(t, n.decided)
	s.Store = q.memStore
	s.Expire(context.Background())
	assert.NoError(t, s.RecordPlanResult(context.Background(), "apr_1", PlanResult{}))
}

func TestAWithdrawnPlanIsWithdrawnOnce(t *testing.T) {
	p := planService(t)
	s, n := p.Service, p.notices
	r := filePlan(t, s)
	require.NoError(t, s.Abandon(context.Background(), r.ID, "sam@example.com", "The run was canceled."))
	require.NoError(t, s.Abandon(context.Background(), r.ID, "sam@example.com", "again"))
	require.NoError(t, s.Abandon(context.Background(), "apr_gone", "", ""))
	assert.Equal(t, []string{r.ID}, n.withdrawn)
}

func TestDecidedSaysWhatCameOfAPlan(t *testing.T) {
	r := &Request{SubjectKind: SubjectPlan, DecidedBy: "dana@example.com", Status: StatusApproved}
	assert.Equal(t, "dana@example.com approved it. Its calls are being made now.", Decided(r))
	r.Status, r.DecisionComment = StatusDenied, "Use the test list first."
	assert.Equal(t, "dana@example.com declined it. No calls were made. Use the test list first.", Decided(r))
	r.SubjectKind = SubjectCall
	assert.Equal(t, "dana@example.com declined it. Use the test list first.", Decided(r))
}

func TestCount(t *testing.T) {
	for n, want := range map[int]string{0: "0 calls", 1: "1 call", 999: "999 calls", 2500: "2,500 calls", 1234567: "1,234,567 calls"} {
		assert.Equal(t, want, Count(n, "call"))
	}
}

func TestStoreKeepsAPlansCountsAndItsResult(t *testing.T) {
	s, mock := mockStore(t)
	ctx := context.Background()
	until := at.Add(PlanLife)
	r := &Request{ID: "apr_7", SubjectKind: SubjectPlan, Purpose: PurposePlanSend, ScriptID: "s1", Version: 5}
	r.RunID, r.Plan, r.ExpiresAt = "sr_1", &Plan{Mode: PlanExact, Calls: 1}, &until
	mock.ExpectQuery(regexp.QuoteMeta("run_id, plan, expires_at")).
		WillReturnRows(sqlmock.NewRows([]string{"status", "created_at"}).AddRow(StatusPending, at))
	require.NoError(t, s.Insert(ctx, r))
	assert.Equal(t, []PlanGroup{}, r.Plan.Groups, "an empty list is [], never null")

	mock.ExpectExec(regexp.QuoteMeta("jsonb_set(plan, '{result}'")).WithArgs("apr_7", []byte(`{"run_id":"sr_2","sent":1,"of":1}`)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.RecordPlanResult(ctx, "apr_7", PlanResult{RunID: "sr_2", Sent: 1, Of: 1}))
	mock.ExpectExec("UPDATE approval_requests").WillReturnError(errors.New("down"))
	require.Error(t, s.RecordPlanResult(ctx, "apr_7", PlanResult{}))

	mock.ExpectQuery(regexp.QuoteMeta("SET status = 'expired'")).WithArgs(until).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("apr_7"))
	mock.ExpectQuery(regexp.QuoteMeta("WHERE r.id = $1")).WithArgs("apr_7").WillReturnRows(row("apr_7", StatusExpired, at))
	got, err := s.Expire(ctx, until)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, StatusExpired, got[0].Status)
	mock.ExpectQuery(regexp.QuoteMeta("SET status = 'expired'")).WillReturnError(errors.New("down"))
	_, err = s.Expire(ctx, until)
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

// planCalls answers a plan's recorded calls and counts what it was asked.
type planCalls struct{ asked []string }

func (p *planCalls) Call(_ context.Context, requestID string, n int) (*PlanCall, error) {
	p.asked = append(p.asked, requestID)
	return &PlanCall{Number: n, Of: 5}, nil
}

// TestWhoReadsAPlansCalls: a recorded call, which holds what would be sent, is
// read by whoever the request is put to and nobody else, and never through a
// request that is not a plan's.
func TestWhoReadsAPlansCalls(t *testing.T) {
	p := planService(t)
	s := p.Service
	r := filePlan(t, s)
	dana, eve := Actor{Email: "dana@example.com"}, Actor{Email: "eve@example.com"}
	ctx := context.Background()

	_, err := s.PlanCall(ctx, dana, r.ID, 2)
	require.ErrorIs(t, err, ErrPlanNotKept, "nothing keeps the calls")

	calls := &planCalls{}
	s.Plans = calls
	got, err := s.PlanCall(ctx, dana, r.ID, 2)
	require.NoError(t, err)
	assert.Equal(t, 2, got.Number)
	_, err = s.PlanCall(ctx, eve, r.ID, 2)
	require.ErrorIs(t, err, ErrNotFound)
	assert.Equal(t, []string{r.ID}, calls.asked, "nothing is read for a person the request is not put to")

	read, err := s.Request(ctx, r.ID)
	require.NoError(t, err)
	read.SubjectKind = SubjectCall
	p.queue.rows[r.ID] = read
	_, err = s.PlanCall(ctx, dana, r.ID, 2)
	assert.ErrorIs(t, err, ErrPlanNotKept)
}

// TestAResultIsKeptWhereTheStoreKeepsPlans: what a plan's run did is put on its
// request, and a store with no plans is left alone.
func TestAResultIsKeptWhereTheStoreKeepsPlans(t *testing.T) {
	p := planService(t)
	require.NoError(t, p.RecordPlanResult(context.Background(), "apr_1", PlanResult{}))
	assert.Contains(t, p.queue.results, "apr_1")
	assert.NoError(t, (&Service{Store: newMem()}).RecordPlanResult(context.Background(), "apr_1", PlanResult{}))
}

func TestCallsOnADeletedConnectionAreOnlyDeclined(t *testing.T) {
	admin := Actor{Email: "admin@example.com", Admin: true}
	ctx, p := context.Background(), planService(t)
	r := filePlan(t, p.Service)
	assert.Empty(t, p.Disconnected(ctx, []*Request{r}), "nothing says which connections there are")
	var have map[string]bool
	p.Connections = func(context.Context) map[string]bool { return have }
	assert.Empty(t, p.Disconnected(ctx, []*Request{r}), "the connections could not be read")
	have = map[string]bool{"other": true}
	assert.Equal(t, map[string]bool{r.ID: true}, p.Disconnected(ctx, []*Request{r, {ID: "f", Status: StatusPending}}))
	_, err := p.Decide(ctx, admin, r.ID, DecisionApprove, "")
	var refusal *RefusedError
	require.ErrorAs(t, err, &refusal)
	assert.Empty(t, p.runs.settled)
	report := &Request{ID: "p", Status: StatusPending, Plan: &Plan{Groups: []PlanGroup{
		{Kind: "call", Operation: "putFile", Connection: "other"}, {Kind: GroupOutput, Operation: "report", Connection: "resources"},
	}}}
	assert.False(t, p.Disconnected(ctx, []*Request{report})["p"], "where an output is written is no connection")
	_, err = p.Decide(ctx, Actor{Email: "eve@example.com"}, r.ID, DecisionApprove, "")
	require.ErrorIs(t, err, ErrNotFound, "who may not read it is not told")
	got, err := p.Decide(ctx, admin, r.ID, DecisionDeny, "")
	require.NoError(t, err)
	assert.Equal(t, StatusDenied, got.Status)
	assert.Empty(t, p.Disconnected(ctx, []*Request{got}))

	call, err := p.SubmitCall(ctx, jane, heldCall("carol@example.com"))
	require.NoError(t, err)
	_, err = p.Decide(ctx, carol, call.ID, DecisionApprove, "")
	require.ErrorAs(t, err, &refusal)
	have[call.CallConnection] = true
	_, err = p.Decide(ctx, carol, call.ID, DecisionApprove, "")
	require.NoError(t, err)
}
