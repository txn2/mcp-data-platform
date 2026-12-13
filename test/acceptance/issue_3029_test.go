//go:build integration

package acceptance

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/image/webp"
)

// Acceptance for #3029: a capture is drawn dark, cropped to an element or a
// region, at a width, in png, jpeg or webp, and after steps taken on the page;
// the picture is filed in the format and size asked; the text a fill step
// types is never repeated or stored.
//
// Wire forms: manage_site capture takes site and path as strings;
// color_scheme as the string dark and light and left out; clip_selector as a
// string; clip as an object of four numbers; output_width and quality as
// integers; format as the strings png, jpeg and webp; steps as an array of
// objects in both forms the schema admits, the shorthand ({"click": ".x"},
// {"fill": "#q", "value": "..."}, {"wait_for": ".y"}) and the long form
// ({"action": "click", "selector": ".x"}); resource as an object. manage_asset
// capture takes asset_id as a string with color_scheme, clip_selector and
// format as strings. POST .../environments/{environment}/capture takes the same
// options in a JSON body. Each is sent as literal params.

// page3029 is white, black in dark mode, with a green hero 600 by 300, a box
// that turns purple once "orders" is typed in its field, and a blue menu 400
// by 200 that appears 300 ms after its button is clicked.
const page3029 = `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1">
<style>body{margin:0;background:#fff}@media (prefers-color-scheme: dark){body{background:#000}}
#top{height:100px}.hero{width:600px;height:300px;background:rgb(0,170,0)}
#result{width:200px;height:100px;background:rgb(220,0,0)}.menu{display:none;width:400px;height:200px;background:rgb(0,0,220)}</style></head>
<body><div id="top"></div><div class="hero"></div>
<input id="search"><button id="open">Menu</button>
<div id="result"></div><div class="menu"></div>
<script>
document.getElementById("search").addEventListener("input", function(e){
  document.getElementById("result").style.background = e.target.value === "orders" ? "rgb(128,0,128)" : "rgb(220,0,0)";
});
document.getElementById("open").addEventListener("click", function(){
  setTimeout(function(){ document.querySelector(".menu").style.display = "block"; }, 300);
});
</script></body></html>`

// secret3029 is the text a fill step types that must reach nothing.
const secret3029 = "acc3029-typed-value-never-stored"

// pic3029 is one capture's answer: its JSON and its picture as decoded.
type pic3029 struct {
	out  map[string]any
	img  image.Image
	mime string
}

func (p pic3029) at(x, y int) color.NRGBA {
	c, _ := color.NRGBAModel.Convert(p.img.At(x, y)).(color.NRGBA)
	return c
}

func (p pic3029) size() (int, int) {
	b := p.img.Bounds()
	return b.Dx(), b.Dy()
}

// decode3029 decodes a picture of any format capture answers in.
func decode3029(t *testing.T, mime string, raw []byte) image.Image {
	t.Helper()
	var img image.Image
	var err error
	switch mime {
	case "image/png":
		img, err = png.Decode(bytes.NewReader(raw))
	case "image/jpeg":
		img, err = jpeg.Decode(bytes.NewReader(raw))
	case "image/webp":
		img, err = webp.Decode(bytes.NewReader(raw))
	default:
		t.Fatalf("a picture of type %q", mime)
	}
	if err != nil {
		t.Fatalf("decoding the %s picture: %v", mime, err)
	}
	return img
}

func capture3029(t *testing.T, c *client, tool string, args map[string]any) (pic3029, string) {
	t.Helper()
	if tool == "manage_site" {
		args["command"] = "capture"
	} else {
		args["action"] = "capture"
	}
	res, text, err := c.callRaw(tool, args)
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	if res.IsError {
		return pic3029{}, text
	}
	got := pic3029{}
	for _, content := range res.Content {
		if pic, ok := content.(*mcp.ImageContent); ok && got.img == nil {
			got.img, got.mime = decode3029(t, pic.MIMEType, pic.Data), pic.MIMEType
		}
	}
	if err := json.Unmarshal([]byte(text), &got.out); err != nil || got.img == nil {
		t.Fatalf("capture answered no picture or no JSON: %s: %v", text, err)
	}
	return got, ""
}

