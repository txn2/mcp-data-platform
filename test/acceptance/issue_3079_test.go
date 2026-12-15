//go:build integration

package acceptance

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3079: a release's _headers file sets Referrer-Policy, from
// the values the standard defines, and it replaces the platform's default on
// the paths it covers, so the answer carries exactly one. A path with no rule
// keeps the default, another value or a control character refuses the
// publish naming the line, promote and rollback carry the value with the
// release, and the platform's own answers keep their policy whatever the
// release declares.
//
// Wire forms: manage_site takes command, site and note as strings and files as
// a list of objects whose path is a string and whose content is sent as utf-8
// text and as base64 (encoding "base64"). The portal's promote and rollback
// take JSON objects whose from, to, environment and reason are strings. A
// request to a site is an HTTP GET naming the hostname in Host, signed in and
// not.

const (
	defaultReferrer3079 = "strict-origin-when-cross-origin"
	headers3079         = "# addresses a visitor should not pass on\n/reset/*\n  Referrer-Policy: no-referrer\n/share/*\n  Referrer-Policy: unsafe-url\n"
)

// files3079 is a site with a home page, a reset page, a shared page and an
// image under /reset/, and the _headers file given unless it is empty.
func files3079(version string, headers map[string]any) []map[string]any {
	out := []map[string]any{
		{"path": "index.html", "content": "<h1>" + version + "</h1>"},
		{"path": "reset/index.html", "content": "<h1>reset " + version + "</h1>"},
		{"path": "reset/logo.png", "content": base64.StdEncoding.EncodeToString([]byte{0x89, 'P', 'N', 'G', 0x00}), "encoding": "base64"},
		{"path": "share/index.html", "content": "<h1>share " + version + "</h1>"},
	}
	if headers != nil {
		out = append(out, headers)
	}
	return out
}

// referrers3079 waits until env serves version at / to cookie and returns the
// Referrer-Policy values each path answers with.
func referrers3079(t *testing.T, s *site2604, env, cookie, version string) map[string][]string {
	t.Helper()
	settled2619(t, s.host(env), withCookie2559(cookie), func(r pageResponse) bool {
		return r.status == http.StatusOK && strings.Contains(r.body, "<h1>"+version+"</h1>")
	})
	out := map[string][]string{}
	for _, p := range []string{"/", "/reset/", "/reset/logo.png", "/share/"} {
		r := onHost(t, s.host(env), http.MethodGet, p, withCookie2559(cookie), "")
		if r.status != http.StatusOK {
			t.Fatalf("%s %s answered %d", env, p, r.status)
		}
		out[p] = r.header.Values("Referrer-Policy")
	}
	return out
}

// wantReferrers3079 checks each path answers exactly the one policy given.
func wantReferrers3079(t *testing.T, where string, got map[string][]string, want map[string]string) {
	t.Helper()
	for p, w := range want {
		if v := got[p]; len(v) != 1 || v[0] != w {
			t.Errorf("%s %s: Referrer-Policy %q, want exactly %q", where, p, v, w)
		}
	}
}

// Criterion 1: with the file published, a page under /reset/ (and a file that
// is not HTML) answers exactly one Referrer-Policy, no-referrer, and the home
// page answers the default. The _headers file is sent as utf-8 and as base64.
func TestIssue3079_AReleasesReferrerPolicyReplacesTheDefault(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3079-")
	cookie := signIn2604(t, s.host("dev"), emailAdminKC2604, passAdminKC2604)
	want := map[string]string{"/": defaultReferrer3079, "/reset/": "no-referrer", "/reset/logo.png": "no-referrer", "/share/": "unsafe-url"}
	for form, file := range map[string]map[string]any{
		"utf-8":  {"path": "_headers", "content": headers3079},
		"base64": {"path": "_headers", "content": base64.StdEncoding.EncodeToString([]byte(headers3079)), "encoding": "base64"},
	} {
		version := "headed-" + strings.ReplaceAll(form, "-", "")
		connectAs(t, s.key).call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": version, "files": files3079(version, file)})
		wantReferrers3079(t, form, referrers3079(t, s, "dev", cookie, version), want)
	}
}

