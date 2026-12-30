package accessreqwire

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/accessreq"
	"github.com/txn2/mcp-data-platform/internal/portal/externalfiles"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/resourceshare"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

type fakeAssets struct {
	portaldomain.AssetStore
	byID map[string]*portaldomain.Asset
}

func (f fakeAssets) Get(_ context.Context, id string) (*portaldomain.Asset, error) {
	if a, ok := f.byID[id]; ok {
		return a, nil
	}
	return nil, errors.New("not found")
}

type fakeCollections struct {
	portaldomain.CollectionStore
	byID map[string]*portaldomain.Collection
}

func (f fakeCollections) Get(_ context.Context, id string) (*portaldomain.Collection, error) {
	if c, ok := f.byID[id]; ok {
		return c, nil
	}
	return nil, errors.New("not found")
}

type fakePrompts struct {
	prompt.Store
	byID map[string]*prompt.Prompt
}

func (f fakePrompts) GetByID(_ context.Context, id string) (*prompt.Prompt, error) {
	if p, ok := f.byID[id]; ok {
		return p, nil
	}
	return nil, errors.New("not found")
}

type fakeShares struct{ portaldomain.ShareStore }

func (*fakeShares) ListByAsset(context.Context, string) ([]portaldomain.Share, error) {
	return nil, nil
}

func (*fakeShares) GetUserAssetPermissionViaCollection(context.Context, string, string, string) (portaldomain.SharePermission, error) {
	return "", nil
}

func (*fakeShares) GetUserCollectionPermission(context.Context, string, string, string) (portaldomain.SharePermission, error) {
	return "", nil
}

// GetUserCollectionPermissions answers each id as GetUserCollectionPermission does.
func (f *fakeShares) GetUserCollectionPermissions(ctx context.Context, ids []string, userID, email string) (map[string]portaldomain.SharePermission, error) {
	out := map[string]portaldomain.SharePermission{}
	for _, id := range ids {
		if p, err := f.GetUserCollectionPermission(ctx, id, userID, email); err == nil && p != "" {
			out[id] = p
		}
	}
	return out, nil
}

func (*fakeShares) ListSharedPromptsWithUser(context.Context, string, string) ([]portaldomain.SharedPromptRef, error) {
	return nil, nil
}

func newStores(shares *fakeShares) stores {
	deleted := time.Now()
	st := stores{
		assets: fakeAssets{byID: map[string]*portaldomain.Asset{
			"a1":   {ID: "a1", Name: "Report", OwnerID: "o1", OwnerEmail: "owner@example.com"},
			"gone": {ID: "gone", Name: "Old", OwnerID: "o1", DeletedAt: &deleted},
		}},
		collections: fakeCollections{byID: map[string]*portaldomain.Collection{
			"c1": {ID: "c1", Name: "Quarter", OwnerID: "o1", OwnerEmail: "owner@example.com"},
		}},
		prompts: fakePrompts{byID: map[string]*prompt.Prompt{
			"p1": {ID: "p1", Name: "weekly", DisplayName: "Weekly review", OwnerEmail: "owner@example.com", Scope: prompt.ScopePersonal},
			"p2": {ID: "p2", Name: "monthly", OwnerEmail: "owner@example.com", Scope: prompt.ScopeGlobal},
		}},
		shares: shares,
	}
	st.checker = access.New(access.Config{
		Assets: st.assets, Collections: st.collections, Shares: shares, Prompts: st.prompts,
		AdminRule: func([]string) bool { return false },
	})
	return st
}

// An item a request names is read with its name and owner; a deleted or
// unknown one is no item (#2090).
func TestResolve(t *testing.T) {
	st, ctx := newStores(&fakeShares{}), context.Background()
	for _, tc := range []struct {
		targetType, id, name string
	}{
		{accessreq.TargetAsset, "a1", "Report"},
		{accessreq.TargetCollection, "c1", "Quarter"},
		{accessreq.TargetPrompt, "p1", "Weekly review"},
		{accessreq.TargetPrompt, "p2", "monthly"},
	} {
		got, err := st.resolve(ctx, tc.targetType, tc.id)
		require.NoError(t, err, tc.id)
		assert.Equal(t, tc.name, got.Name, tc.id)
		assert.Equal(t, "owner@example.com", got.OwnerEmail, tc.id)
	}
	for _, tc := range [][2]string{{accessreq.TargetAsset, "gone"}, {accessreq.TargetAsset, "none"}, {accessreq.TargetCollection, "none"}, {accessreq.TargetPrompt, "none"}, {"page", "a1"}} {
		_, err := st.resolve(ctx, tc[0], tc[1])
		assert.ErrorIs(t, err, errNoItem, tc[1])
	}
}

