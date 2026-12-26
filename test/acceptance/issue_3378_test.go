//go:build integration

package acceptance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3378: the Sites list finds a website by what it is, says
// what needs attention, and tells nobody of a site they cannot open.
//
// Wire forms: GET /api/v1/portal/sites/list takes q, sort, group, page and
// f.<field> as strings in its query; POST /api/v1/portal/sites/check-name takes
// a JSON object whose name is a string. manage_site takes command, site, query,
// environment, from and to as strings, files and paths as lists.

const nobodys3378 = "no-such-site-3378"

// site3378 is a site of the owner whose dev serves release 1.
func site3378(t *testing.T, prefix string, files map[string]string) *site2604 {
	t.Helper()
	s := newSite2604(t, keyOwner2604, prefix)
	s.put3378(t, "First", files)
	return s
}

// put3378 publishes files to dev as an agent does.
func (s *site2604) put3378(t *testing.T, note string, files map[string]string) {
	t.Helper()
	connectAs(t, s.key).call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": note, "files": files2893(files)})
}

// ok3378 is the answer of a route of the site that must accept the request.
func (s *site2604) ok3378(t *testing.T, key, method, rest string, body any) map[string]any {
	t.Helper()
	status, got := s.rest(t, key, method, rest, body)
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		t.Fatalf("%s %s: %d %v", method, rest, status, got["_raw"])
	}
	return got
}

// no3378 asserts that a route refuses with status, and returns its sentence.
func (s *site2604) no3378(t *testing.T, key string, want int, method, rest string, body any) string {
	t.Helper()
	status, got := s.rest(t, key, method, rest, body)
	if status != want {
		t.Errorf("%s %s: %d, want %d: %v", method, rest, status, want, got["_raw"])
	}
	return asString(got["detail"])
}

// hidden3378 asserts that somebody the site is not shared with is answered as
// for a site that is not there, on every route named.
func (s *site2604) hidden3378(t *testing.T, routes ...string) {
	t.Helper()
	gone := &site2604{name: nobodys3378, key: s.key}
	for _, rest := range routes {
		status, there := s.rest(t, keyPeer2604, http.MethodGet, rest, nil)
		none, absent := gone.rest(t, keyPeer2604, http.MethodGet, rest, nil)
		if status != http.StatusNotFound || none != status || asString(there["detail"]) != asString(absent["detail"]) {
			t.Errorf("%s: %d %v, and for no site %d %v", rest, status, there["_raw"], none, absent["_raw"])
		}
	}
}

// based3378 changes something from the version the caller read.
func (s *site2604) based3378(t *testing.T, key, method, rest, version string, body any) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, baseURL()+s.path(rest), bytes.NewReader(raw)) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-API-Key", key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-Match", `"`+version+`"`)
	res, err := http.DefaultClient.Do(req) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	said, _ := io.ReadAll(res.Body)
	out := map[string]any{}
	_ = json.Unmarshal(said, &out)
	out["_raw"] = string(said)
	return res.StatusCode, out
}

// job3378 starts long work and follows it to its end.
func (s *site2604) job3378(t *testing.T, key, rest string, body any) map[string]any {
	t.Helper()
	status, job := s.rest(t, key, http.MethodPost, rest, body)
	want2559(t, "starting "+rest, status, http.StatusAccepted, job)
	if asInt(job["steps"]) == 0 || asString(job["phase"]) == "" {
		t.Errorf("%s does not say at which step it is: %v", rest, job["_raw"])
	}
	return s.follow3378(t, key, asString(job["id"]))
}

func (s *site2604) follow3378(t *testing.T, key, id string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for {
		got := s.ok3378(t, key, http.MethodGet, "/jobs/"+id, nil)
		if got["status"] != "running" {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("the work did not end: %v", got["_raw"])
		}
		time.Sleep(pollGap2518)
	}
}

// undo3378 takes a change back, and answers how that went.
func undo3378(t *testing.T, key string, out map[string]any) int {
	t.Helper()
	id := asString(asMap(out["undo"])["id"])
	if id == "" {
		t.Fatalf("no way back was given: %v", out["_raw"])
	}
	status, _ := rest2559(t, key, http.MethodPost, "/api/v1/portal/undo/"+id, nil)
	return status
}

// undone3378 is undo3378 for a change that must come back.
func undone3378(t *testing.T, key string, out map[string]any) {
	t.Helper()
	if status := undo3378(t, key, out); status >= http.StatusMultipleChoices {
		t.Fatalf("undo: %d", status)
	}
}

// find3378 is the row of list whose field is value, nil for none.
func find3378(list []map[string]any, field, value string) map[string]any {
	for _, row := range list {
		if asString(row[field]) == value {
			return row
		}
	}
	return nil
}

func listed3378(t *testing.T, key, name, query string) map[string]any {
	t.Helper()
	status, got := rest2559(t, key, http.MethodGet, portal2559+"/list?q="+url.QueryEscape(name)+query, nil)
	want2559(t, "listing the sites", status, http.StatusOK, got)
	return got
}

