package notification

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// fakePrefsStore returns canned preferences per email.
type fakePrefsStore struct {
	prefs map[string]Prefs
	err   error
}

func (f *fakePrefsStore) Get(_ context.Context, email string) (Prefs, error) {
	if f.err != nil {
		return Prefs{}, f.err
	}
	if p, ok := f.prefs[email]; ok {
		return p, nil
	}
	return DefaultPrefs(email), nil
}

func (f *fakePrefsStore) Set(_ context.Context, email string, _ PrefsUpdate) (Prefs, error) {
	return DefaultPrefs(email), f.err
}

// fakeQueueStore records enqueued notifications and serves canned claims.
type fakeQueueStore struct {
	mu       sync.Mutex
	enqueued []Notification
	enqErr   error

	immediate [][]Notification // successive ClaimImmediate results (nil = ErrNoWork)
	digests   [][]Notification // successive ClaimDigest results (nil = ErrNoWork)
	claimErr  error

	sent    [][]int64
	retried [][]int64
	failed  [][]int64
	purges  int
	opErr   error

	// gates records each channel send's gate; gateOutcome and gateErr are
	// what EnqueueChannel answers, standing in for the database's verdict.
	gates       []ChannelGate
	gateOutcome ChannelOutcome
	gateErr     error
}

func (f *fakeQueueStore) Enqueue(_ context.Context, n Notification) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.enqErr != nil {
		return f.enqErr
	}
	f.enqueued = append(f.enqueued, n)
	return nil
}

func (f *fakeQueueStore) ClaimImmediate(_ context.Context, _ time.Duration, _ TransportFilter) (*Notification, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.claimErr != nil {
		return nil, f.claimErr
	}
	if len(f.immediate) == 0 || f.immediate[0] == nil {
		if len(f.immediate) > 0 {
			f.immediate = f.immediate[1:]
		}
		return nil, ErrNoWork
	}
	batch := f.immediate[0]
	f.immediate = f.immediate[1:]
	return &batch[0], nil
}

func (f *fakeQueueStore) ClaimDigest(_ context.Context, _ time.Duration, _ TransportFilter) ([]Notification, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.claimErr != nil {
		return nil, f.claimErr
	}
	if len(f.digests) == 0 || f.digests[0] == nil {
		if len(f.digests) > 0 {
			f.digests = f.digests[1:]
		}
		return nil, ErrNoWork
	}
	batch := f.digests[0]
	f.digests = f.digests[1:]
	return batch, nil
}

func (f *fakeQueueStore) MarkSent(_ context.Context, ids []int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, ids)
	return f.opErr
}

func (f *fakeQueueStore) Retry(_ context.Context, ids []int64, _ string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.retried = append(f.retried, ids)
	return f.opErr
}

func (f *fakeQueueStore) Fail(_ context.Context, ids []int64, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failed = append(f.failed, ids)
	return f.opErr
}

func (f *fakeQueueStore) PurgeOld(_ context.Context, _ Retention) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.purges++
	return 0, f.opErr
}

// EnqueueChannel records the gate and, unless the canned verdict refuses or
// absorbs the send, writes its rows.
func (f *fakeQueueStore) EnqueueChannel(_ context.Context, rows []Notification, gate ChannelGate) (ChannelOutcome, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gates = append(f.gates, gate)
	if f.gateErr != nil {
		return ChannelOutcome{}, f.gateErr
	}
	if f.gateOutcome.Suppressed {
		return f.gateOutcome, nil
	}
	if f.enqErr != nil {
		return ChannelOutcome{}, f.enqErr
	}
	f.enqueued = append(f.enqueued, rows...)
	return ChannelOutcome{}, nil
}

func (f *fakeQueueStore) PurgeChannelKeys(context.Context, time.Duration) (int64, error) {
	return 0, f.opErr
}

func (f *fakeQueueStore) enqueuedCopy() []Notification {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Notification(nil), f.enqueued...)
}

