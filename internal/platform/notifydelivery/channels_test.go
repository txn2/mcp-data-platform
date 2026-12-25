package notifydelivery

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyalert"
	"github.com/txn2/mcp-data-platform/internal/notification/notifychannel"
	"github.com/txn2/mcp-data-platform/internal/notification/notifypost"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyworker"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/notification/smtp"
)

// stubChannels serves channel records for the test send.
type stubChannels struct {
	channels map[string]notification.Channel
	err      error
}

func (s *stubChannels) List(context.Context) ([]notification.Channel, error) {
	return nil, s.err
}

func (s *stubChannels) Get(_ context.Context, name string) (*notification.Channel, error) {
	if s.err != nil {
		return nil, s.err
	}
	ch, ok := s.channels[name]
	if !ok {
		return nil, notifychannel.ErrChannelNotFound
	}
	return &ch, nil
}

func (*stubChannels) Set(context.Context, notification.Channel) error { return nil }
func (*stubChannels) Delete(context.Context, string) error            { return nil }

// enabledSMTP is a mail server ready to send.
func enabledSMTP() *fakeSettings {
	return &fakeSettings{settings: &smtp.Settings{
		Enabled: true, Host: "smtp.example.com", Port: 587, From: "p@example.com",
	}}
}

func TestChannels_NilSafe(t *testing.T) {
	var h *Handle
	if h.Channels() != nil {
		t.Error("a nil handle returned a channel store")
	}
	if err := h.SendChannelTest(context.Background(), "ops"); err == nil {
		t.Error("a nil handle accepted a test send")
	}
	if err := h.SendDocumentEmail(context.Background(), "a@example.com", notification.Document{Title: "t"}); err == nil {
		t.Error("a nil handle accepted a document email")
	}
}

func TestSendChannelTest_PostsThroughTheKindsTransport(t *testing.T) {
	// The administrator is asking whether this configuration works, so the
	// answer has to be the transport's own -- which means the send bypasses
	// the queue.
	posted := 0
	h := &Handle{
		channels: &stubChannels{channels: map[string]notification.Channel{
			"ops": {
				Name: "ops", Kind: notification.ChannelKindMattermost, Enabled: true,
				Mode: notification.ChannelModeImmediate, Connection: "c", Target: "C1",
			},
		}},
		channelSenders: notifypost.NewSenders(func(string) (notifypost.Upstream, error) {
			posted++
			return nil, errors.New("upstream unreachable in this test")
		}, ""),
	}
	err := h.SendChannelTest(context.Background(), "ops")
	if err == nil {
		t.Fatal("the test reported success though the upstream refused")
	}
	if !strings.Contains(err.Error(), "ops") {
		t.Errorf("error %q does not name the channel", err)
	}
	if posted != 1 {
		t.Errorf("the transport was reached %d times, want 1", posted)
	}
}

func TestSendChannelTest_DisabledChannelIsStillTested(t *testing.T) {
	// An administrator is configuring it; refusing to test until it is
	// enabled would mean enabling it untested.
	reached := false
	h := &Handle{
		channels: &stubChannels{channels: map[string]notification.Channel{
			"ops": {
				Name: "ops", Kind: notification.ChannelKindWebhook, Enabled: false,
				Mode: notification.ChannelModeImmediate, Connection: "c",
			},
		}},
		channelSenders: notifypost.NewSenders(func(string) (notifypost.Upstream, error) {
			reached = true
			return nil, errors.New("unreachable")
		}, ""),
	}
	_ = h.SendChannelTest(context.Background(), "ops")
	if !reached {
		t.Error("a disabled channel was not tested")
	}
}

func TestSendChannelTest_AbsentChannel(t *testing.T) {
	h := &Handle{channels: &stubChannels{channels: map[string]notification.Channel{}}}
	err := h.SendChannelTest(context.Background(), "gone")
	if err == nil || !strings.Contains(err.Error(), "gone") {
		t.Errorf("err = %v, want a failure naming the channel", err)
	}
}

func TestSendChannelTest_ChatKindWithoutAGateway(t *testing.T) {
	// A deployment whose api gateway is not wired cannot reach a chat
	// channel's connection, and says so rather than failing obscurely.
	h := &Handle{channels: &stubChannels{channels: map[string]notification.Channel{
		"ops": {Name: "ops", Kind: notification.ChannelKindMattermost, Enabled: true, Connection: "c", Target: "C1"},
	}}}
	err := h.SendChannelTest(context.Background(), "ops")
	if err == nil || !strings.Contains(err.Error(), "api gateway") {
		t.Errorf("err = %v, want a statement that no gateway is wired", err)
	}
}

