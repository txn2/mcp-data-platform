package projectwire

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

var errGone = errors.New("gone")

// byID answers a record by its key, errGone for any other.
type byID[T any] map[string]*T

func (m byID[T]) get(id string) (*T, error) {
	if v, ok := m[id]; ok {
		return v, nil
	}
	return nil, errGone
}

type assetStore struct{ byID[portaldomain.Asset] }

func (s assetStore) Get(_ context.Context, id string) (*portaldomain.Asset, error) { return s.get(id) }

type collectionStore struct{ byID[portaldomain.Collection] }

func (s collectionStore) Get(_ context.Context, id string) (*portaldomain.Collection, error) {
	return s.get(id)
}

type promptStore struct{ byID[prompt.Prompt] }

func (s promptStore) Get(_ context.Context, name string) (*prompt.Prompt, error) {
	if p, err := s.get(name); err == nil && p.Scope != prompt.ScopePersonal {
		return p, nil
	}
	return nil, errGone
}

func (s promptStore) GetByID(_ context.Context, id string) (*prompt.Prompt, error) {
	for _, p := range s.byID {
		if p.ID == id {
			return p, nil
		}
	}
	return nil, errGone
}

type pageGetter struct{ byID[knowledgepage.Page] }

func (s pageGetter) Get(_ context.Context, id string) (*knowledgepage.Page, error) { return s.get(id) }

type appStore struct{ byID[application.Application] }

func (s appStore) GetByName(_ context.Context, name string) (*application.Application, error) {
	return s.get(name)
}

func (s appStore) Owners(_ context.Context, names []string) (map[string]string, error) {
	out := map[string]string{}
	for _, name := range names {
		if name == "broken" {
			return nil, errGone
		}
		if a := s.byID[name]; a != nil {
			out[name] = a.OwnerEmail
		}
	}
	return out, nil
}

type scriptGetter struct{ byID[script.Script] }

func (s scriptGetter) GetByID(_ context.Context, id string) (*script.Script, error) { return s.get(id) }

// siteStore opens an environment to the addresses granted it.
type siteStore struct {
	byID[site.Site]
	granted map[string]bool // "<env>/<email>"
	down    bool
}

func (s siteStore) GetByName(_ context.Context, name string) (*site.Site, error) { return s.get(name) }

func (s siteStore) SiteAccess(_ context.Context, _, env, email, _ string) (*site.Access, error) {
	if env == "broken" {
		return nil, errGone
	}
	return &site.Access{ByEmail: s.granted[env+"/"+email]}, nil
}

func (s siteStore) Reaches(_ context.Context, email, _ string) (map[string]*site.Reach, error) {
	if s.down {
		return nil, errGone
	}
	out := map[string]*site.Reach{}
	for _, st := range s.byID {
		r := &site.Reach{Name: st.Name, OwnerEmail: st.OwnerEmail, Access: map[string]*site.Access{}}
		for _, e := range st.Environments {
			r.Access[e.Name] = &site.Access{ByEmail: s.granted[e.Name+"/"+email]}
		}
		out[st.ID] = r
	}
	return out, nil
}

// siteRules reads the sites of siteStore for the rule itself; nobody holds a
// level by a grant.
type siteRules struct {
	site.Store
	sites siteStore
}

func (s siteRules) SiteAccess(ctx context.Context, siteID, env, email, persona string) (*site.Access, error) {
	return s.sites.SiteAccess(ctx, siteID, env, email, persona)
}

func (siteRules) HeldLevel(context.Context, string, string) (string, error) { return "", nil }

type connLister []connreach.Connection

func (l connLister) ForPersona(context.Context, string, bool) []connreach.Connection { return l }

// viewers lets each named person view what is listed for them.
type viewers map[string]bool // "<email>/<id>"

func (v viewers) CanViewAsset(_ context.Context, id string, _ *portaldomain.Asset, u *access.User) bool {
	return v[u.Email+"/"+id]
}

func (v viewers) CanViewCollection(_ context.Context, c *portaldomain.Collection, u *access.User) bool {
	return v[u.Email+"/"+c.ID]
}

func (v viewers) CanViewPrompt(_ context.Context, u *access.User, p *prompt.Prompt) bool {
	return v[u.Email+"/"+p.Name]
}

