//go:build integration

package sitehttp

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/accesshttp"
	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitefacts"
	"github.com/txn2/mcp-data-platform/internal/site/siteopeners"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

func (p *pages) access(u *portal.User, query string) accesshttp.List {
	p.t.Helper()
	return decodeBody[accesshttp.List](p.t, p.ok(u, http.MethodGet, shop+"/access/list?"+query, nil))
}

func (p *pages) person(email string) siteopeners.Person {
	p.t.Helper()
	return decodeBody[siteopeners.Person](p.t, p.ok(userOwner, http.MethodGet, shop+"/access/person?email="+email, nil))
}

func (p *pages) undone(u *portal.User, w *httptest.ResponseRecorder) int {
	p.t.Helper()
	return p.undo(u, decodeBody[accesshttp.Changed](p.t, w).Undo).Code
}

func line(l accesshttp.List, who string) *siteopeners.Entry {
	for i := range l.Items {
		if e := &l.Items[i]; e.Kind == who || e.Email == who || e.Persona == who {
			return e
		}
	}
	return nil
}

func TestAccessPage_RealDB(t *testing.T) {
	p := newPages(t)
	_, err := p.db.ExecContext(t.Context(), `INSERT INTO projects (id, name, created_by) VALUES ($1, 'Spring sale', 'jane@example.com')`, sale)
	require.NoError(t, err)
	share := func(u *portal.User, body map[string]any) accesshttp.Shared {
		return decodeBody[accesshttp.Shared](t, p.ok(u, http.MethodPost, shop+"/access/share", body))
	}
	// One of three cannot get it; the others have it.
	got := share(userOwner, map[string]any{
		"emails": []string{"dee@example.com", "Casey@supplier.example", "exa@example.net"}, "level": "manage", "notify": true, "message": "Please look.",
	})
	assert.True(t, got.Items[0].OK && got.Items[0].Told)
	assert.True(t, got.Items[1].NotSignedIn)
	require.Len(t, p.told, 3)
	assert.Equal(t, "Please look.", p.told[0].Message)
	assert.Less(t, p.undo(userOwner, got.Undo).Code, 300)
	assert.Nil(t, line(p.access(userOwner, ""), "dee@example.com"), "all of it is taken back")

	got = share(userManager, map[string]any{"emails": []string{userViewer.Email, "nobody"}, "personas": []string{"supplier"}, "level": "view", "environments": []string{"dev"}})
	assert.Equal(t, []string{"dev", envProd}, got.Items[0].Environments, "added to what they had")
	assert.False(t, got.Items[1].OK)
	assert.NotEmpty(t, got.Items[1].Error)
	share(userOwner, map[string]any{"project": sale, "level": "view", "environments": []string{"dev"}})
	changed := decodeBody[accesshttp.Changed](t, p.ok(userOwner, http.MethodPost, shop+"/access/change", map[string]any{"organization": true, "environments": []string{"stage"}}))
	require.NotNil(t, changed.Item)
	assert.Equal(t, siteopeners.Organization, changed.Item.Kind)
	assert.Equal(t, []string{"stage"}, changed.Item.Environments)
	p.ok(userOwner, http.MethodPost, shop+"/access/change", map[string]any{"email": "cloe@example.com", "level": "view", "environments": []string{"dev"}})

	byName := p.access(userOwner, "sort=name").Items
	assert.True(t, slices.IsSortedFunc(byName, func(a, b siteopeners.Entry) int {
		called := func(e siteopeners.Entry) string { return cmp.Or(e.Name(), e.ProjectName, e.Persona, e.Email, e.Kind) }
		return namesort.Compare(called(a), called(b))
	}))
	list := p.access(userOwner, "")
	assert.Equal(t, siteopeners.Owner, list.Items[0].Kind)
	assert.Equal(t, 2, line(list, siteopeners.Team).People)
	assert.Equal(t, "Spring sale", line(list, siteopeners.Team).ProjectName)
	assert.Equal(t, 1, line(list, "supplier").People, "people of another organization too")
	assert.Equal(t, 7, line(list, siteopeners.Organization).People)
	assert.True(t, line(list, "cloe@example.com").Closed)
	assert.Equal(t, siteopeners.Organization, line(list, userManager.Email).Also[0].Kind)
	assert.Equal(t, 1, p.access(userOwner, "f.state=closed").Total)
	assert.Equal(t, 1, p.access(userOwner, "q=spring").Total)
	assert.Empty(t, line(p.access(userManager, ""), siteopeners.Team).ProjectName, "a project they cannot open is not named")
	p.refused(userManager, http.StatusNotFound, http.MethodGet, shop+"/access/team?project="+sale, nil)
	team := decodeBody[accesshttp.Members](t, p.ok(userOwner, http.MethodGet, shop+"/access/team?project="+sale, nil))
	assert.Equal(t, []siteopeners.Member{{Email: "dee@example.com", Role: "member"}, {Email: "lea@example.com", Role: "lead"}}, team.Items)

	// What the page says of a person is what the site's own check says.
	st, err := p.rt.Service.Find(t.Context(), "shop")
	require.NoError(t, err)
	p.rt.Service.External = func(_ context.Context, email string) bool { return email == "exa@example.net" }
	for _, who := range directory {
		said := p.person(who.Email)
		if who.Closed {
			assert.Empty(t, said.Level)
			continue
		}
		actor := sitesvc.Actor{Email: who.Email, Persona: who.Personas[0], Admin: who.Email == userAdmin.Email}
		perms, err := p.rt.Service.PermissionsOf(t.Context(), actor, st)
		require.NoError(t, err)
		assert.Equal(t, perms.Manage, said.Level == site.LevelManage, who.Email)
		for _, env := range st.Environments {
			opens, err := p.rt.Service.Opens(t.Context(), actor, st, env.Name)
			require.NoError(t, err)
			assert.Equal(t, opens, containsString(said.Environments, env.Name), "%s %s", who.Email, env.Name)
		}
	}

	// Taking the team away: lea and dee lose dev and keep stage.
	loss := decodeBody[siteopeners.Loss](t, p.ok(userOwner, http.MethodGet, shop+"/access/without?kind=team&id="+sale, nil))
	assert.Equal(t, 2, loss.Lose)
	loss = decodeBody[siteopeners.Loss](t, p.ok(userOwner, http.MethodGet, shop+"/access/without?kind=organization", nil))
	assert.Equal(t, 4, loss.Lose)
	assert.Equal(t, 3, loss.Keep, "the owner, the manager and the administrator")
	assert.Less(t, p.undone(userOwner, p.ok(userOwner, http.MethodPost, shop+"/access/remove", map[string]any{"project": sale})), 300)
	assert.NotNil(t, line(p.access(userOwner, ""), siteopeners.Team))
	assert.Less(t, p.undone(userOwner, p.ok(userOwner, http.MethodPost, shop+"/access/remove", map[string]any{"organization": true})), 300)
	assert.Equal(t, []string{"stage"}, line(p.access(userOwner, ""), siteopeners.Organization).Environments)

	// From managing to viewing in one step, which only the owner does.
	down := map[string]any{"email": userManager.Email, "level": "view", "environments": []string{"dev"}}
	p.refused(userManager, http.StatusForbidden, http.MethodPost, shop+"/access/change", down)
	assert.Less(t, p.undone(userOwner, p.ok(userOwner, http.MethodPost, shop+"/access/change", down)), 300)
	assert.Equal(t, site.LevelManage, line(p.access(userOwner, ""), userManager.Email).Level)

	for _, u := range []*portal.User{userViewer, userStranger} {
		for _, target := range []string{"/access/list", "/access/person?email=" + userOwner.Email, "/access/without?kind=organization"} {
			assert.GreaterOrEqual(t, p.do(u, http.MethodGet, shop+target, nil).Code, 403)
		}
	}
	many := make([]string, 51)
	for i := range many {
		many[i] = strings.Repeat("a", i+1) + "@example.com"
	}
	p.refused(userOwner, http.StatusUnprocessableEntity, http.MethodPost, shop+"/access/share", map[string]any{"emails": many, "level": "manage"})
}

