package shareview_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/shareview"
	"github.com/txn2/mcp-data-platform/pkg/portal/shareguest"
)

// world is what the pages read, and what they wrote.
type world struct {
	portaldomain.AssetStore
	portaldomain.S3Client

	assets map[string]*portaldomain.Asset
	files  map[string]string
	coll   *portaldomain.Collection
	share  portaldomain.Share
	held   *portaldomain.Share
	made   []portaldomain.Share
	opened chan string
	fault  error
	viewer *access.User
	admits bool
	// deps changes what the pages are given.
	deps func(*shareview.Deps)
	// faulty are the reads and writes that fail, by the method's name.
	faulty map[string]bool
}

func (w *world) down(method string) error {
	if w.faulty[method] {
		return errDown
	}
	return nil
}

var (
	made    = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	changed = time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	errDown = errors.New("connection refused: db-1.internal")
)

func newWorld() *world {
	w := &world{
		assets: map[string]*portaldomain.Asset{}, files: map[string]string{}, opened: make(chan string, 8), admits: true,
		share: portaldomain.Share{ID: "s1", Token: "tok", AssetID: "a1", CreatedBy: "priya.shah@example.com", AccessMode: portaldomain.AccessModePublic},
	}
	w.put("a1", "Weekly sales by store", "text/markdown", "# Sales\n\n</script><script>alert(1)</script>")
	return w
}

func (w *world) put(id, name, contentType, body string) *portaldomain.Asset {
	a := &portaldomain.Asset{
		ID: id, OwnerID: "u-priya", OwnerEmail: "priya.shah@example.com", Name: name, ContentType: contentType, S3Bucket: "bucket", S3Key: "secret-key/" + id,
		SizeBytes: int64(len(body)), CurrentVersion: 6, CreatedAt: made, UpdatedAt: changed,
	}
	w.assets[id], w.files[a.S3Key] = a, body
	return a
}

func (w *world) Get(_ context.Context, id string) (*portaldomain.Asset, error) {
	if w.fault != nil {
		return nil, w.fault
	}
	if a, ok := w.assets[id]; ok {
		return a, nil
	}
	return nil, fmt.Errorf("querying asset: %w", sql.ErrNoRows)
}

func (w *world) GetByIDs(_ context.Context, ids []string) (map[string]*portaldomain.Asset, error) {
	out := map[string]*portaldomain.Asset{}
	for _, id := range ids {
		if a := w.assets[id]; a != nil && a.DeletedAt == nil {
			out[id] = a
		}
	}
	return out, w.down("GetByIDs")
}

func (w *world) GetObject(_ context.Context, _, key string) (data []byte, contentType string, err error) {
	body, ok := w.files[key]
	if !ok {
		return nil, "", errors.New("NoSuchKey: secret-key")
	}
	return []byte(body), "", nil
}

type collections struct {
	portaldomain.CollectionStore
	w *world
}

func (c collections) Get(context.Context, string) (*portaldomain.Collection, error) {
	if c.w.coll == nil {
		return nil, fmt.Errorf("querying collection: %w", sql.ErrNoRows)
	}
	return c.w.coll, nil
}

type shares struct {
	portaldomain.ShareStore
	w *world
}

func (s shares) GetByToken(_ context.Context, token string) (*portaldomain.Share, error) {
	if token != s.w.share.Token {
		return nil, sql.ErrNoRows
	}
	return &s.w.share, nil
}

func (s shares) IncrementAccess(_ context.Context, id string) error {
	s.w.opened <- id
	return nil
}

func (s shares) GetActiveShareForTarget(context.Context, string, string, string, string) (*portaldomain.Share, error) {
	return s.w.held, s.w.down("GetActiveShareForTarget")
}

func (s shares) Insert(_ context.Context, share *portaldomain.Share) error {
	s.w.made = append(s.w.made, *share)
	return s.w.down("Insert")
}