// The owner opens their item; a stranger opens only a prompt everyone sees.
func TestCanOpen(t *testing.T) {
	st, ctx := newStores(&fakeShares{}), context.Background()
	owner := &access.User{UserID: "o1", Email: "owner@example.com"}
	stranger := &access.User{UserID: "s1", Email: "someone@example.com"}
	assert.True(t, st.canOpen(ctx, owner, accessreq.TargetAsset, "a1"))
	assert.True(t, st.canOpen(ctx, owner, accessreq.TargetCollection, "c1"))
	assert.True(t, st.canOpen(ctx, owner, accessreq.TargetPrompt, "p1"))
	assert.False(t, st.canOpen(ctx, stranger, accessreq.TargetAsset, "a1"))
	assert.False(t, st.canOpen(ctx, stranger, accessreq.TargetCollection, "c1"))
	assert.False(t, st.canOpen(ctx, stranger, accessreq.TargetPrompt, "p1"))
	assert.True(t, st.canOpen(ctx, stranger, accessreq.TargetPrompt, "p2"))
	assert.False(t, st.canOpen(ctx, owner, accessreq.TargetAsset, "none"))
	assert.False(t, st.canOpen(ctx, owner, "page", "a1"))
}

type recordNotices struct{ requests, decisions []notifydelivery.AccessNotice }

func (r *recordNotices) NotifyAccessRequest(_ context.Context, a notifydelivery.AccessNotice) {
	r.requests = append(r.requests, a)
}

func (r *recordNotices) NotifyAccessDecision(_ context.Context, a notifydelivery.AccessNotice) {
	r.decisions = append(r.decisions, a)
}

// The owner is told who asked and why; the requester is told the answer, with
// a link to the item when it was approved.
func TestNotices(t *testing.T) {
	rec := &recordNotices{}
	src := source{
		base:   "https://platform.example.com",
		left:   func(email string) bool { return email == "gone@example.com" },
		admins: func(context.Context) []string { return []string{"root@example.com", "dana@example.com"} },
	}
	owner, requester := notices(rec, src)
	ctx := context.Background()
	req := &accessreq.Request{
		TargetType: accessreq.TargetAsset, TargetID: "a1", RequesterEmail: "reader@example.com",
		OwnerEmail: "owner@example.com", Message: "for the review",
	}
	owner(ctx, req, "Report", []string{"owner@example.com"})
	require.Len(t, rec.requests, 1)
	assert.Equal(t, notifydelivery.AccessNotice{
		To: "owner@example.com", Actor: "reader@example.com", ItemTitle: "Report", ItemID: "a1", Message: "for the review",
		Kind: "asset", Owner: "owner@example.com",
	}, rec.requests[0])

	req.Status, req.Permission, req.DecidedBy = accessreq.StatusApproved, "viewer", "owner@example.com"
	requester(ctx, req, "Report")
	req.Status, req.Reason = accessreq.StatusDeclined, "Only for finance."
	requester(ctx, req, "Report")
	require.Len(t, rec.decisions, 2)
	assert.Empty(t, rec.decisions[0].Message)
	assert.Equal(t, "viewer", rec.decisions[0].Access)
	assert.Equal(t, accessreq.StatusApproved, rec.decisions[0].Status)
	assert.Equal(t, "https://platform.example.com/portal/assets/a1", rec.decisions[0].Link)
	assert.Equal(t, "Only for finance.", rec.decisions[1].Message)
	assert.Equal(t, accessreq.StatusDeclined, rec.decisions[1].Status)
	assert.Empty(t, rec.decisions[1].Link)

	// Administrators answer where nobody else does.
	req.OwnerEmail, req.Wanted = "gone@example.com", accessreq.WantEdit
	owner(ctx, req, "Report", nil)
	require.Len(t, rec.requests, 3)
	assert.Equal(t, "root@example.com", rec.requests[1].To)
	assert.Equal(t, "dana@example.com", rec.requests[2].To)
	assert.Equal(t, "for the review", rec.requests[2].Message)
	assert.Equal(t, accessreq.WantEdit, rec.requests[2].Access)
}

