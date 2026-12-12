//go:build integration

package acceptance

import (
	"encoding/base64"
	"os"
	"testing"
)

// Acceptance for #3028: a captured page runs in a secure context, as it does
// for every visitor over https, so Web Crypto and the other secure-context
// features are there; captures of pages that use none draw as before; and
// nothing one capture's page leaves (a service worker, storage) reaches the
// next.
//
// Wire forms: manage_site capture takes site and path as strings, and size as
// the string phone and left out; manage_asset capture takes asset_id as a
// string. Each is sent as literal tools/call params.

// secure3028 paints its band green when it runs in a secure context with Web
// Crypto, red when it does not, and writes what it found into the page.
const secure3028 = `<!doctype html><html><head><style>body{margin:0}#band{height:300px;background:rgb(220,0,0);font:30px sans-serif}</style></head>
<body><div id="band"></div><script>
var b = document.getElementById("band");
b.textContent = (typeof crypto.subtle) + " " + (window.isSecureContext ? "secure" : "insecure");
if (typeof crypto.subtle === "object" && window.isSecureContext) { b.style.background = "rgb(0,170,0)"; }
</script></body></html>`

// leaver3028 registers a service worker and writes storage; finder3028 paints
// red when either is there for it.
const (
	leaver3028 = `<!doctype html><html><head><style>body{margin:0}#band{height:300px;background:rgb(0,0,200)}</style></head>
<body><div id="band"></div><script>
localStorage.setItem("acc3028", "left");
document.cookie = "acc3028=left; Secure; path=/";
if (navigator.serviceWorker) { navigator.serviceWorker.register("/sw.js").catch(function(){}); }
</script></body></html>`
	finder3028 = `<!doctype html><html><head><style>body{margin:0}#band{height:300px;background:rgb(0,170,0)}</style></head>
<body><div id="band"></div><script>
var left = localStorage.getItem("acc3028") || document.cookie.indexOf("acc3028") >= 0 || (navigator.serviceWorker && navigator.serviceWorker.controller);
if (left) { document.getElementById("band").style.background = "rgb(220,0,0)"; }
</script></body></html>`
	worker3028 = `self.addEventListener("fetch", function(e){ e.respondWith(new Response("<body style='background:rgb(220,0,0)'>", {headers: {"Content-Type": "text/html"}})); });`
	// styled3028 is a page of relative links: a stylesheet, an image and a
	// font, each the site's own.
	styled3028 = `<!doctype html><html><head><link rel="stylesheet" href="css/site.css"></head>
<body><div id="band">Band</div><img src="img/blue.png" style="display:block;width:100px;height:100px"></body></html>`
	css3028 = `@font-face{font-family:Acc;src:url(../f.woff2)}body{margin:0;font-family:Acc}#band{height:200px;background:rgb(0,170,0)}`
)

// green3028 reports whether the point is the green the pages paint.
func green3028(got seen2949, x, y int) bool {
	p := got.at(x, y)
	return p.G > 150 && p.R < 40 && p.B < 40
}

func site3028(t *testing.T) *site2604 {
	t.Helper()
	font, err := os.ReadFile("testdata/issue_2062_font.woff2")
	if err != nil {
		t.Fatal(err)
	}
	s := newSite2604(t, keyOwner2604, "acc3028-")
	connectAs(t, keyOwner2604).call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": []map[string]any{
		{"path": "index.html", "content": secure3028},
		{"path": "leave/index.html", "content": leaver3028},
		{"path": "find/index.html", "content": finder3028},
		{"path": "sw.js", "content": worker3028},
		{"path": "styled/index.html", "content": styled3028},
		{"path": "styled/css/site.css", "content": css3028},
		{"path": "styled/img/blue.png", "content": solid2949(t), "encoding": "base64"},
		{"path": "styled/f.woff2", "content": base64.StdEncoding.EncodeToString(font), "encoding": "base64"},
	}})
	return s
}

// TestIssue3028_ASitePageHasWebCrypto is the first two criteria: a page that
// writes typeof crypto.subtle draws "object", and one that checks
// isSecureContext does not draw "insecure", at both sizes.
func TestIssue3028_ASitePageHasWebCrypto(t *testing.T) {
	s := site3028(t)
	c := connectAs(t, keyOwner2604)
	for _, args := range []map[string]any{
		{"site": s.name, "path": "/"},
		{"site": s.name, "path": "/", "size": "phone"},
	} {
		got, refusal := capture2949(t, c, args)
		if refusal != "" {
			t.Fatalf("capturing the page: %s", refusal)
		}
		if !green3028(got, 10, 250) {
			t.Errorf("size %v: the page drew its insecure fallback (%v)", args["size"], got.at(10, 250))
		}
	}
}

// TestIssue3028_ExistingPagesDrawAsBefore is the third criterion: relative
// links, a stylesheet, an image and a font still load.
func TestIssue3028_ExistingPagesDrawAsBefore(t *testing.T) {
	s := site3028(t)
	got, refusal := capture2949(t, connectAs(t, keyOwner2604), map[string]any{"site": s.name, "path": "/styled/"})
	if refusal != "" {
		t.Fatalf("capturing the styled page: %s", refusal)
	}
	if failed := got.failed(); failed != "[]" {
		t.Errorf("files did not load: %s", failed)
	}
	if !green3028(got, 300, 150) {
		t.Errorf("the relative stylesheet was not applied: %v", got.at(300, 150))
	}
	if p := got.at(50, 250); p.B < 200 || p.R > 40 {
		t.Errorf("the relative image was not drawn: %v", p)
	}
}

// TestIssue3028_NothingAPageLeavesReachesTheNextCapture is the threat
// model's: a page that registers a service worker and writes storage and a
// cookie leaves nothing the next capture of the same site sees.
func TestIssue3028_NothingAPageLeavesReachesTheNextCapture(t *testing.T) {
	s := site3028(t)
	c := connectAs(t, keyOwner2604)
	if _, refusal := capture2949(t, c, map[string]any{"site": s.name, "path": "/leave/"}); refusal != "" {
		t.Fatalf("capturing the page that leaves things: %s", refusal)
	}
	got, refusal := capture2949(t, c, map[string]any{"site": s.name, "path": "/find/"})
	if refusal != "" {
		t.Fatalf("capturing the page that looks for them: %s", refusal)
	}
	if !green3028(got, 10, 250) {
		t.Errorf("the second capture saw what the first left: %v", got.at(10, 250))
	}
}

// TestIssue3028_AnAssetCaptureHasWebCrypto is the fourth criterion:
// manage_asset capture of an HTML asset that reads crypto.subtle draws it as
// available.
func TestIssue3028_AnAssetCaptureHasWebCrypto(t *testing.T) {
	c := connectAs(t, keyOwner2892)
	id := save2980(t, c, "acc-3028-crypto", secure3028)
	got, refusal := capture2980(t, c, map[string]any{"asset_id": id})
	if refusal != "" {
		t.Fatalf("capturing the asset: %s", refusal)
	}
	if len(got.pics) != 1 {
		t.Fatalf("got %d pictures", len(got.pics))
	}
	if !green3028(seen2949{img: got.pics[0]}, 10, 250) {
		t.Errorf("the asset drew its insecure fallback: %v", seen2949{img: got.pics[0]}.at(10, 250))
	}
}
