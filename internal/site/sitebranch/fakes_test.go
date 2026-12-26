package sitebranch

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

var errDown = errors.New("the database is down")

// mem is both stores a Service reads, in memory, holding the rules the
// PostgreSQL store enforces: numbers are taken in order, a move is decided
// against the release served, and an ended branch takes no release. The
// embedded interface is nil: a method no test needs panics if called.
type mem struct {
	site.Store
	mu       sync.Mutex
	sites    map[string]*site.Site
	releases map[string][]*site.Release
	gone     map[string][]string
	chosen   map[string]map[string]string
	media    map[string][]site.Mount
	// own is each environment's own folders, by site/environment, and shared
	// and domains what a site has that is not copied (#3256).
	own     map[string][]site.Mount
	shared  []site.Grant
	domains []site.Domain
	grants  map[string]string
	renders map[string][]site.File
	// failOn names a method that fails with err.
	failOn string
	err    error
}

func (m *mem) fails(method string) error {
	if m.failOn == method {
		return m.err
	}
	return nil
}

func (m *mem) view(st *site.Site) *site.Site {
	out := *st
	out.Environments = slices.Clone(st.Environments)
	if mounts := m.media[st.ID]; mounts != nil {
		out.Media = mounts
	}
	for i, e := range out.Environments {
		if own := m.own[st.ID+"/"+e.Name]; own != nil {
			out.Environments[i].Media = own
		}
	}
	if st.Branch != nil {
		if m.sites[st.Branch.OriginalID] == nil {
			out.Branch = nil
			return &out
		}
		b := *st.Branch
		out.Branch = &b
	}
	return &out
}

func (m *mem) Create(_ context.Context, s *site.Site) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, st := range m.sites {
		if st.Name == s.Name {
			return site.ErrNameTaken
		}
	}
	cp := *s
	m.sites[s.ID] = &cp
	return nil
}

func (m *mem) Get(_ context.Context, id string) (*site.Site, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if st := m.sites[id]; st != nil {
		return m.view(st), nil
	}
	return nil, site.ErrNotFound
}

func (m *mem) GetByName(_ context.Context, name string) (*site.Site, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, st := range m.sites {
		if st.Name == name {
			return m.view(st), nil
		}
	}
	return nil, site.ErrNotFound
}

func (*mem) Update(context.Context, *site.Site) error { return nil }

func (m *mem) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sites, id)
	return nil
}

func (m *mem) RecordRelease(_ context.Context, r *site.Release, move *site.Pointer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fails("RecordRelease"); err != nil {
		return err
	}
	return m.record(r, move)
}

func (m *mem) record(r *site.Release, move *site.Pointer) error {
	st := m.sites[r.SiteID]
	if err := st.Branch.ReadOnly(); err != nil {
		return err
	}
	next := len(m.releases[r.SiteID]) + 1
	if r.Number != 0 && r.Number != next {
		return site.ErrStale
	}
	r.Number = next
	if move != nil {
		env := st.Environment(move.Environment)
		if env.Release != move.After {
			return site.ErrStale
		}
		env.Release = next
	}
	cp := *r
	if r.Base != 0 {
		// An overlay is recorded as what it changed; reads resolve it.
		base := m.releases[r.SiteID][r.Base-1]
		cp.Files = overlay(base.Files, r.Files, r.Removed)
	}
	m.releases[r.SiteID] = append(m.releases[r.SiteID], &cp)
	return nil
}

func overlay(base, own []site.File, removed []string) []site.File {
	byPath := map[string]site.File{}
	for _, f := range slices.Concat(base, own) {
		byPath[f.Path] = f
	}
	for _, p := range removed {
		delete(byPath, p)
	}
	return slices.SortedFunc(maps.Values(byPath), func(a, b site.File) int { return strings.Compare(a.Path, b.Path) })
}

func (m *mem) Release(_ context.Context, siteID string, n int) (*site.Release, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fails("Release"); err != nil {
		return nil, err
	}
	if n < 1 || n > len(m.releases[siteID]) {
		return nil, site.ErrNoRelease
	}
	cp := *m.releases[siteID][n-1]
	return &cp, nil
}

func (m *mem) Releases(_ context.Context, siteID string) ([]site.Release, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []site.Release{}
	for _, r := range slices.Backward(m.releases[siteID]) {
		out = append(out, *r)
	}
	return out, m.fails("Releases")
}

func (m *mem) Files(ctx context.Context, id string) ([]site.File, error) {
	return m.Tree(ctx, id, site.TreeOutput)
}

