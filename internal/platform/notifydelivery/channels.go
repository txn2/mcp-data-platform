package notifydelivery

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyalert"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// Channels returns the store the operator's channel records live in, or nil
// when the feature is unavailable (no database).
func (h *Handle) Channels() notification.ChannelStore {
	if h == nil {
		return nil
	}
	return h.channels
}

// AlertChannels is how the platform's own alerts reach the people, personas
// and channels an operator names for them (#1724, #2909): this handle's
// channel store and enqueuer, and the persona members SetPersonaMembers
// supplies. Nil-safe: a nil handle yields a nil sender, which sends nothing.
func (h *Handle) AlertChannels() *notifyalert.Sender {
	if h == nil {
		return nil
	}
	return notifyalert.New(h.channels, h.enqueuer, notifyalert.Personas{Known: h.personaKnown, Members: h.personaMembers, Left: h.personLeft})
}

// SetPersonas supplies whether a persona exists and who it reaches when an
// alert is sent to it (#2909). A sender built before it is called reads it
// when it checks or sends.
func (h *Handle) SetPersonas(p notifyalert.Personas) {
	if h == nil {
		return
	}
	h.personasMu.Lock()
	defer h.personasMu.Unlock()
	h.personas = p
}

// currentPersonas is the persona lookups supplied, read under the lock.
func (h *Handle) currentPersonas() notifyalert.Personas {
	h.personasMu.RLock()
	defer h.personasMu.RUnlock()
	return h.personas
}

// personaKnown reports whether a persona exists, by the lookup supplied.
func (h *Handle) personaKnown(name string) bool {
	known := h.currentPersonas().Known
	return known != nil && known(name)
}

// personaMembers is who a persona reaches now, by the lookup supplied.
func (h *Handle) personaMembers(ctx context.Context, name string) []string {
	members := h.currentPersonas().Members
	if members == nil {
		return nil
	}
	return members(ctx, name)
}

// personLeft reports whether a person was set to No access, by the lookup
// supplied.
func (h *Handle) personLeft(email string) bool {
	left := h.currentPersonas().Left
	return left != nil && left(email)
}

// channelActivityReader reads one channel's recent activity.
// notifyqueue.PostgresStore implements it.
type channelActivityReader interface {
	ChannelActivity(ctx context.Context, channel string) (notification.ChannelActivity, error)
}

// ChannelActivity reports what one channel has done recently.
func (h *Handle) ChannelActivity(ctx context.Context, name string) (notification.ChannelActivity, error) {
	if h == nil || h.activity == nil {
		return notification.ChannelActivity{}, errors.New("notification channels unavailable: no database configured")
	}
	return h.activity.ChannelActivity(ctx, name)
}

// testDocument is what a test send delivers: enough for the administrator to
// recognize it in the destination and nothing they would have to clean up.
// What receiving it confirms is said for the channel's kind (#2876): an
// email channel has no connection, credential or target, only a mail server
// and a list.
func testDocument(name, kind string) notification.Document {
	confirms := "Receiving it confirms the channel's connection, credential and target are correct."
	if kind == notification.ChannelKindEmail {
		confirms = "Receiving it confirms the mail server delivers this channel's email to this address."
	}
	return notification.Document{
		Title:  "Test message from the data platform",
		Body:   fmt.Sprintf("This is a test of the %q notification channel. %s", name, confirms),
		Type:   notification.DocumentTest,
		Source: &notification.DocumentSource{Kind: notification.DocumentSourceAdmin},
	}
}

// testDelivery wraps the test document as a delivery with an id of its own,
// so a receiver deduplicating on ids does not discard a second test.
func testDelivery(name string, now time.Time) notification.Delivery {
	return notification.Delivery{
		ID:         fmt.Sprintf("ntf_test_%d", now.UnixNano()),
		OccurredAt: now,
		Document:   testDocument(name, ""),
	}
}

