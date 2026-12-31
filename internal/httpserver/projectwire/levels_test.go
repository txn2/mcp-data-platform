package projectwire

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/httpserver/attributewire"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const root = "root@example.com"

// siteManagers is who manages each site beside its owner and administrators.
type siteManagers map[string]bool // "<email>/<site>"

func (m siteManagers) PermissionsOf(_ context.Context, a sitesvc.Actor, st *site.Site) (sitesvc.Permissions, error) {
	named := !a.EmailUnverified && (a.Email == st.OwnerEmail || m[a.Email+"/"+st.Name])
	return sitesvc.Permissions{Manage: a.Admin || named}, nil
}

func (m siteManagers) Visible(ctx context.Context, a sitesvc.Actor, sites []site.Site, _ map[string]*site.Reach) ([]sitesvc.Seen, error) {
	out := []sitesvc.Seen{}
	for i := range sites {
		if may, _ := m.PermissionsOf(ctx, a, &sites[i]); may.Manage {
			out = append(out, sitesvc.Seen{Site: sites[i], Perms: may})
		}
	}
	return out, nil
}

func (siteManagers) See(ctx context.Context, a sitesvc.Actor, st *site.Site) (*sitesvc.Seen, error) {
	return resolver().siteRule.See(ctx, a, st)
}

func (siteManagers) OpenableEnvironments(_ context.Context, _ sitesvc.Actor, st *site.Site) ([]site.Environment, error) {
	if st.Name == "unread" {
		return nil, errGone
	}
	return st.Environments, nil
}

// judged is resolver with everything a level reads: omar owns each item, priya
// has been let into some, and dana into none.
func judged() *items {
	it := resolver()
	calls := &atomic.Int32{}
	it.batch = batchReads{
		assets: assetLister{listed[portaldomain.Asset]{rows: map[string]portaldomain.Asset{
			"a1": {ID: "a1"}, "a2": {ID: "a2"},
		}, calls: calls}},
		collections: collectionLister{listed[portaldomain.Collection]{rows: map[string]portaldomain.Collection{"c1": {ID: "c1"}}, calls: calls}},
		resources: resourceSet{listed[*resource.Resource]{rows: map[string]*resource.Resource{
			"mine":   {ID: "mine", Scope: resource.ScopeUser, ScopeID: omar},
			"global": {ID: "global", Scope: resource.ScopeGlobal, Path: "brand"},
		}, calls: calls}},
	}
	it.scriptList = scriptSet{listed[script.Script]{rows: map[string]script.Script{"s1": {ID: "s1", OwnerEmail: omar}, "nobody": {ID: "nobody"}}, calls: calls}}
	it.checker = viewers{
		omar + "/a1": true, omar + "/edit/a1": true, priya + "/a1": true, priya + "/a2": true, priya + "/edit/a2": true,
		omar + "/c1": true, omar + "/edit/c1": true, priya + "/c1": true,
		omar + "/weekly": true, priya + "/weekly": true, priya + "/mine": true, root + "/weekly": true,
	}
	it.prompts = promptStore{byID[prompt.Prompt]{
		"weekly": {ID: "weekly", Name: "weekly", OwnerEmail: omar, Scope: prompt.ScopeGlobal},
		"mine":   {ID: "mine", Name: "mine", OwnerEmail: priya, Scope: prompt.ScopePersonal},
	}}
	it.pages = pageGetter{byID[knowledgepage.Page]{
		"page": {ID: "page"}, "builtin": {ID: "builtin", Builtin: true}, "vendor": {ID: "vendor", VendorCatalog: "stripe"},
		"brief": {ID: "brief", ProjectID: "prj_1"},
	}}
	it.writesKnowledge = func(roles []string) bool { return len(roles) == 1 && roles[0] == "writer" }
	it.changesProject = func(_ context.Context, a project.Actor, id string) bool { return id == "prj_1" && a.Email == priya }
	it.siteRule = siteManagers{"lena@example.com/private": true}
	it.webhooks = summaries{"orders": {Name: "orders"}}
	return it
}

