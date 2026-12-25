package notification

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// channelEnqueuer builds an Enqueuer over the package's existing fakes, with
// a fixed clock so a digest row's schedule is assertable.
func channelEnqueuer(t *testing.T, prefs map[string]Prefs) (*Enqueuer, *fakeQueueStore) {
	t.Helper()
	queue := &fakeQueueStore{}
	e := NewEnqueuer(&fakePrefsStore{prefs: prefs}, queue, DailyAt{Hour: 13})
	e.now = func() time.Time { return time.Date(2026, 9, 20, 9, 0, 0, 0, time.UTC) }
	t.Cleanup(e.Close)
	return e, queue
}

func TestNotifyChannel_HTTPKindWritesOneRowAddressedToTheChannel(t *testing.T) {
	e, queue := channelEnqueuer(t, nil)
	ch := Channel{
		Name: "ops", Kind: ChannelKindMattermost, Enabled: true, Mode: ChannelModeImmediate,
		Connection: "chat-bot", Target: "C1",
	}
	doc := Document{Title: "Threshold crossed", Body: "queue depth 812", Link: "https://x.example.com/r/1"}

	res, err := e.NotifyChannel(context.Background(), ChannelSend{Channel: ch, Actor: "alice@example.com", Document: doc})
	if err != nil {
		t.Fatalf("NotifyChannel: %v", err)
	}
	if res.Queued != 1 {
		t.Fatalf("queued = %d, want 1", res.Queued)
	}
	rows := queue.enqueued
	if len(rows) != 1 {
		t.Fatalf("wrote %d rows, want 1", len(rows))
	}
	n := rows[0]
	if n.Recipient != "channel:ops" {
		t.Errorf("Recipient = %q, want channel:ops", n.Recipient)
	}
	if n.Channel != "ops" {
		t.Errorf("Channel = %q, want ops; the worker claims on this column", n.Channel)
	}
	if n.Category != CategoryChannel || n.Payload.Kind != KindChannel {
		t.Errorf("category/kind = %q/%q, want %q/%q", n.Category, n.Payload.Kind, CategoryChannel, KindChannel)
	}
	if n.Payload.Document == nil {
		t.Fatal("the row carries no document, so the worker has nothing to post")
	}
	if n.Payload.Document.Title != doc.Title || n.Payload.Document.Body != doc.Body {
		t.Errorf("document = %+v, want the one that was sent", *n.Payload.Document)
	}
	if n.Digest {
		t.Error("an immediate channel produced a digest row")
	}
}

func TestNotifyChannel_EmailKindFansOutPerRecipient(t *testing.T) {
	// One row per person, not one row for the list: a person on an operator's
	// list keeps their own opt-out and their own unsubscribe link.
	e, queue := channelEnqueuer(t, map[string]Prefs{
		"muted@example.com": prefsOff(CategoryChannel),
	})
	ch := Channel{
		Name: "ops-email", Kind: ChannelKindEmail, Enabled: true, Mode: ChannelModeImmediate,
		Recipients: []string{"a@example.com", "b@example.com", "muted@example.com"},
	}

	res, err := e.NotifyChannel(context.Background(), ChannelSend{Channel: ch, Actor: "alice@example.com", Document: Document{Title: "Weekly"}})
	if err != nil {
		t.Fatalf("NotifyChannel: %v", err)
	}
	if res.Queued != 2 {
		t.Fatalf("queued = %d, want 2; the opted-out recipient must not be emailed", res.Queued)
	}
	for _, n := range queue.enqueued {
		if n.Recipient == "muted@example.com" && n.Status != StatusInbox {
			t.Errorf("a recipient who turned channel email off is emailed: %q", n.Status)
		}
		if n.Channel != "ops-email" {
			t.Errorf("Channel = %q; a fanned-out row still names the channel it came from", n.Channel)
		}
		if strings.HasPrefix(n.Recipient, ChannelRecipientPrefix) {
			t.Errorf("Recipient = %q; an email channel's rows are addressed to people", n.Recipient)
		}
	}
}

func TestNotifyChannel_DailyChannelSchedulesADigest(t *testing.T) {
	e, queue := channelEnqueuer(t, nil)
	ch := Channel{
		Name: "digest", Kind: ChannelKindMattermost, Enabled: true, Mode: ChannelModeDaily,
		Connection: "mm", Target: "C1",
	}
	if _, err := e.NotifyChannel(context.Background(), ChannelSend{Channel: ch, Actor: "a@example.com", Document: Document{Title: "t"}}); err != nil {
		t.Fatalf("NotifyChannel: %v", err)
	}
	n := queue.enqueued[0]
	if !n.Digest {
		t.Fatal("a daily channel produced an immediate row")
	}
	want := time.Date(2026, 9, 20, 13, 0, 0, 0, time.UTC)
	if !n.ScheduledFor.Equal(want) {
		t.Errorf("ScheduledFor = %v, want the deployment's digest window %v", n.ScheduledFor, want)
	}
}