func TestSendChannelTest_EmailKindSendsToEveryRecipient(t *testing.T) {
	// The list is what is being tested, and one bad address among twenty is
	// exactly the defect a test exists to surface.
	sender := &captureSender{}
	h := &Handle{
		channels: &stubChannels{channels: map[string]notification.Channel{
			"ops-email": {
				Name: "ops-email", Kind: notification.ChannelKindEmail, Enabled: true,
				Mode:       notification.ChannelModeImmediate,
				Recipients: []string{"a@example.com", "b@example.com"},
			},
		}},
		settings: enabledSMTP(),
		renderer: testRenderer(t),
		sender:   sender,
	}
	if err := h.SendChannelTest(context.Background(), "ops-email"); err != nil {
		t.Fatalf("SendChannelTest: %v", err)
	}
	if len(sender.sent) != 2 {
		t.Fatalf("sent %d emails, want one per recipient", len(sender.sent))
	}
	if sender.sent[0].To != "a@example.com" || sender.sent[1].To != "b@example.com" {
		t.Errorf("recipients = %q, %q", sender.sent[0].To, sender.sent[1].To)
	}
	if !strings.Contains(sender.sent[0].Subject, "Test message") {
		t.Errorf("subject = %q, want the test document's title", sender.sent[0].Subject)
	}
}

func TestSendChannelTest_EmailKindReportsTheFirstFailure(t *testing.T) {
	h := &Handle{
		channels: &stubChannels{channels: map[string]notification.Channel{
			"ops-email": {
				Name: "ops-email", Kind: notification.ChannelKindEmail, Enabled: true,
				Recipients: []string{"a@example.com"},
			},
		}},
		settings: enabledSMTP(),
		renderer: testRenderer(t),
		sender:   &captureSender{err: errors.New("mailbox full")},
	}
	err := h.SendChannelTest(context.Background(), "ops-email")
	if err == nil || !strings.Contains(err.Error(), "a@example.com") {
		t.Errorf("err = %v, want a failure naming the recipient", err)
	}
}

func TestSendDocumentEmail_RendersTheDocumentAsABrandedEmail(t *testing.T) {
	sender := &captureSender{}
	h := &Handle{settings: enabledSMTP(), renderer: testRenderer(t), sender: sender}
	doc := notification.Document{
		Title: "Weekly report", Body: "Revenue rose 4%.",
		Link: "https://portal.example.com/portal/assets/a1",
	}
	if err := h.SendDocumentEmail(context.Background(), "reader@example.com", doc); err != nil {
		t.Fatalf("SendDocumentEmail: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d emails, want 1", len(sender.sent))
	}
	email := sender.sent[0]
	if email.Subject != "Weekly report" {
		t.Errorf("subject = %q, want the document's own title", email.Subject)
	}
	if !strings.Contains(email.Text, "Revenue rose 4%.") {
		t.Errorf("the body did not reach the message: %q", email.Text)
	}
	if !strings.Contains(email.HTML, doc.Link) {
		t.Error("the link did not reach the message")
	}
}

func TestSendDocumentEmail_ReportsAnUnusableMailServer(t *testing.T) {
	h := &Handle{
		settings: &fakeSettings{err: smtp.ErrNotFound},
		renderer: testRenderer(t), sender: &captureSender{},
	}
	if err := h.SendDocumentEmail(context.Background(), "a@example.com", notification.Document{Title: "t"}); err == nil {
		t.Error("a document was reported sent with no mail server configured")
	}
}

func TestTestDocument_NamesTheChannel(t *testing.T) {
	doc := testDocument("ops", notification.ChannelKindSlack)
	if doc.Title == "" {
		t.Error("the test document has no title")
	}
	if !strings.Contains(doc.Body, "ops") || !strings.Contains(doc.Body, "connection, credential and target") {
		t.Errorf("the test document does not name the channel and what it confirms: %q", doc.Body)
	}
	// #2876: an email channel has no connection, credential or target.
	if email := testDocument("ops", notification.ChannelKindEmail); strings.Contains(email.Body, "credential") || !strings.Contains(email.Body, "mail server") {
		t.Errorf("an email channel's test speaks of what it does not have: %q", email.Body)
	}
}