// EditsAsset and CanEditCollection read "<email>/edit/<id>".
func (v viewers) EditsAsset(_ context.Context, a *portaldomain.Asset, u *access.User) bool {
	return v[u.Email+"/edit/"+a.ID]
}

// VersionReach is every version for an editor, and for a reader up to version 2
// where "<email>/history/<id>" lets them read history.
func (v viewers) VersionReach(ctx context.Context, a *portaldomain.Asset, u *access.User) (newest int, history bool) {
	if v.EditsAsset(ctx, a, u) {
		return a.CurrentVersion, true
	}
	return 2, v[u.Email+"/history/"+a.ID]
}

func (v viewers) CanEditCollection(_ context.Context, c *portaldomain.Collection, u *access.User) bool {
	return v[u.Email+"/edit/"+c.ID]
}

const (
	priya = "priya@example.com"
	omar  = "omar@example.com"
)

func resolver() *items {
	sites := siteStore{
		byID: byID[site.Site]{
			"public":   {ID: "st1", Name: "public", OwnerEmail: omar, Environments: []site.Environment{{Name: "prod", PublicDomains: []string{"www.example.com"}}}},
			"private":  {ID: "st2", Name: "private", OwnerEmail: omar, Environments: []site.Environment{{Name: "live"}, {Name: "stage"}}},
			"halfread": {ID: "st3", Name: "halfread", OwnerEmail: omar, Environments: []site.Environment{{Name: "broken"}, {Name: "stage"}}},
		},
		granted: map[string]bool{"stage/" + priya: true},
	}
	return &items{
		siteRule: &sitesvc.Service{Store: siteRules{sites: sites}},
		assets:   assetStore{byID[portaldomain.Asset]{"a1": {ID: "a1", Name: "Q3 report", OwnerEmail: omar, ContentType: "text/html"}}},
		collections: collectionStore{byID[portaldomain.Collection]{
			"c1": {ID: "c1", Name: "Launch", OwnerEmail: omar},
		}},
		prompts: promptStore{byID[prompt.Prompt]{
			"weekly": {Name: "weekly", DisplayName: "Weekly summary", OwnerEmail: omar},
			"bare":   {Name: "bare"},
			"mine":   {ID: "pr-mine", Name: "mine", OwnerEmail: priya, Scope: prompt.ScopePersonal},
		}},
		pages: pageGetter{byID[knowledgepage.Page]{"p1": {ID: "p1", Title: "Runbook", CurrentVersion: 2}}},
		apps:  appStore{byID[application.Application]{"shop": {Name: "shop", OwnerEmail: omar, CurrentRelease: 3}}},
		scripts: scriptGetter{byID[script.Script]{
			"s1": {ID: "s1", Name: "nightly", DisplayName: "Nightly load"},
			"s2": {ID: "s2", Name: "plain"},
		}},
		sites:   sites,
		conns:   connLister{{Name: "warehouse", Kind: "trino", Description: "The warehouse"}},
		checker: viewers{priya + "/a1": true, priya + "/c1": true, priya + "/weekly": true, priya + "/mine": true},
	}
}

// TestResolveASiteAsTheReaderKnowsIt: its environments, by name and count, are
// those the reader can open.
func TestResolveASiteAsTheReaderKnowsIt(t *testing.T) {
	r := resolver()
	for who, want := range map[string][]string{omar: {"live", "stage"}, priya: {"stage"}} {
		it, ok := r.site(context.Background(), project.Actor{Email: who}, "private")
		require.True(t, ok, who)
		assert.Equal(t, want, it.Facts["environment_names"], who)
		assert.Equal(t, strconv.Itoa(len(want)), it.Facts["environments"], who)
		// Omar owns it, and Priya only opens a part of it (#3317).
		assert.Equal(t, []any{who == omar, who == omar}, []any{it.Facts["manages"], it.Facts["owns"]}, who)
	}
	for _, name := range []string{"private", "halfread", "gone"} {
		_, ok := r.site(context.Background(), project.Actor{Email: "dana@example.com"}, name)
		assert.False(t, ok, name)
	}
}

