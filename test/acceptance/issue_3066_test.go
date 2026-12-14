//go:build integration

package acceptance

import (
	"fmt"
	"image"
	"strings"
	"testing"
)

// Acceptance for #3066: manage_asset capture draws a whole page, and a page
// longer than one picture holds comes as several.
//
// Wire forms: manage_asset capture and manage_site capture take full_page as
// the boolean true and the boolean false, and left out; clip as an object of
// four integers; clip_selector as a string; slide as the integer 1 and the
// string "all". Each is sent as literal tools/call params.

// partHeight3066 and maxPictures3066 are the documented bounds of one capture.
const (
	partHeight3066  = 5000
	maxPictures3066 = 20
)

// tall3066 is a page height px tall: grey to the last 100, which are green.
func tall3066(height int) string {
	return fmt.Sprintf(`<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<style>body{margin:0;background:#eee}#top{height:%dpx}.hero{margin:0}#end{height:100px;background:rgb(0,170,0)}</style></head>
<body><div id="top"><h1 class="hero">Top</h1></div><div id="end">The last line</div></body></html>`, height-100)
}

// covers3066 fails unless the pictures follow each other down the page from
// its top with no gap, each as tall as it says, and returns where they end.
func covers3066(t *testing.T, what string, pics []map[string]any, imgs []image.Image) int {
	t.Helper()
	if len(pics) != len(imgs) {
		t.Fatalf("%s: %d pictures are described and %d returned", what, len(pics), len(imgs))
	}
	next := 0
	for i, p := range pics {
		y, _ := p["y"].(float64)
		height, _ := p["height"].(float64)
		if int(y) != next || int(height) != imgs[i].Bounds().Dy() || int(height) > partHeight3066 {
			t.Errorf("%s: picture %d starts at %v and is %v tall, want it at %d and as its picture is, %v", what, i+1, y, height, next, imgs[i].Bounds())
		}
		next = int(y) + int(height)
	}
	return next
}

// greenFoot3066 reports whether the picture ends in the page's green last band.
func greenFoot3066(img image.Image) bool {
	b := img.Bounds()
	r, g, _, _ := img.At(b.Dx()/2, b.Dy()-50).RGBA()
	return g>>8 > 150 && r>>8 < 40
}

// TestIssue3066_AWholeAsset: a page of 3,000 px is one picture to its last
// line, one of 14,000 px is several that cover it, and without full_page a
// capture is the one screen it always was.
func TestIssue3066_AWholeAsset(t *testing.T) {
	c := connectAs(t, keyOwner2892)
	short, long := save2980(t, c, "acc-3066-short", tall3066(3000)), save2980(t, c, "acc-3066-long", tall3066(14000))

	for _, tc := range []struct {
		id             string
		height, number int
	}{{short, 3000, 1}, {long, 14000, 3}} {
		got, refusal := capture2980(t, c, map[string]any{"asset_id": tc.id, "size": "phone", "full_page": true})
		if refusal != "" {
			t.Fatalf("%d px: %s", tc.height, refusal)
		}
		if end := covers3066(t, "full_page", got.pictures(), got.pics); len(got.pics) != tc.number || end != tc.height {
			t.Errorf("%d px: %d pictures reach %d px: %v", tc.height, len(got.pics), end, got.out)
		}
		if got.pics[0].Bounds().Dx() != 390 || !greenFoot3066(got.pics[len(got.pics)-1]) {
			t.Errorf("%d px: the last line of the page is not at the foot of the last picture", tc.height)
		}
		if got.out["cut_off"] == true {
			t.Errorf("%d px: a page captured to its foot reads as cut off: %v", tc.height, got.out)
		}
	}

	for _, args := range []map[string]any{{"asset_id": long, "size": "phone"}, {"asset_id": long, "size": "phone", "full_page": false}} {
		got, refusal := capture2980(t, c, args)
		if refusal != "" || len(got.pics) != 1 || got.pics[0].Bounds() != image.Rect(0, 0, 390, 844) {
			t.Errorf("without full_page: %s %v", refusal, got.out)
		}
	}
}

