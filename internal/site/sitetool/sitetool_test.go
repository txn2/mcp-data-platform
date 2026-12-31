package sitetool

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/integration"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecompare"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitecrawl"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/siterouting"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const (
	adminEmail = "admin@example.com"
	testBucket = "site-bucket"
	siteName   = "marketing"
	indexName  = "index.html"
	testHost   = "www.client.example"
)

// memStore is a site.Store over maps. The embedded interface is nil: the job
// methods manage_site never calls panic if something starts to.
type memStore struct {
	site.Store
	mu          sync.Mutex
	sites       map[string]*site.Site
	releases    map[string][]site.Release
	deployments map[string][]site.Deployment
	domains     map[string]*site.Domain
	grants      map[string]map[string]site.Grant
	err         error
	failGrants  error
	failDomains error
}

func newMemStore() *memStore {
	return &memStore{
		sites: map[string]*site.Site{}, releases: map[string][]site.Release{},
		deployments: map[string][]site.Deployment{}, domains: map[string]*site.Domain{},
		grants: map[string]map[string]site.Grant{},
	}
}

func copySite(s *site.Site) *site.Site {
	out := *s
	out.Environments = slices.Clone(s.Environments)
	return &out
}

func (m *memStore) Create(_ context.Context, s *site.Site) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	for _, existing := range m.sites {
		if existing.Name == s.Name {
			return site.ErrNameTaken
		}
	}
	m.sites[s.ID] = copySite(s)
	return nil
}

func (m *memStore) Get(_ context.Context, id string) (*site.Site, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sites[id]; ok {
		return copySite(s), nil
	}
	return nil, site.ErrNotFound
}

func (m *memStore) GetByName(_ context.Context, name string) (*site.Site, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	for _, s := range m.sites {
		if s.Name == name {
			return copySite(s), nil
		}
	}
	return nil, site.ErrNotFound
}

func (m *memStore) List(context.Context) ([]site.Site, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	out := make([]site.Site, 0, len(m.sites))
	for _, s := range m.sites {
		out = append(out, *copySite(s))
	}
	return out, nil
}

func (m *memStore) Update(_ context.Context, s *site.Site) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sites[s.ID] = copySite(s)
	return nil
}

func (m *memStore) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sites, id)
	return nil
}

func (m *memStore) SetEnvironment(_ context.Context, siteID, name string, set site.EnvironmentSettings, actor string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.sites[siteID]
	if st.Environment(name) == nil || set.Place != nil {
		order, err := site.Placed(st.Order(), name, set.Place)
		if err != nil {
			return err
		}
		byName := map[string]site.Environment{name: {Name: name}}
		for _, e := range st.Environments {
			byName[e.Name] = e
		}
		st.Environments = st.Environments[:0:0]
		for _, n := range order {
			st.Environments = append(st.Environments, byName[n])
		}
	}
	e := st.Environment(name)
	if set.WhoMayRelease != nil {
		e.WhoMayRelease = *set.WhoMayRelease
	}
	if set.RequiresApproval != nil {
		e.RequiresApproval = *set.RequiresApproval
	}
	if set.SharedCacheSeconds != nil {
		e.SharedCacheSeconds = *set.SharedCacheSeconds
	}
	if set.InternalView != nil {
		e.InternalView = *set.InternalView
	}
	switch {
	case set.KeepDefault:
		e.KeepReleases, e.KeepDefault = nil, true
	case set.Keep != nil:
		n := *set.Keep
		e.KeepReleases, e.Keep = &n, n
	}
	e.UpdatedBy = actor
	return nil
}

func (m *memStore) SetDomainPublic(_ context.Context, hostname string, public bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.domains[hostname]
	if !ok || d.SiteID == "" {
		return site.ErrNoDomain
	}
	if d.Public != public {
		d.AccessChangedAt = d.AccessChangedAt.Add(time.Second)
	}
	d.Public = public
	return nil
}

func (m *memStore) SetDomainRole(_ context.Context, hostname string, primary bool, mode string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.domains[hostname]
	if !ok || d.SiteID == "" {
		return site.ErrNoDomain
	}
	if primary {
		for _, o := range m.domains {
			if o.SiteID == d.SiteID && o.Environment == d.Environment {
				o.Primary = false
			}
		}
	}
	d.Primary, d.Mode = primary, mode
	return nil
}

func (m *memStore) SetMainEnvironment(_ context.Context, siteID, env string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.sites[siteID]
	if env != "" && st.Environment(env) == nil {
		return site.ErrNoEnvironment
	}
	st.MainEnvironment = env
	return nil
}

func (*memStore) RouteEnv(context.Context, string, string) (*site.Route, error) {
	return nil, site.ErrNoDomain
}

func (m *memStore) RecordRelease(_ context.Context, r *site.Release, move *site.Pointer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r.Number = len(m.releases[r.SiteID]) + 1
	if move != nil {
		move.To = r.Number
		if err := m.pointLocked(*move); err != nil {
			return err
		}
	}
	m.releases[r.SiteID] = slices.Insert(m.releases[r.SiteID], 0, *r)
	return nil
}

func (m *memStore) Release(_ context.Context, siteID string, number int) (*site.Release, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.releases[siteID] {
		if r.Number == number {
			return &r, nil
		}
	}
	return nil, site.ErrNoRelease
}

func (*memStore) ReleaseByID(context.Context, string) (*site.Release, error) {
	return nil, site.ErrNoRelease
}

func (m *memStore) Releases(_ context.Context, siteID string) ([]site.Release, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	return m.releases[siteID], nil
}

// Files walks a release's chain as the store's query does.
func (m *memStore) Files(ctx context.Context, releaseID string) ([]site.File, error) {
	return m.Tree(ctx, releaseID, site.TreeOutput)
}

func (m *memStore) Tree(_ context.Context, releaseID, tree string) ([]site.File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	byID := map[string]site.Release{}
	for _, list := range m.releases {
		for _, r := range list {
			byID[r.ID] = r
		}
	}
	seen, out := map[string]bool{}, []site.File{}
	for r, ok := byID[releaseID]; ok; r, ok = byID[r.ManifestParent] {
		files, gone := r.Files, r.Removed
		if tree == site.TreeSource {
			files, gone = r.SourceFiles, r.SourceRemoved
		}
		if tree == site.TreeRender {
			files, gone = nil, nil
			if r.RenderIndex != nil {
				files = []site.File{*r.RenderIndex}
			}
		}
		for _, f := range files {
			if !seen[f.Path] {
				seen[f.Path] = true
				out = append(out, f)
			}
		}
		for _, p := range gone {
			seen[p] = true
		}
	}
	slices.SortFunc(out, func(a, b site.File) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

func (*memStore) StoredFiles(context.Context, string) ([]site.File, error) { return nil, nil }

func (m *memStore) Point(_ context.Context, p site.Pointer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pointLocked(p)
}

func (m *memStore) pointLocked(p site.Pointer) error {
	env := m.sites[p.SiteID].Environment(p.Environment)
	if env.Release != p.After {
		return site.ErrStale
	}
	m.deployments[p.SiteID] = slices.Insert(m.deployments[p.SiteID], 0, site.Deployment{
		Environment: p.Environment, Action: p.Action, From: env.Release, To: p.To, Actor: p.Actor, DecidedBy: p.DecidedBy,
	})
	env.Release = p.To
	return nil
}

func (m *memStore) Deployments(_ context.Context, siteID, environment string, _ int) ([]site.Deployment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	out := []site.Deployment{}
	for _, d := range m.deployments[siteID] {
		if environment == "" || d.Environment == environment {
			out = append(out, d)
		}
	}
	return out, nil
}

func (m *memStore) ReleaseDeployments(ctx context.Context, siteID string, number int) ([]site.Deployment, error) {
	all, err := m.Deployments(ctx, siteID, "", 0)
	if err != nil {
		return nil, err
	}
	out := []site.Deployment{}
	for _, d := range all {
		if d.From == number || d.To == number {
			out = append(out, d)
		}
	}
	return out, nil
}

func (m *memStore) FindReleases(ctx context.Context, siteID, text string) ([]int, error) {
	rels, err := m.Releases(ctx, siteID)
	if err != nil {
		return nil, err
	}
	out := []int{}
	for _, r := range rels {
		if strings.Contains(strings.ToLower(r.Note), strings.ToLower(text)) {
			out = append(out, r.Number)
		}
	}
	return out, nil
}

func (m *memStore) AddDomain(_ context.Context, d *site.Domain) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, taken := m.domains[d.Hostname]; taken {
		return site.ErrDomainTaken
	}
	out := *d
	m.domains[d.Hostname] = &out
	return nil
}

func (m *memStore) Domain(_ context.Context, hostname string) (*site.Domain, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d, ok := m.domains[hostname]; ok {
		out := *d
		return &out, nil
	}
	return nil, site.ErrNoDomain
}

func (m *memStore) Domains(context.Context) ([]site.Domain, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	out := []site.Domain{}
	for _, d := range m.domains {
		out = append(out, *d)
	}
	return out, nil
}

func (m *memStore) RemoveDomain(_ context.Context, hostname string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.domains, hostname)
	return nil
}

