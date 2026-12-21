//go:build integration

package acceptance

import (
	"image"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3228: a capture's height goes with a named size, with several
// sizes and with none, on a site, on an asset and through the portal's route:
// the size gives the width and everything else it means, a desktop when none is
// named. The limits are what they were, and so is the refusal of a width given
// with a size.
//
// Wire forms: manage_site capture and manage_asset capture take height and
// width as integers, size as a string and sizes as an array of strings,
// full_page as a boolean; each is sent as literal tools/call params. POST
// /api/v1/portal/sites/{site}/environments/{environment}/capture takes the same
// in a JSON body.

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

// TestIssue3228_AHeightGoesWithEverySize: two sizes of a site at one height, one
// size of an asset, and a height alone, through the tools and the portal's
// route.
func TestIssue3228_AHeightGoesWithEverySize(t *testing.T) {
	s := site3075(t, "acc3228-", map[string]any{"path": "index.html", "content": touch3228})
	owner := connectAs(t, keyOwner2604)
	asset := save2980(t, owner, "acc-3228", touch3228)

	got, refusal := siteCapture3075(t, owner, map[string]any{"site": s.name, "sizes": []any{"phone", "tablet"}, "height": 1400})
	if refusal != "" || len(got.pics) != 2 {
		t.Fatalf("two sizes at one height: %q %v", refusal, got.out)
	}
	drawn3228(t, "a site's phone", got.pics[0], 390, 1400, true)
	drawn3228(t, "a site's tablet", got.pics[1], 820, 1400, true)

	got, refusal = capture2980(t, owner, map[string]any{"asset_id": asset, "size": "phone", "height": 1200})
	if refusal != "" || len(got.pics) != 1 || got.out["size"] != "phone" {
		t.Fatalf("an asset's phone: %q %v", refusal, got.out)
	}
	drawn3228(t, "an asset's phone", got.pics[0], 390, 1200, true)

	for tool, capture := range map[string]func() (captured2980, string){
		"manage_site": func() (captured2980, string) {
			return siteCapture3075(t, owner, map[string]any{"site": s.name, "height": 900})
		},
		"manage_asset": func() (captured2980, string) {
			return capture2980(t, owner, map[string]any{"asset_id": asset, "height": 900})
		},
	} {
		got, refusal := capture()
		if refusal != "" || len(got.pics) != 1 || got.out["size"] != "desktop" {
			t.Fatalf("%s, a height alone: %q %v", tool, refusal, got.out)
		}
		drawn3228(t, tool+", a height alone", got.pics[0], 1280, 900, false)
	}

	status, out := rest2559(t, keyOwner2604, http.MethodPost, s.path("/environments/dev/capture"), map[string]any{"path": "/", "size": "tablet", "height": 1400})
	want2559(t, "a tablet at a height, in the portal", status, http.StatusOK, out)
	drawn3228(t, "the portal's tablet", dataImage3075(t, out["image"]), 820, 1400, true)
}

// TestIssue3228_TheLimitsAreAsTheyWere: a height outside them is refused naming
// both, whatever it is given with, and a width with a size as before.
func TestIssue3228_TheLimitsAreAsTheyWere(t *testing.T) {
	s := site3075(t, "acc3228-limits-", map[string]any{"path": "index.html", "content": touch3228})
	owner := connectAs(t, keyOwner2604)
	asset := save2980(t, owner, "acc-3228-limits", touch3228)
	for _, c := range []struct {
		args map[string]any
		want []string
	}{
		{map[string]any{"height": 200}, []string{"480", "2000"}},
		{map[string]any{"height": 5000}, []string{"480", "2000"}},
		{map[string]any{"size": "phone", "height": 200}, []string{"480", "2000"}},
		{map[string]any{"size": "phone", "width": 400}, []string{"give size or width, not both"}},
		{map[string]any{"size": "phone", "width": 400, "height": 900}, []string{"give size or width, not both"}},
	} {
		site, onAsset := map[string]any{"site": s.name}, map[string]any{"asset_id": asset}
		for k, v := range c.args {
			site[k], onAsset[k] = v, v
		}
		_, bySite := siteCapture3075(t, owner, site)
		_, byAsset := capture2980(t, owner, onAsset)
		for _, want := range c.want {
			if !strings.Contains(bySite, want) || !strings.Contains(byAsset, want) {
				t.Errorf("%v: want each refusal to say %q; manage_site %q, manage_asset %q", c.args, want, bySite, byAsset)
			}
		}
	}
	_, refusal := siteCapture3075(t, owner, map[string]any{"site": s.name, "sizes": []any{"phone", "tablet"}, "height": 2001})
	if !strings.Contains(refusal, "from 480 to 2000") {
		t.Errorf("a height out of bounds with sizes: %q", refusal)
	}
}
