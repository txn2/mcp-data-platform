//go:build integration

package acceptance

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2893: a branch is a separate site started from another
// site's files. It is worked on while the original goes on being published to,
// compared with the original as it is now, and released into the original's
// dev as one release, which goes on to people through the original's own
// environments. A branch that was released or closed takes nothing more.
//
// Wire forms: manage_site takes command, site, name, description, branch_of,
// from (prod, dev and empty), note, to and environment as strings, release and
// base as JSON numbers and files as a list of {path, content} objects, and
// manage_asset patch takes asset_id as a string and edits as a list of {find,
// replace} objects, all literal tools/call params. No parameter this change adds admits a second
// form. The portal's routes take JSON objects: POST .../branches {name,
// description, from}, POST .../branch/redirects {redirects: [{page, to}]},
// PUT .../branch/left-gone {page, left_gone}, POST .../branch/release
// {release, note} with release a number, 0 and left out; POST
// .../branch/close takes no body.

// files2893 is a site's tree as publish takes it.
func files2893(files map[string]string) []map[string]any {
	out := make([]map[string]any, 0, len(files))
	for path, content := range files {
		out = append(out, map[string]any{"path": path, "content": content})
	}
	return out
}

// v1Files2893 is the original's first release: five pages, a style and a
// redirect.
func v1Files2893() map[string]string {
	return map[string]string{
		"index.html":          "<h1>one</h1>",
		"about.html":          "<h1>About</h1><p>original about</p>",
		"team/index.html":     "<h1>Team</h1>",
		"pricing/index.html":  "<h1>Pricing</h1>",
		"pricing/plans.html":  "<h1>Plans</h1>",
		"css/site.css":        "body { color: black }",
		"_redirects":          "/old /about.html 301\n",
		"downloads/guide.txt": "the original guide",
	}
}

// original2893 is a site of the owner's key whose dev and prod serve release 1,
// open to anyone at the domain returned.
func original2893(t *testing.T) (s *site2604, domain string) {
	t.Helper()
	s = newSite2604(t, keyOwner2604, "acc2893-")
	connectAs(t, s.key).call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "one", "files": files2893(v1Files2893())})
	s.promote(t, "dev", "prod")
	return s, s.publicDomain(t, "prod")
}

// start2893 starts a branch of s as key's agent and removes it at the end.
func start2893(t *testing.T, s *site2604, key, from string) (*site2604, map[string]any) {
	t.Helper()
	b := &site2604{name: "br2893-" + unique1579(), key: key}
	args := map[string]any{"command": "create", "name": b.name, "description": "Redesign", "branch_of": s.name}
	if from != "" {
		args["from"] = from
	}
	made := connectAs(t, key).call("manage_site", args)
	t.Cleanup(func() { _, _ = rest2559(t, keyAdmin2604, http.MethodDelete, portal2559+"/"+b.name, nil) })
	return b, made
}

// branchOf2893 is what the portal says b is a branch of, nil for nothing.
func branchOf2893(t *testing.T, b *site2604) map[string]any {
	t.Helper()
	status, got := b.rest(t, keyAdmin2604, http.MethodGet, "", nil)
	want2559(t, "reading "+b.name, status, http.StatusOK, got)
	branch, _ := got["branch"].(map[string]any)
	return branch
}

// refused2893 is the sentence a refused manage_site call answers.
func refused2893(t *testing.T, key string, args map[string]any, want string) {
	t.Helper()
	res, text, err := connectAs(t, key).callRaw("manage_site", args)
	if err != nil || !res.IsError || !strings.Contains(text, want) {
		t.Errorf("%v %v: want a refusal holding %q, got err=%v %s", args["command"], args["site"], want, err, text)
	}
}

// audited2893 waits for the audit row of command that names both sites.
func audited2893(t *testing.T, command string, s, b *site2604, source string) {
	t.Helper()
	issue1904Await(t, command+"'s audit row naming both sites", func() bool {
		return issue1904Count(t, devDB(t), `SELECT count(*) FROM audit_logs WHERE tool_name = 'manage_site' AND success
			AND parameters->>'command' = $1 AND parameters::text LIKE '%'||$2||'%' AND parameters::text LIKE '%'||$3||'%' AND source = $4`,
			command, s.name, b.name, source) > 0
	})
}