func TestNotifyChannel_RecipientsOwnDailyModeStillBatches(t *testing.T) {
	// The channel is immediate, but this person asked for one message a day.
	// Either side's stated choice is enough to batch.
	e, queue := channelEnqueuer(t, map[string]Prefs{
		"daily@example.com": allPrefs(ModeDaily),
	})
	ch := Channel{
		Name: "ops-email", Kind: ChannelKindEmail, Enabled: true, Mode: ChannelModeImmediate,
		Recipients: []string{"daily@example.com", "now@example.com"},
	}
	if _, err := e.NotifyChannel(context.Background(), ChannelSend{Channel: ch, Actor: "a@example.com", Document: Document{Title: "t"}}); err != nil {
		t.Fatalf("NotifyChannel: %v", err)
	}
	for _, n := range queue.enqueued {
		wantDigest := n.Recipient == "daily@example.com"
		if n.Digest != wantDigest {
			t.Errorf("%s: Digest = %v, want %v", n.Recipient, n.Digest, wantDigest)
		}
	}
}

func TestNotifyChannel_RefusesWhatCannotBeDelivered(t *testing.T) {
	tests := []struct {
		name  string
		ch    Channel
		doc   Document
		wants string
	}{
		{
			"a disabled channel",
			Channel{Name: "ops", Kind: ChannelKindMattermost, Connection: "c", Target: "C1", Mode: ChannelModeImmediate},
			Document{Title: "t"},
			"is disabled",
		},
		{
			"a misconfigured channel",
			Channel{Name: "ops", Kind: ChannelKindMattermost, Enabled: true, Mode: ChannelModeImmediate},
			Document{Title: "t"},
			"misconfigured",
		},
		{
			"a chat channel with no target, sent no target",
			Channel{Name: "ops", Kind: ChannelKindSlack, Enabled: true, Mode: ChannelModeImmediate, Connection: "c"},
			Document{Title: "t"},
			"no chat channel of its own",
		},
		{
			"a document with no title",
			Channel{Name: "ops", Kind: ChannelKindMattermost, Enabled: true, Mode: ChannelModeImmediate, Connection: "c", Target: "C1"},
			Document{Body: "orphan"},
			"needs a title",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e, queue := channelEnqueuer(t, nil)
			res, err := e.NotifyChannel(context.Background(), ChannelSend{Channel: tc.ch, Actor: "a@example.com", Document: tc.doc})
			if err == nil {
				t.Fatal("the send was accepted")
			}
			if !strings.Contains(err.Error(), tc.wants) {
				t.Errorf("error %q does not mention %q", err, tc.wants)
			}
			if res.Queued != 0 || len(queue.enqueued) != 0 {
				t.Errorf("a refused send wrote %d rows", len(queue.enqueued))
			}
		})
	}
}

func TestNotifyChannel_AChatChannelWithNoTargetTakesTheDocumentsTarget(t *testing.T) {
	e, queue := channelEnqueuer(t, nil)
	ch := Channel{Name: "ops", Kind: ChannelKindMattermost, Enabled: true, Mode: ChannelModeImmediate, Connection: "c"}
	res, err := e.NotifyChannel(context.Background(), ChannelSend{
		Channel: ch, Actor: "a@example.com", Document: Document{Title: "t", Target: "town-square"},
	})
	if err != nil || res.Queued != 1 || len(queue.enqueued) != 1 {
		t.Fatalf("queued %d rows, err %v; a document naming a target is deliverable", res.Queued, err)
	}
	if got := queue.enqueued[0].Payload.Document.Target; got != "town-square" {
		t.Errorf("the queued document targets %q", got)
	}
}

func TestNotifyChannel_ChargesTheActorLimitOncePerSend(t *testing.T) {
	// The size of an email channel's list is the operator's choice, not the
	// sender's, so a twenty-address channel must not exhaust the budget that
	// bounds the addresses a sender picks.
	e, queue := channelEnqueuer(t, nil)
	recipients := make([]string, MaxChannelRecipients)
	for i := range recipients {
		recipients[i] = string(rune('a'+i)) + "@example.com"
	}
	ch := Channel{
		Name: "big", Kind: ChannelKindEmail, Enabled: true, Mode: ChannelModeImmediate,
		Recipients: recipients,
	}
	res, err := e.NotifyChannel(context.Background(), ChannelSend{Channel: ch, Actor: "sender@example.com", Document: Document{Title: "t"}})
	if err != nil {
		t.Fatalf("NotifyChannel: %v", err)
	}
	if res.Queued != MaxChannelRecipients {
		t.Fatalf("queued = %d, want %d", res.Queued, MaxChannelRecipients)
	}
	if got := len(queue.enqueued); got != MaxChannelRecipients {
		t.Errorf("wrote %d rows, want %d", got, MaxChannelRecipients)
	}
	// A second send of the same size still goes through: one charge, not
	// twenty, so the actor is nowhere near their burst.
	if _, err := e.NotifyChannel(context.Background(), ChannelSend{Channel: ch, Actor: "sender@example.com", Document: Document{Title: "t2"}}); err != nil {
		t.Fatalf("second NotifyChannel: %v", err)
	}
	if got := len(queue.enqueued); got != 2*MaxChannelRecipients {
		t.Errorf("after two sends: %d rows, want %d", got, 2*MaxChannelRecipients)
	}
}

