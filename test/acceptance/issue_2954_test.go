//go:build integration

package acceptance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2954: the guides lead to the right design, and the CMS guide
// is followed as written. The criteria read the guide's own templates, schema,
// script and editor out of the page the platform serves
// (internal/platform/knowledgebuiltin/pages/building-a-cms.md), change only the
// names a deployment chooses (the folder, the connection, the endpoint, the
// image service and its format), and use the editor's endpoint as its page
// does, signed in on the editor's private address. The image service is one the
// criterion runs: it downloads the original by the link it is given and PUTs
// each size to the upload link.
//
// Wire forms: search takes intent as a string; manage_site, manage_resource,
// manage_application, manage_schema and manage_script take their arguments as
// JSON strings, media and files as lists of objects with content as a boolean.
// An editor's request is an HTTP GET or a POST of a JSON object to
// /endpoints/<name> naming the editor's hostname in Host.

const cmsGuide2954 = "../../internal/platform/knowledgebuiltin/pages/building-a-cms.md"

// guideFile2954 is the block of the guide marked "```<lang> <name>".
func guideFile2954(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(cmsGuide2954)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("(?ms)^```[a-z]+ " + regexp.QuoteMeta(name) + "\n(.*?)^```$").FindSubmatch(raw)
	if m == nil {
		t.Fatalf("the guide has no block for %s", name)
	}
	return string(m[1])
}

func guideBlock2954(t *testing.T, lang string) string {
	t.Helper()
	raw, err := os.ReadFile(cmsGuide2954)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("(?ms)^```" + lang + "\n(.*?)^```$").FindSubmatch(raw)
	if m == nil {
		t.Fatalf("the guide has no %s block", lang)
	}
	return string(m[1])
}

// TestIssue2954_SearchLeadsToTheGuide: a person's words find the right guide
// before any other.
func TestIssue2954_SearchLeadsToTheGuide(t *testing.T) {
	c := connect(t)
	const website, cms, fast, shop = "Building a website", "Building a CMS", "Fast sites", "A public application, start to finish"
	for intent, want := range map[string]string{
		"build a website":          website,
		"make a website":           website,
		"add a blog":               website,
		"replace WordPress":        cms,
		"build a CMS":              cms,
		"make my site load fast":   fast,
		"responsive images":        fast,
		"online store":             shop,
		"sell our products online": shop,
	} {
		got := c.call("search", map[string]any{"intent": intent, "sources": []string{"knowledge_pages"}, "purpose": "Finding the guide to build the site a person asked for."})
		groups, _ := got["groups"].([]any)
		first := ""
		for _, g := range groups {
			group, _ := g.(map[string]any)
			if hits, _ := group["hits"].([]any); group["source"] == "knowledge_pages" && len(hits) > 0 {
				hit, _ := hits[0].(map[string]any)
				first, _, _ = strings.Cut(fmt.Sprint(hit["text"]), "\n")
			}
		}
		if first != want {
			t.Errorf("%q finds %q first, want %q", intent, first, want)
		}
	}
}

// imageService2954 is the image service: it makes each width of the photo it is
// given a link to and delivers it to the upload link.
func imageService2954(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Source, Name, Format string
			DeliverTo            string `json:"deliver_to"`
			Widths               []int
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		src, err := download2954(in.Source)
		if err != nil {
			http.Error(w, "the original: "+err.Error(), http.StatusBadGateway)
			return
		}
		files := []map[string]any{}
		for _, width := range in.Widths {
			height := src.Bounds().Dy() * width / src.Bounds().Dx()
			name := fmt.Sprintf("%s-%d.%s", in.Name, width, in.Format)
			var buf bytes.Buffer
			_ = png.Encode(&buf, scaled2954(src, width, height))
			req, _ := http.NewRequestWithContext(r.Context(), http.MethodPut, in.DeliverTo+"/"+name, &buf) // #nosec G704 -- the platform under test
			req.Header.Set("Content-Type", "image/"+in.Format)
			res, err := http.DefaultClient.Do(req) // #nosec G704 -- the platform under test
			if err != nil || res.StatusCode != http.StatusCreated {
				http.Error(w, fmt.Sprintf("delivering %s: %v %v", name, res, err), http.StatusBadGateway)
				return
			}
			_ = res.Body.Close()
			files = append(files, map[string]any{"name": name, "width": width, "height": height})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"files": files})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func download2954(source string) (image.Image, error) {
	res, err := http.Get(source) // #nosec G107 G704 -- the platform under test
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	return png.Decode(res.Body)
}

