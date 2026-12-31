package projectwire

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

func registry(t *testing.T) *persona.Registry {
	t.Helper()
	reg := persona.NewRegistry()
	require.NoError(t, reg.Register(&persona.Persona{Name: "analyst", Roles: []string{"analyst"}}))
	require.NoError(t, reg.Register(&persona.Persona{Name: "client-a", Roles: []string{"client"}, External: true}))
	return reg
}

func TestActorOf(t *testing.T) {
	reg := registry(t)
	_, ok := actorOf(context.Background(), reg, nil)
	assert.False(t, ok, "no identity, no actor")

	pc := middleware.NewPlatformContext("r")
	pc.UserEmail, pc.UserID, pc.Roles = "Victor@Example.com", "sub-v", []string{"analyst"}
	a, ok := actorOf(middleware.WithPlatformContext(context.Background(), pc), reg, nil)
	require.True(t, ok)
	assert.Equal(t, "victor@example.com", a.Email)
	assert.Equal(t, []string{"analyst"}, a.Personas)
	assert.False(t, a.External)

	pc.OnBehalfOfEmail, pc.OnBehalfOfSub = "priya@example.com", "sub-p"
	a, _ = actorOf(middleware.WithPlatformContext(context.Background(), pc), reg, nil)
	assert.Equal(t, "priya@example.com", a.Email, "a run acts for its author")
	assert.Equal(t, "sub-p", a.Subject)

	ctx := access.ContextWithUser(context.Background(), &access.User{UserID: "sub-d", Email: "dana@client.example", Roles: []string{"client"}})
	a, ok = actorOf(ctx, reg, func([]string) bool { return false })
	require.True(t, ok)
	assert.True(t, a.External)
	assert.True(t, externalPersonas(reg, a.Personas))
	assert.False(t, externalPersonas(nil, a.Personas))
	assert.False(t, a.Agent, "a person at the portal")
	a, _ = actorOf(selfcall.MarkTool(ctx), reg, nil)
	assert.True(t, a.Agent, "a tool asked the route for them")
}

type logged struct{ events []middleware.AuditEvent }

func (l *logged) Log(_ context.Context, ev middleware.AuditEvent) error {
	l.events = append(l.events, ev)
	return nil
}

func TestRecorder(t *testing.T) {
	log := &logged{}
	rec := recorder(log)
	rec(context.Background(), project.Actor{Email: "a@example.com", Agent: true}, "create", "prj_1", nil)
	assert.Empty(t, log.events, "a tool call is audited by the tool-call middleware")
	rec(context.Background(), project.Actor{Email: "a@example.com"}, "set_member", "prj_1", map[string]any{"email": "b@example.com"})
	require.Len(t, log.events, 1)
	ev := log.events[0]
	assert.Equal(t, "manage_project", ev.ToolName)
	assert.Equal(t, "portal", ev.Source)
	assert.Equal(t, "set_member", ev.Parameters["action"])
	assert.Equal(t, "b@example.com", ev.Parameters["email"])
	assert.Equal(t, "prj_1", ev.Parameters["project"])
	recorderOf(log, attributesTool)(context.Background(), project.Actor{Email: "a@example.com"}, "set_attributes", map[string]any{"attributes": []string{"client-project.rate"}})
	require.Len(t, log.events, 2)
	assert.Equal(t, "attributes", log.events[1].ToolName)
	recorder(nil)(context.Background(), project.Actor{}, "x", "y", nil)
}

func TestResourceFolder(t *testing.T) {
	analyst := project.Actor{Email: "v@example.com", Personas: []string{"analyst"}}
	it, ok := resourceFolder(analyst, "persona/analyst/reports")
	require.True(t, ok)
	assert.Equal(t, "reports", it.Name)
	assert.Equal(t, "/reports", it.Facts["path"])
	assert.Equal(t, "/portal/resources/lib/analyst/reports", it.Path)
	_, ok = resourceFolder(analyst, "persona/finance/reports")
	assert.False(t, ok, "a library the caller does not see")
	// Their own library goes by their account too, as the search for folders
	// counts it.
	analyst.Subject = "u-1"
	_, ok = resourceFolder(analyst, "user/u-1/drawings")
	assert.True(t, ok)
	_, ok = resourceFolder(analyst, "user/u-2/drawings")
	assert.False(t, ok)
	_, ok = resourceFolder(analyst, "nonsense")
	assert.False(t, ok)
	it, ok = resourceFolder(analyst, "global/")
	require.True(t, ok)
	assert.Equal(t, "global ", it.Name)
	assert.Equal(t, "/portal/resources/lib/global", it.Path)
}

