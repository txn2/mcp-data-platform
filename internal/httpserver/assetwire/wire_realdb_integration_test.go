//go:build integration

package assetwire

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetlist"
	"github.com/txn2/mcp-data-platform/internal/portal/filelist"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/trashapi"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
	"github.com/txn2/mcp-data-platform/internal/portal/viewsapi"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// newWired is a platform of its own with every route Wire adds to its portal.
func newWired(t *testing.T) (*site, *platform.Platform) {
	t.Helper()
	db, dsn := testdb.NewWithDSN(t)
	on, days := true, 12
	reg := persona.NewRegistry()
	for _, p := range []*persona.Persona{
		{Name: "analyst", Roles: []string{"ann", "bob"}},
		{Name: "reader", Roles: []string{"kim"}},
		{Name: "supplier", Roles: []string{"nora"}, External: true},
	} {
		require.NoError(t, reg.Register(p))
	}
	cfg := &platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
		Database: platform.DatabaseConfig{DSN: dsn}, Portal: platform.PortalConfig{Enabled: &on, PublicBaseURL: "https://data.example.com"},
		Resources: platform.ResourcesConfig{Managed: platform.ManagedResourcesCfg{Enabled: &on}},
	}
	cfg.Portal.DeletedRetentionDays = days
	p, err := platform.New(platform.WithConfig(cfg), platform.WithPersonaRegistry(reg))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })

	s := &site{db: db, mux: http.NewServeMux(), as: person("ann")}
	signed := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			held, _ := reg.GetForRoles(s.as.Roles)
			h.ServeHTTP(w, r.WithContext(portaldomain.WithCallerPersona(access.ContextWithUser(r.Context(), s.as), held.Name)))
		})
	}
	steps := undo.New(db)
	steps.Mount(s.mux, undo.Portal{SignedIn: signed, Gate: undotest.Open, Who: func(*http.Request) string { return s.as.Email }})
	deps := portal.Deps{
		AssetStore: p.PortalAssetStore(), ShareStore: p.PortalShareStore(), VersionStore: p.PortalVersionStore(), CollectionStore: p.PortalCollectionStore(),
		Personas: func() []portal.SharePersona { return []portal.SharePersona{{Name: "analyst"}, {Name: "reader"}} },
		PersonaResolver: func(roles []string) *portal.PersonaInfo {
			held, _ := reg.GetForRoles(roles)
			return &portal.PersonaInfo{Name: held.Name, Portal: persona.PortalAccess{External: held.External}, SharingDenied: roles[0] == "kim"}
		},
	}
	Wire(&deps, p, Shared{Undo: steps, Projects: s.mux, Claims: func(r *http.Request) (*resource.Claims, error) {
		held, _ := reg.GetForRoles(s.as.Roles)
		c := resource.BuildClaims(s.as.UserID, s.as.Email, held.Name, s.as.Roles, false)
		return &c, nil
	}})
	s.mux.Handle("/", portal.NewHandler(deps, signed))
	return s, p
}

// TestRealDB_AViewThroughTheServersWiring: a view is saved, shared and run
// through what the server mounts, by who may, for who may open what it finds.
func TestRealDB_AViewThroughTheServersWiring(t *testing.T) {
	s, _ := newWired(t)
	s.asset(t, "a1", "ann", `["fin"]`)
	s.asset(t, "a2", "ann", `["fin"]`)
	s.asset(t, "a3", "ann", `[]`)
	s.share(t, "sh1", "asset_id", "a1", "shared_with_persona", "analyst")

	var v views.View
	s.do(t, http.MethodPost, "/api/v1/portal/views", `{"name":"Finance","list":{"filters":{"tag":["fin"]},"sort":"name"}}`, &v)
	shares := "/api/v1/portal/views/" + v.ID + "/shares"
	assert.Equal(t, http.StatusBadRequest, s.do(t, http.MethodPost, shares, `{"shared_with_persona":"nobodys"}`, nil), "a persona there is not")
	s.do(t, http.MethodPost, shares, `{"everyone":true}`, new(views.Share))
	assert.Less(t, s.do(t, http.MethodPut, "/api/v1/portal/favorites/view/"+v.ID, "", nil), 300)

	found := func(who string) (names []string, total int) {
		s.as = person(who)
		var out viewsapi.RunResponse
		s.do(t, http.MethodGet, "/api/v1/portal/views/"+v.ID+"/run", "", &out)
		names = []string{}
		for i := range out.Data {
			names = append(names, out.Data[i].ID)
		}
		return names, out.Total
	}
	got, _ := found("ann")
	assert.Equal(t, []string{"a1", "a2"}, got)
	got, total := found("bob")
	assert.Equal(t, []string{"a1"}, got, "the one shared with him")
	assert.Equal(t, 1, total)

	s.as = person("nora")
	assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodGet, "/api/v1/portal/views/"+v.ID+"/run", "", nil), "everyone here is nobody from outside")

	var list struct{ Items []viewsapi.Row }
	s.as = person("ann")
	s.do(t, http.MethodGet, "/api/v1/portal/views/list", "", &list)
	require.Len(t, list.Items, 1)
	assert.True(t, list.Items[0].Mine && list.Items[0].Starred)
	s.as = person("bob")
	s.do(t, http.MethodGet, "/api/v1/portal/views/list", "", &list)
	require.Len(t, list.Items, 1)
	assert.False(t, list.Items[0].Mine || list.Items[0].Starred, "a star is of who gave it")

	s.as = person("kim")
	var own views.View
	s.do(t, http.MethodPost, "/api/v1/portal/views", `{"name":"Mine","filters":{}}`, &own)
	assert.Equal(t, http.StatusForbidden, s.do(t, http.MethodPost, "/api/v1/portal/views/"+own.ID+"/shares", `{"everyone":true}`, nil), "her persona shares nothing")
}

