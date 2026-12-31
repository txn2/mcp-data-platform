// Package sitetest keeps one deployment's sites in memory, for the tests of
// what reads and changes them. sitestore's own tests hold PostgreSQL to the
// same answers.
package sitetest

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

// Who the tests' site is shared with: jane owns it, mo manages it, vi can view
// prod, joe knows nothing of it and ada administers the platform.
var (
	Jane = sitesvc.Actor{Email: "jane@example.com", Persona: analyst}
	Mo   = sitesvc.Actor{Email: "mo@example.com", Persona: analyst}
	Vi   = sitesvc.Actor{Email: "vi@client.example", Persona: "guest"}
	Joe  = sitesvc.Actor{Email: "joe@example.com", Persona: analyst}
	Ada  = sitesvc.Actor{Email: "ada@example.com", Persona: "admin", Admin: true}
)

// Shop is the tests' site: its id and its name.
const (
	ShopID = "site_shop"
	Shop   = "shop"
	Stage  = "stage"

	// Who may release into an environment.
	anyone = "anyone"
	people = "people"

	// analyst is the persona of those who work on the site.
	analyst = "analyst"
)

// Store is the part of site.Store these tests reach, in memory. Err, when set,
// is what every read answers. GrantList and TeamList are who the shop is shared
// with; no other site here is shared.
type Store struct {
	site.Store
	mu         sync.Mutex
	Sites      map[string]*site.Site
	Rels       map[string][]site.Release
	Trees      map[string][]site.File
	Moves      []site.Deployment
	DomainList []site.Domain
	GrantList  []site.Grant
	TeamList   []teamgrant.Grant
	Jobs       map[string]*site.Job
	Err        error
}

// lock takes the store for one call, and answers what it must fail with.
func (m *Store) lock() (func(), error) {
	m.mu.Lock()
	return m.mu.Unlock, m.Err
}

func clone(st *site.Site) *site.Site {
	c := *st
	c.Environments = slices.Clone(st.Environments)
	c.Media = slices.Clone(st.Media)
	return &c
}

// Create implements site.Store.
func (m *Store) Create(_ context.Context, st *site.Site) error {
	unlock, err := m.lock()
	defer unlock()
	if err != nil {
		return err
	}
	for _, x := range m.Sites {
		if x.Name == st.Name {
			return site.ErrNameTaken
		}
	}
	m.Sites[st.ID] = clone(st)
	return nil
}

// Get implements site.Store.
func (m *Store) Get(_ context.Context, id string) (*site.Site, error) {
	return m.find(func(st *site.Site) bool { return st.ID == id })
}

// GetByName implements site.Store.
func (m *Store) GetByName(_ context.Context, name string) (*site.Site, error) {
	return m.find(func(st *site.Site) bool { return st.Name == name })
}

func (m *Store) find(is func(*site.Site) bool) (*site.Site, error) {
	unlock, err := m.lock()
	defer unlock()
	if err != nil {
		return nil, err
	}
	for _, st := range m.Sites {
		if is(st) {
			return clone(st), nil
		}
	}
	return nil, site.ErrNotFound
}

// List implements site.Store.
func (m *Store) List(context.Context) ([]site.Site, error) {
	unlock, err := m.lock()
	defer unlock()
	ids := slices.Sorted(maps.Keys(m.Sites))
	out := make([]site.Site, 0, len(ids))
	for _, id := range ids {
		out = append(out, *clone(m.Sites[id]))
	}
	return out, err
}

// Update implements site.Store.
func (m *Store) Update(_ context.Context, st *site.Site) error {
	unlock, err := m.lock()
	defer unlock()
	if x := m.Sites[st.ID]; x != nil {
		x.Description, x.OwnerEmail = st.Description, st.OwnerEmail
	}
	return err
}

