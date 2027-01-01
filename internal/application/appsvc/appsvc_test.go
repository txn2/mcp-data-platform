package appsvc

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// memStore is an in-memory application.Store.
type memStore struct {
	apps     map[string]*application.Application
	releases map[string][]application.Release
	held     map[string]int // kind/id -> released version
	failRec  error
	runRoles map[string]application.RunRole
	failSet  error
	vars     map[string][]application.Variable
	// back is the release each environment was rolled back to last, by
	// "<application>/<environment>".
	back map[string]int
	// failEnvSchema fails SetEnvironmentSchema.
	failEnvSchema error
}

func newMem() *memStore {
	return &memStore{apps: map[string]*application.Application{}, releases: map[string][]application.Release{}, held: map[string]int{}, back: map[string]int{}}
}

func (m *memStore) Create(_ context.Context, a *application.Application) error {
	for _, x := range m.apps {
		if x.Name == a.Name {
			return application.ErrNameTaken
		}
	}
	a.ID = "app_" + a.Name
	cp := *a
	m.apps[a.ID] = &cp
	return nil
}

func (m *memStore) Get(_ context.Context, id string) (*application.Application, error) {
	a, ok := m.apps[id]
	if !ok {
		return nil, application.ErrNotFound
	}
	cp := *a
	cp.Parts = slices.Clone(a.Parts)
	cp.Environments = slices.Clone(a.Environments)
	return &cp, nil
}

func (m *memStore) GetByName(ctx context.Context, name string) (*application.Application, error) {
	for id, a := range m.apps {
		if a.Name == name {
			return m.Get(ctx, id)
		}
	}
	return nil, application.ErrNotFound
}

func (m *memStore) List(context.Context) ([]application.Application, error) {
	out := make([]application.Application, 0, len(m.apps))
	for _, a := range m.apps {
		out = append(out, *a)
	}
	return out, nil
}

func (m *memStore) Page(ctx context.Context, limit, offset int) ([]application.Application, int, error) {
	all, err := m.List(ctx)
	slices.SortFunc(all, func(a, b application.Application) int { return strings.Compare(a.Name, b.Name) })
	from := min(offset, len(all))
	return all[from:min(from+limit, len(all))], len(all), err
}

func (m *memStore) Update(_ context.Context, a *application.Application) error {
	m.apps[a.ID].Description, m.apps[a.ID].OwnerEmail = a.Description, a.OwnerEmail
	return nil
}

func (m *memStore) SetContract(_ context.Context, id string, version int, _ string) error {
	m.apps[id].ContractVersion = version
	return nil
}

func (m *memStore) Delete(_ context.Context, id string) error {
	delete(m.apps, id)
	return nil
}

func (m *memStore) AddPart(_ context.Context, id string, p application.Part) error {
	for _, a := range m.apps {
		if slices.ContainsFunc(a.Parts, func(x application.Part) bool { return x.Kind == p.Kind && x.ID == p.ID }) {
			return application.ErrPartTaken
		}
	}
	m.apps[id].Parts = append(m.apps[id].Parts, p)
	return nil
}

func (m *memStore) SetPartMode(_ context.Context, id, part, mode string) error {
	a := m.apps[id]
	i := slices.IndexFunc(a.Parts, func(x application.Part) bool { return x.Kind == application.KindSite && x.ID == part })
	if i < 0 {
		return application.ErrNotFound
	}
	a.Parts[i].ReleaseMode = mode
	return nil
}

func (m *memStore) RemovePart(_ context.Context, id, kind, part string) error {
	a := m.apps[id]
	i := slices.IndexFunc(a.Parts, func(x application.Part) bool { return x.Kind == kind && x.ID == part })
	if i < 0 {
		return application.ErrNoPart
	}
	a.Parts = slices.Delete(a.Parts, i, i+1)
	return nil
}

func (m *memStore) Owning(ctx context.Context, kind, id string) (*application.Application, error) {
	for aid, a := range m.apps {
		if slices.ContainsFunc(a.Parts, func(x application.Part) bool { return x.Kind == kind && x.ID == id }) {
			return m.Get(ctx, aid)
		}
	}
	return nil, application.ErrNotFound
}

func (m *memStore) Releases(_ context.Context, id string) ([]application.Release, error) {
	return m.releases[id], nil
}