func (*memStore) RouteHost(context.Context, string) (*site.Route, error) {
	return nil, site.ErrNoDomain
}

func (*memStore) RouteOwn(context.Context, string) (*site.Route, error) {
	return nil, site.ErrNoDomain
}

func (m *memStore) SiteDomains(_ context.Context, siteID string) ([]site.Domain, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failDomains != nil {
		return nil, m.failDomains
	}
	out := []site.Domain{}
	for _, d := range m.domains {
		if d.SiteID == siteID {
			out = append(out, *d)
		}
	}
	return out, nil
}

func (m *memStore) Grants(_ context.Context, siteID string) ([]site.Grant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failGrants != nil {
		return nil, m.failGrants
	}
	out := []site.Grant{}
	for _, g := range m.grants[siteID] {
		out = append(out, g)
	}
	return out, nil
}

// HeldLevel is the person's own grant's level; these fakes hold no team
// grants.
func (m *memStore) HeldLevel(ctx context.Context, siteID, email string) (string, error) {
	return m.GrantLevel(ctx, siteID, email)
}

func (m *memStore) GrantLevel(_ context.Context, siteID, email string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.grants[siteID][email].Level, nil
}

func (m *memStore) SetGrant(_ context.Context, siteID string, g *site.Grant) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.grants[siteID] == nil {
		m.grants[siteID] = map[string]site.Grant{}
	}
	g.CreatedAt = time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	m.grants[siteID][grantKey(g.Email, g.Persona)] = *g
	return nil
}

func (m *memStore) RemoveGrant(_ context.Context, siteID, email, persona string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.grants[siteID], grantKey(email, persona))
	return nil
}

type memObjects struct {
	mu   sync.Mutex
	puts map[string][]byte
}

func (o *memObjects) DeleteObject(_ context.Context, _, key string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.puts, key)
	return nil
}

// objectFor is where the newest release keeps a file's bytes.
func objectFor(t *testing.T, f *fixture, siteID, name string) string {
	t.Helper()
	for _, file := range f.store.releases[siteID][0].Files {
		if file.Path == name {
			return sitesvc.ObjectKey(siteID, file, "")
		}
	}
	t.Fatalf("the release has no %s", name)
	return ""
}

func (o *memObjects) GetObject(_ context.Context, _, key string) (body []byte, contentType string, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.puts[key], "", nil
}

func (o *memObjects) PutObject(_ context.Context, _, key string, data []byte, _ string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.puts[key] = data
	return nil
}

type memApprovals struct {
	selfApproved, submitted int
	approved                bool
}

func (a *memApprovals) SubmitRelease(context.Context, approval.Actor, approval.SubmitRelease) (*approval.Request, error) {
	a.submitted++
	return &approval.Request{ID: "apr_1"}, nil
}

func (a *memApprovals) ReleaseApproved(context.Context, string, string, string) bool {
	return a.approved
}

func (*memApprovals) SettleRelease(context.Context, string, approval.SubmitRelease) {}

func (a *memApprovals) RecordReleaseSelfApproval(context.Context, approval.Actor, approval.SubmitRelease) error {
	a.selfApproved++
	return nil
}

type memApps struct{}

func (memApps) GetByName(_ context.Context, name string) (*application.Application, error) {
	if name == "shop" {
		return &application.Application{ID: "app_shop", Name: "shop"}, nil
	}
	return nil, application.ErrNotFound
}

type memSources struct {
	files       []sitesvc.InputFile
	err         error
	archive     string
	scope       []string
	folderCalls int
}

func (s *memSources) Archive(_ context.Context, ref string) ([]sitesvc.InputFile, error) {
	s.archive = ref
	return s.files, s.err
}

func (s *memSources) Folder(_ context.Context, scope, scopeID, path string) ([]sitesvc.InputFile, error) {
	s.folderCalls++
	s.scope = []string{scope, scopeID, path}
	return s.files, s.err
}

type memCrawler struct {
	result *sitecrawl.Result
	err    error
	asked  sitecrawl.Request
}

func (c *memCrawler) Crawl(_ context.Context, req sitecrawl.Request) (*sitecrawl.Result, error) {
	c.asked = req
	return c.result, c.err
}

type fixture struct {
	tool      *Tool
	store     *memStore
	objects   *memObjects
	approvals *memApprovals
	sources   *memSources
	crawler   *memCrawler
}

// ServedRender is none: no environment here makes pages from records.
func (*memStore) ServedRender(context.Context, string, string, int) ([]site.File, bool, error) {
	return nil, false, nil
}

func newFixture() *fixture {
	f := &fixture{
		store: newMemStore(), objects: &memObjects{puts: map[string][]byte{}}, approvals: &memApprovals{},
		sources: &memSources{}, crawler: &memCrawler{},
	}
	svc := &sitesvc.Service{
		Store: f.store, Objects: f.objects, Bucket: testBucket, Apps: memApps{}, Approvals: f.approvals,
		Config: siteconfig.Config{PagesDomain: "pages.example.com"}, PublicScheme: "https",
	}
	f.tool = &Tool{Service: svc, Sources: f.sources, Crawler: f.crawler, PortalURL: "https://portal.example.com", Compare: sitecompare.New(svc, f.store)}
	return f
}

func ctxAs(email string, admin bool, source string) context.Context {
	return middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{
		UserEmail: email, IsAdmin: admin, PersonaName: "analyst", Source: source,
	})
}

func admin() context.Context { return ctxAs(adminEmail, true, "") }

func text(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	require.Len(t, res.Content, 1)
	tc, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	return tc.Text
}

func call(t *testing.T, f *fixture, ctx context.Context, in Input) map[string]any { //nolint:revive // the fixture leads
	t.Helper()
	res, _, err := f.tool.Handle(ctx, in)
	require.NoError(t, err)
	body := text(t, res)
	require.False(t, res.IsError, body)
	out := map[string]any{}
	require.NoError(t, json.Unmarshal([]byte(body), &out), body)
	return out
}

func refusal(t *testing.T, f *fixture, ctx context.Context, in Input) string { //nolint:revive // the fixture leads
	t.Helper()
	res, _, err := f.tool.Handle(ctx, in)
	require.NoError(t, err, "a refusal is a result, never a protocol error")
	require.True(t, res.IsError, "expected %s to be refused, got %s", in.Command, text(t, res))
	return text(t, res)
}

func files(names ...string) []File {
	out := make([]File, 0, len(names))
	for _, n := range names {
		out = append(out, File{Path: n, Content: new("content of " + n)})
	}
	return out
}

func createSite(t *testing.T, f *fixture) {
	t.Helper()
	call(t, f, admin(), Input{Command: CmdCreate, Name: siteName, Description: "the site"})
}

// requireApproval adds a prod environment that requires approval.
func requireApproval(t *testing.T, f *fixture, ctx context.Context) { //nolint:revive // the fixture leads
	t.Helper()
	_ = ctx
	stored(f).Environment("prod").RequiresApproval = true // as one had it before who_may_release (#2938)
}

func publishTo(t *testing.T, f *fixture, env string) {
	t.Helper()
	call(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Environment: env, Files: files(indexName)})
}

// letAgentsMove turns who_may_release anyone for env (#2643), as an
// administrator does in the portal.
func letAgentsMove(f *fixture, env string) {
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	for _, s := range f.store.sites {
		if e := s.Environment(env); e != nil {
			e.WhoMayRelease = releasepolicy.Anyone
		}
	}
}

func (m *memStore) SetStatus(_ context.Context, siteID, env string, st site.EnvironmentStatus, actor string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.sites[siteID].Environment(env)
	if e == nil {
		return site.ErrNoEnvironment
	}
	e.Status, e.StatusMessage, e.BackAt, e.RedirectTo, e.RedirectKeepPath, e.StatusChangedBy = st.Status, st.Message, st.BackAt, st.RedirectTo, st.KeepPath, actor
	return nil
}