// SetEnvironment implements site.Store.
func (m *Store) SetEnvironment(_ context.Context, siteID, name string, set site.EnvironmentSettings, actor string) error {
	unlock, err := m.lock()
	defer unlock()
	if err != nil {
		return err
	}
	st := m.Sites[siteID]
	if st.Environment(name) == nil {
		at := max(len(st.Environments)-1, 0)
		st.Environments = slices.Insert(st.Environments, at, site.Environment{Name: name, Status: site.StatusOnline, WhoMayRelease: people})
	}
	e := st.Environment(name)
	put(&e.InternalView, set.InternalView)
	put(&e.WhoMayRelease, set.WhoMayRelease)
	put(&e.RequiresApproval, set.RequiresApproval)
	put(&e.SharedCacheSeconds, set.SharedCacheSeconds)
	if set.Keep != nil {
		e.KeepReleases, e.Keep, e.KeepDefault = set.Keep, *set.Keep, false
	}
	e.UpdatedBy, e.UpdatedAt = actor, time.Now()
	return nil
}

func put[T any](to, from *T) {
	if from != nil {
		*to = *from
	}
}

// SetStatus implements site.Store.
func (m *Store) SetStatus(_ context.Context, siteID, env string, s site.EnvironmentStatus, actor string) error {
	unlock, err := m.lock()
	defer unlock()
	if err != nil {
		return err
	}
	e, now := m.Sites[siteID].Environment(env), time.Now()
	e.Status, e.StatusMessage, e.BackAt, e.RedirectTo, e.RedirectKeepPath = s.Status, s.Message, s.BackAt, s.RedirectTo, s.KeepPath
	e.StatusChangedBy, e.StatusChangedAt = actor, &now
	return nil
}

// SetMedia implements sitesvc.MediaStore.
func (m *Store) SetMedia(_ context.Context, siteID string, had, mounts []site.Mount, _ string) error {
	unlock, err := m.lock()
	defer unlock()
	if err == nil && !slices.EqualFunc(m.Sites[siteID].Media, had, site.Mount.Same) {
		return site.ErrFoldersMoved
	}
	m.Sites[siteID].Media = slices.Clone(mounts)
	return err
}

// SetEnvironmentMedia implements sitesvc.MediaStore.
func (m *Store) SetEnvironmentMedia(_ context.Context, env site.EnvironmentRef, mounts []site.Mount, _ *time.Time, _ string) error {
	unlock, err := m.lock()
	defer unlock()
	m.Sites[env.SiteID].Environment(env.Name).Media = slices.Clone(mounts)
	return err
}

// RecordRelease implements site.Store.
func (m *Store) RecordRelease(ctx context.Context, r *site.Release, move *site.Pointer) error {
	unlock, err := m.lock()
	if err == nil {
		r.Number, r.CreatedAt = len(m.Rels[r.SiteID])+1, time.Now()
		m.Rels[r.SiteID] = append([]site.Release{*r}, m.Rels[r.SiteID]...)
		// A release is stored as its difference from the one it is made from.
		m.Trees[r.ID] = slices.DeleteFunc(slices.Clone(m.Trees[r.ManifestParent]), func(f site.File) bool {
			return slices.Contains(r.Removed, f.Path) || slices.ContainsFunc(r.Files, func(n site.File) bool { return n.Path == f.Path })
		})
		m.Trees[r.ID] = append(m.Trees[r.ID], r.Files...)
		slices.SortFunc(m.Trees[r.ID], func(a, b site.File) int { return cmp.Compare(a.Path, b.Path) })
	}
	unlock()
	if err != nil || move == nil {
		return err
	}
	move.To = r.Number
	return m.Point(ctx, *move)
}

// Release implements site.Store.
func (m *Store) Release(_ context.Context, siteID string, number int) (*site.Release, error) {
	unlock, err := m.lock()
	defer unlock()
	if err != nil {
		return nil, err
	}
	for _, r := range m.Rels[siteID] {
		if r.Number == number {
			return &r, nil
		}
	}
	return nil, site.ErrNoRelease
}

// Releases implements site.Store.
func (m *Store) Releases(_ context.Context, siteID string) ([]site.Release, error) {
	unlock, err := m.lock()
	defer unlock()
	return slices.Clone(m.Rels[siteID]), err
}

