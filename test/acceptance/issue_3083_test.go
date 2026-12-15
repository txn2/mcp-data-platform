//go:build integration

package acceptance

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3083: the files the original changed since a branch started
// are copied into the branch's dev, one call making one release; a file the
// branch changed too is refused by name unless the call replaces it; a path
// the original did not change is refused with nothing written; and the
// branch's next release into the original keeps the copied changes. The threat
// model: the copy needs manage access to both sites, someone who can only open
// the original's pages is refused with no file named, and it writes the
// branch's dev only.
//
// Wire forms: manage_site branch_copy takes site as a string, paths as a list
// of strings, all_unchanged and replace as JSON booleans, all literal
// tools/call params; publish takes files as a list of {path, content,
// encoding} objects, with encoding base64 for the image. No parameter this
// change adds admits a second form. The portal's route takes a JSON object:
// POST .../branch/copy {paths, all_unchanged, replace}.

// image3083 is a small binary file, a PNG's signature and a few bytes that are
// not text.
var image3083 = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0xff, 0xfe, 0x10, 0x80}

// changedSince3083 is a branch of a fresh original after the original changed
// a page, added an image and removed a page, and promoted that to prod.
func changedSince3083(t *testing.T) (s, b *site2604) {
	t.Helper()
	s, _ = original2893(t)
	b, _ = start2893(t, s, s.key, "prod")
	connectAs(t, s.key).call("manage_site", map[string]any{"command": "publish", "site": s.name, "base": 1, "note": "spring", "files": []map[string]any{
		{"path": "about.html", "content": "<h1>About</h1><p>about us, 2026</p>"},
		{"path": "img/team.png", "content": base64.StdEncoding.EncodeToString(image3083), "encoding": "base64"},
		{"path": "team/index.html", "delete": true},
	}})
	s.promote(t, "dev", "prod")
	return s, b
}

// heres3083 is how branch_check says the branch holds each file the original
// changed.
func heres3083(t *testing.T, key string, b *site2604) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, c := range asList(connectAs(t, key).call("manage_site", map[string]any{"command": "branch_check", "site": b.name})["changes"]) {
		path, _ := c["path"].(string)
		out[path], _ = c["here"].(string)
	}
	return out
}

// Criterion 1: one call of branch_copy leaves the branch's dev with the
// changed page, the added image and the page removed, as one release;
// branch_check reports each as the same in both; the image is byte for byte the
// original's; and the audit row names both sites.
func TestIssue3083_OneCallCarriesTheOriginalsChanges(t *testing.T) {
	s, b := changedSince3083(t)
	before := s.release2617(t, "dev")
	done := connectAs(t, s.key).call("manage_site", map[string]any{"command": "branch_copy", "site": b.name, "all_unchanged": true})
	if asInt(done["release"]) != 2 || done["original"] != s.name || asJSON(done["copied"]) != `["about.html","img/team.png"]` || asJSON(done["removed"]) != `["team/index.html"]` {
		t.Fatalf("branch_copy: %v", done)
	}
	if got := b.release2617(t, "dev"); got != 2 {
		t.Errorf("one call made the branch's dev serve release %d, want 2", got)
	}
	for path, here := range heres3083(t, s.key, b) {
		if here != "same" {
			t.Errorf("after the copy, branch_check says %s is %q in the branch", path, here)
		}
	}
	cookie := signIn2604(t, b.host("dev"), emailAdminKC2604, passAdminKC2604)
	img := pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, b.host("dev"), http.MethodGet, "/img/team.png", withCookie2559(cookie), "")
		return r, r.status == http.StatusOK
	})
	if img.body != string(image3083) {
		t.Errorf("the branch's image is %q, not the original's bytes", img.body)
	}
	if r := onHost(t, b.host("dev"), http.MethodGet, "/team/", withCookie2559(cookie), ""); r.status != http.StatusNotFound {
		t.Errorf("the page the original removed still answers on the branch: %d", r.status)
	}
	if body, _ := read2590(t, b, s.key, "about.html"); !strings.Contains(body, "about us, 2026") {
		t.Errorf("the branch's about.html: %q", body)
	}
	if got := s.release2617(t, "dev"); got != before {
		t.Errorf("the copy wrote the original: its dev moved from %d to %d", before, got)
	}
	if got := b.release2617(t, "prod"); got != 0 {
		t.Errorf("the copy reached the branch's prod: release %d", got)
	}
	audited2893(t, "branch_copy", s, b, "mcp")
}

// Criterion 2: a page changed on both sides is refused by name with nothing
// written, and the call that asks to replace it succeeds.
func TestIssue3083_ChangedOnBothSidesIsRefusedByName(t *testing.T) {
	s, b := changedSince3083(t)
	c := connectAs(t, s.key)
	c.call("manage_site", map[string]any{"command": "publish", "site": b.name, "base": 1, "files": files2893(map[string]string{"about.html": "<h1>About</h1><p>the redesign's about</p>"})})
	if got := heres3083(t, s.key, b)["about.html"]; got != "changed" {
		t.Fatalf("about.html changed on both sides reads %q", got)
	}
	refused2893(t, s.key, map[string]any{"command": "branch_copy", "site": b.name, "paths": []string{"about.html", "img/team.png"}}, "about.html was changed in this branch too")
	if got := b.release2617(t, "dev"); got != 2 {
		t.Errorf("a refused copy wrote release %d of the branch", got)
	}
	done := c.call("manage_site", map[string]any{"command": "branch_copy", "site": b.name, "paths": []string{"about.html"}, "replace": true})
	if asJSON(done["copied"]) != `["about.html"]` || asInt(done["release"]) != 3 {
		t.Fatalf("branch_copy with replace: %v", done)
	}
	if body, _ := read2590(t, b, s.key, "about.html"); !strings.Contains(body, "about us, 2026") {
		t.Errorf("about.html was not replaced with the original's: %q", body)
	}
	if got := heres3083(t, s.key, b); got["about.html"] != "same" || got["img/team.png"] != "missing" {
		t.Errorf("after replacing about.html alone: %v", got)
	}
}

