//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3256: a site made from a copy of another.
//
// Wire forms: manage_site create takes name, description, copy_of, branch_of
// and from as strings and files as a list of objects with path and content
// strings, content_ref a string and delete a boolean; the portal's
// POST /api/v1/portal/sites/{site}/copies takes name, description and from as
// strings in a JSON body, and GET .../copies/plan takes from in the query.

// fair3256 is a site with everything a site can have: a release in dev and an
// older one in prod, a media and a content folder with prod serving another of
// each kind, a domain, a share and an application.
type fair3256 struct {
	s                *site2604
	media, news, own library2591
}

func files3256() map[string]string {
	return map[string]string{
		"_data/fair/main.json": `{"title":"Autumn Fair","color":"brown"}`,
		"index.html":           "---\n---\n{% for f in site.data.fair %}<h1>{{ f.title }}</h1>{% endfor %}{% for n in site.data.news %}<li>{{ n.title }}</li>{% endfor %}",
		"about.html":           "<h1>About the fair</h1>",
		"css/site.css":         "body { color: brown }",
		"_redirects":           "/old /about.html 301\n",
	}
}

func newFair3256(t *testing.T) *fair3256 {
	t.Helper()
	f := &fair3256{s: newSite2604(t, keyOwner2604, "acc3256-"), media: newLibrary2591(t, keyOwner2604), news: newLibrary2591(t, keyOwner2604), own: newLibrary2591(t, keyOwner2604)}
	f.news.folder += "-news"
	f.own.folder += "-prod"
	f.media.upload(t, keyOwner2604, "", "logo.svg", "image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
	f.news.upload(t, keyOwner2604, "news", "one.json", "application/json", []byte(`{"title":"From the news folder"}`))
	f.own.upload(t, keyOwner2604, "news", "two.json", "application/json", []byte(`{"title":"From prod's own"}`))
	content := f.news.mount("/content/")
	content["content"] = true
	c := connectAs(t, keyOwner2604)
	c.call("manage_site", map[string]any{"command": "update", "site": f.s.name, "media": []map[string]any{f.media.mount("/media/"), content}})
	c.call("manage_site", map[string]any{"command": "publish", "site": f.s.name, "note": "v1", "files": files2893(files3256())})
	f.s.setEnv(t, keyOwner2604, "prod", map[string]any{"media": []map[string]any{f.own.mount("/content/")}})
	f.s.promote(t, "dev", "prod")
	c.call("manage_site", map[string]any{"command": "publish", "site": f.s.name, "base": 1, "note": "v2", "files": files2893(map[string]string{"about.html": "<h1>Next year</h1>"})})
	f.s.publicDomain(t, "prod")
	f.s.share(t, keyOwner2604, map[string]any{"email": emailPeer2604, "level": "view"})
	return f
}

// copied3256 makes a copy of f and removes it with the test.
func (f *fair3256) copied3256(t *testing.T, key string, args map[string]any) (*site2604, map[string]any) {
	t.Helper()
	name := "copy3256-" + unique1579()
	send := map[string]any{"command": "create", "name": name, "description": "Spring", "copy_of": f.s.name}
	maps.Copy(send, args)
	got := connectAs(t, key).call("manage_site", send)
	t.Cleanup(func() { _, _ = rest2559(t, keyAdmin2604, http.MethodDelete, portal2559+"/"+name, nil) })
	return &site2604{name: name, key: key}, got
}

func siteOf3256(t *testing.T, key, name string) map[string]any {
	t.Helper()
	got := connectAs(t, key).call("manage_site", map[string]any{"command": "get", "site": name})
	if inner, ok := got["site"].(map[string]any); ok {
		return inner
	}
	return got
}

// folders3256 are the folders a site serves and each environment's own, as
// manage_site get answers them, without who mounted them and when.
func folders3256(st map[string]any) string {
	bare := func(v any) []map[string]any {
		out := asList(v)
		for _, m := range out {
			delete(m, "created_by")
			delete(m, "created_at")
		}
		return out
	}
	said := map[string]any{"site": bare(st["media"])}
	for _, e := range asList(st["environments"]) {
		said[fmt.Sprint(e["name"])] = bare(e["folders"])
	}
	return asJSON(said)
}

func file3256(t *testing.T, s *site2604, path string) string {
	t.Helper()
	got := connectAs(t, s.key).call("manage_asset", map[string]any{"action": "get_content", "asset_id": "mcp:site:" + s.name + "/dev/" + path})
	return fmt.Sprint(got["content"])
}

// dev serves the original's files with the ones given in place of its own, the
// folders and each environment's own are the original's, only dev has a
// release, and the answer says what was not copied.
func TestIssue3256_ACopyServesTheOriginalsFilesWithSomeReplaced(t *testing.T) {
	f := newFair3256(t)
	s, got := f.copied3256(t, keyOwner2604, map[string]any{"files": []map[string]any{
		{"path": "_data/fair/main.json", "content": `{"title":"Spring Fair","color":"green"}`},
		{"path": "extra.html", "content": "<h1>extra</h1>"},
	}})
	cookie := signIn2604(t, s.host("dev"), emailAdminKC2604, passAdminKC2604)
	page := pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, s.host("dev"), http.MethodGet, "/", withCookie2559(cookie), "")
		return r, r.status == http.StatusOK && strings.Contains(r.body, "From the news folder")
	})
	if !strings.Contains(page.body, "<h1>Spring Fair</h1>") {
		t.Errorf("dev's front page: %s", page.body)
	}
	// from is prod unless it says otherwise, so not dev's newer about.html.
	for path, want := range map[string]string{"/about.html": "About the fair", "/css/site.css": "color: brown", "/extra.html": "extra", "/media/logo.svg": "<svg"} {
		if r := onHost(t, s.host("dev"), http.MethodGet, path, withCookie2559(cookie), ""); r.status != http.StatusOK || !strings.Contains(r.body, want) {
			t.Errorf("%s of the copy: %d %.80s", path, r.status, r.body)
		}
	}
	if r := onHost(t, s.host("dev"), http.MethodGet, "/old", withCookie2559(cookie), ""); r.status != http.StatusMovedPermanently {
		t.Errorf("the copied redirect: %d", r.status)
	}

	orig, made := siteOf3256(t, keyOwner2604, f.s.name), siteOf3256(t, keyOwner2604, s.name)
	if a, b := folders3256(orig), folders3256(made); a != b {
		t.Errorf("the folders differ:\n%s\n%s", a, b)
	}
	for _, e := range asList(made["environments"]) {
		if has := asInt(e["release"]) != 0; has != (e["name"] == "dev") {
			t.Errorf("%v has release %v", e["name"], e["release"])
		}
	}
	if len(asList(made["domains"])) != 0 || len(asList(made["grants"])) != 0 || made["branch"] != nil || made["owner_email"] != "asset.owner@example.com" {
		t.Errorf("the copy has more than the files and folders: %s", asJSON(made))
	}
	left := asJSON(got["not_copied"])
	for _, want := range []string{publicHost2619(f.s, "prod"), emailPeer2604} {
		if !strings.Contains(left, want) {
			t.Errorf("the answer does not name %q as not copied: %s", want, left)
		}
	}
	// The peer opens the original; the copy is its owner's alone. Anyone with
	// the Sites page reads that a site exists and whose it is, and no more.
	if _, seen := f.s.rest(t, keyPeer2604, http.MethodGet, "", nil); len(asList(seen["environments"])) == 0 {
		t.Errorf("the peer opens nothing of the original: %v", seen)
	}
	if _, seen := s.rest(t, keyPeer2604, http.MethodGet, "", nil); len(asList(seen["environments"])) != 0 || len(asList(seen["media"])) != 0 {
		t.Errorf("a person the original is shared with opens the copy: %v", seen)
	}
	if status, _ := s.rest(t, keyPeer2604, http.MethodGet, "/files", nil); status < http.StatusBadRequest {
		t.Errorf("a person the original is shared with lists the copy's files: %d", status)
	}
	if r := onHost(t, s.host("dev"), http.MethodGet, "/", nil, ""); r.status == http.StatusOK {
		t.Errorf("the copy answers a visitor who has not signed in: %d", r.status)
	}
	issue1904Await(t, "the create's audit row naming both sites", func() bool {
		return issue1904Count(t, devDB(t), `SELECT count(*) FROM audit_logs WHERE tool_name = 'manage_site' AND success
			AND parameters->>'command' = 'create' AND parameters::text LIKE '%'||$1||'%' AND parameters::text LIKE '%'||$2||'%'`, f.s.name, s.name) > 0
	})
}

