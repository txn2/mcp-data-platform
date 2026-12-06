package notifydelivery

import (
	"context"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// A thread's lifecycle told to the people it involves (#2908): a status
// change, once the window in which it can be undone closes, and a request
// that the feedback's author validate it.

// NotifyThreadStatus queues the notice of a status change for the thread's
// author and participants who can open it now, never its maker and never an
// external account on an internal thread. The rows are held until the undo
// window closes, shown and sent then, and withdrawn by WithdrawThreadStatus
// if the change is undone first. It returns who they reach, without their
// addresses, for the person who made the change.
func (n *PortalNotifier) NotifyThreadStatus(ctx context.Context, sn threads.StatusNotice) threads.StatusTold {
	at := sn.At.Add(threads.StatusUndoWindow)
	told := threads.StatusTold{At: at}
	thread := sn.Thread
	if thread == nil || notification.NormalizeAddress(sn.ActorEmail) == "" {
		return told
	}
	target := n.threadTarget(ctx, thread)
	if target.title == "" {
		target.title = n.headingOf(ctx, threads.MessageNotice{Thread: thread})
	}
	payload := notification.Payload{
		Kind: notification.KindThreadStatus, ItemID: thread.ID, ItemTitle: target.title,
		Actor: sn.ActorEmail, Link: threadLink(target, thread.ID), EventID: sn.EventID, Status: sn.Status,
	}
	people := n.audienceOf(ctx, thread, n.reachable(ctx, thread,
		notification.RecipientsExcluding(sn.ActorEmail, append([]string{thread.AuthorEmail}, n.participants(ctx, thread)...)...)))
	author := notification.NormalizeAddress(thread.AuthorEmail)
	var others []string
	for _, p := range people {
		if notification.NormalizeAddress(p) == author {
			mine := payload
			mine.Yours = true
			queued, err := n.enq.NotifyAt(ctx, p, notification.CategoryComment, mine, at)
			if err != nil {
				slog.WarnContext(ctx, "notification: status change enqueue failed", // #nosec G706 -- structured slog call; error sanitized
					logKeyError, logsan.SanitizeForLog(err.Error()))
			}
			told.Author = queued
			continue
		}
		others = append(others, p)
	}
	told.Others = len(n.enq.NotifyFanoutAt(ctx, others, notification.CategoryComment, payload, at))
	return told
}

// WithdrawThreadStatus deletes the unsent notice of a status change that was
// undone, so nobody is told of a change that did not happen.
func (n *PortalNotifier) WithdrawThreadStatus(ctx context.Context, eventID string) {
	if n.withdraw == nil {
		return
	}
	if _, err := n.withdraw.WithdrawStatus(ctx, eventID); err != nil {
		slog.WarnContext(ctx, "notification: withdrawing an undone status change's notice failed", // #nosec G706 -- error sanitized
			logKeyError, logsan.SanitizeForLog(err.Error()))
	}
}

// NotifyValidationRequest tells the thread's author that actorEmail asks them
// to validate it. The route refuses the request when the author cannot open
// the thread's target; an internal thread tells no external account.
func (n *PortalNotifier) NotifyValidationRequest(ctx context.Context, thread *threads.Thread, actorEmail string) {
	if thread == nil {
		return
	}
	to := n.audienceOf(ctx, thread, []string{thread.AuthorEmail})
	if len(to) == 0 {
		return
	}
	target := n.threadTarget(ctx, thread)
	if target.title == "" {
		target.title = n.headingOf(ctx, threads.MessageNotice{Thread: thread})
	}
	if _, err := n.enq.Notify(ctx, to[0], notification.CategoryComment, notification.Payload{
		Kind: notification.KindValidationRequest, ItemID: thread.ID, ItemTitle: target.title,
		Actor: actorEmail, Link: threadLink(target, thread.ID),
	}); err != nil {
		slog.WarnContext(ctx, "notification: validation request enqueue failed", // #nosec G706 -- structured slog call; error sanitized
			logKeyError, logsan.SanitizeForLog(err.Error()))
	}
}

// The feedback routes find these through their notifier.
var _ interface {
	NotifyThreadStatus(context.Context, threads.StatusNotice) threads.StatusTold
	WithdrawThreadStatus(context.Context, string)
	NotifyValidationRequest(context.Context, *threads.Thread, string)
} = (*PortalNotifier)(nil)