// Files implements site.Store.
func (m *Store) Files(_ context.Context, releaseID string) ([]site.File, error) {
	unlock, err := m.lock()
	defer unlock()
	return slices.Clone(m.Trees[releaseID]), err
}

// Tree implements site.Store: no release here is rendered.
func (m *Store) Tree(ctx context.Context, releaseID, _ string) ([]site.File, error) {
	return m.Files(ctx, releaseID)
}

// StoredFiles implements site.Store.
func (m *Store) StoredFiles(context.Context, string) ([]site.File, error) {
	unlock, err := m.lock()
	defer unlock()
	out := []site.File{}
	for _, files := range m.Trees {
		out = append(out, files...)
	}
	return out, err
}

// ServedRender implements site.Store.
func (*Store) ServedRender(context.Context, string, string, int) ([]site.File, bool, error) {
	return nil, false, nil
}

// FindReleases implements site.Store, by note.
func (m *Store) FindReleases(_ context.Context, siteID, text string) ([]int, error) {
	unlock, err := m.lock()
	defer unlock()
	out := []int{}
	for _, r := range m.Rels[siteID] {
		if strings.Contains(strings.ToLower(r.Note), strings.ToLower(text)) {
			out = append(out, r.Number)
		}
	}
	return out, err
}

// KeptBy says that dev keeps every release.
func (m *Store) KeptBy(_ context.Context, siteID string) (map[int][]string, error) {
	unlock, err := m.lock()
	defer unlock()
	out := map[int][]string{}
	for _, r := range m.Rels[siteID] {
		out[r.Number] = []string{site.EnvDev}
	}
	return out, err
}

// Point implements site.Store.
func (m *Store) Point(_ context.Context, p site.Pointer) error {
	unlock, err := m.lock()
	defer unlock()
	if err != nil {
		return err
	}
	e := m.Sites[p.SiteID].Environment(p.Environment)
	if e.Release != p.After {
		return site.ErrStale
	}
	if from := m.Sites[p.SiteID].Environment(p.From); from != nil && p.Looked != 0 && from.Release != p.Looked {
		return site.NotServed(p.Environment, from.Name, p.Looked, site.Release{Number: from.Release})
	}
	m.Moves = append([]site.Deployment{{Environment: p.Environment, Action: p.Action, From: e.Release, To: p.To, Actor: p.Actor, CreatedAt: time.Now()}}, m.Moves...)
	e.Release = p.To
	return nil
}

// Deployments implements site.Store.
func (m *Store) Deployments(_ context.Context, _, env string, _ int) ([]site.Deployment, error) {
	unlock, err := m.lock()
	defer unlock()
	return slices.DeleteFunc(slices.Clone(m.Moves), func(d site.Deployment) bool {
		return env != "" && d.Environment != env
	}), err
}

// AddDomain implements site.Store.
func (m *Store) AddDomain(_ context.Context, d *site.Domain) error {
	unlock, err := m.lock()
	defer unlock()
	if err == nil && m.at(d.Hostname) >= 0 {
		err = site.ErrDomainTaken
	}
	if err == nil {
		m.DomainList = append(m.DomainList, *d)
	}
	return err
}

func (m *Store) at(host string) int {
	return slices.IndexFunc(m.DomainList, func(d site.Domain) bool { return d.Hostname == host })
}

// Domain implements site.Store.
func (m *Store) Domain(_ context.Context, host string) (*site.Domain, error) {
	unlock, err := m.lock()
	defer unlock()
	i := m.at(host)
	if err != nil {
		return nil, err
	}
	if i < 0 {
		return nil, site.ErrNoDomain
	}
	d := m.DomainList[i]
	return &d, nil
}

// Domains implements site.Store.
func (m *Store) Domains(context.Context) ([]site.Domain, error) {
	unlock, err := m.lock()
	defer unlock()
	return slices.Clone(m.DomainList), err
}

