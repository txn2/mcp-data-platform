package apphttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appanswer"
	"github.com/txn2/mcp-data-platform/internal/application/appbundle"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/pgmigration"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

type store struct {
	apps     map[string]*application.Application
	releases []application.Release
}

func (s *store) Create(_ context.Context, a *application.Application) error {
	if s.apps[a.Name] != nil {
		return application.ErrNameTaken
	}
	a.ID = "app_" + a.Name
	s.apps[a.Name] = a
	return nil
}

func (s *store) find(id string) *application.Application {
	for _, a := range s.apps {
		if a.ID == id {
			return a
		}
	}
	return nil
}

func (s *store) Get(_ context.Context, id string) (*application.Application, error) {
	if a := s.find(id); a != nil {
		cp := *a
		return &cp, nil
	}
	return nil, application.ErrNotFound
}

func (s *store) GetByName(_ context.Context, name string) (*application.Application, error) {
	if a := s.apps[name]; a != nil {
		cp := *a
		return &cp, nil
	}
	return nil, application.ErrNotFound
}

func (s *store) List(context.Context) ([]application.Application, error) {
	out := make([]application.Application, 0, len(s.apps))
	for _, a := range s.apps {
		out = append(out, *a)
	}
	return out, nil
}

func (s *store) Page(ctx context.Context, limit, offset int) ([]application.Application, int, error) {
	all, err := s.List(ctx)
	slices.SortFunc(all, func(a, b application.Application) int { return strings.Compare(a.Name, b.Name) })
	from := min(offset, len(all))
	return all[from:min(from+limit, len(all))], len(all), err
}

func (s *store) Update(_ context.Context, a *application.Application) error {
	s.find(a.ID).Description = a.Description
	return nil
}

func (*store) SetContract(context.Context, string, int, string) error { return nil }

func (s *store) Delete(_ context.Context, id string) error {
	delete(s.apps, s.find(id).Name)
	return nil
}

func (s *store) AddPart(_ context.Context, id string, p application.Part) error {
	s.find(id).Parts = append(s.find(id).Parts, p)
	return nil
}

func (s *store) SetPartMode(_ context.Context, id, part, mode string) error {
	a := s.find(id)
	for i := range a.Parts {
		if a.Parts[i].ID == part {
			a.Parts[i].ReleaseMode = mode
			return nil
		}
	}
	return application.ErrNotFound
}

func (s *store) RemovePart(_ context.Context, id, _, _ string) error {
	a := s.find(id)
	if len(a.Parts) == 0 {
		return application.ErrNoPart
	}
	a.Parts = a.Parts[1:]
	return nil
}

func (*store) Owning(context.Context, string, string) (*application.Application, error) {
	return nil, application.ErrNotFound
}

func (s *store) SetSchema(_ context.Context, id string, h application.HeldSchema) error {
	a := s.find(id)
	a.Connection, a.Schema = h.Connection, h.Schema
	a.Parts = append(a.Parts, application.Part{Kind: application.KindSchema, ID: application.SchemaPartID(h.Connection, h.Schema)})
	return nil
}

func (*store) SetRunRole(context.Context, string, application.HeldSchema) error { return nil }

func (s *store) ClearSchema(_ context.Context, id string) error {
	a := s.find(id)
	a.Connection, a.Schema = "", ""
	return nil
}

func (s *store) Holding(_ context.Context, connection, schema string) (*application.Application, error) {
	for _, a := range s.apps {
		if a.Connection == connection && a.Schema == schema {
			cp := *a
			return &cp, nil
		}
	}
	return nil, application.ErrNotFound
}

func (*store) RunRoleOf(context.Context, string) (*application.RunRole, error) {
	return nil, application.ErrNoRunRole
}

func (*store) RunRoleIn(context.Context, string, string) (*application.RunRole, error) {
	return nil, application.ErrNoRunRole
}

func (s *store) Releases(context.Context, string) ([]application.Release, error) {
	return s.releases, nil
}