// Criterion 2 and the threat model: a value the standard does not define, a
// fallback list holding one, and a value with a control character refuse the
// publish naming the line and the header; nothing is published.
func TestIssue3079_AValueTheStandardDoesNotDefineRefusesThePublish(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3079-refuse-")
	bell := "/reset/*\n  Referrer-Policy: no-referrer\a\n"
	for what, tc := range map[string]struct {
		file map[string]any
		want string
	}{
		"sometimes":      {map[string]any{"path": "_headers", "content": "/reset/*\n  Referrer-Policy: sometimes\n"}, `the _headers file, line 2: the value of Referrer-Policy holds "sometimes", which is not a referrer policy`},
		"a bad fallback": {map[string]any{"path": "_headers", "content": "# x\n/*\n  Referrer-Policy: no-referrer, sometimes\n"}, `line 3: the value of Referrer-Policy holds "sometimes", which is not a referrer policy`},
		"a bell, utf-8":  {map[string]any{"path": "_headers", "content": bell}, "line 2: the value of Referrer-Policy holds a control character"},
		"a bell, base64": {
			map[string]any{"path": "_headers", "content": base64.StdEncoding.EncodeToString([]byte(bell)), "encoding": "base64"},
			"line 2: the value of Referrer-Policy holds a control character",
		},
	} {
		res, text, err := connectAs(t, s.key).callRaw("manage_site", map[string]any{"command": "publish", "site": s.name, "files": files3079("refused", tc.file)})
		if err != nil || !res.IsError || !strings.Contains(text, tc.want) {
			t.Errorf("%s: %v %s; want %q", what, err, firstRunes(text, 300), tc.want)
		}
	}
	if got := s.release2617(t, "dev"); got != 0 {
		t.Errorf("a refused publish made release %d", got)
	}
	connectAs(t, s.key).call("manage_site", map[string]any{"command": "publish", "site": s.name, "files": files3079("fallback",
		map[string]any{"path": "_headers", "content": "/*\n  Referrer-Policy: no-referrer, strict-origin-when-cross-origin\n"})})
	if got := s.release2617(t, "dev"); got != 1 {
		t.Errorf("a fallback list of standard policies was refused: dev serves release %d", got)
	}
}

// Criterion 3: promote carries the value to prod with the release, and a
// rollback of prod to a release without the file serves the default again.
func TestIssue3079_PromoteAndRollbackCarryTheValue(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3079-move-")
	c := connectAs(t, s.key)
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "plain", "files": files3079("plain", nil)})
	s.promote(t, "dev", "prod")
	c.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "headed", "files": files3079("headed", map[string]any{"path": "_headers", "content": headers3079})})
	s.promote(t, "dev", "prod")
	cookie := signIn2604(t, s.host("prod"), emailAdminKC2604, passAdminKC2604)
	wantReferrers3079(t, "prod after promote", referrers3079(t, s, "prod", cookie, "headed"), map[string]string{"/": defaultReferrer3079, "/reset/": "no-referrer"})

	status, got := s.rest(t, keyAdmin2604, http.MethodPost, "/rollback", map[string]any{"environment": "prod", "reason": "acceptance 3079"})
	want2559(t, "rolling prod back", status, http.StatusOK, got)
	wantReferrers3079(t, "prod after rollback", referrers3079(t, s, "prod", cookie, "plain"),
		map[string]string{"/": defaultReferrer3079, "/reset/": defaultReferrer3079, "/reset/logo.png": defaultReferrer3079, "/share/": defaultReferrer3079})
}

// Criterion 4: the platform's own answers on the site's address, the sign-in
// it sends someone not signed in to, keep their policy: a release declaring
// unsafe-url for /share/ does not reach them.
func TestIssue3079_ThePlatformsOwnAnswersKeepTheirPolicy(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3079-own-")
	connectAs(t, s.key).call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "own", "files": files3079("own", map[string]any{"path": "_headers", "content": headers3079})})
	cookie := signIn2604(t, s.host("dev"), emailAdminKC2604, passAdminKC2604)
	referrers3079(t, s, "dev", cookie, "own")
	for _, p := range []string{"/share/", "/reset/"} {
		r := onHost(t, s.host("dev"), http.MethodGet, p, nil, "")
		if r.status == http.StatusOK {
			t.Fatalf("%s opened without a sign-in", p)
		}
		if v := r.header.Values("Referrer-Policy"); len(v) != 1 || v[0] != "no-referrer" {
			t.Errorf("the platform's sign-in answer on %s carries Referrer-Policy %q, want its own no-referrer", p, v)
		}
	}
}