func scaled2954(src image.Image, width, height int) image.Image {
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			out.Set(x, y, src.At(x*src.Bounds().Dx()/width, y*src.Bounds().Dy()/height))
		}
	}
	return out
}

// cms2954 is the guide's CMS on the dev stack.
type cms2954 struct {
	admin              *client
	stamp, site, host  string
	folder, api        string
	editor, editorHost string
	cookie             string
}

func (m *cms2954) names(src string) string {
	for from, to := range map[string]string{
		`"sites/harbor`:          `"` + m.folder,
		`CONNECTION = "content"`: `CONNECTION = "` + conn2539 + `"`,
		`IMAGES = "images"`:      `IMAGES = "img` + m.stamp + `"`,
		`["avif", "webp"]`:       `["png"]`, // what the criterion's image service makes
		"/endpoints/harbor-cms/": "/endpoints/" + m.api + "/",
	} {
		src = strings.ReplaceAll(src, from, to)
	}
	return src
}

func (m *cms2954) file(stage, kind, name, body string) {
	m.admin.call("manage_resource", map[string]any{
		"action": "create", "if_exists": "replace", "scope": "global", "path": m.folder + "/" + stage + kind, "filename": name,
		"display_name": name, "description": "Acceptance 2954", "content_type": "application/json", "index": "none", "content": body,
	})
}

// ask is one request of the editor's page.
func (m *cms2954) ask(t *testing.T, method, route string, body any) map[string]any {
	t.Helper()
	raw := []byte{}
	headers := withCookie2559(m.cookie)
	headers["Origin"] = "http://" + m.editorHost
	headers["Sec-Fetch-Site"] = "same-origin"
	if body != nil {
		raw, _ = json.Marshal(body)
		headers["Content-Type"] = "application/json"
	}
	r := onHost(t, m.editorHost, method, "/endpoints/"+m.api+"/"+route, headers, string(raw))
	got := map[string]any{"_status": r.status, "_body": r.body}
	_ = json.Unmarshal([]byte(r.body), &got)
	return got
}

func (m *cms2954) must(t *testing.T, method, route string, body any) map[string]any {
	t.Helper()
	got := m.ask(t, method, route, body)
	if got["_status"] != http.StatusOK {
		t.Fatalf("%s %s: %v %v", method, route, got["_status"], got["_body"])
	}
	return got
}

func (m *cms2954) page(t *testing.T, path, want string) pageResponse {
	t.Helper()
	r := pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, m.host, http.MethodGet, path, nil, "")
		return r, r.status == http.StatusOK && strings.Contains(r.body, want)
	})
	if !strings.Contains(r.body, want) {
		t.Fatalf("%s answers %d without %q: %s", path, r.status, want, r.body)
	}
	return r
}

