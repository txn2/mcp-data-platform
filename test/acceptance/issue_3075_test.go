//go:build integration

package acceptance

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3075: a capture at a width and height of the caller's
// choosing, drawn where its steps leave the page, saying how far down that
// is, and listing the files it loaded with no token in their addresses.
//
// Wire forms: manage_site capture and manage_asset capture take width and
// height as integers, keep_scroll and loaded as the booleans true and false
// and left out, size as a string and sizes as an array of strings, and steps
// as a list of objects ({"click": "#foot"}); each is sent as literal
// tools/call params. POST /api/v1/portal/sites/{site}/environments/{environment}/capture
// takes path as a string and width as an integer in a JSON body.

// siteCapture3075 is manage_site capture with every picture it returns.
func siteCapture3075(t *testing.T, c *client, args map[string]any) (captured2980, string) {
	t.Helper()
	args["command"] = "capture"
	return captureWith2980(t, c, "manage_site", args)
}

// site3075 is a site of the owner's publishing files.
func site3075(t *testing.T, prefix string, files ...map[string]any) *site2604 {
	t.Helper()
	s := newSite2604(t, keyOwner2604, prefix)
	connectAs(t, keyOwner2604).call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": files})
	return s
}

func green3075(img image.Image, x, y int) bool {
	c, _ := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
	return c.G > 150 && c.R < 40
}

// breakpoint3075 is a page whose sidebar shows from 1100 px.
const breakpoint3075 = `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1">
<style>body{margin:0;background:rgb(220,0,0)}#side{display:none;width:200px;height:100vh;background:rgb(0,170,0)}
@media (min-width:1100px){#side{display:block}}</style></head><body><div id="side">Sidebar</div></body></html>`

// TestIssue3075_ASidebarAppearsFromItsBreakpoint: the sidebar is in a capture
// 1100 px wide and not in one 1099 px wide, and a height draws the screen that
// tall.
func TestIssue3075_ASidebarAppearsFromItsBreakpoint(t *testing.T) {
	s := site3075(t, "acc3075-bp-", map[string]any{"path": "index.html", "content": breakpoint3075})
	owner := connectAs(t, keyOwner2604)
	for _, c := range []struct {
		width, height int
		side          bool
	}{{1100, 0, true}, {1099, 0, false}, {1100, 600, true}} {
		args := map[string]any{"site": s.name, "width": c.width}
		if c.height > 0 {
			args["height"] = c.height
		}
		got, refusal := siteCapture3075(t, owner, args)
		if refusal != "" {
			t.Fatalf("width %d: %s", c.width, refusal)
		}
		img := got.pics[0]
		wantHeight := map[bool]int{true: c.height, false: 800}[c.height > 0]
		if img.Bounds().Dx() != c.width || img.Bounds().Dy() != wantHeight {
			t.Errorf("width %d height %d: the picture is %v", c.width, c.height, img.Bounds())
		}
		if green3075(img, 50, 100) != c.side {
			t.Errorf("width %d: the sidebar shown is %v, want %v", c.width, !c.side, c.side)
		}
		if got.out["size"] != fmt.Sprintf("%dpx", c.width) {
			t.Errorf("width %d: the size is said as %v", c.width, got.out["size"])
		}
	}
}

// TestIssue3075_APersonSetsTheWidthInThePortal: the portal's route draws the
// page at the width a person typed.
func TestIssue3075_APersonSetsTheWidthInThePortal(t *testing.T) {
	s := site3075(t, "acc3075-portal-", map[string]any{"path": "index.html", "content": breakpoint3075})
	for width, side := range map[int]bool{1100: true, 1099: false} {
		status, out := rest2559(t, keyOwner2604, http.MethodPost, s.path("/environments/dev/capture"), map[string]any{"path": "/", "width": width})
		want2559(t, "capturing at a width", status, http.StatusOK, out)
		img := dataImage3075(t, out["image"])
		if img.Bounds().Dx() != width || green3075(img, 50, 100) != side {
			t.Errorf("width %d: the picture is %v with the sidebar %v", width, img.Bounds(), !side)
		}
	}
}

// dataImage3075 decodes a picture the portal's route answered as a data URL.
func dataImage3075(t *testing.T, v any) image.Image {
	t.Helper()
	raw, _ := v.(string)
	_, b64, ok := strings.Cut(raw, ";base64,")
	data, err := base64.StdEncoding.DecodeString(b64)
	if !ok || err != nil {
		t.Fatalf("the picture is no data URL: %.60s", raw)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("the picture: %v", err)
	}
	return img
}