func (m *memStore) RenameEnvironment(_ context.Context, siteID, from, to, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.sites[siteID].Environment(from)
	if e == nil {
		return site.ErrNoEnvironment
	}
	e.Name = to
	return nil
}

func (m *memStore) RemoveEnvironment(_ context.Context, siteID, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.sites[siteID]
	st.Environments = slices.DeleteFunc(st.Environments, func(e site.Environment) bool { return e.Name == name })
	return nil
}

func stored(f *fixture) *site.Site {
	for _, s := range f.store.sites {
		return s
	}
	return nil
}

// Every command in Commands is reached through Handle, in the order a site's
// life runs them.
func TestHandle_EveryCommandDispatches(t *testing.T) {
	f := newFixture()
	covered := map[string]bool{}
	do := func(in Input) map[string]any {
		t.Helper()
		covered[in.Command] = true
		return call(t, f, admin(), in)
	}

	created := do(Input{Command: CmdCreate, Name: siteName, Description: "first"})
	assert.Equal(t, siteName, created["name"])
	assert.Contains(t, created["next"], "platform-building-a-website")
	assert.Equal(t, adminEmail, created["owner_email"])

	got := do(Input{Command: CmdGet, Site: siteName})
	addresses, ok := got["addresses"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "https://marketing--dev.pages.example.com", addresses[site.EnvDev])
	assert.Equal(t, "https://marketing.pages.example.com", addresses["prod"], "prod holds the main address")
	assert.Equal(t, []any{}, got["grants"], "someone who manages the site sees who has access, [] when no one")

	byID := call(t, f, admin(), Input{Command: CmdGet, Site: stored(f).ID})
	assert.NotEmpty(t, byID["addresses"], "a site is read by id too")

	assert.EqualValues(t, 1, do(Input{Command: CmdList})["total"])
	// #2658: a query names sites by name, description, owner or domain, the
	// page is applied after it, and each site comes with its production
	// address, the one get names.
	assert.Equal(t, "https://marketing.pages.example.com", got["production_address"])
	listed := do(Input{Command: CmdList, Query: "FIRST"})
	assert.EqualValues(t, 1, listed["total"])
	assert.Equal(t, map[string]any{siteName: "https://marketing.pages.example.com"}, listed["production_addresses"])
	assert.EqualValues(t, 0, do(Input{Command: CmdList, Query: "nothing"})["total"])
	paged := do(Input{Command: CmdList, Offset: 5})
	assert.EqualValues(t, 1, paged["total"], "total counts every match, whatever the page")
	assert.Equal(t, []any{}, paged["sites"])
	// #2990: project narrows the list to the sites a project holds, by name.
	t.Cleanup(func() { linkfilter.Install(nil) })
	linkfilter.Install(func(_ context.Context, project, kind string, sub bool) ([]string, error) {
		assert.Equal(t, "site", kind)
		if project == "prj_x" {
			return nil, errors.New(`no project "prj_x" that you are on the team of`)
		}
		if sub {
			return []string{siteName}, nil
		}
		return []string{}, nil
	})
	alone := Input{Command: CmdList, Project: "prj_1"}
	assert.EqualValues(t, 0, do(alone)["total"], "a project holding no site lists none")
	alone.IncludeSubProjects = true
	assert.EqualValues(t, 1, do(alone)["total"], "its sub-project's site")
	alone.Project = "prj_x"
	assert.Contains(t, refusal(t, f, admin(), alone), "that you are on the team of")
	linkfilter.Install(nil)
	assert.Len(t, do(Input{Command: CmdList, Limit: 1})["sites"], 1)

	updated := do(Input{Command: CmdUpdate, Site: siteName, Description: "second", OwnerEmail: "jane@example.com"})
	assert.Equal(t, "second", updated["description"])
	assert.Equal(t, "jane@example.com", updated["owner_email"])

	do(Input{Command: CmdEnvironment, Site: siteName, Environment: "qa", WhoMayRelease: "people"})
	assert.Equal(t, releasepolicy.People, stored(f).Environment("qa").WhoMayRelease)
	do(Input{Command: CmdEnvironment, Site: siteName, Environment: "stage", After: site.EnvDev})

	published := do(Input{Command: CmdPublish, Site: siteName, Files: files(indexName), Note: "first"})
	assert.Equal(t, site.EnvDev, published["environment"])
	assert.Equal(t, "https://marketing--dev.pages.example.com", published["address"])
	assert.Equal(t, 1, stored(f).Environment(site.EnvDev).Release)

	releases, ok := do(Input{Command: CmdReleases, Site: siteName})["releases"].([]any)
	require.True(t, ok)
	assert.Len(t, releases, 1)

	deployments, ok := do(Input{Command: CmdDeployments, Site: siteName, Environment: site.EnvDev})["deployments"].([]any)
	require.True(t, ok)
	assert.Len(t, deployments, 1)

	letAgentsMove(f, "stage")
	promoted := do(Input{Command: CmdPromote, Site: siteName, From: site.EnvDev, To: "stage"})
	assert.Equal(t, sitesvc.StatusPromoted, promoted["status"])
	assert.Equal(t, 1, stored(f).Environment("stage").Release)

	publishTo(t, f, site.EnvDev)
	require.Equal(t, 2, stored(f).Environment(site.EnvDev).Release)
	rolled := do(Input{Command: CmdRollback, Site: siteName, Environment: site.EnvDev})
	assert.EqualValues(t, 1, rolled["release"])
	assert.Equal(t, 1, stored(f).Environment(site.EnvDev).Release)

	added := do(Input{Command: CmdAddDomain, Hostname: testHost, Site: siteName, Environment: "uat", After: "qa"})
	assert.Equal(t, testHost, added["hostname"])
	require.NotNil(t, stored(f).Environment("uat"), "adding a domain creates its environment")
	assert.Contains(t, do(Input{Command: CmdGet, Site: siteName})["addresses"], "uat")
	public := true
	f.approvals.approved = true
	assert.Equal(t, true, do(Input{Command: CmdSetDomain, Hostname: testHost, Public: &public})["public"])

	domains, ok := do(Input{Command: CmdDomains})["domains"].([]any)
	require.True(t, ok)
	assert.Len(t, domains, 1)

	assert.Equal(t, testHost, do(Input{Command: CmdRemoveDomain, Hostname: testHost})["removed"])
	assert.Empty(t, f.store.domains)

	do(Input{Command: CmdEnvironment, Site: siteName, Environment: "uat", Status: site.StatusOffline, Message: "Back at 2pm", BackAt: "2030-01-02T14:00:00Z"})
	assert.Equal(t, site.StatusOffline, stored(f).Environment("uat").Status)
	assert.Equal(t, "Back at 2pm", stored(f).Environment("uat").StatusMessage)
	keep := true
	do(Input{Command: CmdEnvironment, Site: siteName, Environment: "stage", Status: site.StatusRedirect, RedirectTo: "https://status.example.com", KeepPath: &keep})
	assert.Equal(t, "https://status.example.com", stored(f).Environment("stage").RedirectTo)
	do(Input{Command: CmdEnvironment, Site: siteName, Environment: "uat", Status: site.StatusOnline})
	assert.Equal(t, site.StatusOnline, stored(f).Environment("uat").Status)
	do(Input{Command: CmdEnvironment, Site: siteName, Environment: "qa", RenameTo: "review"})
	require.NotNil(t, stored(f).Environment("review"))
	assert.Equal(t, "review", do(Input{Command: CmdRemoveEnvironment, Site: siteName, Environment: "review"})["removed"])
	assert.Nil(t, stored(f).Environment("review"))

	f.crawler.result = &sitecrawl.Result{Files: []sitesvc.InputFile{{Path: indexName, Body: []byte("copied")}}, Pages: 1, Redirects: 2}
	crawled := do(Input{Command: CmdCrawl, Site: siteName, URL: "https://old.example/", FormMap: map[string]string{"/contact": "form"}})
	assert.EqualValues(t, 1, crawled["pages"])
	assert.EqualValues(t, 2, crawled["redirects"])
	assert.Equal(t, []any{}, crawled["skipped"], "an empty list is [], never null")
	assert.Equal(t, sitecrawl.Request{Start: "https://old.example/", FormMap: map[string]string{"/contact": "form"}, PortalURL: "https://portal.example.com"}, f.crawler.asked)

	granted := do(Input{Command: CmdGrant, Site: siteName, Email: "Pat@Client.example", Level: site.LevelView})
	assert.Equal(t, "pat@client.example", granted["email"])
	assert.Equal(t, "pat@client.example", do(Input{Command: CmdRevoke, Site: siteName, Email: "pat@client.example"})["revoked"])
	assert.Empty(t, f.store.grants[stored(f).ID])

	assert.Equal(t, siteName, do(Input{Command: CmdDelete, Site: siteName})["deleted"])
	assert.Empty(t, f.store.sites)

	// The build reads are exercised on a compiled site by TestBuildCommands.
	covered[CmdImports], covered[CmdBuildReport], covered[CmdSymbolicate], covered[CmdTypecheck] = true, true, true, true
	covered[CmdCapture] = true    // TestCapture, with a renderer
	covered[CmdExport] = true     // TestExport_*, with a library to file the zip in
	covered[CmdCheckPaths] = true // TestCheckPaths_*, with a gateway's checker
	covered[CmdCompare] = true    // TestCompare_*
	for cmd := range contentReads {
		covered[cmd] = true // TestContent_*
	}
	// TestHandle_Branches, with a store that holds branches.
	covered[CmdBranchCheck], covered[CmdReleaseBranch], covered[CmdCloseBranch] = true, true, true
	for _, cmd := range Commands {
		assert.True(t, covered[cmd], "command %s was not exercised", cmd)
	}
}

