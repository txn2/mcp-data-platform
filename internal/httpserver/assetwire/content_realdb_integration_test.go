//go:build integration

package assetwire

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetbulk"
	"github.com/txn2/mcp-data-platform/internal/portal/assetlist"
	"github.com/txn2/mcp-data-platform/internal/portal/assetsimilar"
	"github.com/txn2/mcp-data-platform/internal/portal/assetstatus"
	"github.com/txn2/mcp-data-platform/internal/portal/collectionapi"
	"github.com/txn2/mcp-data-platform/internal/portal/duplicates"
	"github.com/txn2/mcp-data-platform/internal/portal/itembulk"
	"github.com/txn2/mcp-data-platform/internal/portal/itemuses"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/libraryapi"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalstore"
	"github.com/txn2/mcp-data-platform/internal/portal/versionlimit"
	"github.com/txn2/mcp-data-platform/internal/portal/whocan"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// site is the portal's own handler over a database, with the routes this
// package adds and one signed-in person at a time.
type site struct {
	db  *sql.DB
	mux *http.ServeMux
	as  *access.User
	// persona is what the persona gate says of as, "" for none.
	persona string
}

func person(name string) *access.User {
	return &access.User{UserID: "sub-" + name, Email: name + "@example.com", Roles: []string{name}}
}