func TestEnqueuer_Notify_Immediate(t *testing.T) {
	queue := &fakeQueueStore{}
	e := NewEnqueuer(&fakePrefsStore{}, queue, DailyAt{Hour: 13})

	_, err := e.Notify(context.Background(), "USER@Example.com", CategoryShare,
		Payload{Kind: KindAsset, Actor: "owner@example.com", ItemTitle: "Report"})
	if err != nil {
		t.Fatalf("Notify: %v", err)
	}
	got := queue.enqueuedCopy()
	if len(got) != 1 {
		t.Fatalf("expected 1 enqueued, got %d", len(got))
	}
	if got[0].Recipient != "user@example.com" {
		t.Errorf("recipient not normalized: %q", got[0].Recipient)
	}
	if got[0].Digest || !got[0].ScheduledFor.IsZero() || got[0].Status != StatusPending {
		t.Errorf("immediate row must be a pending email now, not a digest: %+v", got[0])
	}
}

func TestEnqueuer_Notify_DailySchedulesDigest(t *testing.T) {
	queue := &fakeQueueStore{}
	prefs := &fakePrefsStore{prefs: map[string]Prefs{
		"a@b.io": allPrefs(ModeDaily),
	}}
	e := NewEnqueuer(prefs, queue, DailyAt{Hour: 13})
	now := time.Date(2026, 7, 19, 14, 0, 0, 0, time.UTC)
	e.now = func() time.Time { return now }

	if _, err := e.Notify(context.Background(), "a@b.io", CategoryShare, Payload{Actor: "x@y.z"}); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	got := queue.enqueuedCopy()
	if len(got) != 1 || !got[0].Digest {
		t.Fatalf("expected 1 digest row: %+v", got)
	}
	want := time.Date(2026, 7, 20, 13, 0, 0, 0, time.UTC) // 14:00 is past 13:00, so tomorrow
	if !got[0].ScheduledFor.Equal(want) {
		t.Errorf("scheduled_for = %v, want %v", got[0].ScheduledFor, want)
	}
}

// The synthetic-address drop must not become a blanket refusal: an API key
// configured with a real mailbox is a person's inbox and keeps its mail.
func TestEnqueuer_Notify_APIKeyWithARealAddressStillGetsMail(t *testing.T) {
	queue := &fakeQueueStore{}
	e := NewEnqueuer(&fakePrefsStore{}, queue, DailyAt{Hour: 13})

	if _, err := e.Notify(context.Background(), "ci@example.com", CategoryComment,
		Payload{Actor: "human@example.com"}); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	if got := queue.enqueuedCopy(); len(got) != 1 {
		t.Fatalf("expected 1 enqueued, got %d", len(got))
	}
}

// The fan-out is where this actually bites: one comment reaches the asset's
// owner and every grantee at once, so the synthetic owner must drop out WITHOUT
// taking the human recipients of the same event with it.
func TestEnqueuer_NotifyFanout_DropsOnlyTheSyntheticRecipient(t *testing.T) {
	queue := &fakeQueueStore{}
	e := NewEnqueuer(&fakePrefsStore{}, queue, DailyAt{Hour: 13})

	sent := e.NotifyFanout(context.Background(),
		[]string{"ci@apikey.local", "reviewer@example.com", "lead@example.com"},
		CategoryComment, Payload{Actor: "human@example.com"})

	if want := []string{"reviewer@example.com", "lead@example.com"}; len(sent) != len(want) {
		t.Fatalf("sent = %v, want %v", sent, want)
	}
	for _, n := range queue.enqueuedCopy() {
		if n.Recipient == "ci@apikey.local" {
			t.Errorf("queued a message for a synthetic api-key address: %+v", n)
		}
	}
}

