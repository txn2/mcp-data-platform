package notification

import (
	"context"
	"fmt"

	"golang.org/x/sync/errgroup"
)

// peopleReads bounds the preference reads of one message made at once.
const peopleReads = 8

// PeopleMessage is what a KindMessage row records beside its document
// (#3044). None of it but SenderName and Automation is shown to the
// recipient: who else a message named is between its sender and the platform.
type PeopleMessage struct {
	// SenderName is the sender's name in the directory, or empty.
	SenderName string `json:"sender_name,omitempty"`
	// Automation names the automation that sent it for them.
	Automation string `json:"automation,omitempty"`
	// Access says how the person came to be able to open a published asset:
	// held when they already could, given when the send gave it.
	Access string `json:"access,omitempty"`
	// AssetVersion is the published asset's version when it was sent.
	AssetVersion int `json:"asset_version,omitempty"`
	// NotSent are the people the message named and did not reach.
	NotSent []PersonNotSent `json:"not_sent,omitempty"`
}

// PersonNotSent is a person a message named and did not reach, and why.
type PersonNotSent struct {
	Person string `json:"person"`
	// Reason completes "not sent to <person>:".
	Reason string `json:"reason"`
}

// NotifyMessage writes one message's rows, one for each person it is sent to:
// in their Inbox, and emailed as each chose for messages (#3044). It settles
// each row's schedule and link in place. Who may be messaged, and what the
// rows say, is the caller's (internal/notification/notifypeople).
//
// The sender receives a message that names them, unlike every event the
// platform raises about a person's own act: a person whose automation sends
// them its report asked to be told.
//
// The rows are written in one transaction behind gate, which names the
// sender: the hourly cap, counted in people over all of the sender's
// messages, then the key's repeat window. Both are decided by the database,
// so they hold across replicas. A send over the cap writes nothing and
// returns an error wrapping ErrChannelOverCap.
func (e *Enqueuer) NotifyMessage(ctx context.Context, gate ChannelGate, rows []Notification) (ChannelResult, error) {
	if e == nil {
		return ChannelResult{Unavailable: true}, nil
	}
	if !e.allowActor(gate.Sender, "") {
		return ChannelResult{RateLimited: true}, nil
	}
	group, gctx := errgroup.WithContext(ctx)
	group.SetLimit(peopleReads)
	for i := range rows {
		group.Go(func() error { return e.settleMessage(gctx, &rows[i]) })
	}
	if err := group.Wait(); err != nil {
		return ChannelResult{}, err //nolint:wrapcheck // settleMessage's own message
	}
	out, err := e.queue.EnqueueChannel(ctx, rows, gate)
	if err != nil {
		return ChannelResult{}, fmt.Errorf("enqueueing a message to people: %w", err)
	}
	if out.Suppressed {
		return ChannelResult{Suppressed: true}, nil
	}
	return ChannelResult{Queued: len(rows)}, nil
}

// settleMessage sets how one person is emailed the message and the link they
// are given.
func (e *Enqueuer) settleMessage(ctx context.Context, n *Notification) error {
	mode, err := e.emailMode(ctx, n.Recipient, CategoryMessage, "")
	if err != nil {
		return err
	}
	if g := guard.Load(); g != nil {
		// A message is told to whoever it names; the guard decides only the
		// link, so nobody is handed a page their portal would refuse.
		n.Payload.Link, _ = (*g)(ctx, n.Recipient, n.Payload)
		if n.Payload.Document != nil {
			doc := *n.Payload.Document
			doc.Link = n.Payload.Link
			n.Payload.Document = &doc
		}
	}
	n.Category, n.Status = CategoryMessage, StatusInbox
	e.schedule(n, mode)
	return nil
}