// change2893 is the row of a check about one file.
func change2893(t *testing.T, check map[string]any, path string) map[string]any {
	t.Helper()
	for _, c := range asList(check["changes"]) {
		if c["path"] == path {
			return c
		}
	}
	t.Fatalf("branch_check lists no change of %s: %v", path, check["changes"])
	return nil
}

// missing2893 is the pages a check says the branch lacks, and the redirect
// suggested for each.
func missing2893(check map[string]any) map[string]string {
	out := map[string]string{}
	for _, m := range asList(check["missing_pages"]) {
		page, _ := m["page"].(string)
		out[page], _ = m["redirect_to"].(string)
	}
	return out
}

// Criterion 1: a branch started from prod has one release serving the files
// the original's prod serves, its page names the original and the release it
// started from, and the original's page and manage_site get list it.
func TestIssue2893_ABranchStartsFromWhatPeopleSee(t *testing.T) {
	s, domain := original2893(t)
	c := connectAs(t, s.key)
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "note": "not promoted", "files": files2893(map[string]string{"index.html": "<h1>dev only</h1>"})})

	b, made := start2893(t, s, s.key, "prod")
	if asInt(made["release"]) != 1 || made["owner_email"] == nil {
		t.Fatalf("starting a branch: %v", made)
	}
	cookie := signIn2604(t, b.host("dev"), emailAdminKC2604, passAdminKC2604)
	for _, path := range []string{"/", "/about.html", "/team/", "/css/site.css", "/downloads/guide.txt"} {
		theirs := onHost(t, domain, http.MethodGet, path, nil, "")
		ours := pollUntil2518(t, func() (pageResponse, bool) {
			r := onHost(t, b.host("dev"), http.MethodGet, path, withCookie2559(cookie), "")
			return r, r.status == http.StatusOK
		})
		if theirs.status != http.StatusOK || ours.body != theirs.body {
			t.Errorf("%s: the branch serves %d %q, the original's prod %d %q", path, ours.status, ours.body, theirs.status, theirs.body)
		}
	}
	if r := onHost(t, b.host("dev"), http.MethodGet, "/old", withCookie2559(cookie), ""); r.status != http.StatusMovedPermanently {
		t.Errorf("the original's redirect does not answer on the branch: %d", r.status)
	}

	branch := branchOf2893(t, b)
	if branch["original"] != s.name || branch["started_from"] != "prod" || asInt(branch["start_release"]) != 1 || branch["status"] != "open" {
		t.Errorf("the branch's page does not name its original and starting release: %v", branch)
	}
	status, list := s.rest(t, s.key, http.MethodGet, "/branches", nil)
	want2559(t, "listing the branches", status, http.StatusOK, list)
	rows := asList(list["branches"])
	if len(rows) != 1 || rows[0]["name"] != b.name || rows[0]["description"] != "Redesign" || asInt(rows[0]["releases"]) != 0 {
		t.Errorf("the original's page lists %v", list["_raw"])
	}
	if got := asJSON(c.call("manage_site", map[string]any{"command": "get", "site": s.name})["branches"]); !strings.Contains(got, b.name) {
		t.Errorf("manage_site get does not list the branch: %s", got)
	}
	audited2893(t, "create", s, b, "mcp")
}

// A branch started from dev holds dev's files, an empty one none, and from
// left out is prod.
func TestIssue2893_FromDevAndFromNothing(t *testing.T) {
	s, _ := original2893(t)
	c := connectAs(t, s.key)
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "files": files2893(map[string]string{"index.html": "<h1>two</h1>"})})

	dev, _ := start2893(t, s, s.key, "dev")
	served2518For(t, dev, "dev", "two")
	if got := branchOf2893(t, dev); asInt(got["start_release"]) != 2 {
		t.Errorf("from dev: %v", got)
	}
	prod, _ := start2893(t, s, s.key, "")
	served2518For(t, prod, "dev", "one")
	empty, made := start2893(t, s, s.key, "empty")
	if asInt(made["release"]) != 0 || empty.release2617(t, "dev") != 0 {
		t.Errorf("an empty branch has a release: %v", made)
	}
	refused2893(t, s.key, map[string]any{"command": "create", "name": "br2893-x" + unique1579(), "branch_of": s.name, "from": "stage"}, "a branch starts from prod, dev or empty")
	refused2893(t, s.key, map[string]any{"command": "create", "name": "br2893-y" + unique1579(), "branch_of": dev.name}, "a branch cannot be branched")
}

