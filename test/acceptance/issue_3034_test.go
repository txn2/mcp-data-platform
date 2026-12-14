//go:build integration

package acceptance

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3034: a capture of a path whose fragment names a part of the
// page shows the screen a person sees there, where it used to answer a blank
// picture, and full_page still starts at the top of the page.
//
// Wire forms: manage_site capture takes site, environment, path and size as
// strings, full_page as a boolean and steps as an array of objects; path is sent
// with a fragment naming a part of the page, with one naming nothing, and with
// none. POST /api/v1/portal/sites/{site}/environments/{environment}/capture
// takes path and size as strings and full_page as a boolean in a JSON body, as
// the portal's Capture panel sends it.

// page3034 is a red block taller than a screen, then #mid: 300 pixels of green
// above blue, so the screen at #mid is not one colour. Its button is below that.
const page3034 = `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1">
<style>body{margin:0}</style></head><body>
<div style="height:1500px;background:rgb(220,0,0)"></div>
<div id="mid" style="height:300px;background:rgb(0,170,0)"></div>
<div style="height:1500px;background:rgb(0,0,220)"><button id="go" style="margin-top:900px">Go</button></div>
</body></html>`

func site3034(t *testing.T) *site2604 {
	t.Helper()
	s := newSite2604(t, keyOwner2604, "acc3034-")
	connectAs(t, keyOwner2604).call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": []map[string]any{
		{"path": "index.html", "content": page3034},
	}})
	return s
}

// block3034 is which block a point of a picture is in, "" for none: a blank
// picture is in none.
func block3034(got seen2949, x, y int) string {
	p := got.at(x, y)
	switch {
	case p.R > 200 && p.G < 40 && p.B < 40:
		return "red"
	case p.G > 150 && p.R < 40 && p.B < 40:
		return "green"
	case p.B > 200 && p.R < 40 && p.G < 40:
		return "blue"
	}
	return ""
}

// want3034 checks the blocks a picture shows at 100 pixels down and at 600.
func want3034(t *testing.T, what string, got seen2949, upper, lower string) {
	t.Helper()
	if u, l := block3034(got, 20, 100), block3034(got, 20, 600); u != upper || l != lower {
		t.Errorf("%s shows %q above %q, not %q above %q", what, u, l, upper, lower)
	}
}

// TestIssue3034_ACaptureShowsWhereTheFragmentScrolls is the ticket's
// reproduction, at desktop and phone size: the screen at #mid is green above
// blue, so the picture of a target below the first screen is not uniform. With
// no fragment, or one that names nothing, it is the top of the page.
func TestIssue3034_ACaptureShowsWhereTheFragmentScrolls(t *testing.T) {
	s := site3034(t)
	c := connectAs(t, keyOwner2604)
	for _, size := range []string{"desktop", "phone"} {
		for _, tc := range []struct{ path, upper, lower string }{
			{"/#mid", "green", "blue"},
			{"/", "red", "red"},
			{"/#nothing-here", "red", "red"},
		} {
			got, refusal := capture2949(t, c, map[string]any{"site": s.name, "environment": "dev", "path": tc.path, "size": size})
			if refusal != "" {
				t.Fatalf("capturing %s at %s: %s", tc.path, size, refusal)
			}
			want3034(t, tc.path+" at "+size, got, tc.upper, tc.lower)
		}
	}
}

// TestIssue3034_AFullPageStartsAtTheTop: full_page draws the whole page from its
// top whatever the fragment, and its part below the first screen is drawn.
func TestIssue3034_AFullPageStartsAtTheTop(t *testing.T) {
	s := site3034(t)
	c := connectAs(t, keyOwner2604)
	for _, size := range []string{"desktop", "phone"} {
		got, refusal := capture2949(t, c, map[string]any{"site": s.name, "path": "/#mid", "size": size, "full_page": true})
		if refusal != "" {
			t.Fatalf("capturing the whole page at %s: %s", size, refusal)
		}
		want3034(t, "the whole page at "+size, got, "red", "red")
		if h := got.img.Bounds().Dy(); h != 3300 {
			t.Errorf("the whole page at %s is %d pixels tall, not 3300", size, h)
		}
		if g, b := block3034(got, 20, 1650), block3034(got, 20, 2000); g != "green" || b != "blue" {
			t.Errorf("the whole page at %s shows %q at 1650 and %q at 2000, not green and blue", size, g, b)
		}
	}
}

// TestIssue3034_StepsLeaveTheScreenAtTheFragment: a step that scrolls to what it
// clicks leaves the picture where the fragment put it.
func TestIssue3034_StepsLeaveTheScreenAtTheFragment(t *testing.T) {
	s := site3034(t)
	got, refusal := capture2949(t, connectAs(t, keyOwner2604), map[string]any{"site": s.name, "path": "/#mid", "steps": []map[string]any{{"click": "#go"}}})
	if refusal != "" {
		t.Fatalf("capturing after a step: %s", refusal)
	}
	want3034(t, "/#mid after a click further down", got, "green", "blue")
}

// TestIssue3034_APersonCapturesAFragmentInThePortal: the portal's Capture
// answers the same two pictures.
func TestIssue3034_APersonCapturesAFragmentInThePortal(t *testing.T) {
	s := site3034(t)
	for _, tc := range []struct {
		full         bool
		upper, lower string
	}{{false, "green", "blue"}, {true, "red", "red"}} {
		status, out := s.rest(t, keyOwner2604, http.MethodPost, "/environments/dev/capture", map[string]any{"path": "/#mid", "size": "phone", "full_page": tc.full})
		if status != http.StatusOK {
			t.Fatalf("the portal capture answered %d %v", status, out)
		}
		pic, _ := out["image"].(string)
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(pic, "data:image/png;base64,"))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		want3034(t, "the portal capture of /#mid", seen2949{img: img}, tc.upper, tc.lower)
	}
}