func (m *mem) Tree(_ context.Context, id, tree string) ([]site.File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fails("Tree:" + tree); err != nil {
		return nil, err
	}
	for _, rels := range m.releases {
		for _, r := range rels {
			switch {
			case r.ID != id:
			case tree == site.TreeSource:
				return slices.Clone(r.SourceFiles), nil
			case tree == site.TreeRender && r.RenderIndex == nil:
				return []site.File{}, nil
			case tree == site.TreeRender:
				return []site.File{*r.RenderIndex}, nil
			default:
				return slices.Clone(r.Files), nil
			}
		}
	}
	return nil, site.ErrNoRelease
}

func (m *mem) ServedRender(_ context.Context, siteID, env string, _ int) ([]site.File, bool, error) {
	files, ok := m.renders[siteID+"/"+env]
	return files, ok, m.fails("ServedRender")
}

func (m *mem) SiteDomains(context.Context, string) ([]site.Domain, error) {
	return m.domains, m.fails("SiteDomains")
}

func (m *mem) Grants(context.Context, string) ([]site.Grant, error) {
	return m.shared, m.fails("Grants")
}

func (m *mem) SetEnvironment(_ context.Context, siteID, name string, set site.EnvironmentSettings, _ string) error {
	if err := m.fails("SetEnvironment"); err != nil {
		return err
	}
	st := m.sites[siteID]
	order, err := site.Placed(st.Order(), name, set.Place)
	if err != nil {
		return err
	}
	envs := make([]site.Environment, 0, len(order))
	for _, n := range order {
		if e := st.Environment(n); e != nil {
			envs = append(envs, *e)
			continue
		}
		envs = append(envs, site.Environment{Name: n})
	}
	st.Environments = envs
	return nil
}

func (m *mem) StoredFiles(_ context.Context, siteID string) ([]site.File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]site.File, 0, len(m.releases[siteID]))
	for _, r := range m.releases[siteID] {
		out = append(out, slices.Concat(r.Files, r.SourceFiles)...)
	}
	return out, m.fails("StoredFiles")
}

func (m *mem) HeldLevel(_ context.Context, siteID, email string) (string, error) {
	return m.grants[siteID+"/"+email], m.fails("HeldLevel")
}

func (m *mem) SiteAccess(_ context.Context, siteID, _, email, _ string) (*site.Access, error) {
	return &site.Access{OwnerEmail: m.sites[siteID].OwnerEmail, ByEmail: m.grants[siteID+"/"+email] != ""}, m.fails("SiteAccess")
}

func (m *mem) StartBranch(_ context.Context, siteID string, b *site.Branch) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fails("StartBranch"); err != nil {
		return err
	}
	b.Status, b.CreatedAt = site.BranchOpen, time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)
	cp := *b
	m.sites[siteID].Branch = &cp
	return nil
}

func (m *mem) Branches(_ context.Context, originalID string) ([]site.BranchSummary, error) {
	out := []site.BranchSummary{}
	for _, st := range m.sites {
		if st.Branch != nil && st.Branch.OriginalID == originalID {
			out = append(out, site.BranchSummary{Branch: *st.Branch, Name: st.Name, OwnerEmail: st.OwnerEmail})
		}
	}
	return out, m.fails("Branches")
}

func (m *mem) end(siteID, status string) error {
	b := m.sites[siteID].Branch
	if err := b.ReadOnly(); err != nil {
		return err
	}
	b.Status = status
	return nil
}

func (m *mem) CloseBranch(_ context.Context, siteID, _ string) error {
	if err := m.fails("CloseBranch"); err != nil {
		return err
	}
	return m.end(siteID, site.BranchClosed)
}

func (m *mem) ReleaseBranch(_ context.Context, siteID string, released int, r *site.Release, move *site.Pointer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.fails("ReleaseBranch"); err != nil {
		return err
	}
	if err := m.sites[siteID].Branch.ReadOnly(); err != nil {
		return err
	}
	if err := m.record(r, move); err != nil {
		return err
	}
	b := m.sites[siteID].Branch
	b.Released, b.OriginalRelease = released, r.Number
	return m.end(siteID, site.BranchReleased)
}

func (m *mem) LeftGone(_ context.Context, siteID string) ([]string, error) {
	return m.gone[siteID], m.fails("LeftGone")
}

func (m *mem) SetLeftGone(_ context.Context, siteID, page string, gone bool) error {
	m.gone[siteID] = slices.DeleteFunc(m.gone[siteID], func(p string) bool { return p == page })
	if gone {
		m.gone[siteID] = append(m.gone[siteID], page)
	}
	return nil
}

func (m *mem) ChosenRedirects(_ context.Context, siteID string) (map[string]string, error) {
	return m.chosen[siteID], m.fails("ChosenRedirects")
}