func TestEnqueuer_Notify_Drops(t *testing.T) {
	tests := []struct {
		name      string
		recipient string
		category  string
		payload   Payload
		prefs     map[string]Prefs
	}{
		{name: "empty recipient", recipient: "", category: CategoryShare},
		{
			name: "self notification", recipient: "me@b.io", category: CategoryShare,
			payload: Payload{Actor: "ME@b.io"},
		},
		{
			// An API key that configured no address authenticates as
			// name@apikey.local, which becomes the owner of every asset the
			// agent saves and therefore a recipient of every comment on one
			// (#1345). The address is an identity, not a mailbox.
			name: "synthetic api-key address", recipient: "ci@apikey.local", category: CategoryComment,
			payload: Payload{Actor: "human@example.com"},
			prefs:   map[string]Prefs{"ci@apikey.local": allPrefs(ModeImmediate)},
		},
		{
			name: "synthetic api-key address in display form", recipient: "CI Runner <CI@APIKey.Local>",
			category: CategoryShare, payload: Payload{Actor: "human@example.com"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			queue := &fakeQueueStore{}
			e := NewEnqueuer(&fakePrefsStore{prefs: tc.prefs}, queue, DailyAt{Hour: 13})
			if _, err := e.Notify(context.Background(), tc.recipient, tc.category, tc.payload); err != nil {
				t.Fatalf("Notify: %v", err)
			}
			if len(queue.enqueuedCopy()) != 0 {
				t.Errorf("expected drop, got enqueue")
			}
		})
	}
}

// TestEnqueuer_Notify_EmailOffStillReachesTheInbox pins #2906: a person's
// email choice decides only email. Every notification addressed to them is
// written, as an Inbox row that is never sent when they turned its category
// off, whatever the category.
func TestEnqueuer_Notify_EmailOffStillReachesTheInbox(t *testing.T) {
	tests := []struct {
		name     string
		category string
		kind     string
		prefs    Prefs
	}{
		{"every category off", CategoryMention, KindMention, allPrefs(ModeOff)},
		{"shares off", CategoryShare, KindAsset, prefsOff(CategoryShare)},
		{"feedback off", CategoryComment, KindComment, prefsOff(CategoryComment)},
		{"knowledge review off", CategoryReviewQueue, KindReviewQueue, prefsOff(CategoryReviewQueue)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			queue := &fakeQueueStore{}
			e := NewEnqueuer(&fakePrefsStore{prefs: map[string]Prefs{"p@b.io": tc.prefs}}, queue, DailyAt{Hour: 13})
			defer e.Close()
			queued, err := e.Notify(context.Background(), "p@b.io", tc.category,
				Payload{Kind: tc.kind, Actor: "x@b.io", Message: "hello"})
			if err != nil || !queued {
				t.Fatalf("Notify: queued=%v err=%v", queued, err)
			}
			rows := queue.enqueuedCopy()
			if len(rows) != 1 || rows[0].Status != StatusInbox || rows[0].Digest {
				t.Fatalf("want one Inbox row that is never sent, got %+v", rows)
			}
			if rows[0].Payload.Message != "hello" {
				t.Errorf("the Inbox row lost the message: %+v", rows[0].Payload)
			}
		})
	}
}

// TestEnqueuer_Notify_EachCategoryHasItsOwnChoice: turning shares, feedback
// and mentions off leaves the knowledge review alert emailed, and Account is
// emailed even with every category off (#2906).
func TestEnqueuer_Notify_EachCategoryHasItsOwnChoice(t *testing.T) {
	queue := &fakeQueueStore{}
	e := NewEnqueuer(&fakePrefsStore{prefs: map[string]Prefs{
		"ops@b.io": prefsOff(CategoryShare, CategoryComment, CategoryMention),
		"off@b.io": allPrefs(ModeOff),
	}}, queue, DailyAt{Hour: 13})
	defer e.Close()

	if _, err := e.Notify(context.Background(), "ops@b.io", CategoryReviewQueue,
		Payload{Kind: KindReviewQueue, Review: &ReviewQueue{Pending: 9}}); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	if _, err := e.Notify(context.Background(), "off@b.io", CategoryAccount,
		Payload{Kind: KindAddressAdded, Actor: "admin@b.io"}); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	rows := queue.enqueuedCopy()
	if len(rows) != 2 {
		t.Fatalf("want two rows, got %+v", rows)
	}
	for _, r := range rows {
		if r.Status != StatusPending {
			t.Errorf("%s row for %s is %q, want emailed (pending)", r.Category, r.Recipient, r.Status)
		}
	}
	if rows[0].Payload.Review == nil || rows[0].Payload.Review.Pending != 9 {
		t.Fatalf("rollup did not survive the enqueue: %+v", rows[0])
	}
}

