package workitem

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

func TestDates(t *testing.T) {
	d, err := parseDue(" 2026-12-19 ")
	require.NoError(t, err)
	assert.Equal(t, "2026-12-19", d)
	d, err = parseDue("2026-12-19T23:30:00-05:00")
	require.NoError(t, err)
	assert.Equal(t, "2026-12-20", d)
	d, err = parseDue("")
	require.NoError(t, err)
	assert.Empty(t, d)
	_, err = parseDue("next week")
	var r *RefusedError
	require.ErrorAs(t, err, &r)

	assert.True(t, late("2026-12-21", now))
	assert.False(t, late("2026-12-22", now), "due today is not late")
	assert.False(t, late("", now))
	assert.False(t, late("garbage", now))
}

func TestErrorsNameNothingTheyWereNotSent(t *testing.T) {
	nf := &NotFoundError{Ref: "WEB-42"}
	assert.Equal(t, `no epic or work item "WEB-42" in a project you are on the team of`, nf.Error())
	require.ErrorIs(t, nf, ErrNotFound)
	odd := &NotFoundError{Ref: "<script>alert(1)</script>"}
	assert.NotContains(t, odd.Error(), "<script>")
	assert.Contains(t, (&NotFoundError{Ref: strings.Repeat("a", 81)}).Error(), "(not a reference)")

	amb := &AmbiguousError{Ref: "WEB-1", Matches: []Match{{ID: "kp_a", Title: "One", ProjectName: "Acme"}, {ID: "kp_b", Title: "Two", ProjectName: "Beta"}}}
	assert.Contains(t, amb.Error(), "One in Acme (id kp_a); Two in Beta (id kp_b)")
}

func TestStateRules(t *testing.T) {
	v := &values{state: StateClosed, outcome: " Done "}
	require.NoError(t, closed(v))
	assert.Equal(t, OutcomeDone, v.outcome)
	v = &values{state: StateClosed}
	assert.Error(t, closed(v))
	v = &values{state: StateTodo, outcome: "done"}
	require.NoError(t, closed(v))
	assert.Empty(t, v.outcome, "an open item has no outcome")
	assert.True(t, validState(StateBlocked))
	assert.False(t, validState("waiting"))
}

func TestHistoryHoldsValuesNeverText(t *testing.T) {
	base := projectevent.Event{Project: "prj_1", Actor: "dana@example.com", SubjectKind: projectevent.SubjectWorkItem, SubjectID: "kp_1"}
	was := values{state: StateTodo, assignee: "", due: "2026-12-01", reason: "", outcome: ""}
	now := values{state: StateBlocked, assignee: "sam@example.com", due: "2026-12-01", reason: "Waiting on the vendor"}
	events := now.events(base, was)
	require.Len(t, events, 2)
	assert.Equal(t, projectevent.WorkState, events[0].Action)
	assert.Equal(t, StateTodo, events[0].From)
	assert.Equal(t, StateBlocked, events[0].To)
	assert.Equal(t, projectevent.WorkAssigned, events[1].Action)
	for _, e := range events {
		assert.NotContains(t, e.From+e.To, "vendor", "a reason is text, never in history")
	}

	ev := epicValues{status: EpicClosed, owner: "sam@example.com", due: "2027-01-01"}.events(base, epicValues{status: EpicOpen, owner: "dana@example.com"})
	assert.Len(t, ev, 3)
}

func TestMatchAndOptions(t *testing.T) {
	assert.Equal(t, "ato_work_todo", matchOf(attrState, "ato_work_todo"))
	assert.Equal(t, "sam@example.com", matchOf(attrAssignee, "Sam@Example.com"))
	assert.Equal(t, "2026-12-01", matchOf(attrDue, "2026-12-01"))
	assert.Equal(t, "todo", optionKey(optionPrefixWork, "ato_work_todo", ""))
	assert.Equal(t, "backlog", optionKey(optionPrefixWork, "", StateBacklog))
	assert.Empty(t, optional(optionPrefixWork, ""))
	assert.Equal(t, []string{"ato_work_todo"}, optionIDs(optionPrefixWork, []string{"todo"}))
	assert.Equal(t, `50\% \_off\\`, likeEscape(`50% _off\`))
}

func TestStandingSentence(t *testing.T) {
	st := &Standing{ProjectName: "Acme website", Epics: []Epic{{AtRisk: []Ref{{ID: "kp_r"}}}}}
	st.fill([]Item{
		{State: StateTodo},
		{State: StateBlocked},
		{State: StateTodo, Late: true, Due: "2026-12-01"},
		{State: StateClosed, StateAt: now.Add(-time.Hour)},
		{State: StateClosed, StateAt: now.Add(-40 * 24 * time.Hour)},
	}, now)
	assert.Equal(t, Counts{Total: 5, Open: 3, Closed: 2, ClosedLately: 1, Late: 1, Blocked: 1}, st.Totals)
	assert.Len(t, st.Late, 1)
	assert.Len(t, st.Blocked, 1)
	assert.Len(t, st.ClosedLately, 1)
	assert.Len(t, st.AtRisk, 1)
	assert.Equal(t, "Acme website: 3 open, 1 late, 1 blocked, 1 due after their epic; 1 closed in the last 14 days.", st.Summary)
	st = &Standing{Epic: &Epic{Title: "Survey"}}
	st.fill(nil, now)
	assert.Equal(t, "Survey: 0 open; 0 closed in the last 14 days.", st.Summary)
}

func TestRefusedErrorText(t *testing.T) {
	err := refused("no")
	var r *RefusedError
	require.True(t, errors.As(err, &r))
	assert.Equal(t, "no", err.Error())
}
