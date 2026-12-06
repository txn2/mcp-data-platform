// Package notifyalert sends the platform's own alerts -- a review queue past
// its threshold, a connection whose credential was revoked, a scheduled run
// that failed, a storage or webhook condition -- to the people, personas and
// notification channels an operator named for each (#1724, #2909).
//
// An alert is authorized as the platform. The operator who named a person,
// persona or channel in the alert's settings is the authorization: no
// persona is consulted for the send, and it is charged to no actor. Each
// channel send passes its own key, so the channel's repeat window applies to
// an alert that keeps firing. A person is told through the Inbox, and by
// email as their preference for the alert's category says.
package notifyalert

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/notification/notifychannel"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// MaxChannels bounds the channels one alert names, as
// notification.MaxChannelRecipients bounds an email list.
const MaxChannels = notification.MaxRoutingChannels

// Personas is what an alert needs to know of personas: whether one exists,
// and the people it reaches when the alert is sent (the confirmed people in
// the user directory whose recorded roles resolve to it). A nil func knows
// no persona and reaches nobody.
type Personas struct {
	Known   func(name string) bool
	Members func(ctx context.Context, name string) []string
}

// Sender sends an alert to people, personas and channels. A nil Sender sends
// nothing, which is how a deployment with no database is wired.
type Sender struct {
	channels notification.ChannelStore
	enqueuer *notification.Enqueuer
	personas Personas
}

// New builds a Sender, or nil when there is no enqueuer. With no channel
// store the alert reaches people only.
func New(channels notification.ChannelStore, enqueuer *notification.Enqueuer, personas Personas) *Sender {
	if enqueuer == nil {
		return nil
	}
	return &Sender{channels: channels, enqueuer: enqueuer, personas: personas}
}

// Check refuses a routing naming a persona or channel that does not exist.
// A nil Sender refuses any persona or channel.
func (s *Sender) Check(ctx context.Context, r notification.Routing) error {
	if s == nil {
		return ValidateRouting(ctx, nil, nil, r)
	}
	return ValidateRouting(ctx, s.channels, s.personas.Known, r)
}

// Reach is how many people and channels an alert was queued for.
type Reach struct {
	People   int
	Channels int
}

// Route tells the people r reaches and posts to its channels under key, and
// reports how many of each it queued for.
func (s *Sender) Route(ctx context.Context, r notification.Routing, key string, p notification.Payload) Reach {
	if s == nil {
		return Reach{}
	}
	return Reach{People: s.Tell(ctx, r, p), Channels: s.Send(ctx, r.Channels, key, p)}
}

// Tell writes the alert to the Inbox of each person r reaches, emailed by
// their preference for its kind's category, and returns how many it reached.
// A kind that names no category is filed under Alerts. The platform raised
// it, so no actor is named.
func (s *Sender) Tell(ctx context.Context, r notification.Routing, p notification.Payload) int {
	if s == nil {
		return 0
	}
	people := s.People(ctx, r)
	if len(people) == 0 {
		return 0
	}
	// A channel document told to a person is an alert, filed under Alerts
	// rather than under the Channels category of a channel's own email.
	category, ok := notification.KindCategory(p.Kind)
	if !ok || p.Kind == notification.KindChannel {
		p.Kind, category = notification.KindAlert, notification.CategoryAlert
	}
	p.Actor = ""
	return len(s.enqueuer.NotifyFanout(ctx, people, category, p))
}

// People is who r reaches now: its addresses and each member of its
// personas, deduplicated, in that order. A nil Sender resolves no persona.
func (s *Sender) People(ctx context.Context, r notification.Routing) []string {
	all := append([]string{}, r.People...)
	if s != nil && s.personas.Members != nil {
		for _, persona := range r.Personas {
			all = append(all, s.personas.Members(ctx, persona)...)
		}
	}
	return notification.Routing{People: all}.Normalized().People
}