// TestEnqueuer_NotifyAt_WaitsUntilVisible: a notice held for an undo window
// is shown, and emailed, no sooner than it becomes visible (#2908).
func TestEnqueuer_NotifyAt_WaitsUntilVisible(t *testing.T) {
	queue := &fakeQueueStore{}
	e := NewEnqueuer(&fakePrefsStore{prefs: map[string]Prefs{"d@b.io": allPrefs(ModeDaily)}}, queue, DailyAt{Hour: 13})
	defer e.Close()
	now := time.Date(2026, 7, 19, 12, 55, 0, 0, time.UTC)
	e.now = func() time.Time { return now }
	at := now.Add(10 * time.Minute)

	if _, err := e.NotifyAt(context.Background(), "p@b.io", CategoryComment, Payload{Kind: KindComment, Actor: "x@b.io"}, at); err != nil {
		t.Fatal(err)
	}
	if _, err := e.NotifyAt(context.Background(), "d@b.io", CategoryComment, Payload{Kind: KindComment, Actor: "x@b.io"}, at); err != nil {
		t.Fatal(err)
	}
	rows := queue.enqueuedCopy()
	if len(rows) != 2 {
		t.Fatalf("want two rows, got %+v", rows)
	}
	if !rows[0].VisibleAt.Equal(at) || !rows[0].ScheduledFor.Equal(at) {
		t.Errorf("immediate row: visible %v scheduled %v, want both %v", rows[0].VisibleAt, rows[0].ScheduledFor, at)
	}
	// 13:05 is past the 13:00 digest, so the email waits for tomorrow's.
	if want := time.Date(2026, 7, 20, 13, 0, 0, 0, time.UTC); !rows[1].ScheduledFor.Equal(want) {
		t.Errorf("digest row scheduled %v, want %v", rows[1].ScheduledFor, want)
	}
}

func TestEnqueuer_Notify_NilEnqueuer(t *testing.T) {
	var e *Enqueuer
	if _, err := e.Notify(context.Background(), "a@b.io", CategoryShare, Payload{}); err != nil {
		t.Fatalf("nil enqueuer must drop silently: %v", err)
	}
	e.Close() // nil-safe
}

// TestEnqueuer_Prepare: what Notify would write, for a caller that writes it
// itself (#3738): by the person's choice, and nothing for somebody it drops.
func TestEnqueuer_Prepare(t *testing.T) {
	queue := &fakeQueueStore{}
	prefs := &fakePrefsStore{prefs: map[string]Prefs{"ann@example.com": prefsOff(CategoryBudget)}}
	e := NewEnqueuer(prefs, queue, DailyAt{})
	defer e.Close()
	n, tell, err := e.Prepare(context.Background(), "Ann <Ann@Example.com>", "", Payload{Kind: KindBudget})
	if err != nil || !tell || n.Recipient != "ann@example.com" || n.Category != CategoryBudget || n.Status != StatusInbox {
		t.Errorf("email off: %+v %v %v", n, tell, err)
	}
	prefs.prefs = nil
	if n, _, _ = e.Prepare(context.Background(), "ann@example.com", CategoryBudget, Payload{Kind: KindBudget}); n.Status != StatusPending {
		t.Errorf("email at once: %+v", n)
	}
	if _, tell, err = e.Prepare(context.Background(), "key@apikey.local", CategoryBudget, Payload{Kind: KindBudget}); tell || err != nil {
		t.Errorf("an address that is no mailbox: %v %v", tell, err)
	}
	prefs.err = errors.New("the database stopped")
	if _, tell, err = e.Prepare(context.Background(), "ann@example.com", CategoryBudget, Payload{Kind: KindBudget}); tell || err == nil {
		t.Errorf("unread choices: %v %v", tell, err)
	}
	var none *Enqueuer
	if _, tell, err = none.Prepare(context.Background(), "ann@example.com", CategoryBudget, Payload{Kind: KindBudget}); tell || err != nil {
		t.Errorf("no notifications: %v %v", tell, err)
	}
	if got := queue.enqueuedCopy(); len(got) != 0 {
		t.Errorf("it wrote %+v", got)
	}
}