func TestHandle_AnUnknownCommandIsRefused(t *testing.T) {
	assert.Contains(t, refusal(t, newFixture(), admin(), Input{Command: "nope"}), `unknown command "nope"`)
}

func TestHandle_SitesTurnedOffRefusesEveryCommand(t *testing.T) {
	off := false
	for _, cmd := range Commands {
		t.Run(cmd, func(t *testing.T) {
			f := newFixture()
			f.tool.Service.Config.Enabled = &off
			assert.Contains(t, refusal(t, f, admin(), Input{Command: cmd}), "sites.enabled is false")
			assert.Empty(t, f.store.sites)
		})
	}
}

// reads is the commands that change nothing.
var reads = []string{
	CmdGet, CmdList, CmdReleases, CmdDeployments, CmdDomains, CmdImports, CmdBuildReport, CmdSymbolicate, CmdBranchCheck, CmdCheckPaths, CmdCompare,
	CmdOutline, CmdLocate, CmdGetContent, CmdStats, CmdDiff,
}

func TestHandle_WritesAreRefusedInsideAScriptRunExceptPublish(t *testing.T) {
	run := ctxAs(adminEmail, true, middleware.SourceScript)
	for _, cmd := range Commands {
		if slices.Contains(reads, cmd) || cmd == CmdPublish || cmd == CmdPatch || cmd == CmdExport {
			continue
		}
		t.Run(cmd, func(t *testing.T) {
			f := newFixture()
			msg := refusal(t, f, run, Input{Command: cmd, Name: siteName, Site: siteName})
			assert.Contains(t, msg, "cannot be called from inside a script run")
			assert.Empty(t, f.store.sites, "nothing was changed")
		})
	}
}

func TestHandle_PublishAndReadsAreAllowedInsideAScriptRun(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	run := ctxAs(adminEmail, true, middleware.SourceScript)

	published := call(t, f, run, Input{Command: CmdPublish, Site: siteName, Files: files(indexName)})
	assert.Equal(t, site.EnvDev, published["environment"])
	for _, cmd := range reads {
		t.Run(cmd, func(t *testing.T) {
			if cmd == CmdImports || cmd == CmdSymbolicate || cmd == CmdBranchCheck || cmd == CmdCheckPaths || cmd == CmdCompare || cmd == CmdLocate || cmd == CmdDiff {
				// They need a build file, a trace, a branch, a gateway, a second release and a text; what matters is that a run may ask.
				assert.NotContains(t, refusal(t, f, run, Input{Command: cmd, Site: siteName}), "inside a script run")
				return
			}
			call(t, f, run, Input{Command: cmd, Site: siteName})
		})
	}
}

func TestHandle_NoCallerHasNoOwner(t *testing.T) {
	msg := refusal(t, newFixture(), context.Background(), Input{Command: CmdCreate, Name: siteName})
	assert.Contains(t, msg, "a site needs an owner")
}

func TestPublish_NamesExactlyOneSource(t *testing.T) {
	tests := []struct {
		name string
		in   Input
	}{
		{name: "none", in: Input{}},
		{name: "files and an archive", in: Input{Files: files(indexName), Archive: "mcp:resource:1"}},
		{name: "files and a folder", in: Input{Files: files(indexName), Folder: "web"}},
		{name: "an archive and a folder", in: Input{Archive: "mcp:resource:1", Folder: "web"}},
		{name: "all three", in: Input{Files: files(indexName), Archive: "mcp:resource:1", Folder: "web"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture()
			createSite(t, f)
			tt.in.Command, tt.in.Site = CmdPublish, siteName
			assert.Contains(t, refusal(t, f, admin(), tt.in), "names one source")
			assert.Empty(t, f.objects.puts)
			assert.Zero(t, f.sources.folderCalls)
			assert.Empty(t, f.sources.archive)
		})
	}
}

func TestPublish_FilesWithBase64Encoding(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	binary := []byte{0x00, 0xff, 0x10, 0x80}
	call(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Files: []File{
		{Path: "logo.bin", Content: new(base64.StdEncoding.EncodeToString(binary)), Encoding: "base64"},
		{Path: indexName, Content: new("<h1>plain</h1>"), Encoding: "utf-8"},
	}})

	id := stored(f).ID
	assert.Equal(t, binary, f.objects.puts[objectFor(t, f, id, "logo.bin")])
	assert.Equal(t, []byte("<h1>plain</h1>"), f.objects.puts[objectFor(t, f, id, indexName)])
	assert.Equal(t, "files (2)", f.store.releases[id][0].Source)
}

func TestPublish_MalformedBase64IsRefused(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	msg := refusal(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Files: []File{{Path: "a.bin", Content: new("not base64!"), Encoding: "base64"}}})
	assert.Contains(t, msg, `file "a.bin": content is not base64`)
	assert.Empty(t, f.objects.puts, "nothing was stored")
}

func TestPublish_FromAnArchive(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	f.sources.files = []sitesvc.InputFile{{Path: indexName, Body: []byte("from archive")}}
	call(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Archive: "mcp:resource:site.zip"})

	assert.Equal(t, "mcp:resource:site.zip", f.sources.archive)
	id := stored(f).ID
	assert.Equal(t, []byte("from archive"), f.objects.puts[objectFor(t, f, id, indexName)])
	assert.Equal(t, "mcp:resource:site.zip", f.store.releases[id][0].Source)
}

func TestPublish_FromAFolder(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	f.sources.files = []sitesvc.InputFile{{Path: indexName, Body: []byte("from folder")}}
	call(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Folder: "web/build", Scope: "persona", ScopeID: "analyst"})

	assert.Equal(t, []string{"persona", "analyst", "web/build"}, f.sources.scope)
	assert.Equal(t, "web/build", f.store.releases[stored(f).ID][0].Source)
}

func TestPublish_ASourceThatFailsIsSaid(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	f.sources.err = &sitesvc.RefusedError{Msg: "the archive cannot be published: too large"}
	assert.Equal(t, "the archive cannot be published: too large", refusal(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Archive: "x"}))
}

func TestPublish_NoManagedResourcesRefusesAReference(t *testing.T) {
	for _, in := range []Input{{Archive: "x"}, {Folder: "web"}} {
		f := newFixture()
		f.tool.Sources = nil
		createSite(t, f)
		in.Command, in.Site = CmdPublish, siteName
		assert.Contains(t, refusal(t, f, admin(), in), "no managed resources")
	}
}

// Agents work in dev, people use what was promoted (#2604): a publish aimed at
// any environment but dev is refused, naming dev and promote, even for an
// administrator.
func TestPublish_AnEnvironmentPeopleUseIsReadOnly(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	requireApproval(t, f, admin())
	msg := refusal(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Environment: "prod", Files: files(indexName)})
	assert.Contains(t, msg, `environment "prod" is read-only`)
	assert.Contains(t, msg, "change dev")
	assert.Contains(t, msg, "by promote")
}

// The old name of dev still works for one release, and the answer says so.
func TestPublish_TheOldNameIsReadAsDevWithANote(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	out := call(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Environment: "default", Files: files(indexName)})
	assert.Equal(t, site.EnvDev, out["environment"])
	assert.Equal(t, site.AliasNote, out["note"])
}

func TestPublish_ADotfileIsRefused(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Files: files(".env")}), "dotted segment")
}