func (w *world) handler() http.Handler {
	deps := shareview.Deps{
		Assets: w, Collections: collections{w: w}, Shares: shares{w: w}, Objects: w, Bucket: "bucket",
		Viewer: func(*http.Request) *access.User { return w.viewer },
		Admits: func([]string) bool { return w.admits },
		Guest: shareguest.New(shareguest.Config{
			Site:   pageframe.Deployment{Brand: pageframe.Brand{Name: "ACME Data"}},
			NameOf: func(context.Context, string) string { return "Priya Shah" },
		}),
		BaseURL: "https://data.example.com",
	}
	if w.deps != nil {
		w.deps(&deps)
	}
	pages := shareview.New(deps)
	mux := http.NewServeMux()
	open := func(h http.Handler) http.Handler { return h }
	pages.Register(mux, open, open)
	return mux
}

func (w *world) visit(path string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, http.NoBody)
	r.Header.Set("Accept", "text/html,*/*")
	rec := httptest.NewRecorder()
	w.handler().ServeHTTP(rec, r)
	return rec
}

// data is what the page gives its script.
func data(t *testing.T, rec *httptest.ResponseRecorder) shareview.Page {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	m := regexp.MustCompile(`(?s)id="shared-data">(.*?)</script>`).FindStringSubmatch(rec.Body.String())
	require.NotNil(t, m)
	var p shareview.Page
	require.NoError(t, json.Unmarshal([]byte(m[1]), &p))
	return p
}

func TestAssetPage(t *testing.T) {
	w := newWorld()
	until := time.Now().Add(48 * time.Hour).UTC()
	w.share.ExpiresAt, w.share.NoticeText = &until, "The final numbers come in January."
	w.assets["a1"].Tags, w.assets["a1"].Description = []string{"sales"}, "Sales of each store."

	rec := w.visit("/portal/view/tok")
	p := data(t, rec)
	assert.Equal(t, "asset", p.Kind)
	assert.Equal(t, "Priya Shah", p.SharedBy)
	assert.Equal(t, "ACME Data", p.Portal)
	assert.True(t, until.Equal(*p.Until))
	assert.Equal(t, "/portal/auth/login?return_to=%2Fportal%2Fview%2Ftok", p.SignIn)
	assert.Empty(t, p.Open)
	assert.Equal(t, 6, p.File.Version)
	assert.Equal(t, "/portal/view/tok/content", p.File.URL)
	assert.Equal(t, w.files["secret-key/a1"], *p.File.Content)
	assert.Equal(t, "s1", <-w.opened)

	body := rec.Body.String()
	assert.Contains(t, body, "<h1>Weekly sales by store</h1>")
	assert.Contains(t, body, "<p>Shared by Priya Shah</p>")
	assert.Contains(t, body, `<a href="/portal/view/tok/content" download>Download</a>`, "the page works without a script")
	assert.Contains(t, body, `<meta property="og:url" content="https://data.example.com/portal/view/tok">`)
	assert.NotContains(t, body, "<script>alert(1)", "the content cannot end its element")
	assert.NotContains(t, body, "priya.shah@example.com", "an address is nobody's business here")
	assert.NotContains(t, body, "secret-key")
	assert.NotContains(t, body, "u-priya")
	assert.Contains(t, rec.Header().Get("Content-Security-Policy"), "default-src 'none'")
}

// TestAHiddenEndIsNotInThePage: not in what is shown, nor in its source.
func TestAHiddenEndIsNotInThePage(t *testing.T) {
	w := newWorld()
	until := time.Now().Add(48 * time.Hour)
	w.share.ExpiresAt, w.share.HideExpiration = &until, true
	rec := w.visit("/portal/view/tok")
	assert.Nil(t, data(t, rec).Until)
	assert.NotContains(t, rec.Body.String(), until.UTC().Format("2006-01-02"))
}

// TestALongTextIsLoadedLater: it is not in the page, and still offered whole.
func TestALongTextIsLoadedLater(t *testing.T) {
	w := newWorld()
	w.put("a1", "All receipts", "text/csv", strings.Repeat("store,sales\n", 1<<18))
	rec := w.visit("/portal/view/tok")
	p := data(t, rec)
	assert.Nil(t, p.File.Content)
	assert.True(t, p.File.Text)
	assert.Less(t, rec.Body.Len(), 1<<20)
	assert.Equal(t, w.files["secret-key/a1"], w.visit("/portal/view/tok/content").Body.String())
}

