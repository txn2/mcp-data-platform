//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3385: a picture of a page is taken in the background, kept
// for the person who took it, and seen by nobody else.
//
// Wire forms: POST .../environments/{name}/captures takes a JSON object: path
// and size as strings and full_page as a boolean. DELETE .../captures/{id} and
// POST .../restore take no body.

func TestIssue3385_APictureIsKeptForThePersonWhoTookIt(t *testing.T) {
	s := site3378(t, "acc3385-", map[string]string{"index.html": "<title>Shop</title><h1>One</h1><button id=\"menu\">Menu</button>"})
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "manage"})
	job := s.job3378(t, s.key, "/environments/dev/captures", map[string]any{"path": "/", "size": "phone", "full_page": false})
	if job["status"] != "done" {
		t.Fatalf("the capture ended %v", job["_raw"])
	}
	list := s.ok3378(t, s.key, http.MethodGet, "/captures", nil)
	items := asList(list["items"])
	if len(items) != 1 || asInt(list["days"]) != 7 || items[0]["path"] != "/" {
		t.Fatalf("own pictures: %v", list["_raw"])
	}
	one := "/captures/" + asString(items[0]["id"])
	if got := s.ok3378(t, s.key, http.MethodGet, one, nil); len(asList(got["pictures"])) == 0 || asMap(got["found"])["path"] != "/" {
		t.Errorf("what the capture found: %v", got["_raw"])
	}
	if raw := asString(s.ok3378(t, s.key, http.MethodGet, one+"/pictures/1", nil)["_raw"]); !strings.Contains(raw, "PNG") {
		t.Errorf("not a picture: %.20q", raw)
	}
	// Somebody who manages the site too is told of no picture and no work.
	if theirs := asList(s.ok3378(t, keyPeer2604, http.MethodGet, "/captures", nil)["items"]); len(theirs) != 0 {
		t.Errorf("somebody else reads %v", theirs)
	}
	for _, rest := range []string{one, one + "/pictures/1", one + "/download", "/jobs/" + asString(job["id"])} {
		s.no3378(t, keyPeer2604, http.StatusNotFound, http.MethodGet, rest, nil)
	}
	s.ok3378(t, s.key, http.MethodDelete, one, nil)
	s.no3378(t, s.key, http.StatusNotFound, http.MethodGet, one, nil)
	s.ok3378(t, s.key, http.MethodPost, one+"/restore", nil)
	s.ok3378(t, s.key, http.MethodGet, one, nil)
}

func TestIssue3385_ThePageIsChosenAndItsPartsAreNamed(t *testing.T) {
	s := site3378(t, "acc3385-", map[string]string{"index.html": "<title>Our shop</title><button id=\"menu\">Menu</button>", "about.html": "<title>Who we are</title>"})
	got := s.ok3378(t, s.key, http.MethodGet, "/pages?q=who", nil)
	pages := asList(got["pages"])
	if len(pages) != 1 || pages[0]["address"] != "/about" || pages[0]["title"] != "Who we are" {
		t.Errorf("pages found: %v", got["_raw"])
	}
	parts := s.ok3378(t, s.key, http.MethodGet, "/environments/dev/page-elements?path=/", nil)
	if find3378(asList(parts["elements"]), "name", "Menu") == nil {
		t.Errorf("the parts of the page: %v", parts["_raw"])
	}
	if said := s.no3378(t, s.key, http.StatusUnprocessableEntity, http.MethodPost, "/environments/dev/captures", map[string]any{"path": "/", "size": "watch"}); said == "" {
		t.Error("a size there is not is refused without a sentence")
	}
	s.hidden3378(t, "/pages", "/captures")
}
