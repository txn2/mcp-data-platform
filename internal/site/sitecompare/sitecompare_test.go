package sitecompare

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

var errDown = errors.New("down")

// The people who ask: one who manages the site, one who can open prod, and one
// who can open nothing.
var (
	manager  = sitesvc.Actor{Email: "manager@example.com"}
	reader   = sitesvc.Actor{Email: "reader@example.com"}
	stranger = sitesvc.Actor{Email: "stranger@example.com"}
)

// world is a site service and store holding releases by site and number.
type world struct {
	sites    map[string]*site.Site
	releases map[string]*site.Release // "<site>/<number>"
	trees    map[string][]site.File   // by release id
	renders  map[string][]site.File   // "<site>/<environment>"
	bodies   map[string]string        // by digest
	reads    atomic.Int64
	fail     string // the call that fails
}

func newWorld() *world {
	return &world{
		sites: map[string]*site.Site{}, releases: map[string]*site.Release{}, trees: map[string][]site.File{},
		renders: map[string][]site.File{}, bodies: map[string]string{},
	}
}

func (w *world) files(bodies map[string]string) []site.File {
	types := map[string]string{"html": "text/html", "png": "image/png", "css": "text/css", "map": "application/json", "xml": "application/xml"}
	out := make([]site.File, 0, len(bodies))
	for name, body := range bodies {
		sum := sha256.Sum256([]byte(body))
		digest := hex.EncodeToString(sum[:])
		w.bodies[digest] = body
		out = append(out, site.File{Path: name, SHA256: digest, Size: int64(len(body)), ContentType: types[name[strings.LastIndexByte(name, '.')+1:]]})
	}
	return out
}

func (w *world) addRelease(st string, n int, bodies map[string]string) *site.Release {
	rel := &site.Release{ID: fmt.Sprintf("%s-r%d", st, n), Number: n}
	w.releases[fmt.Sprintf("%s/%d", st, n)], w.trees[rel.ID] = rel, w.files(bodies)
	return rel
}

func (w *world) Find(_ context.Context, ref string) (*site.Site, error) {
	if st := w.sites[ref]; st != nil {
		return st, nil
	}
	return nil, site.ErrNotFound
}

func (w *world) PermissionsOf(_ context.Context, a sitesvc.Actor, _ *site.Site) (sitesvc.Permissions, error) {
	return sitesvc.Permissions{Manage: a == manager}, w.failing("permissions")
}

func (w *world) Sees(_ context.Context, a sitesvc.Actor, _ *site.Site, env string) (string, error) {
	if a == reader && env == "prod" {
		return site.TreeOutput, w.failing("sees")
	}
	return "", w.failing("sees")
}

func (w *world) OpenableEnvironments(_ context.Context, a sitesvc.Actor, st *site.Site) ([]site.Environment, error) {
	if e := st.Environment("prod"); a == reader && e != nil {
		return []site.Environment{*e}, w.failing("openable")
	}
	return nil, w.failing("openable")
}

// Denied refuses somebody who opens nothing of the site as if there were none.
func (w *world) Denied(ctx context.Context, a sitesvc.Actor, st *site.Site, denied error) error {
	open, err := w.OpenableEnvironments(ctx, a, st)
	if err != nil {
		return err
	}
	if len(open) == 0 {
		return site.ErrNotFound
	}
	return denied
}

func (w *world) ReadStored(_ context.Context, _ string, f site.File) ([]byte, error) {
	w.reads.Add(1)
	return []byte(w.bodies[f.SHA256]), w.failing("read")
}

func (w *world) Release(_ context.Context, id string, n int) (*site.Release, error) {
	if rel := w.releases[fmt.Sprintf("%s/%d", id, n)]; rel != nil {
		return rel, nil
	}
	return nil, site.ErrNoRelease
}

func (w *world) Tree(_ context.Context, id, tree string) ([]site.File, error) {
	if tree != site.TreeOutput {
		return nil, errors.New("only what is served is compared")
	}
	return w.trees[id], w.failing("tree")
}

func (w *world) ServedRender(_ context.Context, id, env string, _ int) ([]site.File, bool, error) {
	files, ok := w.renders[id+"/"+env]
	return files, ok, w.failing("render")
}

func (w *world) failing(call string) error {
	if w.fail == call {
		return errDown
	}
	return nil
}

func footer(text string) string {
	return "<body>\n<p>Page</p>\n<footer>" + text + "</footer>\n</body>\n"
}

