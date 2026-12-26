package apiknowledgewire

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/apiknowledge"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/vendortemplates"
	"github.com/txn2/mcp-data-platform/internal/vendorlinks"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/script"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

func TestFor_NoDatabaseIsNil(t *testing.T) {
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server:   platform.ServerConfig{Name: "apiknowledgewire-test", Transport: "http"},
		Semantic: platform.SemanticConfig{Provider: "noop"},
		Query:    platform.QueryConfig{Provider: "noop"},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	f := For(p, nil)
	assert.Nil(t, f)
	assert.Same(t, f, For(p, nil), "one feature per platform")
	assert.Nil(t, For(nil, nil))
	f.Mount(http.NewServeMux(), nil, nil)
	f.MountPortal(http.NewServeMux(), nil)
	f.Start(context.Background())
	f.Stop()
	f.withNotify(p, nil)
}

func testFeature(t *testing.T) *Feature {
	t.Helper()
	reg := persona.NewRegistry()
	for _, p := range []*persona.Persona{
		{Name: "eng", Roles: []string{"dp_eng"}, Priority: 10, Connections: persona.ConnectionRules{Allow: []string{"vl-*"}}},
		{Name: "sales", Roles: []string{"dp_sales"}, Priority: 5, Connections: persona.ConnectionRules{Allow: []string{"crm"}}},
		{Name: "admin", Roles: []string{"admin"}, Priority: 100, Connections: persona.ConnectionRules{Allow: []string{"*"}}},
	} {
		require.NoError(t, reg.Register(p))
	}
	return &Feature{
		personas: reg, isAdmin: func(roles []string) bool { return len(roles) > 0 && roles[0] == "admin" },
		trust: func() map[string][]vendorlinks.TrustRef {
			return map[string][]vendorlinks.TrustRef{
				"vectorline": {{Name: "vl-prod", Trusted: true}, {Name: "vl-test"}},
				"untrusted":  {{Name: "vl-other"}},
			}
		},
	}
}

// TestScope is the visibility rule: a caller sees a catalog's vendor pages
// only while a persona they hold reaches a trusted connection of it, an
// administrator included; the platform's own work sees every page.
func TestScope(t *testing.T) {
	f := testFeature(t)
	assert.Equal(t, knowledgepage.VendorAccess{All: true}, f.scope(context.Background()), "no caller: the platform's own work")

	tool := func(roles ...string) context.Context {
		pc := middleware.NewPlatformContext("r1")
		pc.Roles = roles
		return middleware.WithPlatformContext(context.Background(), pc)
	}
	assert.Equal(t, []string{"vectorline"}, f.scope(tool("dp_eng")).Catalogs)
	assert.Equal(t, knowledgepage.VendorAccess{Catalogs: []string{}}, f.scope(tool("dp_sales")), "no reach is no catalogs, never all")
	assert.Equal(t, []string{"vectorline"}, f.scope(tool("admin")).Catalogs, "an untrusted catalog is hidden from an administrator too")

	portal := access.ContextWithUser(context.Background(), &access.User{Email: "dana@example.com", Roles: []string{"dp_eng"}})
	assert.Equal(t, []string{"vectorline"}, f.scope(portal).Catalogs)

	assert.Equal(t, []string{"vl-prod"}, f.reach([]string{"dp_eng"}, "vectorline"), "only trusted connections")
	assert.Empty(t, f.reach([]string{"dp_eng"}, "untrusted"))
	assert.Equal(t, map[string][]string{"vectorline": {"vl-prod"}}, f.trusted(context.Background()))

	c := f.caller(vendortemplates.Caller{Email: "dana@example.com", Roles: []string{"dp_eng"}})
	assert.Equal(t, "eng", c.Persona)
}

type fakePages struct {
	states []knowledgepage.VendorPageState
}

func (*fakePages) ReconcileVendor(context.Context, string, []knowledgepage.VendorPage) (knowledgepage.VendorReconcileStats, error) {
	return knowledgepage.VendorReconcileStats{}, nil
}

func (*fakePages) HideVendorPage(context.Context, string, string) (bool, error) { return true, nil }

func (*fakePages) RestoreVendorPage(context.Context, string, string) (bool, error) {
	return true, nil
}