func TestLibraryPath(t *testing.T) {
	me := project.Actor{Email: "v@example.com", Subject: "sub-1"}
	assert.Equal(t, "/portal/resources/lib/user/a/b", libraryPath(me, resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: "v@example.com"}, "a/b"))
	assert.Equal(t, "/portal/resources/lib/person:w@example.com", libraryPath(me, resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: "w@example.com"}, ""))
	assert.Equal(t, "/portal/projects/prj_1/resources", libraryPath(me, resource.ScopeFilter{Scope: resource.ScopeProject, ScopeID: "prj_1"}, "x"))
	assert.Equal(t, "/portal/resources/lib/global/my%20docs", libraryPath(me, resource.ScopeFilter{Scope: resource.ScopeGlobal}, "my docs"))
}

type fakePages struct {
	knowledgepage.Store
	inserted knowledgepage.Page
	// scoped is the project each call's context was marked for.
	scoped []string
}

func (f *fakePages) Insert(ctx context.Context, p knowledgepage.Page) error {
	f.scoped = append(f.scoped, authorizedFor(ctx))
	f.inserted = p
	return nil
}

func (f *fakePages) List(ctx context.Context, filter knowledgepage.Filter) ([]knowledgepage.Page, int, error) {
	f.scoped = append(f.scoped, authorizedFor(ctx))
	return []knowledgepage.Page{{ID: "kp_1", Title: "Brief", Body: "hidden", ProjectID: filter.ProjectID}}, 1, nil
}

func (f *fakePages) Get(ctx context.Context, id string) (*knowledgepage.Page, error) {
	f.scoped = append(f.scoped, authorizedFor(ctx))
	return &knowledgepage.Page{ID: id, Title: "Brief", Body: "**Goal.**", CurrentVersion: 2, ProjectID: "prj_1"}, nil
}

// longPages is a project with n pages, answered as the store answers: at most
// MaxHonoredLimit at a time, and a larger request as its default.
type longPages struct {
	knowledgepage.Store
	n int
}

func (l longPages) List(_ context.Context, f knowledgepage.Filter) ([]knowledgepage.Page, int, error) {
	limit := f.Limit
	if limit <= 0 || limit > knowledgepage.MaxHonoredLimit {
		limit = knowledgepage.DefaultSearchLimit
	}
	end := min(l.n, f.Offset+limit)
	out := make([]knowledgepage.Page, 0, max(end-f.Offset, 0))
	for i := f.Offset; i < end; i++ {
		out = append(out, knowledgepage.Page{ID: "kp_" + strconv.Itoa(i), ProjectID: f.ProjectID})
	}
	return out, l.n, nil
}

// TestPageStore_ListsEveryPage: a project with more pages than the store
// answers at once lists them all, each once (#3048).
func TestPageStore_ListsEveryPage(t *testing.T) {
	for _, n := range []int{0, 21, 100, 230} {
		list, err := pageStore{store: longPages{n: n}}.List(context.Background(), "prj_1")
		require.NoError(t, err)
		require.NotNil(t, list)
		ids := map[string]bool{}
		for _, p := range list {
			ids[p.ID] = true
		}
		assert.Len(t, list, n)
		assert.Len(t, ids, n)
	}
}