// newCMS2954 builds the guide, step by step.
func newCMS2954(t *testing.T) *cms2954 {
	t.Helper()
	stamp := unique1579()
	m := &cms2954{
		admin: connectFor(t, 5*time.Minute), stamp: stamp, site: "acc2954-" + stamp, host: "www.acc2954-" + stamp + ".example.test",
		folder: "sites/h" + stamp, api: "acc2954-cms-" + stamp, editor: "acc2954-ed-" + stamp,
	}
	admin := m.admin

	// 1. The folders and the site.
	m.file("live", "/menus", "main.json", `{"title":"Main menu","links":[{"title":"About","url":"/about/"}]}`)
	m.file("preview", "/menus", "main.json", `{"title":"Main menu","links":[{"title":"About","url":"/about/"}]}`)
	m.file("media", "", "readme.txt", "photos")
	admin.call("manage_site", map[string]any{"command": "create", "name": m.site, "description": "Acceptance 2954"})
	mount := func(prefix, stage string) map[string]any {
		return map[string]any{"prefix": prefix, "scope": "global", "folder": m.folder + "/" + stage}
	}
	content := mount("/content/", "live")
	content["content"] = true
	admin.call("manage_site", map[string]any{"command": "update", "site": m.site, "media": []map[string]any{content, mount("/media/", "media")}})
	admin.call("manage_site", map[string]any{"command": "set_environment", "site": m.site, "environment": "preview"})
	agentsMayPromote2643(t, m.site, "preview")
	agentsMayPromote2643(t, m.site, "prod")
	admin.call("manage_site", map[string]any{"command": "set_environment", "site": m.site, "environment": "preview", "media": []map[string]any{mount("/content/", "preview")}})

	// 2. The templates.
	files := []map[string]any{}
	for _, name := range []string{"_layouts/base.html", "_includes/photo.html", "_includes/list.html", "post.html", "page.html", "section.html", "author.html", "index.html", "feed.xml", "sitemap.xml", "search.json", "search/index.html", "site.css"} {
		files = append(files, map[string]any{"path": name, "content": guideFile2954(t, name)})
	}
	admin.call("manage_site", map[string]any{"command": "publish", "site": m.site, "note": "templates", "files": files})
	for _, env := range []string{"preview", "prod"} {
		admin.call("manage_site", map[string]any{"command": "promote", "site": m.site, "to": env})
	}
	addPublic2938(t, admin, map[string]any{"hostname": m.host, "site": m.site, "environment": "prod"})

	// 3. The tables.
	schema := schema2539(t, "s2954")
	app := "acc2954-app-" + stamp
	admin.call("manage_application", map[string]any{"command": "create", "name": app, "description": "Acceptance 2954"})
	addSchema2539(admin, app, conn2539, schema)
	migration2539(admin, conn2539, schema, 1, guideBlock2954(t, "sql"), "DROP TABLE revisions; DROP TABLE items")
	admin.call("manage_schema", map[string]any{"command": "apply", "connection": conn2539, "schema": schema})

	// 4. The editor's endpoint.
	service := imageService2954(t)
	if status := admin.restJSON(http.MethodPut, "/api/v1/admin/connection-instances/api/img"+stamp, map[string]any{
		"config": map[string]any{"base_url": service.URL, "auth_mode": "none", "connection_name": "img" + stamp}, "description": "Acceptance 2954: the image service",
	}); status >= http.StatusBadRequest {
		t.Fatalf("saving the image connection: HTTP %d", status)
	}
	src := strings.ReplaceAll(m.names(guideBlock2954(t, "python")), `schemas = ["harbor"]`, `schemas = ["`+schema+`"]`)
	if saved := admin.call("manage_script", map[string]any{"command": "create", "name": m.api, "source": src, "description": "Acceptance 2954: the endpoint", "application": app}); saved["status"] == nil || saved["id"] == nil {
		t.Fatalf("saving the guide's script: %v", saved)
	}
	admin.call("manage_application", map[string]any{"command": "add_part", "application": app, "kind": "script", "part_id": scriptID2540(admin, m.api)})
	bindEndpoint(t, admin, m.api, "", map[string]any{
		"endpoint": m.api, "methods": []string{"GET", "POST"}, "path": "/{route...}", "auth_mode": "authenticated", "callers": []string{"persona:admin"}, "timeout_seconds": 60,
	})

	// 5. The editor.
	admin.call("manage_site", map[string]any{"command": "create", "name": m.editor, "description": "Acceptance 2954: the editor"})
	admin.call("manage_site", map[string]any{"command": "publish", "site": m.editor, "note": "editor", "files": []map[string]any{
		{"path": "index.html", "content": guideFile2954(t, "editor/index.html")}, {"path": "editor.js", "content": m.names(guideFile2954(t, "editor/editor.js"))},
	}})
	agentsMayPromote2643(t, m.editor, "prod")
	admin.call("manage_application", map[string]any{"command": "add_part", "application": app, "kind": "site", "part_id": m.editor + "/prod"})
	admin.call("manage_site", map[string]any{"command": "promote", "site": m.editor, "to": "prod"})
	admin.call("manage_application", map[string]any{"command": "release", "application": app, "note": "first"})
	t.Cleanup(func() {
		for _, args := range []struct {
			tool string
			args map[string]any
		}{
			{"manage_application", map[string]any{"command": "delete", "application": app}},
			{"manage_site", map[string]any{"command": "delete", "site": m.editor}},
			{"manage_site", map[string]any{"command": "delete", "site": m.site}},
			{"manage_script", map[string]any{"command": "delete", "name": m.api}},
		} {
			_, _, _ = admin.callRaw(args.tool, args.args)
		}
		admin.rest(http.MethodDelete, "/api/v1/admin/connection-instances/api/img"+stamp, http.NoBody)
	})
	got := admin.call("manage_site", map[string]any{"command": "get", "site": m.editor})
	addresses, _ := got["pages_addresses"].(map[string]any)
	m.editorHost = strings.Split(strings.TrimPrefix(fmt.Sprint(addresses["prod"]), "http://"), ":")[0]
	m.cookie = signIn2604(t, m.editorHost, emailAdminKC2604, passAdminKC2604)
	return m
}

