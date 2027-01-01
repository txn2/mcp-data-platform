//go:build integration

package projecthttp

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

type linksNothing struct{}

func (linksNothing) Histories(context.Context, project.Actor, string, []string) (map[string]timeline.Reach, error) {
	return map[string]timeline.Reach{}, nil
}

// TestStartAndDueAreOneChangeRealDB (#3591): the two dates are set, changed and
// cleared together, each time with one entry of the history and one line of the
// Timeline that names them before and after; a start after the due date, a
// Viewer and an older version are refused and change nothing; and what is late is
// the due date alone.
func TestStartAndDueAreOneChangeRealDB(t *testing.T) {
	const priya, vera = "priya@example.com", "vera@example.com"
	db, ctx := testdb.New(t), context.Background()
	store := projectstore.New(db)
	svc := &project.Service{Repo: store}
	require.NoError(t, store.Insert(ctx, &project.Project{ID: "prj_h", Name: "Harbor Street", Status: project.StatusActive}, project.Member{Email: priya, Role: project.RoleLead, AddedBy: priya}))
	_, err := svc.SetMember(ctx, project.Actor{Email: priya}, "prj_h", project.MemberInput{Email: vera, Role: project.RoleViewer}, nil)
	require.NoError(t, err)
	s := realRoutes{t: t, mux: http.NewServeMux(), steps: undo.New(db)}
	(&API{
		Service: svc, Timeline: &timeline.Service{Projects: svc, Histories: linksNothing{}, DB: db},
		Work:  &workitem.Service{DB: db, Projects: svc, Now: time.Now, Team: func(context.Context, string, string) bool { return true }},
		Actor: func(r *http.Request) (project.Actor, bool) { return project.Actor{Email: r.Header.Get("X-Who")}, true },
	}).Register(s.mux, func(h http.Handler) http.Handler { return h })

	const base = "/api/v1/portal/projects/prj_h"
	var item NewItem
	require.Equal(t, http.StatusCreated, s.send(priya, http.MethodPost, base+"/work", `{"title":"Order the tills","start":"2027-01-04","due":"2027-01-15"}`, &item))
	assert.Equal(t, []string{"2027-01-04", "2027-01-15"}, []string{item.Start, item.Due})
	var ongoing, dated NewEpic
	require.Equal(t, http.StatusCreated, s.send(priya, http.MethodPost, base+"/epics", `{"title":"Support","ongoing":true,"start":"2027-01-04"}`, &ongoing))
	assert.Equal(t, []string{"2027-01-04", ""}, []string{ongoing.Start, ongoing.Due}, "an ongoing epic has a start alone")
	require.Equal(t, http.StatusCreated, s.send(priya, http.MethodPost, base+"/epics", `{"title":"Opening","start":"2020-01-04"}`, &dated))
	assert.False(t, dated.Late, "a start that passed makes nothing late")

	for _, tc := range []struct {
		who, path, body string
		status          int
		detail          string
	}{
		{priya, "/work/" + item.Reference, `{"start":"2027-01-16"}`, http.StatusBadRequest, "The start date, 2027-01-16, is after the due date, 2027-01-15."},
		{priya, "/work/" + item.Reference, `{"due":"2027-01-03"}`, http.StatusBadRequest, "The start date, 2027-01-04, is after the due date, 2027-01-03."},
		{priya, "/work/" + dated.Reference, `{"start":"2027-02-02","due":"2027-02-01"}`, http.StatusBadRequest, "The start date, 2027-02-02, is after the due date, 2027-02-01."},
		{priya, "/work/" + ongoing.Reference, `{"due":"2027-02-01"}`, http.StatusBadRequest, "has no due date"},
		{vera, "/work/" + item.Reference, `{"start":"2027-01-05","due":"2027-01-16"}`, http.StatusForbidden, "needs Member or Lead"},
	} {
		var said struct{ Detail string }
		assert.Equal(t, tc.status, s.send(tc.who, http.MethodPatch, base+tc.path, tc.body, &said), tc.body)
		assert.Contains(t, said.Detail, tc.detail)
	}

	patch := func(body string, version int) workitem.Item {
		t.Helper()
		var out WorkView
		require.Equal(t, http.StatusOK, s.send(priya, http.MethodPatch, base+"/work/"+item.Reference, body, &out), body)
		assert.Equal(t, version, out.WorkItem.Version, "one change raises the version once")
		return *out.WorkItem
	}
	moved := patch(`{"start":"2027-01-11","due":"2027-01-22","base_version":1}`, 2)
	assert.Equal(t, []string{"2027-01-11", "2027-01-22"}, []string{moved.Start, moved.Due})
	var stale struct{ Detail string }
	assert.Equal(t, http.StatusConflict, s.send(priya, http.MethodPatch, base+"/work/"+item.Reference, `{"start":"2027-01-12","base_version":1}`, &stale))
	assert.Contains(t, stale.Detail, "set its start date to 2027-01-11 and its due date to 2027-01-22")
	patch(`{"start":""}`, 3)
	back := patch(`{"start":"2027-01-04","due":"2027-01-15","base_version":3}`, 4)
	cleared := patch(`{"start":"","due":""}`, 5)
	assert.Equal(t, []string{"", "", "2027-01-04"}, []string{cleared.Start, cleared.Due, back.Start})

	history := []string{}
	var read WorkView
	require.Equal(t, http.StatusOK, s.send(vera, http.MethodGet, base+"/work/"+item.Reference, "", &read))
	for _, c := range read.WorkItem.History {
		history = append(history, c.Action+" "+c.From+" > "+c.To)
	}
	assert.Equal(t, []string{
		"work_created  > backlog", "work_dates  > 2027-01-04/2027-01-15", "work_dates 2027-01-04/2027-01-15 > 2027-01-11/2027-01-22",
		"work_start 2027-01-11 > ", "work_dates /2027-01-22 > 2027-01-04/2027-01-15", "work_dates 2027-01-04/2027-01-15 > ",
	}, history)

	said := func(what string) []string {
		t.Helper()
		var lines timeline.Lines
		require.Equal(t, http.StatusOK, s.send(vera, http.MethodGet, base+"/timeline/lines?kind=work&what="+what, "", &lines))
		out := []string{}
		for _, l := range lines.Lines {
			text := ""
			for _, p := range l.Said {
				text += p.Text + p.Name + p.Day
			}
			out = append(out, text)
		}
		return out
	}
	name := item.Reference + " Order the tills"
	assert.Equal(t, []string{
		"removed the dates start 2027-01-04, due 2027-01-15 from " + name,
		"changed the dates of " + name + " from due 2027-01-22 to start 2027-01-04, due 2027-01-15",
		"changed the dates of " + name + " from start 2027-01-04, due 2027-01-15 to start 2027-01-11, due 2027-01-22",
		"set the dates of " + name + " to start 2027-01-04, due 2027-01-15",
	}, said("work:due"))
	starts := said("work:start")
	assert.Len(t, starts, 7, "both dates, the start alone, and those of the epics: %v", starts)
	assert.Contains(t, starts, "removed the start date 2027-01-11 from "+name)
	assert.Contains(t, starts, "set the start date of the epic Support to 2027-01-04")
}
