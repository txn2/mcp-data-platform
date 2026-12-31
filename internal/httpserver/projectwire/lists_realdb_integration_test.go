//go:build integration

package projectwire

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/personaname"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
)

func as(t *testing.T, who string, roles ...string) context.Context {
	t.Helper()
	return access.ContextWithUser(t.Context(), &access.User{UserID: who, Email: who, Roles: roles})
}

func (m mounted) exec(q string, args ...any) {
	m.t.Helper()
	_, err := m.p.DB().ExecContext(m.t.Context(), q, args...)
	require.NoError(m.t, err, q)
}

// TestListsReadTheProjectsOfTheirReaderRealDB: every list of the portal asks
// the same hooks which projects its rows are in, and somebody who is not on a
// team learns nothing of the project from any of them.
func TestListsReadTheProjectsOfTheirReaderRealDB(t *testing.T) {
	m := mount(t)
	parent, _ := m.ask(priya, http.StatusCreated, http.MethodPost, "/projects", `{"name":"Stores"}`)["id"].(string)
	m.ask(priya, http.StatusOK, http.MethodPost, "/projects/"+parent+"/members", `{"members":[{"persona":"web-team","role":"member"}]}`)
	m.exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) SELECT 'a' || n, $1, $1, 'File ' || n, 'text/csv', '', '' FROM generate_series(1, 501) n`, sam)
	m.exec(`INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ($1, 'asset', 'a1', $2), ($1, 'asset', 'a501', $2)`, parent, priya)
	ids := make([]string, 501)
	for i := range ids {
		ids[i] = fmt.Sprintf("a%d", i+1)
	}

	rows, err := linkfilter.Rows(as(t, sam, "web"), project.KindAsset, ids)
	require.NoError(t, err)
	in := []project.Ref{{ID: parent, Name: "Stores", Status: project.StatusActive}}
	assert.Equal(t, in, rows["a1"].Projects)
	assert.Empty(t, rows["a2"].Projects)
	assert.Equal(t, in, rows["a501"].Projects, "the last of a long list has its projects too")
	rows, err = linkfilter.Rows(as(t, olga), project.KindAsset, []string{"a1"})
	require.NoError(t, err)
	assert.Empty(t, rows["a1"].Projects)

	names := func(ctx context.Context) string {
		p, err := linkfilter.ProjectsOf(ctx, project.KindAsset, "id")
		require.NoError(t, err)
		return fmt.Sprint(p.IDs())
	}
	assert.Equal(t, "["+parent+"]", names(as(t, sam, "web")))
	assert.Equal(t, "[]", names(as(t, olga)))

	open, err := linkfilter.Items(as(t, sam, "web"), project.KindAsset, []string{"a1", "gone"})
	require.NoError(t, err)
	require.Len(t, open, 1)
	assert.Equal(t, "File 1", open["a1"].Name)
	open, err = linkfilter.Items(as(t, olga), project.KindAsset, []string{"a1"})
	require.NoError(t, err)
	assert.Empty(t, open)

	// Nobody signed in: a list has no projects, and does not fail.
	assert.Equal(t, "[]", names(t.Context()))
	rows, err = linkfilter.Rows(t.Context(), project.KindAsset, []string{"a1"})
	require.NoError(t, err)
	assert.Empty(t, rows)
	open, err = linkfilter.Items(t.Context(), project.KindAsset, []string{"a1"})
	require.NoError(t, err)
	assert.Empty(t, open)

	require.NoError(t, m.p.DB().Close())
	_, err = linkfilter.Rows(as(t, sam, "web"), project.KindAsset, []string{"a1"})
	require.Error(t, err, "a failure is not a file in no project")
	_, err = linkfilter.ProjectsOf(as(t, sam, "web"), project.KindAsset, "id")
	require.Error(t, err)
}

// TestASiteIsTakenOutAndPutBackRealDB (#3317): the team loses the access the
// project gave it, and has it again when the site is put back; not when the
// site has another owner by then.
func TestASiteIsTakenOutAndPutBackRealDB(t *testing.T) {
	m := mount(t)
	id, _ := m.ask(priya, http.StatusCreated, http.MethodPost, "/projects", `{"name":"Harbor Street"}`)["id"].(string)
	m.exec(`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('st_1', 'harbor-street', $1, $1)`, priya)
	m.exec(`INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ($1, 'site', 'harbor-street', $2)`, id, priya)
	sites := sitestore.New(m.p.DB())
	require.NoError(t, sites.SetTeamGrant(t.Context(), "st_1", &teamgrant.Grant{ProjectID: id, Level: "view", Environments: []string{}, GrantedBy: priya}))
	levels := func() []string {
		grants, err := sites.TeamGrants(t.Context(), "st_1")
		require.NoError(t, err)
		out := []string{}
		for _, g := range grants {
			out = append(out, g.ProjectID+" "+g.Level)
		}
		return out
	}
	takeOut := func() string {
		step, _ := m.ask(priya, http.StatusOK, http.MethodPost, "/projects/"+id+"/items/take-out", `{"kind":"site","id":"harbor-street"}`)["undo"].(map[string]any)
		require.Empty(t, levels())
		back, _ := step["id"].(string)
		return back
	}
	m.ask(priya, http.StatusOK, http.MethodPost, "/undo/"+takeOut(), "")
	assert.Equal(t, []string{id + " view"}, levels())

	step := takeOut()
	m.exec(`UPDATE sites SET owner_email = $1`, olga)
	m.ask(priya, http.StatusConflict, http.MethodPost, "/undo/"+step, "")
	assert.Empty(t, levels(), "a new owner gave the team nothing")
}

// TestWhoKnowsTheAttributesOfASiteRealDB: what is read of all sites at once
// says of each site what the reads of that site alone say (#3734).
func TestWhoKnowsTheAttributesOfASiteRealDB(t *testing.T) {
	const none, read, manage = attribute.None, attribute.Read, attribute.Manage
	m := mount(t)
	team, _ := m.ask(priya, http.StatusCreated, http.MethodPost, "/projects", `{"name":"Stores"}`)["id"].(string)
	m.ask(priya, http.StatusOK, http.MethodPost, "/projects/"+team+"/members", `{"members":[{"email":"`+olga+`","role":"member"},{"persona":"no-sites","role":"viewer"}]}`)
	sites := sitestore.New(m.p.DB())
	give := func(id string, g *site.Grant) { require.NoError(t, sites.SetGrant(t.Context(), id, g)) }
	giveTeam := func(id, level string) {
		require.NoError(t, sites.SetTeamGrant(t.Context(), id, &teamgrant.Grant{ProjectID: team, Level: level, Environments: []string{}, GrantedBy: priya}))
	}
	names := []string{"public", "own", "managed", "dev-only", "web-team", "team-views", "team-manages"}
	for _, name := range names {
		m.exec(`INSERT INTO sites (id, name, owner_email, created_by, main_environment) VALUES ($1, $1, $2, $2, 'prod')`, name, "lena@example.com")
		m.exec(`INSERT INTO site_environments (site_id, name, position) VALUES ($1, 'dev', 1), ($1, 'prod', 2)`, name)
	}
	m.exec(`UPDATE sites SET owner_email = $1 WHERE id = 'own'`, sam)
	m.exec(`INSERT INTO site_domains (hostname, site_id, environment, public, created_by) VALUES ('www.example.org', 'public', 'prod', TRUE, $1)`, sam)
	give("managed", &site.Grant{Email: sam, Level: site.LevelManage, GrantedBy: priya})
	give("dev-only", &site.Grant{Email: sam, Level: site.LevelView, Environments: []string{"dev"}, GrantedBy: priya})
	give("web-team", &site.Grant{Persona: "web-team", Level: site.LevelView, GrantedBy: priya})
	giveTeam("team-views", site.LevelView)
	giveTeam("team-manages", site.LevelManage)

	it := newItems(m.p, nil, func([]string) bool { return false })
	unverified := access.ContextWithUser(t.Context(), &access.User{UserID: sam, Email: sam, Claims: map[string]any{browsersession.ClaimEmailVerified: false}})
	for who, c := range map[string]struct {
		ctx   context.Context
		actor project.Actor
		want  []attribute.Level
	}{
		"sam":            {t.Context(), project.Actor{Email: sam, Personas: []string{"web-team"}}, []attribute.Level{none, manage, manage, read, read, none, none}},
		"sam, no proof":  {unverified, project.Actor{Email: sam, Personas: []string{"web-team"}}, []attribute.Level{none, none, none, none, read, none, none}},
		"on the team":    {t.Context(), project.Actor{Email: olga}, []attribute.Level{none, none, none, none, none, read, manage}},
		"a team persona": {t.Context(), project.Actor{Email: "dana@example.com", Personas: []string{"no-sites"}}, []attribute.Level{none, none, none, none, none, read, read}},
		"nobody":         {t.Context(), project.Actor{Email: "dana@example.com"}, []attribute.Level{none, none, none, none, none, none, none}},
		"administrator":  {t.Context(), project.Actor{Email: "root@example.com", Admin: true}, []attribute.Level{manage, manage, manage, manage, manage, manage, manage}},
	} {
		got, err := it.siteLevels(c.ctx, c.actor, names)
		require.NoError(t, err)
		for i, name := range names {
			assert.Equal(t, c.want[i], got[name], "%s, %s", who, name)
			assert.Equal(t, c.want[i], alone(c.ctx, t, it, sites, c.actor, name), "%s, %s alone", who, name)
		}
	}
	got, err := it.siteLevels(t.Context(), project.Actor{Email: sam}, []string{"own"})
	require.NoError(t, err)
	assert.Equal(t, map[string]attribute.Level{"own": manage}, got, "only what was asked about")

	m.exec(`INSERT INTO applications (id, name, owner_email, created_by) VALUES ('app_1', 'shop', $1, $1), ('app_2', 'stock', $2, $2)`, sam, olga)
	got, err = it.applicationLevels(t.Context(), project.Actor{Email: sam}, []string{"shop", "stock", "gone"})
	require.NoError(t, err)
	assert.Equal(t, map[string]attribute.Level{"shop": manage, "stock": read}, got)
}

// alone is a person's level on a site from the reads of that site.
func alone(ctx context.Context, t *testing.T, it *items, sites *sitestore.Store, actor project.Actor, name string) attribute.Level {
	t.Helper()
	st, err := sites.GetByName(ctx, name)
	require.NoError(t, err)
	who := sitesvc.Actor{Email: actor.Email, Admin: actor.Admin, EmailUnverified: emailUnverified(ctx)}
	may, err := it.siteRule.PermissionsOf(ctx, who, st)
	require.NoError(t, err)
	if who.EmailUnverified {
		who.Email = ""
	}
	open := may.Manage
	for _, e := range st.Environments {
		a, err := sites.SiteAccess(ctx, st.ID, e.Name, who.Email, strings.Join(actor.Personas, personaname.Separator))
		require.NoError(t, err)
		open = open || a.ByEmail || a.ByPersona
	}
	return levelOf(open, may.Manage)
}
