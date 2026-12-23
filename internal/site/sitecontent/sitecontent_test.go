package sitecontent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitepath"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/portal/s3adapter"
)

// world is a site with one environment, its content folder and its storage.
type world struct {
	t       testing.TB
	r       *Renderer
	env     sitestore.ContentEnvironment
	mounts  []site.Mount
	folder  map[string]string // posts/a.json -> body
	renders map[string]sitestore.Render
	expired []string
	objects map[string]string
	ages    map[string]time.Time
	release *site.Release
	trees   sitesvc.ReleaseTrees
	failed  []site.ContentFailure
	puts    []string
	mu      sync.Mutex
	moved   bool
	down    error
	// from and until are when a file is shown (#3253), on now, the database's
	// clock; hid is whether the last render forgot the tile, and next what the
	// environment keeps.
	from, until map[string]time.Time
	now         time.Time
	hid         bool
	unreadable  error
	saveErr     error
	treesErr    error
}

func (w *world) ServedMedia(context.Context, string, string) ([]site.Mount, error) {
	return w.mounts, w.down
}

func (w *world) ContentFiles(context.Context, site.Mount) ([]sitestore.ContentFile, error) {
	out := make([]sitestore.ContentFile, 0, len(w.folder))
	for p, body := range w.folder {
		collection, name, _ := strings.Cut(p, "/")
		f := sitestore.ContentFile{Collection: collection, Name: name, Key: p, Size: int64(len(body)), Stamp: p + body, At: w.now}
		from, until := w.from[p], w.until[p]
		switch {
		case from.After(w.now):
			f.Hidden, f.Next = true, &from
		case !until.IsZero() && !until.After(w.now):
			f.Hidden = true
		case !until.IsZero():
			f.Until, f.Next = &until, &until
		}
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b sitestore.ContentFile) int { return strings.Compare(a.Key, b.Key) })
	return out, nil
}

func (w *world) ContentEnvironments(context.Context) ([]sitestore.ContentEnvironment, error) {
	return []sitestore.ContentEnvironment{w.env}, w.down
}

func (w *world) SaveRender(_ context.Context, r sitestore.Render) error {
	if w.saveErr != nil {
		return w.saveErr
	}
	w.renders[r.ID] = r
	return nil
}

func (w *world) RenderState(_ context.Context, id string, into any) ([]site.File, bool, error) {
	r, ok := w.renders[id]
	if !ok {
		return nil, false, nil
	}
	raw, err := json.Marshal(r.State)
	require.NoError(w.t, err)
	return r.Files, true, json.Unmarshal(raw, into) //nolint:wrapcheck // a fake
}

func (w *world) SetRender(_ context.Context, _ sitestore.ContentEnvironment, r site.Rendering) (bool, error) {
	if w.moved {
		return false, nil
	}
	w.env.RenderID, w.env.Stamp, w.env.Next, w.failed, w.hid = r.ID, r.Stamp, r.Next, r.Failures, r.Hid
	return true, nil
}

func (w *world) SetContentNext(_ context.Context, _ sitestore.ContentEnvironment, next *time.Time) error {
	w.env.Next = next
	return w.down
}

func (w *world) ExpireRenders(context.Context) ([]string, error) {
	out := []string{}
	for id := range w.renders {
		if slices.Contains(w.expired, id) {
			delete(w.renders, id)
			out = append(out, "s1")
		}
	}
	return out, nil
}

func (w *world) RenderedFiles(context.Context, string) ([]site.File, error) {
	out := []site.File{}
	for _, r := range w.renders {
		out = append(out, r.Files...)
	}
	return out, nil
}

func (w *world) Release(context.Context, string, int) (*site.Release, error) { return w.release, nil }

func (w *world) Trees(context.Context, string, string, *site.Release) (sitesvc.ReleaseTrees, error) {
	return w.trees, w.treesErr
}

func (*world) RenderTree(ctx context.Context, fsys fs.FS, opts siterender.Options, sink siterender.Sink, _ func(string)) (*siterender.Index, error) {
	return siterender.Render(ctx, fsys, opts, sink)
}

func (w *world) PutFile(_ context.Context, siteID, storedIn, name string, body []byte) (*site.File, error) {
	f := fileOf(name, string(body))
	f.StoredIn = storedIn
	key := sitepath.ObjectKey(siteID, f, "")
	w.mu.Lock()
	defer w.mu.Unlock()
	w.objects[key], w.ages[key] = string(body), time.Now()
	w.puts = append(w.puts, name)
	return &f, nil
}