// TestLevels holds #3157's table: who reads and who manages an item of each
// kind is the kind's own rule.
func TestLevels(t *testing.T) {
	const none, read, manage = attribute.None, attribute.Read, attribute.Manage
	rules := judged().rules()
	for _, tc := range []struct {
		kind, id                 string
		omar, priya, dana, admin attribute.Level
	}{
		{project.KindAsset, "a1", manage, read, none, manage},
		{project.KindAsset, "a2", none, manage, none, manage},
		{project.KindCollection, "c1", manage, read, none, manage},
		{project.KindResource, "mine", manage, none, none, manage},
		{project.KindResource, "global", read, read, read, manage},
		{project.KindResourceFolder, "global/brand", read, read, read, manage},
		{project.KindResourceFolder, "user/" + omar + "/notes", manage, none, none, manage},
		{project.KindResourceFolder, "global/", none, none, none, none},
		{project.KindResourceFolder, "nowhere", none, none, none, none},
		{project.KindApplication, "shop", manage, read, read, manage},
		{project.KindAutomation, "s1", manage, read, read, manage},
		{project.KindAutomation, "nobody", read, read, read, manage},
		{project.KindSite, "private", manage, read, none, manage},
		{project.KindSite, "public", manage, none, none, manage},
		{project.KindPrompt, "weekly", read, read, none, manage},
		{project.KindPrompt, "mine", none, manage, none, manage},
		{project.KindKnowledgePage, "page", read, read, read, manage},
		{project.KindKnowledgePage, "builtin", read, read, read, read},
		{project.KindKnowledgePage, "vendor", read, read, read, read},
		{project.KindKnowledgePage, "brief", read, manage, read, read},
		{project.KindConnection, "trino/warehouse", none, none, none, manage},
		{project.KindConnection, "warehouse", none, none, none, none},
		{project.KindConnection, "trino/elsewhere", none, none, none, none},
		{project.KindWebhookSource, "orders", none, none, none, manage},
		{project.KindWebhookSource, "gone", none, none, none, none},
	} {
		for _, as := range []struct {
			actor project.Actor
			want  attribute.Level
		}{
			{project.Actor{Email: omar}, tc.omar},
			{project.Actor{Email: priya}, tc.priya},
			{project.Actor{Email: "dana@example.com"}, tc.dana},
			{project.Actor{Email: root, Admin: true}, tc.admin},
		} {
			got, err := rules[tc.kind](context.Background(), as.actor, []string{tc.id, "gone-" + tc.id})
			require.NoError(t, err)
			assert.Equal(t, as.want, got[tc.id], "%s %s for %s", tc.kind, tc.id, as.actor.Email)
			assert.NotContains(t, got, "gone-"+tc.id)
		}
	}
}

// TestLevels_SiteByGrant: someone added to manage a site manages it, and an
// address its provider has not verified matches nobody.
func TestLevels_SiteByGrant(t *testing.T) {
	it := judged()
	level := func(ctx context.Context, email string) attribute.Level {
		got, err := it.siteLevels(ctx, project.Actor{Email: email}, []string{"private"})
		require.NoError(t, err)
		return got["private"]
	}
	assert.Equal(t, attribute.Manage, level(context.Background(), "lena@example.com"))
	ctx := middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{
		UserClaims: map[string]any{browsersession.ClaimEmailVerified: false},
	})
	for _, email := range []string{omar, priya, "lena@example.com"} {
		assert.Equal(t, attribute.None, level(ctx, email), email)
	}
	it.sites = siteStore{down: true}
	_, err := it.siteLevels(context.Background(), project.Actor{Email: omar}, []string{"private"})
	require.Error(t, err)
}

