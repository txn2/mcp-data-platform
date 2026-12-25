package notifydelivery

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// A thread's lifecycle told to the people it involves (#2908).

func statusThread(visibility string) *portal.Thread {
	return &portal.Thread{
		ID: "th1", TargetType: "asset", AssetID: "a1", AuthorEmail: "author@b.io", Visibility: visibility,
	}
}

// TestNotifyThreadStatus_TellsTheAuthorAndParticipantsWhenTheWindowCloses
// holds the notice: the author's row says it is theirs, everyone who wrote in
// the thread and can open it now is told, the person who made the change is
// not, and every row waits out the undo window.
func TestNotifyThreadStatus_TellsTheAuthorAndParticipantsWhenTheWindowCloses(t *testing.T) {
	stores := messageStores(
		[]string{"author@b.io", "owner@b.io", "helper@b.io", "gone@b.io"},
		fakeReach{"author@b.io": true, "owner@b.io": true, "helper@b.io": true},
	)
	n, queue := bridgeUnderTest(t, stores, "https://x.io")
	at := time.Date(2026, 12, 5, 14, 14, 0, 0, time.UTC)

	told := n.NotifyThreadStatus(context.Background(), threads.StatusNotice{
		Thread: statusThread(""), EventID: "evt_9", ActorEmail: "owner@b.io", Status: threads.ThreadStatusResolved, At: at,
	})

	want := at.Add(threads.StatusUndoWindow)
	assert.Equal(t, threads.StatusTold{Author: true, Others: 1, At: want}, told)
	rows := queue.snapshot()
	require.Len(t, rows, 2)
	byRecipient := map[string]notification.Notification{}
	for _, r := range rows {
		byRecipient[r.Recipient] = r
	}
	author, helper := byRecipient["author@b.io"], byRecipient["helper@b.io"]
	assert.True(t, author.Payload.Yours, "the author's row says the feedback is theirs")
	assert.False(t, helper.Payload.Yours)
	for _, r := range rows {
		assert.Equal(t, notification.KindThreadStatus, r.Payload.Kind)
		assert.Equal(t, notification.CategoryComment, r.Category)
		assert.Equal(t, threads.ThreadStatusResolved, r.Payload.Status)
		assert.Equal(t, "evt_9", r.Payload.EventID, "the row names the change so an undo can withdraw it")
		assert.Equal(t, "Report", r.Payload.ItemTitle)
		assert.Equal(t, "owner@b.io", r.Payload.Actor)
		assert.True(t, r.VisibleAt.Equal(want), "%s is visible at %s", r.Recipient, r.VisibleAt)
		assert.False(t, r.ScheduledFor.Before(want), "%s is emailed before the window closes", r.Recipient)
	}
}

// TestNotifyThreadStatus_AnInternalThreadTellsNoExternalAccount holds the
// threat model's disclosure rule: an external person in an internal thread
// is not told of its status, and is told of a shared one's.
func TestNotifyThreadStatus_AnInternalThreadTellsNoExternalAccount(t *testing.T) {
	for vis, wantClient := range map[string]bool{"internal": false, threads.VisibilityShared: true} {
		stores := messageStores([]string{"client@x.org"}, fakeReach{"author@b.io": true, "client@x.org": true})
		stores.External = func(_ context.Context, email string) bool { return email == "client@x.org" }
		n, queue := bridgeUnderTest(t, stores, "https://x.io")
		told := n.NotifyThreadStatus(context.Background(), threads.StatusNotice{
			Thread: statusThread(vis), EventID: "evt_1", ActorEmail: "owner@b.io", Status: threads.ThreadStatusWontFix, At: time.Now(),
		})
		got := recipientsOf(queue.snapshot(), notification.CategoryComment)
		assert.Equal(t, wantClient, len(got) == 2, "%s thread recipients = %v", vis, got)
		assert.True(t, told.Author, "%s: the author is told", vis)
	}
}

