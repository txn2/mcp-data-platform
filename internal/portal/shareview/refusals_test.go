package shareview_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/shareview"
)

// everyAddress is every address of a link, for an asset and for a collection.
var everyAddress = []string{"", "/content", "/thumbnail", "/collection-thumbnail", "/items/a1/view", "/items/a1/content", "/items/a1/thumbnail"}

// TestALinkThatIsNotTheirsOpensNothing: whoever a share is not for, or came
// after its end, reads that and nothing of the item, at any of its addresses,
// and the refusal is not kept for the next one who asks.
func TestALinkThatIsNotTheirsOpensNothing(t *testing.T) {
	past := time.Now().Add(-48 * time.Hour)
	private := func(w *world) { w.share.AccessMode = portaldomain.AccessModeRestricted }
	marcus := &access.User{UserID: "u-marcus", Email: "marcus@example.com", Roles: []string{"sales"}, FromCookie: true}
	for name, c := range map[string]struct {
		set    func(*world)
		status int
		says   string
	}{
		"turned off": {func(w *world) { w.share.Revoked = true }, http.StatusGone, "This link is no longer active"},
		"ended":      {func(w *world) { w.share.ExpiresAt = &past }, http.StatusGone, "This link expired"},
		"for an address, nobody signed in": {func(w *world) {
			private(w)
			w.share.SharedWithEmail = "dana@example.com"
		}, http.StatusForbidden, "Priya Shah shared an item with you"},
		"for another person": {func(w *world) {
			private(w)
			w.share.SharedWithEmail, w.viewer = "dana@example.com", marcus
		}, http.StatusForbidden, "marcus@example.com"},
		"for another persona": {func(w *world) {
			private(w)
			w.share.SharedWithPersona, w.viewer = "finance", marcus
		}, http.StatusForbidden, "marcus@example.com"},
	} {
		for _, collection := range []bool{false, true} {
			w := newWorld()
			if collection {
				w.collection()
			}
			w.deps = func(d *shareview.Deps) {
				d.Persona = func(roles []string) string { return roles[0] }
				d.FormToken = func(id string) string { return "form-of-" + id }
			}
			c.set(w)
			for _, at := range everyAddress {
				rec := w.visit("/portal/view/tok" + at)
				assert.Equal(t, c.status, rec.Code, name+at)
				assert.Contains(t, rec.Body.String(), c.says, name+at)
				assert.Contains(t, rec.Header().Get("Cache-Control"), "no-store", name+at)
				for _, hidden := range []string{"Weekly sales by store", "Read me", "Monthly store pack", "dana@example.com", "finance"} {
					assert.NotContains(t, rec.Body.String(), hidden, name+at)
				}
			}
			assert.Empty(t, w.made, name)
		}
	}
}

// TestALinkForAPersonaOpensForThoseWhoHaveIt: with no share of their own made,
// since the persona's is theirs.
func TestALinkForAPersonaOpensForThoseWhoHaveIt(t *testing.T) {
	w := newWorld()
	w.share.AccessMode, w.share.SharedWithPersona = portaldomain.AccessModeRestricted, "finance"
	w.viewer = &access.User{UserID: "u-dana", Email: "dana@example.com", Roles: []string{"finance"}}
	w.deps = func(d *shareview.Deps) { d.Persona = func(roles []string) string { return roles[0] } }
	rec := w.visit("/portal/view/tok")
	assert.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, "/portal/assets/a1?share=tok", rec.Header().Get("Location"))
	assert.Empty(t, w.made)
}

// TestWhoIsTakenToThePortal: only somebody the portal would show the item to.
func TestWhoIsTakenToThePortal(t *testing.T) {
	for name, c := range map[string]struct {
		set   func(*world)
		taken bool
		made  int
	}{
		"its owner":                       {func(w *world) { w.viewer.UserID = "u-priya" }, true, 0},
		"who has a share of it":           {func(w *world) { w.held = &portaldomain.Share{ID: "theirs"} }, true, 0},
		"their share cannot be looked up": {func(w *world) { w.faulty = map[string]bool{"GetActiveShareForTarget": true} }, false, 0},
		"a share cannot be made":          {func(w *world) { w.faulty = map[string]bool{"Insert": true} }, false, 1},
	} {
		w := newWorld()
		w.viewer = &access.User{UserID: "u-marcus", Email: "marcus@example.com"}
		c.set(w)
		rec := w.visit("/portal/view/tok")
		if c.taken {
			assert.Equal(t, http.StatusFound, rec.Code, name)
		} else {
			assert.Empty(t, data(t, rec).Open, name+": the page is shown, without a way to one that would refuse them")
		}
		assert.Len(t, w.made, c.made, name)
	}

	w := newWorld().collection()
	w.viewer = &access.User{UserID: "u-marcus", Email: "marcus@example.com"}
	assert.Equal(t, "/portal/collections/c1?share=tok", w.visit("/portal/view/tok").Header().Get("Location"))
	assert.Equal(t, "/portal/collections/c1", data(t, w.visit("/portal/view/tok/items/a1/view")).Open, "an item is opened in its collection, which is what was shared")
	require.Len(t, w.made, 2)
	for _, s := range w.made {
		assert.Equal(t, "c1", s.CollectionID)
		assert.Empty(t, s.AssetID)
		assert.Equal(t, "s1", s.FromLink)
	}
}