// What opens for the requester, for each way a request can end, and the reason
// they are told only with a no.
func TestOpens(t *testing.T) {
	for _, tc := range []struct {
		req          accessreq.Request
		reason, link string
	}{
		{accessreq.Request{TargetType: accessreq.TargetAsset, Status: accessreq.StatusDeclined, Reason: "Only for finance."}, "Only for finance.", ""},
		{accessreq.Request{TargetType: accessreq.TargetAsset, Status: accessreq.StatusPending, Reason: "Only for finance."}, "", ""},
		{accessreq.Request{TargetType: accessreq.TargetSection, TargetID: "sites", Status: accessreq.StatusApproved}, "", "https://p.example.com/portal/"},
		{accessreq.Request{TargetType: accessreq.TargetSite, TargetID: "s1", Status: accessreq.StatusApproved, Permission: "viewer"}, "", "https://p.example.com/portal/sites"},
	} {
		assert.Equal(t, tc.reason, reason(&tc.req))
		assert.Equal(t, tc.link, opens(&tc.req, "https://p.example.com"))
	}
}

// Who only opens an item may still ask to change it (#3306).
func TestCanEdit(t *testing.T) {
	st, ctx := newStores(&fakeShares{}), context.Background()
	owner := &access.User{UserID: "o1", Email: "owner@example.com"}
	stranger := &access.User{UserID: "s1", Email: "someone@example.com"}
	for targetType, id := range map[string]string{accessreq.TargetAsset: "a1", accessreq.TargetCollection: "c1", accessreq.TargetPrompt: "p1"} {
		assert.True(t, st.canEdit(ctx, owner, targetType, id), targetType)
		assert.False(t, st.canEdit(ctx, stranger, targetType, id), targetType)
	}
	assert.True(t, st.canEdit(ctx, stranger, accessreq.TargetPrompt, "p2"), "there is nothing to ask for on a prompt everyone has")
	assert.False(t, st.canEdit(ctx, owner, accessreq.TargetPrompt, "none"))
	assert.False(t, st.canEdit(ctx, owner, accessreq.TargetResource, "r1"))
	assert.False(t, st.canEdit(ctx, owner, "page", "a1"))
}

// The share an approval made ends only while it is as the approval left it.
func TestUnshare(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	for rows, want := range map[int64]bool{1: true, 0: false} {
		mock.ExpectExec("UPDATE portal_shares SET revoked = TRUE").WithArgs("s1", "viewer", "o@example.com").WillReturnResult(sqlmock.NewResult(0, rows))
		ok, err := unshare(context.Background(), db, "s1", "viewer", "o@example.com")
		require.NoError(t, err)
		assert.Equal(t, want, ok)
	}
	mock.ExpectExec("UPDATE portal_shares").WillReturnError(errors.New("down"))
	_, err = unshare(context.Background(), db, "s1", "viewer", "o@example.com")
	assert.Error(t, err)
}

// The settings read the stored section, and the defaults when it is absent,
// unreadable or out of range.
func TestSectionSettings(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	s := sectionSettings{section: settingsjson.New[accessreq.Settings](db, accessreq.SettingsSection)}
	ctx := context.Background()
	cols := []string{"value", "updated_by", "updated_at"}

	mock.ExpectQuery("SELECT value").WillReturnRows(sqlmock.NewRows(cols).AddRow(`{"reveal_names":true,"expire_days":30}`, "a", time.Now()))
	assert.Equal(t, accessreq.Settings{RevealNames: true, ExpireDays: 30}, s.Read(ctx))
	mock.ExpectQuery("SELECT value").WillReturnRows(sqlmock.NewRows(cols).AddRow(`{"expire_days":0}`, "a", time.Now()))
	assert.Equal(t, accessreq.Defaults(), s.Read(ctx))
	mock.ExpectQuery("SELECT value").WillReturnError(errors.New("down"))
	assert.Equal(t, accessreq.Defaults(), s.Read(ctx))

	mock.ExpectExec("INSERT INTO platform_settings").WillReturnResult(sqlmock.NewResult(0, 1))
	assert.NoError(t, s.Write(ctx, accessreq.Settings{ExpireDays: 7}, "admin@example.com"))
	assert.NoError(t, mock.ExpectationsWereMet())
}