func (w *world) ReadStored(_ context.Context, siteID string, f site.File) ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	body, ok := w.objects[sitepath.ObjectKey(siteID, f, "")]
	if !ok {
		return nil, errors.New("no such object")
	}
	return []byte(body), nil
}

func (w *world) DeleteObject(_ context.Context, _, key string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.objects, key)
	return nil
}

func (w *world) Walk(_ context.Context, _, prefix string, fn func(s3adapter.WalkedObject) error) error {
	for key := range w.objects {
		if strings.HasPrefix(key, prefix) {
			if err := fn(s3adapter.WalkedObject{Key: key, LastModified: w.ages[key]}); err != nil {
				return err
			}
		}
	}
	return nil
}

func fileOf(name, body string) site.File {
	digest := sha256.Sum256([]byte(body))
	return site.File{Path: name, SHA256: hex.EncodeToString(digest[:]), Size: int64(len(body))}
}

var site1 = map[string]string{
	"_layouts/base.html": `<html><title>{{ page.title }}{{ item.title }}</title>{{ content }}</html>`,
	"post.html":          "---\nlayout: base\nfor_each: posts\npermalink: /posts/{{ item.slug }}/\n---\n<h1>{{ item.title }}</h1>{{ item.body }}",
	"index.html":         "---\nlayout: base\ntitle: Home\n---\n{% for p in site.data.posts %}<li>{{ p.title }}{{ p.price | divided_by: p.size }}</li>{% endfor %}",
	"about.html":         "---\nlayout: base\ntitle: About\n---\nabout",
	"style.css":          "body{}",
}

func newWorld(tb testing.TB) *world {
	tb.Helper()
	w := &world{
		t: tb, env: sitestore.ContentEnvironment{SiteID: "s1", Site: "news", Name: "prod", Release: 1},
		mounts:  []site.Mount{{Prefix: "/content/", Scope: "global", Folder: "news", Content: true}, {Prefix: "/media/", Scope: "global", Folder: "media"}},
		renders: map[string]sitestore.Render{}, objects: map[string]string{}, ages: map[string]time.Time{}, from: map[string]time.Time{}, until: map[string]time.Time{},
		now: time.Date(2027, 3, 1, 8, 0, 0, 0, time.UTC), release: &site.Release{Number: 1, Rendered: true},
		folder: map[string]string{"posts/a.json": `{"title":"Alpha","price":4,"size":2}`, "posts/b.json": `{"title":"Beta","price":4,"size":2}`},
	}
	w.r = &Renderer{
		Store: w, Service: w, Objects: w, MaxFiles: func() int { return 1000 },
		Read: func(_ context.Context, key string) ([]byte, error) { return []byte(w.folder[key]), w.unreadable },
	}
	w.publish(site1)
	return w
}

// publish makes files the release's source, rendered as a publish does.
func (w *world) publish(files map[string]string) {
	w.trees = sitesvc.ReleaseTrees{Redirects: w.trees.Redirects}
	for name, body := range files {
		f := fileOf(name, body)
		w.trees.Source = append(w.trees.Source, f)
		w.objects[sitepath.ObjectKey("s1", f, "")] = body
	}
	j := newJob(w.r, "s1", w.trees, &current{}, &folder{})
	sink := newWriter(context.Background(), j, "", nil)
	index, err := siterender.Render(context.Background(), j.tree(context.Background(), nil), siterender.Options{Content: &siterender.Content{}}, sink)
	require.NoError(w.t, errors.Join(err, sink.group.Wait()))
	for i, f := range sink.files {
		body := w.objects[sitepath.ObjectKey("s1", f, "")]
		delete(w.objects, sitepath.ObjectKey("s1", f, ""))
		sink.files[i].StoredIn = ""
		w.objects[sitepath.ObjectKey("s1", sink.files[i], "")] = body
	}
	w.trees.Output, w.trees.Index = sink.files, index
	w.puts = nil
}

func (w *world) pass() {
	w.t.Helper()
	w.puts = nil
	require.NoError(w.t, w.r.Pass(context.Background()))
	slices.Sort(w.puts)
}

// page is what the environment serves at a path, "" for nothing.
func (w *world) page(name string) string {
	for _, f := range w.renders[w.env.RenderID].Files {
		if f.Path == name {
			return w.objects[sitepath.ObjectKey("s1", f, "")]
		}
	}
	return ""
}