// TestWhatCannotBeShown: what was deleted is said to be, what broke is said to
// be ours, and nobody reads the cause.
func TestWhatCannotBeShown(t *testing.T) {
	collection := func(then func(*world)) func(*world) {
		return func(w *world) { then(w.collection()) }
	}
	without := func(change func(*shareview.Deps)) func(*world) {
		return func(w *world) { w.deps = change }
	}
	const ours, gone = "This page is temporarily unavailable", "This item was deleted"
	for name, c := range map[string]struct {
		set    func(*world)
		path   string
		status int
		says   string
	}{
		"no storage":                      {without(func(d *shareview.Deps) { d.Objects = nil }), "", 503, ours},
		"no collections":                  {collection(without(func(d *shareview.Deps) { d.Collections = nil })), "", 503, ours},
		"no collections, for an item":     {collection(without(func(d *shareview.Deps) { d.Collections = nil })), "/items/a1/content", 503, ours},
		"a deleted collection":            {collection(func(w *world) { w.coll.DeletedAt = &changed }), "", 410, gone},
		"an item of a deleted collection": {collection(func(w *world) { w.coll.DeletedAt = &changed }), "/items/a1/content", 410, gone},
		"a deleted item":                  {collection(func(*world) {}), "/items/a3/view", 410, gone},
		"a deleted item's file":           {collection(func(*world) {}), "/items/a3/content", 410, gone},
		"items unread":                    {collection(func(w *world) { w.faulty = map[string]bool{"GetByIDs": true} }), "", 500, ours},
		"items beside one unread":         {collection(func(w *world) { w.faulty = map[string]bool{"GetByIDs": true} }), "/items/a4/view", 500, ours},
		"an item's file unread":           {collection(func(w *world) { w.files = nil }), "/items/a1/view", 500, ours},
		"a text unread":                   {func(w *world) { w.files = nil }, "/content", 500, ours},
	} {
		w := newWorld()
		c.set(w)
		rec := w.visit("/portal/view/tok" + c.path)
		assert.Equal(t, c.status, rec.Code, name)
		assert.Contains(t, rec.Body.String(), "<h1>"+c.says+"</h1>", name)
		assert.Contains(t, rec.Header().Get("Cache-Control"), "no-store", name)
		for _, secret := range []string{"db-1", "secret-key", "priya.shah@example.com", "Old numbers"} {
			assert.NotContains(t, rec.Body.String(), secret, name)
		}
	}
}

func TestNoPictureIsAlwaysNotFound(t *testing.T) {
	for name, set := range map[string]func(*world){
		"a deleted collection": func(w *world) { w.coll.DeletedAt = &changed },
		"no collection":        func(w *world) { w.coll = nil },
		"no file":              func(w *world) { delete(w.files, "thumb") },
		"no storage":           func(w *world) { w.deps = func(d *shareview.Deps) { d.Objects = nil } },
	} {
		w := newWorld().collection()
		w.coll.ThumbnailS3Key, w.files["thumb"] = "thumb", "\x89PNG"
		require.Equal(t, http.StatusOK, w.visit("/portal/view/tok/collection-thumbnail").Code)
		set(w)
		assert.Equal(t, http.StatusNotFound, w.visit("/portal/view/tok/collection-thumbnail").Code, name)
	}
}

// TestALinkPreviewShowsAPictureThereIs: the collection's own before an item's.
func TestALinkPreviewShowsAPictureThereIs(t *testing.T) {
	w := newWorld().collection()
	w.coll.ThumbnailS3Key = "thumb"
	assert.Contains(t, w.visit("/portal/view/tok").Body.String(), `<meta property="og:image" content="https://data.example.com/portal/view/tok/collection-thumbnail">`)
	w.coll.ThumbnailS3Key, w.assets["a2"].ThumbnailS3Key = "", ""
	assert.NotContains(t, w.visit("/portal/view/tok").Body.String(), "og:image")
}

// TestTheTextIsServedWithItsReferences: the page and the file alike, and the
// page may frame only what the platform allows.
func TestTheTextIsServedWithItsReferences(t *testing.T) {
	w := newWorld()
	w.deps = func(d *shareview.Deps) {
		d.Refs = func(_ *http.Request, id, contentType string, text []byte) []byte {
			return append([]byte(id+" "+contentType+" "), text...)
		}
		d.EmbedHosts = func(*http.Request) []string { return []string{"video.example.com"} }
	}
	want := "a1 text/markdown " + w.files["secret-key/a1"]
	rec := w.visit("/portal/view/tok")
	assert.Equal(t, want, *data(t, rec).File.Content)
	assert.Equal(t, want, w.visit("/portal/view/tok/content").Body.String())
	assert.Contains(t, rec.Header().Get("Content-Security-Policy"), "https://video.example.com")
}

func TestADiagramIsDrawnOnRequest(t *testing.T) {
	w := newWorld()
	w.put("a1", "Flow", "text/vnd.d2", "store -> warehouse")
	assert.Equal(t, "store -> warehouse", w.visit("/portal/view/tok/content").Body.String())
	assert.Contains(t, w.visit("/portal/view/tok/content?render=svg").Body.String(), "<svg")
}

// TestWithoutGuestsTheAnswersArePlain: a deployment that has none of the
// guests' pages still refuses, and still shows the page.
func TestWithoutGuestsTheAnswersArePlain(t *testing.T) {
	w := newWorld()
	w.deps = func(d *shareview.Deps) { d.Guest, d.Viewer = nil, nil }
	assert.Equal(t, "Weekly sales by store", data(t, w.visit("/portal/view/tok")).Name)
	assert.Equal(t, http.StatusNotFound, w.visit("/portal/view/other").Code)
	w.share.Revoked = true
	rec := w.visit("/portal/view/tok")
	assert.Equal(t, http.StatusGone, rec.Code)
	assert.NotContains(t, rec.Body.String(), "<html")
	assert.NotContains(t, rec.Body.String(), "Weekly sales")
	post := httptest.NewRecorder()
	w.handler().ServeHTTP(post, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/portal/view/tok/ask", http.NoBody))
	assert.NotEqual(t, http.StatusOK, post.Code, "there is nobody to ask")
}