// SiteDomains implements site.Store.
func (m *Store) SiteDomains(ctx context.Context, siteID string) ([]site.Domain, error) {
	all, err := m.Domains(ctx)
	return slices.DeleteFunc(all, func(d site.Domain) bool { return d.SiteID != siteID }), err
}

// SwapDomains puts a site's domains from had to want.
func (m *Store) SwapDomains(ctx context.Context, siteID string, had, want []site.Domain) error {
	now, err := m.SiteDomains(ctx, siteID)
	if err != nil {
		return err
	}
	if !site.SameDomains(now, had) {
		return site.ErrDomainsChanged
	}
	unlock, err := m.lock()
	defer unlock()
	m.DomainList = slices.DeleteFunc(m.DomainList, func(d site.Domain) bool { return d.SiteID == siteID })
	for _, d := range want {
		d.SiteID = siteID
		m.DomainList = append(m.DomainList, d)
	}
	return err
}

// Grants implements site.Store.
func (m *Store) Grants(context.Context, string) ([]site.Grant, error) {
	unlock, err := m.lock()
	defer unlock()
	return slices.Clone(m.GrantList), err
}

// TeamGrants are what the site is shared with projects.
func (m *Store) TeamGrants(context.Context, string) ([]teamgrant.Grant, error) {
	unlock, err := m.lock()
	defer unlock()
	return slices.Clone(m.TeamList), err
}

// HeldLevel implements site.Store.
func (m *Store) HeldLevel(ctx context.Context, siteID, email string) (string, error) {
	return m.GrantLevel(ctx, siteID, email)
}

// GrantLevel implements site.Store.
func (m *Store) GrantLevel(_ context.Context, siteID, email string) (string, error) {
	unlock, err := m.lock()
	defer unlock()
	for _, g := range m.GrantList {
		if siteID == ShopID && email != "" && g.Email == email {
			return g.Level, err
		}
	}
	return "", err
}

func (m *Store) drop(email, persona string) {
	m.GrantList = slices.DeleteFunc(m.GrantList, func(g site.Grant) bool { return g.Email == email && g.Persona == persona })
}

// SetGrant implements site.Store.
func (m *Store) SetGrant(_ context.Context, _ string, g *site.Grant) error {
	unlock, err := m.lock()
	defer unlock()
	m.drop(g.Email, g.Persona)
	g.CreatedAt = time.Now()
	m.GrantList = append(m.GrantList, *g)
	return err
}

// RemoveGrant implements site.Store.
func (m *Store) RemoveGrant(_ context.Context, _, email, persona string) error {
	unlock, err := m.lock()
	defer unlock()
	m.drop(email, persona)
	return err
}

// SiteAccess implements site.Store.
func (m *Store) SiteAccess(_ context.Context, siteID, env, email, persona string) (*site.Access, error) {
	unlock, err := m.lock()
	defer unlock()
	if err != nil {
		return nil, err
	}
	st := m.Sites[siteID]
	a := &site.Access{OwnerEmail: st.OwnerEmail}
	if e := st.Environment(env); e != nil {
		a.InternalView = e.InternalView
	}
	if siteID == ShopID {
		opens := func(g site.Grant) bool { return g.Level == site.LevelManage || g.Opens(env) }
		a.ByEmail = email != "" && slices.ContainsFunc(m.GrantList, func(g site.Grant) bool { return g.Email == email && opens(g) })
		a.ByPersona = persona != "" && slices.ContainsFunc(m.GrantList, func(g site.Grant) bool { return g.Persona == persona && opens(g) })
	}
	return a, nil
}

// Reaches implements site.Store.
func (m *Store) Reaches(ctx context.Context, email, persona string) (map[string]*site.Reach, error) {
	return ReachesOf(ctx, m, email, persona)
}