func newSite(t *testing.T) *site {
	t.Helper()
	s := &site{db: testdb.New(t), mux: http.NewServeMux(), as: person("ann")}
	signed := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(portaldomain.WithCallerPersona(access.ContextWithUser(r.Context(), s.as), s.persona)))
		})
	}
	steps := undo.New(s.db)
	steps.Mount(s.mux, undo.Portal{SignedIn: signed, Gate: undotest.Open, Who: func(*http.Request) string { return s.as.Email }})
	members := func(_ context.Context, persona string) []string {
		if persona == "finance" {
			return []string{"kim@example.com", "bob@example.com"}
		}
		return nil
	}
	deps := portal.Deps{
		AssetStore: portalstore.NewPostgresAssetStore(s.db, nil), ShareStore: portalstore.NewPostgresShareStore(s.db),
		CollectionStore: portalstore.NewPostgresCollectionStore(s.db, nil), AdminRoles: []string{"boss"},
		PersonaMembers: members,
	}
	lists := &assetlist.Store{DB: s.db}
	who := whocan.Reader{DB: s.db, Members: members}
	s.mux.HandleFunc("POST /api/v1/portal/projects/{id}/links", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Kind, Item string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || r.PathValue("id") == "closed" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		s.runIn(r.Context(), t, `INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, r.PathValue("id"), in.Kind, in.Item, s.as.Email)
		w.WriteHeader(http.StatusNoContent)
	})
	s.mux.HandleFunc("DELETE /api/v1/portal/projects/{id}/links", func(w http.ResponseWriter, r *http.Request) {
		s.runIn(r.Context(), t, `DELETE FROM project_links WHERE project_id = $1 AND kind = $2 AND item_id = $3`, r.PathValue("id"), r.URL.Query().Get("kind"), r.URL.Query().Get("item"))
		w.WriteHeader(http.StatusNoContent)
	})
	deps.Mounts = append(deps.Mounts,
		assetstatus.Mount(assetstatus.New(s.db), deps.AssetStore),
		assetbulk.Mount(assetbulk.Config{Assets: deps.AssetStore, DB: s.db, Steps: steps, Projects: s.mux}),
		assetlist.Mount(lists), versionlimit.Mount(s.db, deps.AssetStore, nil), itemuses.Mount(s.db, deps.AssetStore),
		duplicates.Mount(duplicates.Config{Library: library.New(s.db, assetsimilar.New(s.db)), Assets: deps.AssetStore, DB: s.db, Who: who}),
		libraryapi.Mount(libraryapi.Config{Library: library.New(s.db, assetsimilar.New(s.db)), Assets: deps.AssetStore, Collections: deps.CollectionStore}), whocan.Mount(who, deps.AssetStore, deps.CollectionStore),
		collectionapi.Mount(collectionapi.Config{Collections: deps.CollectionStore, Lists: lists, DB: s.db, Who: who, Undo: steps, Projects: s.mux}),
	)
	s.mux.Handle("/", portal.NewHandler(deps, signed))
	return s
}

func (s *site) runIn(ctx context.Context, t *testing.T, q string, args ...any) {
	t.Helper()
	_, err := s.db.ExecContext(ctx, q, args...)
	assert.NoError(t, err)
}

func (s *site) run(t *testing.T, q string, args ...any) {
	t.Helper()
	_, err := s.db.ExecContext(context.Background(), q, args...)
	require.NoError(t, err)
}

func (s *site) do(t *testing.T, method, path, body string, into any) int {
	t.Helper()
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, path, bytes.NewBufferString(body)))
	if into != nil {
		require.Less(t, rec.Code, 300, "%s %s: %s", method, path, rec.Body.String())
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), into), rec.Body.String())
	}
	return rec.Code
}

func (s *site) asset(t *testing.T, id, owner, tags string) {
	t.Helper()
	s.run(t, `INSERT INTO portal_assets (id, owner_id, owner_email, name, description, content_type, s3_bucket, s3_key, size_bytes, tags)
		VALUES ($1, $2, $3, 'Asset ' || $1, 'about ' || $1, 'text/csv', 'b', $1, 1, $4::jsonb)`, id, "sub-"+owner, owner+"@example.com", tags)
}

func (s *site) collection(t *testing.T, id, owner string, assets ...string) {
	t.Helper()
	s.run(t, `INSERT INTO portal_collections (id, owner_id, owner_email, name, description) VALUES ($1, $2, $3, 'Pack ' || $1, 'For the Monday meeting')`, id, "sub-"+owner, owner+"@example.com")
	s.run(t, `INSERT INTO portal_collection_sections (id, collection_id, title, position) VALUES ($1, $2, 'First', 0)`, "s-"+id, id)
	for i, a := range assets {
		s.run(t, `INSERT INTO portal_collection_items (id, section_id, asset_id, position) VALUES ($1, $2, $3, $4)`, id+"-"+a, "s-"+id, a, i)
	}
}

func (s *site) share(t *testing.T, id, column, target, how, with string) {
	t.Helper()
	s.run(t, `INSERT INTO portal_shares (id, `+column+`, token, created_by, permission, `+how+`) VALUES ($1, $2, $1, 'ann@example.com', 'viewer', $3)`, id, target, with)
}

func (s *site) one(t *testing.T, q string, args ...any) string {
	t.Helper()
	var v string
	require.NoError(t, s.db.QueryRowContext(context.Background(), q, args...).Scan(&v))
	return v
}

const (
	bulkPath   = "/api/v1/portal/assets/bulk"
	collPath   = "/api/v1/portal/collections/"
	liveShares = `SELECT COALESCE(string_agg(COALESCE(shared_with_email, '') || shared_with_persona || ':' || permission, ' ' ORDER BY shared_with_email, shared_with_persona), '') FROM portal_shares WHERE NOT revoked AND COALESCE(asset_id, collection_id) = $1`
)

// Every bulk action on assets is taken back to what each asset was (#3354).
func TestRealDB_AssetBulkUndo(t *testing.T) {
	s := newSite(t)
	s.asset(t, "a", "ann", `["Finance"]`)
	s.asset(t, "b", "ann", `["finance", "q3"]`)
	s.asset(t, "zed", "zed", `["finance"]`)
	s.collection(t, "c", "ann", "b")
	s.run(t, `INSERT INTO projects (id, name, created_by) VALUES ('p1', 'One', 'ann@example.com'), ('p2', 'Two', 'ann@example.com')`)
	s.run(t, `INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ('p1', 'asset', 'b', 'ann@example.com')`)
	s.share(t, "old", "asset_id", "a", "shared_with_email", "bob@example.com")
	tags := `SELECT tags::text FROM portal_assets WHERE id = $1`

	apply := func(body string) assetbulk.Result {
		var out assetbulk.Result
		require.Equal(t, http.StatusOK, s.do(t, http.MethodPost, bulkPath, body, &out))
		return out
	}
	back := func(out assetbulk.Result) int {
		require.NotNil(t, out.Undo, "%+v", out)
		return s.do(t, http.MethodPost, "/api/v1/portal/undo/"+out.Undo.ID, "", nil)
	}

	out := apply(`{"action":"add_tags","asset_ids":["a","b","zed","nowhere"],"tags":["q3"]}`)
	assert.Equal(t, []string{"a", "b"}, out.Applied)
	assert.Len(t, out.Skipped, 2)
	assert.JSONEq(t, `["Finance", "q3"]`, s.one(t, tags, "a"))
	assert.Equal(t, http.StatusOK, back(out))
	assert.JSONEq(t, `["Finance"]`, s.one(t, tags, "a"))
	assert.JSONEq(t, `["finance"]`, s.one(t, tags, "zed"))
	assert.Equal(t, http.StatusNotFound, back(out), "taken back once")

	out = apply(`{"action":"remove_tags","asset_ids":["a","b"],"tags":["finance"]}`)
	s.run(t, `UPDATE portal_assets SET tags = '["new"]' WHERE id = 'a'`)
	assert.Equal(t, http.StatusOK, back(out))
	assert.JSONEq(t, `["new"]`, s.one(t, tags, "a"), "changed since, so left alone")
	assert.JSONEq(t, `["finance", "q3"]`, s.one(t, tags, "b"))

	out = apply(`{"action":"share","asset_ids":["a","b"],"shares":[{"shared_with_email":"bob@example.com","permission":"editor"},{"shared_with_email":"kim@example.com"}]}`)
	assert.Equal(t, []string{"a", "b"}, out.Applied)
	assert.Equal(t, "bob@example.com:editor kim@example.com:viewer", s.one(t, liveShares, "a"))
	assert.Equal(t, http.StatusOK, back(out))
	assert.Equal(t, "bob@example.com:viewer", s.one(t, liveShares, "a"), "a share that was there has its permission back")
	assert.Empty(t, s.one(t, liveShares, "b"))

	out = apply(`{"action":"add_to_collection","asset_ids":["a"],"collection_id":"c"}`)
	assert.Equal(t, []string{"a"}, out.Applied)
	assert.Equal(t, http.StatusOK, back(out))
	assert.Equal(t, "1", s.one(t, `SELECT COUNT(*)::text FROM portal_collection_items WHERE section_id = 's-c'`))

	links := `SELECT COALESCE(string_agg(item_id || '-' || project_id, ' ' ORDER BY item_id, project_id), '') FROM project_links`
	out = apply(`{"action":"add_to_project","asset_ids":["a","b"],"project_ids":["p1","p2"]}`)
	assert.Equal(t, []string{"a", "b"}, out.Applied)
	assert.Equal(t, "a-p1 a-p2 b-p1 b-p2", s.one(t, links))
	assert.Equal(t, http.StatusOK, back(out))
	assert.Equal(t, "b-p1", s.one(t, links), "what was in a project before stays in it")
	out = apply(`{"action":"add_to_project","asset_ids":["a"],"project_ids":["closed"]}`)
	assert.Empty(t, out.Applied)
	assert.Nil(t, out.Undo)

	out = apply(`{"action":"set_status","asset_ids":["a"],"status":"draft"}`)
	assert.Equal(t, http.StatusOK, back(out))
	assert.Equal(t, "0", s.one(t, `SELECT COUNT(*)::text FROM portal_asset_status WHERE asset_id = 'a'`))
}

// The list of collections holds and counts what the reader can open (#3360).
func TestRealDB_CollectionList(t *testing.T) {
	s := newSite(t)
	s.asset(t, "a", "ann", `["Finance"]`)
	s.asset(t, "b", "ann", `["finance", "q3"]`)
	s.asset(t, "secret", "zed", `["merger"]`)
	s.collection(t, "c1", "ann", "a", "b", "secret")
	s.collection(t, "empty", "ann")
	s.collection(t, "zeds", "zed", "secret")
	s.share(t, "s1", "collection_id", "c1", "shared_with_persona", "finance")
	s.run(t, `INSERT INTO portal_favorites (user_id, target_type, target_id) VALUES ('sub-ann', 'collection', 'c1')`)

	var page assetlist.CollectionPage
	s.do(t, http.MethodGet, collPath+"list?sort=name", "", &page)
	require.Len(t, page.Items, 2)
	c1 := page.Items[0]
	assert.Equal(t, "Pack c1", c1.Name)
	assert.Equal(t, 2, c1.Assets, "an asset the reader cannot open is not counted")
	require.Len(t, c1.First, 2)
	assert.Equal(t, []string{"a", "csv"}, []string{c1.First[0].ID, c1.First[0].Kind})
	assert.True(t, c1.Mine)
	assert.True(t, c1.Starred)
	assert.Equal(t, "owner", c1.Permission)
	require.NotNil(t, c1.Shared)
	assert.Equal(t, 1, c1.Shared.Personas)

	var place listquery.Place
	s.do(t, http.MethodGet, collPath+"empty/place?sort=name", "", &place)
	assert.Equal(t, listquery.Place{Previous: "c1", Position: 2, Total: 2}, place)
	place = listquery.Place{}
	s.do(t, http.MethodGet, collPath+"zeds/place?sort=name", "", &place)
	assert.Equal(t, listquery.Place{Total: 2}, place, "a collection of somebody else has no place")
	place = listquery.Place{}
	s.do(t, http.MethodGet, "/api/v1/portal/assets/b/place?sort=-name&f.tag=finance", "", &place)
	assert.Equal(t, listquery.Place{Next: "a", Position: 1, Total: 2}, place)
	place = listquery.Place{}
	s.do(t, http.MethodGet, "/api/v1/portal/assets/secret/place", "", &place)
	assert.Zero(t, place.Position)

	total := func(query string) int {
		var p assetlist.CollectionPage
		s.do(t, http.MethodGet, collPath+"list?"+query, "", &p)
		return p.Total
	}
	assert.Equal(t, 1, total("f.assets=none"))
	assert.Equal(t, 1, total("f.tag=FINANCE"))
	assert.Zero(t, total("f.tag=merger"), "a tag inside an asset the reader cannot open finds nothing")
	assert.Zero(t, total("q=merger"))
	assert.Equal(t, 1, total("q=finance"))
	assert.Equal(t, 2, total("q=monday+meeting"))
	assert.Equal(t, 1, total("f.starred=yes&f.scope=mine&f.project=none"))
	assert.Equal(t, http.StatusBadRequest, s.do(t, http.MethodGet, collPath+"list?f.assets=many", "", nil))
	assert.Equal(t, http.StatusForbidden, s.do(t, http.MethodGet, collPath+"list?everyone=true", "", nil))

	s.as = person("kim")
	page = assetlist.CollectionPage{}
	s.do(t, http.MethodGet, collPath+"list", "", &page)
	assert.Equal(t, 0, page.All, "shared with a persona that this reader has not")

	s.as = person("boss")
	page = assetlist.CollectionPage{}
	s.do(t, http.MethodGet, collPath+"list?everyone=true&sort=name", "", &page)
	require.Equal(t, 3, page.Total)
	assert.Equal(t, 3, page.Items[0].Assets)
	assert.Equal(t, "person", page.Items[0].OwnerState)
}

// The page of a collection tells each reader what they may know (#3361).
func TestRealDB_CollectionPage(t *testing.T) {
	s := newSite(t)
	s.asset(t, "a", "ann", `[]`)
	s.asset(t, "b", "ann", `[]`)
	s.asset(t, "gone", "ann", `[]`)
	s.asset(t, "secret", "zed", `[]`)
	s.run(t, `UPDATE portal_assets SET deleted_at = NOW() WHERE id = 'gone'`)
	s.collection(t, "c", "ann", "a", "b", "gone", "secret")
	s.share(t, "s1", "collection_id", "c", "shared_with_email", "bob@example.com")
	s.share(t, "s2", "collection_id", "c", "shared_with_persona", "finance")
	s.share(t, "s3", "collection_id", "c", "access_mode", "public")

	var page collectionapi.Page
	s.do(t, http.MethodGet, collPath+"c/page", "", &page)
	assert.Equal(t, 4, page.Assets)
	assert.Equal(t, 4, page.Sections[0].Assets)
	assert.True(t, page.CanManage)
	assert.Empty(t, page.SharedBy)
	assert.Equal(t, 3, page.Who.Total, "ann, bob and kim: bob is let in twice and counted once")
	assert.True(t, page.Who.Link)
	assert.Equal(t, whocan.Person{Email: "bob@example.com", Why: []string{"Shared with them", "Persona finance"}}, page.Who.People[1])
	assert.Equal(t, []whocan.Persona{{Name: "finance", People: 2}}, page.Who.Personas)

	var held collectionapi.Assets
	s.do(t, http.MethodGet, collPath+"c/assets/list", "", &held)
	require.Len(t, held.Items, 4)
	assert.NotNil(t, held.Items[0].Asset)
	assert.Nil(t, held.Items[2].Asset, "deleted")
	assert.Nil(t, held.Items[3].Asset, "not shared with ann")
	held = collectionapi.Assets{}
	s.do(t, http.MethodGet, collPath+"c/assets/list?q=about", "", &held)
	assert.Equal(t, 2, held.Total, "a search does not tell what an asset the reader cannot open is called")

	s.as = person("bob")
	page = collectionapi.Page{}
	s.do(t, http.MethodGet, collPath+"c/page", "", &page)
	assert.Equal(t, "ann@example.com", page.SharedBy)
	assert.False(t, page.CanEdit)
	assert.True(t, page.Who.Link)
	assert.False(t, page.Who.Counted, "a viewer is not told how many others there are")
	assert.Zero(t, page.Who.Total)
	assert.Empty(t, page.Who.People)

	held = collectionapi.Assets{}
	s.do(t, http.MethodGet, collPath+"c/assets/list?per_page=1&page=2&section=s-c", "", &held)
	require.Len(t, held.Items, 1)
	assert.Equal(t, "b", held.Items[0].AssetID)
	assert.Equal(t, 4, held.Total)
	assert.Equal(t, http.StatusForbidden, s.do(t, http.MethodDelete, collPath+"c/items/c-a", "", nil))

	// Someone of two personas is told who shared it with one of them.
	kim := person("kim")
	kim.Roles = []string{"finance", "ops"}
	s.as, s.persona = kim, "finance+ops"
	page = collectionapi.Page{}
	s.do(t, http.MethodGet, collPath+"c/page", "", &page)
	assert.Equal(t, "ann@example.com", page.SharedBy)
	s.persona = ""

	s.as = person("zed")
	for _, path := range []string{"c/page", "c/assets/list", "c/who-can-open", "nowhere/page"} {
		assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodGet, collPath+path, "", nil), path)
	}
	assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodDelete, collPath+"c/items/c-a", "", nil))
	assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodGet, "/api/v1/portal/assets/a/who-can-open", "", nil))

	s.as = person("ann")
	page = collectionapi.Page{}
	s.do(t, http.MethodDelete, collPath+"c/items/c-a", "", &page)
	assert.Equal(t, 3, page.Assets, "the answer is the collection as it is now")
	assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodDelete, collPath+"c/items/c-a", "", nil))
	page = collectionapi.Page{}
	s.do(t, http.MethodGet, collPath+"c/page", "", &page)
	assert.Equal(t, "ann@example.com", page.UpdatedBy)
	assert.Equal(t, 3, page.Assets)

	var who whocan.Answer
	s.do(t, http.MethodGet, "/api/v1/portal/assets/b/who-can-open", "", &who)
	assert.Equal(t, 3, who.Total, "a collection lets its readers open what is in it")
	assert.Contains(t, who.People[1].Why, "Collection Pack c")
	s.run(t, `INSERT INTO users (email, no_access) VALUES ('kim@example.com', TRUE)`)
	who = whocan.Answer{}
	s.do(t, http.MethodGet, "/api/v1/portal/assets/b/who-can-open", "", &who)
	assert.Equal(t, 2, who.Total, "someone whose access ended opens nothing")
}

// Several collections at once, each by its own route (#3360).
func TestRealDB_CollectionBulk(t *testing.T) {
	s := newSite(t)
	s.collection(t, "c1", "ann")
	s.collection(t, "c2", "ann")
	s.collection(t, "zeds", "zed")
	var out itembulk.Done
	s.do(t, http.MethodPost, collPath+"bulk", `{"action":"share","ids":["c1","c2","zeds"],"args":{"shares":[{"shared_with_email":"bob@example.com"}]}}`, &out)
	assert.Equal(t, []string{"c1", "c2"}, out.Applied)
	require.Len(t, out.Skipped, 1)
	assert.Equal(t, "bob@example.com:viewer", s.one(t, liveShares, "c1"))
	require.NotNil(t, out.Undo)
	assert.Equal(t, http.StatusOK, s.do(t, http.MethodPost, "/api/v1/portal/undo/"+out.Undo.ID, "", nil))
	assert.Empty(t, s.one(t, liveShares, "c1"))

	out = itembulk.Done{}
	s.do(t, http.MethodPost, collPath+"bulk", `{"action":"trash","ids":["c1","zeds"]}`, &out)
	assert.Equal(t, []string{"c1"}, out.Applied)
	assert.Nil(t, out.Undo, "Trash gives them back")
	assert.Equal(t, "1", s.one(t, `SELECT COUNT(*)::text FROM portal_collections WHERE deleted_at IS NOT NULL`))
	for _, body := range []string{`{"action":"explode","ids":["c1"]}`, `{"action":"share","ids":["c1"]}`, `{"action":"trash","ids":[]}`, `no`} {
		assert.Equal(t, http.StatusBadRequest, s.do(t, http.MethodPost, collPath+"bulk", body, nil), body)
	}
}