// TestRealDB_TrashThroughTheServersWiring: assets, files and views lie in one
// Trash for the days the deployment keeps them, each for who deleted it.
func TestRealDB_TrashThroughTheServersWiring(t *testing.T) {
	s, _ := newWired(t)
	s.asset(t, "a1", "ann", `[]`)
	s.asset(t, "b1", "bob", `[]`)
	s.run(t, `UPDATE portal_assets SET deleted_at = NOW(), deleted_by = owner_email`)
	s.file(t, "f1", "user", "sub-ann", "", "Notes", "text", "ann")
	s.run(t, `UPDATE resources SET deleted_at = NOW(), deleted_by = 'ann@example.com', deleted_from_scope = scope, deleted_from_scope_id = scope_id, deleted_from_uri = uri`)
	var v views.View
	s.do(t, http.MethodPost, "/api/v1/portal/views", `{"name":"Old","filters":{}}`, &v)
	require.Less(t, s.do(t, http.MethodDelete, "/api/v1/portal/views/"+v.ID, "", nil), 300)

	held := func() map[string]string {
		var page trashapi.Page
		s.do(t, http.MethodGet, "/api/v1/portal/trash/list", "", &page)
		assert.Equal(t, 12, page.RetentionDays)
		out := map[string]string{}
		for _, it := range page.Items {
			out[it.ID] = it.Kind
			assert.WithinDuration(t, it.DeletedAt.Add(12*24*time.Hour), it.PurgeAt, time.Minute)
		}
		return out
	}
	assert.Equal(t, map[string]string{"a1": "asset", "f1": "resource", v.ID: "view"}, held(), "nobody else's")

	restore := func(kind, id string) int {
		return s.do(t, http.MethodPost, "/api/v1/portal/trash/"+kind+"/"+id+"/restore", "", nil)
	}
	assert.Equal(t, http.StatusNotFound, restore("asset", "b1"), "bob's")
	for id, kind := range map[string]string{"a1": "asset", "f1": "resource", v.ID: "view"} {
		assert.Less(t, restore(kind, id), 300, kind)
	}
	assert.Empty(t, held())

	var files filelist.Page
	s.do(t, http.MethodGet, "/api/v1/portal/resources/list", "", &files)
	require.Len(t, files.Items, 1)
	assert.Equal(t, "f1", files.Items[0].ID)
	var assets assetlist.Page
	s.do(t, http.MethodGet, "/api/v1/portal/assets/list", "", &assets)
	assert.Equal(t, 1, assets.Total)

	require.Less(t, s.do(t, http.MethodDelete, "/api/v1/portal/views/"+v.ID, "", nil), 300)
	require.Less(t, s.do(t, http.MethodDelete, "/api/v1/portal/trash/view/"+v.ID, "", nil), 300)
	assert.Equal(t, "0", s.one(t, `SELECT COUNT(*)::text FROM portal_views WHERE id = $1`, v.ID))
}

// TestRealDB_WhoIsRemindedOfAnAsset: who verified an asset is told a week
// before that ends, and the owner of what used a deleted asset that it is
// gone, unless they cannot open the asset the mail would name.
func TestRealDB_WhoIsRemindedOfAnAsset(t *testing.T) {
	s, p := newWired(t)
	for id, owner := range map[string]string{"soon": "ann", "later": "ann", "closed": "ann", "gone": "ann", "user": "bob"} {
		s.asset(t, id, owner, `[]`)
	}
	s.run(t, `INSERT INTO portal_asset_verifications (asset_id, verified_by, verified_version, expires_at) VALUES
		('soon', 'ann@example.com', 1, NOW() + INTERVAL '3 days'), ('later', 'ann@example.com', 1, NOW() + INTERVAL '30 days'),
		('closed', 'eve@example.com', 1, NOW() + INTERVAL '3 days')`)
	s.run(t, `UPDATE portal_assets SET deleted_at = NOW() - INTERVAL '2 hours', deleted_by = 'ann@example.com' WHERE id = 'gone'`)
	s.run(t, `INSERT INTO portal_asset_links (from_asset_id, to_asset_id) VALUES ('user', 'gone')`)

	notify, err := notifydelivery.New(notifydelivery.Config{DB: s.db})
	require.NoError(t, err)
	reminder, gone := reminders(p, p.PortalAssetStore(), notify.Enqueuer())
	for range 2 { // each is told once, however often the passes run
		require.NoError(t, reminder.Pass(t.Context()))
		require.NoError(t, gone.Pass(t.Context()))
	}
	assert.Equal(t, "ann@example.com closed,ann@example.com soon,bob@example.com user",
		s.one(t, `SELECT string_agg(recipient || ' ' || (payload->>'item_id'), ',' ORDER BY recipient, payload->>'item_id') FROM notifications`),
		"eve verified an asset she can no longer open")

	stopped := make(chan struct{})
	go func() { StartReminders(t.Context(), p, notify)(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the reminders do not stop when the server does")
	}
}

// TestRealDB_NothingToWire: a server without a database or without notifications has
// neither the routes nor the reminders, and starts.
func TestRealDB_NothingToWire(t *testing.T) {
	deps := portal.Deps{}
	Wire(&deps, nil, Shared{})
	assert.Empty(t, deps.Mounts)
	StartReminders(t.Context(), nil, nil)()

	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	Wire(&deps, p, Shared{})
	assert.Empty(t, deps.Mounts)
}