func TestABinaryFileIsServedFromItsAddress(t *testing.T) {
	w := newWorld()
	w.put("a1", "Store front.png", "image/png", "\x89PNG")
	rec := w.visit("/portal/view/tok")
	p := data(t, rec)
	assert.Nil(t, p.File.Content)
	assert.False(t, p.File.Text)
	assert.Contains(t, rec.Body.String(), `<meta property="og:image" content="https://data.example.com/portal/view/tok/content">`)
}

func TestSomeoneSignedInIsTakenToTheirPortal(t *testing.T) {
	w := newWorld()
	w.viewer = &access.User{UserID: "u-marcus", Email: "marcus@example.com"}
	rec := w.visit("/portal/view/tok")
	require.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, "/portal/assets/a1?share=tok", rec.Header().Get("Location"))
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	require.Len(t, w.made, 1)
	assert.Equal(t, portaldomain.PermissionViewer, w.made[0].Permission)
	assert.Equal(t, "a1", w.made[0].AssetID)

	p := data(t, w.visit("/portal/view/tok?public=1"))
	assert.Equal(t, "/portal/assets/a1", p.Open)
	assert.Empty(t, p.SignIn)
}

func TestSomeoneThePortalRefusesStaysOnThePage(t *testing.T) {
	w := newWorld()
	w.viewer, w.admits = &access.User{UserID: "u-marcus"}, false
	p := data(t, w.visit("/portal/view/tok"))
	assert.Empty(t, p.Open)
	assert.Empty(t, p.SignIn, "they are signed in already")
}

func (w *world) collection() *world {
	w.share.AssetID, w.share.CollectionID = "", "c1"
	w.put("a1", "Read me first", "text/markdown", "# Read me")
	w.put("a2", "Sales by region", "application/json", "{}").ThumbnailS3Key = "thumb"
	w.put("a3", "Old numbers", "text/csv", "a").DeletedAt = &changed
	w.put("a4", "Checklist", "application/pdf", "%PDF")
	w.put("a9", "Not in the collection", "text/plain", "private")
	w.coll = &portaldomain.Collection{
		ID: "c1", OwnerID: "u-priya", OwnerEmail: "priya.shah@example.com", Name: "Monthly store pack", Description: "Start with **Read me first**.", CreatedAt: made, UpdatedAt: changed,
		Sections: []portaldomain.CollectionSection{
			{Title: "Start here", Items: []portaldomain.CollectionItem{{AssetID: "a1"}}},
			{Title: "Sales", Items: []portaldomain.CollectionItem{{AssetID: "a2"}, {AssetID: "a3"}, {AssetID: "a4"}}},
			{Title: "Later"},
		},
	}
	return w
}

func TestCollectionPage(t *testing.T) {
	w := newWorld().collection()
	rec := w.visit("/portal/view/tok")
	p := data(t, rec)
	require.NotNil(t, p.Collection)
	assert.Equal(t, "large", p.Collection.CardSize)
	require.Len(t, p.Collection.Sections, 3)
	sales := p.Collection.Sections[1]
	require.Len(t, sales.Items, 2)
	assert.Equal(t, 1, sales.Deleted)
	assert.Equal(t, "/portal/view/tok/items/a2/view", sales.Items[0].URL)
	assert.Equal(t, "/portal/view/tok/items/a2/thumbnail", sales.Items[0].Picture)
	assert.NotNil(t, p.Collection.Sections[2].Items, "a section with nothing in it is an empty list")
	body := rec.Body.String()
	assert.NotContains(t, body, "Old numbers", "a deleted item is counted, not named")
	assert.NotContains(t, body, "priya.shah@example.com")
	assert.Contains(t, body, `<a href="/portal/view/tok/items/a1/view">Read me first</a>`)
	assert.Contains(t, body, `content="https://data.example.com/portal/view/tok/items/a2/thumbnail"`)
}

