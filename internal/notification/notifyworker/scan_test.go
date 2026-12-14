package notifyworker

import (
	"context"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/notification/smtp"
)

// refusingLoader refuses every attachment, as a Loader whose scanner did.
type refusingLoader struct{ refusal *filescan.RefusedError }

func (l refusingLoader) Load(context.Context, notification.Attachment) (notification.File, error) {
	return notification.File{}, l.refusal
}

func TestWorker_AnAttachmentTheScannerRefusesIsNotSent(t *testing.T) {
	infected := &filescan.RefusedError{Verdict: filescan.VerdictInfected, Signature: "Bad.File"}
	down := &filescan.RefusedError{Verdict: filescan.VerdictError, Message: "the file scanner could not be reached"}
	for name, tc := range map[string]struct {
		refusal  *filescan.RefusedError
		terminal bool
		want     string
	}{
		"infected":     {infected, true, "attachment 1 was not sent: the file is infected: Bad.File"},
		"scanner down": {down, false, "attachment 1 was not sent: the file was not scanned"},
	} {
		t.Run(name, func(t *testing.T) {
			snd := &recordingSender{}
			w := channelWorker(t, &fakeQueueStore{}, &fakeSettingsStore{}, channels(
				notification.Channel{Name: "ops", Kind: notification.ChannelKindMattermost, Enabled: true}), snd)
			w.cfg.Attachments = refusingLoader{refusal: tc.refusal}

			_, terminal, err := w.deliverToChannel(t.Context(), "ops", []notification.Notification{attachedRow("ops")})
			if err == nil || !strings.Contains(err.Error(), tc.want) || terminal != tc.terminal {
				t.Errorf("a channel: terminal %v, %v", terminal, err)
			}
			terminal, err = w.deliverByEmail(t.Context(), &smtp.Settings{}, []notification.Notification{attachedRow("ops")})
			if err == nil || !strings.Contains(err.Error(), tc.want) || terminal != tc.terminal {
				t.Errorf("an email: terminal %v, %v", terminal, err)
			}
			if len(snd.deliveries) != 0 {
				t.Errorf("posted %+v", snd.deliveries)
			}
		})
	}
}