func site3029(t *testing.T) *site2604 {
	t.Helper()
	s := newSite2604(t, keyOwner2604, "acc3029-")
	connectAs(t, keyOwner2604).call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": []map[string]any{
		{"path": "index.html", "content": page3029},
	}})
	return s
}

func near3029(p color.NRGBA, r, g, b uint8) bool {
	d := func(x, y uint8) int {
		if x > y {
			return int(x - y)
		}
		return int(y - x)
	}
	return d(p.R, r) < 40 && d(p.G, g) < 40 && d(p.B, b) < 40
}

// TestIssue3029_DarkModeDrawsThePagesDarkStyles: color_scheme=dark draws the
// page's prefers-color-scheme: dark background black, light and the default
// white.
func TestIssue3029_DarkModeDrawsThePagesDarkStyles(t *testing.T) {
	s := site3029(t)
	c := connectAs(t, keyOwner2604)
	for _, tc := range []struct {
		scheme string
		want   color.NRGBA
	}{
		{"dark", color.NRGBA{0, 0, 0, 255}},
		{"light", color.NRGBA{255, 255, 255, 255}},
		{"", color.NRGBA{255, 255, 255, 255}},
	} {
		args := map[string]any{"site": s.name, "path": "/"}
		if tc.scheme != "" {
			args["color_scheme"] = tc.scheme
		}
		got, refusal := capture3029(t, c, "manage_site", args)
		if refusal != "" {
			t.Fatalf("color_scheme %q: %s", tc.scheme, refusal)
		}
		if p := got.at(1000, 50); !near3029(p, tc.want.R, tc.want.G, tc.want.B) {
			t.Errorf("color_scheme %q: the background is %v", tc.scheme, p)
		}
	}
}

// TestIssue3029_AClipCropsToTheElementOrRegion: clip_selector=.hero answers a
// picture the hero's size; clip answers the region; a selector that matches
// nothing is refused naming it.
func TestIssue3029_AClipCropsToTheElementOrRegion(t *testing.T) {
	s := site3029(t)
	c := connectAs(t, keyOwner2604)
	got, refusal := capture3029(t, c, "manage_site", map[string]any{"site": s.name, "path": "/", "clip_selector": ".hero"})
	if refusal != "" {
		t.Fatalf("clip_selector .hero: %s", refusal)
	}
	if w, h := got.size(); w != 600 || h != 300 || !near3029(got.at(300, 150), 0, 170, 0) {
		t.Errorf("clip_selector .hero drew %dx%d, centre %v", w, h, got.at(300, 150))
	}
	if got.out["width"] != float64(600) || got.out["height"] != float64(300) {
		t.Errorf("the answer says %v x %v", got.out["width"], got.out["height"])
	}

	got, refusal = capture3029(t, c, "manage_site", map[string]any{"site": s.name, "path": "/", "clip": map[string]any{"x": 0, "y": 100, "width": 100, "height": 50}})
	if refusal != "" {
		t.Fatalf("clip: %s", refusal)
	}
	if w, h := got.size(); w != 100 || h != 50 || !near3029(got.at(50, 25), 0, 170, 0) {
		t.Errorf("clip drew %dx%d, centre %v", w, h, got.at(50, 25))
	}

	_, refusal = capture3029(t, c, "manage_site", map[string]any{"site": s.name, "path": "/", "clip_selector": ".no-such-3029"})
	if !strings.Contains(refusal, `".no-such-3029"`) || !strings.Contains(refusal, "matches no element") {
		t.Errorf("a selector that matches nothing: %q", refusal)
	}
}

