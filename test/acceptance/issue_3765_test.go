//go:build integration

package acceptance

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// Acceptance for #3765: a slide is captured once the deck's change to it has
// ended, its background and its colors with it, and a map that the deck makes
// when the slide opens is waited for like one that was there from the start.
// The dev stack's renderer has 2 CPUs, as a deployment's has.
//
// Wire forms: manage_asset capture takes slide as an integer and asset_id as a
// string; save_asset takes strings.

// deck3765 is a deck with a dark first slide and a light third one. It keeps the
// runtime's own transitions, and makes the map of #3729 on the third slide when
// the change to it has ended, which is when a deck's author knows its size.
func deck3765() string {
	page := maps3729(runtime3729, `<div class="reveal"><div class="slides">
<section data-background-color="rgb(20,20,60)"><h1>Stores</h1></section>
<section data-background-color="rgb(240,240,240)"><h1>Plan</h1></section>
<section data-background-color="rgb(240,240,240)"></section></div></div>
<div id="a" class="map" style="position:fixed;left:0;top:0;width:600px;display:none;z-index:9"></div>
<script src="/portal/vendor/reveal/reveal.js"></script><script>
var made = false;
Reveal.on("slidetransitionend", function (e) {
  if (e.indexh !== 2 || made) return;
  made = true;
  document.getElementById("a").style.display = "block";
  setTimeout(function () { show("a", "slow"); }, 100);
});
Reveal.initialize({ transition: "slide", backgroundTransition: "fade" });
</script>`)
	return strings.Replace(page, "<head>", `<head><link rel="stylesheet" href="/portal/vendor/reveal/reveal.css">`, 1)
}

// TestIssue3765_ASlideIsTakenOnceItHasChanged: ten captures of the third slide,
// each at the same time as one of the first, show its light background and its
// whole map, settled.
func TestIssue3765_ASlideIsTakenOnceItHasChanged(t *testing.T) {
	third, first := connectFor(t, 10*time.Minute), connectAtFor(t, baseURL(), keyOwner2892, 10*time.Minute)
	light, dark := save2980(t, third, "acc-3765", deck3765()), save2980(t, first, "acc-3765", deck3765())
	for range 10 {
		var wg sync.WaitGroup
		wg.Go(func() {
			got, refusal := capture2980(t, third, map[string]any{"asset_id": light, "slide": 3})
			if refusal != "" || len(got.pics) != 1 {
				t.Errorf("the third slide: %d pictures: %s", len(got.pics), refusal)
				return
			}
			settled3729(t, "the third slide", got.out)
			if r, _, _, _ := got.pics[0].At(1000, 600).RGBA(); r>>8 != 240 {
				t.Errorf("the third slide's background has %d of red, want 240", r>>8)
			}
			if r, g, _, _ := got.pics[0].At(20, 20).RGBA(); g>>8 < 140 || r>>8 > 40 {
				t.Errorf("the third slide's map is not drawn: %d red, %d green", r>>8, g>>8)
			}
		})
		wg.Go(func() {
			got, refusal := capture2980(t, first, map[string]any{"asset_id": dark, "slide": 1})
			if refusal != "" || len(got.pics) != 1 {
				t.Errorf("the first slide: %d pictures: %s", len(got.pics), refusal)
				return
			}
			if _, _, b, _ := got.pics[0].At(1000, 600).RGBA(); b>>8 != 60 {
				t.Errorf("the first slide's background has %d of blue, want 60", b>>8)
			}
		})
		wg.Wait()
	}
}