func TestPageStore(t *testing.T) {
	f := &fakePages{}
	s := pageStore{store: f}
	id, err := s.Create(context.Background(), "prj_1", project.PageInput{Title: "Brief", Body: "b", ParentPageID: "kp_0"}, "priya@example.com")
	require.NoError(t, err)
	assert.Equal(t, id, f.inserted.ID)
	assert.Equal(t, "prj_1", f.inserted.ProjectID, "the page is owned by the project")
	assert.Equal(t, "kp_0", f.inserted.ParentPageID)
	list, err := s.List(context.Background(), "prj_1")
	require.NoError(t, err)
	assert.Empty(t, list[0].Body, "a list carries no bodies")
	p, err := s.Read(context.Background(), "prj_1", "kp_1")
	require.NoError(t, err)
	assert.Equal(t, "**Goal.**", p.Body)
	assert.Equal(t, 2, p.Version)
	_, err = s.Read(context.Background(), "prj_2", "kp_1")
	require.ErrorIs(t, err, knowledgepage.ErrNotFound, "a page of another project is not read through this one")
	assert.Equal(t, []string{"prj_1", "prj_1", "prj_1", "prj_2"}, f.scoped,
		"every call is scoped to the project the service authorized, not the caller's held reach")
}

// TestReachForget: a held reach is dropped on forget and on a notification
// from another replica, so the next read asks the service again.
func TestReachForget(t *testing.T) {
	r := newReach(nil)
	r.held["a"] = reachEntry{Read: []string{"prj_1"}, at: time.Now()}
	r.forget()
	assert.Empty(t, r.held)
	r.held["b"] = reachEntry{Read: []string{"prj_1"}, at: time.Now()}
	r.Notify()
	assert.Empty(t, r.held)
	listen("", r) // no DSN: nothing to listen on, and nothing started
}