// Criterion 2 and the threat model: someone who can only view the original is
// refused a branch of it in the portal and through manage_site, and neither
// leaves a site behind; nobody the original is shared with opens the branch.
func TestIssue2893_ViewingIsNotEnoughAndGrantsAreNotCopied(t *testing.T) {
	s, _ := original2893(t)
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view"})
	name := "br2893-no-" + unique1579()
	refused2893(t, keyPeer2604, map[string]any{"command": "create", "name": name, "branch_of": s.name}, "needs manage access")
	status, got := s.rest(t, keyPeer2604, http.MethodPost, "/branches", map[string]any{"name": name, "description": "", "from": "prod"})
	if raw, _ := got["_raw"].(string); status != http.StatusForbidden || !strings.Contains(raw, "needs manage access") {
		t.Errorf("the portal answered %d %v", status, got["_raw"])
	}
	if status, got := rest2559(t, keyAdmin2604, http.MethodGet, portal2559+"/"+name, nil); status != http.StatusNotFound {
		t.Errorf("a refused branch left a site: %d %v", status, got["_raw"])
	}

	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "manage"})
	b, _ := start2893(t, s, s.key, "prod")
	refused2893(t, keyPeer2604, map[string]any{"command": "branch_check", "site": b.name}, "")
	status, access := b.rest(t, s.key, http.MethodGet, "/access", nil)
	want2559(t, "reading the branch's access", status, http.StatusOK, access)
	if grants := asList(access["grants"]); len(grants) != 0 {
		t.Errorf("the original's grants were copied: %v", grants)
	}
}

// Criterion 3: after the original publishes and promotes a change of
// about.html, the check lists it as changed there, and as changed in both once
// the branch changed it too. A change not promoted is named, not compared.
func TestIssue2893_TheCheckComparesWithTheOriginalAsItIs(t *testing.T) {
	s, _ := original2893(t)
	b, _ := start2893(t, s, s.key, "prod")
	c := connectAs(t, s.key)
	check := func() map[string]any {
		t.Helper()
		return c.call("manage_site", map[string]any{"command": "branch_check", "site": b.name})
	}
	if got := check(); len(asList(got["changes"])) != 0 || len(asList(got["missing_pages"])) != 0 {
		t.Errorf("a new branch differs from its original: %v", got)
	}

	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "files": files2893(map[string]string{
		"about.html": "<h1>About</h1><p>changed there</p>", "press/index.html": "<h1>Press</h1>",
	})})
	if got := check(); len(asList(got["changes"])) != 0 || asInt(got["dev_release"]) != 2 {
		t.Errorf("a change nobody promoted is compared, or not named: %v", got)
	}
	s.promote(t, "dev", "prod")
	got := check()
	if row := change2893(t, got, "about.html"); row["there"] != "changed" || row["here"] != "unchanged" {
		t.Errorf("about.html after the original changed it: %v", row)
	}
	if row := change2893(t, got, "press/index.html"); row["there"] != "added" || row["here"] != "missing" {
		t.Errorf("press/index.html: %v", row)
	}
	if asInt(got["start_release"]) != 1 || asInt(got["original_release"]) != 2 {
		t.Errorf("the releases compared: %v", got)
	}

	c.call("manage_site", map[string]any{"command": "publish", "site": b.name, "base": 1, "files": files2893(map[string]string{"about.html": "<h1>About</h1><p>changed here</p>"})})
	if row := change2893(t, check(), "about.html"); row["there"] != "changed" || row["here"] != "changed" {
		t.Errorf("about.html changed in both: %v", row)
	}
	status, portal := b.rest(t, s.key, http.MethodGet, "/branch/check", nil)
	want2559(t, "the portal's check", status, http.StatusOK, portal)
	if row := change2893(t, portal, "about.html"); row["here"] != "changed" {
		t.Errorf("the portal's Changes list: %v", row)
	}
	refused2893(t, s.key, map[string]any{"command": "branch_check", "site": s.name}, "is not a branch")
}