// TestSendChannelTest_AnEmailChannelWithNoDeliverableRecipientFails is #2876:
// a test of a list holding only addresses mail cannot be sent to reported
// success with nothing sent.
func TestSendChannelTest_AnEmailChannelWithNoDeliverableRecipientFails(t *testing.T) {
	sender := &captureSender{}
	h := &Handle{
		channels: &stubChannels{channels: map[string]notification.Channel{
			"keys": {Name: "keys", Kind: notification.ChannelKindEmail, Enabled: true, Recipients: []string{"svc@apikey.local"}},
		}},
		settings: enabledSMTP(), renderer: testRenderer(t), sender: sender,
	}
	err := h.SendChannelTest(context.Background(), "keys")
	if err == nil || !strings.Contains(err.Error(), "no recipient mail can be sent to") {
		t.Errorf("err = %v, want the test to fail naming why", err)
	}
	if len(sender.sent) != 0 {
		t.Errorf("sent %d emails to an undeliverable address", len(sender.sent))
	}
}

func TestChannelActivity_UnavailableWithoutADatabase(t *testing.T) {
	var h *Handle
	if _, err := h.ChannelActivity(context.Background(), "ops"); err == nil {
		t.Error("a nil handle reported activity")
	}
	if _, err := (&Handle{}).ChannelActivity(context.Background(), "ops"); err == nil {
		t.Error("a handle with no store reported activity")
	}
}

type activityStub struct{ got string }

func (s *activityStub) ChannelActivity(_ context.Context, name string) (notification.ChannelActivity, error) {
	s.got = name
	return notification.ChannelActivity{SentLastHour: 3}, nil
}

func TestChannelActivity_ReadsTheQueue(t *testing.T) {
	stub := &activityStub{}
	act, err := (&Handle{activity: stub}).ChannelActivity(context.Background(), "ops")
	if err != nil || act.SentLastHour != 3 || stub.got != "ops" {
		t.Errorf("activity = %+v, %v (asked %q)", act, err, stub.got)
	}
}

func TestAlertChannels(t *testing.T) {
	var h *Handle
	if h.AlertChannels() != nil {
		t.Error("a nil handle built a sender")
	}
	if (&Handle{}).AlertChannels() != nil {
		t.Error("a handle with no channel store built a sender")
	}
}

// TestSetPersonas is #2909: the alert sender a handle builds asks the
// persona lookups supplied later, so a sender built at startup knows the
// personas the registry holds when an alert is checked or sent.
func TestSetPersonas(t *testing.T) {
	enq := notification.NewEnqueuer(nil, nil, notification.DailyAt{Hour: 13})
	t.Cleanup(enq.Close)
	h := &Handle{channels: &stubChannels{}, enqueuer: enq}
	sender := h.AlertChannels()
	if sender == nil {
		t.Fatal("a handle with an enqueuer built no sender")
	}
	ctx := context.Background()
	to := notification.Routing{Personas: []string{"ops"}}
	if err := sender.Check(ctx, to); err == nil {
		t.Error("a persona was accepted before any lookup was supplied")
	}
	if got := sender.People(ctx, to); len(got) != 0 {
		t.Errorf("people before any lookup = %v", got)
	}
	h.SetPersonas(notifyalert.Personas{
		Known:   func(name string) bool { return name == "ops" },
		Members: func(context.Context, string) []string { return []string{"ana@example.com"} },
	})
	if err := sender.Check(ctx, to); err != nil {
		t.Errorf("a known persona refused: %v", err)
	}
	if got := sender.People(ctx, to); strings.Join(got, ",") != "ana@example.com" {
		t.Errorf("people = %v", got)
	}
	(*Handle)(nil).SetPersonas(notifyalert.Personas{})
}

// TestPurgeInterval is MCP_PLATFORM_NOTIFY_PURGE_INTERVAL: a positive Go
// duration, and the default (zero) for anything else.
func TestPurgeInterval(t *testing.T) {
	for raw, want := range map[string]time.Duration{
		"":     0,
		"5s":   5 * time.Second,
		"2m":   2 * time.Minute,
		"soon": 0,
		"-5s":  0,
		"0s":   0,
		"5s\n": 0,
	} {
		if got := PurgeInterval(raw); got != want {
			t.Errorf("PurgeInterval(%q) = %v, want %v", raw, got, want)
		}
	}
}

// TestInboxRetention is notifications.inbox_retention_days (#2906): unset or
// below one day is the default, and a set number of days is kept.
func TestInboxRetention(t *testing.T) {
	days := func(n int) *int { return &n }
	for _, tc := range []struct {
		set  *int
		want time.Duration
	}{
		{nil, notifyworker.DefaultInboxRetention},
		{days(0), notifyworker.DefaultInboxRetention},
		{days(14), 14 * 24 * time.Hour},
	} {
		if got := InboxRetention(tc.set); got != tc.want {
			t.Errorf("InboxRetention(%v) = %v, want %v", tc.set, got, tc.want)
		}
	}
}