// Criterion 3: a path the original did not change is refused, and nothing is
// written.
func TestIssue3083_APathTheOriginalDidNotChangeIsRefused(t *testing.T) {
	s, b := changedSince3083(t)
	refused2893(t, s.key, map[string]any{"command": "branch_copy", "site": b.name, "paths": []string{"css/site.css"}}, "did not change css/site.css since this branch started")
	refused2893(t, s.key, map[string]any{"command": "branch_copy", "site": b.name, "paths": []string{"about.html"}, "all_unchanged": true}, "not both")
	if got := b.release2617(t, "dev"); got != 1 {
		t.Errorf("a refused copy wrote release %d of the branch", got)
	}
}

// Criterion 4: the branch's next release into the original keeps the copied
// changes.
func TestIssue3083_TheNextReleaseKeepsTheCopy(t *testing.T) {
	s, b := changedSince3083(t)
	c := connectAs(t, s.key)
	c.call("manage_site", map[string]any{"command": "branch_copy", "site": b.name, "all_unchanged": true})
	c.call("manage_site", map[string]any{"command": "publish", "site": b.name, "base": 2, "files": files2893(map[string]string{"index.html": "<h1>redesign</h1>"})})
	done := c.call("manage_site", map[string]any{"command": "release_branch", "site": b.name})
	if done["status"] != "released" {
		t.Fatalf("release_branch: %v", done)
	}
	served2518For(t, s, "dev", "redesign")
	if body, _ := read2590(t, s, s.key, "about.html"); !strings.Contains(body, "about us, 2026") {
		t.Errorf("the original's release lost its own change to about.html: %q", body)
	}
	// An image is not text, so it is read where it is served, byte for byte.
	cookie := signIn2604(t, s.host("dev"), emailAdminKC2604, passAdminKC2604)
	img := pollUntil2518(t, func() (pageResponse, bool) {
		r := onHost(t, s.host("dev"), http.MethodGet, "/img/team.png", withCookie2559(cookie), "")
		return r, r.status == http.StatusOK
	})
	if img.body != string(image3083) {
		t.Errorf("the original's release lost the image it added: %q", img.body)
	}
	refused2893(t, s.key, map[string]any{"command": "branch_copy", "site": b.name, "all_unchanged": true}, "read-only")
}

// The threat model: someone who manages the branch and can only open the
// original's pages is refused through manage_site and the portal, and neither
// answer names a file the original changed; nothing is written.
func TestIssue3083_OpeningTheOriginalIsNotEnough(t *testing.T) {
	s, b := changedSince3083(t)
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view"})
	b.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "manage"})
	res, text, err := connectAs(t, keyPeer2604).callRaw("manage_site", map[string]any{"command": "branch_copy", "site": b.name, "all_unchanged": true})
	if err != nil || !res.IsError || !strings.Contains(text, "needs manage access") {
		t.Fatalf("someone who opens the original copied from it: err=%v %s", err, text)
	}
	status, got := b.rest(t, keyPeer2604, http.MethodPost, "/branch/copy", map[string]any{"paths": []string{"about.html"}})
	raw, _ := got["_raw"].(string)
	if status != http.StatusForbidden || !strings.Contains(raw, "needs manage access") {
		t.Errorf("the portal answered %d %s", status, raw)
	}
	for _, path := range []string{"about.html", "img/team.png", "team/index.html"} {
		if strings.Contains(text, path) || strings.Contains(raw, path) {
			t.Errorf("a refusal names %s: %s %s", path, text, raw)
		}
	}
	if got := b.release2617(t, "dev"); got != 1 {
		t.Errorf("a refused copy wrote release %d of the branch", got)
	}
}

// The portal's route copies one file, then the rest, and the check follows;
// its audit row names both sites.
func TestIssue3083_ThePortalCopiesOneThenTheRest(t *testing.T) {
	s, b := changedSince3083(t)
	status, got := b.rest(t, s.key, http.MethodPost, "/branch/copy", map[string]any{"paths": []string{"img/team.png"}, "all_unchanged": false, "replace": false})
	want2559(t, "copying one file", status, http.StatusOK, got)
	if heres := heres3083(t, s.key, b); heres["img/team.png"] != "same" || heres["about.html"] != "unchanged" {
		t.Errorf("after copying one file: %v", heres)
	}
	status, got = b.rest(t, s.key, http.MethodPost, "/branch/copy", map[string]any{"all_unchanged": true})
	want2559(t, "copying the rest", status, http.StatusOK, got)
	if asJSON(got["copied"]) != `["about.html"]` || asJSON(got["removed"]) != `["team/index.html"]` || asInt(got["release"]) != 3 {
		t.Errorf("the portal's copy of the rest: %v", got["_raw"])
	}
	status, check := b.rest(t, s.key, http.MethodGet, "/branch/check", nil)
	want2559(t, "the portal's check", status, http.StatusOK, check)
	for _, c := range asList(check["changes"]) {
		if c["here"] != "same" {
			t.Errorf("after copying everything, the portal's check lists %v", c)
		}
	}
	audited2893(t, "branch_copy", s, b, "portal")
}