// harborWorld is a site whose dev serves release 3, made from 2, and prod 2, with a
// branch.
func harborWorld() (*world, *Service) {
	w := newWorld()
	w.sites["harbor"] = &site.Site{ID: "harbor", Name: "harbor", Environments: []site.Environment{{Name: "dev", Release: 3}, {Name: "stage"}, {Name: "prod", Release: 2}}}
	w.sites["harbor-footer"] = &site.Site{ID: "harbor-footer", Name: "harbor-footer", Environments: []site.Environment{{Name: "dev", Release: 1}}}
	w.addRelease("harbor", 1, map[string]string{"index.html": "old"}).Pruned = true
	w.addRelease("harbor", 2, map[string]string{
		"index.html": footer("Open daily"), "about.html": footer("Open daily"), "gone.html": footer("x"), "logo.png": "png 1",
		"css/site.css": "a{}", "docs/a.html": footer("Same"), "big.html": strings.Repeat("a", maxFileBytes+1), "app.js.map": "{}",
	}).Redirects = []site.Redirect{{From: "/old", To: "/", Status: 301}}
	r3 := w.addRelease("harbor", 3, map[string]string{
		"index.html": footer("Open weekly"), "about.html": strings.ReplaceAll(footer("Open daily"), "<p", "    <p"), "new.html": footer("x"), "logo.png": "png 2",
		"css/site.css": "a{}", "docs/a.html": footer("Same"), "big.html": strings.Repeat("b", maxFileBytes+1), "app.js.map": `{"v":3}`,
	})
	r3.Base, r3.Redirects = 2, []site.Redirect{{From: "/new", To: "/", Status: 301}}
	w.addRelease("harbor-footer", 1, map[string]string{"index.html": footer("Open always")})
	return w, New(w, w)
}

func side(t *testing.T, raw string) Side {
	t.Helper()
	sd, err := ParseSide("harbor", raw)
	require.NoError(t, err)
	return sd
}

func paths(pages []Page) []string {
	out := make([]string, 0, len(pages))
	for _, p := range pages {
		out = append(out, p.Change+" "+p.Path)
	}
	return out
}

func TestParseSide(t *testing.T) {
	for raw, want := range map[string]Side{
		"12": {Site: "harbor", Release: 12}, "dev": {Site: "harbor", Environment: "dev"}, "": {Site: "harbor"}, "default": {Site: "harbor", Environment: "dev"},
		"harbor-footer/dev": {Site: "harbor-footer", Environment: "dev"}, "mcp:site:harbor-footer/4": {Site: "harbor-footer", Release: 4},
	} {
		got, err := ParseSide("harbor", raw)
		require.NoError(t, err, raw)
		assert.Equal(t, want, got, raw)
	}
	got, err := ParseSide("harbor", "\tdev ")
	require.NoError(t, err)
	assert.Equal(t, Side{Site: "harbor", Environment: "dev"}, got, "space around a side is not part of it")
	for _, raw := range []string{"0", "-3", "No Such!", "/"} {
		_, err := ParseSide("harbor", raw)
		assert.ErrorContains(t, err, "is not a release number or an environment", raw)
	}
}

// TestCompare: each path is in its group, what differs first, with the lines
// it differs in; the same paths are only counted.
func TestCompare(t *testing.T) {
	_, s := harborWorld()
	got, err := s.Compare(t.Context(), manager, Request{From: side(t, "2"), To: side(t, "3")})
	require.NoError(t, err)
	assert.Equal(t, Counts{Different: 4, Added: 1, Removed: 1, Whitespace: 1, Identical: 2}, got.Counts)
	assert.Equal(t, []string{
		"different app.js.map", "different big.html", "different index.html", "different logo.png", "added new.html", "removed gone.html", "whitespace about.html",
	}, paths(got.Pages))
	assert.Equal(t, 7, got.Total)
	assert.Zero(t, got.NextOffset)
	assert.Equal(t, End{Site: "harbor", Release: 2}, got.From)
	assert.Equal(t, &Excerpt{From: []Line{{3, "<footer>Open daily</footer>"}}, To: []Line{{3, "<footer>Open weekly</footer>"}}}, got.Pages[2].Excerpt)
	assert.Equal(t, largeNote, got.Pages[1].Note)
	assert.Equal(t, binaryNote, got.Pages[3].Note)
	assert.Nil(t, got.Pages[3].Excerpt)
	assert.Equal(t, "/new", got.RedirectsAdded[0].From)
	assert.Equal(t, "/old", got.RedirectsRemoved[0].From)
	assert.Empty(t, got.LeftOut)

	def, err := s.Compare(t.Context(), manager, Request{From: side(t, ""), To: side(t, "")})
	require.NoError(t, err)
	assert.Equal(t, End{Site: "harbor", Environment: "dev", Release: 3}, def.To, "dev when it is not said")
	assert.Equal(t, End{Site: "harbor", Release: 2}, def.From, "and the release it was made from")
}