// TestIssue3029_AWebPAtAWidthIsFiledInThatFormatAndSize: format=webp with
// output_width=400 answers and files a 400-pixel webp, which get reports as
// image/webp under a .webp name; jpeg answers a jpeg; png and no format answer
// a png as before.
func TestIssue3029_AWebPAtAWidthIsFiledInThatFormatAndSize(t *testing.T) {
	s := site3029(t)
	c := connectAs(t, keyOwner2604)
	got, refusal := capture3029(t, c, "manage_site", map[string]any{
		"site": s.name, "path": "/", "clip_selector": ".hero", "output_width": 400, "format": "webp", "quality": 70,
		"resource": map[string]any{"path": "acc3029", "filename": "hero-" + unique1579() + ".png"},
	})
	if refusal != "" {
		t.Fatalf("webp at 400: %s", refusal)
	}
	if w, h := got.size(); got.mime != "image/webp" || w != 400 || h != 200 {
		t.Errorf("answered %s %dx%d", got.mime, w, h)
	}
	filed, _ := got.out["resource"].(map[string]any)
	ref, _ := filed["reference"].(string)
	name, _ := filed["filename"].(string)
	if ref == "" || !strings.HasSuffix(name, ".webp") || filed["content_type"] != "image/webp" {
		t.Fatalf("filed as %v", filed)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref}) })
	record, _ := c.call("manage_resource", map[string]any{"action": "get", "reference": ref})["resource"].(map[string]any)
	if record["content_type"] != "image/webp" {
		t.Errorf("get reports %v", record["content_type"])
	}

	for _, tc := range []struct {
		format, mime string
	}{{"jpeg", "image/jpeg"}, {"png", "image/png"}, {"", "image/png"}} {
		args := map[string]any{"site": s.name, "path": "/"}
		if tc.format != "" {
			args["format"] = tc.format
		}
		got, refusal := capture3029(t, c, "manage_site", args)
		if refusal != "" || got.mime != tc.mime {
			t.Errorf("format %q answered %q: %s", tc.format, got.mime, refusal)
		}
	}
}

// TestIssue3029_StepsRunBeforeThePicture: a fill, a click and a wait_for, in
// either form, draw the page as they leave it; a step whose element never
// appears fails naming the step, within the capture's time limit.
func TestIssue3029_StepsRunBeforeThePicture(t *testing.T) {
	s := site3029(t)
	c := connectAs(t, keyOwner2604)
	for _, steps := range [][]map[string]any{
		{{"fill": "#search", "value": "orders"}, {"click": "#open"}, {"wait_for": ".menu"}},
		{{"action": "fill", "selector": "#search", "value": "orders"}, {"action": "click", "selector": "#open"}, {"action": "wait_for", "selector": ".menu"}},
	} {
		got, refusal := capture3029(t, c, "manage_site", map[string]any{"site": s.name, "path": "/", "steps": steps, "clip_selector": ".menu"})
		if refusal != "" {
			t.Fatalf("steps %v: %s", steps, refusal)
		}
		if w, h := got.size(); w != 400 || h != 200 || !near3029(got.at(200, 100), 0, 0, 220) {
			t.Errorf("steps %v drew %dx%d, centre %v; want the open menu", steps[0], w, h, got.at(200, 100))
		}
		got, refusal = capture3029(t, c, "manage_site", map[string]any{"site": s.name, "path": "/", "steps": steps[:1], "clip_selector": "#result"})
		if refusal != "" || !near3029(got.at(100, 50), 128, 0, 128) {
			t.Errorf("the fill step did not reach the page: %v %s", got.out, refusal)
		}
	}

	_, refusal := capture3029(t, c, "manage_site", map[string]any{"site": s.name, "path": "/", "steps": []map[string]any{{"click": "#open"}, {"wait_for": ".never-3029"}}})
	if !strings.Contains(refusal, `step 2 (wait_for ".never-3029") did not appear within 10 seconds`) {
		t.Errorf("a step whose element never appears: %q", refusal)
	}

	// Without options a capture answers as before: a png at the screen's size.
	got, refusal := capture3029(t, c, "manage_site", map[string]any{"site": s.name, "path": "/"})
	if w, _ := got.size(); refusal != "" || got.mime != "image/png" || w != 1280 {
		t.Errorf("a capture without options answered %s %d: %s", got.mime, w, refusal)
	}
}

