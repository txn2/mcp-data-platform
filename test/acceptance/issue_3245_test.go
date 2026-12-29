//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Issue #3245: a page's accessibility problems and totals are answered for each
// size it is drawn at, and a page that is not there says so. Several pages in
// one call are several calls since #3693.
//
// Wire forms: manage_site capture takes site and path as strings, sizes as a
// JSON array of strings and accessibility as a boolean, as literal tools/call
// params.

// template3245 is a page of the site's one template: a picture with no text
// on every page, and a button with no name on the one that names it.
func template3245(title string, button bool) string {
	extra := ""
	if button {
		extra = `<button id="b"></button>`
	}
	return fmt.Sprintf(`<!doctype html><html lang="en"><head><title>%s</title></head><body><main><h1>%s</h1>
<img id="logo" src="/blue.png">%s</main></body></html>`, title, title, extra)
}

func site3245(t *testing.T) *site2604 {
	t.Helper()
	return site3075(t, "acc3245-",
		map[string]any{"path": "index.html", "content": template3245("Home", false)},
		map[string]any{"path": "guides/index.html", "content": template3245("Guides", true)},
		map[string]any{"path": "search/index.html", "content": template3245("Search", false)},
		map[string]any{"path": "blue.png", "content": solid2949(t), "encoding": "base64"})
}

// TestIssue3245_EachSizeHasItsTotalsAndProblems: accessibility with sizes has
// each size's totals by impact and its own problems.
func TestIssue3245_EachSizeHasItsTotalsAndProblems(t *testing.T) {
	s := site3245(t)
	owner := connectAs(t, keyOwner2604)
	for path, wantButton := range map[string]bool{"/": false, "/guides/": true} {
		got, refusal := siteCapture3075(t, owner, map[string]any{"site": s.name, "path": path, "sizes": []any{"phone", "desktop"}, "accessibility": true})
		if refusal != "" {
			t.Fatalf("%s: %s", path, refusal)
		}
		pics := got.pictures()
		if len(pics) != 2 {
			t.Fatalf("%s: %d entries, want one for each size: %v", path, len(pics), got.out)
		}
		for _, p := range pics {
			a, _ := p["accessibility"].(map[string]any)
			problems := asJSON(a["problems"])
			if _, ok := a["by_impact"].(map[string]any); !ok || !strings.Contains(problems, "image-alt") {
				t.Errorf("%s at %v: no totals, or not the picture with no text: %v", path, p["size"], a)
			}
			if strings.Contains(problems, "button-name") != wantButton {
				t.Errorf("%s at %v: the button with no name is listed %v, want %v", path, p["size"], !wantButton, wantButton)
			}
		}
	}
}

// TestIssue3245_AMissingPageSaysItsStatus: a path with no page is drawn and
// answered with its 404.
func TestIssue3245_AMissingPageSaysItsStatus(t *testing.T) {
	s := site3245(t)
	got, refusal := siteCapture3075(t, connectAs(t, keyOwner2604), map[string]any{"site": s.name, "path": "/nope/"})
	if refusal != "" || got.out["status"] != float64(http.StatusNotFound) {
		t.Errorf("a missing page answered %v %s", got.out["status"], refusal)
	}
}
