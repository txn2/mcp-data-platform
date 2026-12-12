//go:build integration

package acceptance

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Acceptance for #2949: an agent and a person see a site page as a picture.
//
// Wire forms: manage_site capture takes site, environment, path and size as
// strings, full_page as a boolean and resource as an object whose path and
// filename are strings; each is left out in one call and sent in another. POST
// /api/v1/portal/sites/{site}/environments/{environment}/capture takes path and
// size as strings and full_page as a boolean in a JSON body.

// seen2949 is what capture answered: its JSON and its picture.
type seen2949 struct {
	out map[string]any
	img image.Image
}

func capture2949(t *testing.T, c *client, args map[string]any) (seen2949, string) {
	t.Helper()
	args["command"] = "capture"
	res, text, err := c.callRaw("manage_site", args)
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	if res.IsError {
		return seen2949{}, text
	}
	s := seen2949{}
	for _, content := range res.Content {
		if pic, ok := content.(*mcp.ImageContent); ok {
			if s.img, err = png.Decode(bytes.NewReader(pic.Data)); err != nil || pic.MIMEType != "image/png" {
				t.Fatalf("the picture is %s: %v", pic.MIMEType, err)
			}
		}
	}
	if err := json.Unmarshal([]byte(text), &s.out); err != nil || s.img == nil {
		t.Fatalf("capture answered no picture or no JSON: %s: %v", text, err)
	}
	return s, ""
}

// at is the colour of a point of the picture.
func (s seen2949) at(x, y int) color.NRGBA {
	c, _ := color.NRGBAModel.Convert(s.img.At(x, y)).(color.NRGBA)
	return c
}

func (s seen2949) failed() string {
	raw, _ := json.Marshal(s.out["failed"])
	return string(raw)
}

func solid2949(t *testing.T) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i+2], img.Pix[i+3] = 255, 255
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// page2949 shows a blue picture at the top left, a band that is green once the
// page's own font has loaded, a box wider than a phone, and a picture the site
// does not have.
const page2949 = `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1">
<style>@font-face{font-family:Acc;src:url(/f.woff2)}body{margin:0;font-family:Acc}#band{height:100px;background:rgb(220,0,0)}</style></head>
<body><img src="/blue.png" style="display:block;width:100px;height:100px"><div id="band">Band</div>
<div style="width:600px;height:20px;background:#ccc">wide</div><img src="/missing.png" alt="">
<div style="height:1500px"></div><img src="/blue.png" loading="lazy" style="display:block;width:100px;height:100px">
<script>document.fonts.load("16px Acc").then(function(f){if(f.length){document.getElementById("band").style.background="rgb(0,170,0)"}})</script></body></html>`

func site2949(t *testing.T, key string) *site2604 {
	t.Helper()
	font, err := os.ReadFile("testdata/issue_2062_font.woff2")
	if err != nil {
		t.Fatal(err)
	}
	s := newSite2604(t, key, "acc2949-")
	connectAs(t, key).call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": []map[string]any{
		{"path": "index.html", "content": page2949},
		{"path": "404.html", "content": `<body style="margin:0;background:rgb(0,0,120)">No page here`},
		{"path": "blue.png", "content": solid2949(t), "encoding": "base64"},
		{"path": "f.woff2", "content": base64.StdEncoding.EncodeToString(font), "encoding": "base64"},
	}})
	return s
}

