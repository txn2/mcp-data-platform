//go:build integration

package sitehttp

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/adminhttp"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsrc"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitedomain"
	"github.com/txn2/mcp-data-platform/internal/site/siterequests"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
	"github.com/txn2/mcp-data-platform/internal/site/sitewire"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// pages is the portal's Sites routes over a real database, assembled as the
// server assembles them.
type pages struct {
	t         *testing.T
	db        *sql.DB
	rt        *sitewire.Runtime
	mux       *http.ServeMux
	objects   *memObjects
	approvals *approval.Service
	audit     *memAudit
	told      []notification.Payload
}

// directory is everyone who has signed in: lea leads the project "Spring
// sale", the persona of dee is on its team, and cloe's account is closed.
var directory = []roster.Person{
	{Email: userOwner.Email, Personas: userOwner.Roles},
	{Email: userManager.Email, Personas: userManager.Roles},
	{Email: userViewer.Email, Personas: userViewer.Roles},
	{Email: userStranger.Email, Personas: userStranger.Roles},
	{Email: userAdmin.Email, Personas: userAdmin.Roles},
	{Email: "lea@example.com", Name: "Lea Lind", Personas: []string{"designer"}},
	{Email: "dee@example.com", Name: "Dee Dahl", Personas: []string{"designer"}},
	{Email: "cloe@example.com", Personas: []string{}, Out: true, Closed: true},
	{Email: "exa@example.net", Personas: []string{"supplier"}, Out: true},
}

// saleTeam is the project "Spring sale", which jane sees and mo does not.
type saleTeam struct{}

const sale = "prj_sale"

func (saleTeam) stand(email string, personas []string, external bool) teamgrant.Standing {
	switch {
	case external:
	case email == "lea@example.com":
		return teamgrant.Standing{ByEmail: true, Manages: true, Role: "lead"}
	case slices.Contains(personas, "designer"):
		return teamgrant.Standing{ByPersona: true, Role: "member"}
	}
	return teamgrant.Standing{}
}

func (s saleTeam) Standing(_ context.Context, _, email, persona string) (teamgrant.Standing, error) {
	return s.stand(email, []string{persona}, false), nil
}

func (s saleTeam) Stands(context.Context, string) (func(string, []string, bool) teamgrant.Standing, error) {
	return s.stand, nil
}

func (saleTeam) Linked(_ context.Context, a sitesvc.Actor, id, _ string) (string, bool) {
	return "Spring sale", id == sale && a.Email == userOwner.Email
}

func (saleTeam) Reach(context.Context, sitesvc.Actor, string) (people, personas []string, ok bool) {
	return []string{"lea@example.com"}, []string{"designer"}, true
}
func (saleTeam) Count(context.Context, string) (people, personas int)                 { return 1, 1 }
func (saleTeam) Note(context.Context, sitesvc.Actor, string, string, map[string]any)  {}
func (saleTeam) Linking(context.Context, sitesvc.Actor, string) []siteteam.ProjectRef { return nil }

func (p *pages) Notify(_ context.Context, _, _ string, n notification.Payload) (bool, error) {
	p.told = append(p.told, n)
	return true, nil
}

const shop = base + "/shop"