// from picks the environment, and a file can be left out of the copy or read
// by reference.
func TestIssue3256_FromPicksTheEnvironment(t *testing.T) {
	f := newFair3256(t)
	ref := f.media.upload(t, keyOwner2604, "", "page.html", "text/html", []byte("<h1>by reference</h1>"))
	s, _ := f.copied3256(t, keyOwner2604, map[string]any{"from": "dev", "files": []map[string]any{
		{"path": "css/site.css", "delete": true},
		{"path": "ref.html", "content_ref": "mcp:resource:" + ref},
	}})
	if got := file3256(t, s, "about.html"); !strings.Contains(got, "Next year") {
		t.Errorf("a copy from dev: %s", got)
	}
	if got := file3256(t, s, "ref.html"); !strings.Contains(got, "by reference") {
		t.Errorf("a file by reference: %s", got)
	}
	if res, text, err := connectAs(t, keyOwner2604).callRaw("manage_asset", map[string]any{"action": "get_content", "asset_id": "mcp:site:" + s.name + "/dev/css/site.css"}); err != nil || !res.IsError {
		t.Errorf("a file left out is there: %v %s", err, text)
	}
	for _, from := range []string{"stage", "empty"} {
		refused2893(t, keyOwner2604, map[string]any{"command": "create", "name": "no3256-" + unique1579(), "copy_of": f.s.name, "from": from}, "prod or dev")
	}
}