// TestIssue2949_AnAgentSeesAPage: at both sizes, with its pictures and fonts
// loaded, what did not load listed, a page off the side of a phone reported, a
// path the site does not have answered by its 404 page, the whole page, and the
// picture filed.
func TestIssue2949_AnAgentSeesAPage(t *testing.T) {
	s := site2949(t, keyOwner2604)
	c := connectAs(t, keyOwner2604)

	for _, size := range []struct {
		args        map[string]any
		name        string
		w, h        int
		wide        bool
		atLeastWide float64
	}{
		{map[string]any{"site": s.name, "environment": "dev", "path": "/", "size": "phone", "full_page": false}, "phone", 390, 844, true, 600},
		{map[string]any{"site": s.name}, "desktop", 1280, 800, false, 1280},
	} {
		got, refusal := capture2949(t, c, size.args)
		if refusal != "" {
			t.Fatalf("%s: %s", size.name, refusal)
		}
		if b := got.img.Bounds(); b.Dx() != size.w || b.Dy() != size.h || got.out["size"] != size.name {
			t.Errorf("%s: the picture is %v, %v", size.name, b, got.out)
		}
		if p := got.at(50, 50); p.B < 240 || p.R > 20 {
			t.Errorf("%s: the page's picture is not drawn: %v", size.name, p)
		}
		if p := got.at(300, 180); p.G < 150 || p.R > 40 {
			t.Errorf("%s: the page's font did not load: %v", size.name, p)
		}
		if wide, _ := got.out["page_width"].(float64); got.out["wider_than_screen"] != size.wide || wide < size.atLeastWide {
			t.Errorf("%s: %v", size.name, got.out)
		}
		if f := got.failed(); !strings.Contains(f, `"/missing.png"`) || !strings.Contains(f, "404") || strings.Contains(f, "blue") || strings.Contains(f, "woff2") {
			t.Errorf("%s: the files that did not load: %s", size.name, f)
		}
		if got.out["not_found"] != false || got.out["status"] != float64(http.StatusOK) {
			t.Errorf("%s: %v", size.name, got.out)
		}
	}

	missing, refusal := capture2949(t, c, map[string]any{"site": s.name, "path": "/blog/lunch/?p=2"})
	if refusal != "" || missing.out["not_found"] != true || !strings.Contains(asJSON(missing.out["notes"]), "no page at /blog/lunch/?p=2") {
		t.Errorf("a path the site does not have: %s %v", refusal, missing.out)
	} else if p := missing.at(600, 400); p.B < 100 || p.R > 20 {
		t.Errorf("its Not found page is not drawn: %v", p)
	}

	folder := "captures2949-" + unique1579()
	whole, refusal := capture2949(t, c, map[string]any{"site": s.name, "full_page": true, "resource": map[string]any{"path": folder, "filename": "home.png"}})
	if refusal != "" {
		t.Fatalf("the whole page: %s", refusal)
	}
	if h := whole.img.Bounds().Dy(); h < 1700 {
		t.Errorf("the whole page is %d px tall", h)
	} else if p := whole.at(50, h-50); p.B < 200 || p.R > 60 {
		t.Errorf("a picture at the foot of the page is not drawn: %v", p)
	}
	filed, _ := whole.out["resource"].(map[string]any)
	if ref, _ := filed["reference"].(string); !strings.HasPrefix(ref, "mcp:resource:") || filed["content_type"] != "image/png" {
		t.Errorf("the picture was not filed: %v", filed)
	} else {
		c.call("manage_resource", map[string]any{"action": "delete", "reference": ref})
	}
	if _, refusal := capture2949(t, c, map[string]any{"site": s.name, "resource": map[string]any{"path": folder, "filename": "home.png", "scope": "global"}}); refusal == "" {
		t.Error("a picture was filed in a library its holder cannot write to")
	}
	for _, path := range []string{"//other.example/x", "https://other.example/", "x"} {
		if _, refusal := capture2949(t, c, map[string]any{"site": s.name, "path": path}); !strings.Contains(refusal, "path is a path of the site") {
			t.Errorf("path %q: %s", path, refusal)
		}
	}
}

// TestIssue2949_NoAccessIsNoSite: someone an environment does not open for is
// answered exactly as for a site that does not exist, by the tool and the
// portal.
func TestIssue2949_NoAccessIsNoSite(t *testing.T) {
	s := site2949(t, keyOwner2604)
	for _, env := range []string{"dev", "prod", "nosuch"} {
		_, there := capture2949(t, connectAs(t, keyPeer2604), map[string]any{"site": s.name, "environment": env})
		_, gone := capture2949(t, connectAs(t, keyPeer2604), map[string]any{"site": "no-such-site-2949", "environment": env})
		if there == "" || there != gone {
			t.Errorf("%s: %q, and for no site %q", env, there, gone)
		}
		status, got := s.rest(t, keyPeer2604, http.MethodPost, "/environments/"+env+"/capture", map[string]any{})
		noStatus, none := rest2559(t, keyPeer2604, http.MethodPost, portal2559+"/no-such-site-2949/environments/"+env+"/capture", map[string]any{})
		if status != http.StatusNotFound || status != noStatus || asJSON(got) != asJSON(none) {
			t.Errorf("%s in the portal: %d %v, and for no site %d %v", env, status, got, noStatus, none)
		}
	}
}

// TestIssue2949_APersonCapturesInThePortal, up to the deployment's captures
// a minute (sites.captures_per_minute, ten unless set): the capture past it is
// refused, naming the limit it counted to.
func TestIssue2949_APersonCapturesInThePortal(t *testing.T) {
	s := site2949(t, keyPeer2604)
	base := replicas(t)[0].base
	refusal, captured := "", 0
	for i := range 102 {
		status, got := restOn2559(t, base, keyPeer2604, http.MethodPost, s.path("/environments/dev/capture"), map[string]any{"path": "/", "size": "phone", "full_page": false})
		if status != http.StatusOK {
			refusal = asJSON(got)
			break
		}
		captured++
		if i == 0 {
			if pic, _ := got["image"].(string); !strings.HasPrefix(pic, "data:image/png;base64,") || got["wider_than_screen"] != true || got["width"] != float64(390) {
				t.Errorf("captured: %.40v %v %v", got["image"], got["wider_than_screen"], got["width"])
			}
		}
	}
	// The person's other captures of this minute count too, so the limit is
	// at least what this loop drew.
	limit := 0
	if _, err := fmt.Sscanf(refusal[strings.Index(refusal, "You have")+1:], "ou have captured %d pages in the last minute.", &limit); err != nil || limit < captured || captured == 0 {
		t.Errorf("%d captures ended with %q", captured, refusal)
	}
}