// TestCompare_NarrowedAndPaged: the list is narrowed and read in pages, each
// path once, while the counts stay the site's, and its files are read once.
func TestCompare_NarrowedAndPaged(t *testing.T) {
	w, s := harborWorld()
	ask := func(req Request) *Comparison {
		req.From, req.To = side(t, "2"), side(t, "3")
		got, err := s.Compare(t.Context(), manager, req)
		require.NoError(t, err)
		assert.Equal(t, 4, got.Counts.Different, "the counts are the whole site's")
		return got
	}
	assert.Equal(t, []string{"whitespace about.html"}, paths(ask(Request{PathPattern: "about.*"}).Pages))
	assert.Equal(t, []string{"added new.html", "removed gone.html"}, paths(ask(Request{Changes: []string{Removed, Added}}).Pages))
	none, err := json.Marshal(ask(Request{PathPattern: "docs/**"}))
	require.NoError(t, err)
	assert.Contains(t, string(none), `"pages":[]`, "an empty list is [] never null")

	reads, seen := w.reads.Load(), []string{}
	for offset := 0; ; {
		got := ask(Request{Limit: 3, Offset: offset})
		seen = append(seen, paths(got.Pages)...)
		if offset = got.NextOffset; offset == 0 {
			break
		}
	}
	assert.Len(t, seen, 7)
	assert.Equal(t, paths(ask(Request{}).Pages), seen)
	assert.Equal(t, reads, w.reads.Load(), "a page of the list reads no file again")
	assert.Empty(t, ask(Request{Offset: 99}).Pages)

	for _, bad := range []Request{{Limit: MaxLimit + 1}, {Limit: -1}, {Offset: -1}, {PathPattern: "["}, {Changes: []string{"moved"}}} {
		_, err := s.Compare(t.Context(), manager, bad)
		var no *sitesvc.RefusedError
		assert.ErrorAs(t, err, &no, "%+v", bad)
	}
}

// TestCompare_WhoReadsWhat: a comparison answers page text, so it is for the
// people who manage the site, and for others only what an environment they can
// open serves.
func TestCompare_WhoReadsWhat(t *testing.T) {
	w, s := harborWorld()
	w.releases["harbor/2"].PrivateMaps = true
	w.sites["harbor"].Environments[0].Release = 2 // dev serves it too
	for _, tt := range []struct {
		who      sitesvc.Actor
		from, to string
		allowed  bool
	}{
		{manager, "2", "3", true},
		{manager, "harbor-footer/dev", "prod", true},
		{reader, "prod", "prod", true},
		{reader, "2", "prod", true},
		{reader, "3", "prod", false},
		{reader, "prod", "3", false},
		{reader, "prod", "dev", false},
		{reader, "harbor-footer/dev", "prod", false},
		{reader, "", "prod", false},
		{reader, "prod", "nowhere", false},
		{stranger, "prod", "prod", false},
		{stranger, "2", "3", false},
	} {
		from, to := side(t, tt.from), side(t, tt.to)
		_, err := s.Compare(t.Context(), tt.who, Request{From: from, To: to})
		_, pageErr := s.Page(t.Context(), tt.who, from, to, "index.html")
		if tt.allowed {
			require.NoError(t, err, "%+v", tt)
			require.NoError(t, pageErr, "%+v", tt)
			continue
		}
		require.Error(t, err, "%+v", tt)
		require.Error(t, pageErr, "%+v", tt)
		if tt.from != "" { // without one, the release before 2 is one nobody can read
			want := site.ErrNotAllowed
			if tt.who == stranger || strings.HasPrefix(tt.from, "harbor-footer") { // of which the reader opens nothing
				want = site.ErrNotFound
			}
			require.ErrorIs(t, err, want, "%+v", tt)
			require.ErrorIs(t, pageErr, want, "%+v", tt)
		}
	}
	assert.Zero(t, func() int64 {
		w.reads.Store(0)
		_, _ = s.Compare(t.Context(), stranger, Request{From: side(t, "2"), To: side(t, "3")})
		return w.reads.Load()
	}())
}

