package notifyrender

import (
	"strings"

	"github.com/txn2/mcp-data-platform/internal/timewords"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// Triggers a run alert names (script.TriggerSchedule, runstate.TriggerEvent,
// runstate.TriggerData, runwait.TriggerApproval), spelled here for the reason
// the causes below are.
const (
	triggerSchedule = "schedule"
	triggerEvent    = "event"
	triggerApproval = "approval"
	triggerData     = "data"
)

// Causes a script run failure is recorded with (script.Cause*, #1859). They
// are spelled here rather than imported: this package renders what a queue
// row says, and a row names its cause as a string.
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

// repeatedFailure is how many runs in a row must fail the same way before the
// email says that the code needs correcting (#1935). A script that reads the
// outside world can fail once and work the next time.
const repeatedFailure = 3

// passes ends a failure that is usually over by the next run.
const passes = " This usually passes by itself."

// runWords are what a failure means: why it failed, what comes next where
// that is not the next run, and whether the error is shown under it.
type runWords struct {
	why, next string
	shown     bool
}

// causes are the failures whose words do not depend on anything else.
var causes = map[string]runWords{
	causeUpstream:  {why: "a service it uses did not answer, or answered with an error." + passes, shown: true},
	causeTransient: {why: "it met a problem that it knows." + passes, shown: true},
	causeMemory: {
		why:  "it needed more memory than one run may use.",
		next: "The next run will stop in the same place, unless it reads the data in smaller parts.",
	},
	causeWorkerLost: {
		why: "it was interrupted several times. The usual reason is that it needs too much memory.",
		next: "This run is not started again. Let it read the data in smaller parts, " +
			"or ask an administrator for more memory.",
	},
	causeState: {
		why:  "another run of it finished first and noted how far it had come, so this one could not.",
		next: "What it wrote is kept. The next run goes on from where the other one stopped.",
	},
	causePlatform: {why: "the portal could not start it. There is nothing to correct in the automation."},
}

// refusals are why a run was not started, by what its error says.
var refusals = []struct{ says, why string }{
	{"disabled", "it was turned off after this run was planned."},
	{"superseded", "it was replaced by another automation after this run was planned."},
	{"deprecated", "it was withdrawn after this run was planned."},
	{"library", "it was made a library after this run was planned, and a library does not run."},
}

// runLetter is a run that failed with nobody present, or the first one that
// worked after failures (#1286, #2041).
func runLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	if p.Recovery != nil {
		return worksLetter(p, f)
	}
	name := cut(oneLine(p.ItemTitle), subjectName)
	w := failure(p)
	l := letter{
		Subject: "Failed: " + name, Heading: quoted(p.ItemTitle) + " failed", Button: seeRun, Do: seeRun,
		Paras: []para{say("It started" + begun(p, f) + fullStop)}, Needs: true,
		Pre: capital(w.why), Extra: capital(w.why),
	}
	l.Line = quoted(name) + " failed"
	if p.Run != nil && !p.Run.StartedAt.IsZero() {
		l.Line += " at " + timewords.Clock(p.Run.StartedAt, f.zone)
	}
	switch {
	case p.Cause == causeRefused:
		l.Subject, l.Heading, l.Line = "Did not run: "+name, quoted(p.ItemTitle)+" did not run", quoted(name)+" did not run"
		l.Paras = nil
		if when := planned(p, f); when != "" {
			l.Paras = []para{say("It was planned for" + strings.TrimPrefix(when, " on") + fullStop)}
		}
	case p.Repeats >= repeatedFailure:
		l.Subject = "Failed " + number(p.Repeats) + " times in a row: " + cut(name, shorterName)
	}
	l.Paras = append(l.Paras, say(bold("Why:"), " "+w.why))
	if w.shown {
		l.withError(p)
	}
	if next := comesNext(p, f, w.next); next != "" {
		l.More = []para{say(next)}
	}
	if p.Held {
		l.After = []string{"Until it works again, you get no more emails about it, whatever the reason."}
	}
	return l
}

// withError gives a letter the error a run ended with.
func (l *letter) withError(p notification.Payload) {
	l.Code = errorLines(p.Message, codeLines(p.Repeats))
	if l.Code != "" && ofTheCode(p.Cause) {
		l.Pre = oneLine(errorLines(p.Message, 1))
	}
}

// comesNext is what follows a failure: next where the cause has words for it,
// else the time of the next run, "" when that is not known.
func comesNext(p notification.Payload, f facts, next string) string {
	at := nextRun(p)
	if next != "" || at.IsZero() {
		return next
	}
	return "The next run is " + timewords.DayWord(at, f.now, f.zone) + " at " + timewords.Clock(at, f.zone) + fullStop
}

