package notification

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// ErrChannelOverCap is returned when a channel has already been sent its
// hourly cap. Nothing is queued and the history records nothing; the sender
// is told, in the error, which cap it met.
var ErrChannelOverCap = errors.New("notification: channel is over its hourly cap")

// ChannelSend is one document sent to one channel.
type ChannelSend struct {
	Channel  Channel
	Document Document
	// Actor is who the send is charged to: the person or script sending.
	// Empty for an alert the platform raised.
	Actor string
	// Platform marks an alert the platform raised. It is charged to no
	// actor: the operator who named the channel authorized it, and the
	// channel's hourly cap and repeat window bound it. A leveled alert
	// resends each condition every pass for the window to hold back, so a
	// per-actor charge would spend the budget on repeats and drop the one
	// resolution the channel is owed. An empty Actor alone is not the
	// platform: a caller with no email is still limited, by channel.
	Platform bool
	// RepeatAfter lengthens the channel's repeat window for the document's
	// key. A value shorter than the channel's own window is ignored: a
	// sender may make an alert quieter, never louder.
	RepeatAfter time.Duration
}

// ChannelResult is what a send became.
type ChannelResult struct {
	// Queued is how many queue rows were written: one for a chat or webhook
	// channel, one per deliverable recipient for an email channel.
	Queued int
	// Suppressed reports a send absorbed by its key's repeat window: counted
	// on the key, and stated by the next send that goes through.
	Suppressed bool
	// OptedOut is how many of an email channel's recipients were not written
	// a row because they turned email notifications off (#2743). A delivery
	// list has none: its recipients' preferences do not apply.
	OptedOut int
	// Undeliverable is how many of an email channel's recipients have no
	// address mail can be sent to (an API key's synthetic address), and were
	// written no row (#2876).
	Undeliverable int
	// RateLimited reports a send refused because its actor is over their
	// enqueue rate: nothing was written (#2876).
	RateLimited bool
	// Unavailable reports a deployment with no notification substrate:
	// nothing could be written.
	Unavailable bool
}

// ChannelGate is what a channel send is checked against before its rows are
// written, in the same transaction that writes them.
type ChannelGate struct {
	// Channel is the channel's name.
	Channel string
	// MaxPerHour is the channel's hourly cap, counted in sends.
	MaxPerHour int
	// Key is the document's suppression key. Empty skips suppression.
	Key string
	// Window is the repeat window the key is measured against.
	Window time.Duration
	// Sender is set on a message to people (#3044): the address whose sends
	// are counted. MaxPerHour then bounds the people this sender's messages
	// reach in an hour, this one's included, and a send past it is refused
	// with ErrChannelOverCap. Channel only scopes the key.
	Sender string
}

// ChannelOutcome is what the gate decided.
type ChannelOutcome struct {
	// Suppressed reports a send the key absorbed: no row was written.
	Suppressed bool
}

