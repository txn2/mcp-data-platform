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

func TestReferenceForms(t *testing.T) {
	assert.Equal(t, "WEB-42", Reference("WEB", 42))
	assert.Equal(t, "WORK-1", Reference("", 1))
	assert.Equal(t, "WEB-0", Reference("WEB", 0))

	for _, tc := range []struct {
		in   string
		key  string
		n    int
		isOK bool
	}{
		{"WEB-42", "WEB", 42, true},
		{"cpo-14", "CPO", 14, true},
		{"A-B-3", "A-B", 3, true},
		{"kp_123", "", 0, false},
		{"WEB-", "", 0, false},
		{"-4", "", 0, false},
		{"WEB-4x", "", 0, false},
		{"WEB-99999999999", "", 0, false},
	} {
		key, n, ok := splitRef(tc.in)
		assert.Equal(t, tc.isOK, ok, tc.in)
		if tc.isOK {
			assert.Equal(t, tc.key, key, tc.in)
			assert.Equal(t, tc.n, n, tc.in)
		}
	}
}

func TestKeys(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"Customer portal overhaul", "CPO"},
		{"Website", "WEB"},
		{"Go", "GO"},
		{"a b c d e f", "ABCD"},
		{"   ", "WORK"},
		{"Q3 — budget", "QB"},
	} {
		assert.Equal(t, tc.want, SuggestKey(tc.name), tc.name)
	}
	for k, want := range map[string]bool{"WEB": true, "W2": true, "": false, "2W": false, "web": false, "ABCDEFGHIJK": false, "WE-B": false} {
		assert.Equal(t, want, ValidKey(k), k)
	}
}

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
	v = &values{state: StateDoing, outcome: "done"}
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
	assert.Equal(t, "ato_work_doing", matchOf(attrState, "ato_work_doing"))
	assert.Equal(t, "sam@example.com", matchOf(attrAssignee, "Sam@Example.com"))
	assert.Equal(t, "2026-12-01", matchOf(attrDue, "2026-12-01"))
	assert.Equal(t, "doing", optionKey(optionPrefixWork, "ato_work_doing", ""))
	assert.Equal(t, "backlog", optionKey(optionPrefixWork, "", StateBacklog))
	assert.Empty(t, optional(optionPrefixWork, ""))
	assert.Equal(t, []string{"ato_work_todo"}, optionIDs(optionPrefixWork, []string{"todo"}))
	assert.Equal(t, `50\% \_off\\`, likeEscape(`50% _off\`))
}

func TestStandingSentence(t *testing.T) {
	st := &Standing{ProjectName: "Acme website", Epics: []Epic{{AtRisk: []Ref{{ID: "kp_r"}}}}}
	st.fill([]Item{
		{State: StateDoing},
		{State: StateBlocked},
		{State: StateTodo, Late: true, Due: "2026-12-01"},
		{State: StateClosed, StateAt: now.Add(-time.Hour)},
		{State: StateClosed, StateAt: now.Add(-40 * 24 * time.Hour)},
	}, now)
	assert.Equal(t, Counts{Total: 5, Open: 3, Closed: 2, ClosedLately: 1, Late: 1, Blocked: 1, Doing: 1}, st.Totals)
	assert.Len(t, st.Late, 1)
	assert.Len(t, st.Blocked, 1)
	assert.Len(t, st.ClosedLately, 1)
	assert.Len(t, st.AtRisk, 1)
	assert.Equal(t, "Acme website: 3 open, 1 in progress, 1 late, 1 blocked, 1 due after their epic; 1 closed in the last 14 days.", st.Summary)
	st = &Standing{Epic: &Epic{Title: "Survey"}}
	st.fill(nil, now)
	assert.Equal(t, "Survey: 0 open, 0 in progress; 0 closed in the last 14 days.", st.Summary)
}

func TestPortalURLs(t *testing.T) {
	it := &Item{Project: "prj_1", Reference: "WEB-4"}
	WithPortalURLs("https://portal.example.com/", it)
	assert.Equal(t, "https://portal.example.com/portal/projects/prj_1/work/WEB-4", it.PortalURL)
	b := &Board{Items: []Item{{Project: "prj_1", Reference: "WEB-5"}}, Epics: []Epic{{Project: "prj_1", Reference: "WEB-1"}}}
	WithPortalURLs("https://p", b)
	assert.NotEmpty(t, b.Items[0].PortalURL)
	assert.NotEmpty(t, b.Epics[0].PortalURL)
	e := &Epic{Project: "p", Reference: "W-1"}
	WithPortalURLs("https://p", e)
	assert.NotEmpty(t, e.PortalURL)
	st := &Standing{Late: []Item{{Project: "p", Reference: "W-2"}}, Epics: []Epic{{Project: "p", Reference: "W-1"}}}
	WithPortalURLs("https://p", st)
	assert.NotEmpty(t, st.Late[0].PortalURL)
	mine := &MyWork{Groups: []WorkGroup{{Items: []Item{{Project: "p", Reference: "W-3"}}}}}
	WithPortalURLs("https://p", mine)
	assert.NotEmpty(t, mine.Groups[0].Items[0].PortalURL)
	list := []Epic{{Project: "p", Reference: "W-1"}}
	WithPortalURLs("https://p", list)
	assert.NotEmpty(t, list[0].PortalURL)
	items := []Item{{Project: "p", Reference: "W-1"}}
	WithPortalURLs("", items)
	assert.Empty(t, items[0].PortalURL, "no portal address sets none")
	WithPortalURLs("https://p", items)
	assert.NotEmpty(t, items[0].PortalURL)
	for _, v := range []any{(*Item)(nil), (*Epic)(nil), (*Board)(nil), (*Standing)(nil), (*MyWork)(nil)} {
		assert.NotPanics(t, func() { WithPortalURLs("https://p", v) })
	}
}

func TestRefusedErrorText(t *testing.T) {
	err := refused("no")
	var r *RefusedError
	require.True(t, errors.As(err, &r))
	assert.Equal(t, "no", err.Error())
}