// A later change to either site does not change the other, and deleting the
// original leaves the copy.
func TestIssue3256_TheTwoSitesAreIndependent(t *testing.T) {
	f := newFair3256(t)
	s, _ := f.copied3256(t, keyOwner2604, nil)
	c := connectAs(t, keyOwner2604)
	publish := func(site string, body string) {
		st := siteOf3256(t, keyOwner2604, site)
		var base int
		for _, e := range asList(st["environments"]) {
			if e["name"] == "dev" {
				base = asInt(e["release"])
			}
		}
		c.call("manage_site", map[string]any{"command": "publish", "site": site, "base": base, "note": "after", "files": files2893(map[string]string{"about.html": body})})
	}
	publish(f.s.name, "<h1>only the original</h1>")
	publish(s.name, "<h1>only the copy</h1>")
	// A person's own change: an agent's to a folder prod serves is approved first.
	if status, got := f.s.rest(t, keyOwner2604, http.MethodPatch, "", map[string]any{"media": []map[string]any{f.media.mount("/media/")}}); status >= http.StatusBadRequest {
		t.Fatalf("taking a folder off the original: %d %v", status, got)
	}
	if got := file3256(t, s, "about.html"); !strings.Contains(got, "only the copy") {
		t.Errorf("the copy: %s", got)
	}
	if got := file3256(t, &site2604{name: f.s.name, key: keyOwner2604}, "about.html"); !strings.Contains(got, "only the original") {
		t.Errorf("the original: %s", got)
	}
	if n := len(asList(siteOf3256(t, keyOwner2604, s.name)["media"])); n != 2 {
		t.Errorf("a folder taken off the original left the copy with %d", n)
	}
	if status, got := f.s.rest(t, keyOwner2604, http.MethodDelete, "", nil); status >= http.StatusBadRequest {
		status, got = f.s.rest(t, keyAdmin2604, http.MethodDelete, "", nil)
		if status >= http.StatusBadRequest {
			t.Fatalf("deleting the original: %d %v", status, got)
		}
	}
	if got := file3256(t, s, "index.html"); !strings.Contains(got, "site.data.fair") && !strings.Contains(got, "Autumn Fair") {
		t.Errorf("the copy without its original: %s", got)
	}
}

