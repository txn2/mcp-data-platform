//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #2956: a mounted folder's files held, compressed and chosen by
// each environment.
//
// Wire forms: manage_site set_environment takes media as a list of objects whose
// prefix, scope, scope_id and folder are strings, and a prefix alone to go back
// to the site's folder; the portal route PUT
// /api/v1/portal/sites/{site}/environments/{environment} takes the same list in
// a JSON body. A request to a site is an HTTP GET naming the hostname in Host,
// with and without Accept-Encoding, If-None-Match and Range.

const news2956 = `{"news":"%s","pad":"` + "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx" + `"}`

func newsFolder2956(t *testing.T, key, text string) (lib library2591, id string) {
	t.Helper()
	lib = newLibrary2591(t, key)
	id = lib.upload(t, key, "", "news.json", "application/json", []byte(strings.Replace(news2956, "%s", strings.Repeat(text+" ", 200), 1)))
	return lib, id
}

// TestIssue2956_AMountedFileIsHeldAndCompressed: a text file is sent
// compressed, answers 304 and by range, a replaced or deleted one shows on every
// replica, and a name that carries a hash is kept by a browser.
func TestIssue2956_AMountedFileIsHeldAndCompressed(t *testing.T) {
	s := mediaSite2591(t)
	lib, id := newsFolder2956(t, keyOwner2604, "first")
	lib.upload(t, keyOwner2604, "", "logo.3f9a1c7be2.png", "image/png", []byte("PNG"))
	c := connectAs(t, keyOwner2604)
	c.call("manage_site", map[string]any{"command": "update", "site": s.name, "media": []map[string]any{lib.mount("/content/")}})

	for _, enc := range []string{"br", "gzip"} {
		r := pollUntil2518(t, func() (pageResponse, bool) {
			r := getMedia2591(t, s, "/content/news.json", map[string]string{"Accept-Encoding": enc})
			return r, r.status == http.StatusOK && r.header.Get("Content-Encoding") == enc
		})
		if r.header.Get("Content-Encoding") != enc || !strings.Contains(r.header.Get("Vary"), "Accept-Encoding") || len(r.body) > 600 {
			t.Errorf("%s: %d bytes, %v", enc, len(r.body), r.header)
		}
		tag := r.header.Get("ETag")
		if r = getMedia2591(t, s, "/content/news.json", map[string]string{"Accept-Encoding": enc, "If-None-Match": tag}); tag == "" || r.status != http.StatusNotModified {
			t.Errorf("%s revalidated by %q: %d", enc, tag, r.status)
		}
	}
	if r := getMedia2591(t, s, "/content/news.json", map[string]string{"Accept-Encoding": "identity", "Range": "bytes=0-7"}); r.status != http.StatusPartialContent || r.body != `{"news":` {
		t.Errorf("a range: %d %q", r.status, r.body)
	}
	if r := getMedia2591(t, s, "/content/logo.3f9a1c7be2.png", nil); !strings.Contains(r.header.Get("Cache-Control"), "immutable") {
		t.Errorf("a hashed name: %d %v", r.status, r.header)
	}

	served := replicas(t)
	everyReplica := func(want func(pageResponse) bool, what string) {
		t.Helper()
		for range 2 {
			for _, r := range served {
				got := pollUntil2518(t, func() (pageResponse, bool) {
					p := at2956(t, r.base, publicHost2619(s, "stage"), "/content/news.json")
					return p, want(p)
				})
				if !want(got) {
					t.Errorf("%s on %s: %d %.60s", what, r.name, got.status, got.body)
				}
			}
		}
	}
	everyReplica(func(p pageResponse) bool { return strings.Contains(p.body, "first") }, "the file")
	c.call("manage_resource", map[string]any{"action": "replace_content", "reference": "mcp:resource:" + id, "content": `{"news":"second"}`, "content_type": "application/json"})
	everyReplica(func(p pageResponse) bool { return p.body == `{"news":"second"}` }, "the replaced file")
	c.call("manage_resource", map[string]any{"action": "delete", "reference": "mcp:resource:" + id, "force": true})
	everyReplica(func(p pageResponse) bool { return p.status == http.StatusNotFound }, "the deleted file")
}

// at2956 asks one replica for a page of host.
func at2956(t *testing.T, base, host, path string) pageResponse {
	t.Helper()
	t.Setenv("MCP_BASE_URL", base)
	return onHost(t, host, http.MethodGet, path, nil, "")
}

