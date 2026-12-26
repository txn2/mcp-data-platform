package workversion

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

// TestTheRefusalSaysWhatTheOtherPersonDid (#3259, #3320).
func TestTheRefusalSaysWhatTheOtherPersonDid(t *testing.T) {
	const sam = "sam@example.com"
	for _, tc := range []struct{ action, to, want string }{
		{projectevent.WorkState, "doing", "moved it to Doing"},
		{projectevent.EpicStatus, "closed", "marked it Closed"},
		{projectevent.WorkAssigned, "sam@example.com", "assigned it to sam@example.com"},
		{projectevent.WorkAssigned, "", "unassigned it"},
		{projectevent.EpicOwner, "sam@example.com", "set the owner to sam@example.com"},
		{projectevent.EpicOwner, "", "removed its owner"},
		{projectevent.WorkDue, "2027-01-02", "set its due date to 2027-01-02"},
		{projectevent.EpicDue, "", "cleared its due date"},
		{projectevent.WorkMoved, "kp_e", "moved it to another epic"},
		{Ranked, "", "moved it in its column"},
		{Edited, "", "edited it"},
		{Waits, "", "changed its blocker"},
		{projectevent.EpicRenamed, "4", "edited it"},
		{projectevent.WorkRestored, "", "restored it from the archive"},
		{"", "", "changed it"},
	} {
		assert.Equal(t, tc.want, Change{Action: tc.action, To: tc.to}.words(), tc.action)
	}
	assert.Equal(t, "none", State(""))

	assert.Equal(t, "To Do", State("todo"))
	assert.EqualError(t, &StaleError{Action: Ranked}, "The item has changed since you opened the board: someone moved it in its column.")
	var stale *StaleError
	assert.ErrorAs(t, errors.Join(&StaleError{By: sam}), &stale)
}

// TestAChangeOfTextNamesThePagesVersions (#3320): the history never holds a
// title or a text, only where to read them.
func TestAChangeOfTextNamesThePagesVersions(t *testing.T) {
	item := projectevent.Event{Project: "prj_1", Actor: "sam@example.com", SubjectKind: projectevent.SubjectWorkItem, SubjectID: "kp_1"}
	assert.Empty(t, Text(item, 4, false, false))
	got := Text(item, 4, true, true)
	assert.Len(t, got, 2)
	assert.Equal(t, []string{projectevent.WorkRenamed, "3", "4"}, []string{got[0].Action, got[0].From, got[0].To})
	assert.Equal(t, projectevent.WorkDescribed, got[1].Action)
	item.SubjectKind = projectevent.SubjectEpic
	assert.Equal(t, projectevent.EpicDescribed, Text(item, 2, false, true)[0].Action)
}

func TestTheLastChangeIsTheFirstOneASaveMakes(t *testing.T) {
	const dana = "dana@example.com"
	state := []projectevent.Event{{Action: projectevent.WorkState, To: "todo"}, {Action: projectevent.WorkDue}}
	for _, tc := range []struct {
		events []projectevent.Event
		others []string
		want   Change
		ok     bool
	}{
		{others: []string{When(false, Ranked), ""}},
		{others: []string{When(true, Ranked), Edited}, want: Change{By: dana, Action: Ranked}, ok: true},
		{others: []string{"", Edited}, want: Change{By: dana, Action: Edited}, ok: true},
		{events: state, others: []string{Ranked}, want: Change{By: dana, Action: projectevent.WorkState, To: "todo"}, ok: true},
	} {
		got, ok := Last(dana, tc.events, tc.others...)
		assert.Equal(t, tc.ok, ok)
		assert.Equal(t, tc.want, got)
	}
}