func (m *memStore) Release(_ context.Context, id string, n int) (*application.Release, error) {
	for _, r := range m.releases[id] {
		if r.Number == n {
			cp := r
			return &cp, nil
		}
	}
	return nil, application.ErrNoRelease
}

func (m *memStore) Record(_ context.Context, id string, r application.Recorded) (*application.Release, error) {
	if m.failRec != nil {
		return nil, m.failRec
	}
	a := m.apps[id]
	if r.Environment != "" && len(a.Environments) > 1 {
		return m.recordIn(id, r)
	}
	if a.CurrentRelease != r.After {
		return nil, application.ErrStale
	}
	rel := r.Release
	rel.Number = len(m.releases[id]) + 1
	a.CurrentRelease = rel.Number
	if n := len(a.Environments); n > 0 {
		a.Environments[n-1].Release = rel.Number
	}
	m.releases[id] = append(m.releases[id], rel)
	for _, p := range rel.Pins {
		m.held[p.Kind+"/"+p.PartID] = p.Version
	}
	return &rel, nil
}

func (m *memStore) SetSchema(_ context.Context, id string, h application.HeldSchema) error {
	if m.failSet != nil {
		return m.failSet
	}
	for aid, a := range m.apps {
		if a.Connection == h.Connection && a.Schema == h.Schema && aid != id {
			return application.ErrSchemaHeld
		}
	}
	a := m.apps[id]
	if a.Schema != "" {
		return application.ErrSchemaHeld
	}
	a.Connection, a.Schema, a.SchemaAdoptedVersion = h.Connection, h.Schema, h.AdoptedVersion
	a.Parts = append(a.Parts, application.Part{Kind: application.KindSchema, ID: application.SchemaPartID(h.Connection, h.Schema), AddedBy: h.AddedBy})
	return m.SetRunRole(context.Background(), id, h)
}

func (m *memStore) SetRunRole(_ context.Context, id string, h application.HeldSchema) error {
	if m.runRoles == nil {
		m.runRoles = map[string]application.RunRole{}
	}
	if h.Role != "" {
		m.runRoles[id] = application.RunRole{ApplicationID: id, Connection: h.Connection, Schema: h.Schema, Role: h.Role, SealedPassword: h.SealedPassword}
	}
	return nil
}

func (m *memStore) ClearSchema(_ context.Context, id string) error {
	a := m.apps[id]
	if a.Schema == "" {
		return application.ErrNoPart
	}
	a.Parts = slices.DeleteFunc(a.Parts, func(p application.Part) bool { return p.Kind == application.KindSchema })
	a.Connection, a.Schema, a.SchemaAdoptedVersion = "", "", 0
	delete(m.runRoles, id)
	return nil
}

func (m *memStore) Holding(ctx context.Context, connection, schema string) (*application.Application, error) {
	for id, a := range m.apps {
		if a.Connection == connection && (a.Schema == schema ||
			slices.ContainsFunc(a.Environments, func(e application.Environment) bool { return e.Schema == schema })) {
			return m.Get(ctx, id)
		}
	}
	return nil, application.ErrNotFound
}

func (m *memStore) RunRoleOf(_ context.Context, id string) (*application.RunRole, error) {
	if r, ok := m.runRoles[id]; ok {
		return &r, nil
	}
	return nil, application.ErrNoRunRole
}

// RunRoleIn is the run role of the schema env runs in: an environment's own
// schema's, kept under "<id>/<schema>", else the application's.
func (m *memStore) RunRoleIn(ctx context.Context, id, env string) (*application.RunRole, error) {
	a := m.apps[id]
	e, _, ok := a.EnvironmentNamed(env)
	if !ok {
		return nil, application.ErrNoRunRole
	}
	if e.Schema == "" || e.Schema == a.Schema {
		return m.RunRoleOf(ctx, id)
	}
	if r, ok := m.runRoles[id+"/"+e.Schema]; ok {
		return &r, nil
	}
	return nil, application.ErrNoRunRole
}

type fakeScripts struct {
	scripts map[string]*script.Script
	sources map[string]string
	// failVersion is what reading a version answers with, nil to read it.
	failVersion error
}

func (f *fakeScripts) GetByID(_ context.Context, id string) (*script.Script, error) {
	return f.scripts[id], nil
}