// TestIssue2949_ACaptureChangesNothing: the page is drawn as the person asking,
// and an endpoint it reads writes nothing, however it writes.
func TestIssue2949_ACaptureChangesNothing(t *testing.T) {
	app := newSchemaApp2709(t)
	admin := app.admin
	admin.application(map[string]any{"command": "add_environment", "application": app.name, "environment": "dev"})
	ep := endpointName("acc-2949")
	id := saveEndpointScript(t, admin, ep, `
def handle(req):
    """Writes as the query asks, and answers who called."""
    how = req["query"].get("how", "")
    insert = lambda tx: tx.query("INSERT INTO invoices (id, note) VALUES (2, 'capture') RETURNING id")
    wrote = platform.execute("INSERT INTO invoices (id, note) VALUES (2, 'capture')", connection="`+conn2402+`") if how == "execute" else None
    read = platform.transaction("`+conn2402+`", insert) if how == "query" else wrote
    caller = req["caller"]
    return {"json": {"email": caller["email"] if caller else "", "wrote": str(read)}}
`, sample2696)
	bindEndpoint(t, admin, ep, "", map[string]any{"endpoint": ep, "methods": []string{"GET", "POST"}, "path": "/", "auth_mode": "authenticated", "callers": []string{"*"}})
	admin.application(map[string]any{"command": "add_part", "application": app.name, "kind": "script", "part_id": id})
	s := newSite2604(t, keyOwner2604, "acc2949-app-")
	owner := connectAs(t, keyOwner2604)
	owner.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": []map[string]any{{"path": "index.html", "content": `<!doctype html><body><script>
(async function(){
  var one = await fetch("/endpoints/` + ep + `/?how=execute");
  var two = await fetch("/endpoints/` + ep + `/?how=query");
  var post = await fetch("/endpoints/` + ep + `/?how=execute", {method: "POST", body: "{}"});
  var who = await (await fetch("/endpoints/` + ep + `/")).json();
  var viewer = await (await fetch("/_viewer")).json();
  var ok = !one.ok && two.ok && post.status === 405 && who.email === "asset.owner@example.com" && viewer.email === who.email;
  document.body.style.background = ok ? "rgb(0,170,0)" : "rgb(220,0,0)";
})();</script>`}}})
	admin.application(map[string]any{"command": "add_part", "application": app.name, "kind": "site", "part_id": s.name + "/dev", "release_mode": "coupled"})
	admin.application(map[string]any{"command": "release", "application": app.name, "note": "the endpoint"})

	since := time.Now().Add(-time.Second)
	got, refusal := capture2949(t, owner, map[string]any{"site": s.name})
	if refusal != "" {
		t.Fatal(refusal)
	}
	if p := got.at(600, 400); p.G < 150 || p.R > 40 {
		t.Errorf("the page saw another answer than the person's own with its writes refused: %v %v", p, got.out)
	}
	if n := rows2709(t, app.schema+"_dev"); n != "0" {
		t.Errorf("a capture wrote %s rows", n)
	}
	// Asked for outside a capture, the same endpoint writes.
	if body := app.call(t, "dev", ep+"/?how=query&x="); rows2709(t, app.schema+"_dev") != "1" {
		t.Errorf("the endpoint writes nothing of its own: %s", body)
	}
	var marked int
	for deadline := time.Now().Add(time.Minute); marked < 3 && time.Now().Before(deadline); time.Sleep(time.Second) {
		_ = devDB(t).QueryRowContext(t.Context(), `SELECT count(*) FROM audit_logs WHERE tool_name = $1 AND timestamp >= $2
			AND parameters->>'page_capture' = 'true' AND parameters->>'caller' = 'asset.owner@example.com'`, "endpoint:"+ep, since).Scan(&marked)
	}
	if marked < 3 {
		t.Errorf("%d of the capture's endpoint runs are recorded as a capture by the person", marked)
	}

	// The same statement in a draft that may not write.
	schema := shop2402(t, admin, "capture")
	out := draft2428(admin, "acceptance-2949-draft", `
def insert(tx):
    """Writes a row with a statement read as a query."""
    return tx.query("INSERT INTO `+schema+`.orders (id, total) VALUES (3, 1) RETURNING id")["rows"]


def main():
    """Writes."""
    print(platform.transaction("`+conn2402+`", insert))
`, false)
	if n := count2402(t, admin, schema, "orders"); n != "0" || out["status"] != "succeeded" {
		t.Errorf("a draft that may not write left %s rows: %v", n, out)
	}
}