// NotifyChannel queues a document for delivery to a channel.
//
// The three HTTP kinds write one row addressed to the channel. The email kind
// writes one row per recipient instead of one row for the list, so a person on
// an operator's list keeps everything a person has: their own choice for
// channel email, their own digest window, and the unsubscribe link in the footer. That is the same
// choice the review-queue alert makes for its operator-named recipients, and
// for the same reason -- a distribution list is not a mailbox, and treating it
// as one would make one person's opt-out silence everyone.
//
// The rows of one send are written in one transaction behind the channel's
// gate: the hourly cap, then the key's repeat window. A send over the cap is
// refused with ErrChannelOverCap; a send inside its key's window writes
// nothing and reports Suppressed. Both are decided by the database, so they
// hold across replicas.
//
// The actor's rate limit is charged once for the whole send, not once per
// recipient: the size of an email channel's list is the operator's choice, not
// the sender's, so a script posting to a twenty-address channel must not
// exhaust a budget that exists to bound the addresses a sender picks.
//
// A zero Queued with a nil error and Suppressed false means the send was
// accepted and nothing was sent, and the result says why: every recipient on
// an email channel turned channel email off (each still has it in their
// Inbox) or has no deliverable address, the actor was over their rate limit,
// or there is no substrate. A caller reporting to
// a person should say which rather than reporting a send (#2876).
func (e *Enqueuer) NotifyChannel(ctx context.Context, s ChannelSend) (ChannelResult, error) {
	if e == nil {
		return ChannelResult{Unavailable: true}, nil
	}
	ch := s.Channel
	if err := checkSend(s); err != nil {
		return ChannelResult{}, err
	}
	if !s.Platform && !e.allowActor(s.Actor, ch.Name) {
		return ChannelResult{RateLimited: true}, nil
	}
	rows, skipped, err := e.channelRows(ctx, s)
	optedOut := skipped.optedOut
	if err != nil || len(rows) == 0 {
		return ChannelResult{OptedOut: optedOut, Undeliverable: skipped.undeliverable}, err
	}
	out, err := e.queue.EnqueueChannel(ctx, rows, gateFor(s))
	if errors.Is(err, ErrChannelOverCap) {
		return ChannelResult{}, fmt.Errorf("channel %q has been sent its cap of %d messages in the last hour; "+
			"nothing was queued: %w", ch.Name, ch.HourlyCap(), err)
	}
	if err != nil {
		return ChannelResult{}, fmt.Errorf("enqueueing document for channel %s: %w", logsan.SanitizeForLog(ch.Name), err)
	}
	if out.Suppressed {
		return ChannelResult{Suppressed: true}, nil
	}
	return ChannelResult{Queued: emailed(rows), OptedOut: optedOut, Undeliverable: skipped.undeliverable}, nil
}

// emailed counts the rows that are sent: every row but an Inbox row a
// recipient chose not to have emailed. Those pass the same gate, so a repeat
// the key absorbs reaches nobody's Inbox either.
func emailed(rows []Notification) int {
	n := 0
	for _, r := range rows {
		if r.Status != StatusInbox {
			n++
		}
	}
	return n
}

// skippedRecipients counts the recipients of an email channel written no row.
type skippedRecipients struct {
	optedOut, undeliverable int
}

// checkSend refuses a send no channel could deliver: a disabled or
// misconfigured channel, or a document past its bounds.
func checkSend(s ChannelSend) error {
	if !s.Channel.Enabled {
		return fmt.Errorf("channel %q is disabled", s.Channel.Name)
	}
	if err := ValidateChannel(s.Channel); err != nil {
		return fmt.Errorf("channel %q is misconfigured: %w", s.Channel.Name, err)
	}
	if ChannelHasTarget(s.Channel.Kind) && s.Channel.Target == "" && s.Document.Target == "" {
		return fmt.Errorf("channel %q has no chat channel of its own; name one of its bot's channels as the target", s.Channel.Name)
	}
	if s.Document.Target != "" && s.Channel.Mode == ChannelModeDaily {
		return fmt.Errorf("channel %q collects a daily bulletin for its own chat channel; a target is for an immediate channel", s.Channel.Name)
	}
	return ValidateDocument(s.Document)
}

// gateFor builds the gate a send is checked against. A daily channel's rows
// are not keyed: they are already one bulletin a day, which is the quiet a key
// exists to buy.
func gateFor(s ChannelSend) ChannelGate {
	gate := ChannelGate{Channel: s.Channel.Name, MaxPerHour: s.Channel.HourlyCap()}
	if s.Document.Key == "" || s.Channel.Mode == ChannelModeDaily {
		return gate
	}
	gate.Key = s.Document.Key
	gate.Window = max(s.Channel.RepeatWindow(), s.RepeatAfter)
	return gate
}

