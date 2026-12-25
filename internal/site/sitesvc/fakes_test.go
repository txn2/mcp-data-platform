package sitesvc

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// memStore is a site.Store in memory. It holds the two rules a service reads
// back by identity: a release number is taken once, and Point compares the
// release the move was decided against. Jobs run on their own goroutine, so
// every method locks; a test reads the maps directly only when none is running.
// refusedAs is how someone who may not make a change is refused: as if there
// were no such site, unless they can open some of it.
func refusedAs(a Actor) error {
	if !a.EmailUnverified && (a.Email == viewer.Email || a.Email == manager.Email) {
		return site.ErrNotAllowed
	}
	return site.ErrNotFound
}

type memStore struct {
	routes      map[string]*site.Route
	mu          sync.Mutex
	sites       map[string]*site.Site
	releases    map[string][]site.Release
	deployments map[string][]site.Deployment
	domains     map[string]*site.Domain
	grants      map[string]map[string]site.Grant
	jobs        map[string]*site.Job
	reports     []site.JobProgress
	finished    chan site.Job
	failPoint   error
	failRecord  error
	failListing error
	failDomains error
	failGrant   error
	failSet     error
	failRemove  error
	failFiles   error
	failFilesOf string // the release Files fails for, "" for any
	failUpdate  error
	failCreate  error
	failDelete  error
	failJob     error
	failReport  error
	failFinish  error
	failDomain  error
	failSetEnv  error
	failAdd     error
	failStop    error
	failList    error
	// served are the renders an environment serves, by "<site>/<env>/<release>".
	served     map[string][]site.File
	failServed error
}

func newMem() *memStore {
	return &memStore{
		sites: map[string]*site.Site{}, releases: map[string][]site.Release{},
		deployments: map[string][]site.Deployment{}, domains: map[string]*site.Domain{},
		grants: map[string]map[string]site.Grant{}, jobs: map[string]*site.Job{},
		finished: make(chan site.Job, 16),
	}
}

func cloneSite(st *site.Site) *site.Site {
	c := *st
	c.Environments = slices.Clone(st.Environments)
	return &c
}

// withDomains is a copy of st with each environment's public domains, as the
// store reads them (#2619).
func (m *memStore) withDomains(st *site.Site) *site.Site {
	c := cloneSite(st)
	for i := range c.Environments {
		c.Environments[i].PublicDomains = []string{}
		for _, d := range m.domains {
			if d.SiteID == c.ID && d.Environment == c.Environments[i].Name && d.Public {
				c.Environments[i].PublicDomains = append(c.Environments[i].PublicDomains, d.Hostname)
			}
		}
		slices.Sort(c.Environments[i].PublicDomains)
	}
	return c
}

func (m *memStore) Create(_ context.Context, st *site.Site) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failCreate != nil {
		return m.failCreate
	}
	for _, x := range m.sites {
		if x.Name == st.Name {
			return site.ErrNameTaken
		}
	}
	m.sites[st.ID] = cloneSite(st)
	return nil
}

func (m *memStore) Get(_ context.Context, id string) (*site.Site, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.sites[id]
	if !ok {
		return nil, site.ErrNotFound
	}
	return m.withDomains(st), nil
}

func (m *memStore) GetByName(_ context.Context, name string) (*site.Site, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, st := range m.sites {
		if st.Name == name {
			return m.withDomains(st), nil
		}
	}
	return nil, site.ErrNotFound
}

func (m *memStore) List(context.Context) ([]site.Site, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failList != nil {
		return nil, m.failList
	}
	out := make([]site.Site, 0, len(m.sites))
	for _, st := range m.sites {
		out = append(out, *m.withDomains(st))
	}
	return out, nil
}

func (m *memStore) Update(_ context.Context, st *site.Site) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failUpdate != nil {
		return m.failUpdate
	}
	x, ok := m.sites[st.ID]
	if !ok {
		return site.ErrNotFound
	}
	x.Description, x.OwnerEmail = st.Description, st.OwnerEmail
	return nil
}

func (m *memStore) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failDelete != nil {
		return m.failDelete
	}
	if _, ok := m.sites[id]; !ok {
		return site.ErrNotFound
	}
	delete(m.sites, id)
	return nil
}

