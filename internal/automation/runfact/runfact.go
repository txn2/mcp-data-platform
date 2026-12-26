// Package runfact says what became of a run the way the pages show it (#3399,
// #3401, #3417): the message of a failure without its stack, the line it failed
// at, and in plain words what happened and what to do.
package runfact

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/scriptcallsite"
)

// maxMessage is the most characters of a message a list carries.
const maxMessage = 500

// Failure is why a run failed.
type Failure struct {
	Cause string `json:"cause,omitempty" example:"upstream"`
	// Message is the last line of the error, which names the failure.
	Message string `json:"message,omitempty" example:"platform.query: the connection \"warehouse\" did not respond within 30 seconds"`
	// Line is the line of the code it failed at, absent when the code did not
	// fail.
	Line int `json:"line,omitempty" example:"18"`
	// Reason says what happened and Advice what to do.
	Reason string `json:"reason" example:"A service did not respond."`
	Advice string `json:"advice" example:"The code needs no change. The next run will probably work."`
	// Withheld is that the reader may not read the error: its kind and the line
	// of the code are said, and who can read the rest.
	Withheld bool `json:"withheld,omitempty"`
}

// ReadsError reports whether a reader may read the error of a run that trigger
// started. Everyone may, but of a run whose input is another person's call or
// what an environment answered: its error can repeat that.
func ReadsError(admin bool, trigger string) bool {
	return admin || !runstate.AdminsOnly(trigger)
}

// For is the failure of a run as a reader has it. Without the error it keeps
// what the platform itself found out, its kind and the line of the code, so
// that the owner knows where to look.
func For(admin bool, trigger, cause, text string) Failure {
	if ReadsError(admin, trigger) {
		return Of(cause, text)
	}
	f := Of(cause, text)
	f.Message, f.Withheld = "", true
	if f.Cause == runstate.CauseRefused {
		f.Reason = "It did not run."
	}
	f.Advice += " Its error can hold data of another person, so only an administrator can read it."
	return f
}

// words is what a cause says to a person.
var words = map[string][2]string{
	runstate.CauseUpstream:      {"A service did not respond.", "The code needs no change. The next run will probably work."},
	runstate.CauseTransient:     {"The automation stopped itself, and says that the reason will pass.", "The code needs no change. The next run will probably work."},
	runstate.CauseMemory:        {"It needed more memory than it may use.", "Read the data in smaller parts, and add each part to the file. Running it again without a change will probably fail too."},
	runstate.CauseWorkerLost:    {"It stopped responding several times, so it is not started again.", "The most common reason is that it needs too much memory."},
	runstate.CausePlatform:      {"The portal could not start it.", "The code needs no change. Run it again."},
	runstate.CauseStateConflict: {"Another run saved its memory first.", "What this run wrote stays. Its memory was not saved, so the next run may do some of the work again. You can choose that only one run works at a time."},
}

// Of is the failure a run with cause and error text ended on.
func Of(cause, text string) Failure {
	if cause == "" {
		cause = runstate.CauseScript
	}
	f := Failure{Cause: cause, Message: Message(text)}
	switch cause {
	case runstate.CauseScript:
		f.Line = Line(text)
		f.Reason = "The code stopped."
		if f.Line > 0 {
			f.Reason = fmt.Sprintf("The code stopped at line %d.", f.Line)
		}
		f.Advice = "One run can fail because of its data, and the next one can work. If it fails again at the same line, the code needs a correction."
	case runstate.CauseRefused:
		f.Reason, f.Advice = "It did not run: "+f.Message, "Nothing in the code failed."
	default:
		said := words[cause]
		f.Reason, f.Advice = said[0], said[1]
	}
	return f
}

// Message is the line of an error that names the failure: its last one.
func Message(text string) string {
	text = strings.TrimSpace(text)
	line := strings.TrimSpace(text[strings.LastIndexByte(text, '\n')+1:])
	if rest, ok := strings.CutPrefix(line, "Error in "); ok {
		_, line, _ = strings.Cut(rest, ": ") // the function's name follows once more
	}
	line = strings.TrimPrefix(strings.TrimPrefix(line, "Error: "), "fail: ")
	if r := []rune(line); len(r) > maxMessage {
		return string(r[:maxMessage-1]) + "…"
	}
	return line
}

// Line is the line of the code a failed run's error names, 0 for none.
func Line(text string) int {
	sites := scriptcallsite.FromBacktrace(text)
	if len(sites) == 0 {
		return 0
	}
	at, _, _ := strings.Cut(sites[len(sites)-1], ":")
	n, err := strconv.Atoi(at)
	if err != nil {
		return 0
	}
	return n
}
