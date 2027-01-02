package instructions

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var allNoticeTools = []string{toolSearch, toolFetch, toolManageFeedback}

func TestNoticesNoteIsSilentWithNothingToRelay(t *testing.T) {
	assert.Empty(t, NoticesNote(allNoticeTools, 0, 0, 0))
}

func TestNoticesNoteAddressesThePersonAndSaysItIsShownOnce(t *testing.T) {
	note := NoticesNote(allNoticeTools, 2, 1, 0)

	assert.Contains(t, note, "`notices`")
	assert.Contains(t, note, "addressed to them, not to you")
	// Delivery advances the watermark, so an agent that keeps the digest to
	// itself has lost it. The note has to say so.
	assert.Contains(t, note, "not repeated to the next session")
	// Each list is capped and the watermark advances past what did not fit, so
	// the note must name the surface that holds the remainder.
	assert.Contains(t, note, "briefing, not an inbox")
	assert.Contains(t, note, "portal")
}

func TestNoticesNoteNamesOnlyTheHalvesThatHaveSomethingInThem(t *testing.T) {
	feedbackOnly := NoticesNote(allNoticeTools, 3, 0, 0)
	assert.Contains(t, feedbackOnly, "notices.feedback")
	assert.NotContains(t, feedbackOnly, "notices.new_shares")

	sharesOnly := NoticesNote(allNoticeTools, 0, 3, 0)
	assert.Contains(t, sharesOnly, "notices.new_shares")
	assert.NotContains(t, sharesOnly, "notices.feedback")
}

func TestNoticesNoteCountsReadAsProse(t *testing.T) {
	assert.Contains(t, NoticesNote(allNoticeTools, 1, 1, 0), "`notices.feedback` — 1 thread")
	assert.Contains(t, NoticesNote(allNoticeTools, 1, 1, 0), "`notices.new_shares` — 1 item")
	assert.Contains(t, NoticesNote(allNoticeTools, 4, 2, 0), "`notices.feedback` — 4 threads")
	assert.Contains(t, NoticesNote(allNoticeTools, 4, 2, 0), "`notices.new_shares` — 2 items")
}

// The note must never tell an agent to call a tool its persona cannot reach.
func TestNoticesNoteNamesOnlyReachableTools(t *testing.T) {
	tests := []struct {
		name    string
		tools   []string
		want    []string
		notWant []string
	}{
		{
			name:  "fetch and manage_feedback both reachable",
			tools: allNoticeTools,
			want:  []string{"`fetch`", "`manage_feedback`"},
		},
		{
			name:    "manage_feedback denied",
			tools:   []string{toolFetch},
			want:    []string{"`fetch`"},
			notWant: []string{"`manage_feedback`"},
		},
		{
			name:    "fetch denied",
			tools:   []string{toolManageFeedback},
			want:    []string{"`manage_feedback`"},
			notWant: []string{"`fetch`"},
		},
		{
			name:    "neither reachable falls back to the portal",
			tools:   []string{toolSearch},
			want:    []string{"Point them at the portal to answer it."},
			notWant: []string{"`fetch`", "`manage_feedback`"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			note := NoticesNote(tt.tools, 2, 2, 0)
			require.NotEmpty(t, note)
			for _, want := range tt.want {
				assert.Contains(t, note, want)
			}
			for _, notWant := range tt.notWant {
				assert.NotContains(t, note, notWant)
			}
		})
	}
}

// The note is composed onto the instruction stack like the other runtime notes,
// so it must survive Compose without swallowing the baseline.
func TestNoticesNoteComposesBeneathTheBaseline(t *testing.T) {
	baseline := Build(allNoticeTools)
	out := Compose(baseline, NoticesNote(allNoticeTools, 1, 0, 0))
	assert.True(t, strings.HasPrefix(out, "How to operate this platform:"))
	assert.Contains(t, out, "notices.feedback")
}