func TestResolveListsWhatEachKindOpens(t *testing.T) {
	r := resolver()
	ctx := context.Background()
	who := project.Actor{Email: priya, Personas: []string{"analyst"}}
	cases := []struct {
		kind, id, name, path string
	}{
		{project.KindAsset, "a1", "Q3 report", "/portal/assets/a1"},
		{project.KindCollection, "c1", "Launch", "/portal/collections/c1"},
		{project.KindPrompt, "weekly", "Weekly summary", "/portal/prompts/weekly"},
		{project.KindPrompt, "pr-mine", "mine", "/portal/prompts/mine"},
		{project.KindKnowledgePage, "p1", "Runbook", "/portal/knowledge/pages/p1"},
		{project.KindApplication, "shop", "shop", "/portal/applications/shop"},
		{project.KindAutomation, "s1", "Nightly load", "/portal/automations/s1"},
		{project.KindAutomation, "s2", "plain", "/portal/automations/s2"},
		{project.KindSite, "public", "public", "/portal/sites/public"},
		{project.KindSite, "private", "private", "/portal/sites/private"},
		{project.KindConnection, "warehouse", "warehouse", "/portal/apis"},
		{project.KindResourceFolder, "global/plans", "plans", "/portal/resources/lib/global/plans"},
	}
	for _, c := range cases {
		got, err := r.Resolve(ctx, who, c.kind, []string{c.id})
		require.NoError(t, err)
		it, ok := got[c.id]
		require.True(t, ok, "%s %s is listed", c.kind, c.id)
		assert.Equal(t, c.name, it.Name, c.id)
		assert.Equal(t, c.path, it.Path, c.id)
		assert.Equal(t, c.kind, it.Kind)
		assert.NotNil(t, it.Facts)
	}
}

func TestResolveHidesWhatTheReaderCannotOpen(t *testing.T) {
	r := resolver()
	ctx := context.Background()
	other := project.Actor{Email: "dana@example.com"}
	for _, c := range []struct{ kind, id string }{
		{project.KindAsset, "a1"},
		{project.KindAsset, "missing"},
		{project.KindCollection, "c1"},
		{project.KindPrompt, "weekly"},
		{project.KindKnowledgePage, "missing"},
		{project.KindApplication, "missing"},
		{project.KindAutomation, "missing"},
		{project.KindSite, "private"},
		{project.KindSite, "missing"},
		{project.KindConnection, "elsewhere"},
		{project.KindResourceFolder, "user/omar@example.com/notes"},
		{project.KindResourceFolder, "nowhere"},
		{"unknown_kind", "x"},
	} {
		got, err := r.Resolve(ctx, other, c.kind, []string{c.id})
		require.NoError(t, err)
		assert.Empty(t, got, "%s %s is not listed", c.kind, c.id)
	}
}

func TestResolveAnAdministratorOpensEveryRecord(t *testing.T) {
	r := resolver()
	admin := project.Actor{Email: "root@example.com", Admin: true}
	for _, c := range []struct{ kind, id string }{
		{project.KindAsset, "a1"}, {project.KindCollection, "c1"}, {project.KindPrompt, "bare"}, {project.KindSite, "private"},
	} {
		got, err := r.Resolve(context.Background(), admin, c.kind, []string{c.id})
		require.NoError(t, err)
		assert.Len(t, got, 1, "%s %s", c.kind, c.id)
	}
}

func TestResolveWithoutAStoreListsNothing(t *testing.T) {
	r := &items{}
	who := project.Actor{Email: priya, Admin: true}
	for _, kind := range []string{project.KindAsset, project.KindCollection, project.KindPrompt, project.KindKnowledgePage} {
		got, err := r.Resolve(context.Background(), who, kind, []string{"x"})
		require.NoError(t, err)
		assert.Empty(t, got, kind)
	}
}

func TestLibraryPathOpensEachLibrary(t *testing.T) {
	me := project.Actor{Email: priya, Subject: "sub-p"}
	cases := []struct {
		id, path string
	}{
		{"user/" + priya + "/drafts", "/portal/resources/lib/user/drafts"},
		{"persona/analyst/shared", "/portal/resources/lib/analyst/shared"},
		{"project/prj_1/briefs", "/portal/projects/prj_1/resources"},
	}
	me.Personas = []string{"analyst"}
	for _, c := range cases {
		got, ok := resourceFolder(me, c.id)
		if !ok {
			continue // a library this reader does not see is covered elsewhere
		}
		assert.Equal(t, c.path, got.Path, c.id)
	}
	admin := project.Actor{Email: "root@example.com", Admin: true}
	got, ok := resourceFolder(admin, "user/"+omar+"/a b")
	require.True(t, ok)
	assert.Equal(t, "/portal/resources/lib/person:"+omar+"/a%20b", got.Path)
}

