package pagehttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectlist"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/projecttest"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/internal/project/team"
)

const (
	priya = "priya@example.com"
	sam   = "sam@example.com"
	other = "other@example.com"
)

// server serves the routes for whoever X-Who names, over projects in memory.
func server(t *testing.T) (*project.Service, http.Handler) {
	t.Helper()
	repo := projecttest.New()
	svc := &project.Service{Repo: repo}
	people := func(context.Context) ([]roster.Person, error) {
		return []roster.Person{{Email: priya, Name: "Priya Shah"}, {Email: sam, Name: "Sam Ortiz", Personas: []string{"engineer"}}}, nil
	}
	facts := func(ctx context.Context, ids []string, _ string) (map[string]projectlist.Fact, error) {
		out := map[string]projectlist.Fact{}
		for _, id := range ids {
			chain, err := repo.Chain(ctx, id)
			if err != nil {
				return nil, err
			}
			for i, up := range chain {
				f := projectlist.Fact{Key: "KEY"}
				if i+1 < len(chain) {
					f.Parent = chain[i+1]
				}
				out[up] = f
			}
		}
		return out, nil
	}
	api := &API{
		Service: svc, Below: repo.Children,
		List: &projectlist.Lister{Projects: svc, Members: repo.Members, Facts: facts, People: people, Now: time.Now},
		Team: &team.Service{Projects: svc, People: people},
		Actor: func(r *http.Request) (project.Actor, bool) {
			who := r.Header.Get("X-Who")
			a := project.Actor{Email: who}
			if who == sam {
				a.Personas = []string{"engineer"}
			}
			return a, who != ""
		},
		External: func(_ context.Context, email string) bool { return strings.HasSuffix(email, "@printing.example") },
		Deleted: func(_ context.Context, actor project.Actor, id string) (*projectstore.Gone, error) {
			switch {
			case id == "prj_broken":
				return nil, errors.New("db down")
			case id == "prj_gone" && actor.Email == priya:
				return &projectstore.Gone{Name: "River Mall", By: sam, At: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)}, nil
			}
			return nil, project.ErrNotFound
		},
	}
	mux := http.NewServeMux()
	api.Register(mux, func(h http.Handler) http.Handler { return h })
	return svc, mux
}