func (m *mem) ChooseRedirects(_ context.Context, siteID string, set map[string]string) (map[string]string, error) {
	if err := m.fails("ChooseRedirects"); err != nil {
		return nil, err
	}
	if m.chosen == nil {
		m.chosen = map[string]map[string]string{}
	}
	if m.chosen[siteID] == nil {
		m.chosen[siteID] = map[string]string{}
	}
	maps.Copy(m.chosen[siteID], set)
	maps.DeleteFunc(m.chosen[siteID], func(_, to string) bool { return to == "" })
	return m.chosen[siteID], nil
}

func (m *mem) HoldUpload(_ context.Context, siteID string) (*sitestore.Hold, error) {
	return nil, m.fails("HoldUpload:" + siteID)
}

func (m *mem) ServedMedia(_ context.Context, siteID, _ string) ([]site.Mount, error) {
	return m.media[siteID], m.fails("ServedMedia")
}

// SetMedia is sitesvc.MediaStore's write.
func (m *mem) SetMedia(_ context.Context, siteID string, _, mounts []site.Mount, _ string) error {
	m.media[siteID] = mounts
	return nil
}

func (m *mem) SetEnvironmentMedia(_ context.Context, env site.EnvironmentRef, mounts []site.Mount, _ *time.Time, _ string) error {
	if err := m.fails("SetEnvironmentMedia"); err != nil {
		return err
	}
	m.own[env.SiteID+"/"+env.Name] = mounts
	return nil
}

// objects is object storage, counting what was read.
type objects struct {
	mu     sync.Mutex
	kept   map[string][]byte
	putErr error
	getErr error
	delErr error
}

func (o *objects) PutObject(_ context.Context, _, key string, data []byte, _ string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.putErr != nil {
		return o.putErr
	}
	o.kept[key] = slices.Clone(data)
	return nil
}

func (o *objects) GetObject(_ context.Context, _, key string) (data []byte, contentType string, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.getErr != nil {
		return nil, "", o.getErr
	}
	b, ok := o.kept[key]
	if !ok {
		return nil, "", errors.New("no such object " + key)
	}
	return b, "", nil
}

func (o *objects) DeleteObject(_ context.Context, _, key string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.delErr != nil {
		return o.delErr
	}
	delete(o.kept, key)
	return nil
}

// keys are the stored objects of one site.
func (o *objects) keys(siteID string) []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := []string{}
	for _, k := range slices.Sorted(maps.Keys(o.kept)) {
		if strings.Contains(k, siteID) {
			out = append(out, k)
		}
	}
	return out
}

var (
	owner  = sitesvc.Actor{Email: "lee.chen@example.com"}
	viewer = sitesvc.Actor{Email: "vic@example.com"}
	admin  = sitesvc.Actor{Email: "admin@example.com", Admin: true}
)

const original = "marketing-home"

type fixture struct {
	svc   *Service
	store *mem
	objs  *objects
	orig  *site.Site
}

// newFixture is marketing-home, owned by owner, with release 1 in prod and
// dev.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{
		store: &mem{
			sites: map[string]*site.Site{}, releases: map[string][]*site.Release{}, gone: map[string][]string{},
			media: map[string][]site.Mount{}, own: map[string][]site.Mount{}, grants: map[string]string{}, renders: map[string][]site.File{}, err: errDown,
		},
		objs: &objects{kept: map[string][]byte{}},
	}
	f.svc = &Service{Sites: &sitesvc.Service{Store: f.store, Objects: f.objs, Bucket: "sites", PublicScheme: "https"}, Store: f.store}
	st, err := f.svc.Sites.Create(context.Background(), owner, original, "The public site")
	require.NoError(t, err)
	f.orig = st
	f.store.grants[st.ID+"/"+viewer.Email] = site.LevelView
	f.publish(t, original, 0, map[string]string{
		"index.html": "home", "about.html": "about us", "team/index.html": "the team", "site.css": strings.Repeat("body { color: red }\n", 200),
		"_redirects": "/old /about.html 301\n",
	})
	f.promote(1)
	return f
}

// publish puts files over the release dev serves, or base 0's nothing.
func (f *fixture) publish(t *testing.T, name string, base int, files map[string]string, remove ...string) {
	t.Helper()
	in := make([]sitesvc.InputFile, 0, len(files))
	for p, body := range files {
		in = append(in, sitesvc.InputFile{Path: p, Body: []byte(body)})
	}
	_, err := f.svc.Sites.Publish(context.Background(), admin, sitesvc.PublishRequest{Site: name, Base: base, Files: in, Remove: remove})
	require.NoError(t, err)
}

func (f *fixture) promote(n int) { f.store.sites[f.orig.ID].Environment(site.EnvProd).Release = n }

func (f *fixture) start(t *testing.T, from string) *Started {
	t.Helper()
	got, err := f.svc.Start(context.Background(), owner, StartRequest{Original: original, Name: "marketing-2026", From: from})
	require.NoError(t, err)
	return got
}