func TestEnqueuer_Notify_PrefsError(t *testing.T) {
	e := NewEnqueuer(&fakePrefsStore{err: errors.New("db down")}, &fakeQueueStore{}, DailyAt{Hour: 13})
	if _, err := e.Notify(context.Background(), "a@b.io", CategoryShare, Payload{}); err == nil {
		t.Fatal("expected prefs error")
	}
}

func TestEnqueuer_Notify_EnqueueError(t *testing.T) {
	e := NewEnqueuer(&fakePrefsStore{}, &fakeQueueStore{enqErr: errors.New("insert failed")}, DailyAt{Hour: 13})
	if _, err := e.Notify(context.Background(), "a@b.io", CategoryShare, Payload{}); err == nil {
		t.Fatal("expected enqueue error")
	}
}

func TestEnqueuer_Notify_PerActorRateLimit(t *testing.T) {
	queue := &fakeQueueStore{}
	e := NewEnqueuer(&fakePrefsStore{}, queue, DailyAt{Hour: 13})
	defer e.Close()

	// Well past the burst allowance: excess events drop without error.
	for i := range actorBurst * 2 {
		_, err := e.Notify(context.Background(), fmt.Sprintf("r%d@b.io", i), CategoryShare,
			Payload{Actor: "spammer@b.io"})
		if err != nil {
			t.Fatalf("Notify %d: %v", i, err)
		}
	}
	got := len(queue.enqueuedCopy())
	if got > actorBurst {
		t.Errorf("enqueued %d, want at most the burst allowance %d", got, actorBurst)
	}
	if got == 0 {
		t.Error("the allowance itself must go through")
	}
}

func TestDailyAtNext(t *testing.T) {
	tests := []struct {
		name string
		now  time.Time
		hour int
		want time.Time
	}{
		{
			name: "before hour same day",
			now:  time.Date(2026, 7, 19, 8, 30, 0, 0, time.UTC),
			hour: 13,
			want: time.Date(2026, 7, 19, 13, 0, 0, 0, time.UTC),
		},
		{
			name: "after hour next day",
			now:  time.Date(2026, 7, 19, 14, 0, 0, 0, time.UTC),
			hour: 13,
			want: time.Date(2026, 7, 20, 13, 0, 0, 0, time.UTC),
		},
		{
			name: "exactly at hour rolls to next day",
			now:  time.Date(2026, 7, 19, 13, 0, 0, 0, time.UTC),
			hour: 13,
			want: time.Date(2026, 7, 20, 13, 0, 0, 0, time.UTC),
		},
		{
			name: "midnight hour",
			now:  time.Date(2026, 7, 19, 0, 0, 1, 0, time.UTC),
			hour: 0,
			want: time.Date(2026, 7, 20, 0, 0, 0, 0, time.UTC),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := (DailyAt{Hour: tc.hour}).Next(tc.now); !got.Equal(tc.want) {
				t.Errorf("DailyAt{%[2]d}.Next(%[1]v) = %[3]v, want %[4]v", tc.now, tc.hour, got, tc.want)
			}
		})
	}
}