// call sends a request, given as its method and its path, as who.
func call(t *testing.T, h http.Handler, who, request, body string) (code int, answer map[string]any) {
	t.Helper()
	method, path, _ := strings.Cut(request, " ")
	r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	if who != "" {
		r.Header.Set("X-Who", who)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	out := map[string]any{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
	return w.Code, out
}

// you is what an answer says of its reader.
func you(t *testing.T, answer map[string]any) map[string]any {
	t.Helper()
	out, ok := answer["you"].(map[string]any)
	require.True(t, ok, answer)
	return out
}

func made(t *testing.T, svc *project.Service, name, parent string) string {
	t.Helper()
	p, err := svc.Create(context.Background(), project.Actor{Email: priya}, project.CreateInput{Name: name, Parent: parent})
	require.NoError(t, err)
	return p.ID
}

// TestThePagesOfAProject: each route answers its caller, and to someone who is
// not on the project none of them says that it exists.
func TestThePagesOfAProject(t *testing.T) {
	svc, h := server(t)
	up := made(t, svc, "Store openings", "")
	id := made(t, svc, "Harbor Street", up)
	at := base + "/" + id

	code, page := call(t, h, priya, "GET "+base+"/list?q=harbor", "")
	require.Equal(t, http.StatusOK, code, page)
	assert.EqualValues(t, 1, page["total"])
	assert.EqualValues(t, 2, page["all"])
	code, _ = call(t, h, priya, "GET "+base+"/list?sort=color", "")
	assert.Equal(t, http.StatusBadRequest, code)

	code, head := call(t, h, priya, "GET "+at+"/header", "")
	require.Equal(t, http.StatusOK, code, head)
	assert.Equal(t, "Harbor Street", head["name"])
	assert.Equal(t, "Store openings", head["parent"])
	assert.Equal(t, "lead", you(t, head)["role"])
	assert.Equal(t, true, you(t, head)["only_lead"])
	_, head = call(t, h, priya, "GET "+base+"/"+up+"/header", "")
	assert.EqualValues(t, 2, head["height"])
	assert.Len(t, head["sub_projects"], 1)

	code, out := call(t, h, priya, "POST "+at+"/members", `{"members":[{"email":"`+sam+`","role":"viewer"},{"persona":"engineer","role":"member"}]}`)
	require.Equal(t, http.StatusOK, code, out)
	assert.Len(t, out["members"], 2)
	code, v := call(t, h, sam, "GET "+at+"/team", "")
	require.Equal(t, http.StatusOK, code, v)
	assert.Equal(t, "member", you(t, v)["role"])
	_, head = call(t, h, sam, "GET "+at+"/header", "")
	assert.EqualValues(t, 3, head["team"], "the lines of its own team, as its page lists them (#3327)")
	assert.Len(t, v["own"], 3)
	assert.Equal(t, v["people"], head["people"], "how many people can open it is another number")
	code, who := call(t, h, sam, "GET "+at+"/people?persona=engineer", "")
	require.Equal(t, http.StatusOK, code, who)
	assert.EqualValues(t, 1, who["total"])
	code, effect := call(t, h, priya, "POST "+at+"/members/preview", `{"remove":[{"persona":"engineer"}]}`)
	require.Equal(t, http.StatusOK, code, effect)
	assert.EqualValues(t, 1, effect["total"])
	code, _ = call(t, h, sam, "POST "+at+"/members/preview", `{"remove":[{"persona":"engineer"}]}`)
	assert.Equal(t, http.StatusForbidden, code)
	code, move := call(t, h, priya, "GET "+at+"/move-preview?parent=", "")
	require.Equal(t, http.StatusOK, code, move)
	assert.Equal(t, []any{}, move["in"])
	code, move = call(t, h, priya, "GET "+at+"/move-preview?parent="+id, "")
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, move["detail"], "cannot be moved under itself")

	for _, path := range []string{"/header", "/team", "/people", "/move-preview"} {
		code, _ := call(t, h, other, "GET "+at+path, "")
		assert.Equal(t, http.StatusNotFound, code, path)
		code, _ = call(t, h, "", "GET "+at+path, "")
		assert.Equal(t, http.StatusUnauthorized, code, path)
	}
	for _, path := range []string{"/members", "/members/preview"} {
		code, _ := call(t, h, other, "POST "+at+path, `{"members":[{"email":"other@example.com"}],"set":[{"email":"other@example.com"}]}`)
		assert.Equal(t, http.StatusNotFound, code, path)
		code, _ = call(t, h, priya, "POST "+at+path, `{`)
		assert.Equal(t, http.StatusBadRequest, code, path)
	}
	_, page = call(t, h, other, "GET "+base+"/list", "")
	assert.EqualValues(t, 0, page["all"])
}

// TestSomeoneFromOutsideRefusesTheWholeCall (#3327): the others are not added
// either, and the answer says who.
func TestSomeoneFromOutsideRefusesTheWholeCall(t *testing.T) {
	svc, h := server(t)
	id := made(t, svc, "Harbor Street", "")
	code, out := call(t, h, priya, "POST "+base+"/"+id+"/members", `{"members":[{"email":"`+sam+`","role":"member"},{"email":"dana@printing.example","role":"viewer"}]}`)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, out["detail"], "No one was added. dana@printing.example has an external persona and cannot be added to a project")
	_, v := call(t, h, priya, "GET "+base+"/"+id+"/team", "")
	assert.Len(t, v["own"], 1)
}

// TestADeletedProject (#3316): the people who could open it read who deleted
// it; anyone else reads what they read of a project that never was.
func TestADeletedProject(t *testing.T) {
	_, h := server(t)
	code, out := call(t, h, priya, "GET "+base+"/prj_gone/header", "")
	assert.Equal(t, http.StatusGone, code)
	assert.Equal(t, []any{"River Mall", sam, "2026-12-20T09:00:00Z"}, []any{out["name"], out["deleted_by"], out["deleted_at"]})
	code, gone := call(t, h, other, "GET "+base+"/prj_gone/header", "")
	assert.Equal(t, http.StatusNotFound, code)
	_, never := call(t, h, other, "GET "+base+"/prj_never/header", "")
	assert.Equal(t, never, gone)
	code, _ = call(t, h, priya, "GET "+base+"/prj_broken/header", "")
	assert.Equal(t, http.StatusInternalServerError, code)
}
