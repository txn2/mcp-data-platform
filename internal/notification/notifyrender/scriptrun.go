package notifyrender

import (
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// scriptRunSubject is the subject and heading of a failed run that nobody
// was present for (#1286): a scheduled one, or one an event started (#2332).
// It names the script, because that is what the recipient owns and what they
// will go and look at; the run id is in the body.
//
// A payload with no title still renders a meaningful line: a queue row outlives
// the check that wrote it, so a row enqueued by one build may be delivered by
// another. A row with no trigger predates it and names neither (#2876).
func scriptRunSubject(p notification.Payload) string {
	if p.Recovery != nil {
		return scriptRecoverySubject(p)
	}
	what := automationNoun(p.Trigger)
	if p.ItemTitle == "" {
		return fmt.Sprintf("%s failed", articled(what))
	}
	return fmt.Sprintf("The %s %q failed", what, p.ItemTitle)
}

// Triggers a run alert names (script.TriggerSchedule, runstate.TriggerEvent,
// runstate.TriggerData, runwait.TriggerApproval), spelled here for the reason the causes below are.
const (
	triggerSchedule = "schedule"
	triggerEvent    = "event"
	triggerApproval = "approval"
	triggerData     = "data"
)

// automationNoun is how an alert names the automation by what started the
// run: a scheduled run's, an event run's, a data event run's, or none of them for a row that predates
// the trigger (#2876).
func automationNoun(trigger string) string {
	switch trigger {
	case triggerSchedule:
		return "scheduled automation"
	case triggerEvent:
		return "event automation"
	case triggerData:
		return "data event automation"
	case triggerApproval:
		return "approved automation"
	default:
		return "automation"
	}
}

// articled is noun with its indefinite article, capitalized.
func articled(noun string) string {
	if strings.HasPrefix(noun, "e") || strings.HasPrefix(noun, "a") {
		return "An " + noun
	}
	return "A " + noun
}

// scriptRunOpening is the body's first sentence: what started the run.
func scriptRunOpening(trigger string) string {
	switch trigger {
	case triggerSchedule:
		return "The platform ran this automation on its schedule and the run did not finish."
	case triggerEvent:
		return "The platform ran this automation for an event its webhook source received, and the run did not finish."
	case triggerApproval:
		return "The platform started this run when what the automation planned was approved, and the run did not finish."
	default:
		return "A run of this automation that nobody started by hand did not finish."
	}
}

// scriptRunBody is the alert's prose body: what failed, and what the script had
// printed by then. It renders unquoted (emailItem.Body) because the platform is
// speaking here — the text it carries is a stack trace and a program's own
// output, not something a person wrote.
func scriptRunBody(p notification.Payload) string {
	if p.Recovery != nil {
		return scriptRecoveryBody(p)
	}
	sentences := []string{scriptRunOpening(p.Trigger)}
	if p.ItemID != "" {
		sentences = append(sentences, fmt.Sprintf("Its run is %s.", p.ItemID))
	}
	sentences = append(sentences, scriptRunCauseSentence(p.Cause, p.Repeats))
	if p.Held {
		// Said only where the incident holds the repeats (#2876): with none
		// recorded every failure is told, and the alert also goes to chat
		// channels, so it says notified, not emailed.
		sentences = append(sentences, "Further failed runs are not announced while it keeps failing; "+
			"a run of it that next succeeds is.")
	}
	body := strings.Join(sentences, " ")
	if detail := strings.TrimSpace(p.Message); detail != "" {
		body += "\n\n" + detail
	}
	return body
}

// Causes a script run failure is recorded with (script.Cause*, #1859). They are
// spelled here rather than imported: this package renders what a queue row
// says, and a row names its cause as a string.
const (
	causeUpstream   = "upstream"
	causeTransient  = "transient"
	causeMemory     = "memory"
	causeWorkerLost = "worker_lost"
	causePlatform   = "platform"
	causeState      = "state_conflict"
	causeRefused    = "refused"
	causeScript     = "script"
)

// repeatedFailure is how many runs in a row must fail the same way
// before the alert says the script needs correcting (#1935). A script that
// reads the outside world can fail once and succeed on its next run, so one
// failure is not taken as a defect in the script.
const repeatedFailure = 3

// scriptRunCauseSentence says what the failure means for the owner: whether
// there is something in the script to fix, and whether the next scheduled run
// is expected to go through. An upstream that was unavailable for a moment is
// not a bug (#1859), and neither is one script failure: the script raised it,
// but what it reacted to may have been outside it, so only a failure repeated
// word for word sends the owner to fix the script (#1935). A row with no cause
// predates the field and reads as a script failure.
func scriptRunCauseSentence(cause string, repeats int) string {
	switch cause {
	case causeUpstream:
		return "It failed because a service it called was unavailable or answered with an error: it timed out, " +
			"dropped the connection, kept refusing after the platform waited and retried, or answered the " +
			"script's last call with a server error just before the script stopped. This is usually temporary " +
			"and there is nothing in the script to fix; the next run will try again." + repeatedNote(repeats)
	case causeTransient:
		return "The script reported this failure as temporary, so there is nothing in it to fix yet; the next " +
			"run will try again." + repeatedNote(repeats)
	case causeMemory:
		return "It was stopped for holding more memory than a run is allowed. The next run will stop " +
			"the same way: page the work and export each page (platform.export with append=True), or hold less " +
			"of each result at once."
	case causeWorkerLost:
		return "The worker executing it stopped without reporting a result several times, most often because " +
			"the run used more memory than its replica has, so it is not run again. Page the work and export " +
			"each page, or ask an administrator for more memory."
	case causeState:
		return "Another run of the script saved its state first, so this run's save was refused; the outputs it " +
			"wrote stand, and the next run reads the state the other one saved."
	case causePlatform:
		return "The platform could not execute it: the run's session or the script itself could not be read. " +
			"There is nothing in the script to fix; the next run will try again."
	case causeRefused:
		return "The platform did not run it: the script was disabled, deprecated, superseded or made a library " +
			"after this run was queued, as the failure below says. Nothing in the script failed; runs stop " +
			"until the script is enabled again or its replacement takes over."
	case causeScript, "":
		return scriptCauseSentence(repeats)
	default:
		// A cause this build does not know (a row from a newer one) is
		// named as it is, never read as the script's fault (#2876).
		return fmt.Sprintf("It failed with cause %q.", cause) + repeatedNote(repeats)
	}
}

// scriptCauseSentence is a failure the script raised: one may be a bad
// moment outside it, a failure repeated word for word asks for a fix (#1935).
func scriptCauseSentence(repeats int) string {
	if repeats >= repeatedFailure {
		return fmt.Sprintf("It has now failed %d runs in a row the same way, so the script needs "+
			"correcting: find the cause in the failure below, fix it, dry-run it and save it.", repeats)
	}
	return "The script raised this failure. If it depends on something outside the script, such as a " +
		"service that answered with an error or data that changed, the next run may succeed; " +
		"if the same failure repeats, the script needs correcting."
}

// repeatedNote adds, to a failure that is usually temporary, that this one has
// not been: the owner is the one who can find out why it keeps happening.
func repeatedNote(repeats int) string {
	if repeats < repeatedFailure {
		return ""
	}
	return fmt.Sprintf(" It has now failed %d runs in a row the same way, which is worth looking into.", repeats)
}

// scriptRecoverySubject is the subject and heading of a failing automation's
// recovery (#2041).
func scriptRecoverySubject(p notification.Payload) string {
	what := automationNoun(p.Trigger)
	if p.ItemTitle == "" {
		return fmt.Sprintf("%s recovered", articled(what))
	}
	return fmt.Sprintf("The %s %q recovered", what, p.ItemTitle)
}

// scriptRecoveryBody says which run succeeded, how long the automation was
// failing and how many runs failed, and which failed run began it. It says
// "recovered" of the automation and claims nothing about the work: a run that
// succeeds does not redo what the failed runs left undone unless the script
// does.
func scriptRecoveryBody(p notification.Payload) string {
	r := p.Recovery
	runs := "1 run"
	if r.FailedRuns != 1 {
		runs = fmt.Sprintf("%d runs", r.FailedRuns)
	}
	sentences := []string{}
	if p.ItemID != "" {
		sentences = append(sentences, fmt.Sprintf("Run %s of this automation succeeded.", p.ItemID))
	} else {
		sentences = append(sentences, "A run of this automation succeeded.")
	}
	failing := fmt.Sprintf("It had been failing since %s UTC", r.FailingSince.UTC().Format("2006-01-02 15:04"))
	if !r.RecoveredAt.IsZero() && r.RecoveredAt.After(r.FailingSince) {
		failing += ", for " + failingFor(r.RecoveredAt.Sub(r.FailingSince))
	}
	sentences = append(sentences, failing+", and "+runs+" failed in that time.",
		fmt.Sprintf("The first failed run was %s.", r.OpeningRunID),
		"A succeeded run does not redo what the failed runs left undone unless the script does; check the runs if that matters.")
	body := strings.Join(sentences, " ")
	var first []string
	if r.OpeningCause != "" {
		first = append(first, "Cause: "+r.OpeningCause)
	}
	if r.OpeningError != "" {
		first = append(first, "Failure: "+r.OpeningError)
	}
	if r.OpeningLink != "" {
		first = append(first, "First failed run: "+r.OpeningLink)
	}
	if len(first) > 0 {
		body += "\n\n" + strings.Join(first, "\n")
	}
	return body
}

// failingFor renders how long an automation was failing, to the minute, or
// "less than a minute".
func failingFor(d time.Duration) string {
	d = d.Truncate(time.Minute)
	if d < time.Minute {
		return "less than a minute"
	}
	h, m := int(d/time.Hour), int(d%time.Hour/time.Minute)
	switch {
	case h == 0:
		return plural(m, "minute")
	case m == 0:
		return plural(h, "hour")
	default:
		return plural(h, "hour") + " " + plural(m, "minute")
	}
}

func plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}