func (f *fakeScripts) GetVersion(_ context.Context, id string, v int) (*script.Version, error) {
	if f.failVersion != nil {
		return nil, f.failVersion
	}
	sc := f.scripts[id]
	if sc == nil || v > sc.Version {
		return nil, nil //nolint:nilnil // the version store's contract: nil, nil is no such version
	}
	src, ok := f.sources[fmt.Sprintf("%s@%d", id, v)]
	if !ok {
		src = f.sources[id]
	}
	return &script.Version{ScriptID: id, Version: v, Source: src}, nil
}

type fakeAssets struct {
	assets map[string]*portaldomain.Asset
}

func (f *fakeAssets) Get(_ context.Context, id string) (*portaldomain.Asset, error) {
	a, ok := f.assets[id]
	if !ok {
		return nil, errors.New("no rows")
	}
	return a, nil
}

func (f *fakeAssets) GetByVersion(_ context.Context, id string, v int) (*portaldomain.AssetVersion, error) {
	a, ok := f.assets[id]
	if !ok || v > a.CurrentVersion {
		return nil, errors.New("no rows")
	}
	return &portaldomain.AssetVersion{AssetID: id, Version: v}, nil
}

type fakeSources map[string]bool

func (f fakeSources) Exists(_ context.Context, name string) (bool, error) { return f[name], nil }

type fakeSchema struct {
	back             appschema.Back // the last rollback asked for
	applied, pending []int
	failRelease      error
	kept             string
	// others is the versions each environment schema other than the
	// application's own has applied (#2709), and calls what was asked of
	// which schema.
	others map[string][]int
	calls  []string
	// text is what the migrations say, and confined whether each step was held
	// to its schema and approved the text it was given to hold to (#3753).
	text     string
	confined []bool
	approved []string
}

func (f *fakeSchema) Digest(_ context.Context, _ appschema.Target, upTo int) (string, error) {
	return fmt.Sprintf("%s to %d", f.text, upTo), nil
}

func (f *fakeSchema) all() []int {
	return slices.Sorted(slices.Values(append(slices.Clone(f.applied), f.pending...)))
}

func top(vs []int) int {
	t := 0
	for _, v := range vs {
		t = max(t, v)
	}
	return t
}

func (f *fakeSchema) State(context.Context, string, string) (*appschema.State, error) {
	return &appschema.State{Applied: top(f.applied), Pending: f.pending}, nil
}

func (f *fakeSchema) StateIn(ctx context.Context, at appschema.Target) (*appschema.State, error) {
	if at.Schema == at.Source {
		return f.State(ctx, at.Connection, at.Schema)
	}
	done := f.others[at.Schema]
	pending := slices.DeleteFunc(f.all(), func(v int) bool { return slices.Contains(done, v) })
	return &appschema.State{Applied: top(done), Pending: pending}, nil
}

func (f *fakeSchema) ApplyIn(_ context.Context, at appschema.Target, _ string, upTo int) (*appschema.Applied, error) {
	f.calls = append(f.calls, fmt.Sprintf("apply %s %d", at.Schema, upTo))
	f.confined, f.approved = append(f.confined, at.Confined), append(f.approved, at.Approved)
	if f.failRelease != nil {
		return nil, f.failRelease
	}
	within := func(v int) bool { return upTo < 0 || v <= upTo }
	if at.Schema == at.Source {
		done := slices.DeleteFunc(slices.Clone(f.pending), func(v int) bool { return !within(v) })
		f.pending = slices.DeleteFunc(f.pending, within)
		f.applied = append(f.applied, done...)
		return &appschema.Applied{Versions: done, Head: top(f.applied)}, nil
	}
	if f.others == nil {
		f.others = map[string][]int{}
	}
	done := []int{}
	for _, v := range f.all() {
		if within(v) && !slices.Contains(f.others[at.Schema], v) {
			done = append(done, v)
		}
	}
	f.others[at.Schema] = append(f.others[at.Schema], done...)
	return &appschema.Applied{Versions: done, Head: top(f.others[at.Schema])}, nil
}