func TestPagesFollowTheirContent(t *testing.T) {
	w := newWorld(t)
	w.pass()
	assert.Contains(t, w.page("posts/a/index.html"), "<h1>Alpha</h1>")
	assert.Contains(t, w.page("index.html"), "Beta")
	assert.Contains(t, w.page("style.css"), "body")
	assert.Empty(t, w.failed)
	r := w.renders[w.env.RenderID]
	assert.Equal(t, []int{2, 3}, []int{r.Records, r.Pages}, "two posts, and the two posts' pages and the home page")

	w.pass()
	assert.Equal(t, r.ID, w.env.RenderID, "nothing changed, so nothing is rendered")

	w.folder["posts/a.json"] = `{"title":"Alef","price":4,"size":2}`
	w.pass()
	assert.Equal(t, []string{"index.html", "posts/a/index.html"}, w.puts, "only what read the record is rendered")
	assert.Contains(t, w.page("posts/b/index.html"), "Beta")

	w.folder["posts/c.json"] = `{"title":"Gamma","price":4,"size":2}`
	delete(w.folder, "posts/b.json")
	w.pass()
	assert.Contains(t, w.page("posts/c/index.html"), "Gamma")
	assert.Empty(t, w.page("posts/b/index.html"), "a deleted record has no page")
	assert.NotContains(t, w.page("index.html"), "Beta")

	w.mounts[0].Content = false
	w.pass()
	assert.Empty(t, w.env.RenderID, "a folder that is no longer content leaves the release's own pages")
}

func TestABadRecordLeavesTheLastGoodPage(t *testing.T) {
	w := newWorld(t)
	w.pass()
	w.folder["posts/a.json"] = "{\n oops"
	w.folder["posts/b.json"] = `{"title":"Better","price":4,"size":2}`
	w.pass()
	assert.Contains(t, w.page("posts/a/index.html"), "Alpha")
	assert.Contains(t, w.page("posts/b/index.html"), "Better", "a good edit beside it shows")
	require.Len(t, w.failed, 1)
	assert.Equal(t, "posts/a.json", w.failed[0].Record)
	assert.Equal(t, 2, w.failed[0].Line)

	id := w.env.RenderID
	w.pass()
	assert.Equal(t, id, w.env.RenderID, "a record known to be bad is not tried again")

	w.folder["posts/a.json"] = `{"title":"Fixed","price":4,"size":2}`
	w.pass()
	assert.Contains(t, w.page("posts/a/index.html"), "Fixed")
	assert.Empty(t, w.failed)
}

// A record that failed is tried with the next release, which may render it.
func TestABadRecordIsTriedWithTheNextRelease(t *testing.T) {
	w := newWorld(t)
	w.pass()
	w.folder["posts/a.json"] = `{"title":"Zero","price":4,"size":0}`
	w.pass()
	require.Len(t, w.failed, 1)

	files := maps.Clone(site1)
	for name, body := range files {
		files[name] = strings.ReplaceAll(body, "divided_by: p.size", "times: p.size")
		files[name] = strings.ReplaceAll(files[name], "divided_by: item.size", "times: item.size")
	}
	w.publish(files)
	got, err := w.r.Prepare(t.Context(), &site.Site{ID: "s1", Name: "news"}, "prod", w.trees)
	require.NoError(t, err)
	assert.Len(t, got.Failures, 1)
	w.env.RenderID, w.env.Stamp = got.ID, got.Stamp
	w.pass()
	assert.Empty(t, w.failed)
	assert.Contains(t, w.page("posts/a/index.html"), "Zero")
}

// A page that lists every record fails without naming one.
func TestABadRecordIsFoundWhenThePageDoesNotNameIt(t *testing.T) {
	w := newWorld(t)
	w.pass()
	for i := range 7 {
		w.folder[fmt.Sprintf("posts/n%d.json", i)] = `{"title":"New","price":4,"size":2}`
	}
	w.folder["posts/n3.json"] = `{"title":"Zero","price":4,"size":0}`
	w.pass()
	require.Len(t, w.failed, 1, "%v", w.failed)
	assert.Equal(t, "posts/n3.json", w.failed[0].Record)
	assert.Contains(t, w.page("posts/n6/index.html"), "New")
	assert.Empty(t, w.page("posts/n3/index.html"))
}

