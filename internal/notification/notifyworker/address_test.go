package notifyworker

import (
	"context"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// An email goes to the mailbox the person chose, else the one queued (#2883).
func TestWorker_SendsToTheChosenMailbox(t *testing.T) {
	for _, tc := range []struct{ answer, want string }{
		{"dr@example.com", "dr@example.com"},
		{"", "dana@example.com"},
	} {
		queue := &fakeQueueStore{immediate: [][]notification.Notification{{{
			ID: 1, Recipient: "dana@example.com", Attempts: 1,
			Payload: notification.Payload{
				Kind: notification.KindAddressAdded, ItemTitle: "dr@example.com",
				Actor: "ana@example.com", Message: "Dec 1 at 09:15 UTC",
			},
		}}}}
		sender := &fakeSender{}
		w := testWorker(t, queue, &fakeSettingsStore{settings: enabledSettings()}, sender)
		var asked string
		w.cfg.Address = func(_ context.Context, recipient string) string { asked = recipient; return tc.answer }
		_ = w.drain(context.Background())
		sent := sender.sentCopy()
		if len(sent) != 1 || sent[0].To != tc.want || asked != "dana@example.com" {
			t.Fatalf("answer %q: sent %+v, asked about %q; want one email to %s", tc.answer, sent, asked, tc.want)
		}
		if sent[0].Subject != "An address was added to your account" ||
			!strings.Contains(sent[0].Text, "ana@example.com, an administrator, added dr@example.com to your account on Dec 1 at 09:15 UTC.") ||
			!strings.Contains(sent[0].Text, "tell your administrator") {
			t.Errorf("the email does not say what the board says: %q / %q", sent[0].Subject, sent[0].Text)
		}
	}
}