func TestIssue3378_TheListSaysWhatASiteIsAndWhatNeedsAttention(t *testing.T) {
	s := site3378(t, "acc3378-", map[string]string{"index.html": "<h1>One</h1>"})
	row := find3378(asList(listed3378(t, s.key, s.name, "&sort=name")["items"]), "name", s.name)
	if row == nil {
		t.Fatal("the site is not in its owner's list")
	}
	notes := asList(row["status"])
	if row["manage"] != true || row["own"] != true || len(notes) == 0 || notes[0]["kind"] != "not_live" || notes[0]["environment"] != "prod" {
		t.Errorf("a site published to dev alone: %v", row)
	}
	if dev := find3378(asList(row["environments"]), "name", "dev"); asInt(dev["release"]) != 1 {
		t.Errorf("dev: %v", dev)
	}
	s.promote(t, "dev", "prod")
	row = find3378(asList(listed3378(t, s.key, s.name, "")["items"]), "name", s.name)
	if find3378(asList(row["status"]), "kind", "not_live") != nil {
		t.Errorf("a site that is live is said not to be: %v", row["status"])
	}
}

func TestIssue3378_NobodyIsToldOfASiteTheyCannotOpen(t *testing.T) {
	s := site3378(t, "acc3378-", map[string]string{"index.html": "<h1>One</h1>"})
	got := listed3378(t, keyPeer2604, s.name, "&f.owner=asset.owner@example.com")
	if asInt(got["total"]) != 0 || strings.Contains(asString(got["_raw"]), s.name) {
		t.Errorf("the list tells of it: %v", got["_raw"])
	}
	for _, f := range asList(asMap(got["filters"])["owner"]) {
		if asInt(f["count"]) != 0 {
			t.Errorf("a number beside a filter tells of it: %v", f)
		}
	}
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"prod"}})
	row := find3378(asList(listed3378(t, keyPeer2604, s.name, "")["items"]), "name", s.name)
	if row == nil || row["manage"] != false || len(asList(row["environments"])) != 1 {
		t.Errorf("somebody who views prod: %v", row)
	}
}