func TestNotifyFanout_ChargesOneTokenAndReportsQueued(t *testing.T) {
	queue := &fakeQueueStore{}
	e := NewEnqueuer(&fakePrefsStore{}, queue, DailyAt{Hour: 13})
	defer e.Close()

	// More recipients than the per-actor burst: a fan-out the actor did not
	// choose costs one token, so all of them are queued.
	recipients := make([]string, 0, actorBurst+10)
	for i := range actorBurst + 10 {
		recipients = append(recipients, fmt.Sprintf("r%02d@b.io", i))
	}
	sent := e.NotifyFanout(context.Background(), recipients, CategoryComment, Payload{Actor: "a@b.io"})

	if len(sent) != len(recipients) {
		t.Fatalf("expected every recipient queued, got %d of %d", len(sent), len(recipients))
	}
	if len(queue.enqueued) != len(recipients) {
		t.Fatalf("expected %d rows, got %d", len(recipients), len(queue.enqueued))
	}
	// The actor's budget survives, so an address they DO choose still goes out.
	queued, err := e.Notify(context.Background(), "chosen@b.io", CategoryShare, Payload{Actor: "a@b.io"})
	if err != nil || !queued {
		t.Fatalf("the fan-out spent the actor's rate limit: queued=%v err=%v", queued, err)
	}
}

// TestNotifyFanout_PastTheCapReachesTheInboxOnly: every recipient gets a row;
// email stops at the cap (#2906).
func TestNotifyFanout_PastTheCapReachesTheInboxOnly(t *testing.T) {
	queue := &fakeQueueStore{}
	e := NewEnqueuer(&fakePrefsStore{}, queue, DailyAt{Hour: 13})
	defer e.Close()

	recipients := make([]string, 0, maxFanout+5)
	for i := range maxFanout + 5 {
		recipients = append(recipients, fmt.Sprintf("r%03d@b.io", i))
	}
	sent := e.NotifyFanout(context.Background(), recipients, CategoryComment, Payload{Actor: "a@b.io"})

	if len(sent) != len(recipients) {
		t.Fatalf("every recipient must reach the Inbox: %d of %d", len(sent), len(recipients))
	}
	emailed := 0
	for _, n := range queue.enqueuedCopy() {
		if n.Status == StatusPending {
			emailed++
		}
	}
	if emailed != maxFanout {
		t.Fatalf("emailed %d, want the cap %d", emailed, maxFanout)
	}
}

func TestNotifyFanout_OptedOutRecipientsReachTheInbox(t *testing.T) {
	queue := &fakeQueueStore{}
	e := NewEnqueuer(&fakePrefsStore{prefs: map[string]Prefs{
		"a@b.io": allPrefs(ModeOff),
		"c@b.io": prefsOff(CategoryComment),
	}}, queue, DailyAt{Hour: 13})
	defer e.Close()

	sent := e.NotifyFanout(context.Background(), []string{"a@b.io", "c@b.io"}, CategoryComment, Payload{Kind: KindComment, Actor: "x@b.io"})
	if len(sent) != 2 {
		t.Fatalf("both reach the Inbox: %+v", sent)
	}
	for _, n := range queue.enqueuedCopy() {
		if n.Status != StatusInbox {
			t.Errorf("%s: %q, want an Inbox row that is never sent", n.Recipient, n.Status)
		}
	}
}

func TestNotifyFanout_NilAndEmpty(_ *testing.T) {
	var nilEnqueuer *Enqueuer
	nilEnqueuer.NotifyFanout(context.Background(), []string{"a@b.io"}, CategoryComment, Payload{})

	e := NewEnqueuer(&fakePrefsStore{}, &fakeQueueStore{}, DailyAt{Hour: 13})
	defer e.Close()
	e.NotifyFanout(context.Background(), nil, CategoryComment, Payload{})
}

