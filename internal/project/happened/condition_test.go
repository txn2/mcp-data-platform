package happened

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

func TestCheckConditions(t *testing.T) {
	kept, err := CheckConditions([]Condition{{What: " state ", Is: " Blocked "}, {What: "LOGBOOK", Is: "Site visits"}})
	require.NoError(t, err)
	assert.Equal(t, []Condition{{What: "State", Is: "Blocked"}, {What: "Logbook", Is: "Site visits"}}, kept)
	for want, list := range map[string][]Condition{
		"a condition is about one of State, Assignee, Epic, Logbook, Priority": {{What: "Title", Is: "x"}},
		"say what State has to be":                                                {{What: "State", Is: " "}},
		"a condition has at most 200 characters":                                  {{What: "State", Is: strings.Repeat("x", 201)}},
		"two conditions are about State, and a change has to meet both: keep one": {{What: "State", Is: "Blocked"}, {What: "state", Is: "Closed"}},
	} {
		_, err := CheckConditions(list)
		assert.EqualError(t, err, want)
	}
}

func TestMeets(t *testing.T) {
	item := &Item{Kind: "work_item", State: "closed", Assignee: "omar@example.com", Epic: &Epic{Reference: "WEB-1", Title: "Launch"}}
	names := map[string]string{"omar@example.com": "Omar Diaz", "dana@example.com": "Dana Lee"}
	state := Happened{Event: projectevent.OnState, Item: item, After: "blocked", names: names}
	due := Happened{Event: projectevent.OnDue, Item: item, After: "2027-02-01", names: names, priority: "High"}
	given := Happened{Event: projectevent.OnAssigned, Item: item, After: "dana@example.com", names: names}
	moved := Happened{Event: projectevent.OnMoved, Item: item, After: "Launch"}
	elsewhere := Happened{Event: projectevent.OnMoved, Item: item, After: "Later"}
	epic := Happened{Event: projectevent.OnState, Item: &Item{Kind: projectevent.SubjectEpic, Reference: "WEB-1", Title: "Launch", State: "active"}, After: "closed"}
	entry := Happened{Event: projectevent.OnEntry, logbook: Named{Key: "site-visits", Label: "Site visits"}}
	member := Happened{Event: projectevent.OnMember}
	for _, c := range []struct {
		h        Happened
		what, is string
		want     bool
	}{
		{state, AboutState, "Blocked", true},
		{state, AboutState, "Closed", false}, // what it is now is another change
		{due, AboutState, "Closed", true},
		{due, AboutState, "To Do", false},
		{due, AboutPriority, "high", true},
		{state, AboutPriority, "High", false},
		{given, AboutAssignee, "Dana Lee", true},
		{given, AboutAssignee, "dana@example.com", true},
		{given, AboutAssignee, "Omar Diaz", false},
		{due, AboutAssignee, "omar diaz", true},
		{due, AboutEpic, "web-1", true},
		{due, AboutEpic, "Launch", true},
		{due, AboutEpic, "Later", false},
		{moved, AboutEpic, "Launch", true},
		{moved, AboutEpic, "WEB-1", true},
		{elsewhere, AboutEpic, "Later", true},
		{elsewhere, AboutEpic, "Launch", false},
		{epic, AboutEpic, "Launch", true},
		{epic, AboutState, "closed", true},
		{entry, AboutLogbook, "Site Visits", true},
		{entry, AboutLogbook, "site-visits", true},
		{entry, AboutLogbook, "Time", false},
		{entry, AboutState, "Blocked", false},
		{member, AboutLogbook, "Time", false},
		{member, AboutAssignee, "Dana Lee", false},
		{state, "Something else", "x", false},
	} {
		assert.Equal(t, c.want, c.h.Meets([]Condition{{What: c.what, Is: c.is}}), "%s %s is %s", c.h.Event, c.what, c.is)
	}
	assert.True(t, member.Meets(nil))
	assert.False(t, due.Meets([]Condition{{What: AboutState, Is: "Closed"}, {What: AboutPriority, Is: "Low"}}), "every one of them")
}

func TestIsOneReadsAStateAsPeopleWriteIt(t *testing.T) {
	assert.True(t, isOne("To Do", "todo"))
	assert.True(t, isOne("in_review", "In review"))
	assert.False(t, isOne("", ""))
}