// TestIssue3029_TheTextAFillTypesReachesNothing is the threat model's: a fill
// step's value is not in a refusal, nor in the call's audit row.
func TestIssue3029_TheTextAFillTypesReachesNothing(t *testing.T) {
	s := site3029(t)
	c := connectAs(t, keyOwner2604)
	_, refusal := capture3029(t, c, "manage_site", map[string]any{"site": s.name, "path": "/", "steps": []map[string]any{{"fill": "#no-field-3029", "value": secret3029}}})
	if refusal == "" || strings.Contains(refusal, secret3029) {
		t.Errorf("a failed fill answered %q", refusal)
	}
	if _, refusal := capture3029(t, c, "manage_site", map[string]any{"site": s.name, "path": "/", "steps": []map[string]any{{"fill": "#search", "value": secret3029}}}); refusal != "" {
		t.Fatalf("a fill: %s", refusal)
	}
	db := issue1904DB(t)
	var rows []string
	issue1904Await(t, "two audited captures with steps", func() bool {
		got, err := db.QueryContext(t.Context(), `SELECT parameters::text FROM audit_logs
			WHERE tool_name = 'manage_site' AND parameters->>'site' = $1 AND parameters ? 'steps'`, s.name)
		if err != nil {
			t.Fatalf("reading audit_logs: %v", err)
		}
		defer func() { _ = got.Close() }()
		rows = rows[:0]
		for got.Next() {
			var p string
			if err := got.Scan(&p); err == nil {
				rows = append(rows, p)
			}
		}
		return len(rows) >= 2
	})
	for _, row := range rows {
		for _, form := range []string{secret3029, base64.StdEncoding.EncodeToString([]byte(secret3029))} {
			if strings.Contains(row, form) {
				t.Errorf("an audit row holds the typed text: %s", row)
			}
		}
		if !strings.Contains(row, "#search") && !strings.Contains(row, "#no-field-3029") {
			t.Errorf("the audit row lost the step's selector: %s", row)
		}
	}
}

// TestIssue3029_ThePortalAndAnAssetTakeTheSameOptions: the portal's capture
// route and manage_asset capture draw dark, cropped and in webp.
func TestIssue3029_ThePortalAndAnAssetTakeTheSameOptions(t *testing.T) {
	s := site3029(t)
	status, got := s.rest(t, keyOwner2604, http.MethodPost, "/environments/dev/capture", map[string]any{
		"path": "/", "color_scheme": "dark", "clip_selector": ".hero", "format": "webp",
		"steps": []map[string]any{{"click": "#open"}, {"action": "wait_for", "selector": ".menu"}},
	})
	if status != http.StatusOK {
		t.Fatalf("the portal capture answered %d %v", status, got)
	}
	pic, _ := got["image"].(string)
	if !strings.HasPrefix(pic, "data:image/webp;base64,") {
		t.Fatalf("the portal's picture is %.40s", pic)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(pic, "data:image/webp;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	if b := decode3029(t, "image/webp", raw).Bounds(); b.Dx() != 600 || b.Dy() != 300 {
		t.Errorf("the portal's picture is %dx%d", b.Dx(), b.Dy())
	}

	c := connectAs(t, keyOwner2892)
	id := save2980(t, c, "acc-3029-asset", page3029)
	asset, refusal := capture3029(t, c, "manage_asset", map[string]any{"asset_id": id, "color_scheme": "dark", "clip_selector": ".hero", "format": "jpeg"})
	if refusal != "" {
		t.Fatalf("the asset capture: %s", refusal)
	}
	if w, h := asset.size(); asset.mime != "image/jpeg" || w != 600 || h != 300 {
		t.Errorf("the asset capture answered %s %dx%d", asset.mime, w, h)
	}
	dark, refusal := capture3029(t, c, "manage_asset", map[string]any{"asset_id": id, "color_scheme": "dark"})
	if refusal != "" || !near3029(dark.at(1000, 50), 0, 0, 0) {
		t.Errorf("the asset drawn dark: %v %s", dark.at(1000, 50), refusal)
	}
}
