//go:build integration

package trashapi_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcetrash"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/libraryapi"
	"github.com/txn2/mcp-data-platform/internal/portal/portalpurge"
	"github.com/txn2/mcp-data-platform/internal/portal/trashapi"
	"github.com/txn2/mcp-data-platform/internal/portal/viewtrash"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

const day = 24 * time.Hour

// blobs is a store in memory. Items are purged at the same time, as objects are
// deleted from S3.
type blobs struct {
	mu   *sync.Mutex
	held map[string]string
}

func (blobs) PutObject(context.Context, string, string, []byte, string) error { return nil }

func (blobs) PutObjectStream(context.Context, string, string, io.Reader, string) (int64, error) {
	return 0, nil
}

func (b blobs) GetObject(_ context.Context, _, key string) (body []byte, contentType string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return []byte(b.held[key]), "text/csv", nil
}

func (b blobs) DeleteObject(_ context.Context, _, key string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.held, key)
	return nil
}

func (blobs) Close() error { return nil }

type world struct {
	t                *testing.T
	db               *sql.DB
	mux              *http.ServeMux
	objects          blobs
	restored, erased []string
}

func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	_, err := w.db.Exec(query, args...)
	require.NoError(w.t, err, query)
}

func claimsOf(r *http.Request) (*resource.Claims, error) {
	u := access.GetUser(r.Context())
	return &resource.Claims{Sub: u.UserID, Email: u.Email, IsAdmin: u.UserID == "root"}, nil
}

func (w *world) ask(user, method, path, body string, into any) int {
	w.t.Helper()
	r := httptest.NewRequest(method, "/api/v1/portal/trash"+path, strings.NewReader(body))
	if user != "" {
		u := &access.User{UserID: user, Email: user + "@example.com"}
		if user == "root" {
			u.Roles = []string{"admin"}
		}
		r = r.WithContext(access.ContextWithUser(r.Context(), u))
	}
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, r)
	if into != nil {
		require.NoError(w.t, json.Unmarshal(rec.Body.Bytes(), into), rec.Body.String())
	}
	return rec.Code
}

func (w *world) list(user, query string) (trashapi.Page, []string) {
	w.t.Helper()
	var p trashapi.Page
	require.Equal(w.t, http.StatusOK, w.ask(user, http.MethodGet, "/list?"+query, "", &p))
	ids := []string{}
	for _, it := range p.Items {
		ids = append(ids, it.ID)
	}
	return p, ids
}