// TestIssue3075_AScreenOutOfBoundsIsRefusedNamingItsLimits: a width or a
// height out of bounds is refused naming the bounds, and a width with a size
// naming both, on a site and on an asset.
func TestIssue3075_AScreenOutOfBoundsIsRefusedNamingItsLimits(t *testing.T) {
	s := site3075(t, "acc3075-bounds-", map[string]any{"path": "index.html", "content": breakpoint3075})
	owner := connectAs(t, keyOwner2604)
	asset := save2980(t, owner, "acc-3075-bounds", breakpoint3075)
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"width": 319}, "from 320 to 2560"},
		{map[string]any{"width": 2561}, "from 320 to 2560"},
		{map[string]any{"width": 1100, "height": 479}, "from 480 to 2000"},
		{map[string]any{"width": 1100, "height": 2001}, "from 480 to 2000"},
		{map[string]any{"width": 1100, "size": "phone"}, "give size or width, not both"},
	} {
		site := map[string]any{"site": s.name}
		for k, v := range c.args {
			site[k] = v
		}
		if _, refusal := siteCapture3075(t, owner, site); !strings.Contains(refusal, c.want) {
			t.Errorf("manage_site %v: refused %q, want it to say %q", c.args, refusal, c.want)
		}
		onAsset := map[string]any{"asset_id": asset}
		for k, v := range c.args {
			onAsset[k] = v
		}
		if _, refusal := capture2980(t, owner, onAsset); !strings.Contains(refusal, c.want) {
			t.Errorf("manage_asset %v: refused %q, want it to say %q", c.args, refusal, c.want)
		}
	}
	if _, refusal := siteCapture3075(t, owner, map[string]any{"site": s.name, "width": 1100, "sizes": []any{"phone"}}); !strings.Contains(refusal, "give sizes or width, not both") {
		t.Errorf("width with sizes: %q", refusal)
	}
}

// long3075 is a page 6,000 px long: red at its top, green at its foot, with a
// link near the foot to the foot's section.
const long3075 = `<!doctype html><html><head><style>body{margin:0}#top{height:5000px;background:rgb(220,0,0)}
#foot{height:1000px;background:rgb(0,170,0)}a{display:block;padding:8px}</style></head>
<body><div id="top"></div><div id="foot"><div style="height:850px"></div><a id="more" href="#foot">More</a></div></body></html>`

// TestIssue3075_KeepScrollDrawsWhereTheStepsLeaveThePage: a click on a link
// near the foot of a 6,000 px page draws that part of the page with
// keep_scroll and the top without, and scroll_y says how far down the click
// left the page in both.
func TestIssue3075_KeepScrollDrawsWhereTheStepsLeaveThePage(t *testing.T) {
	s := site3075(t, "acc3075-scroll-", map[string]any{"path": "index.html", "content": long3075})
	owner := connectAs(t, keyOwner2604)
	click := []any{map[string]any{"click": "#more"}}
	for _, c := range []struct {
		keep any
		foot bool
	}{{true, true}, {false, false}, {nil, false}} {
		args := map[string]any{"site": s.name, "size": "desktop", "steps": click}
		if c.keep != nil {
			args["keep_scroll"] = c.keep
		}
		got, refusal := siteCapture3075(t, owner, args)
		if refusal != "" {
			t.Fatalf("keep_scroll %v: %s", c.keep, refusal)
		}
		if y, _ := got.out["scroll_y"].(float64); y <= 0 {
			t.Errorf("keep_scroll %v: scroll_y is %v, want where the click left the page", c.keep, got.out["scroll_y"])
		}
		if green3075(got.pics[0], 640, 400) != c.foot {
			t.Errorf("keep_scroll %v: the picture shows the foot %v, want %v", c.keep, !c.foot, c.foot)
		}
	}
	got, refusal := siteCapture3075(t, owner, map[string]any{"site": s.name})
	if refusal != "" {
		t.Fatal(refusal)
	}
	if y, ok := got.out["scroll_y"].(float64); !ok || y != 0 {
		t.Errorf("without steps scroll_y is %v, want 0 and always answered", got.out["scroll_y"])
	}
}

// srcset3075 is a picture of three widths that a phone and a desktop choose
// between differently.
const srcset3075 = `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"></head><body style="margin:0">
<img class="hero" srcset="/hero-400.png 400w, /hero-800.png 800w, /hero-1600.png 1600w" sizes="(max-width: 600px) 100px, 1280px" src="/hero-400.png" alt="Hero" style="display:block;width:100%"></body></html>`