func (f *fakePages) VendorPages(context.Context, string) ([]knowledgepage.VendorPageState, error) {
	return f.states, nil
}

var sourceCols = []string{
	"catalog_id", "url", "hold_changes", "refresh_interval_seconds", "etag", "vendor_name", "entry_slug",
	"next_check_at", "last_checked_at", "last_result", "last_error", "last_applied_at", "updated_by", "updated_at",
}

func sourceRows() *sqlmock.Rows {
	return sqlmock.NewRows(sourceCols).AddRow("vectorline", "https://kb.example/x?key=k", false, 86400, "", "Vectorline", "overview",
		nil, nil, "", "", nil, "", time.Now())
}

func TestKnowledgeLinksAndTemplates(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.MatchExpectationsInOrder(false)
	f := testFeature(t)
	f.store = &apiknowledge.Store{DB: db}
	f.pages = &fakePages{states: []knowledgepage.VendorPageState{
		{Slug: "limits", Title: "Limits"}, {Slug: "old", Title: "Old", Hidden: true}, {Slug: "overview", Title: "Overview"},
	}}
	eng := access.ContextWithUser(context.Background(), &access.User{Email: "dana@example.com", Roles: []string{"dp_eng"}})

	mock.ExpectQuery("FROM api_catalog_knowledge WHERE").WillReturnRows(sourceRows())
	links := f.knowledgeLinks(eng, "vectorline")
	require.Len(t, links, 2, "a hidden page is not listed")
	assert.Equal(t, vendorlinks.Link{Reference: "mcp:knowledge_page:vectorline/overview", Title: "Overview", Entry: true, Slug: "vectorline/overview"}, links[0],
		"the entry page first")
	assert.Nil(t, f.knowledgeLinks(eng, "untrusted"))

	autoCols := []string{"catalog_id", "name", "version", "kind", "description", "source", "params", "recordings", "current", "created_at"}
	mock.ExpectQuery("WHERE current AND catalog_id").WillReturnRows(sqlmock.NewRows(autoCols).
		AddRow("vectorline", "embed", 1, apiknowledge.KindTemplate, "Embeds.", "def main():\n    pass\n", []byte("[]"), []byte("{}"), true, time.Now()).
		AddRow("vectorline", "batching", 1, apiknowledge.KindLibrary, "", "", []byte("[]"), []byte("{}"), true, time.Now()))
	mock.ExpectQuery("FROM api_catalog_knowledge WHERE").WillReturnRows(sourceRows())
	got := vendors{f: f}.Templates(eng)
	require.Len(t, got, 1, "a library is not a template")
	assert.Equal(t, "vectorline/embed", got[0].Name)
	assert.Equal(t, "Vectorline", got[0].Vendor)
	assert.Nil(t, vendors{f: f}.Templates(context.Background()), "no caller lists none")

	mock.ExpectQuery("AND current").WillReturnRows(sqlmock.NewRows(autoCols).
		AddRow("vectorline", "embed", 1, apiknowledge.KindTemplate, "", "def main():\n    pass\n", []byte("[]"), []byte("{}"), true, time.Now()))
	mock.ExpectQuery("FROM api_catalog_knowledge WHERE").WillReturnRows(sourceRows())
	ex, ok := vendors{f: f}.Template(eng, "vectorline/embed")
	require.True(t, ok)
	assert.Equal(t, "vectorline/embed", ex.Name)
	_, ok = vendors{f: f}.Template(eng, "untrusted/embed")
	assert.False(t, ok, "a catalog the caller does not see")
	_, ok = vendors{f: f}.Template(eng, "plain")
	assert.False(t, ok)
}