// An administrator's agent promoting to an environment people use never moves
// it on its own (#2643): the request is filed for a person, and the agent's
// call goes through once a person approved it.
func TestPromote_AnAgentsPromotionWaitsOnThePerson(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	requireApproval(t, f, admin())
	publishTo(t, f, site.EnvDev)

	msg := refusal(t, f, admin(), Input{Command: CmdPromote, Site: siteName, From: site.EnvDev, To: "prod"})
	assert.Contains(t, msg, "approval_filed")
	assert.Contains(t, msg, "https://marketing--dev.pages.example.com", "the person is given the address to look at")
	assert.Equal(t, 1, f.approvals.submitted)
	assert.Zero(t, f.approvals.selfApproved, "an agent never records its own approval")
	assert.Zero(t, stored(f).Environment("prod").Release, "nothing moves until a person decides")

	f.approvals.approved = true
	promoted := call(t, f, admin(), Input{Command: CmdPromote, Site: siteName, From: site.EnvDev, To: "prod"})
	assert.Equal(t, sitesvc.StatusPromoted, promoted["status"])
	assert.Equal(t, site.DecidedByApproval, promoted["decided_by"])
	assert.Equal(t, 1, stored(f).Environment("prod").Release)
}

func TestPromote_AnOwnersPromotionToProdWaits(t *testing.T) {
	f := newFixture()
	owner := ctxAs("owner@example.com", false, "")
	call(t, f, owner, Input{Command: CmdCreate, Name: siteName})
	requireApproval(t, f, owner)
	call(t, f, owner, Input{Command: CmdPublish, Site: siteName, Files: files(indexName)})

	msg := refusal(t, f, owner, Input{Command: CmdPromote, Site: siteName, From: site.EnvDev, To: "prod", Reason: "ship"})
	assert.Contains(t, msg, "approval_filed")
	assert.Equal(t, 1, f.approvals.submitted)
	assert.Zero(t, stored(f).Environment("prod").Release, "nothing moves until it is approved")
}

// The person's answer to their client's question decides the move (#2643):
// accepting carries out exactly the move they were asked about, declining or
// not answering changes nothing, and an answer for a move the site no longer
// matches is not taken.
func TestPromote_ThePersonsAnswerDecides(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	publishTo(t, f, site.EnvDev)
	agent := sitesvc.Actor{Email: adminEmail, Admin: true, Agent: true}
	_, err := siteenv.New(f.tool.Service).Promote(context.Background(), agent, sitesvc.PromoteRequest{Site: siteName, To: "prod"})
	wait, ok := errors.AsType[*siteenv.PersonDecisionError](err)
	require.True(t, ok, "an agent's promote waits on the person: %v", err)
	key := wait.Move.Key()
	answer := func(action string) *mcp.CallToolResult {
		req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{
			Name:           ToolName,
			InputResponses: mcp.InputResponseMap{key: &mcp.ElicitResult{Action: action}},
		}}
		res, _, err := f.tool.HandleRequest(admin(), req, Input{Command: CmdPromote, Site: siteName, To: "prod"})
		require.NoError(t, err)
		return res
	}

	for _, action := range []string{"decline", "cancel"} {
		res := answer(action)
		assert.True(t, res.IsError, action)
		assert.Contains(t, text(t, res), "Nothing changed", action)
		assert.Zero(t, stored(f).Environment("prod").Release, action)
	}

	res := answer("accept")
	require.False(t, res.IsError, text(t, res))
	assert.Contains(t, text(t, res), `"decided_by":"elicitation"`)
	assert.Equal(t, 1, stored(f).Environment("prod").Release)
	assert.Equal(t, site.DecidedByElicitation, f.store.deployments[stored(f).ID][0].DecidedBy, "the history says whose decision it was")

	publishTo(t, f, site.EnvDev)
	res = answer("accept")
	assert.True(t, res.IsError, "an answer about release 1 never promotes release 2")
	assert.Contains(t, text(t, res), "the site changed after the person was asked")
	assert.Equal(t, 1, stored(f).Environment("prod").Release)
}

func TestHandle_AdministratorCommandsAreRefusedToAnOwner(t *testing.T) {
	f := newFixture()
	owner := ctxAs("owner@example.com", false, "")
	call(t, f, owner, Input{Command: CmdCreate, Name: siteName})
	call(t, f, admin(), Input{Command: CmdAddDomain, Hostname: testHost, Application: "shop"})

	for _, in := range []Input{
		{Command: CmdDelete, Site: siteName},
		{Command: CmdAddDomain, Hostname: "other.client.example", Application: "shop"},
	} {
		t.Run(in.Command, func(t *testing.T) {
			assert.Contains(t, refusal(t, f, owner, in), "not allowed")
		})
	}
	assert.Contains(t, refusal(t, f, owner, Input{Command: CmdRemoveDomain, Hostname: testHost}), site.ErrNoDomain.Error(), "to them it is no domain")
	assert.Len(t, f.store.sites, 1)
}

func TestCrawl(t *testing.T) {
	t.Run("a deployment with no crawler", func(t *testing.T) {
		f := newFixture()
		f.tool.Crawler = nil
		createSite(t, f)
		assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdCrawl, Site: siteName, URL: "https://a.example"}), "cannot crawl")
	})
	t.Run("a crawl that fails is said", func(t *testing.T) {
		f := newFixture()
		createSite(t, f)
		f.crawler.err = errors.New("the site could not be reached")
		assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdCrawl, Site: siteName, URL: "https://a.example"}), "could not be reached")
	})
	t.Run("a crawl of no files publishes nothing", func(t *testing.T) {
		f := newFixture()
		createSite(t, f)
		f.crawler.result = &sitecrawl.Result{}
		assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdCrawl, Site: siteName, URL: "https://a.example"}), "no files")
	})
	t.Run("what the crawl skipped is reported", func(t *testing.T) {
		f := newFixture()
		createSite(t, f)
		f.crawler.result = &sitecrawl.Result{Files: []sitesvc.InputFile{{Path: indexName, Body: []byte("x")}}, Skipped: []site.Skipped{{Address: "/x", Reason: "answered 404"}}}
		out := call(t, f, admin(), Input{Command: CmdCrawl, Site: siteName, URL: "https://a.example"})
		assert.Equal(t, []any{map[string]any{"address": "/x", "reason": "answered 404"}}, out["skipped"])
	})
	t.Run("the source recorded holds no query", func(t *testing.T) {
		f := newFixture()
		createSite(t, f)
		f.crawler.result = &sitecrawl.Result{Files: []sitesvc.InputFile{{Path: indexName, Body: []byte("x")}}}
		call(t, f, admin(), Input{Command: CmdCrawl, Site: siteName, URL: "https://a.example/start?token=s3cret"})
		rel := f.store.releases[stored(f).ID][0]
		assert.Equal(t, "crawl https://a.example/start", rel.Source)
		assert.NotContains(t, rel.Source, "s3cret")
	})
}

func TestHandle_ErrorsAreResultsTheCallerCanRead(t *testing.T) {
	tests := []struct {
		name string
		in   Input
		set  func(*memStore)
		want string
	}{
		{name: "an unknown site by name", in: Input{Command: CmdGet, Site: "nope"}, want: "no such site: "},
		{name: "an unknown site by id", in: Input{Command: CmdGet, Site: "site_nope"}, want: "no such site: "},
		{name: "an unknown site for releases", in: Input{Command: CmdReleases, Site: "nope"}, want: "no such site"},
		{name: "an unknown site for deployments", in: Input{Command: CmdDeployments, Site: "nope"}, want: "no such site"},
		{name: "a failing list", in: Input{Command: CmdList}, set: func(m *memStore) { m.err = errors.New("db down") }, want: "db down"},
		{name: "a list past the most", in: Input{Command: CmdList, Limit: 500}, want: "limit is 0 to 200"},
		{name: "failing domains", in: Input{Command: CmdDomains}, set: func(m *memStore) { m.err = errors.New("db down") }, want: "db down"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture()
			if tt.set != nil {
				tt.set(f.store)
			}
			assert.Contains(t, refusal(t, f, admin(), tt.in), tt.want)
		})
	}
}

func TestReleasesAndDeployments_AStoreFailureIsSaid(t *testing.T) {
	for _, tt := range []struct {
		name  string
		cmd   string
		check string
	}{
		{name: "releases", cmd: CmdReleases, check: "listing releases"},
		{name: "deployments", cmd: CmdDeployments, check: "listing deployments"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture()
			f.tool.Service.Store = &failingLists{memStore: f.store}
			createSite(t, f)
			assert.Contains(t, refusal(t, f, admin(), Input{Command: tt.cmd, Site: siteName}), tt.check)
		})
	}
}

// failingLists is memStore with its release and deployment listings refused.
type failingLists struct{ *memStore }