// SendChannelTest delivers a test message to one channel immediately and
// reports what its upstream said.
//
// It bypasses the queue deliberately, and unlike every other send in this
// package that is not a shortcut but the point: an administrator pressing
// "send test" is asking whether this configuration works, so the answer has to
// be the transport's own, now, in the response they are waiting on. A queued
// test would report only that a row was written, which is the one thing never
// in doubt.
//
// A disabled channel is still tested: the administrator is configuring it, and
// refusing to test until it is enabled would mean enabling it untested.
func (h *Handle) SendChannelTest(ctx context.Context, name string) error {
	if h == nil {
		return errors.New("notification channels unavailable: no database configured")
	}
	ch, err := h.channels.Get(ctx, name)
	if err != nil {
		return fmt.Errorf("reading channel %q: %w", name, err)
	}
	if ch.Kind == notification.ChannelKindEmail {
		return h.sendChannelTestEmails(ctx, *ch)
	}
	if h.channelSenders == nil {
		return errors.New("channel delivery is unavailable: no api gateway is wired to reach a channel's connection")
	}
	sendCtx, cancel := context.WithTimeout(ctx, channelTestTimeout)
	defer cancel()
	if err := h.channelSenders.Send(sendCtx, *ch, testDelivery(name, time.Now().UTC())); err != nil {
		return fmt.Errorf("channel %q: %w", name, err)
	}
	return nil
}

// ChatTargets are the chat channels the bot of a connection is in, for a
// channel that is being written and may not be saved (#3505).
func (h *Handle) ChatTargets(ctx context.Context, kind, connection string) ([]notification.ChatTarget, error) {
	if h == nil || h.channelSenders == nil {
		return nil, errors.New("no api gateway is wired to reach a chat service")
	}
	found, err := h.channelSenders.Targets(ctx, notification.Channel{Kind: kind, Connection: connection})
	if err != nil {
		return nil, fmt.Errorf("the chat channels of %q: %w", connection, err)
	}
	return found, nil
}

// channelTestTimeout bounds a test send. It is shorter than a connection's own
// call timeout because an administrator is watching the response: an upstream
// that has not answered in this long has answered the question.
const channelTestTimeout = 20 * time.Second

// sendChannelTestEmails delivers the test to each address on an email
// channel's list through the mail server, reporting the first failure.
//
// It sends to every recipient rather than to the first: the list is what is
// being tested, and one bad address among twenty is exactly the defect a test
// exists to surface.
func (h *Handle) sendChannelTestEmails(ctx context.Context, ch notification.Channel) error {
	doc := testDocument(ch.Name, ch.Kind)
	sent := 0
	for _, addr := range ch.Recipients {
		to := notification.NormalizeAddress(addr)
		if !notification.Deliverable(to) {
			// The queue writes such an address no row; the test does not
			// report it reached (#2876).
			continue
		}
		if err := h.SendDocumentEmail(ctx, to, doc); err != nil {
			return fmt.Errorf("channel %q recipient %s: %w", ch.Name, to, err)
		}
		sent++
	}
	if sent == 0 {
		return fmt.Errorf("channel %q has no recipient mail can be sent to, so nothing was sent", ch.Name)
	}
	return nil
}

// SendDocumentEmail renders one document as a branded email and sends it
// directly, outside the queue. It is the transactional counterpart of a
// queued channel row, used by the admin test send.
func (h *Handle) SendDocumentEmail(ctx context.Context, to string, doc notification.Document) error {
	if h == nil {
		return errors.New("notifications unavailable: no database configured")
	}
	settings, err := h.smtpSettings(ctx)
	if err != nil {
		return err
	}
	email, err := h.renderer.Render([]notification.Notification{{
		Recipient: to,
		Category:  notification.CategoryChannel,
		Payload: notification.Payload{
			Kind:      notification.KindChannel,
			ItemTitle: doc.Title,
			Link:      doc.Link,
			Document:  &doc,
		},
	}})
	if err != nil {
		return fmt.Errorf("rendering channel email: %w", err)
	}
	if err := h.sender.Send(ctx, *settings, *email); err != nil {
		return fmt.Errorf("sending channel email: %w", err)
	}
	return nil
}