// ReachesOf is a store's Reaches from its reads of one site.
func ReachesOf(ctx context.Context, m site.Store, email, persona string) (map[string]*site.Reach, error) {
	all, err := m.List(ctx)
	out := map[string]*site.Reach{}
	for _, st := range all {
		r := &site.Reach{Name: st.Name, OwnerEmail: st.OwnerEmail, Access: map[string]*site.Access{}}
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
	return out, err
}

// CreateJob implements site.Store.
func (m *Store) CreateJob(_ context.Context, j *site.Job) error {
	unlock, err := m.lock()
	defer unlock()
	j.Status, j.CreatedAt = site.JobRunning, time.Now()
	c := *j
	m.Jobs[j.ID] = &c
	return err
}

// Job implements site.Store.
func (m *Store) Job(_ context.Context, id string) (*site.Job, error) {
	unlock, err := m.lock()
	defer unlock()
	j, ok := m.Jobs[id]
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, site.ErrNoJob
	}
	c := *j
	return &c, nil
}

// ActiveJobs implements site.Store.
func (*Store) ActiveJobs(context.Context, string) ([]site.Job, error) { return []site.Job{}, nil }

// ReportJob implements site.Store.
func (m *Store) ReportJob(_ context.Context, id string, p site.JobProgress) (bool, error) {
	unlock, err := m.lock()
	defer unlock()
	m.Jobs[id].Phase = p.Phase
	return m.Jobs[id].Status == site.JobStopped, err
}

// FinishJob implements site.Store.
func (m *Store) FinishJob(_ context.Context, id string, r site.JobResult) error {
	unlock, err := m.lock()
	defer unlock()
	j := m.Jobs[id]
	j.Status, j.Release, j.Error, j.Result = r.Status, r.Release, r.Error, r.Result
	return err
}

// StopJob implements site.Store.
func (m *Store) StopJob(_ context.Context, id string) error {
	unlock, err := m.lock()
	defer unlock()
	m.Jobs[id].Status = site.JobStopped
	return err
}

// Objects is object storage in memory.
type Objects struct {
	mu  sync.Mutex
	Put map[string][]byte
}

// PutObject implements sitesvc.Objects.
func (o *Objects) PutObject(_ context.Context, _, key string, data []byte, _ string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.Put[key] = data
	return nil
}

// GetObject implements sitesvc.Objects.
func (o *Objects) GetObject(_ context.Context, _, key string) (data []byte, contentType string, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	body, ok := o.Put[key]
	if !ok {
		return nil, "", errors.New("NoSuchKey: the object does not exist")
	}
	return body, "", nil
}

// DeleteObject implements sitesvc.Objects.
func (o *Objects) DeleteObject(_ context.Context, _, key string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.Put, key)
	return nil
}

// World is the site shop, its store and the service over them.
type World struct {
	Store   *Store
	Objects *Objects
	Queue   *Approvals
	Service *sitesvc.Service
	Ops     siteenv.Ops
	Mux     *http.ServeMux
}

// New is the site shop with dev, stage and prod and nothing published.
func New() *World {
	w := &World{
		Store: &Store{
			Rels: map[string][]site.Release{}, Trees: map[string][]site.File{}, Jobs: map[string]*site.Job{},
			Sites: map[string]*site.Site{ShopID: {
				ID: ShopID, Name: Shop, OwnerEmail: Jane.Email, CreatedBy: Jane.Email, MainEnvironment: site.EnvProd,
				Environments: []site.Environment{
					{Name: site.EnvDev, Status: site.StatusOnline, WhoMayRelease: anyone},
					{Name: Stage, Status: site.StatusOnline, WhoMayRelease: people},
					{Name: site.EnvProd, Status: site.StatusOnline, WhoMayRelease: people},
				},
			}},
			GrantList: []site.Grant{{Email: Mo.Email, Level: site.LevelManage, GrantedBy: Jane.Email}, {Email: Vi.Email, Level: site.LevelView, Environments: []string{site.EnvProd}, GrantedBy: Jane.Email}},
		},
		Objects: &Objects{Put: map[string][]byte{}},
		Queue:   &Approvals{},
		Mux:     http.NewServeMux(),
	}
	cfg := siteconfig.Config{PagesDomain: "pages.example.net"}
	w.Service = &sitesvc.Service{
		Store: w.Store, MediaStore: w.Store, MediaFolders: w.Store, Approvals: w.Queue, Objects: w.Objects, Bucket: "portal", Config: cfg, Live: siteconfig.NewLive(cfg), PortalHost: "portal.example.com", PublicScheme: "https",
	}
	w.Ops = siteenv.New(w.Service)
	return w
}