func (*failingLists) Releases(context.Context, string) ([]site.Release, error) {
	return nil, errors.New("db down")
}

func (*failingLists) Deployments(context.Context, string, string, int) ([]site.Deployment, error) {
	return nil, errors.New("db down")
}

func TestMessage(t *testing.T) {
	assert.Equal(t, "plain", message(&sitesvc.RefusedError{Msg: "plain"}))
	assert.Equal(t, "other", message(errors.New("other")))
	assert.True(t, strings.HasPrefix(message(site.ErrNotFound), "no such site"))
}

func TestActorOf(t *testing.T) {
	assert.Equal(t, sitesvc.Actor{}, actorOf(context.Background()))
	assert.Equal(t,
		sitesvc.Actor{Email: "a@example.com", Admin: true, Persona: "analyst", Agent: true},
		actorOf(ctxAs("a@example.com", true, "")))

	cases := []struct {
		name   string
		claims map[string]any
		want   bool
	}{
		{"no claims", nil, false},
		{"the provider said verified", map[string]any{browsersession.ClaimEmailVerified: true}, false},
		{"the provider said not verified", map[string]any{browsersession.ClaimEmailVerified: false}, true},
		{"a claim of another type is not a statement", map[string]any{browsersession.ClaimEmailVerified: "false"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{UserEmail: "a@example.com", UserClaims: tc.claims})
			assert.Equal(t, tc.want, actorOf(ctx).EmailUnverified)
		})
	}
}

func TestGet_OnlyThoseWhoManageSeeWhoHasAccess(t *testing.T) {
	f := newFixture()
	owner := ctxAs("owner@example.com", false, "")
	call(t, f, owner, Input{Command: CmdCreate, Name: siteName})
	call(t, f, owner, Input{Command: CmdGrant, Site: siteName, Email: "mo@example.com", Level: site.LevelManage})
	call(t, f, owner, Input{Command: CmdGrant, Site: siteName, Email: "vi@client.example", Level: site.LevelView})

	assert.NotContains(t, call(t, f, ctxAs("vi@client.example", false, ""), Input{Command: CmdGet, Site: siteName}), "grants", "a viewer does not see who else has access")
	assert.NotContains(t, call(t, f, ctxAs("joe@example.com", false, ""), Input{Command: CmdGet, Site: siteName}), "grants")

	got := call(t, f, ctxAs("mo@example.com", false, ""), Input{Command: CmdGet, Site: siteName})
	assert.Len(t, got["grants"], 2)

	unverified := middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{
		UserEmail: "owner@example.com", UserClaims: map[string]any{browsersession.ClaimEmailVerified: false},
	})
	assert.NotContains(t, call(t, f, unverified, Input{Command: CmdGet, Site: siteName}), "grants", "an unverified email matches no owner")

	f.store.failGrants = errors.New("db down")
	assert.Contains(t, refusal(t, f, owner, Input{Command: CmdGet, Site: siteName}), "listing grants")
}

func TestGet_AnAddedDomainIsAnEnvironmentsAddress(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	call(t, f, admin(), Input{Command: CmdAddDomain, Hostname: testHost, Site: siteName, Environment: "prod"})
	addresses, ok := call(t, f, admin(), Input{Command: CmdGet, Site: siteName})["addresses"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "https://"+testHost, addresses["prod"])
}

// TestGet_AnswersAsThePortalDoes pins #2607 and #2611: get reads the site's
// domains once and answers each environment's address by them, the composed
// addresses apart, says why a two-character site's environments have no pages
// address, and fails on a domain read it cannot make rather than answering
// addresses it did not check.
func TestGet_AnswersAsThePortalDoes(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	call(t, f, admin(), Input{Command: CmdAddDomain, Hostname: testHost, Site: siteName, Environment: "prod"})
	got := call(t, f, admin(), Input{Command: CmdGet, Site: siteName})
	pages, ok := got["pages_addresses"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "https://"+siteName+".pages.example.com", pages["prod"], "prod's pages address is the main address it holds, reported apart from its domain")
	assert.Equal(t, "https://"+siteName+"--dev.pages.example.com", pages[site.EnvDev])
	assert.NotContains(t, got, "address_note", "a site whose addresses answer is told nothing")

	two := stored(f)
	two.Name = "ab"
	got = call(t, f, admin(), Input{Command: CmdGet, Site: "ab"})
	assert.Contains(t, got["address_note"], "an address like ab--prod.pages.example.com")

	f.store.failDomains = errors.New("db down")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdGet, Site: "ab"}), "listing domains")
}

func TestSetEnvironment_InternalViewCanBeTurnedOff(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	on, off := true, false
	call(t, f, admin(), Input{Command: CmdEnvironment, Site: siteName, Environment: site.EnvDev, InternalView: &on})
	assert.True(t, stored(f).Environment(site.EnvDev).InternalView)
	call(t, f, admin(), Input{Command: CmdEnvironment, Site: siteName, Environment: site.EnvDev, InternalView: &off})
	assert.False(t, stored(f).Environment(site.EnvDev).InternalView, "a false is told from unset")
	assert.Equal(t, "the site", stored(f).Description)
}

// set_environment refuses public, naming the domain setting (#2619); it
// places a new environment with before or after (#2617); and main moves the
// main address.
func TestSetEnvironment_PlaceAndMain(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	yes := true
	assert.Equal(t, []string{site.EnvDev, "prod"}, stored(f).Order(), "a new site starts with dev and prod")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdEnvironment, Site: siteName, Environment: "prod", Public: &yes}),
		"public is a setting of a domain, not of an environment")
	call(t, f, admin(), Input{Command: CmdEnvironment, Site: siteName, Environment: "stage"})
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdEnvironment, Site: siteName, Environment: "test"}), "say which environment test goes after: dev or stage")
	call(t, f, admin(), Input{Command: CmdEnvironment, Site: siteName, Environment: "test", After: site.EnvDev})
	assert.Equal(t, []string{site.EnvDev, "test", "stage", "prod"}, stored(f).Order())
	call(t, f, admin(), Input{Command: CmdEnvironment, Site: siteName, Environment: "test", After: "stage", Main: &yes})
	assert.Equal(t, []string{site.EnvDev, "stage", "test", "prod"}, stored(f).Order(), "moved")
	assert.Equal(t, "test", stored(f).MainEnvironment)
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdEnvironment, Site: siteName, Environment: "prod", After: site.EnvDev}), "prod is always last")
	none := ""
	call(t, f, admin(), Input{Command: CmdUpdate, Site: siteName, MainEnvironment: &none})
	assert.Empty(t, stored(f).MainEnvironment, "update with main_environment \"\" gives the main address to none")
}

// add_domain is private unless public is asked for, set_domain changes one
// domain's access, and get answers each domain with its access (#2619).
func TestDomainAccess(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	f.approvals.approved = true
	yes, no := true, false
	call(t, f, admin(), Input{Command: CmdAddDomain, Site: siteName, Environment: "prod", Hostname: "beta.example.org"})
	added := call(t, f, admin(), Input{Command: CmdAddDomain, Site: siteName, Environment: "prod", Hostname: "www.example.org", Public: &yes})
	assert.Equal(t, true, added["public"], "the answer is the domain, with its access")
	assert.Equal(t, "done", added["status"])
	assert.False(t, f.store.domains["beta.example.org"].Public, "added private when public is not asked for")
	assert.True(t, f.store.domains["www.example.org"].Public)

	got := call(t, f, admin(), Input{Command: CmdSetDomain, Hostname: "www.example.org", Public: &no})
	assert.Equal(t, false, got["public"])
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdSetDomain, Hostname: "www.example.org"}), "say public, primary or mode")

	call(t, f, admin(), Input{Command: CmdSetDomain, Hostname: "beta.example.org", Public: &yes})
	view := call(t, f, admin(), Input{Command: CmdGet, Site: siteName})
	domains, _ := view["domains"].([]any)
	require.Len(t, domains, 2)
	for _, d := range domains {
		m, _ := d.(map[string]any)
		assert.Equal(t, m["hostname"] == "beta.example.org", m["public"], m["hostname"])
	}
}

// promote goes one step (#2617): prod takes a release only from the
// environment before it.
func TestPromote_OneStep(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	call(t, f, admin(), Input{Command: CmdEnvironment, Site: siteName, Environment: "stage"})
	letAgentsMove(f, "stage")
	letAgentsMove(f, "prod")
	publishTo(t, f, site.EnvDev)
	assert.Equal(t, "prod takes releases only from stage, the environment before it: promote it from stage",
		refusal(t, f, admin(), Input{Command: CmdPromote, Site: siteName, From: site.EnvDev, To: "prod"}))
	call(t, f, admin(), Input{Command: CmdPromote, Site: siteName, To: "stage"})
	got := call(t, f, admin(), Input{Command: CmdPromote, Site: siteName, From: "stage", To: "prod"})
	assert.Equal(t, "promoted", got["status"])
}

