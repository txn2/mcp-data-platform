//go:build integration

package acceptance

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Acceptance for #2914 and #2915: a crawl stores one file per release path, and
// brings the files a page loads, with the query string or the redirect they
// need.
//
// Wire forms: manage_site crawl's command, site, environment and url are
// strings. No parameter touched admits a second form.

// source2914 serves files by path and query.
func source2914(t *testing.T, serve func(w http.ResponseWriter, at string) bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !serve(w, r.URL.RequestURI()) {
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func page2914(w http.ResponseWriter, body string) bool {
	w.Header().Set("Content-Type", "text/html")
	_, _ = w.Write([]byte(body))
	return true
}

// crawl2914 crawls a source into dev and returns what the crawl answered with
// the release's paths.
func crawl2914(t *testing.T, c *client, url string) (s *siteClient, got map[string]any, files string) {
	t.Helper()
	s = newSite2518(t, c)
	got = c.call("manage_site", map[string]any{"command": "crawl", "site": s.name, "environment": "dev", "url": url})
	return s, got, asJSON(c.call("manage_site", map[string]any{"command": "outline", "site": s.name})["files"])
}

func TestIssue2914_TwoAddressesOfOneFileAreStoredOnce(t *testing.T) {
	c := connect(t)
	srv := source2914(t, func(w http.ResponseWriter, at string) bool {
		switch at {
		case "/", "/index.html":
			return page2914(w, `<h1>home</h1><a href="/index.html">1</a><a href="/about/">2</a><a href="/about/index.html">3</a><a href="/team">4</a><a href="/team/">5</a><a href="/news/">6</a><a href="/news/index.html">7</a>`)
		case "/about/", "/about/index.html":
			return page2914(w, "<h1>about</h1>")
		case "/team", "/team/":
			return page2914(w, "<h1>team</h1>")
		case "/news/":
			return page2914(w, "<h1>first</h1>")
		case "/news/index.html":
			return page2914(w, "<h1>other</h1>")
		}
		return false
	})
	s, got, files := crawl2914(t, c, srv.URL+"/")
	for _, path := range []string{"index.html", "about/index.html", "news/index.html"} {
		if n := strings.Count(files, `"`+path+`"`); n != 1 {
			t.Errorf("the release holds %s %d times: %s", path, n, files)
		}
	}
	skipped := asJSON(got["skipped"])
	if !strings.Contains(skipped, "/news/index.html") || strings.Contains(skipped, "/about/") {
		t.Errorf("only the copy that differs is skipped: %s", skipped)
	}
	body := c.call("manage_site", map[string]any{"command": "get_content", "site": s.name, "path": "news/index.html"})["content"]
	if body != "<h1>first</h1>" {
		t.Errorf("the first copy is the one kept: %v", body)
	}
}

func TestIssue2914_AFileAPageLoadsIsBroughtWithItsQueryOrRedirect(t *testing.T) {
	c := connect(t)
	elsewhere := source2914(t, func(w http.ResponseWriter, at string) bool {
		if at != "/cdn/logo.png" {
			return false
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nfake"))
		return true
	})
	cdn := strings.Replace(elsewhere.URL, "127.0.0.1", "localhost", 1)
	srv := source2914(t, func(w http.ResponseWriter, at string) bool {
		switch at {
		case "/":
			return page2914(w, `<link rel="stylesheet" href="/css/site.css?ver=6"><img src="/logo.png"><img src="/gone.png"><a href="/old">o</a><h1>home</h1>`)
		case "/css/site.css?ver=6":
			w.Header().Set("Content-Type", "text/css")
			_, _ = w.Write([]byte(`body{background:url(../img/bg.png)}`))
			return true
		case "/img/bg.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nbg"))
			return true
		case "/logo.png":
			w.Header().Set("Location", cdn+"/cdn/logo.png")
			w.WriteHeader(http.StatusFound)
			return true
		case "/old":
			w.Header().Set("Location", "/new")
			w.WriteHeader(http.StatusMovedPermanently)
			return true
		case "/new":
			return page2914(w, "<h1>new</h1>")
		}
		return false
	})
	s, got, files := crawl2914(t, c, srv.URL+"/")
	for _, path := range []string{"css/site.css", "img/bg.png", "logo.png"} {
		if !strings.Contains(files, `"`+path+`"`) {
			t.Errorf("%s is not in the release: %s", path, files)
		}
	}
	if skipped := asJSON(got["skipped"]); !strings.Contains(skipped, "/gone.png") || !strings.Contains(skipped, "404") {
		t.Errorf("a file that cannot be fetched is named with its reason: %s", skipped)
	}
	rules := c.call("manage_site", map[string]any{"command": "get_content", "site": s.name, "path": "_redirects"})["content"].(string)
	if !strings.Contains(rules, "/old /new") || strings.Contains(rules, "logo") {
		t.Errorf("only a page becomes a rule: %s", rules)
	}
}