// Criterion 4: a page the original serves and the branch does not is listed
// with a redirect suggested; adding the redirects publishes a release of the
// branch whose _redirects holds them, and the list empties. A page left gone
// stays listed as such.
func TestIssue2893_MissingPagesAreRedirected(t *testing.T) {
	s, _ := original2893(t)
	b, _ := start2893(t, s, s.key, "prod")
	c := connectAs(t, s.key)
	files := v1Files2893()
	delete(files, "team/index.html")
	delete(files, "pricing/plans.html")
	files["about/team/index.html"] = "<h1>Our team</h1>"
	c.call("manage_site", map[string]any{"command": "publish", "site": b.name, "files": files2893(files)})

	missing := missing2893(c.call("manage_site", map[string]any{"command": "branch_check", "site": b.name}))
	if len(missing) != 2 || missing["/team/"] != "/about/team/" || missing["/pricing/plans.html"] != "/pricing/" {
		t.Fatalf("the missing pages and their redirects: %v", missing)
	}

	status, got := b.rest(t, s.key, http.MethodPost, "/branch/redirects", map[string]any{"redirects": []map[string]any{{"page": "/team/", "to": "javascript:alert(1)"}}})
	if status == http.StatusOK {
		t.Errorf("a redirect to a script was published: %v", got["_raw"])
	}
	status, got = b.rest(t, s.key, http.MethodPut, "/branch/left-gone", map[string]any{"page": "/pricing/plans.html", "left_gone": true})
	want2559(t, "leaving a page gone", status, http.StatusNoContent, got)
	status, got = b.rest(t, s.key, http.MethodPost, "/branch/redirects", map[string]any{"redirects": []map[string]any{{"page": "/team/", "to": "/about/team/"}}})
	want2559(t, "adding the redirects", status, http.StatusOK, got)
	if release := b.release2617(t, "dev"); release != 3 {
		t.Errorf("the redirects are release %d of the branch, want 3", release)
	}
	if body, _ := read2590(t, b, s.key, "_redirects"); !strings.Contains(body, "/team/ /about/team/ 301") || !strings.Contains(body, "/old /about.html 301") {
		t.Errorf("the branch's _redirects: %q", body)
	}
	left := asList(c.call("manage_site", map[string]any{"command": "branch_check", "site": b.name})["missing_pages"])
	if len(left) != 1 || left[0]["page"] != "/pricing/plans.html" || left[0]["left_gone"] != true {
		t.Errorf("after adding the redirects and leaving one page gone: %v", left)
	}
	status, got = b.rest(t, s.key, http.MethodPost, "/branch/redirects", map[string]any{"redirects": []map[string]any{{"page": "/pricing/plans.html", "to": "/pricing/"}}})
	want2559(t, "adding the last redirect", status, http.StatusOK, got)
	if left := missing2893(c.call("manage_site", map[string]any{"command": "branch_check", "site": b.name})); len(left) != 0 {
		t.Errorf("with every page redirected, still missing: %v", left)
	}
}