// The routes are mounted over the stores, and the settings routes only behind
// the admin API's authentication; a platform with no database mounts none.
func TestMount(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	pass := func(h http.Handler) http.Handler { return h }
	routed := func(mux *http.ServeMux, method, path string) bool {
		_, pattern := mux.Handler(httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody))
		return pattern != ""
	}

	mux := http.NewServeMux()
	src := source{db: db, stores: newStores(&fakeShares{}), base: "https://platform.example.com"}
	register(mux, src, Deps{
		Wrap: pass, SignedIn: pass, Steps: undo.New(db), IsAdmin: func([]string) bool { return false }, AdminWrap: pass,
		Author: func(*http.Request) string { return "admin@example.com" },
	})
	assert.True(t, routed(mux, http.MethodGet, "/api/v1/portal/assets/a1/access-request"))
	assert.True(t, routed(mux, http.MethodPost, "/api/v1/portal/access-requests/r1/approve"))
	assert.True(t, routed(mux, http.MethodPut, "/api/v1/admin/settings/access-requests"))
	assert.True(t, routed(mux, http.MethodPost, "/api/v1/portal/access-requests/portal"))

	bare := http.NewServeMux()
	register(bare, src, Deps{Wrap: pass, SignedIn: pass, Steps: undo.New(db), IsAdmin: func([]string) bool { return false }})
	assert.False(t, routed(bare, http.MethodPut, "/api/v1/admin/settings/access-requests"))

	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	none := http.NewServeMux()
	Mount(none, p, Deps{Wrap: pass})
	assert.False(t, routed(none, http.MethodGet, "/api/v1/portal/access-requests"))
}

func TestCanShareReadsThePersona(t *testing.T) {
	off := false
	reg := persona.NewRegistry()
	require.NoError(t, reg.Register(&persona.Persona{Name: "staff", Roles: []string{"staff"}}))
	require.NoError(t, reg.Register(&persona.Persona{Name: "quiet", Roles: []string{"quiet"}, AllowSharing: &off}))
	can := canShare(reg)
	assert.True(t, can(&access.User{Roles: []string{"staff"}}))
	assert.False(t, can(&access.User{Roles: []string{"quiet"}}))
	assert.False(t, can(&access.User{Roles: []string{"nobody"}}))
}

type fakeResources map[string]*resource.Resource

func (f fakeResources) Get(_ context.Context, id string) (*resource.Resource, error) {
	if r, ok := f[id]; ok {
		return r, nil
	}
	return nil, errors.New("not found")
}

type fakeResourceShares struct{ perm map[string]string }

func (f *fakeResourceShares) Permission(_ context.Context, _ string, r resourceshare.Recipient) (string, error) {
	return f.perm[r.Email], nil
}

// A file is a target too (#2258): read with its name and uploader, opened by
// its uploader, by a share, or by an administrator.
func TestResourceTarget(t *testing.T) {
	reg := persona.NewRegistry()
	require.NoError(t, reg.Register(&persona.Persona{Name: "staff", Roles: []string{"staff"}}))
	rs := &fakeResourceShares{perm: map[string]string{"shared@example.com": "viewer"}}
	st := newStores(&fakeShares{})
	st.personas, st.resourceShares = reg, rs
	st.isAdmin = func(roles []string) bool { return len(roles) > 0 && roles[0] == "admin" }
	st.files = filesFor(t, directory{})
	st.resources = fakeResources{"r1": {
		ID: "r1", DisplayName: "extract.csv", Scope: resource.ScopeUser, ScopeID: "o1", UploaderSub: "o1", UploaderEmail: "owner@example.com",
	}}
	ctx := context.Background()

	got, err := st.resolve(ctx, accessreq.TargetResource, "r1")
	require.NoError(t, err)
	assert.Equal(t, "extract.csv", got.Name)
	assert.Equal(t, "owner@example.com", got.OwnerEmail)
	_, err = st.resolve(ctx, accessreq.TargetResource, "none")
	assert.ErrorIs(t, err, errNoItem)

	assert.True(t, st.canOpen(ctx, &access.User{UserID: "o1", Email: "owner@example.com", Roles: []string{"staff"}}, accessreq.TargetResource, "r1"))
	assert.True(t, st.canOpen(ctx, &access.User{UserID: "x", Email: "shared@example.com", Roles: []string{"staff"}}, accessreq.TargetResource, "r1"))
	assert.True(t, st.canOpen(ctx, &access.User{UserID: "a", Email: "a@example.com", Roles: []string{"admin"}}, accessreq.TargetResource, "r1"))
	assert.False(t, st.canOpen(ctx, &access.User{UserID: "s", Email: "s@example.com", Roles: []string{"staff"}}, accessreq.TargetResource, "r1"))
	assert.False(t, st.canOpen(ctx, &access.User{UserID: "s", Email: "s@example.com"}, accessreq.TargetResource, "none"))
	assert.False(t, st.canEdit(ctx, &access.User{UserID: "x", Email: "shared@example.com", Roles: []string{"staff"}}, accessreq.TargetResource, "r1"))
	assert.True(t, st.canEdit(ctx, &access.User{UserID: "o1", Email: "owner@example.com", Roles: []string{"staff"}}, accessreq.TargetResource, "r1"))

	none := newStores(&fakeShares{})
	_, err = none.resolve(ctx, accessreq.TargetResource, "r1")
	assert.ErrorIs(t, err, errNoItem, "no resource store names no file")
	assert.False(t, none.canOpen(ctx, &access.User{UserID: "o1"}, accessreq.TargetResource, "r1"))
}