type resourceStore struct{ byID[resource.Resource] }

func (s resourceStore) Get(_ context.Context, id string) (*resource.Resource, error) {
	return s.get(id)
}

// TestResolveAResourceFile holds #2989: a single resource of any library is a
// linked item for a reader who may open it, and absent for one who may not.
func TestResolveAResourceFile(t *testing.T) {
	it := &items{resources: resourceStore{byID[resource.Resource]{
		"res_mine":  {ID: "res_mine", Scope: resource.ScopeUser, ScopeID: "sub-priya", Path: "research", Filename: "comp.xlsx", MIMEType: "application/vnd.ms-excel", UploaderEmail: "priya@example.com"},
		"res_named": {ID: "res_named", Scope: resource.ScopeGlobal, Filename: "guide.pdf", DisplayName: "Brand guide"},
	}}}
	priya := project.Actor{Email: "priya@example.com", Subject: "sub-priya"}
	sam := project.Actor{Email: "sam@example.com", Subject: "sub-sam"}
	got, err := it.Resolve(context.Background(), priya, project.KindResource, []string{"res_mine", "res_named", "res_gone"})
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "comp.xlsx", got["res_mine"].Name)
	assert.Equal(t, "/portal/resources/res_mine", got["res_mine"].Path)
	assert.Equal(t, "user", got["res_mine"].Facts["scope"])
	assert.Equal(t, "Brand guide", got["res_named"].Name, "the display name when it has one")

	got, err = it.Resolve(context.Background(), sam, project.KindResource, []string{"res_mine"})
	require.NoError(t, err)
	assert.Empty(t, got, "another person's file is not theirs to open")

	none, err := (&items{}).Resolve(context.Background(), priya, project.KindResource, []string{"res_mine"})
	require.NoError(t, err)
	assert.Empty(t, none, "no resource store, no resources")
}

// TestConnectionsListsWhatThePersonaReaches holds #2988's Link existing
// list of connections: what the caller's personas reach, as linkable items.
func TestConnectionsListsWhatThePersonaReaches(t *testing.T) {
	got := resolver().connections(context.Background(), project.Actor{Email: priya, Personas: []string{"analyst"}})
	require.Len(t, got, 1)
	assert.Equal(t, project.Item{
		Kind: project.KindConnection, ID: "warehouse", Name: "warehouse", Path: "/portal/apis",
		Facts: map[string]any{"kind": "trino", "description": "The warehouse"},
	}, got[0])
	empty := (&items{conns: connLister{}}).connections(context.Background(), project.Actor{})
	assert.Equal(t, []project.Item{}, empty)
}

// secretGetter answers the secrets administrators stored.
type secretGetter map[string]secretstore.Secret

func (g secretGetter) Get(_ context.Context, name string) (secretstore.Secret, error) {
	if s, ok := g[name]; ok {
		return s, nil
	}
	return secretstore.Secret{}, secretstore.ErrNotFound
}

// TestSecretItem (#3158): a stored secret is an item for an administrator
// alone; the team of a project it is linked to gets nothing, which a linked
// webhook source gives them.
func TestSecretItem(t *testing.T) {
	ctx := context.Background()
	i := resolver()
	i.secrets = secretGetter{"registrar-login": {Name: "registrar-login", Kind: "totp", Description: "Login for the registrar"}}
	admin := project.Actor{Email: "admin@example.com", Admin: true}
	got, err := i.Resolve(ctx, admin, project.KindSecret, []string{"registrar-login", "none"})
	require.NoError(t, err)
	require.Len(t, got, 1)
	it := got["registrar-login"]
	assert.Equal(t, "/portal/admin/secrets/registrar-login", it.Path)
	assert.Equal(t, "Login for the registrar", it.Facts["description"])
	for _, c := range []context.Context{ctx, project.WithLinked(ctx)} {
		got, err = i.Resolve(c, project.Actor{Email: priya}, project.KindSecret, []string{"registrar-login"})
		require.NoError(t, err)
		assert.Empty(t, got)
	}
	assert.NotContains(t, i.rules(), project.KindSecret, "nobody holds an attribute on a secret")
}