// Criteria 5, 6 and 7: releasing a branch makes one release of the original
// with the branch's files and redirects, in its dev alone; prod, the domains
// and the grants are as they were; the agent's promotion waits on a person;
// and rolling back after it serves the original's previous release.
func TestIssue2893_ReleasingLandsInTheOriginalsDev(t *testing.T) {
	s, domain := original2893(t)
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view"})
	b, _ := start2893(t, s, s.key, "prod")
	c := connectAs(t, s.key)
	c.call("manage_site", map[string]any{"command": "publish", "site": b.name, "base": 1, "files": files2893(map[string]string{
		"index.html": "<h1>redesign</h1>", "_redirects": "/old /about.html 301\n/team/ /about.html 301\n",
	})})
	_, accessBefore := s.rest(t, s.key, http.MethodGet, "/access", nil)
	_, siteBefore := s.rest(t, s.key, http.MethodGet, "", nil)

	done := c.call("manage_site", map[string]any{"command": "release_branch", "site": b.name, "release": 2, "note": "The redesign"})
	if done["status"] != "released" || asInt(done["release"]) != 2 || done["environment"] != "dev" || done["original"] != s.name || asInt(done["branch_release"]) != 2 {
		t.Fatalf("release_branch: %v", done)
	}
	served2518For(t, s, "dev", "redesign")
	if body, _ := read2590(t, s, s.key, "_redirects"); !strings.Contains(body, "/team/ /about.html 301") {
		t.Errorf("the original's dev lacks the branch's redirects: %q", body)
	}
	status, rel := s.rest(t, s.key, http.MethodGet, "/releases/2", nil)
	want2559(t, "reading the original's release", status, http.StatusOK, rel)
	note, _ := rel["note"].(string)
	if !strings.Contains(note, "The redesign") || !strings.Contains(note, b.name) || !strings.Contains(note, "release 2") {
		t.Errorf("the release's note does not name the branch and its release: %q", note)
	}

	if got := s.release2617(t, "prod"); got != 1 {
		t.Errorf("prod moved to release %d when the branch was released", got)
	}
	if r := onHost(t, domain, http.MethodGet, "/", nil, ""); !strings.Contains(r.body, "<h1>one</h1>") {
		t.Errorf("people see %q before anyone promoted", r.body)
	}
	_, accessAfter := s.rest(t, s.key, http.MethodGet, "/access", nil)
	_, siteAfter := s.rest(t, s.key, http.MethodGet, "", nil)
	if before, after := asJSON(accessBefore["grants"]), asJSON(accessAfter["grants"]); before != after || !strings.Contains(after, emailPeer2604) {
		t.Errorf("the grants changed: %s then %s", before, after)
	}
	for _, field := range []string{"name", "domains", "owner_email", "main_environment", "addresses"} {
		if before, after := asJSON(siteBefore[field]), asJSON(siteAfter[field]); before != after {
			t.Errorf("%s changed: %s then %s", field, before, after)
		}
	}
	audited2893(t, "release_branch", s, b, "mcp")

	promote := map[string]any{"command": "promote", "site": s.name, "from": "dev", "to": "prod"}
	refused2893(t, s.key, promote, "APPROVAL_REQUIRED")
	if got := s.release2617(t, "prod"); got != 1 {
		t.Errorf("the agent moved prod to release %d", got)
	}
	s.promote(t, "dev", "prod")
	pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, domain, http.MethodGet, "/", nil, "")
		return r, strings.Contains(r.body, "<h1>redesign</h1>")
	})
	status, got := s.rest(t, s.key, http.MethodPost, "/rollback", map[string]any{"environment": "prod"})
	want2559(t, "rolling back", status, http.StatusOK, got)
	pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, domain, http.MethodGet, "/", nil, "")
		return r, strings.Contains(r.body, "<h1>one</h1>")
	})
}

// An application keeps the original as its part through a release, and the
// branch is no part of it.
func TestIssue2893_TheApplicationKeepsItsSite(t *testing.T) {
	_, app, s := cmsSite3023(t)
	b, _ := start2893(t, s, keyAdmin2604, "prod")
	connectAs(t, keyAdmin2604).call("manage_site", map[string]any{"command": "release_branch", "site": b.name})
	for site, want := range map[*site2604]int{s: 1, b: 0} {
		status, view := site.rest(t, keyAdmin2604, http.MethodGet, "", nil)
		want2559(t, "reading "+site.name, status, http.StatusOK, view)
		apps := asList(view["applications"])
		if len(apps) != want || (want == 1 && apps[0]["name"] != app) {
			t.Errorf("%s is part of %v, want %d", site.name, apps, want)
		}
	}
}

// The threat model: someone who manages only the branch cannot release it into
// the original, through manage_site or the portal.
func TestIssue2893_ManagingOnlyTheBranchReleasesNothing(t *testing.T) {
	s, _ := original2893(t)
	b, _ := start2893(t, s, s.key, "prod")
	b.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "manage"})
	refused2893(t, keyPeer2604, map[string]any{"command": "release_branch", "site": b.name}, "needs manage access")
	status, got := b.rest(t, keyPeer2604, http.MethodPost, "/branch/release", map[string]any{"note": ""})
	if status != http.StatusForbidden {
		t.Errorf("the portal answered %d %v", status, got["_raw"])
	}
	if got := s.release2617(t, "dev"); got != 1 {
		t.Errorf("the original's dev moved to release %d", got)
	}
	if got := branchOf2893(t, b)["status"]; got != "open" {
		t.Errorf("a refused release left the branch %v", got)
	}
}