// TestIssue3066_PastTheBoundIsSaid: a page longer than 20 pictures returns 20,
// and says how far down they stopped.
func TestIssue3066_PastTheBoundIsSaid(t *testing.T) {
	c := connectAs(t, keyOwner2892)
	const height = maxPictures3066*partHeight3066 + 5000
	got, refusal := capture2980(t, c, map[string]any{"asset_id": save2980(t, c, "acc-3066-endless", tall3066(height)), "size": "phone", "full_page": true})
	if refusal != "" {
		t.Fatal(refusal)
	}
	end := covers3066(t, "past the bound", got.pictures(), got.pics)
	if len(got.pics) != maxPictures3066 || end != maxPictures3066*partHeight3066 || got.out["cut_off"] != true {
		t.Errorf("%d pictures reach %d px, cut_off %v", len(got.pics), end, got.out["cut_off"])
	}
	if said := asJSON(got.out); !strings.Contains(said, fmt.Sprintf("stops %d px down a page %d px long", end, height)) {
		t.Errorf("no note says where the capture stopped: %s", said)
	}
}

// TestIssue3066_APartIsNeverTheWhole: full_page with an argument that asks for
// a part of the page is refused, naming both.
func TestIssue3066_APartIsNeverTheWhole(t *testing.T) {
	c := connectAs(t, keyOwner2892)
	id := save2980(t, c, "acc-3066-refused", tall3066(1500))
	s := site2949(t, keyOwner2604)
	owner := connectAs(t, keyOwner2604)
	clip := map[string]any{"x": 0, "y": 0, "width": 100, "height": 100}
	for _, tc := range []struct {
		field string
		value any
	}{{"clip", clip}, {"clip_selector", ".hero"}, {"slide", 1}, {"slide", "all"}} {
		if _, refusal := capture2980(t, c, map[string]any{"asset_id": id, "full_page": true, tc.field: tc.value}); !strings.Contains(refusal, "full_page or "+tc.field) {
			t.Errorf("an asset with %s %v: %q", tc.field, tc.value, refusal)
		}
		if tc.field == "slide" {
			continue // a site's page has no slides
		}
		if _, refusal := capture2949(t, owner, map[string]any{"site": s.name, "full_page": true, tc.field: tc.value}); !strings.Contains(refusal, "full_page or "+tc.field) {
			t.Errorf("a site's page with %s: %q", tc.field, refusal)
		}
	}
}

// TestIssue3066_ALongSitePageIsCoveredTheSameWay, each picture filed when the
// caller names a folder.
func TestIssue3066_ALongSitePageIsCoveredTheSameWay(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3066-")
	owner := connectAs(t, keyOwner2604)
	owner.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": []map[string]any{{"path": "index.html", "content": tall3066(12000)}}})
	got, refusal := captureSite3066(t, owner, map[string]any{
		"site": s.name, "size": "phone", "full_page": true,
		"resource": map[string]any{"path": "captures3066-" + unique1579(), "filename": "home.png"},
	})
	if refusal != "" {
		t.Fatal(refusal)
	}
	if end := covers3066(t, "a site's page", got.pictures(), got.pics); len(got.pics) != 3 || end != 12000 || !greenFoot3066(got.pics[2]) {
		t.Errorf("%d pictures reach %d px: %v", len(got.pics), end, got.out)
	}
	filed, _ := got.out["resources"].([]any)
	if len(filed) != 3 {
		t.Errorf("%d of 3 pictures are filed: %v", len(filed), got.out)
	}
	for _, f := range filed {
		one, _ := f.(map[string]any)
		owner.call("manage_resource", map[string]any{"action": "delete", "reference": one["reference"]})
	}
}

// captureSite3066 is manage_site capture with every picture it returns.
func captureSite3066(t *testing.T, c *client, args map[string]any) (captured2980, string) {
	t.Helper()
	args["command"] = "capture"
	return captureWith2980(t, c, "manage_site", args)
}

// TestIssue3066_SeveralPicturesAreOneCapture: one person's calls on one
// replica return 60 pictures, more than the 40 captures a minute the dev stack
// allows one person (dev/platform.yaml, sites.captures_per_minute), and none
// is refused.
func TestIssue3066_SeveralPicturesAreOneCapture(t *testing.T) {
	c := connectAs(t, keyOwner2892)
	id := save2980(t, c, "acc-3066-counted", tall3066(maxPictures3066*partHeight3066))
	one := connectAt(t, replicas(t)[0].base, keyOwner2892)
	for i := range 3 {
		got, refusal := capture2980(t, one, map[string]any{"asset_id": id, "size": "phone", "full_page": true})
		if refusal != "" || len(got.pics) != maxPictures3066 {
			t.Fatalf("call %d: %s, %d pictures", i+1, refusal, len(got.pics))
		}
	}
}
