package notifydelivery

import (
	"context"
	"log/slog"
	"slices"
	"time"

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
		About: target.about(),
	}
	people := n.audienceOf(ctx, thread, n.reachable(ctx, thread, notification.RecipientsExcluding(sn.ActorEmail, n.tookPart(ctx, thread)...)))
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

// tookPart is a thread's author and participants, but on a page of a project
// only the ones who still follow it.
func (n *PortalNotifier) tookPart(ctx context.Context, thread *threads.Thread) []string {
	people := append([]string{thread.AuthorEmail}, n.participants(ctx, thread)...)
	followers, ofProject := n.followers(ctx, thread)
	if !ofProject {
		return people
	}
	follows := addressSet(followers)
	return slices.DeleteFunc(people, func(p string) bool { return !follows[notification.NormalizeAddress(p)] })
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

// NotifyValidationRequest tells the thread's author that somebody asks them
// to validate it, when the window in which the request can be taken back
// closes (#3306). The route refuses the request when the author cannot open
// the thread's target; an internal thread tells no external account.
func (n *PortalNotifier) NotifyValidationRequest(ctx context.Context, sn threads.StatusNotice) {
	if sn.Thread != nil {
		n.tellOne(ctx, sn, sn.Thread.AuthorEmail, notification.Payload{Kind: notification.KindValidationRequest}, sn.At.Add(threads.StatusUndoWindow))
	}
}

// NotifyValidationAnswer tells the person who asked what the author answered:
// a yes when it can no longer be taken back, a no at once, since the feedback
// is open again (#3306).
func (n *PortalNotifier) NotifyValidationAnswer(ctx context.Context, sn threads.StatusNotice, to, reason string) {
	var at time.Time
	if sn.Status == threads.ValidationStateValidated {
		at = sn.At.Add(threads.StatusUndoWindow)
	}
	if sn.Thread != nil {
		n.tellOne(ctx, sn, to, notification.Payload{Kind: notification.KindValidationAnswer, Status: sn.Status, Message: reason}, at)
	}
}

// tellOne queues p about a thread for one person who can open it now.
func (n *PortalNotifier) tellOne(ctx context.Context, sn threads.StatusNotice, to string, p notification.Payload, at time.Time) {
	people := n.audienceOf(ctx, sn.Thread, n.reachable(ctx, sn.Thread, []string{to}))
	if len(people) == 0 {
		return
	}
	target := n.threadTarget(ctx, sn.Thread)
	if target.title == "" {
		target.title = n.headingOf(ctx, threads.MessageNotice{Thread: sn.Thread})
	}
	p.ItemID, p.ItemTitle, p.Actor, p.EventID, p.Link = sn.Thread.ID, target.title, sn.ActorEmail, sn.EventID, threadLink(target, sn.Thread.ID)
	p.About = target.about()
	if _, err := n.enq.NotifyAt(ctx, people[0], notification.CategoryComment, p, at); err != nil {
		slog.WarnContext(ctx, "notification: validation notice enqueue failed", // #nosec G706 -- structured slog call; error sanitized
			logKeyError, logsan.SanitizeForLog(err.Error()))
	}
}

// InsightDecision is what a reviewer decided about an insight.
type InsightDecision struct {
	To, By string
	// ID and Name are the insight's, and Status approved, declined or outdated.
	ID, Name, Status string
	// Note is what the reviewer wrote.
	Note string
	// EventID names the decision, for WithdrawThreadStatus.
	EventID string
	// At is when the decision can no longer be taken back, zero for now.
	At time.Time
}

// NotifyInsightDecision tells the person whose assistant noted an insight what
// was decided about it (#3339).
func (n *PortalNotifier) NotifyInsightDecision(ctx context.Context, d InsightDecision) {
	if _, err := n.enq.NotifyAt(ctx, d.To, notification.CategoryApproval, notification.Payload{
		Kind: notification.KindInsightDecision, ItemID: d.ID, ItemTitle: d.Name, Actor: d.By, Status: d.Status, Message: d.Note, EventID: d.EventID,
		Link: notification.PortalLink(n.baseURL, "/knowledge/insights/"+d.ID),
	}, d.At); err != nil {
		slog.WarnContext(ctx, "notification: insight decision enqueue failed", logKeyError, logsan.SanitizeForLog(err.Error()))
	}
}

// The feedback routes find these through their notifier.
var _ interface {
	NotifyThreadStatus(context.Context, threads.StatusNotice) threads.StatusTold
	WithdrawThreadStatus(context.Context, string)
	NotifyValidationRequest(context.Context, threads.StatusNotice)
	NotifyValidationAnswer(context.Context, threads.StatusNotice, string, string)
} = (*PortalNotifier)(nil)