// TestAnnounce: a change is announced on the projects channel; a failure is
// logged, not returned to the caller whose change already happened.
func TestAnnounce(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	mock.ExpectExec(`SELECT pg_notify\(\$1, ''\)`).WithArgs(Changed).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT pg_notify`).WithArgs(Changed).WillReturnError(errors.New("down"))
	announce(context.Background(), db)
	announce(context.Background(), db)
	require.NoError(t, mock.ExpectationsWereMet())
}

// countingReacher answers a fixed reach and counts the reads that reached it.
type countingReacher struct {
	read  []string
	err   error
	calls int
}

func (c *countingReacher) Reach(context.Context, string, []string) (project.Folders, error) {
	c.calls++
	return project.Folders{Read: c.read, Write: c.read, Lead: c.read}, c.err
}

func signedIn(email string, roles ...string) context.Context {
	pc := middleware.NewPlatformContext("r")
	pc.UserEmail, pc.Roles = email, roles
	return middleware.WithPlatformContext(context.Background(), pc)
}

// TestPageScope: an authorized call reads its one project; an administrator
// and an internal read read every project; an external person reads none;
// anyone else reads their team's, held for a few seconds.
func TestPageScope(t *testing.T) {
	reg := registry(t)
	src := &countingReacher{read: []string{"prj_1"}}
	scope := pageScope(reg, func(roles []string) bool { return slices.Contains(roles, "admin") }, newReach(src))

	assert.Equal(t, []string{"prj_9"}, scope(forProject(context.Background(), "prj_9")).Projects)
	assert.True(t, scope(context.Background()).All, "an internal read is not narrowed")

	admin := middleware.NewPlatformContext("r")
	admin.UserEmail, admin.IsAdmin = "root@example.com", true
	assert.True(t, scope(middleware.WithPlatformContext(context.Background(), admin)).All)

	ext := scope(signedIn("c@client.example", "client"))
	assert.False(t, ext.All)
	assert.Empty(t, ext.Projects)
	assert.NotNil(t, ext.Projects, "none, never unset")

	assert.Equal(t, []string{"prj_1"}, scope(signedIn("Victor@example.com", "analyst")).Projects)
	assert.Equal(t, []string{"prj_1"}, scope(signedIn("victor@example.com", "analyst")).Projects)
	assert.Equal(t, 1, src.calls, "the second read is answered from what this replica holds")

	portal := access.ContextWithUser(context.Background(), &access.User{Email: "ana@example.com", Roles: []string{"analyst"}})
	assert.Equal(t, []string{"prj_1"}, scope(portal).Projects)
	require.NoError(t, scope(portal).Err)

	down := pageScope(reg, func([]string) bool { return false }, newReach(&countingReacher{err: errors.New("down")}))(portal)
	assert.Equal(t, []string{}, down.Projects)
	require.Error(t, down.Err, "none because they could not be read is told from none")
}

// TestFolderRule: an external persona reaches no project folder; a failed
// reach reads as none rather than as every folder.
func TestFolderRule(t *testing.T) {
	reg := registry(t)
	rule := folderRule(reg, newReach(&countingReacher{read: []string{"prj_1"}}))
	read, write := rule("c@client.example", []string{"client-a"})
	assert.Nil(t, read)
	assert.Nil(t, write)
	read, write = rule("ana@example.com", []string{"analyst"})
	assert.Equal(t, []string{"prj_1"}, read)
	assert.Equal(t, []string{"prj_1"}, write)

	failing := folderRule(reg, newReach(&countingReacher{err: errors.New("down")}))
	read, write = failing("ana@example.com", []string{"analyst"})
	assert.Equal(t, []string{}, read)
	assert.Equal(t, []string{}, write)
	assert.False(t, externalPersonas(nil, []string{"client-a"}), "no registry, no external persona")
}

// TestReachStartsOverPastItsBound: a replica holding more people than its
// bound drops what it holds rather than growing.
func TestReachStartsOverPastItsBound(t *testing.T) {
	r := newReach(&countingReacher{read: []string{}})
	for i := range maxHeld + 2 {
		_, err := r.of(context.Background(), strconv.Itoa(i)+"@example.com", nil)
		require.NoError(t, err)
	}
	assert.LessOrEqual(t, len(r.held), maxHeld+1)
}

// filterRepo is the few reads LinkedIDs makes; any other call panics on the
// nil embedded interface, which is the point.
type filterRepo struct {
	project.Repo
	linksErr error
}

func (filterRepo) Get(_ context.Context, id string) (*project.Project, error) {
	if id != "prj_1" {
		return nil, project.ErrNotFound
	}
	return &project.Project{ID: id, Name: "Acme"}, nil
}
func (filterRepo) Chain(_ context.Context, id string) ([]string, error) { return []string{id}, nil }
func (filterRepo) Members(context.Context, []string) (map[string][]project.Member, error) {
	return map[string][]project.Member{}, nil
}

func (r filterRepo) Links(context.Context, []string) ([]project.Link, error) {
	return []project.Link{{Kind: project.KindSite, ItemID: "acme-web"}, {Kind: project.KindAsset, ItemID: "logo"}}, r.linksErr
}

// TestListFilter holds what each kind's list tool is answered with (#2990):
// the ids of the kind for the tool call's caller, and the project's own
// refusal for a caller it does not open for.
func TestListFilter(t *testing.T) {
	reg := registry(t)
	admin := func([]string) bool { return true }
	src := listFilter(&project.Service{Repo: filterRepo{}}, reg, admin)

	_, err := src(context.Background(), "prj_1", project.KindSite, false)
	require.EqualError(t, err, `no project "prj_1" that you are on the team of`, "no identity is refused like a missing project")

	ext := access.ContextWithUser(context.Background(), &access.User{UserID: "sub-d", Email: "dana@client.example", Roles: []string{"client"}})
	_, err = listFilter(&project.Service{Repo: filterRepo{}}, reg, nil)(ext, "prj_1", project.KindSite, false)
	require.EqualError(t, err, `no project "prj_1" that you are on the team of`, "an external person is on no project")

	pc := middleware.NewPlatformContext("r")
	pc.UserEmail, pc.Roles, pc.IsAdmin = "admin@example.com", []string{"admin"}, true
	ctx := middleware.WithPlatformContext(context.Background(), pc)
	ids, err := src(ctx, "prj_1", project.KindSite, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"acme-web"}, ids)

	_, err = src(ctx, "prj_missing", project.KindSite, false)
	require.EqualError(t, err, `no project "prj_missing" that you are on the team of`)

	broken := listFilter(&project.Service{Repo: filterRepo{linksErr: errors.New("db down")}}, reg, admin)
	_, err = broken(ctx, "prj_1", project.KindSite, false)
	require.ErrorContains(t, err, "db down")
}
