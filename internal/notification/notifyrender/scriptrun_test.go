package notifyrender

import (
	"fmt"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// scriptRunNotification is the alert a failed nightly report raises.
func scriptRunNotification() notification.Notification {
	return notification.Notification{
		Recipient: "jane@b.io",
		Payload: notification.Payload{
			Kind: notification.KindScriptRun, ItemID: "dpx_1", ItemTitle: "daily-sales", Trigger: "schedule", Held: true,
			Message: "Failure:\nError: division by zero\n\nLast output:\nquerying warehouse",
		},
	}
}

// TestScriptRunSubject pins the line an inbox shows: the script, named, because
// that is what the recipient owns and will go and look at.
func TestScriptRunSubject(t *testing.T) {
	got := scriptRunSubject(scriptRunNotification().Payload)
	if !strings.Contains(got, "daily-sales") || !strings.Contains(got, "failed") {
		t.Errorf("subject must name the script and say it failed, got %q", got)
	}
	if bare := scriptRunSubject(notification.Payload{Kind: notification.KindScriptRun}); bare == "" {
		t.Error("a payload from an older build must still render a meaningful line")
	}
}

// TestScriptRunBody pins that the failure detail is rendered as the platform's
// own prose rather than as a quotation: a backtrace is not something a
// colleague said.
func TestScriptRunBody(t *testing.T) {
	n := scriptRunNotification()
	item := buildItem(n)
	if item.Message != "" {
		t.Error("the failure detail must not render as a quotation")
	}
	for _, want := range []string{"dpx_1", "division by zero", "may succeed", "needs correcting"} {
		if !strings.Contains(item.Body, want) {
			t.Errorf("body must carry %q, got %q", want, item.Body)
		}
	}
	if got := Subject(n); !strings.Contains(got, "daily-sales") {
		t.Errorf("the shared summary line must name the script, got %q", got)
	}
}

// TestScriptRunBodyByCause holds #1859 and #1935: only a script failure that
// has repeated the same way tells the owner to correct the script. One script
// failure says the next run may succeed, since what the script reacted to may
// have been outside it; an upstream or a declared temporary failure says the
// next run should; the memory causes say how to hold less.
func TestScriptRunBodyByCause(t *testing.T) {
	cases := map[string]struct {
		cause       string
		repeats     int
		want, never string
	}{
		"upstream":                   {"upstream", 0, "unavailable or answered with an error", "needs correcting"},
		"upstream, repeated":         {"upstream", 4, "failed 4 runs in a row", "needs correcting"},
		"transient":                  {"transient", 1, "reported this failure as temporary", "needs correcting"},
		"memory":                     {"memory", 0, "append=True", "needs correcting"},
		"worker_lost":                {"worker_lost", 0, "stopped without reporting a result", "needs correcting"},
		"platform":                   {"platform", 0, "nothing in the script to fix", "needs correcting"},
		"state_conflict":             {"state_conflict", 0, "saved its state first", "needs correcting"},
		"script, once":               {"script", 1, "may succeed", "failed 1"},
		"script, twice":              {"script", 2, "may succeed", "runs in a row"},
		"script, repeated":           {"script", 3, "failed 3 runs in a row the same way, so the script needs correcting", "may succeed"},
		"no cause reads as a script": {"", 0, "may succeed", "the same way, so"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			n := scriptRunNotification()
			n.Payload.Cause = tc.cause
			n.Payload.Repeats = tc.repeats
			body := buildItem(n).Body
			if !strings.Contains(body, tc.want) {
				t.Errorf("body does not say %q: %s", tc.want, body)
			}
			if strings.Contains(body, tc.never) {
				t.Errorf("body says %q: %s", tc.never, body)
			}
			if strings.Contains(body, "fails the same way") {
				t.Errorf("body promises the same inputs fail the same way (#1935): %s", body)
			}
		})
	}
}