// TestNotifyThreadStatus_TellsNobodyWithoutAThreadOrAnActor covers the calls
// that tell nobody: no thread, no actor, the author changing their own
// thread's status with nobody else in it, and an author who can no longer
// open the target.
func TestNotifyThreadStatus_TellsNobodyWithoutAThreadOrAnActor(t *testing.T) {
	at := time.Now()
	for name, sn := range map[string]threads.StatusNotice{
		"no thread":         {ActorEmail: "owner@b.io", At: at},
		"no actor":          {Thread: statusThread(""), At: at},
		"the author's own":  {Thread: statusThread(""), ActorEmail: "author@b.io", At: at},
		"author cannot see": {Thread: statusThread(""), ActorEmail: "owner@b.io", At: at},
	} {
		reach := fakeReach{"author@b.io": true}
		if name == "author cannot see" {
			reach = fakeReach{}
		}
		n, queue := bridgeUnderTest(t, messageStores(nil, reach), "https://x.io")
		told := n.NotifyThreadStatus(context.Background(), sn)
		assert.Empty(t, queue.snapshot(), name)
		assert.False(t, told.Author, name)
		assert.Zero(t, told.Others, name)
		assert.True(t, told.At.Equal(at.Add(threads.StatusUndoWindow)), name)
	}
}

// TestNotifyThreadStatus_TheGeneralAuthorIsAlwaysReached holds that a General
// thread's author is told whether or not the directory can say they open it.
func TestNotifyThreadStatus_TheGeneralAuthorIsAlwaysReached(t *testing.T) {
	n, queue := bridgeUnderTest(t, messageStores(nil, fakeReach{}), "https://x.io")
	thread := &portal.Thread{ID: "th2", TargetType: targetStandalone, AuthorEmail: "author@b.io"}
	told := n.NotifyThreadStatus(context.Background(), threads.StatusNotice{
		Thread: thread, EventID: "evt_2", ActorEmail: "handler@b.io", Status: threads.ThreadStatusResolved, At: time.Now(),
	})
	assert.True(t, told.Author)
	require.Len(t, queue.snapshot(), 1)
	assert.Equal(t, "author@b.io", queue.snapshot()[0].Recipient)
}

type fakeWithdrawer struct {
	got []string
	err error
}

func (f *fakeWithdrawer) WithdrawStatus(_ context.Context, eventID string) (int64, error) {
	f.got = append(f.got, eventID)
	return 1, f.err
}

// TestWithdrawThreadStatus drops an undone change's notice through the queue
// and never fails the undo.
func TestWithdrawThreadStatus(t *testing.T) {
	n, _ := bridgeUnderTest(t, PortalStores{}, "")
	n.WithdrawThreadStatus(context.Background(), "evt_1") // no queue: nothing to do

	w := &fakeWithdrawer{}
	n.withdraw = w
	n.WithdrawThreadStatus(context.Background(), "evt_1")
	assert.Equal(t, []string{"evt_1"}, w.got)
	w.err = errors.New("boom")
	n.WithdrawThreadStatus(context.Background(), "evt_2") // logged
	assert.Equal(t, []string{"evt_1", "evt_2"}, w.got)
}

func TestHandlePortalNotifier_CarriesTheWithdrawer(t *testing.T) {
	h := &Handle{withdraw: &fakeWithdrawer{}}
	assert.NotNil(t, h.PortalNotifier(PortalStores{}, "").withdraw)
}