// TestEnqueuer_Notify_ScriptRunIsItsOwnCategory: muting shares, feedback and
// mentions must not silence the news that a scheduled script has stopped
// producing (#1286).
func TestEnqueuer_Notify_ScriptRunIsItsOwnCategory(t *testing.T) {
	queue := &fakeQueueStore{}
	e := NewEnqueuer(&fakePrefsStore{prefs: map[string]Prefs{
		"jane@b.io": prefsOff(CategoryShare, CategoryComment, CategoryMention),
	}}, queue, DailyAt{Hour: 13})
	defer e.Close()

	queued, err := e.Notify(context.Background(), "jane@b.io", CategoryScriptRun,
		Payload{Kind: KindScriptRun, ItemID: "dpx_1", ItemTitle: "daily-sales", Message: "boom"})
	if err != nil {
		t.Fatalf("Notify: %v", err)
	}
	if !queued {
		t.Fatal("a failed scheduled run must reach the people accountable for it")
	}
	rows := queue.enqueuedCopy()
	if len(rows) != 1 || rows[0].Payload.ItemID != "dpx_1" || rows[0].Status != StatusPending {
		t.Fatalf("the run reference did not survive the enqueue: %+v", rows)
	}
}

// allPrefs is a person's preferences with every category set to mode.
func allPrefs(mode string) Prefs {
	return Prefs{Categories: AllCategories(mode).Categories}
}

// prefsOff is a person's preferences with the named categories off and the
// rest immediate.
func prefsOff(categories ...string) Prefs {
	p := allPrefs(ModeImmediate)
	for _, c := range categories {
		p.Categories[c] = ModeOff
	}
	return p
}

// TestEnqueuer_NotifyEither (#2906): a row is emailed when the recipient
// wants either category emailed, and reaches the Inbox only when they want
// neither.
func TestEnqueuer_NotifyEither(t *testing.T) {
	cases := []struct {
		name  string
		prefs Prefs
		want  string
	}{
		{"mention on", prefsOff(CategoryComment), StatusPending},
		{"mention off, comment on", prefsOff(CategoryMention), StatusPending},
		{"both off", prefsOff(CategoryMention, CategoryComment), StatusInbox},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q := &fakeQueueStore{}
			e := NewEnqueuer(&fakePrefsStore{prefs: map[string]Prefs{"bob@example.com": tc.prefs}}, q, DailyAt{Hour: 13})
			defer e.Close()
			queued, err := e.NotifyEither(context.Background(), "bob@example.com", CategoryMention, CategoryComment,
				Payload{Kind: KindMention, Actor: "alice@example.com"})
			if err != nil || !queued || len(q.enqueued) != 1 {
				t.Fatalf("queued %v err %v rows %d", queued, err, len(q.enqueued))
			}
			if q.enqueued[0].Status != tc.want || q.enqueued[0].Category != CategoryMention {
				t.Errorf("row = %s %s; want %s filed as a mention", q.enqueued[0].Category, q.enqueued[0].Status, tc.want)
			}
		})
	}
	var nilEnq *Enqueuer
	if queued, err := nilEnq.NotifyEither(context.Background(), "bob@example.com", CategoryMention, CategoryComment, Payload{}); queued || err != nil {
		t.Errorf("nil Enqueuer = %v, %v", queued, err)
	}
}

// TestNotifyFanoutAt_HoldsEveryRowUntilItIsVisible: a status change's notice
// waits out its undo window for every recipient, in the Inbox and in email
// (#2908).
func TestNotifyFanoutAt_HoldsEveryRowUntilItIsVisible(t *testing.T) {
	queue := &fakeQueueStore{}
	e := NewEnqueuer(&fakePrefsStore{}, queue, DailyAt{Hour: 13})
	defer e.Close()
	at := time.Now().Add(10 * time.Minute).UTC()

	sent := e.NotifyFanoutAt(context.Background(), []string{"r1@b.io", "r2@b.io"}, CategoryComment, Payload{Actor: "a@b.io"}, at)

	if len(sent) != 2 {
		t.Fatalf("queued %v", sent)
	}
	for _, n := range queue.enqueuedCopy() {
		if !n.VisibleAt.Equal(at) || n.ScheduledFor.Before(at) {
			t.Errorf("%s: visible %s, scheduled %s, want neither before %s", n.Recipient, n.VisibleAt, n.ScheduledFor, at)
		}
	}
	if got := (*Enqueuer)(nil).NotifyFanoutAt(context.Background(), []string{"r1@b.io"}, CategoryComment, Payload{}, at); got != nil {
		t.Errorf("a nil enqueuer queued %v", got)
	}
}

