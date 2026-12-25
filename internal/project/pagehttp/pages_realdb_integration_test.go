//go:build integration

package pagehttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkundo"
	"github.com/txn2/mcp-data-platform/internal/project/projectpages"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/projecttest"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// TestThePagesOfAProjectOverHTTPRealDB (#3317, #3323, #3324): a page is added,
// saved, moved and deleted by a Member, refused to a Viewer, and not there for
// anyone else; the second of two people is told who saved; an item is taken out
// with a way back.
func TestThePagesOfAProjectOverHTTPRealDB(t *testing.T) {
	db, ctx := testdb.New(t), context.Background()
	store, pages, steps := projectstore.New(db), knowledgepage.NewPostgresStore(db), undo.New(db)
	svc := &project.Service{Repo: store, Items: projecttest.Items{Open: map[string][]string{sam: {"asset/ast_1"}}}}
	require.NoError(t, store.Insert(ctx, &project.Project{ID: "prj_h", Name: "Harbor Street", Status: project.StatusActive}, project.Member{Email: priya, Role: project.RoleLead, AddedBy: priya}))
	const vera = "vera@example.com"
	for who, role := range map[string]string{sam: project.RoleMember, vera: project.RoleViewer} {
		_, err := svc.SetMember(ctx, project.Actor{Email: priya}, "prj_h", project.MemberInput{Email: who, Role: role}, nil)
		require.NoError(t, err)
	}
	caller := func(context.Context) (project.Actor, bool) { return project.Actor{Email: sam}, true }
	own := &projectpages.Service{
		DB: db, Projects: svc, Store: pages, Steps: steps, Actor: caller,
		Within: func(ctx context.Context, _ string) context.Context { return ctx },
		Revisions: func(context.Context, string, int, int) ([]projectpages.Revision, int, error) {
			return []projectpages.Revision{{Version: 1}}, 1, nil
		},
	}
	own.Register()
	links := &linkundo.Service{DB: db, Projects: svc, Steps: steps, Actor: caller}
	links.Register()
	api := &API{Service: svc, Pages: own, Links: links, Actor: func(r *http.Request) (project.Actor, bool) {
		return project.Actor{Email: r.Header.Get("X-Who")}, r.Header.Get("X-Who") != ""
	}}
	mux := http.NewServeMux()
	api.Register(mux, func(h http.Handler) http.Handler { return h })
	routes := basedon.Guard("/api/v1/", mux)
	send := func(who, method, path, body, version string) (int, map[string]any) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/portal/projects/prj_h/"+path, strings.NewReader(body))
		r.Header.Set("X-Who", who)
		if version != "" {
			r.Header.Set(basedon.Header, `"`+version+`"`)
		}
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		out := map[string]any{}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
		return w.Code, out
	}
	add := func(title string) string {
		t.Helper()
		code, page := send(sam, http.MethodPost, "pages", `{"title":"`+title+`"}`, "")
		require.Equal(t, http.StatusOK, code, page)
		id, _ := page["id"].(string)
		return id
	}
	tills, cards := add("Tills"), add("Cards")

	code, page := send(sam, http.MethodPut, "pages/"+cards, `{"title":"Cards","body":"Ask for another.","under":"`+tills+`"}`, "1")
	require.Equal(t, http.StatusOK, code, page)
	assert.Equal(t, []any{2.0, tills, "Ask for another."}, []any{page["version"], page["parent_page_id"], page["body"]})
	code, stale := send(priya, http.MethodPut, "pages/"+cards, `{"title":"Cards","body":"Ask for cash."}`, "1")
	assert.Equal(t, http.StatusConflict, code)
	assert.Equal(t, sam, stale["changed_by"])
	code, said := send(sam, http.MethodPost, "pages/"+tills+"/move", `{"under":"`+cards+`"}`, "")
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, said["detail"], "under itself")
	code, _ = send(sam, http.MethodPost, "pages/"+cards+"/move", `{"under":""}`, "")
	assert.Equal(t, http.StatusOK, code)
	code, list := send(vera, http.MethodGet, "pages/list?q=another", "", "")
	assert.Equal(t, http.StatusOK, code)
	assert.Len(t, list["own"], 1)
	code, versions := send(vera, http.MethodGet, "pages/"+cards+"/versions/list", "", "")
	assert.Equal(t, []any{http.StatusOK, 1.0}, []any{code, versions["total"]})
	code, first := send(vera, http.MethodGet, "pages/"+cards+"/versions/1", "", "")
	assert.Equal(t, []any{http.StatusOK, ""}, []any{code, first["body"]})
	code, _ = send(vera, http.MethodGet, "pages/"+cards+"/versions/one", "", "")
	assert.Equal(t, http.StatusNotFound, code)

	for _, c := range [][3]string{
		{http.MethodPost, "pages", `{"title":"Mine"}`},
		{http.MethodPut, "pages/" + cards, `{"title":"Mine"}`},
		{http.MethodPost, "pages/" + cards + "/move", `{}`},
		{http.MethodDelete, "pages/" + cards, ``},
	} {
		code, _ = send(vera, c[0], c[1], c[2], "")
		assert.Equal(t, http.StatusForbidden, code, c)
		code, _ = send(other, c[0], c[1], c[2], "")
		assert.Equal(t, http.StatusNotFound, code, c)
	}
	for _, path := range []string{"pages/list", "pages/" + cards, "pages/" + cards + "/versions/list", "pages/" + cards + "/versions/1"} {
		code, _ = send(other, http.MethodGet, path, "", "")
		assert.Equal(t, http.StatusNotFound, code, path)
	}
	code, _ = send(sam, http.MethodPost, "pages", `not json`, "")
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = send(sam, http.MethodDelete, "pages/"+cards+"?below=keep", "", "")
	assert.Equal(t, http.StatusBadRequest, code)

	back := func(answer map[string]any) string {
		t.Helper()
		ticket, _ := answer["undo"].(map[string]any)
		id, _ := ticket["id"].(string)
		require.NotEmpty(t, id, answer)
		return id
	}
	code, gone := send(sam, http.MethodDelete, "pages/"+tills+"?below=delete", "", "")
	assert.Equal(t, http.StatusOK, code)
	code, _ = send(sam, http.MethodGet, "pages/"+tills, "", "")
	assert.Equal(t, http.StatusNotFound, code)
	require.NoError(t, undotest.TakeOn(ctx, steps, back(gone), sam))
	code, _ = send(sam, http.MethodGet, "pages/"+tills, "", "")
	assert.Equal(t, http.StatusOK, code)

	require.NoError(t, store.AddLink(ctx, project.Link{ProjectID: "prj_h", Kind: project.KindAsset, ItemID: "ast_1", LinkedBy: priya}))
	code, _ = send(vera, http.MethodPost, "items/take-out", `{"kind":"asset","id":"ast_1"}`, "")
	assert.Equal(t, http.StatusForbidden, code)
	code, out := send(sam, http.MethodPost, "items/take-out", `{"kind":"asset","id":"ast_1"}`, "")
	assert.Equal(t, http.StatusOK, code)
	require.NoError(t, undotest.TakeOn(ctx, steps, back(out), sam))
	kept, err := store.Links(ctx, []string{"prj_h"})
	require.NoError(t, err)
	assert.Len(t, kept, 1)
}
