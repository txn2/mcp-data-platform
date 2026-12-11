package teamhttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
)

type fake struct {
	asked siteteam.GrantRequest
	err   error
	gone  string
}

func (f *fake) List(context.Context, sitesvc.Actor, string) ([]siteteam.Grant, error) {
	return []siteteam.Grant{{ProjectID: "prj_web", Level: site.LevelView, People: []string{}, Personas: []string{}, PeopleCount: 3}}, f.err
}

func (*fake) Candidates(context.Context, sitesvc.Actor, string) ([]siteteam.ProjectRef, error) {
	return []siteteam.ProjectRef{{ID: "prj_web", Name: "Website redesign"}}, nil
}

func (f *fake) Grant(_ context.Context, _ sitesvc.Actor, _ string, req siteteam.GrantRequest) (*siteteam.Grant, error) {
	f.asked = req
	return &siteteam.Grant{ProjectID: req.Project, Level: req.Level}, f.err
}

func (f *fake) Revoke(_ context.Context, _ sitesvc.Actor, _, projectID string) error {
	f.gone = projectID
	return f.err
}

func TestTeamGrants(t *testing.T) {
	f, signedIn := &fake{}, true
	var audited []string
	mux := http.NewServeMux()
	Register(mux, Deps{
		Teams: f,
		Who: func(w http.ResponseWriter, r *http.Request) (Caller, *http.Request, bool) {
			if !signedIn {
				w.WriteHeader(http.StatusUnauthorized)
			}
			return Caller{Actor: sitesvc.Actor{Email: "pat@example.com"}, Record: func(_ context.Context, cmd string, params map[string]any, err error) {
				project, _ := params["project"].(string)
				audited = append(audited, cmd+":"+project+":"+map[bool]string{true: "ok", false: "failed"}[err == nil])
			}}, r, signedIn
		},
		Fail: func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusTeapot) },
	})
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body)))
		return rec
	}
	const base = "/api/v1/portal/sites/acme-web/team-grants"

	rec := do(http.MethodGet, base, "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"people_count":3`)
	assert.Contains(t, rec.Body.String(), `"projects":[{"id":"prj_web","name":"Website redesign"}]`)

	rec = do(http.MethodPut, base+"/prj_web", `{"level":"view","environments":["dev"]}`)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, siteteam.GrantRequest{Project: "prj_web", Level: "view", Environments: []string{"dev"}}, f.asked)
	assert.Equal(t, http.StatusBadRequest, do(http.MethodPut, base+"/prj_web", `{`).Code)

	assert.Equal(t, http.StatusNoContent, do(http.MethodDelete, base+"/prj_web", "").Code)
	assert.Equal(t, "prj_web", f.gone)

	f.err = errors.New("refused")
	assert.Equal(t, http.StatusTeapot, do(http.MethodGet, base, "").Code)
	assert.Equal(t, http.StatusTeapot, do(http.MethodPut, base+"/prj_web", `{}`).Code)
	assert.Equal(t, http.StatusTeapot, do(http.MethodDelete, base+"/prj_web", "").Code)
	assert.Equal(t, []string{"grant:prj_web:ok", "revoke:prj_web:ok", "grant:prj_web:failed", "revoke:prj_web:failed"}, audited)

	signedIn = false
	assert.Equal(t, http.StatusUnauthorized, do(http.MethodGet, base, "").Code)
	assert.Equal(t, http.StatusUnauthorized, do(http.MethodPut, base+"/prj_web", `{}`).Code)
	assert.Equal(t, http.StatusUnauthorized, do(http.MethodDelete, base+"/prj_web", "").Code)

	none := http.NewServeMux()
	Register(none, Deps{})
	rec = httptest.NewRecorder()
	none.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, base, nil))
	assert.Equal(t, http.StatusNotFound, rec.Code, "no sites, no routes")
}