// ofTheCode reports whether a cause is an error of the automation's own code. A
// row with no cause reads as one.
func ofTheCode(cause string) bool { return cause == causeScript || cause == "" }

// failure is what a run's cause means for the owner (#1859).
func failure(p notification.Payload) runWords {
	w, known := causes[p.Cause]
	switch {
	case known:
	case p.Cause == causeRefused:
		w = refusal(p.Message)
	case ofTheCode(p.Cause):
		w = runWords{why: "its code stopped with an error.", shown: true}
	default:
		// A cause this build does not know, from a newer one, is named as it
		// is and not read as the code's fault (#2876).
		w = runWords{why: "the reason is recorded as " + quoted(p.Cause) + fullStop, shown: true}
	}
	if p.Repeats >= repeatedFailure && w.shown {
		again := ", now " + number(p.Repeats) + " times in a row for the same reason."
		if ofTheCode(p.Cause) {
			w.why = strings.TrimSuffix(w.why, fullStop) + again + " It does not go away by itself."
			w.next = "Correct the code, test it, and save it. Until then every run fails."
		} else {
			w.why = strings.TrimSuffix(w.why, fullStop+passes) + again + " Find out why it does not pass."
		}
	}
	if w.next == "" {
		w.next = byEvent[p.Trigger]
	}
	return w
}

// byEvent is what comes next for a run that no schedule started.
var byEvent = map[string]string{
	triggerData:  "It runs again when the next file arrives. This file is not read again by itself.",
	triggerEvent: "It runs again when the next event arrives. This event is not handled again by itself.",
}

func refusal(message string) runWords {
	for _, r := range refusals {
		if strings.Contains(message, r.says) {
			return runWords{why: r.why, next: "It does not run again until someone turns it on."}
		}
	}
	return runWords{why: "the portal did not start it.", shown: true}
}

// starts are what starts a run, by its trigger.
var starts = map[string]string{
	triggerSchedule: "on its schedule", triggerApproval: "after its plan was approved",
	triggerEvent: "because an event arrived", triggerData: "because a file arrived",
}

// begun says when and by what a run was started: " today at 2:00 AM, Chicago
// time, on its schedule". A row from before the time was kept says by what.
func begun(p notification.Payload, f facts) string {
	by := starts[p.Trigger]
	if p.Run != nil && p.Run.File != "" {
		by = "because the file " + quoted(p.Run.File) + " arrived"
	}
	when := planned(p, f)
	switch {
	case by == "":
		return firstOf(when, " by itself")
	case when == "":
		return " " + by
	}
	return when + ", " + by
}

// planned is when a run started or should have, with a leading space.
func planned(p notification.Payload, f facts) string {
	if p.Run == nil || p.Run.StartedAt.IsZero() {
		return ""
	}
	return " " + f.at(p.Run.StartedAt)
}

// worksLetter is the first run that worked after failures. It says nothing
// about the work the failed runs left undone, except that a run which works
// does not do it later.
func worksLetter(p notification.Payload, f facts) letter {
	r := p.Recovery
	name := cut(oneLine(p.ItemTitle), subjectName)
	runs := count(r.FailedRuns, "run")
	ran := "It ran without a mistake."
	if !r.RecoveredAt.IsZero() {
		ran = "It ran " + f.at(r.RecoveredAt) + ", without a mistake."
	}
	failed := "Before that, " + runs + " had failed, since " + f.since(r.FailingSince) + fullStop
	if r.OpeningError != "" {
		failed += " The reason was:"
	}
	return letter{
		Subject: "Works again: " + name, Pre: runs + " had failed since " + f.day(r.FailingSince) + fullStop,
		Heading: quoted(p.ItemTitle) + " works again", Line: quoted(name) + " works again",
		Paras: []para{say(ran), say(failed)}, Code: cut(r.OpeningError, quoteLength),
		More: []para{say("The missed work is not done later, unless the automation does that itself. " +
			"Look at the runs if you need those days.")},
		Button: seeRun, Do: seeRun,
	}
}

// codeLines is how many lines of an error an email shows: the one that names
// it, and more once the reader has to correct the code.
func codeLines(repeats int) int {
	const most = 3
	if repeats >= repeatedFailure {
		return most
	}
	return 1
}

// errorLines are the last lines of the error in a run alert's message, which
// carries "Failure:" with the error and "Last output:" with what was printed.
// An error ends with the line that names it.
func errorLines(message string, limit int) string {
	text, _, _ := strings.Cut(message, "\n\nLast output:\n")
	text = strings.TrimPrefix(text, "Failure:\n")
	if strings.HasPrefix(text, "Last output:\n") {
		return ""
	}
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, cut(strings.TrimRight(line, " \r"), quoteLength))
		}
	}
	return strings.Join(lines[max(0, len(lines)-limit):], "\n")
}