func (f *fakeSchema) RollbackIn(_ context.Context, at appschema.Target, _ string, back appschema.Back) (*appschema.Reverted, error) {
	to := back.To
	f.back = back
	f.calls = append(f.calls, fmt.Sprintf("rollback %s %d", at.Schema, to))
	f.confined = append(f.confined, at.Confined)
	if f.kept != "" {
		return &appschema.Reverted{Versions: []int{}, Head: 9, Kept: f.kept}, nil
	}
	vs := f.applied
	if at.Schema != at.Source {
		vs = f.others[at.Schema]
	}
	reverted := []int{}
	for _, v := range vs {
		if v > to {
			reverted = append(reverted, v)
		}
	}
	return &appschema.Reverted{Versions: reverted, Head: to}, nil
}

func (f *fakeSchema) Baseline(_ context.Context, at appschema.Target, _ string, upTo int) error {
	f.calls = append(f.calls, fmt.Sprintf("baseline %s %d", at.Schema, upTo))
	if f.others == nil {
		f.others = map[string][]int{}
	}
	for _, v := range f.applied {
		if v <= upTo {
			f.others[at.Schema] = append(f.others[at.Schema], v)
		}
	}
	return nil
}

const (
	scriptA = "11111111-1111-1111-1111-111111111111"
	scriptB = "22222222-2222-2222-2222-222222222222"
)

var (
	jane  = application.Actor{Email: "jane@example.com"}
	joe   = application.Actor{Email: "joe@example.com"}
	admin = application.Actor{Email: "admin@example.com", Admin: true}
)

//nolint:revive // a fixture hands back each fake a test drives
func fixture() (*Service, *memStore, *fakeScripts, *fakeAssets, *fakeSchema) {
	store := newMem()
	scripts := &fakeScripts{scripts: map[string]*script.Script{
		scriptA: {ID: scriptA, Name: "shop-api", OwnerEmail: jane.Email, Version: 1},
		scriptB: {ID: scriptB, Name: "joes", OwnerEmail: joe.Email, Version: 1},
	}}
	assets := &fakeAssets{assets: map[string]*portaldomain.Asset{
		"as1": {ID: "as1", Name: "storefront", OwnerEmail: jane.Email, CurrentVersion: 1},
	}}
	schema := &fakeSchema{pending: []int{1, 2}}
	svc := &Service{
		Store: store, Scripts: scripts, Assets: assets, AssetVersions: assets,
		Sources: fakeSources{"orders-hook": true}, Schema: schema,
		Roles: &fakeRoles{}, Sealer: fakeSealer{}, Reach: reachOnly("orders"),
	}
	return svc, store, scripts, assets, schema
}

// reachOnly is a Reach answering the connections named.
func reachOnly(conns ...string) func(context.Context, application.Actor) ([]string, error) {
	return func(context.Context, application.Actor) ([]string, error) { return slices.Clone(conns), nil }
}

// fakeRoles records the run roles made and dropped.
type fakeRoles struct {
	created, dropped, granted []string
	failCreate, failDrop      error
	// cloned is each schema built from another's, "from>to"; failClone
	// refuses the build.
	cloned    []string
	failClone error
}

func (f *fakeRoles) CloneSchema(_ context.Context, _, from, to string) error {
	if f.failClone != nil {
		return f.failClone
	}
	f.cloned = append(f.cloned, from+">"+to)
	return nil
}

func (f *fakeRoles) CreateRunRole(_ context.Context, connection, schema string) (role, password string, err error) {
	if f.failCreate != nil {
		return "", "", f.failCreate
	}
	f.created = append(f.created, connection+"/"+schema)
	return schema + "_run", "pw-" + schema, nil
}

func (f *fakeRoles) GrantRunRole(_ context.Context, connection, schema string) (string, error) {
	f.granted = append(f.granted, connection+"/"+schema)
	return schema + "_write", nil
}

func (f *fakeRoles) DropRunRole(_ context.Context, connection, schema string) error {
	if f.failDrop != nil {
		return f.failDrop
	}
	f.dropped = append(f.dropped, connection+"/"+schema)
	return nil
}

// fakeSealer seals by prefixing the binding, so a test reads what a value
// was bound to.
type fakeSealer struct{ disabled bool }

func (f fakeSealer) Enabled() bool { return !f.disabled }

func (fakeSealer) SealBound(binding, _ string) (string, error) {
	return "sealed[" + binding + "]", nil
}