// newPages holds the site shop with dev, stage and prod, prod needing an
// approval: jane owns it, mo manages it, vi can view prod, and joe knows
// nothing of it.
func newPages(t *testing.T) *pages {
	t.Helper()
	db := testdb.New(t)
	p := &pages{t: t, db: db, mux: http.NewServeMux(), objects: &memObjects{put: map[string][]byte{}}, audit: &memAudit{}, approvals: &approval.Service{Store: approval.NewPostgresStore(db)}}
	cfg := siteconfig.Config{PagesDomain: pagesDomain, DomainTarget: "edge.example.net"}
	rt, err := sitewire.Register(mcp.NewServer(&mcp.Implementation{Name: "t"}, nil), sitewire.Deps{
		DB: db, Objects: libraryObjects{p.objects}, Sources: scriptsrc.New(resource.NewPostgresStore(db), libraryObjects{p.objects}, "resources", ""), Bucket: "portal", Config: cfg, PortalURL: "https://portal.example.com", Approvals: p.approvals,
	})
	require.NoError(t, err)
	p.rt = rt
	rt.Teams.Projects = saleTeam{}
	teamgrant.Install(saleTeam{})
	t.Cleanup(func() { teamgrant.Install(nil) })
	isAdmin := func(roles []string) bool { return len(roles) == 1 && roles[0] == "admin" }
	steps := undo.New(db)
	PortalRegistrar(PortalDeps{
		Runtime: rt, Audit: p.audit, IsAdmin: isAdmin, Steps: steps, DB: db,
		Persona: func(roles []string) *portal.PersonaInfo {
			return &portal.PersonaInfo{Name: roles[0], Tools: []string{"manage_site"}}
		},
		Personas:    func() []string { return []string{"analyst", "guest"} },
		Directory:   func(context.Context) ([]roster.Person, error) { return directory, nil },
		Administers: func(name string) bool { return name == "admin" },
		Sharer:      p,
		Forms:       func(context.Context) ([]string, error) { return []string{"contact"}, nil },
	})(p.mux)
	steps.Mount(p.mux, undo.Portal{SignedIn: undotest.Open, Gate: undotest.Open, Who: func(r *http.Request) string { return portal.GetUser(r.Context()).Email }})
	adminhttp.Register(p.mux, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if u := portal.GetUser(r.Context()); u == nil || !isAdmin(u.Roles) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			h.ServeHTTP(w, r)
		})
	}, adminhttp.Deps{Runtime: rt, Author: func(*http.Request) string { return userAdmin.Email }, Fail: fail})
	ctx := t.Context()
	jane := sitesvc.Actor{Email: userOwner.Email, Persona: "analyst"}
	st, err := rt.Service.Create(ctx, jane, "shop", "")
	require.NoError(t, err)
	admin := sitesvc.Actor{Email: userAdmin.Email, Admin: true}
	needs := true
	_, err = rt.Service.SetEnvironment(ctx, jane, st.ID, "stage", sitesvc.EnvironmentChange{})
	require.NoError(t, err)
	_, err = rt.Service.SetEnvironment(ctx, admin, st.ID, envProd, sitesvc.EnvironmentChange{RequiresApproval: &needs})
	require.NoError(t, err)
	p.grant(userManager.Email, site.LevelManage)
	p.grant(userViewer.Email, site.LevelView, envProd)
	return p
}

func (p *pages) grant(email, level string, envs ...string) {
	p.t.Helper()
	p.ok(userOwner, http.MethodPut, shop+"/access", map[string]any{"email": email, "level": level, "environments": envs})
}

func (p *pages) do(u *portal.User, method, target string, body any) *httptest.ResponseRecorder {
	p.t.Helper()
	raw := []byte(nil)
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		require.NoError(p.t, err)
	}
	r := httptest.NewRequestWithContext(portal.ContextWithUser(context.Background(), u), method, target, bytes.NewReader(raw))
	w := httptest.NewRecorder()
	p.mux.ServeHTTP(w, r)
	return w
}

func (p *pages) ok(u *portal.User, method, target string, body any) *httptest.ResponseRecorder {
	p.t.Helper()
	w := p.do(u, method, target, body)
	require.Less(p.t, w.Code, 300, "%s %s: %s", method, target, w.Body)
	p.t.Log(method, target, w.Code, w.Body)
	return w
}

func (p *pages) refused(u *portal.User, status int, method, target string, body any) string {
	p.t.Helper()
	w := p.do(u, method, target, body)
	require.Equal(p.t, status, w.Code, "%s %s: %s", method, target, w.Body)
	return decodeBody[struct{ Detail string }](p.t, w).Detail
}

func (p *pages) undo(u *portal.User, t *undo.Ticket) *httptest.ResponseRecorder {
	p.t.Helper()
	require.NotNil(p.t, t)
	return p.do(u, http.MethodPost, "/api/v1/portal/undo/"+t.ID, nil)
}

func (p *pages) domains(u *portal.User) map[string]map[string]any {
	p.t.Helper()
	got := decodeBody[struct{ Items []map[string]any }](p.t, p.ok(u, http.MethodGet, shop+"/domains/list", nil))
	out := map[string]map[string]any{}
	for _, d := range got.Items {
		out[d["hostname"].(string)] = d
	}
	return out
}

type domainAnswer struct {
	sitedomain.Changed
	Status  string
	Records []sitedomain.Record
}

func (p *pages) add(u *portal.User, body map[string]any) domainAnswer {
	p.t.Helper()
	return decodeBody[domainAnswer](p.t, p.ok(u, http.MethodPost, shop+"/domains/add", body))
}