// Criteria 8 and 9, released: the branch says which release it became, refuses
// every later change, and the original's history names it.
func TestIssue2893_AReleasedBranchIsReadOnly(t *testing.T) {
	s, _ := original2893(t)
	b, _ := start2893(t, s, s.key, "prod")
	status, got := b.rest(t, s.key, http.MethodPost, "/branch/release", map[string]any{"release": 0, "note": ""})
	want2559(t, "releasing in the portal", status, http.StatusOK, got)
	branch := branchOf2893(t, b)
	if branch["status"] != "released" || asInt(branch["released"]) != 1 || asInt(branch["original_release"]) != 2 {
		t.Errorf("the branch after its release: %v", branch)
	}
	status, history := s.rest(t, s.key, http.MethodGet, "/deployments?environment=dev", nil)
	want2559(t, "reading the original's history", status, http.StatusOK, history)
	if rows := asList(history["deployments"]); len(rows) == 0 || rows[0]["action"] != "branch" || rows[0]["detail"] != b.name+" release 1" {
		t.Errorf("the original's history does not name the branch: %v", history["_raw"])
	}
	audited2893(t, "release_branch", s, b, "portal")
	takesNothing2893(t, b)
	if got := s.release2617(t, "dev"); got != 2 {
		t.Errorf("the original's dev serves release %d after the refusals", got)
	}
}

// Criteria 8 and 9, closed: closing changes nothing on the original and leaves
// the branch read-only, through manage_site and the portal.
func TestIssue2893_AClosedBranchIsReadOnly(t *testing.T) {
	s, _ := original2893(t)
	b, _ := start2893(t, s, s.key, "prod")
	done := connectAs(t, s.key).call("manage_site", map[string]any{"command": "close_branch", "site": b.name})
	if done["status"] != "closed" || done["original"] != s.name {
		t.Fatalf("close_branch: %v", done)
	}
	if got := s.release2617(t, "dev"); got != 1 {
		t.Errorf("closing a branch moved the original's dev to release %d", got)
	}
	audited2893(t, "close_branch", s, b, "mcp")
	takesNothing2893(t, b)

	other, _ := start2893(t, s, s.key, "empty")
	status, got := other.rest(t, s.key, http.MethodPost, "/branch/close", nil)
	want2559(t, "closing in the portal", status, http.StatusOK, got)
	audited2893(t, "close_branch", s, other, "portal")
}

// takesNothing2893 tries every way a site changes on a branch that ended.
func takesNothing2893(t *testing.T, b *site2604) {
	t.Helper()
	before := b.release2617(t, "dev")
	const readOnly = "so it is read-only"
	page := files2893(map[string]string{"index.html": "<h1>late</h1>"})
	for _, args := range []map[string]any{
		{"command": "publish", "site": b.name, "files": page},
		{"command": "publish", "site": b.name, "base": 1, "files": page},
		{"command": "promote", "site": b.name, "from": "dev", "to": "prod"},
		{"command": "rollback", "site": b.name, "environment": "dev", "release": 1},
		{"command": "release_branch", "site": b.name},
		{"command": "close_branch", "site": b.name},
		{"command": "branch_check", "site": b.name},
	} {
		refused2893(t, b.key, args, readOnly)
	}
	res, text, err := connectAs(t, b.key).callRaw("manage_asset", map[string]any{
		"action": "patch", "asset_id": "mcp:site:" + b.name + "/dev/about.html", "edits": []map[string]any{{"find": "About", "replace": "Late"}},
	})
	if err != nil || !res.IsError || !strings.Contains(text, readOnly) {
		t.Errorf("a patch of a branch that ended: err=%v %s", err, text)
	}
	body, base := read2590(t, b, b.key, "about.html")
	status, got := save2590(t, b, b.key, map[string]any{"path": "about.html", "content": body + "late", "base": base, "dry_run": false})
	if raw, _ := got["_raw"].(string); status == http.StatusOK || !strings.Contains(raw, readOnly) {
		t.Errorf("the portal's editor saved to a branch that ended: %d %v", status, got["_raw"])
	}
	if after := b.release2617(t, "dev"); after != before {
		t.Errorf("the branch's dev moved from release %d to %d", before, after)
	}
}

