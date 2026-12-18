//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3162: whether a folder's records are pages belongs to the
// folder an environment serves, not to the site's own folder at that address.
// An override says so with content; get and the portal show every
// environment's folders with it; the environment serves it so; export names
// the content folders of the environment it exports; changing content alone is
// a change, which waits on a person where a folder change does and is refused
// to someone who may not manage the site.
//
// Wire forms: manage_site set_environment takes media as a list of objects
// whose prefix, scope, scope_id and folder are strings and whose content is a
// JSON boolean, sent true, false and left out, with a folder and without one;
// the portal's PUT /api/v1/portal/sites/{site}/environments/{environment}
// takes the same list in a JSON body. manage_site export takes site and
// environment as strings.

// folder3162 is what env serves at /content/ in a site as get and the portal
// answer it.
func folder3162(t *testing.T, got map[string]any, env string) map[string]any {
	t.Helper()
	if inner, ok := got["site"].(map[string]any); ok {
		got = inner
	}
	for _, e := range asList(got["environments"]) {
		if e["name"] != env {
			continue
		}
		for _, f := range asList(e["folders"]) {
			if f["prefix"] == "/content/" {
				return f
			}
		}
	}
	t.Fatalf("%s lists no folder at /content/: %v", env, got["environments"])
	return nil
}

// serves3162 asserts env's folder, whether its records are pages and whether
// it is its own, as manage_site get and the portal's site page both say.
func serves3162(t *testing.T, s *site2604, env, folder string, content, own bool) {
	t.Helper()
	status, page := s.rest(t, keyOwner2604, http.MethodGet, "", nil)
	want2559(t, "reading the site", status, http.StatusOK, page)
	for where, got := range map[string]map[string]any{
		"manage_site get": connectAs(t, keyOwner2604).call("manage_site", map[string]any{"command": "get", "site": s.name}),
		"the portal":      page,
	} {
		if f := folder3162(t, got, env); f["folder"] != folder || f["content"] != content || f["own"] != own {
			t.Errorf("%s shows %s serving %v; want %s, content %t, own %t", where, env, f, folder, content, own)
		}
	}
}

// media3162 is a set_environment of env's folder at /content/.
func media3162(s *site2604, env string, entry map[string]any) map[string]any {
	entry["prefix"] = "/content/"
	return map[string]any{"command": "set_environment", "site": s.name, "environment": env, "media": []map[string]any{entry}}
}

func (l library2591) override3162(content bool) map[string]any {
	m := l.mount("/content/")
	m["content"] = content
	return m
}

// asFiles3162 makes the site's own folder one of files, as a person does on
// the Content tab.
func asFiles3162(t *testing.T, s *site2604, shared library2591) {
	t.Helper()
	status, got := s.rest(t, keyOwner2604, http.MethodPatch, "", map[string]any{"media": []map[string]any{shared.override3162(false)}})
	want2559(t, "serving the site's folder as files", status, http.StatusOK, got)
}

// TestIssue3162_TheOverridesFlagDecides: with the site's folder served as
// files, an environment whose own folder is content serves its records as
// pages, and the rest of the site's environments do not; content false alone
// turns the same folder into files, and true alone back into pages.
func TestIssue3162_TheOverridesFlagDecides(t *testing.T) {
	s, shared, _ := contentSite2955(t, map[string]string{"draft.json": `{"title":"Draft"}`})
	c := connectAs(t, keyOwner2604)
	asFiles3162(t, s, shared)
	gone2955(t, s, "/posts/draft/")
	live := newLibrary2591(t, keyOwner2604)
	live.post(t, "live.json", `{"title":"Live"}`)

	answer := c.call("manage_site", media3162(s, "stage", live.override3162(true)))
	if f := folder3162(t, answer, "stage"); f["content"] != true || f["folder"] != live.folder {
		t.Errorf("set_environment answers %v for stage, want %s as content", f, live.folder)
	}
	serves3162(t, s, "stage", live.folder, true, true)
	serves3162(t, s, "dev", shared.folder, false, false)
	shows2955(t, s, "/posts/live/", "<title>Live</title>")

	answer = c.call("manage_site", media3162(s, "stage", map[string]any{"content": false}))
	if f := folder3162(t, answer, "stage"); f["content"] != false || f["folder"] != live.folder {
		t.Errorf("changing only content answers %v for stage, want %s as files", f, live.folder)
	}
	serves3162(t, s, "stage", live.folder, false, true)
	gone2955(t, s, "/posts/live/")
	shows2955(t, s, "/content/posts/live.json", `"title":"Live"`)

	s.setEnv(t, keyOwner2604, "stage", map[string]any{"media": []map[string]any{{"prefix": "/content/", "content": true}}})
	serves3162(t, s, "stage", live.folder, true, true)
	shows2955(t, s, "/posts/live/", "<title>Live</title>")
}