// TestLevels_Writer: a persona that writes knowledge manages a deployment's
// page, and not a project's.
func TestLevels_Writer(t *testing.T) {
	it := judged()
	writer := project.Actor{Email: "dana@example.com", Roles: []string{"writer"}}
	assert.Equal(t, attribute.Manage, it.pageLevel(context.Background(), writer, "page"))
	assert.Equal(t, attribute.Read, it.pageLevel(context.Background(), writer, "brief"))
}

// TestLevels_WithoutAStore: a deployment without a kind's store has no one at
// any level, and a store that fails to read says so.
func TestLevels_WithoutAStore(t *testing.T) {
	who := project.Actor{Email: root, Admin: true}
	for _, kind := range []string{project.KindAsset, project.KindCollection, project.KindResource, project.KindAutomation, project.KindPrompt, project.KindKnowledgePage, project.KindWebhookSource} {
		got, err := (&items{}).rules()[kind](context.Background(), who, []string{"x"})
		require.NoError(t, err, kind)
		assert.Empty(t, got, kind)
	}
	for _, kind := range []string{project.KindAsset, project.KindCollection, project.KindResource, project.KindAutomation, project.KindApplication} {
		_, err := judged().rules()[kind](context.Background(), who, []string{"broken"})
		require.Error(t, err, kind)
	}
}

// TestWorkRulesFollowTheProject (#3711): an epic or a work item is judged by its
// project, its page is only read as a knowledge page, and what cannot be read
// grants nothing.
func TestWorkRulesFollowTheProject(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	down := errors.New("db down")
	levels := func(level attribute.Level, err error) attributewire.Rule {
		return func(_ context.Context, _ project.Actor, ids []string) (map[string]attribute.Level, error) {
			out := map[string]attribute.Level{}
			for _, id := range ids {
				if id != "prj_closed" {
					out[id] = level
				}
			}
			return out, err
		}
	}
	rules := map[string]attributewire.Rule{project.KindKnowledgePage: levels(attribute.Manage, nil)}
	workRules(rules, db, levels(attribute.Write, nil))
	ask := func(kind string, ids ...string) (map[string]attribute.Level, error) {
		return rules[kind](context.Background(), project.Actor{Email: "dana@example.com"}, ids)
	}
	rows := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"page_id", "project_id"}) }
	const read = "SELECT page_id, project_id FROM project_work"

	mock.ExpectQuery(read).WillReturnRows(rows().AddRow("kp_a", "prj_a").AddRow("kp_b", "prj_a").AddRow("kp_c", "prj_closed"))
	got, err := ask(attribute.KindWorkItem, "kp_a", "kp_b", "kp_c", "kp_none")
	require.NoError(t, err)
	assert.Equal(t, map[string]attribute.Level{"kp_a": attribute.Write, "kp_b": attribute.Write}, got)
	mock.ExpectQuery(read).WillReturnRows(rows().AddRow("kp_a", "prj_a"))
	got, err = ask(project.KindKnowledgePage, "kp_a", "kp_notes")
	require.NoError(t, err)
	assert.Equal(t, map[string]attribute.Level{"kp_a": attribute.Read, "kp_notes": attribute.Manage}, got)

	mock.ExpectQuery(read).WillReturnError(down)
	got, err = ask(attribute.KindEpic, "kp_a")
	require.ErrorIs(t, err, down)
	assert.Empty(t, got)
	mock.ExpectQuery(read).WillReturnRows(rows().AddRow("kp_a", nil))
	_, err = ask(attribute.KindEpic, "kp_a")
	require.Error(t, err)
	mock.ExpectQuery(read).WillReturnRows(rows().AddRow("kp_a", "prj_a").RowError(0, down))
	_, err = ask(project.KindKnowledgePage, "kp_a")
	require.ErrorIs(t, err, down)
	rules[project.KindKnowledgePage] = levels(attribute.Manage, down)
	workRules(rules, db, levels(attribute.Write, nil))
	_, err = ask(project.KindKnowledgePage, "kp_a")
	require.ErrorIs(t, err, down)
	assert.NoError(t, mock.ExpectationsWereMet())
}