// Send queues the alert's payload for each named channel under key and
// returns how many channels it was queued for. A channel that is gone,
// disabled, over its cap or failing is logged and the rest still go out: one
// bad entry must not silence the alert for every other channel.
func (s *Sender) Send(ctx context.Context, names []string, key string, p notification.Payload) int {
	if s == nil || s.channels == nil || len(names) == 0 {
		return 0
	}
	doc := notifyrender.AlertDocument(p)
	doc.Key = key
	doc.Type = documentType(p)
	queued := 0
	for _, name := range names {
		ch, err := s.channels.Get(ctx, name)
		if err != nil {
			warn(ctx, "alert channel unavailable", name, err)
			continue
		}
		res, err := s.enqueuer.NotifyChannel(ctx, notification.ChannelSend{Channel: *ch, Document: doc, Platform: true})
		if err != nil {
			warn(ctx, "queueing an alert for a channel failed", name, err)
			continue
		}
		if res.Queued > 0 {
			queued++
		}
	}
	return queued
}

// documentType is what a JSON receiver routes the alert by (#2876): the type
// its producer stamped, a General feedback post's, or a platform alert's.
func documentType(p notification.Payload) string {
	switch {
	case p.Document != nil && p.Document.Type != "":
		return p.Document.Type
	case p.Kind == notification.KindComment, p.Kind == notification.KindFeedback, p.Kind == notification.KindMention:
		return notification.DocumentFeedbackPosted
	default:
		return notification.DocumentPlatformAlert
	}
}

// warn logs a channel an alert did not reach, with why.
func warn(ctx context.Context, msg, channel string, err error) {
	slog.WarnContext(ctx, msg, // #nosec G706 -- structured slog call; every value sanitized
		"channel", logsan.SanitizeForLog(channel),
		"error", logsan.SanitizeForLog(err.Error()))
}

// Normalize trims a submitted channel list, dropping blanks and repeats, so a
// form's empty last line or a doubled entry is not stored.
func Normalize(names []string) []string {
	out := make([]string, 0, len(names))
	seen := map[string]bool{}
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

// ErrNoChannelStore is returned by Validate for a channel named on a
// deployment that stores no channels.
var ErrNoChannelStore = errors.New("this deployment has no notification channels to name")

// ErrUnknownChannel is wrapped by Validate for a name no channel is stored
// under.
var ErrUnknownChannel = errors.New("no notification channel has that name")

// Validate refuses a channel list an alert cannot send to: too many entries,
// or a name no channel is stored under. A channel that exists but is disabled
// is accepted, as it is everywhere else an operator names one: enabling it
// later should not mean re-entering it here.
func Validate(ctx context.Context, store notification.ChannelStore, names []string) error {
	if len(names) > MaxChannels {
		return fmt.Errorf("an alert names at most %d channels, not %d", MaxChannels, len(names))
	}
	if len(names) == 0 {
		return nil
	}
	if store == nil {
		return ErrNoChannelStore
	}
	for _, name := range names {
		_, err := store.Get(ctx, name)
		if errors.Is(err, notifychannel.ErrChannelNotFound) {
			return fmt.Errorf("channel %q: %w", name, ErrUnknownChannel)
		}
		if err != nil {
			return fmt.Errorf("reading channel %q: %w", name, err)
		}
	}
	return nil
}

// ValidateRouting refuses a routing naming a persona known does not report
// or a channel no channel is stored under. Its bounds and addresses are
// checked by notification.RoutingInput.Apply. known nil refuses any persona.
func ValidateRouting(ctx context.Context, store notification.ChannelStore, known func(persona string) bool, r notification.Routing) error {
	for _, name := range r.Personas {
		if known == nil || !known(name) {
			return fmt.Errorf("persona %q: %w", name, ErrUnknownPersona)
		}
	}
	return Validate(ctx, store, r.Channels)
}

// ErrUnknownPersona is wrapped by ValidateRouting for a name no persona has.
var ErrUnknownPersona = errors.New("no persona has that name")