// TestIssue3075_EachScreenListsTheFileItsPictureChose: with loaded, a phone
// and a desktop each list the files the page loaded with their status, and a
// different file chosen from the same srcset; without it nothing is listed.
func TestIssue3075_EachScreenListsTheFileItsPictureChose(t *testing.T) {
	blue := solid2949(t)
	s := site3075(t, "acc3075-srcset-", map[string]any{"path": "index.html", "content": srcset3075},
		map[string]any{"path": "hero-400.png", "content": blue, "encoding": "base64"},
		map[string]any{"path": "hero-800.png", "content": blue, "encoding": "base64"},
		map[string]any{"path": "hero-1600.png", "content": blue, "encoding": "base64"})
	owner := connectAs(t, keyOwner2604)
	got, refusal := siteCapture3075(t, owner, map[string]any{"site": s.name, "sizes": []any{"phone", "desktop"}, "loaded": true})
	if refusal != "" {
		t.Fatal(refusal)
	}
	chose := map[string]string{}
	for _, p := range got.pictures() {
		loaded, _ := p["loaded"].(map[string]any)
		images, _ := loaded["images"].([]any)
		files := asJSON(loaded["files"])
		if len(images) == 0 || !strings.Contains(files, `"status":200`) || !strings.Contains(files, `"url":"/"`) {
			t.Errorf("%v: the files loaded are not listed: %v", p["size"], loaded)
			continue
		}
		first, _ := images[0].(map[string]any)
		chose[fmt.Sprint(p["size"])], _ = first["url"].(string)
	}
	if !strings.HasSuffix(chose["phone"], "/hero-400.png") || !strings.HasSuffix(chose["desktop"], "/hero-1600.png") {
		t.Errorf("the phone and the desktop chose %v", chose)
	}
	for _, loaded := range []any{false, nil} {
		args := map[string]any{"site": s.name}
		if loaded != nil {
			args["loaded"] = loaded
		}
		got, refusal := siteCapture3075(t, owner, args)
		if _, listed := got.out["loaded"]; refusal != "" || listed {
			t.Errorf("loaded %v: %s %v", loaded, refusal, got.out["loaded"])
		}
	}
}

// refToken3075 finds a declared reference's token in a served document.
var refToken3075 = regexp.MustCompile(`/portal/refs/[^/"]+/([^"?/]+)`)

// TestIssue3075_ListedAddressesCarryNoToken: the files an asset loaded are
// listed without the token its declared reference is served under and without
// any query value, and neither reaches the audit rows of the capture.
func TestIssue3075_ListedAddressesCarryNoToken(t *testing.T) {
	const query = "acc3075-signature"
	owner := connectAs(t, keyOwner2892)
	ref := dataAsset1875(t, owner, fmt.Sprintf("%d", time.Now().UnixNano()))
	out := owner.call("save_asset", map[string]any{
		"name": "acc-3075-refs-" + unique1579(), "content_type": "text/html", "references": []any{ref},
		"content": `<!doctype html><html><body><img src="/x.png?sig=` + query + `" alt="x"><script>fetch("` + ref + `")</script></body></html>`,
	})
	id, _ := out["asset_id"].(string)
	if id == "" {
		t.Fatalf("save_asset: %v", out)
	}
	deleteAfter1875(t, owner, id)
	status, _, served := issue1983Get(t, "/api/v1/portal/assets/"+id+"/content", owner.apiKey)
	m := refToken3075.FindSubmatch(served)
	if status != http.StatusOK || m == nil {
		t.Fatalf("the served document carries no reference token: %d %.300s", status, served)
	}
	token := string(m[1])

	since := time.Now().Add(-time.Second)
	got, refusal := capture2980(t, owner, map[string]any{"asset_id": id, "loaded": true})
	if refusal != "" {
		t.Fatal(refusal)
	}
	said := asJSON(got.out)
	if !strings.Contains(said, "/portal/refs/…") || !strings.Contains(said, "sig=") {
		t.Errorf("the reference and the file it asked for are not listed: %s", said)
	}
	for _, secret := range []string{token, query} {
		if strings.Contains(said, secret) {
			t.Errorf("the answer repeats %q", secret)
		}
		var rows int
		_ = devDB(t).QueryRowContext(t.Context(), `SELECT count(*) FROM audit_logs a WHERE a.timestamp >= $1 AND a.tool_name = 'manage_asset' AND row_to_json(a)::text LIKE $2`, since, "%"+secret+"%").Scan(&rows)
		if rows != 0 {
			t.Errorf("%d audit rows of the capture hold %q", rows, secret)
		}
	}
}