// channelRows builds the rows one send writes, and how many of an email
// channel's recipients turned channel email off: each of those is written an
// Inbox row that is never sent (#2906).
// It consults no preference store for an HTTP kind: the recipient is a
// destination rather than a person, so there is nobody whose preferences
// could apply. Nor for a delivery list (#2743): its administrator decides who
// receives it, every address receives every message as it is sent, and the
// rows say so, so their email carries no unsubscribe.
func (e *Enqueuer) channelRows(ctx context.Context, s ChannelSend) ([]Notification, skippedRecipients, error) {
	ch := s.Channel
	payload := channelPayload(s.Actor, SettleReplyTo(s.Document, ch))
	if ch.Kind != ChannelKindEmail {
		n := Notification{Recipient: ch.Recipient(), Category: CategoryChannel, Channel: ch.Name, Payload: payload}
		e.applyChannelSchedule(&n, ch, false)
		return []Notification{n}, skippedRecipients{}, nil
	}
	payload.DeliveryList = ch.DeliveryList
	rows := make([]Notification, 0, len(ch.Recipients))
	optedOut, undeliverable := 0, 0
	for _, addr := range ch.Recipients {
		recipient := NormalizeAddress(addr)
		if recipient == "" || !Deliverable(recipient) {
			undeliverable++
			continue
		}
		mode := ModeImmediate
		if !ch.DeliveryList {
			prefs, err := e.prefs.Get(ctx, recipient)
			if err != nil {
				return nil, skippedRecipients{}, fmt.Errorf("reading notification prefs for %s: %w", logsan.SanitizeForLog(recipient), err)
			}
			mode = prefs.ModeFor(CategoryChannel)
		}
		n := Notification{Recipient: recipient, Category: CategoryChannel, Channel: ch.Name, Payload: payload}
		if mode == ModeOff {
			// Not emailed, and still in the person's Inbox (#2906).
			optedOut++
			n.Status = StatusInbox
			rows = append(rows, n)
			continue
		}
		e.applyChannelSchedule(&n, ch, mode == ModeDaily)
		rows = append(rows, n)
	}
	for i := range rows {
		rows[i].Payload.OptedOut = optedOut
	}
	return rows, skippedRecipients{optedOut: optedOut, undeliverable: undeliverable}, nil
}

// applyChannelSchedule puts the row in the right delivery window. The
// channel's daily mode batches every recipient; a recipient's own daily mode
// batches that recipient on an immediate channel. Either alone is enough,
// because each is somebody's stated choice to receive one message a day.
func (e *Enqueuer) applyChannelSchedule(n *Notification, ch Channel, recipientWantsDigest bool) {
	if ch.Mode != ChannelModeDaily && !recipientWantsDigest {
		return
	}
	n.Digest = true
	n.ScheduledFor = NextDigestTime(e.now().UTC(), e.digestHourUTC)
}

// SettleReplyTo settles the Reply-To a document carries on its channel
// (#2903): none on a kind that sends no email; the sender's when it is one
// plain address, checked again here whatever path built the document; else
// the channel's default, with the reason the sender's was not used kept.
func SettleReplyTo(doc Document, ch Channel) Document {
	if ch.Kind != ChannelKindEmail {
		doc.ReplyTo, doc.ReplyToFrom, doc.ReplyToRefused = "", "", ""
		return doc
	}
	addr, err := ReplyTo(doc.ReplyTo)
	if refused, ok := errors.AsType[*ReplyToError](err); ok {
		doc.ReplyToRefused = refused.Reason
	}
	if addr != "" {
		doc.ReplyTo, doc.ReplyToFrom = addr, ReplyToFromSender
		return doc
	}
	doc.ReplyTo, doc.ReplyToFrom = "", ""
	if def, err := ReplyTo(ch.ReplyTo); err == nil && def != "" {
		doc.ReplyTo, doc.ReplyToFrom = def, ReplyToFromChannel
	}
	return doc
}

// channelPayload wraps a document as the payload a KindChannel row carries.
func channelPayload(actor string, doc Document) Payload {
	return Payload{
		Kind:      KindChannel,
		ItemTitle: doc.Title,
		Actor:     NormalizeAddress(actor),
		Link:      doc.Link,
		Document:  &doc,
	}
}