// A persona is shared view of named environments, and revoked by name.
func TestGrant_APersona(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	call(t, f, admin(), Input{Command: CmdEnvironment, Site: siteName, Environment: "prod"})
	got := call(t, f, admin(), Input{Command: CmdGrant, Site: siteName, Persona: "finance-team", Environments: []string{"prod"}})
	assert.Equal(t, "finance-team", got["persona"])
	assert.Equal(t, site.LevelView, got["level"], "a persona is given view")
	assert.Equal(t, []any{"prod"}, got["environments"])
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdGrant, Site: siteName, Persona: "finance-team", Level: site.LevelManage}), "manage is given to a person")
	assert.Equal(t, "finance-team", call(t, f, admin(), Input{Command: CmdRevoke, Site: siteName, Persona: "finance-team"})["revoked"])
}

func TestGrant_ThroughTheTool(t *testing.T) {
	f := newFixture()
	owner := ctxAs("owner@example.com", false, "")
	call(t, f, owner, Input{Command: CmdCreate, Name: siteName})

	assert.Contains(t, refusal(t, f, ctxAs("joe@example.com", false, ""), Input{Command: CmdGrant, Site: siteName, Email: "x@example.com", Level: site.LevelView}), "no such site")
	assert.Contains(t, refusal(t, f, owner, Input{Command: CmdGrant, Site: siteName, Email: "x@example.com", Level: "owner"}), "level:")
	assert.Contains(t, refusal(t, f, owner, Input{Command: CmdRevoke, Site: siteName, Email: "x@example.com"}), site.ErrNoGrant.Error())
}

func TestInsideRun(t *testing.T) {
	assert.False(t, insideRun(context.Background()))
	assert.False(t, insideRun(ctxAs("a@example.com", false, "mcp")))
	assert.True(t, insideRun(ctxAs("a@example.com", false, middleware.SourceScript)))
}

func TestRegister_DoesNothingWithoutAServiceOrServer(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	var none *Tool
	none.Register(server)
	(&Tool{}).Register(server)
	newFixture().tool.Register(nil)
	assert.Empty(t, toolsOf(t, server))
}

func TestRegister_TheToolIsCallableThroughARealClient(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	f := newFixture()
	f.tool.Register(server)
	require.Equal(t, []string{ToolName}, toolsOf(t, server))

	session := connect(t, server)
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: ToolName, Arguments: map[string]any{"command": "list"}})
	require.NoError(t, err)
	require.False(t, res.IsError, text(t, res))
	assert.Contains(t, text(t, res), `"total":0`)
}

func connect(t *testing.T, server *mcp.Server) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, st, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = serverSession.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil)
	session, err := client.Connect(ctx, ct, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func toolsOf(t *testing.T, server *mcp.Server) []string {
	t.Helper()
	listed, err := connect(t, server).ListTools(context.Background(), nil)
	require.NoError(t, err)
	names := make([]string, 0, len(listed.Tools))
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func TestSchema_ListsEveryCommand(t *testing.T) {
	props, ok := schema()["properties"].(map[string]any)
	require.True(t, ok)
	command, ok := props["command"].(map[string]any)
	require.True(t, ok)
	assert.ElementsMatch(t, Commands, command["enum"])
}

func TestReads_NameOnlyCommandsThatExist(t *testing.T) {
	for _, cmd := range reads {
		assert.Contains(t, Commands, cmd)
	}
}

// A caller who could not publish makes the platform fetch nothing (#2559).
func TestCrawl_RefusedFetchesNothing(t *testing.T) {
	f := newFixture()
	f.crawler.result = &sitecrawl.Result{Files: []sitesvc.InputFile{{Path: indexName, Body: []byte("copied")}}}
	created, err := f.tool.Service.Create(context.Background(), sitesvc.Actor{Email: "owner@example.com"}, "guarded", "")
	require.NoError(t, err)
	_, err = f.tool.crawl(context.Background(), sitesvc.Actor{Email: "stranger@example.com"}, Input{Site: created.Name, URL: "https://old.example.org/"})
	require.ErrorIs(t, err, site.ErrNotFound)
	assert.Empty(t, f.crawler.asked.Start, "nothing was fetched")
}

// grantKey is where a grant is kept: by email, or by persona for a persona grant.
func grantKey(email, persona string) string {
	if email != "" {
		return email
	}
	return "persona:" + persona
}

func (*memApprovals) SubmitEnvironment(_ context.Context, _ approval.Actor, in approval.SubmitEnvironment) (*approval.Request, error) {
	return &approval.Request{ID: "apr_env", Status: approval.StatusPending, Purpose: approval.PurposeSitePublic, Target: in.Target}, nil
}

func (a *memApprovals) EnvironmentApproved(context.Context, string, string, string) bool {
	return a.approved
}

// SiteAccess reads the grants map the way the store's statement reads
// site_grants: a manage grant or a view grant naming the environment (or
// none) opens it by email, a view grant to the persona opens it by persona.
func (m *memStore) Reaches(ctx context.Context, email, persona string) (map[string]*site.Reach, error) {
	return sitetest.ReachesOf(ctx, m, email, persona)
}

func (m *memStore) SiteAccess(_ context.Context, siteID, env, email, persona string) (*site.Access, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.sites[siteID]
	if !ok {
		return nil, site.ErrNotFound
	}
	a := &site.Access{OwnerEmail: st.OwnerEmail}
	if e := st.Environment(env); e != nil {
		a.InternalView = e.InternalView
	}
	email = site.NormalizeEmail(email)
	for _, g := range m.grants[siteID] {
		switch {
		case g.Email != "" && g.Email == email && (g.Level == site.LevelManage || g.Opens(env)):
			a.ByEmail = true
		case g.Persona != "" && g.Persona == persona && g.Opens(env):
			a.ByPersona = true
		}
	}
	return a, nil
}

func TestWithNote(t *testing.T) {
	got, ok := withNote(map[string]any{"environment": "dev"}).(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "dev", got["environment"])
	assert.Equal(t, site.AliasNote, got["note"], "an object answer gains the note beside its fields")

	wrapped, ok := withNote([]string{"a"}).(map[string]any)
	require.True(t, ok)
	assert.Equal(t, []string{"a"}, wrapped["result"], "an answer that is not an object is kept whole")
	assert.Equal(t, site.AliasNote, wrapped["note"])

	unmarshalable := make(chan int)
	assert.Equal(t, unmarshalable, withNote(unmarshalable), "an answer that cannot be written is returned as it was")
}

// keep_releases arrives as an integer, a string of digits or "default", on
// set_environment and on add_domain creating an environment (#2602).
func TestSetEnvironment_KeepReleasesInEveryForm(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	for raw, want := range map[string]int{`7`: 7, `"9"`: 9, `0`: 0} {
		call(t, f, admin(), Input{Command: CmdEnvironment, Site: siteName, Environment: site.EnvDev, KeepReleases: json.RawMessage(raw)})
		e := stored(f).Environment(site.EnvDev)
		require.NotNil(t, e.KeepReleases, raw)
		assert.Equal(t, want, *e.KeepReleases, raw)
	}
	call(t, f, admin(), Input{Command: CmdEnvironment, Site: siteName, Environment: site.EnvDev, KeepReleases: json.RawMessage(`"default"`)})
	assert.Nil(t, stored(f).Environment(site.EnvDev).KeepReleases)
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdEnvironment, Site: siteName, Environment: site.EnvDev, KeepReleases: json.RawMessage(`"ten"`)}), "keep_releases")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdAddDomain, Site: siteName, Environment: "qa", Hostname: "qa.client.example", KeepReleases: json.RawMessage(`-2`)}), "keep_releases")

	call(t, f, admin(), Input{Command: CmdAddDomain, Site: siteName, Environment: "qa", Hostname: "qa.client.example", KeepReleases: json.RawMessage(`3`)})
	qa := stored(f).Environment("qa")
	require.NotNil(t, qa)
	require.NotNil(t, qa.KeepReleases)
	assert.Equal(t, 3, *qa.KeepReleases)
}

// routingFake is the integrations' store with a Site routing script chosen
// and no host answered: every hostname reads pending.
type routingFake struct {
	integration.Bindings
	items map[string]integration.StoredItem
}

