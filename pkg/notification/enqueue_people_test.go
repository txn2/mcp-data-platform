package notification

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// messageRows is one message's rows, all sharing one document as a careless
// caller would write them.
func messageRows(addrs ...string) []Notification {
	doc := &Document{Title: "Weekly", Link: "https://x.example.com/portal/assets/ast_1"}
	out := make([]Notification, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, Notification{Recipient: a, Payload: Payload{Kind: KindMessage, Link: doc.Link, Document: doc}})
	}
	return out
}

func danaGate() ChannelGate {
	return ChannelGate{Channel: "person:dana@example.com:", Sender: "dana@example.com", MaxPerHour: 100}
}

func TestNotifyMessage_EachRowIsEmailedAsThePersonChose(t *testing.T) {
	e, queue := channelEnqueuer(t, map[string]Prefs{
		"priya@example.com": {Categories: map[string]string{CategoryMessage: ModeDaily}},
		"sam@example.com":   prefsOff(CategoryMessage),
	})
	res, err := e.NotifyMessage(context.Background(), danaGate(), messageRows("dana@example.com", "priya@example.com", "sam@example.com"))
	if err != nil || res.Queued != 3 {
		t.Fatalf("res %+v err %v, want three rows, the sender's among them", res, err)
	}
	now, daily, off := queue.enqueued[0], queue.enqueued[1], queue.enqueued[2]
	if now.Category != CategoryMessage || now.Status != StatusPending || now.Digest {
		t.Errorf("immediate row = %+v", now)
	}
	if daily.Status != StatusPending || !daily.Digest || off.Status != StatusInbox {
		t.Errorf("daily and off rows = %+v, %+v", daily, off)
	}
}

func TestNotifyMessage_WritesNothingWhenRefused(t *testing.T) {
	var none *Enqueuer
	if res, err := none.NotifyMessage(context.Background(), danaGate(), messageRows("a@example.com")); err != nil || !res.Unavailable {
		t.Errorf("nil enqueuer = %+v, %v", res, err)
	}
	e, queue := channelEnqueuer(t, nil)
	queue.gateErr = ErrChannelOverCap
	if _, err := e.NotifyMessage(context.Background(), danaGate(), messageRows("a@example.com")); !errors.Is(err, ErrChannelOverCap) {
		t.Errorf("over the cap = %v", err)
	}
	queue.gateErr, queue.gateOutcome = nil, ChannelOutcome{Suppressed: true}
	res, err := e.NotifyMessage(context.Background(), danaGate(), messageRows("a@example.com"))
	if err != nil || !res.Suppressed || res.Queued != 0 {
		t.Errorf("a repeat = %+v, %v; want it held back", res, err)
	}
	limited := false
	for range actorBurst + 1 {
		res, err := e.NotifyMessage(context.Background(), danaGate(), messageRows("a@example.com"))
		if err != nil {
			t.Fatal(err)
		}
		limited = limited || res.RateLimited
	}
	if !limited {
		t.Error("a sender is not held to the enqueue rate")
	}
	bad := NewEnqueuer(&fakePrefsStore{err: errors.New("down")}, &fakeQueueStore{}, DailyAt{Hour: 13})
	t.Cleanup(bad.Close)
	if _, err := bad.NotifyMessage(context.Background(), danaGate(), messageRows("a@example.com")); err == nil {
		t.Error("an unreadable preference was guessed")
	}
}

func TestNotifyMessage_TheGuardDecidesEachLink(t *testing.T) {
	SetGuard(func(_ context.Context, recipient string, p Payload) (string, bool) {
		if recipient == "priya@example.com" {
			return "https://x.example.com/portal/inbox", true
		}
		return p.Link, true
	})
	t.Cleanup(func() { SetGuard(nil) })
	e, queue := channelEnqueuer(t, nil)
	if _, err := e.NotifyMessage(context.Background(), danaGate(), messageRows("dana@example.com", "priya@example.com")); err != nil {
		t.Fatal(err)
	}
	dana, priya := queue.enqueued[0].Payload, queue.enqueued[1].Payload
	if !strings.HasSuffix(dana.Link, "/assets/ast_1") || dana.Document.Link != dana.Link {
		t.Errorf("dana's link = %q, document %q", dana.Link, dana.Document.Link)
	}
	if !strings.HasSuffix(priya.Link, "/inbox") || priya.Document.Link != priya.Link {
		t.Errorf("priya's link = %q, document %q; one person's link reached another's row", priya.Link, priya.Document.Link)
	}
}