// TestCompare_APrivateSourceMapIsTheManagers: the map a release keeps private
// is neither listed nor counted for anyone else.
func TestCompare_APrivateSourceMapIsTheManagers(t *testing.T) {
	w, s := harborWorld()
	w.releases["harbor/2"].PrivateMaps, w.releases["harbor/3"].PrivateMaps = true, true
	w.renders["harbor/prod"] = w.trees["harbor-r2"]
	got, err := s.Compare(t.Context(), reader, Request{From: side(t, "2"), To: side(t, "prod")})
	require.NoError(t, err)
	assert.Equal(t, 7, got.Counts.Identical, "every file but the map")
	_, err = s.Page(t.Context(), reader, side(t, "2"), side(t, "prod"), "app.js.map")
	require.ErrorContains(t, err, "neither")
	got, err = s.Compare(t.Context(), manager, Request{From: side(t, "2"), To: side(t, "3"), PathPattern: "*.map"})
	require.NoError(t, err)
	assert.Equal(t, 1, got.Total)
	assert.Len(t, w.trees["harbor-r2"], 8, "the store's list is left as it was")
}

// TestCompare_RecordsBelongToAnEnvironment: pages made from records are
// compared between two environments, and left out, and said to be, where one
// side is a release.
func TestCompare_RecordsBelongToAnEnvironment(t *testing.T) {
	w, s := harborWorld()
	w.sites["harbor"].Media = []site.Mount{{Prefix: "/news/", Scope: "global", Folder: "news", Content: true}}
	w.renders["harbor/dev"] = w.files(map[string]string{"index.html": footer("dev"), "posts/launch/index.html": footer("Launch")})
	w.renders["harbor/prod"] = w.files(map[string]string{"index.html": footer("prod")})
	got, err := s.Compare(t.Context(), manager, Request{From: side(t, "prod"), To: side(t, "dev")})
	require.NoError(t, err)
	assert.Equal(t, []string{"different index.html", "added posts/launch/index.html"}, paths(got.Pages))
	assert.Empty(t, got.LeftOut)
	got, err = s.Compare(t.Context(), manager, Request{From: side(t, "2"), To: side(t, "dev")})
	require.NoError(t, err)
	assert.Equal(t, 7, got.Total)
	assert.Equal(t, recordsNote, got.LeftOut)
	_, err = s.Page(t.Context(), manager, side(t, "2"), side(t, "dev"), "posts/launch/index.html")
	require.ErrorContains(t, err, recordsNote, "and a record's page asked for says why")
}

func TestCompare_Refusals(t *testing.T) {
	w, s := harborWorld()
	for name, tt := range map[string]struct {
		from, to, want string
		is             error
	}{
		"removed by the limit": {"1", "3", "release 1 was removed by the release limit, so it cannot be compared", site.ErrPruned},
		"no such release":      {"2", "9", "release 9 of harbor", site.ErrNoRelease},
		"no such environment":  {"2", "qa", `environment "qa"`, site.ErrNoEnvironment},
		"no such site":         {"2", "elsewhere/dev", "", site.ErrNotFound},
		"nothing served yet":   {"2", "stage", "serves no release yet", nil},
		"no release before it": {"", "harbor-footer/dev", "release 1 has no earlier release to compare with", nil},
	} {
		_, err := s.Compare(t.Context(), manager, Request{From: side(t, tt.from), To: side(t, tt.to)})
		require.ErrorContains(t, err, tt.want, name)
		if tt.is != nil {
			require.ErrorIs(t, err, tt.is, name)
		}
	}
	for _, call := range []string{"permissions", "tree", "render", "read"} {
		w.fail = call
		_, err := New(w, w).Compare(t.Context(), manager, Request{From: side(t, "prod"), To: side(t, "dev")})
		require.ErrorIs(t, err, errDown, call)
	}
	for _, call := range []string{"sees", "openable"} {
		w.fail = call
		_, err := s.Compare(t.Context(), reader, Request{From: side(t, "2"), To: side(t, "prod")})
		require.ErrorIs(t, err, errDown, call)
	}
	w.fail = ""
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	busy := New(w, w)
	for range parallelReads {
		busy.reads <- struct{}{}
	}
	_, err := busy.Page(ended, manager, side(t, "2"), side(t, "3"), "index.html")
	require.ErrorIs(t, err, context.Canceled, "a caller who left does not wait for a turn")
}