// none3256 fails when a site of that name exists, or anything was stored for
// one.
func none3256(t *testing.T, name string) {
	t.Helper()
	if n := issue1904Count(t, devDB(t), `SELECT count(*) FROM sites WHERE name = $1`, name); n != 0 {
		t.Errorf("a refused copy left the site %s", name)
	}
}

// Someone who opens the original and does not manage it is refused; one who
// cannot open it is answered as for a site that does not exist; copy_of and
// branch_of together are refused. None of them makes a site.
func TestIssue3256_ACopyNeedsManageAccessToTheOriginal(t *testing.T) {
	f := newFair3256(t)
	name := "no3256-" + unique1579()
	try := func(key string, args map[string]any) string {
		t.Helper()
		send := map[string]any{"command": "create", "name": name}
		maps.Copy(send, args)
		res, text, err := connectAs(t, key).callRaw("manage_site", send)
		if err != nil || !res.IsError {
			t.Fatalf("%v was not refused: %v %s", args, err, text)
		}
		return text
	}
	if text := try(keyPeer2604, map[string]any{"copy_of": f.s.name}); !strings.Contains(text, "manage access") {
		t.Errorf("someone who only opens it: %s", text)
	}
	hidden := newSite2604(t, keyOwner2604, "acc3256h-")
	hidden.publish(t, keyOwner2604, "hidden")
	missing := "acc3256n-" + unique1579()
	got, want := try(keyPeer2604, map[string]any{"copy_of": hidden.name}), try(keyPeer2604, map[string]any{"copy_of": missing})
	if strings.ReplaceAll(got, hidden.name, "X") != strings.ReplaceAll(want, missing, "X") {
		t.Errorf("a site the caller cannot open tells itself from one that does not exist:\n%s\n%s", got, want)
	}
	if text := try(keyOwner2604, map[string]any{"copy_of": f.s.name, "branch_of": f.s.name}); !strings.Contains(text, "copy_of") || !strings.Contains(text, "branch_of") {
		t.Errorf("both together: %s", text)
	}
	if text := try(keyOwner2604, map[string]any{"files": []map[string]any{{"path": "a.html", "content": "a"}}}); !strings.Contains(text, "copy_of") {
		t.Errorf("files with nothing to copy: %s", text)
	}
	if status, _ := f.s.rest(t, keyPeer2604, http.MethodPost, "/copies", map[string]any{"name": name}); status != http.StatusForbidden {
		t.Errorf("the portal's route for someone who only opens it: %d", status)
	}
	if status, _ := hidden.rest(t, keyPeer2604, http.MethodPost, "/copies", map[string]any{"name": name}); status != http.StatusNotFound {
		t.Errorf("the portal's route for a site they cannot open: %d", status)
	}
	none3256(t, name)
}