func TestDomainsPage_RealDB(t *testing.T) {
	p := newPages(t)
	yes := true
	got := p.add(userOwner, map[string]any{"hostname": "https://www.example.org/start?x=1", "environment": "stage", "primary": yes})
	assert.Equal(t, []sitedomain.Record{{Type: "CNAME", Name: "www", Value: "edge.example.net", Zone: "example.org"}}, got.Records)
	p.add(userOwner, map[string]any{"hostname": "old.example.org", "environment": "stage", "mode": "redirect"})
	list := p.domains(userOwner)
	assert.Equal(t, "www.example.org", list["old.example.org"]["redirects_to"])

	// It says who has a domain only to somebody who may know of that site.
	other := decodeBody[site.Site](t, p.ok(userStranger, http.MethodPost, base, map[string]any{"name": "other"}))
	free := func(u *portal.User, of, host string) string {
		w := p.ok(u, http.MethodGet, base+"/"+of+"/domains/check?hostname="+host, nil)
		return decodeBody[struct{ Reason string }](t, w).Reason
	}
	assert.Equal(t, "This site already has this domain.", free(userOwner, "shop", "www.example.org"))
	assert.NotContains(t, free(userStranger, other.Name, "www.example.org"), "shop")
	assert.NotContains(t, p.refused(userStranger, http.StatusConflict, http.MethodPost, base+"/other/domains/add", map[string]any{"hostname": "www.example.org", "environment": "stage"}), "shop")
	assert.Contains(t, free(userAdmin, other.Name, "www.example.org"), "“shop”")
	assert.Empty(t, free(userOwner, "shop", "new.example.org"))
	p.refused(userStranger, http.StatusNotFound, http.MethodGet, shop+"/domains/list", nil)
	assert.Empty(t, p.domains(userViewer), "stage is not theirs to know of")
	p.refused(userViewer, http.StatusForbidden, http.MethodPost, shop+"/domains/add", map[string]any{"hostname": "x.example.org", "environment": envProd})

	p.ok(userOwner, http.MethodPost, shop+"/domains/www.example.org/change", map[string]any{"public": true})

	// Removing the main one has the other open the website, and undo puts both
	// back as they were.
	removed := decodeBody[sitedomain.Changed](t, p.ok(userOwner, http.MethodPost, shop+"/domains/www.example.org/remove", nil))
	assert.Equal(t, "serve", p.domains(userOwner)["old.example.org"]["mode"])
	assert.Equal(t, http.StatusNotFound, p.undo(userStranger, removed.Undo).Code)
	approval := func(needed bool) {
		_, err := p.db.ExecContext(t.Context(), `UPDATE site_environments SET requires_approval = $1 WHERE name = $2`, needed, "stage")
		require.NoError(t, err)
	}
	approval(true)
	assert.Equal(t, http.StatusForbidden, p.undo(userOwner, removed.Undo).Code, "opening it needs an approval by now")
	approval(false)
	assert.Less(t, p.undo(userOwner, removed.Undo).Code, 300)
	list = p.domains(userOwner)
	assert.Equal(t, true, list["www.example.org"]["public"])
	assert.Equal(t, "www.example.org", list["old.example.org"]["redirects_to"])

	// A manager who does not own the site cannot open it to everyone, so
	// removing a public domain gives them no way back.
	gone := decodeBody[sitedomain.Changed](t, p.ok(userManager, http.MethodPost, shop+"/domains/www.example.org/remove", nil))
	assert.Nil(t, gone.Undo)
}

func TestMovingADomain_RealDB(t *testing.T) {
	p := newPages(t)
	p.add(userOwner, map[string]any{"hostname": "www.example.org", "environment": "stage", "primary": true, "public": true})
	move := shop + "/domains/www.example.org/move"
	to := func(env string) map[string]any { return map[string]any{"environment": env} }
	p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodPost, move, to(site.EnvDev))
	p.refused(userOwner, http.StatusNotFound, http.MethodPost, move, to("nowhere"))
	assert.Contains(t, p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodPost, move, to(envProd)), "requires approval before it can be made public")
	p.refused(userViewer, http.StatusForbidden, http.MethodPost, move, to(envProd))
	stamp := func() (at time.Time) {
		require.NoError(t, p.db.QueryRowContext(t.Context(), `SELECT access_changed_at FROM site_domains WHERE hostname = 'www.example.org'`).Scan(&at))
		return at
	}
	was := stamp()
	moved := decodeBody[domainAnswer](t, p.ok(userAdmin, http.MethodPost, move, to(envProd)))
	assert.True(t, stamp().After(was), "what was approved for one environment is not approved for another")
	d := p.domains(userViewer)["www.example.org"]
	require.NotNil(t, d, "it opens an environment they can open")
	assert.Equal(t, true, d["primary"], "the first of an environment is its main one")
	assert.Equal(t, true, d["public"])
	assert.Empty(t, d["records"])
	assert.Nil(t, d["routing"])
	p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodPost, move, to("stage"))
	assert.Less(t, p.undo(userAdmin, moved.Undo).Code, 300)
	assert.Equal(t, "stage", p.domains(userOwner)["www.example.org"]["environment"])

	// Changed since: it stays as it is.
	again := decodeBody[domainAnswer](t, p.ok(userAdmin, http.MethodPost, move, to(envProd)))
	p.ok(userAdmin, http.MethodPost, shop+"/domains/www.example.org/change", map[string]any{"public": false})
	assert.Equal(t, http.StatusConflict, p.undo(userAdmin, again.Undo).Code)
}