func (routingFake) Binding(context.Context, string) (*integration.Binding, error) {
	return &integration.Binding{Operation: integration.OpSiteRouting}, nil
}

func (f routingFake) ItemsByKey(context.Context, string, []string) (map[string]integration.StoredItem, error) {
	return f.items, nil
}

// TestRouting_2659 pins #2659's criteria 1 and 3 on manage_site: with no
// script chosen add_domain and get carry no routing; with one chosen the
// domain just added reads pending, and get and domains carry each status.
func TestRouting_2659(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	added := call(t, f, admin(), Input{Command: CmdAddDomain, Hostname: testHost, Site: siteName, Environment: "prod"})
	assert.NotContains(t, added, "routing")
	got := call(t, f, admin(), Input{Command: CmdGet, Site: siteName})
	assert.NotContains(t, got, "pages_routing")

	f.tool.Routing = &siterouting.Lookup{Service: &integration.Service{Store: routingFake{}}, Addressing: f.tool.Service.Addressing}
	added = call(t, f, admin(), Input{Command: CmdAddDomain, Hostname: "two." + testHost, Site: siteName, Environment: "prod"})
	routing, ok := added["routing"].(map[string]any)
	require.True(t, ok, "%v", added)
	assert.Equal(t, "pending", routing["status"])
	got = call(t, f, admin(), Input{Command: CmdGet, Site: siteName})
	assert.Contains(t, got, "pages_routing")
	domains, _ := got["domains"].([]any)
	require.NotEmpty(t, domains)
	assert.Contains(t, domains[0], "routing")
	all := call(t, f, admin(), Input{Command: CmdDomains})
	list, _ := all["domains"].([]any)
	require.NotEmpty(t, list)
	assert.Contains(t, list[0], "routing")

	// The script says one is not ready yet (#3746): get says since when.
	began := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	f.tool.Routing.Service.Store = routingFake{items: map[string]integration.StoredItem{
		testHost: {Key: testHost, Status: integration.StatusPending, Message: "Waiting for the certificate", PendingSince: &began},
	}}
	got = call(t, f, admin(), Input{Command: CmdGet, Site: siteName})
	domains, _ = got["domains"].([]any)
	var found bool
	for _, d := range domains {
		m, _ := d.(map[string]any)
		routing, _ := m["routing"].(map[string]any)
		if m["hostname"] != testHost {
			assert.NotContains(t, routing, "pending_since")
			continue
		}
		found = true
		assert.Equal(t, map[string]any{"status": "pending", "message": "Waiting for the certificate", "pending_since": "2026-12-01T09:00:00Z", "overdue": true}, routing)
	}
	assert.True(t, found)
}

// TestDomainRole pins #2687 through manage_site: primary and mode on
// add_domain and set_domain, get showing each domain's mode, and
// remove_domain of a primary having its redirects serve.
func TestDomainRole(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	f.approvals.approved = true
	yes := true
	added := call(t, f, admin(), Input{Command: CmdAddDomain, Site: siteName, Environment: "prod", Hostname: "example.org", Primary: &yes})
	assert.Equal(t, true, added["primary"])
	added = call(t, f, admin(), Input{Command: CmdAddDomain, Site: siteName, Environment: "prod", Hostname: "www.example.org", Mode: "redirect"})
	assert.Equal(t, "redirect", added["mode"])

	got := call(t, f, admin(), Input{Command: CmdSetDomain, Hostname: "www.example.org", Primary: &yes})
	assert.Equal(t, true, got["primary"])
	assert.Equal(t, "serve", got["mode"])
	got = call(t, f, admin(), Input{Command: CmdSetDomain, Hostname: "example.org", Mode: "redirect", Public: &yes})
	assert.Equal(t, "redirect", got["mode"])
	assert.Equal(t, true, got["public"])

	view := call(t, f, admin(), Input{Command: CmdGet, Site: siteName})
	domains, _ := view["domains"].([]any)
	modes := map[string]any{}
	for _, d := range domains {
		m, _ := d.(map[string]any)
		host, _ := m["hostname"].(string)
		modes[host] = m["mode"]
	}
	assert.Equal(t, map[string]any{"example.org": "redirect", "www.example.org": "serve"}, modes)
}

// TestSetEnvironment_Access is #2878: set_environment access names who signs
// in; an environment of no application is refused naming what to do.
func TestSetEnvironment_Access(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdEnvironment, Site: siteName, Environment: "prod", Access: "application"}),
		"is not a part of an application")
	call(t, f, admin(), Input{Command: CmdEnvironment, Site: siteName, Environment: "prod", Access: "platform"})
	assert.True(t, settingsGiven(Input{Access: "platform"}))
	assert.Nil(t, optional(""))
	assert.Equal(t, "x", *optional("x"))
}

// #3045: an agent reads which DNS record a domain needs with the domain it
// adds, and before one is added where its caller manages the site; a viewer
// never reads it, and with none saved the field is absent.
func TestDNSInstructions(t *testing.T) {
	const field, text = "dns_instructions", "a CNAME to edge.example.net"
	f := newFixture()
	owner := ctxAs("owner@example.com", false, "")
	call(t, f, owner, Input{Command: CmdCreate, Name: siteName})
	call(t, f, owner, Input{Command: CmdGrant, Site: siteName, Email: "vi@client.example", Level: site.LevelView})
	assert.NotContains(t, call(t, f, owner, Input{Command: CmdGet, Site: siteName}), field)
	assert.NotContains(t, call(t, f, owner, Input{Command: CmdAddDomain, Hostname: "a.client.example", Site: siteName, Environment: "prod"}), field)

	f.tool.Service.Config.DNSInstructions = text
	assert.Equal(t, text, call(t, f, owner, Input{Command: CmdGet, Site: siteName})[field])
	assert.Equal(t, text, call(t, f, owner, Input{Command: CmdAddDomain, Hostname: "b.client.example", Site: siteName, Environment: "prod"})[field])
	assert.Equal(t, text, call(t, f, admin(), Input{Command: CmdAddDomain, Hostname: "c.client.example", Application: "shop"})[field])
	assert.NotContains(t, call(t, f, ctxAs("vi@client.example", false, ""), Input{Command: CmdGet, Site: siteName}), field)

	// A public domain the person has allowed is added in two steps; the answer
	// is an added domain's all the same.
	actor := sitesvc.Actor{Email: adminEmail, Admin: true, Agent: true}
	req := sitesvc.DomainRequest{Hostname: "d.client.example", Site: siteName, Environment: "prod", Public: true}
	_, err := siteenv.New(f.tool.Service).AddDomain(context.Background(), actor, req)
	wait, ok := errors.AsType[*siteenv.PersonDecisionError](err)
	require.True(t, ok, "a public domain waits on a person: %v", err)
	actor.Decided, actor.DecidedBy = wait.Move.Key(), site.DecidedByElicitation
	res, err := siteenv.New(f.tool.Service).AddDomain(context.Background(), actor, req)
	require.NoError(t, err)
	assert.True(t, res.Public)
	assert.Equal(t, text, res.Instructions)
}

// #3136: add_domain answers the instructions filled in for the domain it adds,
// and the prompt; get answers both for each domain not served yet.
func TestDNSInstructionsFilledForTheDomain(t *testing.T) {
	f := newFixture()
	owner := ctxAs("owner@example.com", false, "")
	call(t, f, owner, Input{Command: CmdCreate, Name: siteName})
	f.tool.Service.Config.DNSInstructions = "Create an A record named {{name}} in {{zone}}."
	added := call(t, f, owner, Input{Command: CmdAddDomain, Hostname: "shop.client.example", Site: siteName, Environment: "prod"})
	assert.Equal(t, "Create an A record named shop in client.example.", added["dns_instructions"])
	assert.Contains(t, added["dns_prompt"], "the zone client.example")

	got := call(t, f, owner, Input{Command: CmdGet, Site: siteName})
	assert.Equal(t, "Create an A record named the name in your domain.", got["dns_instructions"], "no domain: plain words")
	per, ok := got["domain_dns"].(map[string]any)
	require.True(t, ok, "%v", got["domain_dns"])
	shop, ok := per["shop.client.example"].(map[string]any)
	require.True(t, ok, "%v", per)
	assert.Equal(t, "Create an A record named shop in client.example.", shop["dns_instructions"])
}

// Every session that lists its tools reads the description, so it is held to
// 10 KiB (#3082): a new command's text takes the place of some that was there.
func TestTheDescriptionIsWithinItsLimit(t *testing.T) {
	assert.LessOrEqual(t, len(description), 10<<10)
}
