//go:build integration

package acceptance

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3751: a page whose own script moves its map is captured. One
// that flies to a place once is taken where it lands, with every point; one
// that never stops is taken as it stands, settled false with the note. The dev
// stack's renderer has the 2 CPUs a deployment gives it, where a map that moved
// left so many frames behind that the picture ran out of time.
//
// Wire forms: manage_asset takes action, asset_id and size as strings;
// manage_site takes command, site, path, size and note as strings and files as
// a list of objects of strings, the map runtime as base64; save_asset takes
// strings.

const (
	points3751 = 600
	// flies3751 moves the map once, for two seconds, to where every point is on
	// the screen; turns3751 turns it on every frame and never stops.
	flies3751 = `map.flyTo({ center: [0, 0], zoom: 5, duration: 2000, essential: true });`
	turns3751 = `var turned = 0; (function turn() { turned += 0.5; map.setBearing(turned); requestAnimationFrame(turn); })();`
)

// moving3751 is a page with the map runtime at src: 1,500 outlined areas,
// which take a while to draw in software, and points3751 blue points that are
// added once it has loaded. then runs right after that.
func moving3751(src, then string) string {
	return `<!doctype html><html><head><meta charset="utf-8"><title>Stops</title>
<style>html,body{margin:0}#map{height:800px}</style><script src="` + src + `"></script></head><body><div id="map"></div>
<script>
var areas = [], stops = [];
for (var i = 0; i < 1500; i++) {
  var x = -14 + (i * 7 % 280) / 10, y = -8 + (i * 13 % 160) / 10, ring = [];
  for (var k = 0; k <= 40; k++) ring.push([x + Math.cos(k / 40 * 2 * Math.PI) * 0.6, y + Math.sin(k / 40 * 2 * Math.PI) * 0.5]);
  areas.push({ type: "Feature", properties: {}, geometry: { type: "Polygon", coordinates: [ring] } });
}
for (var i = 0; i < ` + fmt.Sprint(points3751) + `; i++) {
  stops.push({ type: "Feature", properties: {}, geometry: { type: "Point", coordinates: [-11.6 + (i % 30) * 0.8, -6.65 + Math.floor(i / 30) * 0.7] } });
}
var map = new maplibregl.Map({ container: "map", attributionControl: false, center: [6, 4], zoom: 4, style: { version: 8,
  sources: { areas: { type: "geojson", data: { type: "FeatureCollection", features: areas } } },
  layers: [{ id: "ground", type: "background", paint: { "background-color": "#f2efe9" } },
    { id: "areas", type: "fill", source: "areas", paint: { "fill-color": "#e8d9b0", "fill-opacity": 0.3 } },
    { id: "edges", type: "line", source: "areas", paint: { "line-color": "#d8c9a0" } }],
} });
map.on("load", function () {
  map.addSource("stops", { type: "geojson", data: { type: "FeatureCollection", features: stops } });
  map.addLayer({ id: "stops", type: "circle", source: "stops", paint: { "circle-radius": 5, "circle-color": "#1d4ed8" } });
  ` + then + `
});
</script></body></html>`
}

// capture3751 takes the page as an asset and as a site at a desktop's width,
// and hands check each picture with what the capture said of it. A small asset
// saved right after each has its thumbnail within 10 seconds, so the capture
// left nothing running.
func capture3751(t *testing.T, then string, check func(what string, img image.Image, settled any, notes string)) {
	t.Helper()
	s, owner := mapSite3729(t, "acc3751-", map[string]string{"index.html": moving3751("/maplibre-gl.js", then)})
	id := save2980(t, owner, "acc-3751", moving3751(runtime3729, then))
	awaitAssetTile1787(t, owner, id, false)

	asset, refusal := capture2980(t, owner, map[string]any{"asset_id": id, "size": "desktop"})
	if refusal != "" || len(asset.pics) != 1 {
		t.Fatalf("the asset: %d pictures: %s", len(asset.pics), refusal)
	}
	next3751(t, owner)
	check("the asset", asset.pics[0], asset.out["settled"], asJSON(asList(asset.out["pictures"])[0]["notes"]))

	site, refusal := capture2949(t, owner, map[string]any{"site": s.name, "path": "/", "size": "desktop"})
	if refusal != "" {
		t.Fatalf("the site: %s", refusal)
	}
	next3751(t, owner)
	check("the site", site.img, site.out["settled"], asJSON(site.out["notes"]))
}

// next3751 fails unless an asset saved now has its thumbnail soon: a renderer
// that the page before still holds answers after about a minute, and one that is
// free in a few seconds, on a busy machine in under thirty.
func next3751(t *testing.T, c *client) {
	t.Helper()
	start := time.Now()
	awaitAssetTile1787(t, c, save2980(t, c, "acc-3751-next", "<!doctype html><title>Next</title><h1>Next</h1>"), false)
	if took := time.Since(start); took > 30*time.Second {
		t.Errorf("the next thumbnail took %s", took.Round(time.Second))
	}
}

// TestIssue3751_AMapThatFliesOnceIsTakenWhereItLands: every one of the 600
// points is in the picture, and the page counts as settled.
func TestIssue3751_AMapThatFliesOnceIsTakenWhereItLands(t *testing.T) {
	capture3751(t, flies3751, func(what string, img image.Image, settled any, notes string) {
		if settled != true || strings.Contains(notes, unmapped) {
			t.Errorf("%s: settled %v, notes %s", what, settled, notes)
		}
		if discs := issue2087Discs(img, 28); discs != points3751 {
			t.Errorf("%s: %d of the %d points", what, discs, points3751)
		}
	})
}

// TestIssue3751_AMapThatNeverStopsIsAPictureAndANote: a map that turns on every
// frame gives a picture with its points, settled false and the note.
func TestIssue3751_AMapThatNeverStopsIsAPictureAndANote(t *testing.T) {
	capture3751(t, turns3751, func(what string, img image.Image, settled any, notes string) {
		if settled != false || !strings.Contains(notes, unmapped) {
			t.Errorf("%s: settled %v, notes %s", what, settled, notes)
		}
		if blue, _ := issue2068Count(img, 0x1d, 0x4e, 0xd8, 60); blue == 0 {
			t.Errorf("%s: the picture shows no point", what)
		}
	})
}