func (fakeSealer) OpenBound(string, string) (string, error) {
	return "", errors.New("not opened in these tests")
}

func TestCreateAndEdit(t *testing.T) {
	svc, _, _, _, _ := fixture()
	ctx := context.Background()
	_, err := svc.Create(ctx, application.Actor{}, application.Application{Name: "shop"})
	var refusedErr *RefusedError
	require.ErrorAs(t, err, &refusedErr, "an application belongs to a person with an email")
	_, err = svc.Create(ctx, jane, application.Application{Name: "Bad Name"})
	require.ErrorAs(t, err, &refusedErr)

	a, err := svc.Create(ctx, jane, application.Application{Name: "shop", Connection: "orders", Schema: "shop", OwnerEmail: "x@y"})
	require.NoError(t, err)
	assert.Equal(t, jane.Email, a.OwnerEmail, "the creator owns it whatever the request says")

	text := func(s string) *string { return &s }
	_, err = svc.Update(ctx, joe, "shop", text("theirs"), "")
	require.ErrorIs(t, err, application.ErrNotAllowed, "only the owner and administrators edit")
	_, err = svc.Update(ctx, jane, "shop", text("mine"), "joe@example.com")
	require.ErrorIs(t, err, application.ErrNotAllowed, "only an administrator moves the owner")
	got, err := svc.Update(ctx, admin, a.ID, text("moved"), "joe@example.com")
	require.NoError(t, err)
	assert.Equal(t, "joe@example.com", got.OwnerEmail)
	// An update naming no description leaves it as it is (#2875): moving
	// the owner alone used to empty it.
	got, err = svc.Update(ctx, admin, a.ID, nil, "jane@example.com")
	require.NoError(t, err)
	assert.Equal(t, "moved", got.Description)
	assert.Equal(t, "jane@example.com", got.OwnerEmail)

	got, err = svc.Update(ctx, admin, a.ID, nil, "joe@example.com")
	require.NoError(t, err)
	require.Equal(t, "joe@example.com", got.OwnerEmail)
	require.ErrorIs(t, svc.Delete(ctx, jane, "shop"), application.ErrNotAllowed)
	require.NoError(t, svc.Delete(ctx, joe, "shop"))
	_, err = svc.Find(ctx, "shop")
	require.ErrorIs(t, err, application.ErrNotFound)
}

// TestCreateRefusesAConnectionThatIsNoApplicationDatabase is #2491's server
// half: a connection naming no appdb connection is refused at create, naming
// the way out, instead of being stored and reported later as a problem.
func TestCreateRefusesAConnectionThatIsNoApplicationDatabase(t *testing.T) {
	svc, store, _, _, _ := fixture()
	svc.HasConnection = func(_ context.Context, name string) bool { return name == "orders" }
	ctx := context.Background()
	_, err := svc.Create(ctx, jane, application.Application{Name: "shop", Connection: "appdb-qq", Schema: "shop"})
	var refusedErr *RefusedError
	require.ErrorAs(t, err, &refusedErr)
	assert.Contains(t, err.Error(), `connection "appdb-qq" is not an application database connection`)
	assert.Contains(t, err.Error(), "leave connection and schema empty")
	_, err = svc.Find(ctx, "shop")
	require.ErrorIs(t, err, application.ErrNotFound, "nothing was stored")
	assert.Empty(t, store.apps)

	_, err = svc.Create(ctx, jane, application.Application{Name: "shop", Connection: "orders", Schema: "shop"})
	require.NoError(t, err)
	_, err = svc.Create(ctx, jane, application.Application{Name: "notes"})
	require.NoError(t, err, "no database is still allowed")
}