func TestLimitsAndFetcher(t *testing.T) {
	l := limitsOf(apicatalog.KnowledgeLimits{MaxPages: 3})
	assert.Equal(t, 3, l.MaxPages)
	assert.Equal(t, int64(apiknowledge.DefaultMaxArchiveBytes), l.MaxArchiveBytes, "a zero field takes its default")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte{0x50, 0x4b, 0x03, 0x04, 0xff})
	}))
	t.Cleanup(srv.Close)
	apicatalog.SetAllowPrivateCIDRs([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")})
	t.Cleanup(func() { apicatalog.SetAllowPrivateCIDRs(nil) })

	fetch := fetcher(1 << 20)
	got, err := fetch(context.Background(), srv.URL+"/vl.zip", "")
	require.NoError(t, err)
	assert.Equal(t, []byte{0x50, 0x4b, 0x03, 0x04, 0xff}, got.Data, "binary bytes survive")
	assert.Equal(t, `"v1"`, got.ETag)
	got, err = fetch(context.Background(), srv.URL+"/vl.zip", `"v1"`)
	require.NoError(t, err)
	assert.True(t, got.NotModified)
	_, err = fetch(context.Background(), "ftp://x", "")
	require.Error(t, err)

	_, err = fetcher(2)(context.Background(), srv.URL+"/vl.zip", "")
	assert.EqualError(t, err, "the archive is over the 2 bytes limit (apigateway.catalog_fetch.knowledge.max_archive_bytes)")
}

func TestNotifyWithoutChannels(t *testing.T) {
	f := testFeature(t)
	f.notify(context.Background(), apiknowledge.Notice{
		Catalog: "vectorline", Owners: apiknowledge.Owners{"dana@example.com": {{ID: "s1", Name: "nightly"}}},
	})
}

type fakeScripts struct {
	byName  map[string]*script.Script
	created []*script.Script
	authors []script.Author
}

func (f *fakeScripts) GetByName(_ context.Context, owner, name string) (*script.Script, error) {
	if sc, ok := f.byName[owner+"/"+name]; ok {
		return sc, nil
	}
	return nil, script.ErrNotFound
}

func (f *fakeScripts) GetByID(_ context.Context, id string) (*script.Script, error) {
	for _, sc := range f.created {
		if sc.ID == id {
			return sc, nil
		}
	}
	return nil, script.ErrNotFound
}

func (f *fakeScripts) Create(_ context.Context, sc *script.Script, author script.Author) error {
	sc.ID, sc.Version = "s1", 1
	sc.Loads = []string{"vectorline/batching@1", "plain@1"}
	f.created = append(f.created, sc)
	f.authors = append(f.authors, author)
	return nil
}

type fakeRecordings struct {
	held  map[string][]byte
	saved []scriptrec.Stored
	kept  []string
}

func (f *fakeRecordings) Save(_ context.Context, rec scriptrec.Stored) error {
	f.saved = append(f.saved, rec)
	return nil
}

func (f *fakeRecordings) Get(_ context.Context, id string) (*scriptrec.Stored, error) {
	if d, ok := f.held[id]; ok {
		return &scriptrec.Stored{RunID: id, Data: d}, nil
	}
	return nil, scriptrec.ErrNotFound
}

func (*fakeRecordings) Recent(context.Context, string, int) ([]scriptrec.Stored, error) {
	return nil, nil
}

func (f *fakeRecordings) Keep(_ context.Context, _, _ string, ids []string) error {
	f.kept = append(f.kept, ids...)
	return nil
}

func (*fakeRecordings) Purge(context.Context, time.Duration) (int64, error) { return 0, nil }

const adoptSource = "def main():\n    \"\"\"Returns one.\"\"\"\n    return 1\n\n" +
	"def test_main():\n    \"\"\"Main returns one.\"\"\"\n    testing.replay(\"run-a\")\n    assert.eq(main(), 1)\n"

func recording(t *testing.T, id string) []byte {
	t.Helper()
	data, err := scriptrec.Encode(&scriptrec.Recording{RunID: id, Preview: true})
	require.NoError(t, err)
	return data
}

// TestAdopt is "Use this": the copy is the person's, saved through the save
// gate, its catalog connection parameter narrowed to what they reach; a name
// they already hold, or a gate refusal, saves nothing.
func TestAdopt(t *testing.T) {
	ctx := context.Background()
	f := testFeature(t)
	scripts := &fakeScripts{byName: map[string]*script.Script{"dana@example.com/taken": {}}}
	recs := &fakeRecordings{held: map[string][]byte{}}
	f.scripts, f.gate = scripts, &scriptsave.Gate{Recordings: recs}
	tmpl := apiknowledge.VendorAutomation{
		Catalog: "vectorline", Name: "embed", Kind: apiknowledge.KindTemplate, Description: "Embeds.", Source: adoptSource,
		Recordings: map[string][]byte{"run-a": recording(t, "run-a")},
		Params:     []script.Param{{Name: "connection", Type: "string", UI: map[string]any{"connection": "catalog"}}},
	}
	dana := vendortemplates.Caller{Email: "dana@example.com", Roles: []string{"dp_eng"}}

	_, refusal, err := f.adopt(ctx, vendortemplates.Adoption{Template: tmpl, Caller: dana, Name: "taken"})
	require.NoError(t, err)
	assert.Contains(t, refusal, "already have an automation named taken")

	sc, refusal, err := f.adopt(ctx, vendortemplates.Adoption{Template: tmpl, Caller: dana, Name: "embed_tickets", Connection: "vl-prod", Connections: []string{"vl-prod"}})
	require.NoError(t, err)
	require.Empty(t, refusal)
	assert.Equal(t, "dana@example.com", sc.OwnerEmail, "the copy is the person's")
	assert.Equal(t, script.Author{Email: "dana@example.com", Roles: []string{"dp_eng"}}, scripts.authors[0], "it runs as them")
	assert.Equal(t, []string{"vl-prod"}, sc.Params[0].Values)

	bad := tmpl
	bad.Source = "import os\n"
	_, refusal, err = f.adopt(ctx, vendortemplates.Adoption{Template: bad, Caller: dana, Name: "broken"})
	require.NoError(t, err)
	assert.NotEmpty(t, refusal, "the gate refuses what it refuses for any save")
	assert.Len(t, scripts.created, 1)

	loads, err := f.loads(ctx, "s1")
	require.NoError(t, err)
	assert.Equal(t, []string{"vectorline/batching@1"}, loads, "only vendor libraries")
	_, err = f.loads(ctx, "none")
	require.ErrorIs(t, err, apiknowledge.ErrNotFound)

	assert.Equal(t, []string{"run-a"}, recs.kept, "the carried recording is kept with the copy")
	assert.Len(t, recs.saved, 1)
	assert.Empty(t, f.importGate(ctx, "vectorline", apiknowledge.Automation{Name: "embed", Source: adoptSource},
		map[string][]byte{"run-a": recording(t, "run-a")}, nil), "the archive's recordings replay at import")
	assert.NotEmpty(t, f.importGate(ctx, "vectorline", apiknowledge.Automation{Name: "bad", Source: "import os\n"}, nil, nil))
}

// TestCarry keeps a vendor's recording off one the deployment holds with
// other content, and saves only the ones it does not hold.
func TestCarry(t *testing.T) {
	ctx := context.Background()
	f := testFeature(t)
	recs := &fakeRecordings{held: map[string][]byte{"run-held": recording(t, "run-held"), "run-other": recording(t, "run-other")}}
	f.gate = &scriptsave.Gate{Recordings: recs}
	src := "def main():\n    \"\"\"D.\"\"\"\n    return 1\n\ndef test_a():\n    \"\"\"T.\"\"\"\n    testing.replay(\"run-new\")\n\ndef test_c():\n    \"\"\"T.\"\"\"\n    testing.replay(\"run-held\")\n"
	tmpl := apiknowledge.VendorAutomation{Source: src, Recordings: map[string][]byte{"run-new": recording(t, "run-new"), "run-held": recording(t, "run-held")}}
	carried, refusal, err := f.carry(ctx, tmpl)
	require.NoError(t, err)
	require.Empty(t, refusal)
	assert.Len(t, carried.data, 2)
	assert.Equal(t, map[string]bool{"run-new": true}, carried.fresh, "a recording held with the same content is not saved again")

	tmpl.Source += "\ndef test_b():\n    \"\"\"T.\"\"\"\n    testing.replay(\"run-other\")\n"
	tmpl.Recordings["run-other"] = recording(t, "run-vendor")
	_, refusal, err = f.carry(ctx, tmpl)
	require.NoError(t, err)
	assert.Contains(t, refusal, "held here with other content")

	sc := &script.Script{ID: "s9", Name: "x", Source: src}
	require.NoError(t, f.keep(ctx, sc, carried, f.caller(vendortemplates.Caller{Email: "dana@example.com"})))
	require.Len(t, recs.saved, 1)
	assert.Equal(t, "run-new", recs.saved[0].RunID)
}