func (m *memStore) SetEnvironment(_ context.Context, siteID, name string, set site.EnvironmentSettings, actor string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failSetEnv != nil {
		return m.failSetEnv
	}
	st := m.sites[siteID]
	if st.Environment(name) == nil || set.Place != nil {
		if err := m.place(st, name, set.Place); err != nil {
			return err
		}
	}
	e := st.Environment(name)
	if set.RequiresApproval != nil {
		e.RequiresApproval = *set.RequiresApproval
	}
	if set.SharedCacheSeconds != nil {
		e.SharedCacheSeconds = *set.SharedCacheSeconds
	}
	if set.InternalView != nil {
		e.InternalView = *set.InternalView
	}
	if set.WhoMayRelease != nil {
		e.WhoMayRelease = *set.WhoMayRelease
	}
	if set.Access != nil {
		e.Access = *set.Access
	}
	switch {
	case set.KeepDefault:
		e.KeepReleases, e.KeepDefault = nil, true
	case set.Keep != nil:
		n := *set.Keep
		e.KeepReleases, e.Keep, e.KeepDefault = &n, n, false
	}
	e.UpdatedBy = actor
	return nil
}

// place puts name at p in st's order, as the store does under the site's
// lock (#2617).
func (*memStore) place(st *site.Site, name string, p *site.Place) error {
	order, err := site.Placed(st.Order(), name, p)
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

// RouteEnv answers the routes a test names in routes, by "<site>/<env>".
func (m *memStore) RouteEnv(_ context.Context, siteName, env string) (*site.Route, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.routes[siteName+"/"+env]; ok {
		return r, nil
	}
	return nil, site.ErrNoDomain
}

func (m *memStore) RecordRelease(_ context.Context, r *site.Release, move *site.Pointer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failRecord != nil {
		return m.failRecord
	}
	r.Number = len(m.releases[r.SiteID]) + 1
	if move != nil {
		move.To = r.Number
		if err := m.pointLocked(*move); err != nil {
			return err // as the transaction would, leaving no release
		}
	}
	m.releases[r.SiteID] = append([]site.Release{*r}, m.releases[r.SiteID]...)
	return nil
}

func (m *memStore) Release(_ context.Context, siteID string, number int) (*site.Release, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.releases[siteID] {
		if r.Number == number {
			c := r
			return &c, nil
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
	if m.failListing != nil {
		return nil, m.failListing
	}
	return m.releases[siteID], nil
}

func (m *memStore) Files(_ context.Context, releaseID string) ([]site.File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failFiles != nil && (m.failFilesOf == "" || m.failFilesOf == releaseID) {
		return nil, m.failFiles
	}
	return m.resolveTree(releaseID, site.TreeOutput), nil
}

func (m *memStore) Tree(_ context.Context, releaseID, tree string) ([]site.File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failFiles != nil && (m.failFilesOf == "" || m.failFilesOf == releaseID) {
		return nil, m.failFiles
	}
	return m.resolveTree(releaseID, tree), nil
}

func (m *memStore) ServedRender(_ context.Context, siteID, environment string, release int) ([]site.File, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failServed != nil {
		return nil, false, m.failServed
	}
	files, ok := m.served[fmt.Sprintf("%s/%s/%d", siteID, environment, release)]
	return files, ok, nil
}

// resolveTree walks a release's chain for one tree, as the store's query does.
func (m *memStore) resolveTree(releaseID, tree string) []site.File {
	byID := map[string]site.Release{}
	for _, releases := range m.releases {
		for _, r := range releases {
			byID[r.ID] = r
		}
	}
	seen, out := map[string]bool{}, []site.File{}
	for r, ok := byID[releaseID]; ok; r, ok = byID[r.ManifestParent] {
		files, gone := treeOfRelease(r, tree)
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
	return out
}

func treeOfRelease(r site.Release, tree string) (files []site.File, gone []string) {
	switch tree {
	case site.TreeSource:
		return r.SourceFiles, r.SourceRemoved
	case site.TreeRender:
		if r.RenderIndex != nil {
			return []site.File{*r.RenderIndex}, nil
		}
		return nil, nil
	}
	return r.Files, r.Removed
}

func (m *memStore) StoredFiles(_ context.Context, siteID string) ([]site.File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failFiles != nil {
		return nil, m.failFiles
	}
	seen, out := map[string]bool{}, []site.File{}
	for _, r := range m.releases[siteID] {
		files := append(append([]site.File{}, r.Files...), r.SourceFiles...)
		if r.RenderIndex != nil {
			files = append(files, *r.RenderIndex)
		}
		for _, f := range files {
			if id := f.StoredIn + "/" + f.SHA256; !seen[id] {
				seen[id] = true
				out = append(out, f)
			}
		}
	}
	return out, nil
}

func (m *memStore) Point(_ context.Context, p site.Pointer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pointLocked(p)
}

func (m *memStore) pointLocked(p site.Pointer) error {
	if m.failPoint != nil {
		return m.failPoint
	}
	st, ok := m.sites[p.SiteID]
	if !ok {
		return site.ErrNotFound
	}
	env := st.Environment(p.Environment)
	if env == nil {
		return site.ErrNoEnvironment
	}
	if env.Release != p.After {
		return site.ErrStale
	}
	env.Release, env.UpdatedBy = p.To, p.Actor
	m.deployments[p.SiteID] = append([]site.Deployment{{
		Environment: p.Environment, Action: p.Action, From: p.After, To: p.To, Actor: p.Actor, DecidedBy: p.DecidedBy,
	}}, m.deployments[p.SiteID]...)
	return nil
}

func (m *memStore) SetStatus(_ context.Context, siteID, name string, s site.EnvironmentStatus, actor string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.sites[siteID]
	if !ok {
		return site.ErrNotFound
	}
	env := st.Environment(name)
	if env == nil {
		return site.ErrNoEnvironment
	}
	now := time.Now()
	env.Status, env.StatusMessage, env.BackAt, env.RedirectTo, env.RedirectKeepPath = s.Status, s.Message, s.BackAt, s.RedirectTo, s.KeepPath
	env.StatusChangedBy, env.StatusChangedAt = actor, &now
	detail := s.Message
	if s.Status == site.StatusRedirect {
		detail = s.RedirectTo
	}
	m.deployments[siteID] = append([]site.Deployment{{
		Environment: name, Action: s.Status, From: env.Release, To: env.Release, Actor: actor, Detail: detail,
	}}, m.deployments[siteID]...)
	return nil
}

func (m *memStore) RenameEnvironment(_ context.Context, siteID, from, to, actor string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.sites[siteID]
	if !ok {
		return site.ErrNotFound
	}
	if st.Environment(to) != nil {
		return &site.InUseError{Msg: "in use"}
	}
	env := st.Environment(from)
	if env == nil {
		return site.ErrNoEnvironment
	}
	env.Name, env.UpdatedBy = to, actor
	if st.MainEnvironment == from {
		st.MainEnvironment = to
	}
	for _, d := range m.domains {
		if d.SiteID == siteID && d.Environment == from {
			d.Environment = to
		}
	}
	for i, d := range m.deployments[siteID] {
		if d.Environment == from && !d.Removed {
			m.deployments[siteID][i].Environment = to
		}
	}
	for k, g := range m.grants[siteID] {
		for i, e := range g.Environments {
			if e == from {
				g.Environments[i] = to
			}
		}
		m.grants[siteID][k] = g
	}
	return nil
}

func (m *memStore) RemoveEnvironment(_ context.Context, siteID, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.sites[siteID]
	if !ok {
		return site.ErrNotFound
	}
	if st.MainEnvironment == name {
		return &site.InUseError{Msg: "holds the main address"}
	}
	for _, d := range m.domains {
		if d.SiteID == siteID && d.Environment == name {
			return &site.InUseError{Msg: "has a domain"}
		}
	}
	i := slices.IndexFunc(st.Environments, func(e site.Environment) bool { return e.Name == name })
	if i < 0 {
		return site.ErrNoEnvironment
	}
	st.Environments = slices.Delete(st.Environments, i, i+1)
	for k, g := range m.grants[siteID] {
		if len(g.Environments) == 1 && g.Environments[0] == name {
			delete(m.grants[siteID], k)
			continue
		}
		g.Environments = slices.DeleteFunc(g.Environments, func(e string) bool { return e == name })
		m.grants[siteID][k] = g
	}
	for j, d := range m.deployments[siteID] {
		if d.Environment == name {
			m.deployments[siteID][j].Removed = true
		}
	}
	return nil
}

func (m *memStore) Deployments(_ context.Context, siteID, environment string, _ int) ([]site.Deployment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failListing != nil {
		return nil, m.failListing
	}
	out := []site.Deployment{}
	for _, d := range m.deployments[siteID] {
		if environment == "" || (d.Environment == environment && !d.Removed) {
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
	if m.failAdd != nil {
		return m.failAdd
	}
	if _, ok := m.domains[d.Hostname]; ok {
		return site.ErrDomainTaken
	}
	c := *d
	m.domains[d.Hostname] = &c
	return nil
}

func (m *memStore) Domain(_ context.Context, hostname string) (*site.Domain, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failDomain != nil {
		return nil, m.failDomain
	}
	d, ok := m.domains[hostname]
	if !ok {
		return nil, site.ErrNoDomain
	}
	c := *d
	return &c, nil
}

func (m *memStore) Domains(context.Context) ([]site.Domain, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failDomains != nil {
		return nil, m.failDomains
	}
	out := []site.Domain{}
	for _, d := range m.domains {
		out = append(out, *d)
	}
	slices.SortFunc(out, func(a, b site.Domain) int { return strings.Compare(a.Hostname, b.Hostname) })
	return out, nil
}

func (m *memStore) RemoveDomain(_ context.Context, hostname string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.domains[hostname]; !ok {
		return site.ErrNoDomain
	}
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
	slices.SortFunc(out, func(a, b site.Domain) int { return strings.Compare(a.Hostname, b.Hostname) })
	return out, nil
}

func (m *memStore) Grants(_ context.Context, siteID string) ([]site.Grant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failGrant != nil {
		return nil, m.failGrant
	}
	out := []site.Grant{}
	for _, g := range m.grants[siteID] {
		out = append(out, g)
	}
	slices.SortFunc(out, func(a, b site.Grant) int { return strings.Compare(a.Email, b.Email) })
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
	if m.failGrant != nil {
		return "", m.failGrant
	}
	return m.grants[siteID][email].Level, nil
}

func (m *memStore) SetGrant(_ context.Context, siteID string, g *site.Grant) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failSet != nil {
		return m.failSet
	}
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
	if m.failRemove != nil {
		return m.failRemove
	}
	delete(m.grants[siteID], grantKey(email, persona))
	return nil
}

func (m *memStore) CreateJob(_ context.Context, j *site.Job) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failJob != nil {
		return m.failJob
	}
	j.Status, j.UpdatedAt = site.JobRunning, time.Now()
	c := *j
	m.jobs[j.ID] = &c
	return nil
}

func (m *memStore) Job(_ context.Context, id string) (*site.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failJob != nil {
		return nil, m.failJob
	}
	j, ok := m.jobs[id]
	if !ok {
		return nil, site.ErrNoJob
	}
	c := *j
	return &c, nil
}

func (m *memStore) ActiveJobs(_ context.Context, siteID string) ([]site.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failJob != nil {
		return nil, m.failJob
	}
	out := []site.Job{}
	for _, j := range m.jobs {
		if j.SiteID == siteID && j.Status == site.JobRunning {
			out = append(out, *j)
		}
	}
	slices.SortFunc(out, func(a, b site.Job) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

func (m *memStore) ReportJob(_ context.Context, id string, p site.JobProgress) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failReport != nil {
		return false, m.failReport
	}
	m.reports = append(m.reports, p)
	j := m.jobs[id]
	j.Phase, j.Done, j.Total = p.Phase, p.Done, p.Total
	return j.Status == site.JobStopped, nil
}

func (m *memStore) FinishJob(_ context.Context, id string, r site.JobResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[id]
	j.Status, j.Release, j.Pages, j.Redirects, j.Skipped, j.Error = r.Status, r.Release, r.Pages, r.Redirects, r.Skipped, r.Error
	m.finished <- *j
	return m.failFinish
}

func (m *memStore) StopJob(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failStop != nil {
		return m.failStop
	}
	m.jobs[id].Status = site.JobStopped
	return nil
}

// memObjects is the bucket. Uploads run concurrently, so it locks.
type memObjects struct {
	mu         sync.Mutex
	put        map[string][]byte
	fail       string // a key suffix whose put fails
	failPut    error
	failDelete error
}

func newObjects() *memObjects { return &memObjects{put: map[string][]byte{}} }

func (o *memObjects) DeleteObject(_ context.Context, bucket, key string) error {
	if o.failDelete != nil {
		return o.failDelete
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.put, bucket+"/"+key)
	return nil
}

func (o *memObjects) PutObject(_ context.Context, bucket, key string, data []byte, _ string) error {
	if o.failPut != nil {
		return o.failPut
	}
	if o.fail != "" && strings.HasSuffix(key, o.fail) {
		return errors.New("the bucket refused it")
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.put[bucket+"/"+key] = data
	return nil
}

func (o *memObjects) GetObject(_ context.Context, bucket, key string) (data []byte, contentType string, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	body, ok := o.put[bucket+"/"+key]
	if !ok {
		return nil, "", errors.New("no such object")
	}
	return slices.Clone(body), "", nil
}

func (o *memObjects) keys() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]string, 0, len(o.put))
	for k := range o.put {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func (o *memObjects) has(key string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	_, ok := o.put[key]
	return ok
}

// fakeApprovals records what a promotion asked of the queue.
type fakeApprovals struct {
	approved    bool
	asked       [][3]string // release, target, digest
	submitted   []approval.SubmitRelease
	selfRecords []approval.SubmitRelease
	actors      []approval.Actor
	failSubmit  error
	failSelf    error
	// envApproved, envAsked and envSubmitted are making an environment public.
	envApproved  bool
	envAsked     [][3]string
	envSubmitted []approval.SubmitEnvironment
	// settled are the releases served without a request (#2873).
	settled []approval.SubmitRelease
}

func (f *fakeApprovals) SettleRelease(_ context.Context, _ string, in approval.SubmitRelease) {
	f.settled = append(f.settled, in)
}

func (f *fakeApprovals) SubmitRelease(_ context.Context, actor approval.Actor, in approval.SubmitRelease) (*approval.Request, error) {
	if f.failSubmit != nil {
		return nil, f.failSubmit
	}
	f.submitted, f.actors = append(f.submitted, in), append(f.actors, actor)
	return &approval.Request{ID: "apr_1", Status: approval.StatusPending, Target: in.Target}, nil
}

func (f *fakeApprovals) ReleaseApproved(_ context.Context, releaseID, target, digest string) bool {
	f.asked = append(f.asked, [3]string{releaseID, target, digest})
	return f.approved
}

func (f *fakeApprovals) RecordReleaseSelfApproval(_ context.Context, actor approval.Actor, in approval.SubmitRelease) error {
	if f.failSelf != nil {
		return f.failSelf
	}
	f.selfRecords, f.actors = append(f.selfRecords, in), append(f.actors, actor)
	return nil
}

func (f *fakeApprovals) SubmitEnvironment(_ context.Context, actor approval.Actor, in approval.SubmitEnvironment) (*approval.Request, error) {
	if f.failSubmit != nil {
		return nil, f.failSubmit
	}
	f.envSubmitted, f.actors = append(f.envSubmitted, in), append(f.actors, actor)
	return &approval.Request{ID: "apr_env", Status: approval.StatusPending, Purpose: approval.PurposeSitePublic, Target: in.Target}, nil
}

func (f *fakeApprovals) EnvironmentApproved(_ context.Context, siteID, target, stamp string) bool {
	f.envAsked = append(f.envAsked, [3]string{siteID, target, stamp})
	return f.envApproved
}

type fakeApps map[string]*application.Application

func (f fakeApps) GetByName(_ context.Context, name string) (*application.Application, error) {
	if a, ok := f[name]; ok {
		return a, nil
	}
	return nil, application.ErrNotFound
}

// grantKey is where a grant is kept: by email, or by persona for a persona grant.
func grantKey(email, persona string) string {
	if email != "" {
		return email
	}
	return "persona:" + persona
}

// SiteAccess reads the grants map the way the store's statement reads
// site_grants: a manage grant or a view grant naming the environment (or
// none) opens it by email, a view grant to the persona opens it by persona.
func (m *memStore) Reaches(ctx context.Context, email, persona string) (map[string]*site.Reach, error) {
	all, err := m.List(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]*site.Reach{}
	for _, st := range all {
		r := &site.Reach{Access: map[string]*site.Access{}}
		if r.Level, err = m.HeldLevel(ctx, st.ID, email); err != nil {
			return nil, err
		}
		for _, e := range st.Environments {
			if r.Access[e.Name], err = m.SiteAccess(ctx, st.ID, e.Name, email, persona); err != nil {
				return nil, err
			}
		}
		out[st.ID] = r
	}
	return out, nil
}

func (m *memStore) SiteAccess(_ context.Context, siteID, env, email, persona string) (*site.Access, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failGrant != nil {
		return nil, m.failGrant
	}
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