// #1934: failing automations are named with what to do about them, and are
// the one list not cleared by being shown.
func TestNoticesNoteNamesFailingAutomations(t *testing.T) {
	only := NoticesNote([]string{toolManageScript}, 0, 0, 2)
	assert.Contains(t, only, "`failing_automations` — 2 automations")
	assert.NotContains(t, only, "`notices.failing_automations`", "the list is beside notices, not in it (#1971)")
	assert.Contains(t, only, "This response carries a `failing_automations` list.")
	assert.NotContains(t, only, "`notices` block", "there is no notices block to relay")
	assert.Contains(t, only, "until a run of it succeeds, or until they disable it or mark it deprecated or superseded")
	assert.Contains(t, only, "`manage_script` get_run")
	assert.Contains(t, only, "`manage_script` update and `enabled` false", "#1973: disabling is how its owner takes it off the list")
	assert.NotContains(t, only, "shown once", "a failing automation is listed again until it is fixed")

	withoutTool := NoticesNote([]string{toolFetch}, 0, 0, 1)
	assert.Contains(t, withoutTool, "`failing_automations` — 1 automation ")
	assert.NotContains(t, withoutTool, "get_run", "a tool the persona cannot reach is not named")
	assert.NotContains(t, withoutTool, "`manage_script`", "a tool the persona cannot reach is not named")

	mixed := NoticesNote(allNoticeTools, 1, 0, 1)
	assert.Contains(t, mixed, "Feedback and shares are shown once")
	assert.Contains(t, mixed, "This response carries a `notices` block and a `failing_automations` list.")

	noticesOnly := NoticesNote(allNoticeTools, 1, 0, 0)
	assert.Contains(t, noticesOnly, "This response carries a `notices` block.")
}

// #3710: what waits on the person is told with its link, and never as something
// the agent can decide.
func TestWaitingNote(t *testing.T) {
	assert.Empty(t, WaitingNote(0))
	note := WaitingNote(1)
	assert.Contains(t, note, "`waiting_on_you` names what waits on them (1 request in all")
	assert.Contains(t, note, "`link`")
	assert.Contains(t, note, "You cannot decide a request, take it, hand it to somebody or put it back.")
}

func TestConnectionKindsNote(t *testing.T) {
	note := ConnectionKindsNote([]ConnectionKind{
		{Name: "Trino", Tools: []string{"trino_query", "trino_execute"}},
		{Name: "application database", Tools: []string{"manage_schema"}, Script: "platform.query in a managed script"},
		{Name: "S3"},
	})
	for _, want := range []string{"- Trino: trino_query, trino_execute", "- application database: manage_schema, or platform.query in a managed script"} {
		if !strings.Contains(note, want) {
			t.Errorf("note lacks %q:\n%s", want, note)
		}
	}
	if strings.Contains(note, "S3") {
		t.Errorf("a kind with no route was listed:\n%s", note)
	}
	if ConnectionKindsNote(nil) != "" || ConnectionKindsNote([]ConnectionKind{{Name: "S3"}}) != "" {
		t.Error("no routable kind gave a note")
	}
}

func TestChatsNoteSaysHowManyAndNotWhat(t *testing.T) {
	for name, got := range map[string]string{
		"nothing new":               ChatsNote([]string{"manage_chat"}, 0, 0),
		"a caller without the tool": ChatsNote([]string{"search"}, 3, 2),
	} {
		if got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
	for n, want := range map[int]string{1: "in 1 chat (", 2: "in 2 chats ("} {
		if got := ChatsNote([]string{"manage_chat"}, n, 0); !strings.Contains(got, want) || !strings.Contains(got, "chats_with_new_messages") {
			t.Errorf("%d new: %q", n, got)
		}
	}
	// Somebody who wrote to the person is told of at once, whatever they ask.
	if got := ChatsNote([]string{"manage_chat"}, 2, 1); !strings.Contains(got, "wrote_to_you") || !strings.Contains(got, "Begin your first answer") {
		t.Errorf("somebody wrote to them: %q", got)
	}
}
