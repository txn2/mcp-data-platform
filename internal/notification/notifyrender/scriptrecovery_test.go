package notifyrender

import (
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// recoveredNotification is the alert a nightly report that failed three runs
// raises when the fourth succeeds.
func recoveredNotification() notification.Notification {
	since := time.Date(2026, 10, 11, 1, 5, 0, 0, time.UTC)
	return notification.Notification{
		Recipient: "jane@b.io",
		Payload: notification.Payload{
			Trigger: "schedule",
			Kind:    notification.KindScriptRun, ItemID: "dpx_4", ItemTitle: "daily-sales",
			Link: "https://p.example.com/portal/automations/s/runs/dpx_4",
			Recovery: &notification.ScriptRecovery{
				FailedRuns: 3, FailingSince: since, RecoveredAt: since.Add(2*time.Hour + 15*time.Minute),
				OpeningRunID: "dpx_1", OpeningCause: "upstream", OpeningError: "Error: timeout",
				OpeningLink: "https://p.example.com/portal/automations/s/runs/dpx_1",
			},
		},
	}
}

// TestScriptRecovery is #2041's recovered email: it says the automation
// recovered, names the run that succeeded and the failed run that began it,
// how many failed and for how long, and claims nothing about the work.
func TestScriptRecovery(t *testing.T) {
	n := recoveredNotification()
	if got := scriptRunSubject(n.Payload); got != `The scheduled automation "daily-sales" recovered` {
		t.Errorf("subject = %q", got)
	}
	body := scriptRunBody(n.Payload)
	for _, want := range []string{
		"Run dpx_4 of this automation succeeded.",
		"It had been failing since 2026-10-11 01:05 UTC, for 2 hours 15 minutes, and 3 runs failed in that time.",
		"The first failed run was dpx_1.",
		"does not redo what the failed runs left undone",
		"Cause: upstream\nFailure: Error: timeout\nFirst failed run: https://p.example.com/portal/automations/s/runs/dpx_1",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "did not finish") {
		t.Error("a recovery is not worded as a failure")
	}

	bare := notification.Payload{Kind: notification.KindScriptRun, Trigger: "schedule", Recovery: &notification.ScriptRecovery{FailedRuns: 1, OpeningRunID: "r"}}
	if got := scriptRunSubject(bare); got != "A scheduled automation recovered" {
		t.Errorf("bare subject = %q", got)
	}
	if got := scriptRunBody(bare); !strings.HasPrefix(got, "A run of this automation succeeded.") || !strings.Contains(got, "and 1 run failed") || strings.Contains(got, "Cause:") {
		t.Errorf("bare body = %q", got)
	}

	email, err := testRenderer(t).Render([]notification.Notification{n})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(email.Subject, "recovered") || !strings.Contains(email.Text, "dpx_1") || !strings.Contains(email.HTML, "dpx_1") {
		t.Errorf("rendered email: subject %q", email.Subject)
	}
}

// TestScriptRunBody_SaysFurtherFailuresAreHeld: the failure alert tells its
// reader they will hear once more, when it recovers, in words that hold for
// a chat channel too, and only where the incident holds the repeats (#2876).
func TestScriptRunBody_SaysFurtherFailuresAreHeld(t *testing.T) {
	p := scriptRunNotification().Payload
	const held = "Further failed runs are not announced while it keeps failing"
	if body := scriptRunBody(p); !strings.Contains(body, held) || strings.Contains(body, "emailed") {
		t.Errorf("body = %s", body)
	}
	p.Held = false
	if body := scriptRunBody(p); strings.Contains(body, held) {
		t.Errorf("with no incident every failure is told, so none is promised held: %s", body)
	}
}

func TestFailingFor(t *testing.T) {
	for d, want := range map[time.Duration]string{
		30 * time.Second:              "less than a minute",
		time.Minute:                   "1 minute",
		5 * time.Minute:               "5 minutes",
		time.Hour:                     "1 hour",
		3 * time.Hour:                 "3 hours",
		time.Hour + time.Minute:       "1 hour 1 minute",
		26*time.Hour + 59*time.Second: "26 hours",
	} {
		if got := failingFor(d); got != want {
			t.Errorf("failingFor(%v) = %q; want %q", d, got, want)
		}
	}
}