func TestItemPageKnowsItsNeighbors(t *testing.T) {
	w := newWorld().collection()
	p := data(t, w.visit("/portal/view/tok/items/a2/view"))
	assert.Equal(t, "item", p.Kind)
	assert.Equal(t, &shareview.Item{
		Section: "Sales", Position: 2, Count: 3, Back: "/portal/view/tok", BackTo: "Monthly store pack",
		Previous: "/portal/view/tok/items/a1/view", Next: "/portal/view/tok/items/a4/view",
	}, p.Item, "the deleted one between them is skipped")
	assert.Equal(t, "/portal/view/tok/items/a2/content", p.File.URL)

	last := data(t, w.visit("/portal/view/tok/items/a4/view")).Item
	assert.Equal(t, 3, last.Position)
	assert.Empty(t, last.Next)

	alone := w.visit("/portal/view/tok/items/a2/view?embedded=1")
	assert.Nil(t, data(t, alone).Item)
	assert.NotContains(t, alone.Body.String(), "<header>")
}

// TestProblems: a person reads a page, a program what it always read, and
// neither is told what broke or whose it was.
func TestProblems(t *testing.T) {
	deleted := func(w *world) { w.assets["a1"].DeletedAt = &changed }
	for name, c := range map[string]struct {
		set     func(*world)
		path    string
		status  int
		heading string
		text    string
	}{
		"no such link":           {nil, "/portal/view/other", 404, "This link does not open anything", "404 page not found"},
		"deleted asset":          {deleted, "/portal/view/tok", 410, "This item was deleted", "This asset has been deleted."},
		"asset row gone":         {func(w *world) { delete(w.assets, "a1") }, "/portal/view/tok", 404, "This item was deleted", "Asset not found."},
		"store unreachable":      {func(w *world) { w.fault = errDown }, "/portal/view/tok", 404, "This page is temporarily unavailable", "Asset not found."},
		"file unreadable":        {func(w *world) { w.files = nil }, "/portal/view/tok", 500, "This page is temporarily unavailable", "The content could not be loaded."},
		"collection's content":   {func(w *world) { w.collection() }, "/portal/view/tok/content", 400, "This link does not open anything", "Not an asset share."},
		"item of an asset share": {nil, "/portal/view/tok/items/a9/view", 404, "This link does not open anything", "404 page not found"},
		"item not in it":         {func(w *world) { w.collection() }, "/portal/view/tok/items/a9/view", 403, "Item not found in this collection", "This asset is not in the collection."},
		"collection gone":        {func(w *world) { w.collection().coll = nil }, "/portal/view/tok", 404, "This item was deleted", "Collection not found."},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			if c.set != nil {
				c.set(w)
			}
			rec := w.visit(c.path)
			assert.Equal(t, c.status, rec.Code)
			assert.Contains(t, rec.Body.String(), "<h1>"+c.heading+"</h1>")
			for _, secret := range []string{"db-1", "secret-key", "priya.shah@example.com", "private"} {
				assert.NotContains(t, rec.Body.String(), secret)
			}
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, c.path, http.NoBody)
			program := httptest.NewRecorder()
			w.handler().ServeHTTP(program, r)
			assert.Equal(t, c.status, program.Code)
			assert.Equal(t, c.text+"\n", program.Body.String())
		})
	}
}

// TestAnItemOutsideTheCollectionIsNeverServed: a link to a collection opens
// nothing else of its owner's.
func TestAnItemOutsideTheCollectionIsNeverServed(t *testing.T) {
	w := newWorld().collection()
	for _, path := range []string{"content", "thumbnail", "view"} {
		rec := w.visit("/portal/view/tok/items/a9/" + path)
		assert.Equal(t, http.StatusForbidden, rec.Code, path)
		assert.NotContains(t, rec.Body.String(), "private", path)
	}
	assert.Equal(t, "%PDF", w.visit("/portal/view/tok/items/a4/content").Body.String())
}

func TestPictures(t *testing.T) {
	w := newWorld().collection()
	w.files["thumb"] = "\x89PNG thumb"
	rec := w.visit("/portal/view/tok/items/a2/thumbnail")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "\x89PNG thumb", rec.Body.String())
	for _, path := range []string{"/portal/view/tok/items/a1/thumbnail", "/portal/view/tok/items/a3/thumbnail", "/portal/view/tok/thumbnail", "/portal/view/tok/collection-thumbnail"} {
		assert.Equal(t, http.StatusNotFound, w.visit(path).Code, path)
	}
	w.coll.ThumbnailS3Key = "thumb"
	assert.Equal(t, http.StatusOK, w.visit("/portal/view/tok/collection-thumbnail").Code)
}
