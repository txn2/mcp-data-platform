package notifydelivery

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// defaultPrefs implements notification.PrefsStore returning defaults.
type defaultPrefs struct{}

func (defaultPrefs) Get(_ context.Context, email string) (notification.Prefs, error) {
	return notification.DefaultPrefs(email), nil
}

func (defaultPrefs) Set(_ context.Context, email string, _ notification.PrefsUpdate) (notification.Prefs, error) {
	return notification.DefaultPrefs(email), nil
}

// recordQueue implements notification.QueueStore recording enqueues.
type recordQueue struct {
	mu   sync.Mutex
	rows []notification.Notification
}

func (q *recordQueue) Enqueue(_ context.Context, n notification.Notification) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.rows = append(q.rows, n)
	return nil
}

func (*recordQueue) ClaimImmediate(context.Context, time.Duration, notification.TransportFilter) (*notification.Notification, error) {
	return nil, notification.ErrNoWork
}

func (*recordQueue) ClaimDigest(context.Context, time.Duration, notification.TransportFilter) ([]notification.Notification, error) {
	return nil, notification.ErrNoWork
}

func (*recordQueue) MarkSent(context.Context, []int64) error                     { return nil }
func (*recordQueue) Retry(context.Context, []int64, string, time.Duration) error { return nil }
func (*recordQueue) Fail(context.Context, []int64, string) error                 { return nil }
func (*recordQueue) PurgeOld(context.Context, notification.Retention) (int64, error) {
	return 0, nil
}

// EnqueueChannel writes the send's rows through Enqueue; this fake applies no
// gate.
func (q *recordQueue) EnqueueChannel(ctx context.Context, rows []notification.Notification, _ notification.ChannelGate) (notification.ChannelOutcome, error) {
	for _, n := range rows {
		if err := q.Enqueue(ctx, n); err != nil {
			return notification.ChannelOutcome{}, err
		}
	}
	return notification.ChannelOutcome{}, nil
}

func (*recordQueue) PurgeChannelKeys(context.Context, time.Duration) (int64, error) { return 0, nil }

func (q *recordQueue) snapshot() []notification.Notification {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]notification.Notification(nil), q.rows...)
}

// Store fakes embed the interface for method-set completeness and override
// only the getters the bridge calls.
type fakeAssets struct {
	portal.AssetStore
	asset *portal.Asset
	err   error
}

func (f *fakeAssets) Get(context.Context, string) (*portal.Asset, error) { return f.asset, f.err }

type fakeCollections struct {
	portal.CollectionStore
	coll *portal.Collection
	err  error
}

func (f *fakeCollections) Get(context.Context, string) (*portal.Collection, error) {
	return f.coll, f.err
}

type fakePrompts struct {
	portal.PromptStore
	prompt *prompt.Prompt
	err    error
}

func (f *fakePrompts) GetByID(context.Context, string) (*prompt.Prompt, error) {
	return f.prompt, f.err
}

type fakePages struct {
	knowledgepage.Store
	page *knowledgepage.Page
	err  error
}

func (f *fakePages) Get(context.Context, string) (*knowledgepage.Page, error) {
	return f.page, f.err
}

func bridgeUnderTest(t *testing.T, stores PortalStores, baseURL string) (*PortalNotifier, *recordQueue) {
	t.Helper()
	return bridgeWithPrefs(t, stores, baseURL, defaultPrefs{})
}

// bridgeWithPrefs is bridgeUnderTest over a chosen preference store, for the
// cases where what a recipient has muted decides the outcome.
func bridgeWithPrefs(t *testing.T, stores PortalStores, baseURL string, prefs notification.PrefsStore) (*PortalNotifier, *recordQueue) {
	t.Helper()
	queue := &recordQueue{}
	enq := notification.NewEnqueuer(prefs, queue, notification.DailyAt{Hour: 13})
	t.Cleanup(enq.Close)
	return NewPortalNotifier(enq, stores, baseURL), queue
}

// mentionsOffPrefs mutes the mention category and leaves every other default.
type mentionsOffPrefs struct{ defaultPrefs }

func (mentionsOffPrefs) Get(_ context.Context, email string) (notification.Prefs, error) {
	p := notification.DefaultPrefs(email)
	p.Categories[notification.CategoryMention] = notification.ModeOff
	return p, nil
}

// bothOffPrefs mutes mention and comment email and leaves every other default.
type bothOffPrefs struct{ defaultPrefs }

func (bothOffPrefs) Get(_ context.Context, email string) (notification.Prefs, error) {
	p := notification.DefaultPrefs(email)
	p.Categories[notification.CategoryMention] = notification.ModeOff
	p.Categories[notification.CategoryComment] = notification.ModeOff
	return p, nil
}

func TestNotifyShare_TokenViewerLink(t *testing.T) {
	n, queue := bridgeUnderTest(t, PortalStores{}, "https://x.io")

	n.NotifyShare(context.Background(),
		&portal.Share{Token: "tok", CreatedBy: "o@b.io", SharedWithEmail: "r@b.io"},
		portal.ShareEvent{Kind: "asset", ItemID: "a1", ItemTitle: "Report"})

	rows := queue.snapshot()
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	if rows[0].Payload.Link != "https://x.io/portal/view/tok" {
		t.Errorf("link = %q", rows[0].Payload.Link)
	}
	if rows[0].Recipient != "r@b.io" || rows[0].Payload.ItemTitle != "Report" {
		t.Errorf("unexpected row: %+v", rows[0])
	}
}