// TestIssue2956_EachEnvironmentServesItsOwnFolder: one release answers a path
// from each environment's folder, through a promote and a rollback, and an
// environment with none serves the site's.
func TestIssue2956_EachEnvironmentServesItsOwnFolder(t *testing.T) {
	s := mediaSite2591(t)
	s.setEnv(t, keyOwner2604, "preview", map[string]any{"after": "stage"})
	agentsMayPromote2643(t, s.name, "preview")
	promote2602(t, s, "preview", 1)
	preview := s.publicDomain(t, "preview")
	shared, _ := newsFolder2956(t, keyOwner2604, "shared")
	live, _ := newsFolder2956(t, keyOwner2604, "live")
	c := connectAs(t, keyOwner2604)
	c.call("manage_site", map[string]any{"command": "update", "site": s.name, "media": []map[string]any{shared.mount("/content/")}})
	s.setEnv(t, keyOwner2604, "stage", map[string]any{"media": []map[string]any{live.mount("/content/")}})

	both := func(stage, other string) {
		t.Helper()
		for host, want := range map[string]string{publicHost2619(s, "stage"): stage, preview: other} {
			got := pollUntil2518(t, func() (pageResponse, bool) {
				r := onHost(t, host, http.MethodGet, "/content/news.json", nil, "")
				return r, strings.Contains(r.body, want)
			})
			if !strings.Contains(got.body, want) {
				t.Errorf("%s: %d %.60s", host, got.status, got.body)
			}
		}
	}
	both("live", "shared")
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "note": "v2", "files": []map[string]any{{"path": "index.html", "content": "<h1>v2</h1>"}}})
	promote2602(t, s, "stage", 2)
	both("live", "shared")
	c.call("manage_site", map[string]any{"command": "rollback", "site": s.name, "environment": "stage", "release": 1})
	both("live", "shared")
	got := c.call("manage_site", map[string]any{"command": "get", "site": s.name})
	if text := fmt.Sprint(got); !strings.Contains(text, live.folder) {
		t.Errorf("manage_site get does not name stage's folder: %s", text)
	}
	c.call("manage_site", map[string]any{"command": "set_environment", "site": s.name, "environment": "stage", "media": []map[string]any{{"prefix": "/content/"}}})
	both("shared", "shared")
}

// TestIssue2956_AnAgentsChangeOfProdWaits: an agent's change of the folder
// people see waits on a person, and a folder the caller cannot read is refused.
func TestIssue2956_AnAgentsChangeOfProdWaits(t *testing.T) {
	s := mediaSite2591(t)
	s.promote(t, "stage", "prod")
	host := s.publicDomain(t, "prod")
	shared, _ := newsFolder2956(t, keyOwner2604, "shared")
	live, _ := newsFolder2956(t, keyOwner2604, "live")
	theirs, _ := newsFolder2956(t, keyPeer2604, "theirs")
	agent := connectAs(t, keyOwner2604)
	if status, got := s.rest(t, keyOwner2604, http.MethodPatch, "", map[string]any{"media": []map[string]any{shared.mount("/content/")}}); status != http.StatusOK {
		t.Fatalf("mounting: %d %v", status, got)
	}
	change := func(l library2591) map[string]any {
		return map[string]any{"command": "set_environment", "site": s.name, "environment": "prod", "media": []map[string]any{l.mount("/content/")}}
	}
	res, text, err := agent.callRaw("manage_site", change(theirs))
	if err != nil || !res.IsError || !strings.Contains(text, "that you can read") {
		t.Errorf("a folder the caller cannot read: %v %s", err, text)
	}
	res, text, err = agent.callRaw("manage_site", change(live))
	if err != nil || !res.IsError || !strings.Contains(text, "APPROVAL_REQUIRED") {
		t.Fatalf("an agent changed prod's folder: %v %s", err, text)
	}
	if r := onHost(t, host, http.MethodGet, "/content/news.json", nil, ""); !strings.Contains(r.body, "shared") {
		t.Errorf("prod changed before a person decided: %d %.60s", r.status, r.body)
	}
	decideInPortal2643(t, requestIn2643(t, text))
	agent.call("manage_site", change(live))
	got := pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, host, http.MethodGet, "/content/news.json", nil, "")
		return r, strings.Contains(r.body, "live")
	})
	if !strings.Contains(got.body, "live") {
		t.Errorf("after a person approved: %d %.60s", got.status, got.body)
	}
}