// fakeTeams is one project that lena leads.
type fakeTeams struct{}

func (fakeTeams) Led(_ context.Context, email string, _ []string) []string {
	if email == "lena@example.com" {
		return []string{"prj_1"}
	}
	return nil
}

func (fakeTeams) Leads(context.Context, string) []string { return []string{"lena@example.com"} }

// projectTeam makes lena and mo change the files of the project prj_1, and
// lets every persona write its folder.
func projectTeam(t *testing.T) {
	t.Helper()
	InstallTeams(fakeTeams{})
	resource.InstallProjectFolderRule(func(address string, _ []string) (read, write []string) {
		if address == "lena@example.com" || address == "mo@example.com" {
			return []string{"prj_1"}, []string{"prj_1"}
		}
		return nil, nil
	})
	resource.InstallPersonaFolderRule(func(personas []string) []string { return personas })
	t.Cleanup(func() {
		installed.Store(nil)
		resource.InstallProjectFolderRule(nil)
		resource.InstallPersonaFolderRule(nil)
	})
}

// directory is the roles the platform holds for people, by address.
type directory map[string][]string

func (directory) People(context.Context) ([]externalfiles.Person, error) { return nil, nil }

func (d directory) RolesOf(_ context.Context, id string) ([][]string, error) {
	if id == "broken@example.com" {
		return nil, errors.New("down")
	}
	if roles, ok := d[id]; ok {
		return [][]string{roles}, nil
	}
	return nil, nil
}

func personas(t *testing.T) *persona.Registry {
	t.Helper()
	reg := persona.NewRegistry()
	for _, p := range []*persona.Persona{
		{Name: "staff", Roles: []string{"staff"}},
		{Name: "finance", Roles: []string{"finance"}, Priority: 1},
		{Name: "client", Roles: []string{"client"}, External: true, Priority: 2},
		{Name: "reader", Roles: []string{"reader"}, Portal: &persona.PortalAccess{Resources: persona.PortalNone}, Priority: 3},
	} {
		require.NoError(t, reg.Register(p))
	}
	return reg
}

func isRoot(roles []string) bool { return slices.Contains(roles, "root") }

func filesFor(t *testing.T, people directory) *files {
	t.Helper()
	reg := personas(t)
	return &files{personas: reg, isAdmin: isRoot, people: people, external: externalfiles.New(people, reg.GetForRoles)}
}