// TestNotifyValidation tells the author that they are asked, and the person
// who asked what was answered; a request and a yes wait until they can no
// longer be undone, a no does not. An internal thread asks no external
// account, and nobody is told of their own.
func TestNotifyValidation(t *testing.T) {
	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	notice := func(thread *threads.Thread, by, status string) threads.StatusNotice {
		return threads.StatusNotice{Thread: thread, EventID: "evt_1", ActorEmail: by, Status: status, At: at}
	}
	ctx := context.Background()
	both := fakeReach{"owner@b.io": true, "author@b.io": true}
	n, queue := bridgeUnderTest(t, messageStores(nil, both), "https://x.io")
	n.NotifyValidationRequest(ctx, notice(statusThread(""), "owner@b.io", ""))
	n.NotifyValidationAnswer(ctx, notice(statusThread(""), "author@b.io", threads.ValidationStateValidated), "owner@b.io", "")
	n.NotifyValidationAnswer(ctx, notice(statusThread(""), "author@b.io", threads.ValidationStateDisputed), "owner@b.io", "March is still missing")
	rows := queue.snapshot()
	require.Len(t, rows, 3)
	for i, want := range []struct {
		to, kind, status string
		at               time.Time
	}{
		{"author@b.io", notification.KindValidationRequest, "", at.Add(threads.StatusUndoWindow)},
		{"owner@b.io", notification.KindValidationAnswer, threads.ValidationStateValidated, at.Add(threads.StatusUndoWindow)},
		{"owner@b.io", notification.KindValidationAnswer, threads.ValidationStateDisputed, time.Time{}},
	} {
		assert.Equal(t, want.to, rows[i].Recipient)
		assert.Equal(t, want.kind, rows[i].Payload.Kind)
		assert.Equal(t, want.status, rows[i].Payload.Status)
		assert.Equal(t, want.at, rows[i].VisibleAt)
		assert.Equal(t, notification.CategoryComment, rows[i].Category)
		assert.Equal(t, "Report", rows[i].Payload.ItemTitle)
		assert.Equal(t, "evt_1", rows[i].Payload.EventID, "the id an undo withdraws it by")
		assert.NotEmpty(t, rows[i].Payload.Link)
	}
	assert.Equal(t, "March is still missing", rows[2].Payload.Message)

	stores := messageStores(nil, both)
	stores.External = func(context.Context, string) bool { return true }
	n, queue = bridgeUnderTest(t, stores, "https://x.io")
	n.NotifyValidationRequest(ctx, notice(statusThread("internal"), "owner@b.io", ""))
	assert.Empty(t, queue.snapshot(), "an external author of an internal thread is not asked")

	n, queue = bridgeUnderTest(t, messageStores(nil, fakeReach{"author@b.io": true}), "https://x.io")
	n.NotifyValidationAnswer(ctx, notice(statusThread(""), "author@b.io", threads.ValidationStateDisputed), "owner@b.io", "still missing")
	assert.Empty(t, queue.snapshot(), "whoever asked is told of what they can open now")

	n, queue = bridgeUnderTest(t, messageStores(nil, both), "https://x.io")
	n.NotifyValidationRequest(ctx, notice(nil, "owner@b.io", ""))
	n.NotifyValidationAnswer(ctx, notice(nil, "owner@b.io", ""), "a@b.io", "")
	n.NotifyValidationAnswer(ctx, notice(statusThread(""), "author@b.io", ""), "", "")
	n.NotifyValidationRequest(ctx, notice(statusThread(""), "author@b.io", ""))
	assert.Empty(t, queue.snapshot())
}

// TestNotifyThreadMessage_AnInternalThreadMentionsNoExternalAccount holds
// #2227 on every path a message reaches the notifier through: a mention of
// an external person in an internal thread queues nothing for them.
func TestNotifyThreadMessage_AnInternalThreadMentionsNoExternalAccount(t *testing.T) {
	stores := messageStores(nil, nil)
	stores.External = func(_ context.Context, email string) bool { return email == "client@x.org" }
	n, queue := bridgeUnderTest(t, stores, "https://x.io")
	thread := statusThread("internal")
	n.NotifyThreadMessage(context.Background(), threads.MessageNotice{
		Thread: thread, EventID: "evt_3", ActorEmail: "owner@b.io", Body: "@client@x.org see this",
		Mentioned: []string{"client@x.org"},
	})
	assert.Empty(t, recipientsOf(queue.snapshot(), notification.CategoryMention))
}