// Two people releasing one branch at once: one release is made.
func TestIssue2893_TwoReleasesAtOnceMakeOne(t *testing.T) {
	s, _ := original2893(t)
	b, _ := start2893(t, s, s.key, "prod")
	type answer struct {
		refused bool
		text    string
	}
	clients := []*client{connectAs(t, s.key), connectAs(t, keyAdmin2604)}
	answers := make(chan answer, len(clients))
	for _, c := range clients {
		go func() {
			res, text, err := c.callRaw("manage_site", map[string]any{"command": "release_branch", "site": b.name})
			answers <- answer{refused: err != nil || res.IsError, text: text}
		}()
	}
	refusals := []string{}
	for range clients {
		select {
		case a := <-answers:
			if a.refused {
				refusals = append(refusals, a.text)
			}
		case <-time.After(time.Minute):
			t.Fatal("a release did not answer within a minute")
		}
	}
	if len(refusals) != 1 || !strings.Contains(refusals[0], "read-only") {
		t.Errorf("want one release refused because the branch ended, got %q", refusals)
	}
	if got := s.release2617(t, "dev"); got != 2 {
		t.Errorf("the original's dev serves release %d, want 2", got)
	}
}

// Limits: deleting the original leaves its branches as ordinary sites, which
// take releases and can be branched.
func TestIssue2893_ABranchOutlivesItsOriginal(t *testing.T) {
	s, _ := original2893(t)
	b, _ := start2893(t, s, s.key, "prod")
	status, got := rest2559(t, keyAdmin2604, http.MethodDelete, portal2559+"/"+s.name, nil)
	if status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("deleting the original: %d %v", status, got["_raw"])
	}
	if branch := branchOf2893(t, b); branch != nil {
		t.Errorf("the branch of a deleted site still names it: %v", branch)
	}
	b.publish(t, b.key, "ordinary")
	served2518For(t, b, "dev", "ordinary")
	start2893(t, b, b.key, "dev")
	refused2893(t, b.key, map[string]any{"command": "release_branch", "site": b.name}, "is not a branch")
}

// A folder the original serves is served by the branch when the person
// starting it can read it, and named as left out when they cannot.
func TestIssue2893_FoldersFollowWhoCanReadThem(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc2893-media-")
	s.publish(t, s.key, "one")
	lib, _ := newsFolder2956(t, keyOwner2604, "shared")
	connectAs(t, s.key).call("manage_site", map[string]any{"command": "update", "site": s.name, "media": []map[string]any{lib.mount("/content/")}})
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "manage"})

	mine, made := start2893(t, s, s.key, "dev")
	if left := asList2893(made["folders_left_out"]); len(left) != 0 {
		t.Errorf("the owner's own folder was left out: %v", left)
	}
	cookie := signIn2604(t, mine.host("dev"), emailAdminKC2604, passAdminKC2604)
	pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, mine.host("dev"), http.MethodGet, "/content/news.json", withCookie2559(cookie), "")
		return r, strings.Contains(r.body, "shared")
	})

	theirs, made := start2893(t, s, keyPeer2604, "dev")
	if left := asList2893(made["folders_left_out"]); !slices.Equal(left, []string{"/content/"}) {
		t.Errorf("the folder the person cannot read is not named: %v", made)
	}
	cookie = signIn2604(t, theirs.host("dev"), emailAdminKC2604, passAdminKC2604)
	if r := onHost(t, theirs.host("dev"), http.MethodGet, "/content/news.json", withCookie2559(cookie), ""); r.status != http.StatusNotFound || strings.Contains(r.body, "shared") {
		t.Errorf("the branch serves a folder its owner cannot read: %d %.60s", r.status, r.body)
	}
}

func asList2893(v any) []string {
	items, _ := v.([]any)
	out := make([]string, 0, len(items))
	for _, i := range items {
		s, _ := i.(string)
		out = append(out, s)
	}
	return out
}

// The guide an agent reads says what a branch is for and how it is released.
func TestIssue2893_TheGuideExplainsBranches(t *testing.T) {
	raw := asJSON(connect(t).call("fetch", map[string]any{"reference": "mcp:knowledge_page:platform-pages-and-sites", "purpose": "Acceptance #2893: how a site is branched."}))
	for _, want := range []string{"Branches", "branch_of", "branch_check", "release_branch", "close_branch", "lands in the original's `dev`"} {
		if !strings.Contains(raw, want) {
			t.Errorf("the guide lacks %q", want)
		}
	}
}
