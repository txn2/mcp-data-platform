// Package notifypeople builds a message to people by name (#3044): one row
// for each person, the gate the rows are written behind, and what became of
// it. Who may message whom, and which names are whose, is decided before it
// (internal/platform/notifylayer); the rows are written, and each person's
// email choice read, by notification.Enqueuer.
package notifypeople

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// Bounds on messages to people.
const (
	// MaxPerMessage bounds the people one message names.
	MaxPerMessage = 50
	// defaultPerHour is how many people one sender's messages reach in an
	// hour when the deployment does not say.
	defaultPerHour = 100
)

// PerHour is the hourly cap in effect for notifications.people_per_hour:
// the configured value, or 100 when it is unset or below one.
func PerHour(configured int) int {
	if configured < 1 {
		return defaultPerHour
	}
	return configured
}

// How a person came to be able to open the asset they were sent.
const (
	// AccessHeld is a person who could already open it.
	AccessHeld = "held"
	// AccessGiven is a person the send gave view access.
	AccessGiven = "given"
)

// To is one person a message is sent to.
type To struct {
	// Address is the person's address in the user directory. The caller has
	// resolved it: nothing here decides who may be messaged.
	Address string
	// Access is AccessHeld or AccessGiven when the message publishes an
	// asset, and empty otherwise.
	Access string
}

// Send is one document sent to people by name.
type Send struct {
	To []To
	// NotSent are the people the caller left out, recorded so a run's page
	// says who was not told.
	NotSent  []notification.PersonNotSent
	Document notification.Document
	// Sender is the person the message is from: the one signed in, or the
	// one an automation acts for. Required.
	Sender     string
	SenderName string
	// Script is the sending automation's id, which scopes Document.Key, and
	// Automation its name. Both empty for a message sent from a session.
	Script     string
	Automation string
	// AssetID and AssetVersion are the published asset. Empty for a message.
	AssetID      string
	AssetVersion int
	// PerHour is how many people the sender's messages, all of their
	// automations included, may reach in an hour, counted across replicas.
	// Read through PerHour.
	PerHour int
	// RepeatAfter lengthens the repeat window of the document's key past
	// notification.DefaultChannelRepeatAfter.
	RepeatAfter time.Duration
}

// Sent is one person a row was written for, and how they chose to have it
// emailed: notification.ModeImmediate, ModeDaily or ModeOff.
type Sent struct {
	Person string
	Email  string
	Access string
}

// Result is what a message became.
type Result struct {
	// Sent are the people a row was written for: it is in each one's Inbox.
	Sent []Sent
	// NotSent are the people the send named whom it did not reach, the ones
	// the caller left out first.
	NotSent []notification.PersonNotSent
	// Suppressed, RateLimited and Unavailable are
	// notification.ChannelResult's.
	Suppressed  bool
	RateLimited bool
	Unavailable bool
}

// Notify sends a document to people by name. A send past the sender's hourly
// cap reaches nobody and returns an error wrapping
// notification.ErrChannelOverCap.
func Notify(ctx context.Context, enq *notification.Enqueuer, s Send) (Result, error) {
	if err := check(s); err != nil {
		return Result{}, err
	}
	rows, res := rowsFor(s)
	if len(rows) == 0 {
		return res, nil
	}
	gate := gateFor(s)
	out, err := enq.NotifyMessage(ctx, gate, rows)
	if errors.Is(err, notification.ErrChannelOverCap) {
		return Result{}, fmt.Errorf("this message would take you past the %d people your messages, "+
			"and your automations' messages, can reach in an hour; nobody was sent it: %w", gate.MaxPerHour, err)
	}
	if err != nil {
		return Result{}, err //nolint:wrapcheck // the enqueuer names what failed
	}
	if out.Queued == 0 {
		return Result{NotSent: res.NotSent, Suppressed: out.Suppressed, RateLimited: out.RateLimited, Unavailable: out.Unavailable}, nil
	}
	for _, n := range rows {
		res.Sent = append(res.Sent, Sent{Person: n.Recipient, Email: modeOf(n), Access: n.Payload.People.Access})
	}
	return res, nil
}

// check refuses a message with no sender, with nobody or too many people to
// send it to, or with a document past its bounds.
func check(s Send) error {
	if notification.NormalizeAddress(s.Sender) == "" {
		return errors.New("a message to people needs the person it is from")
	}
	if len(s.To) > MaxPerMessage {
		return fmt.Errorf("a message names at most %d people, not %d", MaxPerMessage, len(s.To))
	}
	return notification.ValidateDocument(s.Document) //nolint:wrapcheck // the message is the caller's to act on
}

// gateFor is the gate a message's rows are written behind. The key is scoped
// to the sender and the automation, so one automation's key never holds back
// another's message.
func gateFor(s Send) notification.ChannelGate {
	sender := notification.NormalizeAddress(s.Sender)
	gate := notification.ChannelGate{
		Channel: "person:" + sender + ":" + s.Script, Sender: sender, MaxPerHour: PerHour(s.PerHour),
	}
	if s.Document.Key != "" {
		gate.Key = s.Document.Key
		gate.Window = max(notification.DefaultChannelRepeatAfter, s.RepeatAfter)
	}
	return gate
}

// rowsFor builds one row for each person, and says who is not written one.
func rowsFor(s Send) ([]notification.Notification, Result) {
	res := Result{Sent: []Sent{}, NotSent: append([]notification.PersonNotSent{}, s.NotSent...)}
	rows := make([]notification.Notification, 0, len(s.To))
	for _, to := range s.To {
		recipient := notification.NormalizeAddress(to.Address)
		if !notification.Deliverable(recipient) {
			res.NotSent = append(res.NotSent, notification.PersonNotSent{
				Person: to.Address, Reason: "they have no address mail can be sent to",
			})
			continue
		}
		rows = append(rows, notification.Notification{Recipient: recipient, Payload: payloadFor(s, to)})
	}
	for i := range rows {
		rows[i].Payload.People.NotSent = res.NotSent
	}
	return rows, res
}

// modeOf reads how a written row is emailed.
func modeOf(n notification.Notification) string {
	switch {
	case n.Status == notification.StatusInbox:
		return notification.ModeOff
	case n.Digest:
		return notification.ModeDaily
	default:
		return notification.ModeImmediate
	}
}

// payloadFor is what one person's row carries. Replies go to the sender.
func payloadFor(s Send, to To) notification.Payload {
	sender := notification.NormalizeAddress(s.Sender)
	doc := s.Document
	doc.ReplyTo, doc.ReplyToFrom = "", ""
	if addr, err := notification.ReplyTo(sender); err == nil && addr != "" && notification.Deliverable(addr) {
		doc.ReplyTo, doc.ReplyToFrom = addr, notification.ReplyToFromSender
	}
	return notification.Payload{
		Kind:      notification.KindMessage,
		ItemID:    s.AssetID,
		ItemTitle: doc.Title,
		Actor:     sender,
		Link:      doc.Link,
		Document:  &doc,
		People: &notification.PeopleMessage{
			SenderName: logsan.SanitizeForLog(s.SenderName), Automation: s.Automation,
			Access: to.Access, AssetVersion: s.AssetVersion,
		},
	}
}