// Who may give access to a file is decided by where it is and by what they
// hold now. Having uploaded it is not enough where they cannot open it.
func TestJudge(t *testing.T) {
	projectTeam(t)
	f := filesFor(t, directory{})
	in := func(scope resource.Scope, id string) *resource.Resource {
		return &resource.Resource{ID: "f", Scope: scope, ScopeID: id, UploaderSub: "ann", UploaderEmail: "ann@example.com"}
	}
	for _, tc := range []struct {
		who, role string
		file      *resource.Resource
		want      bool
	}{
		{"ann", "staff", in(resource.ScopeUser, "ann"), true},
		{"ann", "staff", in(resource.ScopeUser, "bob"), false},
		{"ann", "root", in(resource.ScopeUser, "bob"), true},
		{"bob", "staff", in(resource.ScopeUser, "bob"), true},
		{"ann", "staff", in(resource.ScopePersona, "finance"), false},
		{"ann", "finance", in(resource.ScopePersona, "finance"), true},
		{"mo", "finance", in(resource.ScopePersona, "finance"), true},
		{"ann", "staff", in(resource.ScopeGlobal, ""), true},
		{"mo", "staff", in(resource.ScopeGlobal, ""), false},
		{"ann", "staff", in(resource.ScopeProject, "prj_1"), false},
		{"mo", "staff", in(resource.ScopeProject, "prj_1"), true},
		{"mo", "staff", in(resource.ScopeProject, "prj_2"), false},
		{"mo", "client", in(resource.ScopeProject, "prj_1"), false},
		{"ann", "client", in(resource.ScopeUser, "ann"), false},
		{"ann", "reader", in(resource.ScopeUser, "ann"), false},
	} {
		u := &access.User{UserID: tc.who, Email: tc.who + "@example.com", Roles: []string{tc.role}}
		assert.Equal(t, tc.want, f.judge(context.Background(), u)(tc.file), "%s as %s: %s %s", tc.who, tc.role, tc.file.Scope, tc.file.ScopeID)
	}
}

// A file in a project's folder is asked for from its Leads when whoever put it
// there may not give access to it now.
func TestFileTarget(t *testing.T) {
	ctx := context.Background()
	in := func(uploader string) *resource.Resource {
		return &resource.Resource{DisplayName: "plan.csv", Scope: resource.ScopeProject, ScopeID: "prj_1", UploaderSub: "u", UploaderEmail: uploader}
	}
	f := filesFor(t, directory{"mo@example.com": {"staff"}, "lena@example.com": {"client"}})
	got := f.target(ctx, in("mo@example.com"))
	assert.True(t, got.OwnerOut, "no projects: administrators answer")
	assert.Empty(t, got.Others)

	projectTeam(t)
	assert.Equal(t, &accessreq.Target{Name: "plan.csv", OwnerEmail: "mo@example.com"}, f.target(ctx, in("mo@example.com")))
	for _, who := range []string{"ann@example.com", "lena@example.com", "broken@example.com", ""} {
		got = f.target(ctx, in(who))
		assert.True(t, got.OwnerOut, who)
		assert.Equal(t, []string{"lena@example.com"}, got.Others, who)
	}
	own := &resource.Resource{Scope: resource.ScopeUser, ScopeID: "u", UploaderSub: "u", UploaderEmail: "ann@example.com"}
	assert.False(t, f.target(ctx, own).OwnerOut, "somebody the directory does not hold is judged by their address")
}

// The owner of an asset, a collection or a prompt gives access to it, and an
// administrator; not somebody who had it before, and nobody to one in Trash.
func TestMayGive(t *testing.T) {
	st, ctx := newStores(&fakeShares{}), context.Background()
	st.files, st.resources = filesFor(t, directory{}), fakeResources{}
	owner := &access.User{UserID: "o1", Email: "owner@example.com"}
	stranger := &access.User{UserID: "s1", Email: "someone@example.com"}
	for _, item := range [][2]string{{accessreq.TargetAsset, "a1"}, {accessreq.TargetCollection, "c1"}, {accessreq.TargetPrompt, "p1"}} {
		assert.True(t, st.mayGive(ctx, owner, item[0], item[1]), item)
		assert.False(t, st.mayGive(ctx, stranger, item[0], item[1]), item)
	}
	for _, item := range [][2]string{
		{accessreq.TargetAsset, "gone"},
		{accessreq.TargetAsset, "none"},
		{accessreq.TargetCollection, "none"},
		{accessreq.TargetPrompt, "none"},
		{accessreq.TargetResource, "none"},
		{accessreq.TargetSite, "s1"},
		{accessreq.TargetPortal, accessreq.TargetPortal},
		{accessreq.TargetSection, "sites"},
	} {
		assert.False(t, st.mayGive(ctx, owner, item[0], item[1]), item)
	}
}

// A project's Lead is who its team says, and nobody where there are no teams.
func TestLeads(t *testing.T) {
	ctx := context.Background()
	assert.False(t, Leads(ctx, "lena@example.com", nil, "prj_1"))
	projectTeam(t)
	assert.True(t, Leads(ctx, "lena@example.com", nil, "prj_1"))
	assert.False(t, Leads(ctx, "lena@example.com", nil, "prj_2"))
	assert.False(t, Leads(ctx, "mo@example.com", nil, "prj_1"))
}
