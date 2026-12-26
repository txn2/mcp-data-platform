package sitefiles

import (
	"database/sql/driver"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteshown"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

const (
	index    = `<html><head><title>Our  stores</title><link rel="stylesheet" href="css/site.css"></head><body><a href="news/holidays.html">Holidays</a> <img src="/img/logo.svg"></body></html>`
	holidays = `<html><head><title>Opening hours</title></head><body><a href="../index.html">Home</a><a href="/news/holidays">Here</a></body></html>`
)

// world is a shop whose dev serves release 1.
type world struct {
	*sitetest.World
	s    *Service
	mock sqlmock.Sqlmock
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	w := &world{World: sitetest.New(), mock: mock}
	w.s = &Service{Sites: w.Service, DB: db}
	require.Equal(t, 1, w.Publish(t.Context(), "First", map[string]string{
		"index.html": index, "news/holidays.html": holidays, "news/a.txt": "stores open at 9", "css/site.css": `body{background:url(../img/back.png)}`,
		"img/logo.svg": "<svg/>", "img/back.png": "png", "404.html": "<title>Lost</title>", "_redirects": "/old /news/holidays 301\n",
	}))
	return w
}

// dated has the database answer when files changed.
func (w *world) dated(names ...string) {
	rows := sqlmock.NewRows([]string{"path", "number", "created_at", "created_by", "exists"})
	for _, n := range names {
		rows.AddRow([]driver.Value{n, 1, time.Now(), sitetest.Jane.Email, false}...)
	}
	w.mock.ExpectQuery("WITH named AS").WillReturnRows(rows)
}

func (w *world) text(t *testing.T, name string) string {
	t.Helper()
	got, err := w.Service.Working(t.Context(), sitetest.Jane, dev(""))
	require.NoError(t, err)
	for _, f := range got.Files {
		if f.Path == name {
			body, err := w.Service.ReadStored(t.Context(), sitetest.ShopID, f)
			require.NoError(t, err)
			return string(body)
		}
	}
	return ""
}

func dev(path string) site.Ref {
	return site.Ref{Site: sitetest.Shop, Environment: site.EnvDev, Path: path}
}

func paths(u *Uses) []string {
	out := make([]string, 0, len(u.Pages))
	for _, p := range u.Pages {
		out = append(out, p.Path)
	}
	return out
}

func TestFolder(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	w.dated("news/a.txt")
	f, err := w.s.Folder(ctx, sitetest.Jane, dev("/news"), listquery.Request{Page: 1, PerPage: 50})
	require.NoError(t, err)
	assert.Equal(t, "news/", f.Path)
	assert.True(t, f.CanChange)
	assert.Equal(t, 1, f.Items[0].ChangedIn)
	assert.Equal(t, "holidays.html", f.Items[1].Name)
	w.dated("index.html")
	f, err = w.s.Folder(ctx, sitetest.Jane, dev(""), listquery.Request{Page: 1, PerPage: 50, Sort: "changed", Desc: true})
	require.NoError(t, err)
	assert.Equal(t, "index.html", f.Items[0].Path)
	assert.Equal(t, []Sub{{"css", "css/", 1}, {"img", "img/", 2}, {"news", "news/", 2}}, f.Folders)
	_, err = w.s.Folder(ctx, sitetest.Jane, dev("none"), listquery.Request{Page: 1, PerPage: 50})
	assert.ErrorContains(t, err, `There is no folder "none" in dev.`)
	_, err = w.s.Folder(ctx, sitetest.Joe, dev(""), listquery.Request{})
	assert.Error(t, err)
	for _, order := range []string{"", "changed"} {
		w.mock.ExpectQuery("WITH named AS").WillReturnError(errors.New("down"))
		_, err = w.s.Folder(ctx, sitetest.Jane, dev(""), listquery.Request{Page: 1, PerPage: 50, Sort: order})
		assert.Error(t, err)
	}
	assert.Contains(t, Fields().Sorts, "size")
}

func TestSearch(t *testing.T) {
	w := newWorld(t)
	w.dated()
	got, err := w.s.Search(t.Context(), sitetest.Jane, dev(""), " Stores ", 0)
	require.NoError(t, err)
	assert.Empty(t, got.Names)
	assert.Equal(t, 2, got.LinesTotal)
	w.dated()
	got, err = w.s.Search(t.Context(), sitetest.Jane, dev(""), "h", 0)
	require.NoError(t, err)
	assert.Equal(t, "holidays.html", got.Names[0].Name, "a name that starts with it is first")
	assert.Empty(t, got.Lines, "one character finds names alone")
	_, err = w.s.Search(t.Context(), sitetest.Jane, dev(""), "  ", 0)
	assert.ErrorContains(t, err, "from 1 to 200")
	long := shorten(strings.Repeat("é", 500)+"Stores"+strings.Repeat("x", 500), "stores")
	assert.Len(t, []rune(long), maxLine)
	assert.Contains(t, long, "Stores")
}

func TestUsesAndPages(t *testing.T) {
	w := newWorld(t)
	uses := func(path string) []string {
		u, err := w.s.Uses(t.Context(), sitetest.Jane, dev(path))
		require.NoError(t, err)
		return paths(u)
	}
	assert.Equal(t, []string{"index.html"}, uses("img/back.png"), "through the style")
	assert.Equal(t, []string{"index.html"}, uses("/news/holidays.html"), "a page's link to itself is not another page")
	assert.Equal(t, []string{"news/holidays.html"}, uses("index.html"))
	assert.Equal(t, []string{"index.html"}, uses("img/"))
	pages, err := w.s.Pages(t.Context(), sitetest.Jane, dev(""), "open")
	require.NoError(t, err)
	assert.Equal(t, []Page{{Path: "news/holidays.html", Address: "/news/holidays", Title: "Opening hours"}}, pages.Pages)
	pages, err = w.s.Pages(t.Context(), sitetest.Jane, dev(""), "")
	require.NoError(t, err)
	assert.Equal(t, []string{"index.html", "news/holidays.html"}, paths(pages), "not the page of a wrong address")
	pages, err = w.s.Pages(t.Context(), sitetest.Jane, dev(""), "stores")
	require.NoError(t, err)
	assert.Equal(t, []string{"index.html"}, paths(pages))
	_, err = w.s.Pages(t.Context(), sitetest.Jane, dev(""), strings.Repeat("a", 201))
	assert.Error(t, err)
	assert.Empty(t, titleOf("a.txt", "<title>x</title>"))
	assert.Empty(t, titleOf("a.html", "<body><title>x</title>"))
	assert.Empty(t, titleOf("a.html", "text"))
	for range maxHeld + 1 {
		_, err = w.s.graphOf(t.Context(), must(w.Service.Working(t.Context(), sitetest.Jane, dev(""))))
		require.NoError(t, err)
	}
	assert.Len(t, w.s.held, 1)
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestMove_AFileWithItsLinksAndRedirect(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	req := MoveRequest{From: "news/holidays.html", To: "christmas.html", Base: 1, Redirect: true, DryRun: true}
	dry, err := w.s.Move(ctx, sitetest.Jane, sitetest.Shop, req)
	require.NoError(t, err)
	assert.Zero(t, dry.Release)
	assert.Equal(t, 1, w.Site().Environment(site.EnvDev).Release)
	req.DryRun = false
	got, err := w.s.Move(ctx, sitetest.Jane, sitetest.Shop, req)
	require.NoError(t, err)
	assert.Equal(t, Moved{Release: 2, Files: 1, Links: 1, Redirects: []site.Redirect{
		{From: "/news/holidays", To: "/christmas", Status: http.StatusMovedPermanently}, {From: "/news/holidays.html", To: "/christmas", Status: http.StatusMovedPermanently},
	}}, *got)
	assert.Contains(t, w.text(t, "index.html"), `href="christmas`)
	moved := w.text(t, "christmas.html")
	assert.Contains(t, moved, `href="/christmas"`)
	assert.NotContains(t, moved, `../`)
	assert.Empty(t, w.text(t, "news/holidays.html"))
	rel, err := w.Store.Release(ctx, sitetest.ShopID, 2)
	require.NoError(t, err)
	assert.Equal(t, "/christmas", rel.Redirects[2].To, "the older redirect leads to where the page is now")

	_, err = w.s.Move(ctx, sitetest.Jane, sitetest.Shop, req)
	require.Error(t, err, "dev has another release by now")
	stale, ok := errors.AsType[*basedon.StaleError](w.s.Newer(ctx, sitetest.Shop, err))
	require.True(t, ok)
	assert.Equal(t, sitetest.Jane.Email, stale.By)
	assert.Equal(t, "2", stale.Current, "the release to read before the next try")
	assert.ErrorIs(t, w.s.Newer(ctx, sitetest.Shop, site.ErrStale), site.ErrStale)
	assert.Equal(t, err, w.s.Newer(ctx, "none", err))
}

func TestMove_AFolderAndBack(t *testing.T) {
	w := newWorld(t)
	got, err := w.s.Move(t.Context(), sitetest.Jane, sitetest.Shop, MoveRequest{From: "news/", To: "about/news/", Base: 1, Redirect: true})
	require.NoError(t, err)
	assert.Equal(t, 2, got.Files)
	assert.Equal(t, []site.Redirect{{From: "/news/*", To: "/about/news/:splat", Status: http.StatusMovedPermanently}}, got.Redirects)
	got, err = w.s.Move(t.Context(), sitetest.Jane, sitetest.Shop, MoveRequest{From: "img/", To: "pictures/", Base: 2, Redirect: true})
	require.NoError(t, err)
	assert.Empty(t, got.Redirects, "no page is in it")
	assert.Contains(t, w.text(t, "css/site.css"), "../pictures/back.png")
	assert.Contains(t, w.text(t, "index.html"), "/pictures/logo.svg")
}

func TestMove_Refusals(t *testing.T) {
	w := newWorld(t)
	for want, r := range map[string]MoveRequest{
		"A file named \"404.html\" already exists": {From: "index.html", To: "404.html"},
		"A folder named \"img\" already exists":    {From: "news/", To: "img"},
		`dev has no "none.html"`:                   {From: "none.html", To: "a.html"},
		"Enter a different name.":                  {From: "/index.html", To: "index.html"},
		"is a reserved file name":                  {From: "_redirects", To: "a"},
		"cannot be moved into itself":              {From: "news/", To: "news/old/"},
		"The limit is 1024":                        {From: "index.html", To: strings.Repeat("é", 1025)},
		"..":                                       {From: "index.html", To: "../a.html"},
	} {
		r.Base = 1
		_, err := w.s.Move(t.Context(), sitetest.Jane, sitetest.Shop, r)
		assert.ErrorContains(t, err, want)
	}
	_, err := w.s.Move(t.Context(), sitetest.Vi, sitetest.Shop, MoveRequest{Base: 1})
	assert.ErrorIs(t, err, site.ErrNotAllowed)
}

func TestRemove(t *testing.T) {
	w := newWorld(t)
	remove := func(path string, base int) (int, error) {
		_, n, err := w.s.Remove(t.Context(), sitetest.Jane, sitetest.Shop, RemoveRequest{Path: path, Base: base})
		return n, err
	}
	for _, none := range []string{"none", "", "/"} {
		_, err := remove(none, 1)
		assert.ErrorContains(t, err, "dev has no", none)
	}
	n, err := remove("img/", 1)
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	n, err = remove("_redirects", 2)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	_, err = remove("index.html", 2)
	assert.Error(t, err)
}

func TestPreview(t *testing.T) {
	w := newWorld(t)
	look := func(r PreviewRequest) *Preview {
		p, err := w.s.Preview(t.Context(), sitetest.Jane, sitetest.Shop, r)
		require.NoError(t, err)
		return p
	}
	p := look(PreviewRequest{Path: "css/site.css", Content: "body{color:red}"})
	assert.Equal(t, "index.html", p.Page.Path, "the first page that uses it")
	assert.Contains(t, p.HTML, "data:text/css;base64,Ym9keXtjb2xvcjpyZWR9")
	assert.Contains(t, p.HTML, "data:image/svg+xml;base64,")
	p = look(PreviewRequest{Path: "news/holidays.html", Content: "<SCRIPT>1</script>"})
	assert.True(t, p.Scripts)
	assert.Equal(t, "/news/holidays", p.Page.Address)
	assert.Nil(t, look(PreviewRequest{Path: "news/a.txt", Content: "a"}).Page, "no page uses it")
	assert.True(t, look(PreviewRequest{Path: "news/a.txt", Content: "a", Page: "/gone.html"}).Deleted)
	_, err := w.s.Preview(t.Context(), sitetest.Jane, sitetest.Shop, PreviewRequest{Content: strings.Repeat("a", maxText+1)})
	assert.ErrorContains(t, err, "no preview")
	_, err = w.s.Preview(t.Context(), sitetest.Joe, sitetest.Shop, PreviewRequest{})
	assert.Error(t, err)
}

// A preview holds at most MaxShown, however its styles import each other.
func TestPreview_StylesThatImportStyles(t *testing.T) {
	w := newWorld(t)
	page := func(files map[string]string) string {
		files["index.html"] = `<link rel="stylesheet" href="/s0.css">`
		w.Publish(t.Context(), "", files)
		p, err := w.s.Preview(t.Context(), sitetest.Jane, sitetest.Shop, PreviewRequest{Path: "index.html", Content: files["index.html"]})
		require.NoError(t, err)
		return p.HTML
	}
	inside := func(html string) string {
		_, rest, ok := strings.Cut(html, "data:text/css;base64,")
		if !ok {
			return ""
		}
		body, _ := base64.StdEncoding.DecodeString(rest[:strings.IndexFunc(rest, func(r rune) bool { return strings.ContainsRune(`")' >`, r) })])
		return string(body)
	}
	deep := map[string]string{}
	for i := range 8 {
		deep["s"+strconv.Itoa(i)+".css"] = `@import "/s` + strconv.Itoa(i+1) + `.css";`
	}
	depth := 0
	for css := inside(page(deep)); css != ""; css = inside(css) {
		depth++
	}
	assert.Equal(t, maxNested, depth)

	wide := map[string]string{"s0.css": strings.Repeat(`@import "/s1.css";`, 100), "s1.css": strings.Repeat(`@import "/s2.css";`, 100), "s2.css": "p{}" + strings.Repeat(" ", 1<<10)}
	assert.Less(t, len(page(wide)), siteshown.Max+1<<20)
	assert.Contains(t, page(map[string]string{"s0.css": `p{background:url(/big.png)}`, "big.png": strings.Repeat("a", siteshown.MaxFile+1)}), "data:text/css", "a style is shown without a picture that is too large")
}

// What counts is what a file takes in the page, where each style around it
// makes it larger. A picture that has no room is left out alone, and the
// answer says how many files are.
func TestPreview_SaysWhatItLeavesOut(t *testing.T) {
	w := newWorld(t)
	files := map[string]string{"index.html": `<link rel="stylesheet" href="/s0.css"><img src="/last.png">`, "last.png": "small"}
	for i := range maxNested - 1 {
		files["s"+strconv.Itoa(i)+".css"] = `@import "/s` + strconv.Itoa(i+1) + `.css";`
	}
	var pictures strings.Builder
	for i := range 7 {
		name := "p" + strconv.Itoa(i) + ".png"
		files[name] = strings.Repeat("a", siteshown.MaxFile)
		_, _ = pictures.WriteString("p{background:url(/" + name + ")}")
	}
	files["s"+strconv.Itoa(maxNested-1)+".css"] = pictures.String()
	w.Publish(t.Context(), "", files)
	p, err := w.s.Preview(t.Context(), sitetest.Jane, sitetest.Shop, PreviewRequest{Path: "index.html", Content: files["index.html"]})
	require.NoError(t, err)
	assert.Less(t, len(p.HTML), siteshown.Max+1<<10)
	assert.Greater(t, len(p.HTML), siteshown.Max/3, "the pictures there is room for are shown")
	assert.Contains(t, p.HTML, "data:text/css")
	assert.Contains(t, p.HTML, "data:image/png;base64,c21hbGw=", "one that fits is shown after some that do not")
	assert.Equal(t, 6, p.LeftOut)
}

func TestReplaceForms(t *testing.T) {
	w := newWorld(t)
	require.Equal(t, 2, w.Publish(t.Context(), "", map[string]string{"index.html": index, "contact.html": `<body><form action="https://example.com/send"><input name="a"></form></body>`}))
	replace := func(forms map[string]string, base int) error {
		_, err := w.s.ReplaceForms(t.Context(), sitetest.Jane, sitetest.Shop, "https://portal.example.com", FormsRequest{Base: base, Forms: forms})
		return err
	}
	assert.ErrorContains(t, replace(nil, 2), "Select a form")
	assert.ErrorContains(t, replace(map[string]string{"/none": "contact"}, 2), "no page")
	assert.ErrorContains(t, replace(map[string]string{"/contact": "a b\""}, 2), "does not exist")
	assert.ErrorContains(t, replace(map[string]string{"/": "contact"}, 2), "no longer has a form")
	assert.Error(t, replace(map[string]string{"/contact": "contact"}, 1))
	require.NoError(t, replace(map[string]string{"/contact": "contact"}, 2))
	assert.NotContains(t, w.text(t, "contact.html"), "example.com/send")
}
