//go:build integration

package acceptance

import (
	"encoding/base64"
	"fmt"
	"image"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/rasterfit"
)

// Acceptance for #3729: a capture of an asset or a site, and a site's
// thumbnail, wait until every map on the page is drawn; one that is not drawn
// in time gives the picture with settled false and a note; the maps are waited
// for again after steps.
//
// The page draws a base map whose tiles answer three seconds late, through a
// protocol of its own, so nothing is asked of the network while they are
// waited for: a wait for a quiet network alone takes the picture before them.
//
// Wire forms: manage_asset takes action, asset_id and size as strings;
// manage_site takes command, site, path, size and note as strings, steps as a
// list of objects whose click is a string, and files as a list of objects of
// strings, the map runtime as base64; save_asset takes strings.

const (
	points3729  = 50
	runtime3729 = "/portal/vendor/maplibre/maplibre-gl.js"
	unmapped    = "A map on the page was not finished"
)

// maps3729 is a page with the map runtime at src and the function show(id,
// protocol), which draws a map in the element id: a green base map from tiles
// of that protocol, and points3729 blue points over it, which fit on a phone.
// "slow" tiles come after three seconds, "never" ones never.
func maps3729(src, body string) string {
	return `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Stores</title>
<style>html,body{margin:0}.map{height:500px}.map+.map{margin-top:10px}</style><script src="` + src + `"></script></head><body>
<script>
var tile = new Promise(function (done) {
  var c = document.createElement("canvas"); c.width = c.height = 256;
  var g = c.getContext("2d"); g.fillStyle = "rgb(0,170,0)"; g.fillRect(0, 0, 256, 256);
  c.toBlob(function (b) { b.arrayBuffer().then(done); });
});
maplibregl.addProtocol("slow", function () {
  return new Promise(function (done) { setTimeout(function () { tile.then(function (b) { done({ data: b.slice(0) }); }); }, 3000); });
});
maplibregl.addProtocol("never", function () { return new Promise(function () {}); });
var features = [];
for (var i = 0; i < ` + fmt.Sprint(points3729) + `; i++) {
  features.push({ type: "Feature", properties: {}, geometry: { type: "Point", coordinates: [-9 + (i % 10) * 2, -4 + Math.floor(i / 10) * 2] } });
}
function show(id, protocol) {
  new maplibregl.Map({ container: id, attributionControl: false, bounds: [[-9, -4], [9, 4]], fitBoundsOptions: { padding: 20 }, style: { version: 8,
    sources: {
      base: { type: "raster", tiles: [protocol + "://{z}/{x}/{y}"], tileSize: 256 },
      points: { type: "geojson", data: { type: "FeatureCollection", features: features } },
    },
    layers: [{ id: "base", type: "raster", source: "base" }, { id: "points", type: "circle", source: "points", paint: { "circle-radius": 5, "circle-color": "#1d4ed8" } }],
  } });
}
</script>` + body + `</body></html>`
}

const (
	oneMap3729   = `<div id="a" class="map"></div><script>show("a", "slow");</script>`
	neverMap3729 = `<div id="a" class="map"></div><script>show("a", "never");</script>`
	twoMaps3729  = `<button id="open" onclick="show('b', 'slow')" style="display:block;height:40px">Second map</button><div id="b" class="map"></div>`
)

// seesMap3729 fails unless the band of img from y down holds the whole map:
// its base map at all four edges, and every point.
func seesMap3729(t *testing.T, what string, img image.Image, y int) {
	t.Helper()
	b := img.Bounds()
	if b.Dy() < y+500 {
		t.Fatalf("%s: the picture is %v, too small for the map", what, b)
	}
	part, ok := img.(interface {
		SubImage(r image.Rectangle) image.Image
	})
	if !ok {
		t.Fatalf("%s: a %T has no parts", what, img)
	}
	band := part.SubImage(image.Rect(b.Min.X, b.Min.Y+y, b.Max.X, b.Min.Y+y+500))
	for _, at := range []image.Point{{8, 8}, {b.Dx() - 8, 8}, {8, 492}, {b.Dx() - 8, 492}} {
		r, g, bl, _ := band.At(band.Bounds().Min.X+at.X, band.Bounds().Min.Y+at.Y).RGBA()
		if g>>8 < 140 || r>>8 > 40 || bl>>8 > 40 {
			t.Errorf("%s: no base map at %v: %d,%d,%d", what, at, r>>8, g>>8, bl>>8)
		}
	}
	if discs := issue2087Discs(band, 28); discs != points3729 {
		t.Errorf("%s: %d of the %d points", what, discs, points3729)
	}
}

// settled3729 fails unless the answer says the picture is of a finished page.
func settled3729(t *testing.T, what string, out map[string]any) {
	t.Helper()
	if out["settled"] != true || strings.Contains(asJSON(out["notes"]), unmapped) {
		t.Errorf("%s: settled %v, notes %v", what, out["settled"], out["notes"])
	}
}

// site3729 is a site with these bodies as its pages and the map runtime as a
// file of its own.
func site3729(t *testing.T, bodies map[string]string) (*site2604, *client) {
	t.Helper()
	pages := map[string]string{}
	for path, body := range bodies {
		pages[path] = maps3729("/maplibre-gl.js", body)
	}
	return mapSite3729(t, "acc3729-", pages)
}