// TestScriptRunRendersThroughTheRealTemplates pins that the alert survives the
// renderer end to end, which is what a queue row written by this build and
// delivered by the send worker actually does.
func TestScriptRunRendersThroughTheRealTemplates(t *testing.T) {
	email, err := testRenderer(t).Render([]notification.Notification{scriptRunNotification()})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(email.Subject, "daily-sales") {
		t.Errorf("subject = %q", email.Subject)
	}
	if !strings.Contains(email.HTML, "division by zero") || !strings.Contains(email.Text, "division by zero") {
		t.Error("both bodies must carry the failure")
	}
}

// TestScriptRunSubject_SpeaksOfAutomations pins the section's name in the
// inbox (#1912): the recipient owns an automation, whose kind is a script.
func TestScriptRunSubject_SpeaksOfAutomations(t *testing.T) {
	if got := scriptRunSubject(notification.Payload{Kind: notification.KindScriptRun, Trigger: "schedule"}); got != "A scheduled automation failed" {
		t.Errorf("bare subject = %q", got)
	}
	if got := scriptRunSubject(notification.Payload{Kind: notification.KindScriptRun}); got != "An automation failed" {
		t.Errorf("a row with no trigger names neither = %q", got)
	}
	if got := scriptRunSubject(scriptRunNotification().Payload); got != `The scheduled automation "daily-sales" failed` {
		t.Errorf("titled subject = %q", got)
	}
}

// TestScriptRun_AnEventRunIsNotCalledScheduled is #2876: a run an event
// started (#2332) was told as a scheduled one, and promised the next
// scheduled run.
func TestScriptRun_AnEventRunIsNotCalledScheduled(t *testing.T) {
	p := scriptRunNotification().Payload
	p.Trigger = "event"
	if got := scriptRunSubject(p); got != `The event automation "daily-sales" failed` {
		t.Errorf("subject = %q", got)
	}
	body := scriptRunBody(p)
	if !strings.HasPrefix(body, "The platform ran this automation for an event its webhook source received") {
		t.Errorf("body = %s", body)
	}
	for _, cause := range []string{"", "script", "upstream", "transient", "memory", "worker_lost", "platform", "state_conflict", "refused"} {
		p.Cause = cause
		if b := scriptRunBody(p); strings.Contains(b, "schedule") {
			t.Errorf("cause %q: an event run's alert speaks of a schedule: %s", cause, b)
		}
	}
}

// TestScriptRun_EveryCauseHasItsOwnSentence is #2876: a refused run read
// "The script raised this failure". Every cause internal/runstate declares
// says something of its own, and one it does not is named as it is.
func TestScriptRun_EveryCauseHasItsOwnSentence(t *testing.T) {
	causes := declaredStrings(t, "../../runstate/runstate.go", "Cause")
	if len(causes) < 8 {
		t.Fatalf("read %d causes from internal/runstate; the parse is wrong", len(causes))
	}
	seen := map[string]string{}
	for _, cause := range causes {
		got := scriptRunCauseSentence(cause, 0)
		if got == fmt.Sprintf("It failed with cause %q.", cause) {
			t.Errorf("cause %q has no sentence of its own", cause)
		}
		if other, dup := seen[got]; dup && cause != "script" && other != "script" {
			t.Errorf("causes %q and %q read the same", cause, other)
		}
		seen[got] = cause
	}
	if got := scriptRunCauseSentence("refused", 5); strings.Contains(got, "script raised") || strings.Contains(got, "fix it") {
		t.Errorf("a refused run is the platform's refusal, never the script's fault: %q", got)
	}
	if got := scriptRunCauseSentence("from_a_newer_build", 0); got != `It failed with cause "from_a_newer_build".` {
		t.Errorf("unknown cause = %q", got)
	}
}

// TestScriptRunAlert_ARunAnApprovalStarted says what started it (#2438).
func TestScriptRunAlert_ARunAnApprovalStarted(t *testing.T) {
	p := scriptRunNotification().Payload
	p.Trigger = "approval"
	if got := scriptRunSubject(p); got != `The approved automation "daily-sales" failed` {
		t.Errorf("subject = %q", got)
	}
	if got := scriptRunBody(p); !strings.HasPrefix(got, "The platform started this run when what the automation planned was approved") {
		t.Errorf("body = %q", got)
	}
}