// TestIssue2954_TheCMSGuidePublishesAPostWithNoRelease: the guide, built as
// written, publishes a post that is live with no release and no endpoint
// serving it, its title and share tags in the HTML; a draft is seen only in
// preview; two people saving one post are told apart.
func TestIssue2954_TheCMSGuidePublishesAPostWithNoRelease(t *testing.T) {
	m := newCMS2954(t)
	post := map[string]any{"title": "The pier & the sea", "summary": "It \"opened\"", "date": "2026-12-08", "section": "town", "author": "ann", "body": "<p>Hello <b>all</b></p><script>alert(1)</script>"}
	m.must(t, http.MethodPost, "items/posts/pier", map[string]any{"record": post})
	m.must(t, http.MethodPost, "items/sections/town", map[string]any{"record": map[string]any{"title": "Town"}})
	m.must(t, http.MethodPost, "items/sections/town/publish", map[string]any{})
	if r := onHost(t, m.host, http.MethodGet, "/posts/pier/", nil, ""); r.status != http.StatusNotFound {
		t.Errorf("a draft is public: %d", r.status)
	}
	preview := m.site + "--preview." + pagesDomain2517
	cookie := signIn2604(t, preview, emailAdminKC2604, passAdminKC2604)
	pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, preview, http.MethodGet, "/posts/pier/", withCookie2559(cookie), "")
		return r, r.status == http.StatusOK && strings.Contains(r.body, "The pier & the sea")
	})

	m.must(t, http.MethodPost, "items/posts/pier/publish", map[string]any{})
	r := m.page(t, "/posts/pier/", "<title>The pier & the sea</title>")
	for _, want := range []string{
		`<meta property="og:title" content="The pier &amp; the sea">`, `<link rel="canonical" href="https://www.example.com/posts/pier/">`,
		"<p>Hello <b>all</b></p>", `<a href="/about/">About</a>`, `<a href="/sections/town/">`,
	} {
		if !strings.Contains(r.body, want) {
			t.Errorf("the post lacks %s: %s", want, r.body)
		}
	}
	if strings.Contains(r.body, "alert(1)") {
		t.Errorf("the post runs its writer's script: %s", r.body)
	}
	for path, want := range map[string]string{"/": "/posts/pier/", "/sections/town/": "/posts/pier/", "/feed.xml": "<title>The pier &amp; the sea</title>", "/sitemap.xml": "/posts/pier/", "/search/": "search.json"} {
		m.page(t, path, want)
	}
	var found []map[string]any
	if err := json.Unmarshal([]byte(m.page(t, "/search.json", "pier").body), &found); err != nil || len(found) != 1 || found[0]["title"] != "The pier & the sea" {
		t.Errorf("search.json: %v %v", err, found)
	}
	releases := m.admin.call("manage_site", map[string]any{"command": "releases", "site": m.site})
	if list, _ := releases["releases"].([]any); len(list) != 1 {
		t.Errorf("publishing a post made a release: %d", len(list))
	}

	post["title"] = "Changed"
	m.must(t, http.MethodPost, "items/posts/pier", map[string]any{"version": 1, "record": post})
	if got := m.ask(t, http.MethodPost, "items/posts/pier", map[string]any{"version": 1, "record": post}); got["_status"] != http.StatusConflict {
		t.Errorf("a second save over version 1: %v %v", got["_status"], got["_body"])
	}
	if r := onHost(t, m.host, http.MethodGet, "/posts/pier/", nil, ""); !strings.Contains(r.body, "The pier") {
		t.Errorf("a saved draft is live: %s", r.body)
	}
	m.must(t, http.MethodPost, "items/posts/pier/unpublish", map[string]any{})
	pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, m.host, http.MethodGet, "/posts/pier/", nil, "")
		return r, r.status == http.StatusNotFound
	})
}