func TestARecordCannotTakeAnAddressInUse(t *testing.T) {
	for _, link := range []string{"/about/", "/media/", "/content/", "/old/", "/endpoints/x/"} {
		t.Run(link, func(t *testing.T) {
			w := newWorld(t)
			w.trees.Redirects = []site.Redirect{{From: "/old", To: "/", Status: 301}}
			files := maps.Clone(site1)
			files["post.html"] = "---\nfor_each: posts\npermalink: '{{ item.slug }}'\n---\n{{ item.title }}"
			w.publish(files)
			w.folder = map[string]string{"posts/a.json": `{"title":"Taken","price":4,"size":2,"slug":"` + link + `"}`}
			w.pass()
			require.Len(t, w.failed, 1)
			assert.Equal(t, "posts/a.json", w.failed[0].Record)
			assert.NotContains(t, w.page("about.html"), "Taken")
		})
	}
}

func TestPrepare(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	st := &site.Site{ID: "s1", Name: "news"}
	got, err := w.r.Prepare(ctx, st, "prod", w.trees)
	require.NoError(t, err)
	require.NotEmpty(t, got.ID)
	w.env.RenderID, w.env.Stamp = got.ID, got.Stamp
	assert.Contains(t, w.page("posts/a/index.html"), "Alpha")
	w.pass()
	assert.Equal(t, got.ID, w.env.RenderID, "a move leaves nothing to render")

	files := maps.Clone(site1)
	files["post.html"] = "---\nfor_each: posts\npermalink: /posts/{{ item.slug }}/\n---\n{{ 4 | divided_by: item.weight }}"
	w.publish(files)
	_, err = w.r.Prepare(ctx, st, "prod", w.trees)
	require.ErrorContains(t, err, "posts/a.json", "the record it does not render with is named")

	w.publish(site1)
	w.folder["posts/huge.json"] = strings.Repeat("x", maxRecordBytes+1)
	_, err = w.r.Prepare(ctx, st, "prod", w.trees)
	require.ErrorContains(t, err, "at most")
	w.pass()
	require.Len(t, w.failed, 1)
	_, err = w.r.Prepare(ctx, st, "prod", w.trees)
	require.NoError(t, err, "a record already known to be bad stops no release")

	w.mounts = nil
	got, err = w.r.Prepare(ctx, st, "prod", w.trees)
	require.NoError(t, err)
	assert.Empty(t, got.ID)
}

func TestACollectionInTwoPlaces(t *testing.T) {
	w := newWorld(t)
	files := map[string]string{"_data/posts/z.json": `{"title":"Z"}`}
	maps.Copy(files, site1)
	files["index.html"] = "---\n---\nhome"
	w.publish(files)
	w.pass()
	require.Len(t, w.failed, 1)
	assert.Contains(t, w.failed[0].Message, "in the release and in a content folder")
	stamp := w.env.Stamp
	assert.NotEmpty(t, stamp, "it is not tried again until something changes")

	w = newWorld(t)
	w.mounts[1].Content = true
	w.pass()
	require.NotEmpty(t, w.failed)
	assert.Contains(t, w.failed[0].Message, "two content folders")
	_, err := w.r.Prepare(context.Background(), &site.Site{ID: "s1"}, "prod", w.trees)
	require.ErrorContains(t, err, "two content folders")
}

func TestPagesNoLongerServedAreRemoved(t *testing.T) {
	w := newWorld(t)
	w.pass()
	old := w.env.RenderID
	w.folder["posts/a.json"] = `{"title":"Alef","price":4,"size":2}`
	w.pass()
	for k := range w.ages {
		w.ages[k] = time.Now().Add(-2 * unnamedFor)
	}
	count := func() (n int) {
		for k := range w.objects {
			if strings.HasPrefix(k, sitepath.RenderObjects("s1")) {
				n++
			}
		}
		return n
	}
	assert.Equal(t, 5, count())
	w.expired = []string{old}
	w.pass()
	assert.Equal(t, 3, count(), "the two pages that changed are gone")
	assert.Contains(t, w.page("posts/b/index.html"), "Beta", "one the old render stored and the new serves is kept")
	w.r.Forget(context.Background(), "s1")
	assert.Zero(t, count())
	assert.Contains(t, w.objects, sitepath.ObjectKey("s1", fileOf("style.css", "body{}"), ""), "a release's files are not its to remove")
}

