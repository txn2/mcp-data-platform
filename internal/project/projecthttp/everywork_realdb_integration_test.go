//go:build integration

package projecthttp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestTwentyItemsOfFourProjectsRealDB (#3709): Sam is a Member of two projects,
// a Viewer of one and not on the fourth. A change of five items of each is made
// where he may and refused, with why, where he may not; it is taken back with
// the versions it answered, but not over a later change.
func TestTwentyItemsOfFourProjectsRealDB(t *testing.T) {
	const priya, sam = "priya@example.com", "sam@example.com"
	db, ctx := testdb.New(t), context.Background()
	store := projectstore.New(db)
	svc := &project.Service{Repo: store}
	work := &workitem.Service{DB: db, Projects: svc, Now: time.Now, Team: func(context.Context, string, string) bool { return true }}
	s := realRoutes{t: t, mux: http.NewServeMux()}
	(&API{Service: svc, Work: work, Actor: func(r *http.Request) (project.Actor, bool) {
		return project.Actor{Email: r.Header.Get("X-Who")}, true
	}}).Register(s.mux, func(h http.Handler) http.Handler { return h })

	items := []ItemPatch{}
	projectOf := map[string]string{}
	mine := sam
	for i, role := range []string{project.RoleMember, project.RoleMember, project.RoleViewer, ""} {
		id := fmt.Sprintf("prj_%d", i)
		require.NoError(t, store.Insert(ctx, &project.Project{ID: id, Name: "Store " + id, Status: project.StatusActive}, project.Member{Email: priya, Role: project.RoleLead, AddedBy: priya}))
		if role != "" {
			_, err := svc.SetMember(ctx, project.Actor{Email: priya}, id, project.MemberInput{Email: sam, Role: role}, nil)
			require.NoError(t, err)
		}
		for n := range 5 {
			it, err := work.CreateItem(ctx, project.Actor{Email: priya}, workitem.ItemInput{Project: id, Title: fmt.Sprintf("Item %d", n), Text: "Notes", Assignee: priya})
			require.NoError(t, err)
			items = append(items, ItemPatch{Ref: it.ID, WorkPatch: WorkPatch{Assignee: &mine}})
			projectOf[it.ID] = id
		}
	}
	send := func(who string, items []ItemPatch) (out ItemsChanged) {
		t.Helper()
		body, err := json.Marshal(ItemPatches{Items: items})
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, s.send(who, http.MethodPost, "/api/v1/portal/work/bulk", string(body), &out))
		return out
	}
	out := send(sam, items)
	require.Len(t, out.Items, 10)
	for _, it := range out.Items {
		assert.Equal(t, []any{sam, 2, ""}, []any{it.Assignee, it.Version, it.Text})
	}
	require.Len(t, out.Refused, 10)
	for _, r := range out.Refused {
		if projectOf[r.Ref] == "prj_2" {
			assert.Contains(t, r.Reason, "Store prj_2", "a Viewer is told in which project")
			continue
		}
		assert.Equal(t, "prj_3", projectOf[r.Ref])
		assert.Equal(t, `no epic or work item "`+r.Ref+`" in a project you are on the team of`, r.Reason, "as one that does not exist")
	}

	due, was := "2027-01-15", priya
	send(priya, []ItemPatch{{Ref: out.Items[0].ID, WorkPatch: WorkPatch{Due: &due}}})
	back := make([]ItemPatch, 0, len(out.Items))
	for _, it := range out.Items {
		back = append(back, ItemPatch{Ref: it.ID, WorkPatch: WorkPatch{Assignee: &was, BaseVersion: it.Version}})
	}
	undone := send(sam, back)
	assert.Len(t, undone.Items, 9)
	require.Len(t, undone.Refused, 1)
	assert.Contains(t, undone.Refused[0].Reason, priya, "changed by Priya since")

	assert.Equal(t, http.StatusBadRequest, s.send(sam, http.MethodPost, "/api/v1/portal/work/bulk", `{"items":[`+strings.TrimSuffix(strings.Repeat(`{"ref":"x"},`, maxAcross+1), ",")+`]}`, nil))
}