func TestAddPart_OwnershipAndExclusivity(t *testing.T) {
	svc, store, _, _, _ := fixture()
	ctx := context.Background()
	_, err := svc.Create(ctx, jane, application.Application{Name: "shop"})
	require.NoError(t, err)

	var refusedErr *RefusedError
	_, err = svc.AddPart(ctx, jane, "shop", "table", "x")
	require.ErrorAs(t, err, &refusedErr)
	_, err = svc.AddPart(ctx, jane, "shop", application.KindScript, "not-a-uuid")
	require.ErrorAs(t, err, &refusedErr)
	_, err = svc.AddPart(ctx, jane, "shop", application.KindScript, scriptB)
	require.ErrorIs(t, err, application.ErrNotAllowed, "a script is added by its owner")
	_, err = svc.AddPart(ctx, jane, "shop", application.KindSource, "orders-hook")
	require.ErrorIs(t, err, application.ErrNotAllowed, "webhook sources are an administrator's")
	_, err = svc.AddPart(ctx, admin, "shop", application.KindSource, "missing")
	require.ErrorAs(t, err, &refusedErr)
	for _, actor := range []application.Actor{jane, admin} {
		_, err = svc.AddPart(ctx, actor, "shop", application.KindAsset, "as1")
		require.ErrorAs(t, err, &refusedErr, "an asset can no longer be added, by anyone (#3367)")
		assert.Contains(t, err.Error(), "pages belong in a site")
	}
	_, err = svc.AddPart(ctx, joe, "shop", application.KindAsset, "as1")
	require.ErrorIs(t, err, application.ErrNotAllowed, "joe does not edit jane's application")

	a, err := svc.AddPart(ctx, jane, "shop", application.KindScript, scriptA)
	require.NoError(t, err)
	assert.Len(t, a.Parts, 1)
	holdAsset(t, store)
	_, err = svc.AddPart(ctx, admin, "shop", application.KindSource, "orders-hook")
	require.NoError(t, err)

	_, err = svc.Create(ctx, jane, application.Application{Name: "other"})
	require.NoError(t, err)
	_, err = svc.AddPart(ctx, jane, "other", application.KindScript, scriptA)
	require.ErrorIs(t, err, application.ErrPartTaken)
	assert.Contains(t, err.Error(), `application "shop"`, "the refusal names the application holding it")

	a, err = svc.RemovePart(ctx, jane, "shop", application.KindAsset, "as1")
	require.NoError(t, err)
	assert.Len(t, a.Parts, 2)
	_, err = svc.RemovePart(ctx, jane, "shop", application.KindAsset, "as1")
	require.ErrorIs(t, err, application.ErrNoPart)
}

//nolint:revive // a fixture hands back each fake a test drives
func released(t *testing.T) (*Service, *memStore, *fakeScripts, *fakeAssets, *fakeSchema) {
	t.Helper()
	svc, store, scripts, assets, schema := fixture()
	ctx := context.Background()
	_, err := svc.Create(ctx, jane, application.Application{Name: "shop", Connection: "orders", Schema: "shop"})
	require.NoError(t, err)
	_, err = svc.AddPart(ctx, jane, "shop", application.KindScript, scriptA)
	require.NoError(t, err)
	holdAsset(t, store)
	return svc, store, scripts, assets, schema
}

// holdAsset makes the asset as1 a part of the application shop as a version before
// #3367 did, which keeps working.
func holdAsset(t *testing.T, store *memStore) {
	t.Helper()
	a, err := store.GetByName(context.Background(), "shop")
	require.NoError(t, err)
	require.NoError(t, store.AddPart(context.Background(), a.ID, application.Part{Kind: application.KindAsset, ID: "as1"}))
}

func TestRelease(t *testing.T) {
	svc, store, scripts, assets, schema := released(t)
	ctx := context.Background()

	_, err := svc.Release(ctx, jane, "shop", "")
	require.ErrorIs(t, err, application.ErrNotAllowed, "the owner does not release; an administrator does")

	st, err := svc.StatusOf(ctx, "shop")
	require.NoError(t, err)
	assert.Nil(t, st.Current)
	assert.Len(t, st.Pending, 2, "both parts would be pinned")
	assert.Equal(t, []int{1, 2}, st.Migrations.Pending)

	rel, err := svc.Release(ctx, admin, "shop", "first")
	require.NoError(t, err)
	assert.Equal(t, 1, rel.Number)
	assert.Equal(t, application.ActionRelease, rel.Action)
	assert.Equal(t, []int{1, 2}, rel.Changes.Applied)
	assert.Equal(t, 2, rel.MigrationVersion)
	assert.Equal(t, 1, store.held["script/"+scriptA])

	scripts.scripts[scriptA].Version = 2
	assets.assets["as1"].CurrentVersion = 3
	st, err = svc.StatusOf(ctx, "shop")
	require.NoError(t, err)
	assert.Equal(t, 1, st.Current.Number)
	require.Len(t, st.Pending, 2)

	schema.failRelease = errors.New("migration 3 failed")
	_, err = svc.Release(ctx, admin, "shop", "")
	require.ErrorContains(t, err, "nothing was released")
	assert.Equal(t, 1, store.apps["app_shop"].CurrentRelease, "a release whose migration fails changes nothing")
	schema.failRelease = nil

	rel, err = svc.Release(ctx, admin, "shop", "second")
	require.NoError(t, err)
	assert.Equal(t, 2, rel.Number)
	assert.ElementsMatch(t, []application.PinChange{
		{Kind: application.KindScript, PartID: scriptA, From: 1, To: 2},
		{Kind: application.KindAsset, PartID: "as1", From: 1, To: 3},
	}, rel.Changes.Parts)

	delete(scripts.scripts, scriptA)
	_, err = svc.Release(ctx, admin, "shop", "")
	require.ErrorContains(t, err, "nothing was released: script", "a part that cannot be pinned refuses the release")
}