func containsString(list []string, v string) bool {
	return strings.Contains(" "+strings.Join(list, " ")+" ", " "+v+" ")
}

func TestEnvironmentsPage_RealDB(t *testing.T) {
	p := newPages(t)
	facts := func(u *portal.User) sitefacts.Facts {
		return decodeBody[sitefacts.Facts](t, p.ok(u, http.MethodGet, shop+"/facts", nil))
	}
	p.publish("shop", map[string]string{"index.html": "<p>1</p>", "a.txt": "a"})
	promote := map[string]any{"to": "stage"}
	p.ok(userOwner, http.MethodPost, shop+"/promote", promote)
	p.publish("shop", map[string]string{"index.html": "<p>2</p>", "a.txt": "a"})
	f := facts(userOwner)
	require.Len(t, f.Environments, 3)
	stage := f.Environments[1]
	assert.Equal(t, 1, stage.Behind.Releases)
	assert.Equal(t, 1, *stage.Behind.Files)
	assert.Equal(t, 1, stage.Release.Number)
	assert.Equal(t, 2, stage.Openers.People, "the owner and the manager")
	assert.Equal(t, 7, *f.InternalPeople)
	assert.Equal(t, 2, f.Releases)
	seen := facts(userViewer)
	require.Len(t, seen.Environments, 1)
	assert.Nil(t, seen.Environments[0].Behind, "stage is not theirs to know of")
	assert.Nil(t, seen.Environments[0].Openers)
	assert.Nil(t, seen.InternalPeople)
	p.refused(userStranger, http.StatusNotFound, http.MethodGet, shop+"/facts", nil)

	// A promote is taken back to the release before it, once.
	moved := p.ok(userOwner, http.MethodPost, shop+"/promote", promote)
	assert.Equal(t, http.StatusNotFound, p.undo(userManager, decodeBody[MovedRelease](t, moved).Undo).Code, "somebody else's")
	assert.Less(t, p.undone(userOwner, moved), 300)
	assert.Equal(t, 1, facts(userOwner).Environments[1].Release.Number)

	// A status is taken back, and not over somebody's later change.
	put := func(body map[string]any) *httptest.ResponseRecorder {
		return p.ok(userOwner, http.MethodPut, shop+"/environments/stage", body)
	}
	off := put(map[string]any{"status": "offline", "message": "Back soon."})
	put(map[string]any{"status": "offline", "message": "Later."})
	assert.Equal(t, http.StatusConflict, p.undone(userOwner, off))
	assert.Less(t, p.undone(userOwner, put(map[string]any{"status": "online"})), 300)
	st, err := p.rt.Service.Find(t.Context(), "shop")
	require.NoError(t, err)
	assert.Equal(t, "Later.", st.Environment("stage").StatusMessage)

	// A change from an old version changes nothing.
	based := func(u *portal.User, method, target, version string, body map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		r := httptest.NewRequestWithContext(portal.ContextWithUser(context.Background(), u), method, target, strings.NewReader(string(raw)))
		r.Header.Set(basedon.Header, `"`+version+`"`)
		w := httptest.NewRecorder()
		basedon.Guard("/api/v1/", p.mux).ServeHTTP(w, r)
		return w
	}
	f = facts(userOwner)
	saved := based(userOwner, http.MethodPut, shop+"/environments/stage", f.Environments[1].Version, map[string]any{"internal_view": true})
	require.Equal(t, http.StatusOK, saved.Code)
	next := decodeBody[EnvironmentResponse](t, saved)
	assert.Equal(t, facts(userOwner).Environments[1].Version, next.Version, "saved again without another read")
	assert.Equal(t, facts(userOwner).Version, next.SiteVersion)
	late := based(userManager, http.MethodPut, shop+"/environments/stage", f.Environments[1].Version, map[string]any{"internal_view": false})
	both := based(userOwner, http.MethodPut, shop+"/environments/stage", next.Version, map[string]any{"internal_view": true, "shared_cache_seconds": 60, "status": "offline"})
	assert.Equal(t, http.StatusOK, both.Code, "the settings and then the status, from one version: %s", both.Body)
	assert.Equal(t, http.StatusConflict, late.Code)
	assert.Contains(t, late.Body.String(), userOwner.Email)
	about := map[string]any{"description": "Where to buy"}
	described := based(userOwner, http.MethodPatch, shop, f.Version, about)
	require.Equal(t, http.StatusOK, described.Code)
	assert.Equal(t, facts(userOwner).Version, decodeBody[SiteChanged](t, described).Version)
	assert.Contains(t, based(userOwner, http.MethodPatch, shop, f.Version, about).Body.String(), `"changed_by":"`+userOwner.Email)

	// An administrator takes a change of the owner back, with the access it
	// left. Who gives the site away has no way back.
	away := map[string]any{"owner_email": userManager.Email, "keep_previous_owner": true}
	given := decodeBody[SiteChanged](t, p.ok(userAdmin, http.MethodPatch, shop, away))
	assert.Equal(t, userManager.Email, given.OwnerEmail)
	assert.Less(t, p.undo(userAdmin, given.Undo).Code, 300)
	st, err = p.rt.Service.Find(t.Context(), "shop")
	require.NoError(t, err)
	assert.Equal(t, userOwner.Email, st.OwnerEmail)
	assert.Equal(t, "Where to buy", st.Description)
	assert.Nil(t, decodeBody[SiteChanged](t, p.ok(userOwner, http.MethodPatch, shop, away)).Undo)
	p.ok(userManager, http.MethodPatch, shop, map[string]any{"owner_email": userOwner.Email, "keep_previous_owner": true})
	text := p.ok(userOwner, http.MethodPatch, shop, map[string]any{"description": "Shops"})
	assert.Less(t, p.undo(userOwner, decodeBody[SiteChanged](t, text).Undo).Code, 300)
	st, err = p.rt.Service.Find(t.Context(), "shop")
	require.NoError(t, err)
	assert.Equal(t, "Where to buy", st.Description)

	// The owner before keeps managing it when the new one is told to keep them.
	p.ok(userOwner, http.MethodPatch, shop, map[string]any{"owner_email": userManager.Email, "keep_previous_owner": true})
	assert.Equal(t, site.LevelManage, line(p.access(userManager, ""), userOwner.Email).Level)

	last := "stage"
	for _, name := range []string{"e4", "e5", "e6", "e7", "e8", "e9", "e10"} {
		p.ok(userAdmin, http.MethodPut, shop+"/environments/"+name, map[string]any{"after": last})
		last = name
	}
	assert.Contains(t, p.refused(userAdmin, http.StatusUnprocessableEntity, http.MethodPut, shop+"/environments/e11", map[string]any{"after": last}), "10 environments")
}
