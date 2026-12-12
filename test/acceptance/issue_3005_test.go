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

// Acceptance for #3005: manage_site capture loads a page at the path, query
// and fragment given, so a single-page application's inner screen can be
// captured, and a fragment never takes the page to another host.
//
// Wire forms: manage_site capture takes site, environment, path and size as
// strings; path is sent with a fragment, with a query and a fragment, with a
// fragment holding a whole https address, and with none. POST
// /api/v1/portal/sites/{site}/environments/{environment}/capture takes path and
// size as strings in a JSON body, path with a fragment.

// page3005 shows "Orders" on green for #/orders and "Home" on red otherwise,
// as a hash-routed application does; a fragment holding an address is shown
// as Home too, and the page never fetches or opens it.
const page3005 = `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1">
<style>body{margin:0}#screen{height:800px;font:40px sans-serif}</style></head>
<body><div id="screen"></div>
<script>var orders = location.hash.indexOf("#/orders") === 0;
var s = document.getElementById("screen");
s.textContent = orders ? "Orders" : "Home";
s.style.background = orders ? "rgb(0,170,0)" : "rgb(220,0,0)";</script></body></html>`

// Screens a capture can show, by the colour below the screen's name.
const (
	screenOrders3005 = "Orders"
	screenHome3005   = "Home"
)

func site3005(t *testing.T) *site2604 {
	t.Helper()
	s := newSite2604(t, keyOwner2604, "acc3005-")
	connectAs(t, keyOwner2604).call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": []map[string]any{
		{"path": "index.html", "content": page3005},
		{"path": "app/index.html", "content": page3005},
	}})
	return s
}

// screen3005 is which screen a capture shows, "" for neither. The colour is
// read below the line the name is written on, where no letter is drawn.
func screen3005(got seen2949) string {
	p := got.at(20, 400)
	switch {
	case p.G > 150 && p.R < 40:
		return screenOrders3005
	case p.R > 200 && p.G < 40:
		return screenHome3005
	}
	return ""
}

// TestIssue3005_ACaptureShowsTheScreenTheFragmentNames is the ticket's first
// two criteria: "/#/orders" draws the Orders screen and echoes the fragment in
// path, at phone and desktop width and with a query; "/" still draws Home.
func TestIssue3005_ACaptureShowsTheScreenTheFragmentNames(t *testing.T) {
	s := site3005(t)
	c := connectAs(t, keyOwner2604)
	for _, tc := range []struct {
		args   map[string]any
		path   string
		screen string
	}{
		{map[string]any{"site": s.name, "path": "/#/orders"}, "/#/orders", screenOrders3005},
		{map[string]any{"site": s.name, "environment": "dev", "path": "/app/?tab=2#/orders/42", "size": "phone"}, "/app/?tab=2#/orders/42", screenOrders3005},
		{map[string]any{"site": s.name, "path": "/"}, "/", screenHome3005},
	} {
		got, refusal := capture2949(t, c, tc.args)
		if refusal != "" {
			t.Fatalf("capturing %v: %s", tc.args["path"], refusal)
		}
		if got.out["path"] != tc.path || got.out["status"] != float64(http.StatusOK) {
			t.Errorf("capturing %v answered path %v status %v", tc.args["path"], got.out["path"], got.out["status"])
		}
		if shown := screen3005(got); shown != tc.screen {
			t.Errorf("capturing %v shows %q, not %q", tc.args["path"], shown, tc.screen)
		}
	}
}

// TestIssue3005_AFragmentHoldingAnAddressStaysOnTheSite is the third
// criterion and the threat model's: "/#https://example.com" is drawn as the
// site's own page (Home, answered 200, nothing asked of example.com), the fragment echoed,
// and nothing is loaded from example.com; a path naming another host is still
// refused.
func TestIssue3005_AFragmentHoldingAnAddressStaysOnTheSite(t *testing.T) {
	s := site3005(t)
	c := connectAs(t, keyOwner2604)
	got, refusal := capture2949(t, c, map[string]any{"site": s.name, "path": "/#https://example.com"})
	if refusal != "" {
		t.Fatalf("capturing a fragment holding an address: %s", refusal)
	}
	if shown := screen3005(got); shown != screenHome3005 || got.out["path"] != "/#https://example.com" || got.out["status"] != float64(http.StatusOK) {
		t.Errorf("a fragment holding an address shows %q at %v answering %v", shown, got.out["path"], got.out["status"])
	}
	if failed := got.failed(); strings.Contains(failed, "example.com") {
		t.Errorf("the capture asked example.com for something: %s", failed)
	}
	for _, path := range []string{"//example.com/#/orders", "https://example.com/#/orders"} {
		if _, refusal := capture2949(t, c, map[string]any{"site": s.name, "path": path}); !strings.Contains(refusal, "path is a path of the site") {
			t.Errorf("capturing %s: %q", path, refusal)
		}
	}
}

// TestIssue3005_APersonCapturesAFragmentInThePortal: the portal's capture
// route takes the same path, fragment kept.
func TestIssue3005_APersonCapturesAFragmentInThePortal(t *testing.T) {
	s := site3005(t)
	status, got := s.rest(t, keyOwner2604, http.MethodPost, "/environments/dev/capture", map[string]any{"path": "/#/orders", "size": "desktop"})
	if status != http.StatusOK || got["path"] != "/#/orders" {
		t.Fatalf("the portal capture answered %d %v", status, got["path"])
	}
	pic, _ := got["image"].(string)
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(pic, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if shown := screen3005(seen2949{img: img}); shown != screenOrders3005 {
		t.Errorf("the portal capture of /#/orders shows %q", shown)
	}
}