func (s *store) Release(_ context.Context, _ string, n int) (*application.Release, error) {
	for _, r := range s.releases {
		if r.Number == n {
			return &r, nil
		}
	}
	return nil, application.ErrNoRelease
}

func (s *store) Record(_ context.Context, id string, r application.Recorded) (*application.Release, error) {
	rel := r.Release
	rel.Number = len(s.releases) + 1
	s.releases = append(s.releases, rel)
	s.find(id).CurrentRelease = rel.Number
	return &rel, nil
}

type scripts struct{}

func (scripts) GetByID(_ context.Context, id string) (*script.Script, error) {
	return &script.Script{ID: id, OwnerEmail: "jane@example.com", Version: 1}, nil
}

func (scripts) GetVersion(context.Context, string, int) (*script.Version, error) {
	return &script.Version{}, nil
}

// bundles keeps what was imported; stop ends an import after its first script.
type bundles struct {
	imported *appbundle.Bundle
	stop     error
}

func (*bundles) Bundle(_ context.Context, actor application.Actor, ref string, _ int) (*appbundle.Bundle, error) {
	if !actor.Admin {
		return nil, application.ErrNotAllowed
	}
	return &appbundle.Bundle{Format: appbundle.Format, Application: appbundle.AppInfo{Name: ref}, Release: 1}, nil
}

func (b *bundles) ImportBundle(_ context.Context, _ application.Actor, bundle *appbundle.Bundle, _ map[string]string) (*appbundle.Imported, error) {
	b.imported = bundle
	if bundle == nil {
		return nil, &appsvc.RefusedError{Msg: "no bundle"}
	}
	if b.stop != nil {
		return nil, &appbundle.StoppedError{Imported: &appbundle.Imported{Application: bundle.Application.Name, Scripts: map[string]string{"orders-api": "created"}}, Err: b.stop}
	}
	return &appbundle.Imported{Application: bundle.Application.Name}, nil
}

type auditor struct{ events []middleware.AuditEvent }

func (a *auditor) Log(_ context.Context, ev middleware.AuditEvent) error {
	a.events = append(a.events, ev)
	return nil
}

type server struct {
	mux   *http.ServeMux
	who   *application.Actor
	audit *auditor
	b     *bundles
}

func newServer() *server {
	sv := &server{mux: http.NewServeMux(), audit: &auditor{}, b: &bundles{}}
	Register(sv.mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: &appsvc.Service{Store: &store{apps: map[string]*application.Application{}}, Scripts: scripts{}},
		Bundles: sv.b, Actor: func(*http.Request) *application.Actor { return sv.who }, Audit: sv.audit,
	})
	return sv
}

func (sv *server) do(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body == "" {
		r = httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody)
	} else {
		r = httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	}
	w := httptest.NewRecorder()
	sv.mux.ServeHTTP(w, r)
	return w
}