func TestRollback(t *testing.T) {
	svc, store, scripts, _, schema := released(t)
	ctx := context.Background()
	_, err := svc.Rollback(ctx, admin, "shop", 0)
	var refusedErr *RefusedError
	require.ErrorAs(t, err, &refusedErr, "nothing to roll back to before two releases")

	_, err = svc.Release(ctx, admin, "shop", "")
	require.NoError(t, err)
	scripts.scripts[scriptA].Version = 2
	schema.pending = []int{3}
	_, err = svc.Release(ctx, admin, "shop", "")
	require.NoError(t, err)

	_, err = svc.Rollback(ctx, jane, "shop", 0)
	require.ErrorIs(t, err, application.ErrNotAllowed)
	rel, err := svc.Rollback(ctx, admin, "shop", 0)
	require.NoError(t, err)
	assert.Equal(t, application.ActionRollback, rel.Action)
	assert.Equal(t, 1, rel.Restored)
	assert.Equal(t, []int{3}, rel.Changes.Reverted)
	assert.Equal(t, 1, store.held["script/"+scriptA], "the earlier script version is back behind the endpoint")

	schema.kept = "migration 3 has no down migration, so no migration was reverted"
	rel, err = svc.Rollback(ctx, admin, "shop", 2)
	require.NoError(t, err)
	assert.Equal(t, schema.kept, rel.Changes.MigrationsKept)

	scripts.scripts[scriptA].Version = 0 // the pinned version can no longer be read
	_, err = svc.Rollback(ctx, admin, "shop", 1)
	require.ErrorContains(t, err, "cannot be read")
}

func TestStatus_NamesProblems(t *testing.T) {
	svc, store, _, _, _ := released(t)
	ctx := context.Background()
	_, err := svc.AddPart(ctx, admin, "shop", application.KindSource, "orders-hook")
	require.NoError(t, err)
	svc.Sources = fakeSources{}
	store.apps["app_shop"].Parts = append(store.apps["app_shop"].Parts, application.Part{Kind: application.KindAsset, ID: "gone"})
	st, err := svc.StatusOf(ctx, "shop")
	require.NoError(t, err)
	assert.Len(t, st.Problems, 2)
}

func TestReleasedPartsAreAnAdministratorsToTakeOut(t *testing.T) {
	svc, store, _, _, _ := released(t)
	ctx := context.Background()
	_, err := svc.Release(ctx, admin, "shop", "")
	require.NoError(t, err)
	_, err = svc.RemovePart(ctx, jane, "shop", application.KindScript, scriptA)
	require.ErrorIs(t, err, application.ErrNotAllowed, "the owner may not take a pinned part out from behind the release")
	require.ErrorIs(t, svc.Delete(ctx, jane, "shop"), application.ErrNotAllowed, "nor delete a released application")
	_, err = svc.RemovePart(ctx, admin, "shop", application.KindScript, scriptA)
	require.NoError(t, err)
	store.failRec = nil
	require.NoError(t, svc.Delete(ctx, admin, "shop"))
}

func TestRecordStaleIsReported(t *testing.T) {
	svc, store, _, _, _ := released(t)
	store.failRec = application.ErrStale
	_, err := svc.Release(context.Background(), admin, "shop", "")
	require.ErrorIs(t, err, application.ErrStale)
}