// A folder the caller cannot read is refused by name, the site's own and an
// environment's alike, and no site is made. Files a publish would refuse are refused too.
func TestIssue3256_AFolderTheCallerCannotReadRefusesTheCopy(t *testing.T) {
	f := newFair3256(t)
	f.s.share(t, keyOwner2604, map[string]any{"email": emailPeer2604, "level": "manage"})
	name := "no3256-" + unique1579()
	res, text, err := connectAs(t, keyPeer2604).callRaw("manage_site", map[string]any{"command": "create", "name": name, "copy_of": f.s.name})
	if err != nil || !res.IsError || !strings.Contains(text, f.news.folder) || !strings.Contains(text, "/content/") {
		t.Errorf("a folder the caller cannot read: %v %s", err, text)
	}
	status, got := f.s.rest(t, keyPeer2604, http.MethodPost, "/copies", map[string]any{"name": name})
	if status != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(got["_raw"]), f.news.folder) {
		t.Errorf("the portal's route: %d %v", status, got["_raw"])
	}
	none3256(t, name)

	// Only prod's own folder is out of reach: the site's are the peer's too.
	theirs := newSite2604(t, keyPeer2604, "acc3256p-")
	theirs.publish(t, keyPeer2604, "peer's")
	mine := newLibrary2591(t, keyPeer2604)
	mine.upload(t, keyPeer2604, "", "a.txt", "text/plain", []byte("a"))
	connectAs(t, keyPeer2604).call("manage_site", map[string]any{"command": "update", "site": theirs.name, "media": []map[string]any{mine.mount("/files/")}})
	theirs.share(t, keyPeer2604, map[string]any{"email": "asset.owner@example.com", "level": "manage"})
	secret := newLibrary2591(t, keyOwner2604)
	secret.folder += "-secret"
	secret.upload(t, keyOwner2604, "", "b.txt", "text/plain", []byte("b"))
	theirs.setEnv(t, keyOwner2604, "prod", map[string]any{"media": []map[string]any{secret.mount("/files/")}})
	refused2893(t, keyPeer2604, map[string]any{"command": "create", "name": name, "copy_of": theirs.name, "from": "dev"}, secret.folder)
	none3256(t, name)

	refused2893(t, keyOwner2604, map[string]any{"command": "create", "name": name, "copy_of": f.s.name, "files": []map[string]any{
		{"path": "about.html", "content": "---\n---\n{% nothing like this %}"},
	}}, "about.html")
	none3256(t, name)
}

// In the portal, a person sees what a copy takes and what it leaves before
// they make it, and the answer names what the original has that the copy does
// not.
func TestIssue3256_ThePortalPlansAndMakesACopy(t *testing.T) {
	f := newFair3256(t)
	status, plan := f.s.rest(t, keyOwner2604, http.MethodGet, "/copies/plan", nil)
	want2559(t, "what a copy takes", status, http.StatusOK, plan)
	froms := asList(plan["from"])
	names := []string{}
	for _, e := range froms {
		names = append(names, fmt.Sprintf("%v %v", e["environment"], e["release"]))
	}
	_, first := f.s.rest(t, keyOwner2604, http.MethodGet, "/releases/1", nil)
	if !slices.Equal(names, []string{"prod 1", "dev 2"}) || asInt(froms[0]["files"]) == 0 || asInt(froms[0]["files"]) != asInt(first["file_count"]) {
		t.Errorf("what it can be copied from: %s", asJSON(plan))
	}
	name := "copy3256-" + unique1579()
	t.Cleanup(func() { _, _ = rest2559(t, keyAdmin2604, http.MethodDelete, portal2559+"/"+name, nil) })
	status, made := f.s.rest(t, keyOwner2604, http.MethodPost, "/copies", map[string]any{"name": name, "description": "Spring", "from": "prod"})
	want2559(t, "making the copy", status, http.StatusCreated, made)
	if made["name"] != name || asInt(made["release"]) != 1 || !strings.Contains(asJSON(made["not_copied"]), publicHost2619(f.s, "prod")) {
		t.Errorf("the copy: %v", made["_raw"])
	}
	var kinds []string
	raw, _ := json.Marshal(made["not_copied"])
	var left []struct {
		What  string   `json:"what"`
		Names []string `json:"names"`
	}
	if err := json.Unmarshal(raw, &left); err != nil {
		t.Fatal(err)
	}
	for _, l := range left {
		kinds = append(kinds, l.What)
	}
	if !slices.Contains(kinds, "domains") || !slices.Contains(kinds, "access") {
		t.Errorf("what was not copied: %s", raw)
	}
	if status, _ := f.s.rest(t, keyOwner2604, http.MethodPost, "/copies", map[string]any{"name": name}); status != http.StatusConflict {
		t.Errorf("a name in use: %d", status)
	}
}