// mapSite3729 is a site with these pages and the map runtime at
// /maplibre-gl.js.
func mapSite3729(t *testing.T, name string, pages map[string]string) (*site2604, *client) {
	t.Helper()
	status, _, runtime := fetch2847(t, baseURL()+runtime3729)
	if status != http.StatusOK {
		t.Fatalf("the map runtime answers %d", status)
	}
	s := newSite2604(t, keyOwner2604, name)
	owner := connectAtFor(t, baseURL(), keyOwner2604, 10*time.Minute)
	files := []map[string]any{{"path": "maplibre-gl.js", "content": base64.StdEncoding.EncodeToString([]byte(runtime)), "encoding": "base64"}}
	for path, page := range pages {
		files = append(files, map[string]any{"path": path, "content": page})
	}
	owner.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "maps", "files": files})
	return s, owner
}

// TestIssue3729_AnAssetsMapIsDrawn: an asset with a map of 50 points whose
// tiles come late is captured with its base map and all the points, settled.
func TestIssue3729_AnAssetsMapIsDrawn(t *testing.T) {
	c := connectFor(t, 5*time.Minute)
	id := save2980(t, c, "acc-3729-map", maps3729(runtime3729, oneMap3729))
	got, refusal := capture2980(t, c, map[string]any{"asset_id": id, "size": "desktop"})
	if refusal != "" || len(got.pics) != 1 {
		t.Fatalf("%d pictures: %s", len(got.pics), refusal)
	}
	settled3729(t, "the asset", got.out)
	seesMap3729(t, "the asset", got.pics[0], 0)
}

// TestIssue3729_ASitesMapIsDrawnOnEverySizeAndItsThumbnail: the same page as a
// site gives the same map on phone and desktop, and its thumbnail shows it.
func TestIssue3729_ASitesMapIsDrawnOnEverySizeAndItsThumbnail(t *testing.T) {
	s, owner := site3729(t, map[string]string{"index.html": oneMap3729})
	for _, size := range []string{"phone", "desktop"} {
		got, refusal := capture2949(t, owner, map[string]any{"site": s.name, "path": "/", "size": size})
		if refusal != "" {
			t.Fatalf("%s: %s", size, refusal)
		}
		settled3729(t, size, got.out)
		seesMap3729(t, size, got.img, 0)
	}

	if status := tile2658(t, s, s.key, "dev", http.StatusOK); status != http.StatusOK {
		t.Fatalf("the site has no thumbnail: %d", status)
	}
	status, raw := issue2068Do(t, baseURL(), http.MethodGet, portal2559+"/"+s.name+"/environments/dev/tile", nil)
	if status != http.StatusOK {
		t.Fatalf("the thumbnail answers %d", status)
	}
	tile, err := rasterfit.Decode(raw)
	if err != nil {
		t.Fatalf("the thumbnail is not a picture: %v", err)
	}
	b := tile.Bounds()
	r, g, _, _ := tile.At(b.Min.X+b.Dx()/20, b.Min.Y+b.Dy()/20).RGBA()
	if g>>8 < 120 || r>>8 > 60 {
		t.Errorf("the thumbnail shows no base map: %d red, %d green at its top left", r>>8, g>>8)
	}
	if blue, _ := issue2068Count(tile, 0x1d, 0x4e, 0xd8, 60); blue == 0 {
		t.Error("the thumbnail shows no point of the map")
	}
}

// TestIssue3729_AMapThatNeverArrivesIsAPictureAndANote: a map whose tiles never
// arrive gives the picture at the deadline, settled false and the note, for a
// site and for an asset, and not an error.
func TestIssue3729_AMapThatNeverArrivesIsAPictureAndANote(t *testing.T) {
	s, owner := site3729(t, map[string]string{"index.html": neverMap3729})
	of := map[string]map[string]any{}
	site, refusal := capture2949(t, owner, map[string]any{"site": s.name, "path": "/"})
	if refusal != "" {
		t.Fatalf("the site: %s", refusal)
	}
	of["the site"] = site.out
	id := save2980(t, owner, "acc-3729-never", maps3729(runtime3729, neverMap3729))
	asset, refusal := capture2980(t, owner, map[string]any{"asset_id": id})
	if refusal != "" || len(asset.pics) != 1 {
		t.Fatalf("the asset: %d pictures: %s", len(asset.pics), refusal)
	}
	of["the asset"] = asset.out
	// A site says it of the capture, an asset of each picture.
	for what, notes := range map[string]any{"the site": of["the site"]["notes"], "the asset": asList(of["the asset"]["pictures"])[0]["notes"]} {
		if of[what]["settled"] != false || !strings.Contains(asJSON(notes), unmapped) {
			t.Errorf("%s: settled %v, notes %v", what, of[what]["settled"], notes)
		}
	}
}

// TestIssue3729_AMapThatAStepOpensIsDrawn: a step that opens a second map is
// followed by a picture with that map drawn.
func TestIssue3729_AMapThatAStepOpensIsDrawn(t *testing.T) {
	s, owner := site3729(t, map[string]string{"index.html": twoMaps3729})
	got, refusal := capture2949(t, owner, map[string]any{"site": s.name, "path": "/", "size": "desktop", "steps": []map[string]any{{"click": "#open"}}})
	if refusal != "" {
		t.Fatal(refusal)
	}
	settled3729(t, "after the step", got.out)
	seesMap3729(t, "after the step", got.img, 40)
}

// TestIssue3729_APageWithoutAMapDoesNotWait: a still page is captured without
// the seconds a map is given.
func TestIssue3729_APageWithoutAMapDoesNotWait(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3729-still-")
	owner := connectAs(t, keyOwner2604)
	owner.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "still", "files": files3706("index.html", "<!doctype html><title>Still</title><h1>Still</h1>")})
	start := time.Now()
	got, refusal := capture2949(t, owner, map[string]any{"site": s.name, "path": "/"})
	if refusal != "" {
		t.Fatal(refusal)
	}
	settled3729(t, "a still page", got.out)
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("a still page took %s", took)
	}
}