func TestAPassThatFailsIsTriedAgain(t *testing.T) {
	w := newWorld(t)
	read := w.r.Read
	w.r.Read = func(context.Context, string) ([]byte, error) { return nil, errors.New("storage down") }
	require.ErrorContains(t, w.r.Pass(context.Background()), "storage down")
	assert.Empty(t, w.env.Stamp)
	w.r.Read = read
	w.moved = true
	w.pass()
	assert.Empty(t, w.env.RenderID, "an environment that moved meanwhile is left alone")
	w.moved = false
	w.pass()
	assert.NotEmpty(t, w.env.RenderID)
	w.down = errors.New("database down")
	require.ErrorContains(t, w.r.Pass(context.Background()), "database down")
}

func TestAReleaseWithNoTemplates(t *testing.T) {
	w := newWorld(t)
	w.trees = sitesvc.ReleaseTrees{Source: []site.File{fileOf("style.css", "body{}")}, Output: []site.File{fileOf("style.css", "body{}")}}
	w.pass()
	require.Len(t, w.failed, 1)
	assert.Contains(t, w.failed[0].Message, "no templates")
}

// large is a site of n records.
func large(tb testing.TB, n int) *world {
	tb.Helper()
	w := newWorld(tb)
	for i := range n {
		w.folder[fmt.Sprintf("posts/p%d.json", i)] = fmt.Sprintf(`{"title":"Post %d","price":4,"size":2,"body":%q}`, i, strings.Repeat("What happened that day. ", 40))
	}
	w.r.MaxFiles = func() int { return 20000 }
	w.pass()
	return w
}

func TestOneEditOnALargeSite(t *testing.T) {
	w := large(t, 2000)
	w.folder["posts/p7.json"] = `{"title":"Edited","price":4,"size":2}`
	w.pass()
	assert.Equal(t, []string{"index.html", "posts/p7/index.html"}, w.puts)
}

// BenchmarkOneEdit is one record changed on a site of 10,000, which the docs
// give the cost of.
func BenchmarkOneEdit(b *testing.B) {
	w := large(b, 10000)
	i := 0
	for b.Loop() {
		i++
		w.expired = []string{w.env.RenderID}
		w.folder["posts/p7.json"] = fmt.Sprintf(`{"title":"Edited %d","price":4,"size":2}`, i)
		w.pass()
	}
}

func TestRepeatedEditsLeaveNothingBehind(t *testing.T) {
	w := newWorld(t)
	w.pass()
	held := len(w.objects)
	for i := range 10 {
		w.expired = []string{w.env.RenderID}
		w.folder["posts/a.json"] = fmt.Sprintf(`{"title":"Edit %d","price":4,"size":2}`, i)
		w.pass()
		for k := range w.ages {
			w.ages[k] = time.Now().Add(-2 * unnamedFor)
		}
	}
	w.pass()
	require.NoError(t, w.r.sweepSite(t.Context(), "s1"))
	assert.Len(t, w.objects, held)
	assert.Contains(t, w.page("posts/a/index.html"), "Edit 9")
}

func TestLoop(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	w := newWorld(t)
	l := NewLoop(db, w.r)

	mock.ExpectQuery("pg_try_advisory_lock").WillReturnRows(sqlmock.NewRows([]string{"ok"}).AddRow(false))
	require.ErrorIs(t, l.pass(t.Context()), bgloop.ErrSkipped, "another replica renders")
	mock.ExpectQuery("pg_try_advisory_lock").WillReturnError(errors.New("down"))
	require.ErrorContains(t, l.pass(t.Context()), "down")
	assert.Empty(t, w.env.RenderID)

	l.Wake()
	l.Wake()
	assert.Len(t, l.wake, 1, "changes close together are one")
	stop := make(chan struct{})
	close(stop)
	l.Run(t.Context(), stop)
}

// The collections a publish checks a release without are named from the
// folder's listing (#3024), none when nothing is content.
func TestCollectionsAreNamedFromTheListing(t *testing.T) {
	w := newWorld(t)
	w.folder["authors/jo.json"] = `{"name":"Jo"}`
	st := &site.Site{ID: "s1"}
	names, err := w.r.Collections(context.Background(), st, "dev")
	require.NoError(t, err)
	assert.Equal(t, []string{"authors", "posts"}, names)

	w.mounts[0].Content = false
	names, err = w.r.Collections(context.Background(), st, "dev")
	require.NoError(t, err)
	assert.Empty(t, names)

	w.down = errors.New("down")
	_, err = w.r.Collections(context.Background(), st, "dev")
	require.Error(t, err)
}