// The list is a page: in name order, with the total, no application's parts,
// and a paging value it cannot read refused by name (#3043).
func TestList_IsPaged(t *testing.T) {
	sv := newServer()
	sv.who = &application.Actor{Email: "jane@example.com"}
	for i := range 30 {
		require.Equal(t, http.StatusOK, sv.do(t, "POST", Prefix, fmt.Sprintf(`{"name":"shop-%02d"}`, i)).Code)
	}
	read := func(query string) (names []string, total int) {
		w := sv.do(t, "GET", Prefix+query, "")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var got struct {
			Applications []map[string]any `json:"applications"`
			Total        int              `json:"total"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		for _, a := range got.Applications {
			assert.NotContains(t, a, "parts")
			assert.Contains(t, a, "part_count")
			names = append(names, fmt.Sprint(a["name"]))
		}
		return names, got.Total
	}
	all, total := read("")
	assert.Len(t, all, 30)
	assert.Equal(t, 30, total)
	last, total := read("?limit=10&offset=20")
	assert.Equal(t, all[20:], last)
	assert.Equal(t, 30, total)
	past, total := read("?offset=99")
	assert.Empty(t, past)
	assert.Equal(t, 30, total)
	assert.Contains(t, sv.do(t, "GET", Prefix+"?offset=99", "").Body.String(), `"applications":[]`)

	for query, name := range map[string]string{
		"?limit=-1": "limit", "?limit=0": "limit", "?limit=ten": "limit", "?limit=": "limit", "?limit=1.5": "limit",
		"?offset=-1": "offset", "?offset=two": "offset",
	} {
		w := sv.do(t, "GET", Prefix+query, "")
		assert.Equal(t, http.StatusBadRequest, w.Code, query)
		assert.Contains(t, w.Body.String(), name+" is", query)
	}
	limit, _, err := paging(url.Values{"limit": {"9999"}})
	require.NoError(t, err)
	assert.Equal(t, maxPage, limit)
}

func TestRoutes(t *testing.T) {
	sv := newServer()
	assert.Equal(t, http.StatusUnauthorized, sv.do(t, "GET", Prefix, "").Code)

	sv.who = &application.Actor{Email: "jane@example.com"}
	w := sv.do(t, "POST", Prefix, `{"name":"shop","description":"d"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, http.StatusConflict, sv.do(t, "POST", Prefix, `{"name":"shop"}`).Code)
	assert.Equal(t, http.StatusUnprocessableEntity, sv.do(t, "POST", Prefix, `{"name":"Bad"}`).Code)
	assert.Equal(t, http.StatusBadRequest, sv.do(t, "POST", Prefix, `{`).Code)

	w = sv.do(t, "GET", Prefix, "")
	require.Equal(t, http.StatusOK, w.Code)
	var list listResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	assert.Equal(t, 1, list.Total)

	assert.Equal(t, http.StatusOK, sv.do(t, "PATCH", Prefix+"/shop", `{"description":"new"}`).Code)
	w = sv.do(t, "POST", Prefix+"/shop/parts", `{"kind":"script","id":"11111111-1111-1111-1111-111111111111"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, http.StatusForbidden, sv.do(t, "POST", Prefix+"/shop/release", `{}`).Code, "an owner does not release")
	assert.Equal(t, http.StatusForbidden, sv.do(t, "GET", Prefix+"/shop/export", "").Code)

	sv.who = &application.Actor{Email: "admin@example.com", Admin: true}
	w = sv.do(t, "POST", Prefix+"/shop/release", `{"note":"first"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w = sv.do(t, "GET", Prefix+"/shop", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"releases"`)
	assert.Contains(t, w.Body.String(), `"current_release"`)
	assert.Equal(t, http.StatusUnprocessableEntity, sv.do(t, "POST", Prefix+"/shop/rollback", `{}`).Code)
	assert.Equal(t, http.StatusNotFound, sv.do(t, "GET", Prefix+"/none", "").Code)

	w = sv.do(t, "GET", Prefix+"/shop/export", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Content-Disposition"), "shop-release-1.json")

	w = sv.do(t, "POST", Prefix+"/import", `{"bundle":{"format":"x","application":{"name":"shop"},"release":1},"map":{"orders":"orders"}}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, http.StatusUnprocessableEntity, sv.do(t, "POST", Prefix+"/import", `{}`).Code)
	assert.Equal(t, http.StatusBadRequest, sv.do(t, "POST", Prefix+"/import", `nope`).Code)
	// An import that stopped after it made something says what is there (#3368).
	sv.b.stop = &appsvc.RefusedError{Msg: "script stock-api could not be saved"}
	w = sv.do(t, "POST", Prefix+"/import", `{"bundle":{"format":"x","application":{"name":"shop"},"release":1}}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), `"detail":"script stock-api could not be saved"`)
	assert.Contains(t, w.Body.String(), `"scripts":{"orders-api":"created"}`)

	assert.Equal(t, http.StatusOK, sv.do(t, "DELETE", Prefix+"/shop/parts/script/11111111-1111-1111-1111-111111111111", "").Code)
	assert.Equal(t, http.StatusNotFound, sv.do(t, "DELETE", Prefix+"/shop/parts/script/x", "").Code)
	assert.Equal(t, http.StatusOK, sv.do(t, "DELETE", Prefix+"/shop", "").Code)

	var imported *middleware.AuditEvent
	for i, ev := range sv.audit.events {
		assert.Equal(t, "manage_application", ev.ToolName)
		assert.Equal(t, "portal", ev.Source)
		if ev.Parameters["command"] == "import" && ev.Success {
			imported = &sv.audit.events[i]
		}
	}
	require.NotNil(t, imported)
	_, carriesBundle := imported.Parameters["bundle"]
	assert.False(t, carriesBundle, "an import's audit row never holds the bundle")
	assert.Equal(t, "shop", imported.Parameters["application"])
}

func TestWithoutBundlesAndStatus(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: &appsvc.Service{Store: &store{apps: map[string]*application.Application{}}},
		Actor:   func(*http.Request) *application.Actor { return &application.Actor{Email: "a@b", Admin: true} },
	})
	for _, c := range []struct{ method, path, body string }{
		{"GET", Prefix + "/shop/export", ""}, {"POST", Prefix + "/import", `{"bundle":null}`},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), c.method, c.path, strings.NewReader(c.body)))
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, c.path)
	}
	assert.Equal(t, http.StatusInternalServerError, appanswer.Status(errors.New("boom")))
	assert.Equal(t, http.StatusConflict, appanswer.Status(application.ErrStale))
	assert.NotPanics(t, func() { Register(http.NewServeMux(), nil, Config{}) })
}

// A release whose migration the database refuses answers 422 with what the
// database said and which migrations stay applied; the audit row's text is the
// value-free summary alone (#3180).
func TestAFailedMigrationIsAnsweredToThePersonReleasing(t *testing.T) {
	failed := &postgreskit.FailedError{
		Summary:   "migration 4: postgres: statement failed with SQLSTATE 23505 (unique_violation)",
		Migration: &pgmigration.Failure{Migration: 4, SQLState: "23505", Message: "could not create", Detail: "Key (email)=(marker3180) is duplicated."},
	}
	answered := func(err error) (map[string]any, middleware.AuditEvent) {
		rows := &auditor{}
		h := &handler{cfg: Config{Audit: rows}}
		w := httptest.NewRecorder()
		h.record(httptest.NewRequestWithContext(context.Background(), "POST", "/", http.NoBody), application.Actor{}, "release", nil, err)
		h.answer(w, nil, err)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
		var body map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		require.Len(t, rows.events, 1)
		return body, rows.events[0]
	}

	for name, left := range map[string][]int{"none": nil, "two": {2, 3}} {
		body, row := answered(fmt.Errorf("nothing was released: %w", &appschema.FailedError{Err: failed, Left: left}))
		assert.Contains(t, body["detail"], "nothing was released", name)
		f, _ := body["failure"].(map[string]any)
		assert.Equal(t, "Key (email)=(marker3180) is duplicated.", f["detail"], name)
		stays, ok := body["stays_applied"].([]any)
		assert.True(t, ok, "[] for none, never absent")
		assert.Len(t, stays, len(left), name)
		assert.Contains(t, row.ErrorMessage, "SQLSTATE 23505")
		assert.NotContains(t, fmt.Sprintf("%+v %v", row, body["detail"]), "marker3180", name)
	}
	body, _ := answered(fmt.Errorf("nothing was rolled back: %w", failed))
	assert.NotContains(t, body, "stays_applied", "a rollback reverts; nothing says what stays")
}

// A page decides by the code of a refusal and by can_force, not by its words
// (#3371).
func TestAReleaseRefusedForASite(t *testing.T) {
	for code, force := range map[string]bool{application.SiteContract: true, application.SiteNotReady: false} {
		w := httptest.NewRecorder()
		Answer(w, nil, fmt.Errorf("releasing: %w", &application.SiteRefusedError{
			Msg: "nothing was released", Code: code, CanForce: force, Sites: []application.RefusedSite{{PartID: "store-web/prod"}},
		}))
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
		var body map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		assert.Equal(t, "urn:mcp-data-platform:problem:"+code, body["type"])
		assert.Equal(t, force, body["can_force"], "false is said, not left out")
		assert.Equal(t, []any{map[string]any{"part_id": "store-web/prod"}}, body["sites"])
	}
	w := httptest.NewRecorder()
	Answer(w, nil, &application.RefusedError{Msg: "no"})
	assert.NotContains(t, w.Body.String(), "can_force", "any other refusal says nothing of force")
}

// TestDatabasesRoute is the route the New application dialog fills its
// choices from (#2491): signed in only, never null, and absent without a
// source.
func TestDatabasesRoute(t *testing.T) {
	mux := http.NewServeMux()
	var who *application.Actor
	var asked application.Actor
	answer := []DatabaseChoice{{Connection: "orders", Schemas: []SchemaChoice{{Name: "shop", HeldBy: "shop"}, {Name: "public"}}}}
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: &appsvc.Service{Store: &store{apps: map[string]*application.Application{}}},
		Actor:   func(*http.Request) *application.Actor { return who },
		Databases: func(_ *http.Request, a application.Actor) []DatabaseChoice {
			asked = a
			if a.Email == "none@example.com" {
				return nil
			}
			return answer
		},
	})
	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), "GET", DatabasesPath, http.NoBody))
		return w
	}
	assert.Equal(t, http.StatusUnauthorized, get().Code)
	who = &application.Actor{Email: "jane@example.com", Roles: []string{"analyst"}}
	w := get()
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"connections":[{"connection":"orders","schemas":[{"name":"shop","held_by":"shop"},{"name":"public"}]}]}`, w.Body.String())
	assert.Equal(t, []string{"analyst"}, asked.Roles)
	who = &application.Actor{Email: "none@example.com"}
	assert.JSONEq(t, `{"connections":[]}`, get().Body.String())

	bare := http.NewServeMux()
	Register(bare, func(h http.Handler) http.Handler { return h }, Config{
		Service: &appsvc.Service{Store: &store{apps: map[string]*application.Application{}}},
		Actor:   func(*http.Request) *application.Actor { return who },
	})
	w = httptest.NewRecorder()
	bare.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), "GET", DatabasesPath, http.NoBody))
	assert.Equal(t, http.StatusNotFound, w.Code)
}

// TestPartViewsAndCandidates is #2527's route half: the page reads each part
// by name, and the Add parts dialog searches what may be added, with kind
// checked.
func TestPartViewsAndCandidates(t *testing.T) {
	sv := newServer()
	sv.who = &application.Actor{Email: "jane@example.com"}
	require.Equal(t, http.StatusOK, sv.do(t, "POST", Prefix, `{"name":"shop"}`).Code)
	require.Equal(t, http.StatusOK, sv.do(t, "POST", Prefix+"/shop/parts", `{"kind":"script","id":"11111111-1111-1111-1111-111111111111"}`).Code)

	w := sv.do(t, "GET", Prefix+"/shop", "")
	require.Equal(t, http.StatusOK, w.Code)
	var got struct {
		Parts []appsvc.PartView `json:"parts"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.Len(t, got.Parts, 1)
	assert.Equal(t, appsvc.PartOK, got.Parts[0].State)
	require.NotNil(t, got.Parts[0].LatestVersion)
	assert.Equal(t, 1, *got.Parts[0].LatestVersion)

	w = sv.do(t, "GET", Prefix+"/shop/candidates?q=x", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"candidates":[],"counts":{}}`, w.Body.String())
	assert.Equal(t, http.StatusUnprocessableEntity, sv.do(t, "GET", Prefix+"/shop/candidates?kind=table", "").Code)
	sv.who = &application.Actor{Email: "joe@example.com"}
	assert.Equal(t, http.StatusForbidden, sv.do(t, "GET", Prefix+"/shop/candidates", "").Code)
	sv.who = nil
	assert.Equal(t, http.StatusUnauthorized, sv.do(t, "GET", Prefix+"/shop/candidates", "").Code)
}