// TestSetGuard: every enqueuer's person rows carry the link the guard
// answers for them (#2907), those of an enqueuer built before the guard was
// installed included; a row the guard says not to tell is not written; and
// removing the guard changes nothing after.
func TestSetGuard(t *testing.T) {
	queue, other := &fakeQueueStore{}, &fakeQueueStore{}
	e := NewEnqueuer(&fakePrefsStore{}, queue, DailyAt{Hour: 13})
	built := NewEnqueuer(&fakePrefsStore{}, other, DailyAt{Hour: 13})
	SetGuard(func(_ context.Context, recipient string, p Payload) (string, bool) {
		if IsThreadKind(p.Kind) {
			return "", false
		}
		if p.Link == "" {
			return "", true
		}
		return p.Link + "?for=" + recipient, true
	})
	t.Cleanup(func() { SetGuard(nil) })
	ctx := context.Background()
	notify := func(e *Enqueuer, recipient string, p Payload) bool {
		t.Helper()
		queued, err := e.Notify(ctx, recipient, CategoryShare, p)
		if err != nil {
			t.Fatal(err)
		}
		return queued
	}
	notify(e, "dana@example.com", Payload{Kind: KindAsset, Actor: "lee@example.com", Link: "https://p/a"})
	notify(e, "dana@example.com", Payload{Kind: KindAsset, Actor: "lee@example.com"})
	if notify(e, "dana@example.com", Payload{Kind: KindComment, Actor: "lee@example.com", Link: "https://p/t"}) {
		t.Error("a row the guard said not to tell was reported queued")
	}
	notify(built, "sam@example.com", Payload{Kind: KindScriptRun, Actor: "script:x", Link: "https://p/run"})
	SetGuard(nil)
	notify(e, "dana@example.com", Payload{Kind: KindAsset, Actor: "lee@example.com", Link: "https://p/b"})
	got := queue.enqueuedCopy()
	want := []string{"https://p/a?for=dana@example.com", "", "https://p/b"}
	if len(got) != len(want) {
		t.Fatalf("%d rows, want %d", len(got), len(want))
	}
	for i, n := range got {
		if n.Payload.Link != want[i] {
			t.Errorf("row %d link = %q, want %q", i, n.Payload.Link, want[i])
		}
	}
	if rows := other.enqueuedCopy(); len(rows) != 1 || rows[0].Payload.Link != "https://p/run?for=sam@example.com" {
		t.Errorf("the enqueuer built before the guard wrote %v, want the guarded link", rows)
	}
}

// TestThreadKinds: the thread kinds are the kinds about a feedback thread,
// and the list handed out is a copy.
func TestThreadKinds(t *testing.T) {
	for _, k := range []string{KindComment, KindFeedback, KindMention, KindThreadStatus, KindValidationRequest, KindFeedbackReceived} {
		if !IsThreadKind(k) {
			t.Errorf("%s is about a thread", k)
		}
	}
	for _, k := range []string{KindAsset, KindAccessRequest, KindApprovalRequest, KindScriptRun, ""} {
		if IsThreadKind(k) {
			t.Errorf("%q is not about a thread", k)
		}
	}
	kinds := ThreadKinds()
	kinds[0] = "changed"
	if !IsThreadKind(KindComment) {
		t.Error("changing the returned list changed the thread kinds")
	}
}
