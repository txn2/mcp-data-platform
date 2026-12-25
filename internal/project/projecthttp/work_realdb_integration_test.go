//go:build integration

package projecthttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/workundo"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

type realRoutes struct {
	t     *testing.T
	mux   *http.ServeMux
	steps *undo.Steps
}

// send asks as who and reads the answer into out, which may be nil.
func (s realRoutes) send(who, method, path, body string, out any) int {
	s.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("X-Who", who)
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if out != nil {
		require.NoError(s.t, json.Unmarshal(w.Body.Bytes(), out), w.Body.String())
	}
	return w.Code
}

// TestWorkIsMadeChangedAndTakenBackRealDB (#3318 to #3320): what is made can be
// taken back while nothing else happened to it; a change from an older version
// is refused with who saved since; and many are changed each by its own rule.
func TestWorkIsMadeChangedAndTakenBackRealDB(t *testing.T) {
	const priya, sam, vera = "priya@example.com", "sam@example.com", "vera@example.com"
	db, ctx := testdb.New(t), context.Background()
	store := projectstore.New(db)
	svc := &project.Service{Repo: store}
	require.NoError(t, store.Insert(ctx, &project.Project{ID: "prj_h", Name: "Harbor Street", Status: project.StatusActive}, project.Member{Email: priya, Role: project.RoleLead, AddedBy: priya}))
	for who, role := range map[string]string{sam: project.RoleMember, vera: project.RoleViewer} {
		_, err := svc.SetMember(ctx, project.Actor{Email: priya}, "prj_h", project.MemberInput{Email: who, Role: role}, nil)
		require.NoError(t, err)
	}
	s := realRoutes{t: t, mux: http.NewServeMux(), steps: undo.New(db)}
	caller := priya
	undoNew := &workundo.Service{DB: db, Projects: svc, Steps: s.steps, Actor: func(context.Context) (project.Actor, bool) { return project.Actor{Email: caller}, true }}
	undoNew.Register()
	(&API{
		Service: svc, UndoNew: undoNew,
		Work:  &workitem.Service{DB: db, Projects: svc, Now: time.Now, Team: func(context.Context, string, string) bool { return true }},
		Actor: func(r *http.Request) (project.Actor, bool) { return project.Actor{Email: r.Header.Get("X-Who")}, true },
	}).Register(s.mux, func(h http.Handler) http.Handler { return h })

	const work = "/api/v1/portal/projects/prj_h/work"
	made := func(title string) (out NewItem) {
		t.Helper()
		require.Equal(t, http.StatusCreated, s.send(priya, http.MethodPost, work, `{"title":"`+title+`"}`, &out))
		require.NotNil(t, out.Undo)
		return out
	}
	mistake, tills, keys := made("A mistake"), made("Order the tills"), made("Copy the keys")
	assert.Equal(t, http.StatusOK, s.send(vera, http.MethodGet, work+"/"+mistake.Reference, "", nil))
	require.NoError(t, undotest.TakeOn(ctx, s.steps, mistake.Undo.ID, priya))
	assert.Equal(t, http.StatusNotFound, s.send(priya, http.MethodGet, work+"/"+mistake.Reference, "", nil))

	var saved WorkView
	require.Equal(t, http.StatusOK, s.send(sam, http.MethodPatch, work+"/"+tills.Reference, `{"title":"Order six tills","base_version":1}`, &saved))
	assert.Equal(t, 2, saved.WorkItem.Version, "a change answers the item with its new version")
	var stale struct {
		Type      string `json:"type"`
		ChangedBy string `json:"changed_by"`
		ChangedAt string `json:"changed_at"`
	}
	require.Equal(t, http.StatusConflict, s.send(priya, http.MethodPatch, work+"/"+tills.Reference, `{"title":"Order the tills today","base_version":1}`, &stale))
	assert.Equal(t, sam, stale.ChangedBy)
	assert.Contains(t, stale.Type, "changed-since")
	assert.NotEmpty(t, stale.ChangedAt)
	require.ErrorIs(t, undotest.TakeOn(ctx, s.steps, tills.Undo.ID, priya), undo.ErrChanged, "somebody worked on it since")

	var many struct {
		Requested int      `json:"requested"`
		Applied   []string `json:"applied"`
		Skipped   []struct{ ID, Reason string }
	}
	body := `{"action":"change","ids":["` + tills.Reference + `","` + keys.Reference + `","OPS-999"],"args":{"assignee":"` + sam + `"}}`
	require.Equal(t, http.StatusOK, s.send(priya, http.MethodPost, work+"/bulk", body, &many))
	assert.Equal(t, []int{3, 2}, []int{many.Requested, len(many.Applied)})
	require.Len(t, many.Skipped, 1)
	assert.Equal(t, "OPS-999", many.Skipped[0].ID)
	require.Equal(t, http.StatusOK, s.send(vera, http.MethodPost, work+"/bulk", body, &many))
	assert.Empty(t, many.Applied, "a Viewer changes none of them")
	assert.Equal(t, http.StatusNotFound, s.send("olga@example.com", http.MethodGet, work+"/"+tills.Reference, "", nil))
}