func (p *pages) requests(u *portal.User) []siterequests.Request {
	p.t.Helper()
	return decodeBody[struct{ Items []siterequests.Request }](p.t, p.ok(u, http.MethodGet, shop+"/requests", nil)).Items
}

func (p *pages) decide(id, how, comment string) {
	p.t.Helper()
	_, err := p.approvals.Decide(p.t.Context(), approval.Actor{Email: userAdmin.Email, Admin: true}, id, how, comment)
	require.NoError(p.t, err)
}

func TestRequestsOfASite_RealDB(t *testing.T) {
	p := newPages(t)
	added := p.add(userOwner, map[string]any{"hostname": "www.example.org", "environment": envProd, "public": true, "reason": "The shop opens."})
	assert.Equal(t, "awaiting_approval", added.Status)
	open := p.requests(userOwner)
	require.Len(t, open, 1)
	assert.Equal(t, siterequests.KindPublic, open[0].Kind)
	assert.Equal(t, envProd, open[0].Environment)
	assert.Equal(t, "The shop opens.", open[0].Reason)
	assert.Empty(t, p.requests(userViewer), "only managers are told")
	p.refused(userStranger, http.StatusNotFound, http.MethodGet, shop+"/requests", nil)
	assert.NotNil(t, p.domains(userOwner)["www.example.org"]["request"])
	assert.Nil(t, p.domains(userViewer)["www.example.org"]["request"])

	run := shop + "/requests/" + open[0].ID + "/carry-out"
	p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodPost, run, nil)
	p.decide(open[0].ID, "approve", "")
	p.refused(userViewer, http.StatusForbidden, http.MethodPost, run, nil)
	p.refused(userManager, http.StatusForbidden, http.MethodPost, run, nil)
	assert.Equal(t, approval.StatusApproved, p.requests(userOwner)[0].Status)
	p.ok(userOwner, http.MethodPost, run, nil)
	assert.Equal(t, true, p.domains(userOwner)["www.example.org"]["public"])
	assert.Empty(t, p.requests(userOwner), "carried out")
	p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodPost, run, nil)

	// A redirect is carried out as it was asked for.
	ask := func(url string) siterequests.Request {
		p.ok(userOwner, http.MethodPut, shop+"/environments/prod", map[string]any{"status": "redirect", "redirect_to": url, "keep_path": true})
		return p.requests(userOwner)[0]
	}
	r := ask("https://news.example.com")
	assert.Equal(t, "https://news.example.com", r.RedirectTo)
	assert.True(t, r.KeepPath)
	p.decide(r.ID, "approve", "")
	p.ok(userOwner, http.MethodPost, shop+"/requests/"+r.ID+"/carry-out", nil)
	st, err := p.rt.Service.Find(t.Context(), "shop")
	require.NoError(t, err)
	assert.Equal(t, site.StatusRedirect, st.Environment(envProd).Status)
	assert.Empty(t, p.requests(userOwner))

	// A declined one is hidden by each person for themselves.
	r = ask("https://sale.example.com")
	p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodPut, shop+"/requests/"+r.ID+"/hidden", nil)
	p.decide(r.ID, "deny", "Not in December.")
	assert.Equal(t, "Not in December.", p.requests(userOwner)[0].Comment)
	p.ok(userOwner, http.MethodPut, shop+"/requests/"+r.ID+"/hidden", nil)
	assert.Empty(t, p.requests(userOwner))
	assert.Len(t, p.requests(userManager), 1)
	p.ok(userOwner, http.MethodDelete, shop+"/requests/"+r.ID+"/hidden", nil)
	assert.Len(t, p.requests(userOwner), 1)
}