func TestNotifyShare_PromptLinksToPromptPage(t *testing.T) {
	n, queue := bridgeUnderTest(t, PortalStores{}, "https://x.io")

	n.NotifyShare(context.Background(),
		&portal.Share{Token: "tok", CreatedBy: "o@b.io", SharedWithEmail: "r@b.io"},
		portal.ShareEvent{Kind: "prompt", ItemID: "pr1", ItemTitle: "Daily Report"})

	rows := queue.snapshot()
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	if rows[0].Payload.Link != "https://x.io/portal/prompts/pr1" {
		t.Errorf("prompt link = %q", rows[0].Payload.Link)
	}
}

// A shared file links to its page in the portal, which reads the share
// (#2258).
func TestNotifyShare_ResourceLinksToResourcePage(t *testing.T) {
	n, queue := bridgeUnderTest(t, PortalStores{}, "https://x.io")
	n.NotifyShare(context.Background(),
		&portal.Share{Token: "tok", CreatedBy: "o@b.io", SharedWithEmail: "r@b.io"},
		portal.ShareEvent{Kind: "resource", ItemID: "res1", ItemTitle: "extract.csv"})
	rows := queue.snapshot()
	if len(rows) != 1 || rows[0].Payload.Link != "https://x.io/portal/resources/res1" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestNotifyShare_TokenOnlyShareQueuesNothing(t *testing.T) {
	n, queue := bridgeUnderTest(t, PortalStores{}, "https://x.io")

	n.NotifyShare(context.Background(),
		&portal.Share{Token: "tok", CreatedBy: "o@b.io"}, portal.ShareEvent{Kind: "asset", ItemID: "a1", ItemTitle: "Report"})

	if len(queue.snapshot()) != 0 {
		t.Error("share without a recipient email must queue nothing")
	}
}

func TestNotifyShare_DefaultNoticeSuppressed(t *testing.T) {
	n, queue := bridgeUnderTest(t, PortalStores{}, "https://x.io")

	n.NotifyShare(context.Background(), &portal.Share{
		Token: "t1", CreatedBy: "o@b.io", SharedWithEmail: "r@b.io",
		NoticeText: portal.DefaultNoticeText,
	}, portal.ShareEvent{Kind: "asset", ItemID: "a1", ItemTitle: "Report"})
	n.NotifyShare(context.Background(), &portal.Share{
		Token: "t2", CreatedBy: "o@b.io", SharedWithEmail: "r2@b.io",
		NoticeText: "Please review by Friday",
	}, portal.ShareEvent{Kind: "asset", ItemID: "a1", ItemTitle: "Report"})

	rows := queue.snapshot()
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	if rows[0].Payload.Message != "" {
		t.Errorf("default notice must not render as a personal message: %q", rows[0].Payload.Message)
	}
	if rows[1].Payload.Message != "Please review by Friday" {
		t.Errorf("custom notice must pass through: %q", rows[1].Payload.Message)
	}
}

func TestNotifyShare_SharerNoteWinsOverNotice(t *testing.T) {
	n, queue := bridgeUnderTest(t, PortalStores{}, "https://x.io")

	n.NotifyShare(context.Background(), &portal.Share{
		Token: "t1", CreatedBy: "o@b.io", SharedWithEmail: "r@b.io",
		NoticeText: "Please review by Friday",
	}, portal.ShareEvent{
		Kind: "asset", ItemID: "a1", ItemTitle: "Report",
		Message: "Here is the Q3 breakdown you asked about",
	})

	rows := queue.snapshot()
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	if rows[0].Payload.Message != "Here is the Q3 breakdown you asked about" {
		t.Errorf("the sharer's own note must be the quoted message: %q", rows[0].Payload.Message)
	}
}

func TestNotifyThreadEvent_AssetOwnerNotified(t *testing.T) {
	stores := PortalStores{Assets: &fakeAssets{
		asset: &portal.Asset{ID: "a1", Name: "Report", OwnerEmail: "owner@b.io"},
	}}
	n, queue := bridgeUnderTest(t, stores, "https://x.io")

	thread := &portal.Thread{ID: "th1", Kind: portal.ThreadKindComment, AssetID: "a1", AuthorEmail: "author@b.io"}
	n.NotifyThreadEvent(context.Background(), thread, "commenter@b.io", "Nice work", nil)

	rows := queue.snapshot()
	if len(rows) != 2 {
		t.Fatalf("expected owner + thread author, got %d rows", len(rows))
	}
	recipients := map[string]bool{}
	for _, r := range rows {
		recipients[r.Recipient] = true
		if r.Category != notification.CategoryComment || r.Payload.Kind != notification.KindComment {
			t.Errorf("category/kind wrong: %+v", r)
		}
		// The link opens the thread on its item (#2906).
		if r.Payload.Link != "https://x.io/portal/assets/a1#thread-th1" || r.Payload.ItemTitle != "Report" {
			t.Errorf("target wrong: %+v", r.Payload)
		}
	}
	if !recipients["owner@b.io"] || !recipients["author@b.io"] {
		t.Errorf("recipients = %v", recipients)
	}
}

func TestNotifyThreadEvent_FeedbackKind(t *testing.T) {
	stores := PortalStores{Assets: &fakeAssets{
		asset: &portal.Asset{ID: "a1", Name: "R", OwnerEmail: "owner@b.io"},
	}}
	n, queue := bridgeUnderTest(t, stores, "")

	thread := &portal.Thread{ID: "th1", Kind: portal.ThreadKindRating, AssetID: "a1", AuthorEmail: "owner@b.io"}
	n.NotifyThreadEvent(context.Background(), thread, "rater@b.io", "4 stars", nil)

	rows := queue.snapshot()
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	if rows[0].Payload.Kind != notification.KindFeedback {
		t.Errorf("kind = %q; want feedback", rows[0].Payload.Kind)
	}
}

func TestNotifyThreadEvent_CollectionOwnerNotified(t *testing.T) {
	stores := PortalStores{Collections: &fakeCollections{
		coll: &portal.Collection{ID: "c1", Name: "Q3 Pack", OwnerEmail: "owner@b.io"},
	}}
	n, queue := bridgeUnderTest(t, stores, "https://x.io")

	thread := &portal.Thread{ID: "th1", Kind: portal.ThreadKindComment, CollectionID: "c1", AuthorEmail: "owner@b.io"}
	n.NotifyThreadEvent(context.Background(), thread, "commenter@b.io", "hi", nil)

	rows := queue.snapshot()
	if len(rows) != 1 || rows[0].Payload.Link != "https://x.io/portal/collections/c1#thread-th1" {
		t.Fatalf("unexpected rows: %+v", rows)
	}
}

func TestNotifyThreadEvent_PromptOwnerNotified(t *testing.T) {
	stores := PortalStores{Prompts: &fakePrompts{
		prompt: &prompt.Prompt{ID: "p1", DisplayName: "Daily", OwnerEmail: "owner@b.io"},
	}}
	n, queue := bridgeUnderTest(t, stores, "https://x.io")

	thread := &portal.Thread{ID: "th1", Kind: portal.ThreadKindComment, PromptID: "p1", AuthorEmail: "owner@b.io"}
	n.NotifyThreadEvent(context.Background(), thread, "commenter@b.io", "hi", nil)

	rows := queue.snapshot()
	if len(rows) != 1 || rows[0].Payload.Link != "https://x.io/portal/prompts/p1#thread-th1" {
		t.Fatalf("unexpected rows: %+v", rows)
	}
}

func TestNotifyThreadEvent_KnowledgePageOwnerNotified(t *testing.T) {
	stores := PortalStores{KnowledgePages: &fakePages{
		page: &knowledgepage.Page{ID: "kp1", Title: "Fiscal Calendar", CreatedEmail: "owner@b.io"},
	}}
	n, queue := bridgeUnderTest(t, stores, "https://x.io")

	thread := &portal.Thread{ID: "th1", Kind: portal.ThreadKindComment, KnowledgePageID: "kp1", AuthorEmail: "owner@b.io"}
	n.NotifyThreadEvent(context.Background(), thread, "commenter@b.io", "clarify Q3", nil)

	rows := queue.snapshot()
	if len(rows) != 1 {
		t.Fatalf("expected the page owner to be notified, got %d rows", len(rows))
	}
	if rows[0].Recipient != "owner@b.io" || rows[0].Payload.ItemTitle != "Fiscal Calendar" {
		t.Errorf("unexpected row: %+v", rows[0])
	}
	if rows[0].Payload.Link != "https://x.io/portal/knowledge/pages/kp1#thread-th1" {
		t.Errorf("link = %q", rows[0].Payload.Link)
	}
}

func TestNotifyThreadEvent_UnresolvableTargets(t *testing.T) {
	storeErr := context.DeadlineExceeded
	stores := PortalStores{
		Assets:      &fakeAssets{err: storeErr},
		Collections: &fakeCollections{err: storeErr},
		Prompts:     &fakePrompts{}, // GetByID returns nil, nil
		// KnowledgePages nil: the branch must not panic.
	}
	tests := []struct {
		name   string
		thread *portal.Thread
	}{
		{name: "asset store error", thread: &portal.Thread{AssetID: "a1"}},
		{name: "collection store error", thread: &portal.Thread{CollectionID: "c1"}},
		{name: "prompt missing", thread: &portal.Thread{PromptID: "p1"}},
		{name: "knowledge page store nil", thread: &portal.Thread{KnowledgePageID: "kp1"}},
		{name: "standalone", thread: &portal.Thread{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			n, queue := bridgeUnderTest(t, stores, "https://x.io")
			tc.thread.Kind = portal.ThreadKindComment
			tc.thread.Title = "fallback"
			tc.thread.AuthorEmail = "author@b.io"
			n.NotifyThreadEvent(context.Background(), tc.thread, "commenter@b.io", "hi", nil)

			rows := queue.snapshot()
			if len(rows) != 1 {
				t.Fatalf("thread author must still be notified, got %d rows", len(rows))
			}
			if rows[0].Payload.ItemTitle != "fallback" || rows[0].Payload.Link != "" {
				t.Errorf("unresolvable target must fall back: %+v", rows[0].Payload)
			}
		})
	}
}

func TestHandlePortalNotifier_NilHandle(t *testing.T) {
	var h *Handle
	if h.PortalNotifier(PortalStores{}, "") != nil {
		t.Error("nil handle must yield nil notifier")
	}
}

func TestHandlePortalNotifier_LiveHandle(t *testing.T) {
	h := newTestHandle(t, nil)
	if h.PortalNotifier(PortalStores{}, "https://x.io") == nil {
		t.Error("live handle must yield a notifier")
	}
}

// fakeGrantees answers the "who is this shared with" lookup.
type fakeGrantees struct {
	emails []string
	err    error
	gotID  string
}

func (f *fakeGrantees) Grantees(_ context.Context, _, targetID string) ([]string, error) {
	f.gotID = targetID
	return f.emails, f.err
}

// A comment must reach the people the item is shared with, not just its owner
// and the thread author: that gap is why sharing an asset and commenting on it
// notified nobody (#627).
func TestNotifyThreadEvent_ShareRecipientsNotified(t *testing.T) {
	grants := &fakeGrantees{emails: []string{"owner@b.io", "teammate@b.io"}}
	stores := PortalStores{
		Assets:   &fakeAssets{asset: &portal.Asset{ID: "a1", Name: "Report", OwnerEmail: "owner@b.io"}},
		Grantees: grants,
	}
	n, queue := bridgeUnderTest(t, stores, "https://x.io")

	thread := &portal.Thread{ID: "th1", Kind: portal.ThreadKindComment, AssetID: "a1", AuthorEmail: "owner@b.io"}
	n.NotifyThreadEvent(context.Background(), thread, "owner@b.io", "Take a look", nil)

	if grants.gotID != "a1" {
		t.Errorf("grantee lookup ran against %q, want the thread's asset", grants.gotID)
	}
	rows := queue.snapshot()
	if len(rows) != 1 || rows[0].Recipient != "teammate@b.io" {
		t.Fatalf("expected the share recipient to be notified, got %+v", rows)
	}
	if rows[0].Category != notification.CategoryComment {
		t.Errorf("category wrong: %+v", rows[0])
	}
}

func TestNotifyThreadEvent_MentionedGetTheirOwnCategoryAndNoDuplicate(t *testing.T) {
	stores := PortalStores{
		Assets:   &fakeAssets{asset: &portal.Asset{ID: "a1", Name: "Report", OwnerEmail: "owner@b.io"}},
		Grantees: &fakeGrantees{emails: []string{"owner@b.io", "named@b.io", "bystander@b.io"}},
	}
	n, queue := bridgeUnderTest(t, stores, "https://x.io")

	thread := &portal.Thread{ID: "th1", Kind: portal.ThreadKindComment, AssetID: "a1", AuthorEmail: "author@b.io"}
	n.NotifyThreadEvent(context.Background(), thread, "commenter@b.io", "@named(b.io) thoughts?",
		[]string{"named@b.io"})

	byRecipient := map[string]notification.Notification{}
	for _, r := range queue.snapshot() {
		if prev, dup := byRecipient[r.Recipient]; dup {
			t.Fatalf("%s notified twice: %+v and %+v", r.Recipient, prev, r)
		}
		byRecipient[r.Recipient] = r
	}
	named, ok := byRecipient["named@b.io"]
	if !ok {
		t.Fatal("the mentioned person was not notified")
	}
	if named.Category != notification.CategoryMention || named.Payload.Kind != notification.KindMention {
		t.Errorf("mention must use its own category and kind: %+v", named)
	}
	for _, other := range []string{"owner@b.io", "author@b.io", "bystander@b.io"} {
		if got, ok := byRecipient[other]; !ok {
			t.Errorf("%s was not notified", other)
		} else if got.Category != notification.CategoryComment {
			t.Errorf("%s must get the plain comment notification: %+v", other, got)
		}
	}
}

// Mentions are enqueued before the general fan-out, so when a comment on a
// widely-shared item exhausts the actor's rate limit, the people addressed by
// name are the ones that get through.
func TestNotifyThreadEvent_MentionsQueuedFirst(t *testing.T) {
	stores := PortalStores{
		Assets:   &fakeAssets{asset: &portal.Asset{ID: "a1", Name: "Report", OwnerEmail: "owner@b.io"}},
		Grantees: &fakeGrantees{emails: []string{"owner@b.io", "named@b.io"}},
	}
	n, queue := bridgeUnderTest(t, stores, "https://x.io")

	thread := &portal.Thread{ID: "th1", Kind: portal.ThreadKindComment, AssetID: "a1", AuthorEmail: "author@b.io"}
	n.NotifyThreadEvent(context.Background(), thread, "commenter@b.io", "@named(b.io) ping", []string{"named@b.io"})

	rows := queue.snapshot()
	if len(rows) == 0 || rows[0].Recipient != "named@b.io" {
		t.Fatalf("mention must be enqueued first, got %+v", rows)
	}
}

func TestNotifyThreadEvent_MentionOfTheActorIsDropped(t *testing.T) {
	stores := PortalStores{Assets: &fakeAssets{asset: &portal.Asset{ID: "a1", Name: "Report"}}}
	n, queue := bridgeUnderTest(t, stores, "https://x.io")

	thread := &portal.Thread{ID: "th1", Kind: portal.ThreadKindComment, AssetID: "a1", AuthorEmail: "me@b.io"}
	n.NotifyThreadEvent(context.Background(), thread, "me@b.io", "@me(b.io) note to self", []string{"me@b.io"})

	if rows := queue.snapshot(); len(rows) != 0 {
		t.Fatalf("mentioning yourself must notify nobody, got %+v", rows)
	}
}

// A grantee lookup failure must not silence the notification entirely: the
// owner and thread author still hear about the comment.
func TestNotifyThreadEvent_GranteeLookupFailureKeepsOwnerNotified(t *testing.T) {
	stores := PortalStores{
		Assets:   &fakeAssets{asset: &portal.Asset{ID: "a1", Name: "Report", OwnerEmail: "owner@b.io"}},
		Grantees: &fakeGrantees{err: errors.New("database down")},
	}
	n, queue := bridgeUnderTest(t, stores, "https://x.io")

	thread := &portal.Thread{ID: "th1", Kind: portal.ThreadKindComment, AssetID: "a1", AuthorEmail: "author@b.io"}
	n.NotifyThreadEvent(context.Background(), thread, "commenter@b.io", "hi", nil)

	if rows := queue.snapshot(); len(rows) != 2 {
		t.Fatalf("expected owner + author despite the lookup failure, got %+v", rows)
	}
}

func TestExcluding(t *testing.T) {
	got := excluding([]string{"A@b.io", "c@b.io"}, []string{"a@b.io"})
	if len(got) != 1 || got[0] != "c@b.io" {
		t.Fatalf("excluding must drop case-insensitively: %+v", got)
	}
	if got := excluding([]string{"a@b.io"}, nil); len(got) != 1 {
		t.Fatalf("no exclusions must leave the list alone: %+v", got)
	}
}

// Muting mention email must not cost someone the comment email they would
// have had without being named; the message is still one Inbox row for them,
// the mention (#2906).
func TestNotifyThreadEvent_MutedMentionStillGetsTheCommentEmail(t *testing.T) {
	stores := PortalStores{
		Assets:   &fakeAssets{asset: &portal.Asset{ID: "a1", Name: "Report", OwnerEmail: "owner@b.io"}},
		Grantees: &fakeGrantees{emails: []string{"owner@b.io"}},
	}
	n, queue := bridgeWithPrefs(t, stores, "https://x.io", mentionsOffPrefs{})

	thread := &portal.Thread{ID: "th1", Kind: portal.ThreadKindComment, AssetID: "a1", AuthorEmail: "author@b.io"}
	n.NotifyThreadEvent(context.Background(), thread, "commenter@b.io", "@owner(b.io) look", []string{"owner@b.io"})

	rows := queue.snapshot()
	if len(rows) != 2 {
		t.Fatalf("expected one row each for the owner and the thread author, got %+v", rows)
	}
	for _, r := range rows {
		switch r.Recipient {
		case "owner@b.io":
			if r.Payload.Kind != notification.KindMention || r.Status != notification.StatusPending {
				t.Errorf("owner row = kind %q status %q; want the mention, emailed as the comment would be", r.Payload.Kind, r.Status)
			}
		case "author@b.io":
			if r.Category != notification.CategoryComment {
				t.Errorf("author row = %+v; want the comment", r)
			}
		}
	}
}

// TestNotifyThreadEvent_MutedMentionAndCommentReachTheInboxOnly: a person who
// turned both off is emailed neither, and still has the mention in their
// Inbox (#2906); a mention of someone the comment does not reach is emailed
// by the Mention choice alone.
func TestNotifyThreadEvent_MutedMentionAndCommentReachTheInboxOnly(t *testing.T) {
	stores := PortalStores{
		Assets:   &fakeAssets{asset: &portal.Asset{ID: "a1", Name: "Report", OwnerEmail: "owner@b.io"}},
		Grantees: &fakeGrantees{emails: []string{"owner@b.io"}},
	}
	n, queue := bridgeWithPrefs(t, stores, "https://x.io", bothOffPrefs{})
	thread := &portal.Thread{ID: "th1", Kind: portal.ThreadKindComment, AssetID: "a1", AuthorEmail: "author@b.io"}
	n.NotifyThreadEvent(context.Background(), thread, "commenter@b.io", "@owner(b.io) look", []string{"owner@b.io"})
	for _, r := range queue.snapshot() {
		if r.Status != notification.StatusInbox {
			t.Errorf("%s row = %q; want the Inbox only", r.Recipient, r.Status)
		}
	}

	n, queue = bridgeWithPrefs(t, stores, "https://x.io", mentionsOffPrefs{})
	n.NotifyThreadEvent(context.Background(), thread, "commenter@b.io", "@stranger(b.io) look", []string{"stranger@b.io"})
	for _, r := range queue.snapshot() {
		if r.Recipient == "stranger@b.io" && r.Status != notification.StatusInbox {
			t.Errorf("a mention of someone the comment does not reach was emailed against their Mention choice: %q", r.Status)
		}
	}
}

// The size of a target's share list is a property of the item, not a choice
// the author made, so fanning out to it must not spend the budget that bounds
// the addresses the author does choose.
func TestNotifyThreadEvent_FanoutDoesNotExhaustTheActorBudget(t *testing.T) {
	many := make([]string, 0, 40)
	for i := range 40 {
		many = append(many, fmt.Sprintf("teammate%02d@b.io", i))
	}
	stores := PortalStores{
		Assets:   &fakeAssets{asset: &portal.Asset{ID: "a1", Name: "Report", OwnerEmail: "owner@b.io"}},
		Grantees: &fakeGrantees{emails: many},
	}
	n, queue := bridgeUnderTest(t, stores, "https://x.io")

	thread := &portal.Thread{ID: "th1", Kind: portal.ThreadKindComment, AssetID: "a1", AuthorEmail: "author@b.io"}
	n.NotifyThreadEvent(context.Background(), thread, "commenter@b.io", "heads up", nil)
	if got := len(queue.snapshot()); got != len(many)+2 {
		t.Fatalf("every grantee, the owner, and the author must be notified: got %d of %d", got, len(many)+2)
	}

	// The same actor's next share still goes out: the fan-out cost one token,
	// not one per recipient.
	n.NotifyShare(context.Background(),
		&portal.Share{Token: "tok", CreatedBy: "commenter@b.io", SharedWithEmail: "later@b.io"},
		portal.ShareEvent{Kind: notification.KindAsset, ItemID: "a2", ItemTitle: "Another"})

	var shared bool
	for _, r := range queue.snapshot() {
		if r.Recipient == "later@b.io" && r.Category == notification.CategoryShare {
			shared = true
		}
	}
	if !shared {
		t.Fatal("the share notification was dropped: the comment fan-out spent the actor's rate limit")
	}
}

// Commenting on an item you own must notify you of nothing, whatever address
// shape the target's owner row happens to hold. Comparing the raw strings let
// "Display Name <addr>" survive the actor exclusion and mail the author their
// own comment (#1100).
func TestNotifyThreadEvent_OwnerInDisplayFormIsStillTheActor(t *testing.T) {
	stores := PortalStores{
		Assets: &fakeAssets{asset: &portal.Asset{
			ID: "a1", Name: "Report", OwnerEmail: "Owner Person <owner@b.io>",
		}},
		Grantees: &fakeGrantees{emails: []string{"Owner Person <OWNER@b.io>", "teammate@b.io"}},
	}
	n, queue := bridgeUnderTest(t, stores, "https://x.io")

	thread := &portal.Thread{
		ID: "th1", Kind: portal.ThreadKindComment, AssetID: "a1",
		AuthorEmail: "Owner Person <owner@b.io>",
	}
	n.NotifyThreadEvent(context.Background(), thread, "owner@b.io", "note to self", nil)

	rows := queue.snapshot()
	if len(rows) != 1 {
		t.Fatalf("expected only the other grantee to be notified, got %+v", rows)
	}
	if rows[0].Recipient != "teammate@b.io" {
		t.Errorf("Recipient = %q; the author must not be notified of their own comment", rows[0].Recipient)
	}
}

// Naming yourself in your own comment queues nothing: not the mention, and
// not the comment notification the fan-out would otherwise owe the owner.
func TestNotifyThreadEvent_SelfMentionInDisplayFormQueuesNothing(t *testing.T) {
	stores := PortalStores{
		Assets: &fakeAssets{asset: &portal.Asset{
			ID: "a1", Name: "Report", OwnerEmail: "Me Myself <me@b.io>",
		}},
		Grantees: &fakeGrantees{emails: []string{"Me Myself <me@b.io>"}},
	}
	n, queue := bridgeUnderTest(t, stores, "https://x.io")

	thread := &portal.Thread{
		ID: "th1", Kind: portal.ThreadKindComment, AssetID: "a1", AuthorEmail: "me@b.io",
	}
	n.NotifyThreadEvent(context.Background(), thread, "me@b.io", "@me(b.io) remember this",
		[]string{"Me Myself <me@b.io>"})

	if rows := queue.snapshot(); len(rows) != 0 {
		t.Fatalf("mentioning yourself on your own item must notify nobody, got %+v", rows)
	}
}

// An event whose author cannot be resolved is not provably someone else's, and
// the owner is always in the fan-out set, so the fan-out is dropped. Mentions
// still go out: the body named those addresses explicitly.
func TestNotifyThreadEvent_ActorlessEventSkipsFanoutKeepsMentions(t *testing.T) {
	stores := PortalStores{
		Assets:   &fakeAssets{asset: &portal.Asset{ID: "a1", Name: "Report", OwnerEmail: "owner@b.io"}},
		Grantees: &fakeGrantees{emails: []string{"owner@b.io", "teammate@b.io"}},
	}
	n, queue := bridgeUnderTest(t, stores, "https://x.io")

	thread := &portal.Thread{
		ID: "th1", Kind: portal.ThreadKindComment, AssetID: "a1", AuthorEmail: "author@b.io",
	}
	n.NotifyThreadEvent(context.Background(), thread, "  ", "@named(b.io) look", []string{"named@b.io"})

	rows := queue.snapshot()
	if len(rows) != 1 {
		t.Fatalf("expected only the explicit mention, got %+v", rows)
	}
	if rows[0].Recipient != "named@b.io" || rows[0].Category != notification.CategoryMention {
		t.Errorf("unexpected row: %+v", rows[0])
	}
}

// An internal thread emails no external account; a shared one does (#2227).
func TestNotifyThreadEvent_InternalThreadSkipsExternalAccounts(t *testing.T) {
	for vis, wantClient := range map[string]bool{"internal": false, threads.VisibilityShared: true} {
		stores := PortalStores{
			Assets:   &fakeAssets{asset: &portal.Asset{ID: "a1", Name: "Report", OwnerEmail: "owner@b.io"}},
			Grantees: &fakeGrantees{emails: []string{"client@x.org", "colleague@b.io"}},
			External: func(_ context.Context, email string) bool { return email == "client@x.org" },
		}
		n, queue := bridgeUnderTest(t, stores, "https://x.io")
		thread := &portal.Thread{ID: "th1", Kind: portal.ThreadKindComment, AssetID: "a1", AuthorEmail: "owner@b.io", Visibility: vis}
		n.NotifyThreadEvent(context.Background(), thread, "commenter@b.io", "internal note", nil)
		got := map[string]bool{}
		for _, r := range queue.snapshot() {
			got[r.Recipient] = true
		}
		if got["client@x.org"] != wantClient || !got["colleague@b.io"] {
			t.Errorf("%s thread recipients = %v", vis, got)
		}
	}
}

// A request for access reaches the owner with the link to their waiting
// requests; the answer reaches the requester with the link given (#2090).
func TestNotifyAccessRequestAndDecision(t *testing.T) {
	n, queue := bridgeUnderTest(t, PortalStores{}, "https://x.io")

	n.NotifyAccessRequest(context.Background(), AccessNotice{
		To: "owner@b.io", Actor: "reader@b.io", ItemTitle: "Report", ItemID: "a1", Message: "for the review",
		Link: "https://ignored.example",
	})
	n.NotifyAccessDecision(context.Background(), AccessNotice{
		To: "reader@b.io", Actor: "owner@b.io", ItemTitle: "Report", ItemID: "a1",
		Message: "Your request was approved as viewer.", Link: "https://x.io/portal/assets/a1",
	})

	rows := queue.snapshot()
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	req, dec := rows[0], rows[1]
	if req.Recipient != "owner@b.io" || req.Payload.Kind != notification.KindAccessRequest ||
		req.Payload.Actor != "reader@b.io" || req.Payload.Message != "for the review" ||
		req.Payload.Link != "https://x.io/portal/feedback#waiting" {
		t.Errorf("request row: %+v", req)
	}
	if dec.Recipient != "reader@b.io" || dec.Payload.Kind != notification.KindAccessDecision ||
		dec.Payload.Link != "https://x.io/portal/assets/a1" || dec.Payload.ItemTitle != "Report" {
		t.Errorf("decision row: %+v", dec)
	}
}

// #2494: each approver is told of a request once, and the requester of the
// decision; #2725: each email links to that request on the Approvals page.
func TestNotifyApprovalRequestAndDecision(t *testing.T) {
	n, queue := bridgeUnderTest(t, PortalStores{}, "https://x.io")
	n.NotifyApprovalRequest(context.Background(), []string{"a1@b.io", "a2@b.io"}, AccessNotice{
		Actor: "jane@b.io", ItemTitle: "version 2 of the form intake", ItemID: "apr_1", Message: "launch",
	})
	n.NotifyApprovalDecision(context.Background(), AccessNotice{
		To: "jane@b.io", Actor: "a1@b.io", ItemTitle: "version 2 of the form intake", ItemID: "apr_1", Message: "a1@b.io approved it.",
	})
	rows := queue.snapshot()
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	for i, to := range []string{"a1@b.io", "a2@b.io"} {
		if rows[i].Recipient != to || rows[i].Payload.Kind != notification.KindApprovalRequest || rows[i].Payload.Link != "https://x.io/portal/approvals/apr_1" {
			t.Errorf("request row %d: %+v", i, rows[i])
		}
	}
	if rows[2].Recipient != "jane@b.io" || rows[2].Payload.Kind != notification.KindApprovalDecision ||
		rows[2].Payload.Link != "https://x.io/portal/approvals/apr_1" {
		t.Errorf("decision row: %+v", rows[2])
	}
}

// #3600: an administrator is told of what their own assistant asks for, and of
// nothing else they did themselves.
func TestNotifyApprovalRequest_OfTheirOwnAssistant(t *testing.T) {
	n, queue := bridgeUnderTest(t, PortalStores{}, "https://x.io")
	n.NotifyApprovalRequest(context.Background(), []string{"Jane@b.io", "a2@b.io"}, AccessNotice{Actor: "jane@b.io", ItemTitle: "release 1", ItemID: "apr_1"})
	n.NotifyApprovalDecision(context.Background(), AccessNotice{To: "jane@b.io", Actor: "jane@b.io", ItemTitle: "release 1", ItemID: "apr_1"})
	rows := queue.snapshot()
	if len(rows) != 2 || rows[0].Recipient != "jane@b.io" || !rows[0].Payload.OwnAgent || rows[1].Payload.OwnAgent {
		t.Fatalf("rows: %+v", rows)
	}
}

// #3710: a person is told of a request they were handed, by name and with the
// message, and reminded of one. Nobody is told of what they did themselves, and
// the answer says so.
func TestNotifyRequestHandedAndReminded(t *testing.T) {
	n, queue := bridgeUnderTest(t, PortalStores{}, "https://x.io")
	ctx := context.Background()
	if !n.NotifyRequestHanded(ctx, AccessNotice{To: "a@b.io", Actor: "jane@b.io", ItemTitle: "release 1", ItemID: "apr_1", Message: "You know this site.", Link: "/approvals/apr_1"}) {
		t.Error("a hand-over that is in the Inbox was reported as not sent")
	}
	if !n.NotifyRequestReminder(ctx, AccessNotice{To: "a@b.io", ItemTitle: "release 1", ItemID: "apr_1", Link: "/approvals/apr_1"}) {
		t.Error("a reminder that is in the Inbox was reported as not sent")
	}
	if n.NotifyRequestReminder(ctx, AccessNotice{To: "jane@b.io", Actor: "jane@b.io", ItemTitle: "release 1", ItemID: "apr_1"}) {
		t.Error("a reminder to oneself was reported as sent")
	}
	rows := queue.snapshot()
	if len(rows) != 2 {
		t.Fatalf("rows: %+v", rows)
	}
	handed, reminder := rows[0].Payload, rows[1].Payload
	if handed.Kind != notification.KindRequestHanded || handed.Actor != "jane@b.io" || handed.Message != "You know this site." || handed.Link != "https://x.io/portal/approvals/apr_1" {
		t.Errorf("handed: %+v", handed)
	}
	if reminder.Kind != notification.KindRequestReminder || reminder.Actor != "" || reminder.Link != handed.Link || reminder.ItemID != "apr_1" {
		t.Errorf("reminder: %+v", reminder)
	}
}

// #2725: a decided request's approver notices not sent yet are dropped by
// kind and request id, and a failure to drop them is the notifier's own.
func TestWithdrawApprovalRequest(t *testing.T) {
	n := NewPortalNotifier(nil, PortalStores{}, "https://x.io")
	n.WithdrawApprovalRequest(context.Background(), "apr_1") // no dropper: nothing to do
	d := &fakeDropper{}
	n.drop = d
	n.WithdrawApprovalRequest(context.Background(), "apr_1")
	want := []string{notification.KindApprovalRequest + "/apr_1", notification.KindRequestHanded + "/apr_1", notification.KindRequestReminder + "/apr_1"}
	if !slices.Equal(d.calls, want) { // whoever was handed it or reminded of it as well (#3710)
		t.Fatalf("drop calls = %v", d.calls)
	}
	d.err = errors.New("db down")
	n.WithdrawApprovalRequest(context.Background(), "apr_2")
	if len(d.calls) != 6 {
		t.Fatalf("drop calls = %v", d.calls)
	}
}

// #3710: a request that was put back or handed on drops the notice that said
// whose it was, and none that is still true.
func TestWithdrawRequestHanded(t *testing.T) {
	n := NewPortalNotifier(nil, PortalStores{}, "https://x.io")
	n.WithdrawRequestHanded(context.Background(), "apr_1") // no dropper: nothing to do
	d := &fakeDropper{}
	n.drop = d
	n.WithdrawRequestHanded(context.Background(), "apr_1")
	if want := []string{notification.KindRequestHanded + "/apr_1"}; !slices.Equal(d.calls, want) {
		t.Fatalf("drop calls = %v", d.calls)
	}
}

type fakeDropper struct {
	calls []string
	err   error
}

func (f *fakeDropper) DropPending(_ context.Context, kind, itemID string) (int64, error) {
	f.calls = append(f.calls, kind+"/"+itemID)
	return 1, f.err
}

func TestApprovalLinkWithNoRequestIsTheList(t *testing.T) {
	if got := approval.PortalLink("https://x.io", ""); got != "https://x.io/portal/approvals" {
		t.Errorf("ApprovalLink = %q", got)
	}
}

// sharesOffPrefs mutes the share category and leaves every other default.
type sharesOffPrefs struct{ defaultPrefs }

func (sharesOffPrefs) Get(_ context.Context, email string) (notification.Prefs, error) {
	p := notification.DefaultPrefs(email)
	p.Categories[notification.CategoryShare] = notification.ModeOff
	return p, nil
}

// TestApprovalAndAccessNoticesAreNotShares is #2876: approval and access
// emails were queued as shares, so turning "Shares" off silently stopped an
// administrator's approval requests. They are their own category, Approvals,
// while a share to the same person is not emailed and reaches the Inbox only
// (#2906).
func TestApprovalAndAccessNoticesAreNotShares(t *testing.T) {
	n, queue := bridgeWithPrefs(t, PortalStores{}, "https://x.io", sharesOffPrefs{})
	ctx := context.Background()
	n.NotifyApprovalRequest(ctx, []string{"admin@b.io"}, AccessNotice{Actor: "jane@b.io", ItemTitle: "release 3 of site marketing to be served in prod", ItemID: "apr_1"})
	n.NotifyApprovalDecision(ctx, AccessNotice{To: "jane@b.io", Actor: "admin@b.io", ItemTitle: "x", ItemID: "apr_1"})
	n.NotifyAccessRequest(ctx, AccessNotice{To: "owner@b.io", Actor: "reader@b.io", ItemTitle: "Report", ItemID: "a1"})
	n.NotifyAccessDecision(ctx, AccessNotice{To: "reader@b.io", Actor: "owner@b.io", ItemTitle: "Report", ItemID: "a1"})
	n.NotifyShare(ctx, &portal.Share{CreatedBy: "o@b.io", SharedWithEmail: "admin@b.io"}, portal.ShareEvent{Kind: "asset", ItemID: "a2", ItemTitle: "Muted"})

	rows := queue.snapshot()
	if len(rows) != 5 {
		t.Fatalf("expected the 4 approval and access rows and the share, got %d: %+v", len(rows), rows)
	}
	for _, r := range rows {
		if r.Payload.Kind == notification.KindAsset {
			if r.Status != notification.StatusInbox {
				t.Errorf("the muted share is emailed: %q", r.Status)
			}
			continue
		}
		if r.Category != notification.CategoryApproval || r.Status != notification.StatusPending {
			t.Errorf("%s to %s is queued under %q (%s), want an emailed %q", r.Payload.Kind, r.Recipient, r.Category, r.Status, notification.CategoryApproval)
		}
	}
}

// TestNotifyShare_APersonaShareTellsEachMemberOnce (#2906): a share to a
// persona is one fan-out over its members, each row naming the persona, and
// the sharer's rate limit is charged once.
func TestNotifyShare_APersonaShareTellsEachMemberOnce(t *testing.T) {
	n, queue := bridgeUnderTest(t, PortalStores{}, "https://x.io")
	n.NotifyShare(context.Background(),
		&portal.Share{Token: "tok", CreatedBy: "o@b.io", SharedWithPersona: "Finance"},
		portal.ShareEvent{Kind: "asset", ItemID: "a1", ItemTitle: "Report", Members: []string{"m1@b.io", "m2@b.io", "o@b.io"}})

	rows := queue.snapshot()
	if len(rows) != 2 {
		t.Fatalf("rows = %+v; want one per member but the sharer", rows)
	}
	for _, r := range rows {
		if r.Payload.Persona != "Finance" || r.Category != notification.CategoryShare {
			t.Errorf("%s row = %+v; want a share naming the persona", r.Recipient, r.Payload)
		}
	}
}

// A share's email says what it allows and how much a collection holds, and a
// comment's what kind of thing it is about and whose (#3538).
func TestNotificationsNameTheItem(t *testing.T) {
	coll := &portal.Collection{ID: "c1", Name: "Store reports", OwnerEmail: "o@b.io", Sections: []portal.CollectionSection{
		{Items: []portal.CollectionItem{{AssetID: "a1"}, {AssetID: "a2"}}}, {Items: []portal.CollectionItem{{AssetID: "a3"}, {}}},
	}}
	n, queue := bridgeUnderTest(t, PortalStores{Collections: &fakeCollections{coll: coll}}, "https://x.io")
	n.NotifyShare(context.Background(), &portal.Share{Token: "tok", CreatedBy: "o@b.io", SharedWithEmail: "r@b.io", Permission: portal.PermissionEditor},
		portal.ShareEvent{Kind: notification.KindCollection, ItemID: "c1", ItemTitle: "Store reports"})
	n.NotifyThreadEvent(context.Background(), &portal.Thread{ID: "t1", CollectionID: "c1", TargetType: "collection", Kind: portal.ThreadKindComment}, "r@b.io", "Look", nil)
	rows := queue.snapshot()
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	share, comment := rows[0].Payload, rows[1].Payload
	if share.Access != "editor" || share.Assets != 3 || share.About == nil || share.About.ID != "c1" {
		t.Errorf("share = %+v", share)
	}
	if comment.About == nil || *comment.About != (notification.About{Kind: "collection", ID: "c1", Owner: "o@b.io"}) {
		t.Errorf("comment about %+v", comment.About)
	}
	n.stores.Collections = &fakeCollections{err: errors.New("down")}
	if got := n.assetsIn(context.Background(), portal.ShareEvent{Kind: notification.KindCollection, ItemID: "c1"}); got != 0 {
		t.Errorf("an unreadable collection counted %d", got)
	}
}