// Site is the shop as it is stored now.
func (w *World) Site() *site.Site { return clone(w.Store.Sites[ShopID]) }

// Publish puts files into dev and answers the number of the release, 0 when it
// was refused.
func (w *World) Publish(ctx context.Context, note string, files map[string]string) int {
	in := make([]sitesvc.InputFile, 0, len(files))
	for _, name := range slices.Sorted(maps.Keys(files)) {
		in = append(in, sitesvc.InputFile{Path: name, Body: []byte(files[name])})
	}
	rel, err := w.Service.Publish(ctx, Jane, sitesvc.PublishRequest{Site: Shop, Note: note, Files: in})
	if err != nil {
		return 0
	}
	return rel.Release.Number
}

// caller is where the person of a request is kept.
type caller struct{}

// Person is who Do sent a request as.
func Person(r *http.Request) (sitesvc.Actor, bool) {
	a, ok := r.Context().Value(caller{}).(sitesvc.Actor)
	return a, ok
}

// Fail answers an error by what it is, with its sentence.
func Fail(w http.ResponseWriter, _ *http.Request, err error) {
	status := http.StatusInternalServerError
	switch refused := (*sitesvc.RefusedError)(nil); {
	case errors.As(err, &refused):
		status = http.StatusUnprocessableEntity
	case errors.Is(err, site.ErrNotAllowed):
		status = http.StatusForbidden
	case errors.Is(err, site.ErrNotFound), errors.Is(err, site.ErrNoRelease), errors.Is(err, site.ErrNoJob), errors.Is(err, site.ErrNoDomain), errors.Is(err, site.ErrNoEnvironment), errors.Is(err, site.ErrNoGrant):
		status = http.StatusNotFound
	}
	http.Error(w, err.Error(), status)
}

// Do sends a request to a route of the shop as a person, and answers the status
// and the body. A string is sent as it is, anything else as JSON.
func (w *World) Do(ctx context.Context, as sitesvc.Actor, method, rest string, body any) (status int, answer string) {
	raw := io.Reader(http.NoBody)
	if text, is := body.(string); is {
		raw = strings.NewReader(text)
	} else if body != nil {
		text, err := json.Marshal(body)
		if err != nil {
			return 0, err.Error()
		}
		raw = bytes.NewReader(text)
	}
	r := httptest.NewRequestWithContext(context.WithValue(ctx, caller{}, as), method, "/api/v1/portal/sites/"+Shop+rest, raw)
	rec := httptest.NewRecorder()
	w.Mux.ServeHTTP(rec, r)
	return rec.Code, rec.Body.String()
}

// SetDomainPublic implements site.Store.
func (m *Store) SetDomainPublic(_ context.Context, host string, public bool) error {
	return m.setDomain(host, func(d *site.Domain) { d.Public, d.AccessChangedAt = public, time.Now() })
}

// SetDomainRole implements site.Store.
func (m *Store) SetDomainRole(_ context.Context, host string, primary bool, mode string) error {
	return m.setDomain(host, func(d *site.Domain) {
		for i := range m.DomainList {
			if o := &m.DomainList[i]; primary && o.SiteID == d.SiteID && o.Environment == d.Environment {
				o.Primary = false
			}
		}
		d.Primary, d.Mode = primary, mode
	})
}

func (m *Store) setDomain(host string, set func(*site.Domain)) error {
	unlock, err := m.lock()
	defer unlock()
	i := m.at(host)
	if err != nil {
		return err
	}
	if i < 0 {
		return site.ErrNoDomain
	}
	set(&m.DomainList[i])
	return nil
}