// TestIssue3378_ASiteTellsEachPersonWhatTheyCanOpen: of a site somebody can
// open nothing of, reading it answers its name and its owner, no list or count
// holds it, and everything else about it answers as for a site that is not
// there, through the portal, manage_site and a script they run. A viewer of one
// environment reads of that one, and the owner of all.
func TestIssue3378_ASiteTellsEachPersonWhatTheyCanOpen(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3378w-")
	s.setEnv(t, s.key, "quiet3378", map[string]any{})
	s.put3378(t, "First", map[string]string{"index.html": "<h1>One</h1>", "plans3378.html": "<p>x</p>"})
	peer, owner := connectAs(t, keyPeer2604), connectAs(t, keyOwner2604)
	secrets := []string{"quiet3378", "plans3378", "First", s.host("dev")}
	keeps := func(what, text string, secrets ...string) {
		t.Helper()
		for _, secret := range secrets {
			if strings.Contains(text, secret) {
				t.Errorf("%s names %s: %s", what, secret, text)
			}
		}
	}
	tool := func(site string, args map[string]any) string {
		t.Helper()
		send := map[string]any{"site": site}
		maps.Copy(send, args)
		_, text, err := peer.callRaw("manage_site", send)
		if err != nil {
			t.Fatal(err)
		}
		// Some refusals of a session end in the same advice (#2885), whatever they are about.
		text, _, _ = strings.Cut(text, " "+issue2885Refusal)
		return text
	}

	one := s.ok3378(t, keyPeer2604, http.MethodGet, "", nil)
	if one["name"] != s.name || one["owner_email"] != "asset.owner@example.com" || len(asList(one["environments"])) != 0 {
		t.Errorf("reading it: %v", one["_raw"])
	}
	keeps("reading it", asString(one["_raw"]), secrets...)
	got := tool(s.name, map[string]any{"command": "get"})
	if !strings.Contains(got, "asset.owner@example.com") || !strings.Contains(got, "Ask its owner") {
		t.Errorf("manage_site get does not say whom to ask: %s", got)
	}
	keeps("manage_site get", got, secrets...)

	s.hidden3378(t, "/releases", "/releases/1", "/releases?find=First", "/releases/list", "/releases/1/facts", "/deployments", "/history/list", "/jobs", "/traffic",
		"/facts", "/compare?from=1&to=1", "/compare-pages?from=1&to=1", "/file?path=index.html", "/files", "/files/folder", "/folders", "/pages", "/access", "/access/list",
		"/branches", "/captures", "/domains/list", "/dns-instructions?hostname=a.example.test", "/requests", "/typechecks")
	for _, args := range []map[string]any{
		{"command": "releases"},
		{"command": "deployments"},
		{"command": "compare", "from": "1", "to": "1"},
		{"command": "publish", "files": files2893(map[string]string{"index.html": "x"})},
		{"command": "promote", "from": "dev", "to": "prod"},
		{"command": "rollback", "environment": "dev"},
		{"command": "check_paths", "paths": []string{"/"}},
		{"command": "build_report"},
		{"command": "grant", "email": emailPeer2604, "level": "view"},
		{"command": "update", "description": "x"},
		{"command": "delete"},
	} {
		there, none := tool(s.name, args), tool(nobodys3378, args)
		if !strings.Contains(there, "no such site, or it is not shared with you") || strings.ReplaceAll(there, s.name, nobodys3378) != none {
			t.Errorf("manage_site %v tells a hidden site from none:\n%s\n%s", args["command"], there, none)
		}
	}
	listed := func(key, query string) int {
		t.Helper()
		status, got := rest2559(t, key, http.MethodGet, portal2559+"?q="+url.QueryEscape(query), nil)
		want2559(t, "listing sites", status, http.StatusOK, got)
		return asInt(got["total"])
	}
	inTool := func(c *client) int {
		t.Helper()
		return asInt(c.call("manage_site", map[string]any{"command": "list", "query": s.name})["total"])
	}
	if a, b := listed(keyPeer2604, s.name), inTool(peer); a != 0 || b != 0 {
		t.Errorf("lists count a site somebody can open nothing of: %d and %d", a, b)
	}
	keeps("manage_site domains", asJSON(peer.call("manage_site", map[string]any{"command": "domains"})), s.name)

	name := "acc-3378-" + unique1579()
	peer.saveScript(map[string]any{"command": "create", "name": name, "description": "Acceptance #3378.", "source": fmt.Sprintf(`
def main():
    """Reads a site as the person it runs for."""
    out = platform.call("manage_site", {"command": "list", "query": %q})
    one = platform.call("manage_site", {"command": "get", "site": %q})
    return {"total": out["total"], "site": one}
`, s.name, s.name)}, nil)
	t.Cleanup(func() { _, _, _ = peer.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	ran := func() map[string]any {
		t.Helper()
		return asMap(runScript1551(t, peer, name, map[string]any{})["result"])
	}
	if out := ran(); asInt(out["total"]) != 0 || !strings.Contains(asJSON(out), "Ask its owner") {
		t.Errorf("a script they run reads %v", out)
	} else {
		keeps("a script they run", asJSON(out), secrets...)
	}

	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"prod"}})
	for what, text := range map[string]string{
		"the site": asString(s.ok3378(t, keyPeer2604, http.MethodGet, "", nil)["_raw"]), "its releases": asString(s.ok3378(t, keyPeer2604, http.MethodGet, "/releases", nil)["_raw"]),
		"a release": asString(s.ok3378(t, keyPeer2604, http.MethodGet, "/releases/1", nil)["_raw"]), "manage_site get": tool(s.name, map[string]any{"command": "get"}),
		"manage_site releases": tool(s.name, map[string]any{"command": "releases"}), "a script": asJSON(ran()),
	} {
		keeps(what+", for a viewer of prod,", text, "quiet3378", "plans3378")
	}
	if a, b, c := listed(keyPeer2604, s.name), inTool(peer), asInt(ran()["total"]); a != 1 || b != 1 || c != 1 {
		t.Errorf("lists leave out a site shared with somebody: %d, %d and %d", a, b, c)
	}
	s.no3378(t, keyPeer2604, http.StatusForbidden, http.MethodGet, "/compare?from=1&to=1", nil)

	for what, text := range map[string]string{
		"the site": asString(s.ok3378(t, s.key, http.MethodGet, "", nil)["_raw"]), "manage_site get": asJSON(owner.call("manage_site", map[string]any{"command": "get", "site": s.name})),
	} {
		if !strings.Contains(text, "quiet3378") {
			t.Errorf("%s, for its owner, leaves out an environment: %s", what, text)
		}
	}
	if files := asList(s.ok3378(t, s.key, http.MethodGet, "/releases/1", nil)["files"]); len(files) != 2 {
		t.Errorf("a release has %d files for its owner", len(files))
	}
}

func TestIssue3378_ANameIsCheckedBeforeTheSiteIsMade(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3378-")
	for name, free := range map[string]bool{s.name: false, "acc3378-free-" + unique1579(): true} {
		status, got := rest2559(t, keyPeer2604, http.MethodPost, portal2559+"/check-name", map[string]any{"name": name})
		want2559(t, "checking a name", status, http.StatusOK, got)
		if free != (asString(got["refusal"]) == "") {
			t.Errorf("%s: %v", name, got["_raw"])
		}
	}
	if status, got := rest2559(t, s.key, http.MethodGet, portal2559+"/list?sort=secret", nil); status != http.StatusBadRequest {
		t.Errorf("an order the list does not have: %d %v", status, got["_raw"])
	}
}
