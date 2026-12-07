package sitecrawl

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
)

// TestCrawl_OneFilePerReleasePath: two addresses that are one file of a release
// are copied once (#2914).
func TestCrawl_OneFilePerReleasePath(t *testing.T) {
	home := page(`<a href="/index.html">h</a><a href="/docs/">d</a><a href="/docs/index.html">d</a><a href="/about">a</a><a href="/about.html">a</a><a href="/_redirects">r</a>`)
	s := serve(t, map[string]answer{
		"/": home, "/index.html": home,
		"/docs/": page("docs"), "/docs/index.html": page("docs"),
		"/about": page("about"), "/about.html": page("another about"),
		"/_redirects": {status: 200, ctype: "text/plain", body: "/a /b 301"},
	})
	got, err := crawler(s).Crawl(context.Background(), Request{Start: s.URL})
	require.NoError(t, err)

	names := map[string]int{}
	for _, f := range got.Files {
		names[f.Path]++
	}
	assert.Equal(t, map[string]int{"index.html": 1, "docs/index.html": 1, "about.html": 1}, names)
	assert.Equal(t, "about", files(got)["about.html"], "the first copy is kept")
	reasons := map[string]string{}
	for _, sk := range got.Skipped {
		reasons[sk.Address] = sk.Reason
	}
	assert.Equal(t, "its content differs from /about, already copied to the same file, about.html", reasons["/about.html"])
	assert.Contains(t, reasons, "/_redirects")
	assert.NotContains(t, reasons, "/index.html")
	assert.NotContains(t, reasons, "/docs/index.html")
}

// TestCrawl_AssetsThatNeedTheirQueryOrRedirect: a file a page loads is in the
// release however the source serves it (#2915).
func TestCrawl_AssetsThatNeedTheirQueryOrRedirect(t *testing.T) {
	var cdnHits []string
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnHits = append(cdnHits, r.URL.Path)
		if strings.HasSuffix(r.URL.Path, ".css") {
			w.Header().Set("Content-Type", "text/css")
			_, _ = w.Write([]byte(`body{background:url(/cdn-only.png)}`))
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("jpeg"))
	}))
	t.Cleanup(cdn.Close)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/":
			w.Header().Set("Content-Type", htmlType)
			_, _ = w.Write([]byte(`<link rel="stylesheet" href="/theme.css?id=7"><link rel="canonical" href="/moved">
				<link rel="stylesheet" href="/cdn.css"><img src="/img/hero.jpg"><img src="/gone.png?x=1"><img src="/loop.png"><img src="/login.png">
				<img src="/bad.png"><img src="/user.png"><a href="/late.jpg">late</a><a href="/second">s</a>`))
		case "/second":
			w.Header().Set("Content-Type", htmlType)
			_, _ = w.Write([]byte(`<img src="/late.jpg">`))
		case "/theme.css?id=7":
			w.Header().Set("Content-Type", "text/css")
			_, _ = w.Write([]byte(`@font-face{src:url(/font.woff2)}`))
		case "/font.woff2":
			_, _ = w.Write([]byte("font"))
		case "/cdn.css":
			http.Redirect(w, r, cdn.URL+"/x.css", http.StatusFound)
		case "/img/hero.jpg", "/late.jpg":
			http.Redirect(w, r, cdn.URL+"/hero.jpg?token=s3cr3t", http.StatusFound)
		case "/loop.png":
			http.Redirect(w, r, "/loop.png", http.StatusFound)
		case "/login.png":
			http.Redirect(w, r, "/", http.StatusFound)
		case "/user.png":
			http.Redirect(w, r, "http://user:s3cr3t@example.com/", http.StatusFound)
		case "/bad.png":
			w.WriteHeader(http.StatusFound)
		case "/moved":
			http.Redirect(w, r, "/second", http.StatusMovedPermanently)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(s.Close)
	client := s.Client()
	client.CheckRedirect = noFollow
	got, err := (&Crawler{Client: client, MaxPages: 100, MaxBytes: 1 << 20}).Crawl(context.Background(), Request{Start: s.URL})
	require.NoError(t, err)

	fs := files(got)
	assert.Contains(t, fs["theme.css"], "font-face")
	assert.Equal(t, "font", fs["font.woff2"], "and what it references")
	assert.Equal(t, "jpeg", fs["img/hero.jpg"])
	assert.Equal(t, "jpeg", fs["late.jpg"], "linked as a page first, loaded by a later one")
	assert.Contains(t, fs["cdn.css"], "cdn-only")
	assert.Equal(t, "/moved /second 301\n", fs["_redirects"], "a page still becomes a rule, and only a page")
	assert.NotContains(t, fs, "cdn-only.png")
	assert.NotContains(t, cdnHits, "/cdn-only.png", "nothing fetched off the host is read for links")

	reasons := map[string]string{}
	for _, sk := range got.Skipped {
		reasons[sk.Address] = sk.Reason
	}
	assert.NotContains(t, reasons, "/cdn-only.png")
	assert.NotContains(t, reasons, "/late.jpg")
	assert.Equal(t, "answered 404", reasons["/gone.png"])
	assert.Equal(t, "redirected more than 5 times", reasons["/loop.png"])
	assert.Equal(t, "redirected to a page", reasons["/login.png"])
	assert.Equal(t, "redirected with no usable address", reasons["/bad.png"])
	assert.Equal(t, "redirected somewhere a copy cannot follow", reasons["/user.png"])
	assert.NotContains(t, fmt.Sprint(got.Skipped, fs), "s3cr3t", "what a redirect carried is kept nowhere")
}

// TestCrawl_AnAssetsRedirectPassesTheGuard: the source chooses where an asset
// redirects, so a private address is refused at the hop.
func TestCrawl_AnAssetsRedirectPassesTheGuard(t *testing.T) {
	hit := false
	private := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	private.Start()
	t.Cleanup(private.Close)
	c, err := New(siteconfig.CrawlConfig{})
	require.NoError(t, err)
	r := newRun(c, Request{}, mustRoot(t, "https://example.com"))
	_, err = r.asset(context.Background(), mustRoot(t, private.URL+"/x?token=s3cr3t")) //nolint:bodyclose // refused, so there is no body
	require.Error(t, err)
	assert.False(t, hit)
	assert.NotContains(t, err.Error(), "s3cr3t")
	assert.NotContains(t, err.Error(), "127.0.0.1")
}

// A file on another host counts toward the copy's byte limit.
func TestCrawl_AnAssetOffTheHostIsHeldToTheByteLimit(t *testing.T) {
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", 4096)))
	}))
	t.Cleanup(cdn.Close)
	s := serve(t, map[string]answer{"/": page(`<img src="/a.png">`), "/a.png": {status: 302, location: cdn.URL + "/a.png"}})
	c := crawler(s)
	c.MaxBytes = 1024
	_, err := c.Crawl(context.Background(), Request{Start: s.URL})
	require.ErrorContains(t, err, "sites.crawl.max_bytes")
}
