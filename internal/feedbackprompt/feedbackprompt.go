// Package feedbackprompt decides when a tool result tells an agent to report
// what the platform could not do for it, or to capture what it learned about
// the data (#2885).
//
// The platform improves through two loops, and both depend on agents. What an
// agent learns about the data goes to memory_capture and the knowledge review
// queue; what it learns about the platform (a refusal it cannot fix, a missing
// tool or parameter, a gate that forces a workaround, a path that cost it calls)
// goes to manage_feedback topic=platform. The knowledge loop is prompted at
// every turn; the platform loop was prompted only on the second identical
// refusal in a session, so in five deployments with it on no agent ever posted.
//
// This package holds the prompts and when they are given:
//
//   - a refusal whose code means the capability is missing (an unknown tool,
//     an unknown parameter or action) carries the reporting sentence the first
//     time;
//   - any other refusal carries it once the session has been refused before,
//     by any tool;
//   - a script save refused by a gate that forces a design change carries it
//     the first time in a session (Gate);
//   - a session whose calls show a pattern worth an improvement post (many
//     similar calls, truncated results, repeated draft cycles, a workaround
//     after a refusal) gets one line naming the pattern and its calls, once per
//     pattern; a query corrected after errors gets a line pointing at
//     memory_capture instead.
//
// Each session's record (its recent calls, refusals and the prompts it was
// given) is kept in a Store: PostgreSQL when the platform has a database, so
// every replica reads the same record whichever one a call reaches, and memory
// otherwise.
//
// Platform prompts are given only when platform feedback is on and the
// caller's persona may post (SetGate), so no session is told about something
// it cannot do; a managed script's calls get nothing. Which prompt a result
// carried is recorded on the call's platform context, and so in its audit row,
// as a fixed label (Mark).
package feedbackprompt

import (
	"context"
	"strings"
	"sync/atomic"

	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// The labels a result's audit row records for the prompt it carried.
const (
	// LabelRefusal is the reporting sentence on a refusal after the session's
	// first.
	LabelRefusal = "refusal"
	// LabelMissing is the reporting sentence on a refusal whose code means the
	// tool, parameter or action does not exist.
	LabelMissing = "missing"
	// LabelGate is the reporting sentence on a script save a gate refused.
	LabelGate = "gate"
	// PatternPrefix starts the label of a pattern line: pattern:<name>.
	PatternPrefix = "pattern:"
	// LabelQueryCorrected is the one pattern line about the data rather than
	// the platform: it points at memory_capture, so the platform feedback
	// counts leave it out.
	LabelQueryCorrected = PatternPrefix + patternQueryCorrected
)

// post is how a block is reported, as every sentence names it.
const post = "manage_feedback action=create target_type=standalone topic=platform with trying_to and blocked_by"

// afterPosting is what an agent does once it has posted.
const afterPosting = ", then keep working and tell the user you posted."

// The sentences a refusal carries.
const (
	refusalSentence = " If the platform cannot do what you need, report it the first time: " + post + afterPosting
	missingSentence = " If the tool, parameter or action you need does not exist here, report it: " + post + afterPosting
	gateSentence    = " If this gate makes you work around the platform rather than fix your script, report it: " + post + afterPosting
)

// gate reports whether a persona is told about platform feedback: the topic is
// on and the persona may post. Nil tells nobody.
var gate atomic.Pointer[func(ctx context.Context, persona string) bool]

// SetGate installs the check platform prompts are given under. The platform
// feedback wiring installs it; nil removes it.
func SetGate(f func(ctx context.Context, persona string) bool) {
	if f == nil {
		gate.Store(nil)
		return
	}
	gate.Store(&f)
}

// Allowed reports whether the persona is told about platform feedback.
func Allowed(ctx context.Context, persona string) bool {
	f := gate.Load()
	return f != nil && (*f)(ctx, persona)
}

// Mark records on the call's platform context which prompt its result
// carried, which its audit row keeps. A call with no platform context records
// nothing.
func Mark(ctx context.Context, label string) {
	if pc := middleware.GetPlatformContext(ctx); pc != nil {
		pc.FeedbackPrompt = label
	}
}

// Gate is the sentence a script save refused by a gate carries, and records
// it, the first time in the call's session and only for a persona told about
// platform feedback; "" otherwise. A save outside a session (the portal) and a
// managed script's call get none.
func Gate(ctx context.Context) string {
	pc := middleware.GetPlatformContext(ctx)
	if pc == nil || pc.SessionID == "" || mcpcontext.GetSource(ctx) == mcpcontext.SourceScript || !Allowed(ctx, pc.PersonaName) {
		return ""
	}
	if !givePrompt(ctx, recordStore(), pc.SessionID, LabelGate) {
		return ""
	}
	pc.FeedbackPrompt = LabelGate
	return strings.TrimSpace(gateSentence)
}

// records is the store the middleware keeps each session's record in, which
// Gate records the gate sentence in too. Nil until a middleware is built.
var records atomic.Pointer[Store]

// fallback is the store Gate records in before any middleware is built.
var fallback Store = newSessions(sessionCapacity)

// recordStore is the store Gate records in.
func recordStore() Store {
	if s := records.Load(); s != nil {
		return *s
	}
	return fallback
}