// deleted fills Trash: ann's asset, collection, view and file, and ben's asset
// and file, one of them in a library everybody reads.
func deleted(t *testing.T) *world {
	db := testdb.New(t)
	w := &world{t: t, db: db, objects: blobs{&sync.Mutex{}, map[string]string{"k/a1": "store,sales\n", "f1/x.csv": "a,b\n", "f2/x.csv": "c\n"}}}
	w.exec(`INSERT INTO users (email, first_name, last_name, source) VALUES ('ann@example.com','Ann','Lee','test'), ('ben@example.com','Ben','Ortiz','test')`)
	w.exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, description, content_type, s3_bucket, s3_key, size_bytes, tags, provenance, deleted_at, deleted_by) VALUES
		('a1','ann','ann@example.com','Old pricing','','text/csv','b','k/a1',10,'[]','{}',NOW() - INTERVAL '1 day','ben@example.com'),
		('a2','ann','ann@example.com','Live one','','text/csv','b','k/a2',10,'[]','{}',NULL,''),
		('a3','ben','ben@example.com','Secret plan','','text/csv','b','k/a3',10,'[]','{}',NOW(),'ben@example.com'),
		('a4','ben','ben@example.com','Hidden inside','','text/csv','b','k/a4',10,'[]','{}',NULL,'')`)
	w.exec(`INSERT INTO portal_asset_versions (id, asset_id, version, s3_key, s3_bucket, content_type, size_bytes) VALUES ('v1','a1',1,'k/a1','b','text/csv',1)`)
	w.exec(`INSERT INTO portal_asset_links (from_asset_id, to_asset_id) VALUES ('a2','a1')`)
	w.exec(`INSERT INTO portal_collections (id, owner_id, owner_email, name, deleted_at, deleted_by) VALUES ('c1','ann','ann@example.com','Monday call',NOW() - INTERVAL '25 days','ann@example.com'),
		('c2','ann','ann@example.com','Kept',NULL,'')`)
	w.exec(`INSERT INTO portal_collection_sections (id, collection_id, title, position) VALUES ('s1','c1','',0),('s2','c2','',0)`)
	w.exec(`INSERT INTO portal_collection_items (id, section_id, asset_id, position) VALUES ('i1','s1','a2',0),('i2','s1','a4',1),('i3','s2','a1',0)`)
	w.exec(`INSERT INTO portal_views (id, owner_id, owner_email, name, deleted_at, deleted_by) VALUES ('w1','ann','ann@example.com','My dashboards',NOW() - INTERVAL '2 days','ann@example.com')`)
	w.exec(`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email) VALUES
		('11111111-1111-1111-1111-111111111111','global',NULL,'reports','x.csv','Stores','the shops','text/csv',4,'f1/x.csv','mcp://global/reports/x.csv','ann','ann@example.com'),
		('22222222-2222-2222-2222-222222222222','user','ben','','x.csv','Ben only','','text/csv',2,'f2/x.csv','mcp://user/ben/x.csv','ben','ben@example.com')`)
	bin := resourcetrash.New(db, w.objects, "b")
	for id, by := range map[string]string{"11111111-1111-1111-1111-111111111111": "ann", "22222222-2222-2222-2222-222222222222": "ben"} {
		require.NoError(t, bin.Put(context.Background(), &resource.Resource{ID: id}, resource.Claims{Sub: by, Email: by + "@example.com"}))
	}
	checker := access.New(access.Config{
		AdminRoles: []string{"admin"}, Assets: portal.NewPostgresAssetStore(db, nil),
		Shares: portal.NewPostgresShareStore(db), Collections: portal.NewPostgresCollectionStore(db, nil),
	})
	files := &trashapi.Files{
		Trash: bin, Claims: claimsOf,
		Restored: func(_ context.Context, res *resource.Resource, _ resource.Claims) {
			w.restored = append(w.restored, res.URI)
		},
		Purged: func(_ context.Context, res *resource.Resource, _ resource.Claims) {
			w.erased = append(w.erased, res.URI)
		},
	}
	w.mux = http.NewServeMux()
	trashapi.Mount(trashapi.Config{
		Store: &trashapi.Store{DB: db, Retention: 30 * day}, Assets: portal.NewPostgresAssetStore(db, nil), Collections: portal.NewPostgresCollectionStore(db, nil),
		Files: files, AssetObjects: w.objects, FileObjects: w.objects, FileBucket: "b",
	})(w.mux, checker)
	libraryapi.Mount(libraryapi.Config{
		Library: library.New(db, nil), Assets: portal.NewPostgresAssetStore(db, nil), Collections: portal.NewPostgresCollectionStore(db, nil),
		Purger: portalpurge.NewPurger(db, w.objects, "b"), Retention: 30 * day,
		Held: map[library.Kind]libraryapi.Held{library.KindView: &viewtrash.Views{DB: db, IsAdmin: checker.IsAdmin}, "resource": files},
	})(w.mux, checker)
	return w
}

const (
	annsFile = "11111111-1111-1111-1111-111111111111"
	bensFile = "22222222-2222-2222-2222-222222222222"
)

func TestTrashHoldsWhatIsTheCallers_RealDB(t *testing.T) {
	w := deleted(t)
	p, ids := w.list("ann", "")
	assert.Equal(t, []string{annsFile, "a1", "w1", "c1"}, ids)
	assert.Equal(t, 30, p.RetentionDays)
	file, asset, coll := p.Items[0], p.Items[1], p.Items[3]
	assert.Equal(t, &trashapi.Place{Scope: "global", Path: "reports", Filename: "x.csv"}, file.Place)
	assert.True(t, file.MayRestore)
	assert.Equal(t, "ben@example.com", asset.DeletedBy)
	assert.Equal(t, "csv", asset.FileKind)
	assert.Equal(t, 1, asset.Versions)
	assert.Equal(t, 2, asset.Links, "an asset that links to it and a collection it is in")
	assert.Equal(t, 29, asset.DaysLeft)
	assert.Equal(t, 2, coll.Assets)
	assert.Equal(t, 5, coll.DaysLeft)
	for _, v := range p.Filters["deleted_by"] {
		assert.NotZero(t, v.Count)
	}

	for query, want := range map[string][]string{
		"f.left=7d":                     {"c1"},
		"f.kind=view&f.kind=collection": {"w1", "c1"},
		"f.deleted_by=Ben@example.com":  {"a1"},
		"q=ortiz":                       {"a1"},
		"q=shops":                       {annsFile},
		"q=secret":                      {},
		"sort=name&f.kind=asset":        {"a1"},
		"sort=-size&per_page=1&page=2":  {annsFile},
		"sort=left":                     {"c1", "w1", "a1", annsFile},
		"f.owner=ben@example.com":       {},
	} {
		_, got := w.list("ann", query)
		assert.Equal(t, want, got, query)
	}
	_, none := w.list("eve", "")
	assert.Empty(t, none)
	all, ids := w.list("root", "everyone=true")
	assert.Len(t, ids, 6)
	assert.Equal(t, 6, all.Total)
	_, own := w.list("root", "")
	assert.Empty(t, own)
	assert.Equal(t, http.StatusForbidden, w.ask("ann", http.MethodGet, "/list?everyone=true", "", nil))
	assert.Equal(t, http.StatusUnauthorized, w.ask("", http.MethodGet, "/list", "", nil))
}

func TestSeveralAreRestoredEachByItsOwnRules_RealDB(t *testing.T) {
	w := deleted(t)
	var out struct {
		Applied []string
		Skipped []struct{ ID, Reason string }
	}
	body := `{"action":"restore","ids":["asset:a1","asset:a3","view:w1","collection:c1","resource:` + annsFile + `","resource:` + bensFile + `","view:nope"]}`
	require.Equal(t, http.StatusOK, w.ask("ann", http.MethodPost, "/bulk", body, &out))
	assert.Equal(t, []string{"asset:a1", "view:w1", "collection:c1", "resource:" + annsFile}, out.Applied)
	require.Len(t, out.Skipped, 3)
	for _, s := range out.Skipped {
		assert.Equal(t, "not found or no access", s.Reason, s.ID)
	}
	assert.Equal(t, []string{"mcp://global/reports/x.csv"}, w.restored)
	_, left := w.list("ann", "")
	assert.Empty(t, left)
	assert.Equal(t, http.StatusBadRequest, w.ask("ann", http.MethodPost, "/bulk", `{"action":"restore","ids":["a1"]}`, nil))
	assert.Equal(t, http.StatusUnauthorized, w.ask("", http.MethodPost, "/bulk", body, nil))
}

func TestAFileWhoseAddressIsTakenSaysSo_RealDB(t *testing.T) {
	w := deleted(t)
	w.exec(`INSERT INTO resources (id, scope, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
		VALUES ('33333333-3333-3333-3333-333333333333','global','reports','x.csv','New','','text/csv',4,'n','mcp://global/reports/x.csv','ben','ben@example.com')`)
	var problem struct{ Detail string }
	assert.Equal(t, http.StatusConflict, w.ask("ann", http.MethodPost, "/resource/"+annsFile+"/restore", "", &problem))
	assert.Contains(t, problem.Detail, "another file is at this address now")
}

func TestEmptyingRemovesOnesOwn_RealDB(t *testing.T) {
	w := deleted(t)
	var out trashapi.Emptied
	require.Equal(t, http.StatusOK, w.ask("ann", http.MethodPost, "/empty", "", &out))
	assert.Equal(t, 4, out.Removed, "%v", out.Skipped)
	assert.Zero(t, out.Left)
	assert.NotContains(t, w.objects.held, "f1/x.csv", "its content is gone too")
	assert.NotContains(t, w.objects.held, "k/a1")
	assert.Contains(t, w.objects.held, "f2/x.csv")
	assert.Equal(t, []string{"mcp://global/reports/x.csv"}, w.erased)
	_, bens := w.list("ben", "")
	assert.Equal(t, []string{bensFile, "a3"}, bens)
	require.Equal(t, http.StatusOK, w.ask("root", http.MethodPost, "/empty?everyone=true", "", &out))
	assert.Zero(t, out.Removed, "an administrator empties their own")
}

func TestALookAtWhatWasDeleted_RealDB(t *testing.T) {
	w := deleted(t)
	assert.Equal(t, http.StatusOK, w.ask("ann", http.MethodGet, "/asset/a1/content", "", nil))
	assert.Equal(t, http.StatusOK, w.ask("ann", http.MethodGet, "/resource/"+annsFile+"/content", "", nil))
	for user, path := range map[string]string{"ann": "/asset/a3/content", "eve": "/asset/a1/content", "ben": "/asset/a1/content"} {
		assert.Equal(t, http.StatusNotFound, w.ask(user, http.MethodGet, path, "", nil), path)
	}
	assert.Equal(t, http.StatusNotFound, w.ask("ann", http.MethodGet, "/asset/a2/content", "", nil), "it is not in Trash")
	assert.Equal(t, http.StatusNotFound, w.ask("ann", http.MethodGet, "/resource/"+bensFile+"/content", "", nil))
	assert.Equal(t, http.StatusNotFound, w.ask("ann", http.MethodGet, "/view/w1/content", "", nil))
	w.exec(`UPDATE portal_assets SET size_bytes = 30000000 WHERE id = 'a1'`)
	assert.Equal(t, http.StatusRequestEntityTooLarge, w.ask("ann", http.MethodGet, "/asset/a1/content", "", nil))

	var in trashapi.Inside
	require.Equal(t, http.StatusOK, w.ask("ann", http.MethodGet, "/collection/c1/assets", "", &in))
	assert.Equal(t, trashapi.Inside{Total: 2, Hidden: 1, Items: []trashapi.InsideItem{{ID: "a2", Name: "Live one", ContentType: "text/csv", OwnerEmail: "ann@example.com"}}}, in)
	assert.Equal(t, http.StatusNotFound, w.ask("ben", http.MethodGet, "/collection/c1/assets", "", nil))
	assert.Equal(t, http.StatusNotFound, w.ask("ann", http.MethodGet, "/collection/c2/assets", "", nil), "it is not in Trash")
}

// TestAProjectsFile_RealDB: a file of a project is in the Trash of whoever put
// it there and of nobody who cannot open the project; only who may write in the
// project restores it or deletes it for good, and an administrator when the
// project is gone.
func TestAProjectsFile_RealDB(t *testing.T) {
	w := deleted(t)
	resource.InstallProjectFolderRule(func(address string, _ []string) (read, write []string) {
		switch address {
		case "mia@example.com", "ned@example.com":
			return []string{"prj_shop"}, []string{"prj_shop"}
		case "vic@example.com":
			return []string{"prj_shop"}, nil
		}
		return nil, nil
	})
	t.Cleanup(func() { resource.InstallProjectFolderRule(nil) })
	there := true
	libscope.InstallProjects(func(context.Context, string) (bool, error) { return there, nil })
	t.Cleanup(func() { libscope.InstallProjects(nil) })
	put := func(id, by string) {
		w.exec(`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
			VALUES ($1,'project','prj_shop','plans',$1||'.csv','Plan','','text/csv',4,$1,'mcp://project/prj_shop/plans/'||$1||'.csv','ann','ann@example.com')`, id)
		require.NoError(t, resourcetrash.New(w.db, w.objects, "b").Put(context.Background(), &resource.Resource{ID: id}, resource.Claims{Sub: by, Email: by + "@example.com"}))
		w.objects.held[id] = "x"
	}
	put("p1", "mia")
	put("p2", "mia")
	page, ids := w.list("mia", "")
	require.ElementsMatch(t, []string{"p1", "p2"}, ids)
	assert.Equal(t, &trashapi.Place{Scope: "project", ScopeID: "prj_shop", Path: "plans", Filename: page.Items[0].ID + ".csv"}, page.Items[0].Place)
	assert.True(t, page.Items[0].MayRestore)
	for _, who := range []string{"ann", "vic", "eve"} { // the uploader who is in the project no more, a viewer of it, a stranger
		_, ids := w.list(who, "f.kind=resource")
		assert.NotContains(t, ids, "p1", who)
		for _, do := range []string{http.MethodPost + " /resource/p1/restore", http.MethodDelete + " /resource/p1"} {
			method, path, _ := strings.Cut(do, " ")
			assert.Equal(t, http.StatusNotFound, w.ask(who, method, path, "", nil), who+" "+do)
		}
	}
	there = false
	assert.Equal(t, http.StatusConflict, w.ask("mia", http.MethodPost, "/resource/p1/restore", "", nil))
	there = true
	assert.Less(t, w.ask("ned", http.MethodPost, "/resource/p1/restore", "", nil), http.StatusMultipleChoices, "another member")
	assert.Contains(t, w.restored, "mcp://project/prj_shop/plans/p1.csv")

	bin := resourcetrash.New(w.db, w.objects, "b")
	_, found, err := bin.Erase(context.Background(), "p2", resource.Claims{Sub: "vic", Email: "vic@example.com"})
	require.NoError(t, err)
	assert.False(t, found, "a viewer deletes nothing for good")
	assert.Contains(t, w.objects.held, "p2")
	_, found, err = bin.Erase(context.Background(), "p2", resource.Claims{Sub: "ned", Email: "ned@example.com"})
	require.NoError(t, err)
	assert.True(t, found)
	assert.NotContains(t, w.objects.held, "p2")
	put("p3", "mia")
	resource.InstallProjectFolderRule(nil)
	assert.Less(t, w.ask("root", http.MethodDelete, "/resource/p3", "", nil), http.StatusMultipleChoices, "an administrator, with the project gone")
}
