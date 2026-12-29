//go:build integration

package acceptance

import (
	"image"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3228: a person capturing in the portal gives a height with a
// named size, with several sizes and with none: the size gives the width and
// everything else it means, a desktop when none is named. A tool names both in
// one size ("390x1400") since #3693.
//
// Wire forms: POST
// /api/v1/portal/sites/{site}/environments/{environment}/capture takes a JSON
// body with path and size as strings, sizes as an array of strings and height
// and width as integers.

// touch3228 is a page with no viewport of its own, which a phone and a tablet
// lay out 980 px wide whatever their screen, and a desktop at its screen's
// width: green at 980 px and red elsewhere.
const touch3228 = `<!doctype html><html><head>
<style>body{margin:0;height:100vh;background:rgb(220,0,0)}
@media (min-width:900px) and (max-width:1100px){body{background:rgb(0,170,0)}}</style></head><body></body></html>`

// drawn3228 fails unless img is width by height, and green exactly when the
// page was laid out as a phone or a tablet lays it out.
func drawn3228(t *testing.T, what string, img image.Image, width, height int, touch bool) {
	t.Helper()
	if img.Bounds().Dx() != width || img.Bounds().Dy() != height {
		t.Errorf("%s: the picture is %v, want %d by %d", what, img.Bounds(), width, height)
		return
	}
	if green3075(img, 10, 10) != touch {
		t.Errorf("%s: laid out as a touch screen does is %v, want %v", what, !touch, touch)
	}
}

// capture3228 is the portal's capture of the site's home page.
func capture3228(t *testing.T, s *site2604, body map[string]any) (int, map[string]any) {
	t.Helper()
	body["path"] = "/"
	return rest2559(t, keyOwner2604, http.MethodPost, s.path("/environments/dev/capture"), body)
}

// TestIssue3228_AHeightGoesWithEverySize: one size, several and none, at a
// height.
func TestIssue3228_AHeightGoesWithEverySize(t *testing.T) {
	s := site3075(t, "acc3228-", map[string]any{"path": "index.html", "content": touch3228})
	status, out := capture3228(t, s, map[string]any{"sizes": []string{"phone", "tablet"}, "height": 1400})
	want2559(t, "two sizes at one height", status, http.StatusOK, out)
	pics := asList(out["pictures"])
	if len(pics) != 2 {
		t.Fatalf("two sizes at one height: %d pictures", len(pics))
	}
	drawn3228(t, "the phone", dataImage3075(t, pics[0]["image"]), 390, 1400, true)
	drawn3228(t, "the tablet", dataImage3075(t, pics[1]["image"]), 820, 1400, true)

	status, out = capture3228(t, s, map[string]any{"size": "tablet", "height": 1400})
	want2559(t, "a tablet at a height", status, http.StatusOK, out)
	drawn3228(t, "one tablet", dataImage3075(t, out["image"]), 820, 1400, true)

	status, out = capture3228(t, s, map[string]any{"height": 900})
	want2559(t, "a height alone", status, http.StatusOK, out)
	if out["size"] != "desktop" {
		t.Errorf("a height alone is drawn as %v", out["size"])
	}
	drawn3228(t, "a height alone", dataImage3075(t, out["image"]), 1280, 900, false)
}

// TestIssue3228_TheLimitsAreAsTheyWere: a height outside them is refused naming
// both, whatever it is given with, and a width with a size as before.
func TestIssue3228_TheLimitsAreAsTheyWere(t *testing.T) {
	s := site3075(t, "acc3228-limits-", map[string]any{"path": "index.html", "content": touch3228})
	for _, c := range []struct {
		body map[string]any
		want string
	}{
		{map[string]any{"height": 200}, "from 480 to 2000"},
		{map[string]any{"height": 5000}, "from 480 to 2000"},
		{map[string]any{"size": "phone", "height": 200}, "from 480 to 2000"},
		{map[string]any{"sizes": []string{"phone", "tablet"}, "height": 2001}, "from 480 to 2000"},
		{map[string]any{"size": "phone", "width": 400}, "give size or width, not both"},
		{map[string]any{"size": "phone", "width": 400, "height": 900}, "give size or width, not both"},
	} {
		if status, out := capture3228(t, s, c.body); succeeded(status) || !strings.Contains(asString(out["_raw"]), c.want) {
			t.Errorf("%v: answered %d %v, want it refused saying %q", c.body, status, out["_raw"], c.want)
		}
	}
}