func TestNotifyChannel_APlatformAlertIsChargedToNoActor(t *testing.T) {
	// A leveled alert resends every condition each pass and leaves the
	// repeat window to hold the repeats back. Charged to the channel's name,
	// those repeats spent the budget and dropped the one resolution the
	// channel was owed (#2149). A send with no actor that is not marked as
	// the platform's stays limited: an API key with no email has no address.
	e, queue := channelEnqueuer(t, nil)
	ch := Channel{Name: "ops", Kind: ChannelKindMattermost, Enabled: true, Mode: ChannelModeImmediate, Connection: "chat-bot", Target: "C1"}
	for i := range actorBurst + 5 {
		res, err := e.NotifyChannel(context.Background(), ChannelSend{Channel: ch, Platform: true, Document: Document{Title: fmt.Sprintf("a%d", i)}})
		if err != nil || res.Queued != 1 {
			t.Fatalf("platform send %d: queued %d, %v", i, res.Queued, err)
		}
	}
	if got := len(queue.enqueued); got != actorBurst+5 {
		t.Fatalf("wrote %d rows, want %d", got, actorBurst+5)
	}
	queued := 0
	for i := range actorBurst + 5 {
		res, err := e.NotifyChannel(context.Background(), ChannelSend{Channel: ch, Document: Document{Title: fmt.Sprintf("u%d", i)}})
		if err != nil {
			t.Fatal(err)
		}
		queued += res.Queued
	}
	if queued >= actorBurst+5 {
		t.Errorf("an unmarked send with no actor bypassed the limit: %d queued", queued)
	}
}

func TestNotifyChannel_NilEnqueuerDropsSilently(t *testing.T) {
	// A deployment with no database wires no enqueuer; every caller of this
	// path is nil-safe by contract.
	var e *Enqueuer
	res, err := e.NotifyChannel(context.Background(), ChannelSend{Channel: Channel{Name: "ops"}, Actor: "a@example.com", Document: Document{Title: "t"}})
	if res.Queued != 0 || err != nil {
		t.Errorf("NotifyChannel on a nil Enqueuer = %d, %v; want 0, nil", res.Queued, err)
	}
}

func TestPrefs_ChannelIsItsOwnCategory(t *testing.T) {
	if DefaultPrefs("a@b.io").ModeFor(CategoryChannel) != ModeImmediate {
		t.Error("a channel notification is not emailed by default")
	}
	if prefsOff(CategoryChannel).ModeFor(CategoryChannel) != ModeOff {
		t.Error("turning channel email off did not stop it")
	}
}

func TestNotifyChannel_ADailyChannelTakesNoTarget(t *testing.T) {
	e, queue := channelEnqueuer(t, nil)
	ch := Channel{Name: "ops", Kind: ChannelKindMattermost, Enabled: true, Mode: ChannelModeDaily, Connection: "c", Target: "own"}
	_, err := e.NotifyChannel(context.Background(), ChannelSend{
		Channel: ch, Actor: "a@example.com", Document: Document{Title: "t", Target: "other"},
	})
	if err == nil || !strings.Contains(err.Error(), "daily bulletin") || len(queue.enqueued) != 0 {
		t.Errorf("a target on a daily channel: err %v, %d rows", err, len(queue.enqueued))
	}
}

