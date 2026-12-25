//go:build integration

package acceptance

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Acceptance for #3379: copying a website says where it is, keeps its result
// until the person has seen it, and its forms can be replaced afterwards.
//
// Wire forms: POST .../copy takes a JSON object: url, environment and note as
// strings and max_pages as a number. POST .../forms/replace takes base as a
// number and forms as an object of strings. POST .../jobs/{id}/seen takes no
// body.

func website3379(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages := map[string]string{
			"/":        `<title>Old shop</title><a href="/contact">Write to us</a>`,
			"/contact": `<title>Contact</title><form action="/send"><input name="q"></form>`,
		}
		body, ok := pages[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestIssue3379_ACopyShowsItsStepAndKeepsItsResultUntilSeen(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3379-")
	job := s.job3378(t, s.key, "/copy", map[string]any{"url": website3379(t), "environment": "dev", "note": "The old shop", "max_pages": 20})
	if job["status"] != "done" || asInt(job["pages"]) != 2 || asInt(job["release"]) != 1 {
		t.Fatalf("the copy ended %v", job["_raw"])
	}
	id := asString(job["id"])
	if find3378(asList(s.ok3378(t, s.key, http.MethodGet, "/jobs/results", nil)["items"]), "id", id) == nil {
		t.Error("the result is gone before the person saw it")
	}
	s.ok3378(t, s.key, http.MethodPost, "/jobs/"+id+"/seen", nil)
	if find3378(asList(s.ok3378(t, s.key, http.MethodGet, "/jobs/results", nil)["items"]), "id", id) != nil {
		t.Error("the result is shown after the person closed it")
	}
}

func TestIssue3379_AFormOfACopyIsReplacedAfterwards(t *testing.T) {
	owner := connectAs(t, keyOwner2604)
	form := issue2494Save(t, owner, "acc-3379")
	bindEndpoint(t, owner, form, "", map[string]any{"endpoint": form, "auth_mode": "authenticated", "callers": []string{"*"}, "methods": []string{"GET", "POST"}, "connection": formsConn})
	s := newSite2604(t, keyOwner2604, "acc3379-")
	job := s.job3378(t, s.key, "/copy", map[string]any{"url": website3379(t), "max_pages": 20})
	if len(asList(job["forms"])) != 1 {
		t.Fatalf("the form of the page is not named: %v", job["_raw"])
	}
	if said := s.no3378(t, s.key, http.StatusUnprocessableEntity, http.MethodPost, "/forms/replace", map[string]any{"base": 1, "forms": map[string]string{"/contact": "nobodys-form-3379"}}); said == "" {
		t.Error("the refusal has no sentence")
	}
	replaced := s.ok3378(t, s.key, http.MethodPost, "/forms/replace", map[string]any{"base": 1, "forms": map[string]string{"/contact": form}})
	page := func() string {
		return asString(s.ok3378(t, s.key, http.MethodGet, "/file/content?path=contact.html", nil)["_raw"])
	}
	if text := page(); asInt(replaced["release"]) != 2 || strings.Contains(text, "<form") || !strings.Contains(text, form) {
		t.Errorf("after replacing it: %v %s", replaced["_raw"], text)
	}
	undone3378(t, s.key, replaced)
	if !strings.Contains(page(), "<form") {
		t.Error("undo did not bring the form back")
	}
}

func TestIssue3379_OnlySomebodyWhoManagesTheSiteCopiesToIt(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3379-")
	body := map[string]any{"url": website3379(t)}
	s.no3378(t, keyPeer2604, http.StatusNotFound, http.MethodPost, "/copy", body)
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"dev"}})
	s.no3378(t, keyPeer2604, http.StatusForbidden, http.MethodPost, "/copy", body)
}