func TestHistoryPage_RealDB(t *testing.T) {
	p := newPages(t)
	p.add(userOwner, map[string]any{"hostname": "www.example.org", "environment": envProd})
	type entry struct{ Kind, Action, Subject string }
	read := func(u *portal.User, query string) []entry {
		return decodeBody[struct{ Items []entry }](t, p.ok(u, http.MethodGet, shop+"/history/list?"+query, nil)).Items
	}
	assert.Contains(t, read(userOwner, "f.kind=access"), entry{"access", site.ActionShared, userViewer.Email})
	assert.Equal(t, []entry{{"domains", site.ActionDomainAdd, "www.example.org"}}, read(userViewer, "f.kind=domains"))
	assert.Empty(t, read(userViewer, "f.kind=access"))
	p.refused(userOwner, http.StatusBadRequest, http.MethodGet, shop+"/history/list?f.secret=1", nil)
	p.refused(userStranger, http.StatusNotFound, http.MethodGet, shop+"/history/list", nil)
}

func TestAdminDomains_RealDB(t *testing.T) {
	p := newPages(t)
	admin := "/api/v1/admin/sites/domains"
	p.ok(userAdmin, http.MethodPost, admin+"/add", map[string]any{"hostname": "www.example.org", "site": "shop", "environment": envProd, "primary": true, "public": true})
	p.ok(userAdmin, http.MethodPost, admin+"/add", map[string]any{"hostname": "old.example.org", "site": "shop", "environment": envProd, "mode": "redirect"})
	_, err := p.db.ExecContext(t.Context(), `INSERT INTO users (email, first_name, last_name) VALUES ($1, 'Ada', 'Osei') ON CONFLICT (email) DO UPDATE SET first_name = 'Ada', last_name = 'Osei'`, userAdmin.Email)
	require.NoError(t, err)
	list := func(query string) sitedomain.AdminList {
		return decodeBody[sitedomain.AdminList](t, p.ok(userAdmin, http.MethodGet, admin+"/list?"+query, nil))
	}
	got := list("sort=hostname")
	require.Len(t, got.Items, 2)
	assert.Equal(t, 2, got.Domains)
	assert.Equal(t, 2, got.NeedAttention, "neither was checked yet")
	assert.True(t, got.RecordKnown)
	assert.False(t, got.AddressesKnown)
	assert.Equal(t, []string{"old.example.org"}, got.Items[1].RedirectsHere)
	assert.Equal(t, sitedomain.AccessAnyone, got.Items[0].Access, "a redirect opens to whom its main domain does")
	assert.Len(t, list("q=ada+osei&f.access=anyone&f.added=24h").Items, 2)
	assert.Empty(t, list("f.opens=application").Items)
	assert.Equal(t, got.Addresses, list("view=addresses").Total)
	assert.Positive(t, got.Addresses)
	for _, u := range []*portal.User{userOwner, userStranger} {
		assert.Equal(t, http.StatusForbidden, p.do(u, http.MethodGet, admin+"/list", nil).Code)
		assert.Equal(t, http.StatusForbidden, p.do(u, http.MethodPost, admin+"/www.example.org/remove", nil).Code)
	}
	p.refused(userAdmin, http.StatusConflict, http.MethodPost, admin+"/add", map[string]any{"hostname": "www.example.org", "site": "shop", "environment": envProd})
	removed := decodeBody[sitedomain.Changed](t, p.ok(userAdmin, http.MethodPost, admin+"/www.example.org/remove", nil))
	assert.Less(t, p.undo(userAdmin, removed.Undo).Code, 300)
	assert.Equal(t, 2, list("").Total)
	_, err = p.db.ExecContext(t.Context(), `INSERT INTO applications (id, name, owner_email, created_by) VALUES ('app_helper', 'helper', $1, $1)`, userOwner.Email)
	require.NoError(t, err)
	p.ok(userAdmin, http.MethodPost, admin+"/add", map[string]any{"hostname": "help.example.org", "application": "helper"})
	removed = decodeBody[sitedomain.Changed](t, p.ok(userAdmin, http.MethodPost, admin+"/help.example.org/remove", nil))
	assert.Empty(t, list("f.opens=application").Items)
	assert.GreaterOrEqual(t, p.undo(userOwner, removed.Undo).Code, 400)
	assert.Less(t, p.undo(userAdmin, removed.Undo).Code, 300)
	assert.Equal(t, "helper", list("f.opens=application").Items[0].Application)
	p.refused(userAdmin, http.StatusNotFound, http.MethodPost, admin+"/www.example.org/connect", nil)
	p.refused(userAdmin, http.StatusNotFound, http.MethodPost, admin+"/gone.example.org/remove", nil)
}