// TestIssue3162_ContentLeftOutStaysWhatItIs: an override that does not say
// keeps the flag the prefix has there, and a prefix alone goes back to the
// site's folder and flag.
func TestIssue3162_ContentLeftOutStaysWhatItIs(t *testing.T) {
	s, shared, _ := contentSite2955(t, map[string]string{"draft.json": `{"title":"Draft"}`})
	live := newLibrary2591(t, keyOwner2604)
	live.post(t, "live.json", `{"title":"Live"}`)
	c := connectAs(t, keyOwner2604)
	c.call("manage_site", media3162(s, "stage", live.mount("/content/")))
	serves3162(t, s, "stage", live.folder, true, true)
	shows2955(t, s, "/posts/live/", "<title>Live</title>")

	c.call("manage_site", media3162(s, "stage", live.override3162(false)))
	gone2955(t, s, "/posts/live/")
	c.call("manage_site", media3162(s, "stage", map[string]any{}))
	serves3162(t, s, "stage", shared.folder, true, false)
	shows2955(t, s, "/posts/draft/", "<title>Draft</title>")
}

// TestIssue3162_ExportNamesItsEnvironmentsContentFolders: an export leaves out
// the content folders of the environment it exports, naming the ones that
// environment serves: the override's for one, the site's for another, and none
// for one whose folder is files.
func TestIssue3162_ExportNamesItsEnvironmentsContentFolders(t *testing.T) {
	s, shared, _ := contentSite2955(t, map[string]string{"draft.json": `{"title":"Draft"}`})
	live := newLibrary2591(t, keyOwner2604)
	live.post(t, "live.json", `{"title":"Live"}`)
	c := connectAs(t, keyOwner2604)
	c.call("manage_site", media3162(s, "stage", live.override3162(true)))

	left := func(env, as string) []any {
		t.Helper()
		out, _ := export3093(t, c, map[string]any{"site": s.name, "environment": env, "filename": s.name + "-" + as + ".zip"})
		folders, _ := asMap(out["left_out"])["content_folders"].([]any)
		return folders
	}
	if got := left("stage", "stage"); !slices.Equal(got, []any{live.folder}) {
		t.Errorf("stage's export leaves out %v, want %s", got, live.folder)
	}
	if got := left("dev", "dev"); !slices.Equal(got, []any{shared.folder}) {
		t.Errorf("dev's export leaves out %v, want %s", got, shared.folder)
	}
	c.call("manage_site", media3162(s, "stage", map[string]any{"content": false}))
	if got := left("stage", "files"); len(got) != 0 {
		t.Errorf("stage serves its folder as files, and its export leaves out content folders %v", got)
	}
}

// TestIssue3162_ContentAloneIsDecidedAsAFolderChangeIs: making a folder's
// records pages of prod publishes them, so an agent's change of content alone
// waits on a person, changing nothing until then; someone who may not manage
// the site is refused through the tool and the portal.
func TestIssue3162_ContentAloneIsDecidedAsAFolderChangeIs(t *testing.T) {
	s, shared, _ := contentSite2955(t, map[string]string{"draft.json": `{"title":"Draft"}`})
	agent := connectAs(t, keyOwner2604)
	asFiles3162(t, s, shared)
	s.promote(t, "stage", "prod")
	alone := func() map[string]any { return media3162(s, "prod", map[string]any{"content": true}) }

	s.share(t, keyOwner2604, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"prod"}})
	res, text, err := connectAs(t, keyPeer2604).callRaw("manage_site", alone())
	if err != nil || !res.IsError || strings.Contains(text, "apr_") {
		t.Errorf("someone who may not manage the site changed content, or filed a request to: %v %s", err, firstRunes(text, 300))
	}
	if status, got := s.rest(t, keyPeer2604, http.MethodPut, "/environments/prod", map[string]any{"media": []map[string]any{{"prefix": "/content/", "content": true}}}); status < http.StatusBadRequest {
		t.Errorf("the portal let someone who may not manage the site change content: %d %v", status, got["_raw"])
	}

	res, text, err = agent.callRaw("manage_site", alone())
	if err != nil || !res.IsError || !strings.Contains(text, "APPROVAL_REQUIRED") || !strings.Contains(text, "as pages") {
		t.Fatalf("an agent's change of content alone on prod was not stopped saying what it changes: %v %s", err, firstRunes(text, 400))
	}
	serves3162(t, s, "prod", shared.folder, false, false)

	id := requestIn2643(t, text)
	if _, asked := rest2559(t, keyAdmin2604, http.MethodGet, "/api/v1/portal/approvals/"+id, nil); !strings.Contains(fmt.Sprint(asked["rendering"]), "as pages") {
		t.Errorf("the request does not show its reader that the records become pages: %v", asked["rendering"])
	}
	decideInPortal2643(t, id)
	agent.call("manage_site", alone())
	serves3162(t, s, "prod", shared.folder, true, true)
	serves3162(t, s, "dev", shared.folder, false, false)
}