// TestNotifyChannel_OptedOutRecipientsAreCounted (#2743): a send that does
// not email a recipient who turned channel email off says how many, on the
// result and on every row it wrote, so the run that sent it can say so; each
// of them still has it in their Inbox (#2906).
func TestNotifyChannel_OptedOutRecipientsAreCounted(t *testing.T) {
	e, queue := channelEnqueuer(t, map[string]Prefs{
		"muted@example.com": allPrefs(ModeOff),
		"quiet@example.com": prefsOff(CategoryChannel),
	})
	ch := Channel{
		Name: "sales", Kind: ChannelKindEmail, Enabled: true, Mode: ChannelModeImmediate,
		Recipients: []string{"a@example.com", "muted@example.com", "quiet@example.com"},
	}
	res, err := e.NotifyChannel(context.Background(), ChannelSend{Channel: ch, Actor: "alice@example.com", Document: Document{Title: "Weekly"}})
	if err != nil {
		t.Fatalf("NotifyChannel: %v", err)
	}
	if res.Queued != 1 || res.OptedOut != 2 {
		t.Fatalf("result = %+v, want 1 queued and 2 opted out", res)
	}
	for _, n := range queue.enqueued {
		if n.Payload.OptedOut != 2 || n.Payload.DeliveryList {
			t.Errorf("row payload = %+v, want opted_out 2 and no delivery list", n.Payload)
		}
	}

	all := ch
	all.Name, all.Recipients = "muted-only", []string{"muted@example.com"}
	res, err = e.NotifyChannel(context.Background(), ChannelSend{Channel: all, Actor: "bob@example.com", Document: Document{Title: "Weekly"}})
	if err != nil || res.Queued != 0 || res.OptedOut != 1 {
		t.Fatalf("a send every recipient opted out of = %+v err %v, want 0 queued and 1 opted out", res, err)
	}
	inbox := 0
	for _, n := range queue.enqueued {
		if n.Status == StatusInbox {
			inbox++
		}
	}
	if inbox != 3 {
		t.Errorf("%d Inbox rows, want one for each opted-out recipient of both sends", inbox)
	}
}

// TestNotifyChannel_ADeliveryListSendsToEveryAddress (#2743): a delivery list
// reads no preferences: an address that turned email off, or asked for a daily
// digest, is sent every message as it is sent, and every row is marked so its
// email carries no unsubscribe.
func TestNotifyChannel_ADeliveryListSendsToEveryAddress(t *testing.T) {
	e, queue := channelEnqueuer(t, map[string]Prefs{
		"muted@client.example":  allPrefs(ModeOff),
		"digest@client.example": allPrefs(ModeDaily),
	})
	ch := Channel{
		Name: "client-feed", Kind: ChannelKindEmail, Enabled: true, Mode: ChannelModeImmediate, DeliveryList: true,
		Recipients: []string{"data@client.example", "muted@client.example", "digest@client.example"},
	}
	res, err := e.NotifyChannel(context.Background(), ChannelSend{Channel: ch, Actor: "alice@example.com", Document: Document{Title: "Weekly export"}})
	if err != nil {
		t.Fatalf("NotifyChannel: %v", err)
	}
	if res.Queued != 3 || res.OptedOut != 0 {
		t.Fatalf("result = %+v, want every address queued", res)
	}
	for _, n := range queue.enqueued {
		if !n.Payload.DeliveryList || n.Digest {
			t.Errorf("row for %s = digest %v delivery list %v, want an immediate delivery-list row", n.Recipient, n.Digest, n.Payload.DeliveryList)
		}
	}
}

// TestNotifyChannel_SaysWhyNothingWasQueued is #2876: a send that queued
// nothing said the actor was over their rate whatever the reason. The result
// carries the reason: undeliverable recipients, the rate, no substrate.
func TestNotifyChannel_SaysWhyNothingWasQueued(t *testing.T) {
	e, _ := channelEnqueuer(t, nil)
	ch := Channel{
		Name: "keys", Kind: ChannelKindEmail, Enabled: true, Mode: ChannelModeImmediate,
		Recipients: []string{"svc@" + syntheticAPIKeyDomain, "bot@" + syntheticAPIKeyDomain},
	}
	res, err := e.NotifyChannel(context.Background(), ChannelSend{Channel: ch, Actor: "alice@example.com", Document: Document{Title: "t"}})
	if err != nil || res.Queued != 0 || res.Undeliverable != 2 || res.RateLimited {
		t.Fatalf("a list of undeliverable addresses = %+v err %v, want 2 undeliverable", res, err)
	}

	limited := Channel{Name: "ops", Kind: ChannelKindMattermost, Enabled: true, Mode: ChannelModeImmediate, Connection: "c", Target: "C1"}
	sawLimit := false
	for i := range actorBurst + 5 {
		res, err := e.NotifyChannel(context.Background(), ChannelSend{Channel: limited, Actor: "busy@example.com", Document: Document{Title: fmt.Sprintf("m%d", i)}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Queued == 0 {
			sawLimit = res.RateLimited
			break
		}
	}
	if !sawLimit {
		t.Error("an actor over their rate queued nothing without saying so")
	}

	var none *Enqueuer
	if res, _ := none.NotifyChannel(context.Background(), ChannelSend{Channel: limited}); !res.Unavailable {
		t.Errorf("no substrate = %+v, want Unavailable", res)
	}
}