// TestIssue2954_OnePhotoIsServedAtEverySize: one photo added in the editor
// gives a page that offers a small file to a phone and a large one to a desktop,
// each kept by the browser.
func TestIssue2954_OnePhotoIsServedAtEverySize(t *testing.T) {
	m := newCMS2954(t)
	src := image.NewRGBA(image.Rect(0, 0, 300, 200))
	src.Set(10, 10, color.White)
	var buf bytes.Buffer
	_ = png.Encode(&buf, src)
	link := m.must(t, http.MethodPost, "photo/link", map[string]any{"name": "pier.png", "type": "image/png", "size": buf.Len()})
	target := fmt.Sprint(link["upload_url"])

	preflight, _ := http.NewRequestWithContext(t.Context(), http.MethodOptions, target, http.NoBody) // #nosec G704 -- the platform under test
	preflight.Header.Set("Origin", "http://"+m.editorHost)
	res, err := http.DefaultClient.Do(preflight) // #nosec G704 -- the platform under test
	if err != nil || !strings.Contains(res.Header.Get("Access-Control-Allow-Methods"), http.MethodPut) {
		t.Errorf("a browser may not PUT to the upload link: %v", err)
	}
	put, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, target, &buf) // #nosec G704 -- the platform under test
	put.Header.Set("Content-Type", "image/png")
	if res, err = http.DefaultClient.Do(put); err != nil { // #nosec G704 -- the platform under test
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var filed map[string]any
	raw, _ := io.ReadAll(res.Body)
	if err := json.Unmarshal(raw, &filed); err != nil || res.StatusCode != http.StatusCreated {
		t.Fatalf("uploading: %d %s", res.StatusCode, raw)
	}
	photo := m.must(t, http.MethodPost, "photo/sizes", map[string]any{"reference": filed["reference"], "alt": "The pier"})
	delete(photo, "_status")
	delete(photo, "_body")
	m.must(t, http.MethodPost, "items/posts/pier", map[string]any{"record": map[string]any{"title": "Pier", "image": photo}})
	m.must(t, http.MethodPost, "items/posts/pier/publish", map[string]any{})
	page := m.page(t, "/posts/pier/", "<picture>")
	sizes := regexp.MustCompile(`(/media/\S+?) (\d+)w`).FindAllStringSubmatch(page.body, -1)
	if len(sizes) != 3 || !strings.Contains(page.body, `sizes="(min-width: 48rem) 48rem, 100vw"`) || !strings.Contains(page.body, `width="1600" height="1066" alt="The pier"`) {
		t.Fatalf("the page's picture: %s", page.body)
	}
	for _, s := range sizes {
		r := onHost(t, m.host, http.MethodGet, s[1], nil, "")
		got, err := png.DecodeConfig(strings.NewReader(r.body))
		if r.status != http.StatusOK || err != nil || fmt.Sprint(got.Width) != s[2] || !strings.Contains(r.header.Get("Cache-Control"), "immutable") {
			t.Errorf("%s: %d, %d wide, %q, %v", s[1], r.status, got.Width, r.header.Get("Cache-Control"), err)
		}
	}
}