// TestPage: one path's whole diff, and why there is none.
func TestPage(t *testing.T) {
	w, s := harborWorld()
	page := func(path string) *PageDiff {
		got, err := s.Page(t.Context(), manager, side(t, "2"), side(t, "3"), path)
		require.NoError(t, err, path)
		assert.Equal(t, path, got.Path)
		return got
	}
	got := page("index.html")
	assert.Equal(t, Different, got.Change)
	assert.Contains(t, got.Diff, "-<footer>Open daily</footer>\n+<footer>Open weekly</footer>")
	assert.Contains(t, got.Diff, "--- harbor release 2\n+++ harbor release 3")
	assert.Equal(t, Whitespace, page("about.html").Change)
	assert.Contains(t, page("about.html").Diff, "+    <p>Page</p>", "the whitespace is in the diff")
	assert.Contains(t, page("new.html").Diff, "+<p>Page</p>")
	assert.Contains(t, page("gone.html").Diff, "-<p>Page</p>")
	assert.Equal(t, PageDiff{From: got.From, To: got.To, Path: "logo.png", Change: Different, Note: binaryNote}, *page("logo.png"))
	assert.Equal(t, largeNote, page("big.html").Note)
	same := page("docs/a.html")
	assert.Equal(t, identical, same.Change)
	assert.Empty(t, same.Diff)

	for _, bad := range []string{"none.html", "../x", ""} {
		_, err := s.Page(t.Context(), manager, side(t, "2"), side(t, "3"), bad)
		var no *sitesvc.RefusedError
		require.ErrorAs(t, err, &no, bad)
	}
	w.fail = "read"
	_, err := s.Page(t.Context(), manager, side(t, "2"), side(t, "3"), "index.html")
	require.ErrorIs(t, err, errDown)
	w.fail = ""

	w.addRelease("harbor", 4, map[string]string{"long.html": strings.Repeat("a line of text\n", 40_000)})
	long, err := s.Page(t.Context(), manager, side(t, "2"), side(t, "4"), "long.html")
	require.NoError(t, err)
	assert.True(t, long.Truncated)
	assert.LessOrEqual(t, len(long.Diff), maxDiffBytes)
	assert.True(t, strings.HasSuffix(long.Diff, "text\n"), "cut at the end of a line")
}

// TestCompare_ManyPages: a word changed in an include of a site of 2,000 pages
// is found on each page.
func TestCompare_ManyPages(t *testing.T) {
	w, s := harborWorld()
	was, is := map[string]string{}, map[string]string{}
	body := strings.Repeat("<p>A paragraph of the page, as long as one is.</p>\n", 8)
	for i := range 2000 {
		name := fmt.Sprintf("p/%04d.html", i)
		was[name], is[name] = fmt.Sprintf("<h1>%d</h1>\n", i)+body+footer("Open daily"), fmt.Sprintf("<h1>%d</h1>\n", i)+body+footer("Open weekly")
	}
	w.addRelease("harbor", 5, was)
	w.addRelease("harbor", 6, is)
	got, err := s.Compare(t.Context(), manager, Request{From: side(t, "5"), To: side(t, "6")})
	require.NoError(t, err)
	assert.Equal(t, Counts{Different: 2000}, got.Counts)
	assert.Equal(t, "<footer>Open daily</footer>", got.Pages[24].Excerpt.From[0].Text)
	assert.Equal(t, DefaultLimit, got.NextOffset)
}

// TestMemo: the last few comparisons are held, the oldest let go first, and
// none too large.
func TestMemo(t *testing.T) {
	var m memo
	for i := range memoSize {
		m.put(fmt.Sprint(i), &classified{counts: Counts{Added: i}})
	}
	m.put("1", &classified{})
	require.NotNil(t, m.get("0"))
	m.put("new", &classified{})
	assert.Nil(t, m.get("1"), "the one read longest ago")
	assert.NotNil(t, m.get("0"))
	m.put("large", &classified{pages: make([]Page, memoPages)})
	assert.NotNil(t, m.get("new"), "the ones with no paths take no room")
	m.put("larger", &classified{pages: make([]Page, 1)})
	assert.Nil(t, m.get("large"), "let go for the room it takes")
	assert.NotNil(t, m.get("larger"))
	m.put("too large", &classified{pages: make([]Page, memoPages+1)})
	assert.Nil(t, m.get("too large"))
}