// RemoveDomain implements site.Store.
func (m *Store) RemoveDomain(_ context.Context, host string) error {
	unlock, err := m.lock()
	defer unlock()
	at := slices.IndexFunc(m.DomainList, func(d site.Domain) bool { return d.Hostname == host })
	if err != nil {
		return err
	}
	if at < 0 {
		return site.ErrNoDomain
	}
	gone := m.DomainList[at]
	m.DomainList = slices.Delete(m.DomainList, at, at+1)
	for i := range m.DomainList {
		if d := &m.DomainList[i]; gone.Primary && d.SiteID == gone.SiteID && d.Environment == gone.Environment {
			d.Mode = site.DomainServe
		}
	}
	return nil
}

// Closed is a folder of Resources nobody can open. Every other one opens.
const Closed = "closed"

// CheckFolder implements sitesvc.MediaFolders.
func (*Store) CheckFolder(_ context.Context, m site.Mount) error {
	if m.Folder == Closed {
		return sitesvc.ErrNoFolder
	}
	return nil
}

// Approvals is the queue in memory: Approved is what it says of a request, and
// Asked are the requests filed.
type Approvals struct {
	Approved bool
	Asked    []approval.SubmitEnvironment
}

// SubmitEnvironment implements sitesvc.Approvals.
func (a *Approvals) SubmitEnvironment(_ context.Context, by approval.Actor, in approval.SubmitEnvironment) (*approval.Request, error) {
	a.Asked = append(a.Asked, in)
	return &approval.Request{ID: "apr_1", Status: approval.StatusPending, Target: in.Target, RequesterEmail: by.Email}, nil
}

// EnvironmentApproved implements sitesvc.Approvals.
func (a *Approvals) EnvironmentApproved(context.Context, string, string, string) bool {
	return a.Approved
}

// SubmitRelease implements sitesvc.Approvals.
func (*Approvals) SubmitRelease(_ context.Context, _ approval.Actor, in approval.SubmitRelease) (*approval.Request, error) {
	return &approval.Request{ID: "apr_1", Status: approval.StatusPending, Target: in.Target}, nil
}

// ReleaseApproved implements sitesvc.Approvals.
func (a *Approvals) ReleaseApproved(context.Context, string, string, string) bool { return a.Approved }

// RecordReleaseSelfApproval implements sitesvc.Approvals.
func (*Approvals) RecordReleaseSelfApproval(context.Context, approval.Actor, approval.SubmitRelease) error {
	return nil
}

// SettleRelease implements sitesvc.Approvals.
func (*Approvals) SettleRelease(context.Context, string, approval.SubmitRelease) {}

// RouteEnv implements site.Store: what an environment of a site serves.
func (m *Store) RouteEnv(ctx context.Context, name, env string) (*site.Route, error) {
	st, err := m.GetByName(ctx, name)
	if err != nil {
		return nil, err
	}
	e := st.Environment(env)
	if e == nil {
		return nil, site.ErrNoDomain
	}
	out := &site.Route{SiteID: st.ID, Site: st.Name, Environment: env, Private: true}
	if e.Release > 0 {
		out.Release, err = m.Release(ctx, st.ID, e.Release)
	}
	return out, err
}

// Refuses reports the first request that is not kept from a stranger as if the
// shop were not there, and from somebody who can only view it, "" for none.
// Each is a method and what follows the shop's address.
func (w *World) Refuses(ctx context.Context, managing ...string) string {
	for _, one := range managing {
		method, rest, _ := strings.Cut(one, " ")
		for _, by := range []struct {
			who  sitesvc.Actor
			want int
		}{{Joe, http.StatusNotFound}, {Vi, http.StatusForbidden}} {
			if got, body := w.Do(ctx, by.who, method, rest, "{}"); got != by.want {
				return one + " answers " + by.who.Email + " " + http.StatusText(got) + ": " + body
			}
		}
	}
	return ""
}
