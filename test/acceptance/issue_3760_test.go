//go:build integration

package acceptance

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3760: a capture of a deck's slide shows that slide when the
// deck moves itself once its data has come, and says which slide is shown when
// the deck does not stay on the one asked for.
//
// Wire forms: manage_asset capture takes slide as the integer 4, the string "4"
// and the string "all"; save_asset takes strings.

// slides3760 are the colors of the deck's slides.
var slides3760 = [][3]uint32{{200, 0, 0}, {0, 160, 0}, {0, 0, 200}, {200, 160, 0}}

// deck3760 is a deck whose slides are told apart by their background, and what
// it does once the runtime is there.
func deck3760(then string) string {
	var b strings.Builder
	for _, c := range slides3760 {
		fmt.Fprintf(&b, `<section data-background-color="rgb(%d,%d,%d)"><h1>Orders</h1></section>`, c[0], c[1], c[2])
	}
	return `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><title>Orders</title>
<link rel="stylesheet" href="/portal/vendor/reveal/reveal.css"></head><body>
<div class="reveal"><div class="slides">` + b.String() + `</div></div>
<script src="/portal/vendor/reveal/reveal.js"></script><script>` + then + `</script></body></html>`
}

// slideOf3760 is the slide a picture shows, 0 for none of them.
func slideOf3760(img image.Image) int {
	b := img.Bounds()
	r, g, bl, _ := img.At(b.Min.X+10, b.Min.Y+10).RGBA()
	for i, c := range slides3760 {
		if r>>8 == c[0] && g>>8 == c[1] && bl>>8 == c[2] {
			return i + 1
		}
	}
	return 0
}

// TestIssue3760_EachSlideIsTheOneAskedFor: a deck that shows its first slide
// once its data has come, at once, after 20 ms and after 300 ms, and one that
// does not move itself, give the slide asked for and each slide with "all".
func TestIssue3760_EachSlideIsTheOneAskedFor(t *testing.T) {
	c := connectFor(t, 5*time.Minute)
	late := func(ms int) string {
		return fmt.Sprintf(`Reveal.initialize().then(function(){return new Promise(function(r){setTimeout(r,%d);});}).then(function(){Reveal.slide(0);});`, ms)
	}
	for what, then := range map[string]string{
		"at once": `Reveal.initialize().then(function(){Reveal.slide(0);});`, "after 20 ms": late(20), "after 300 ms": late(300),
		"never": `Reveal.initialize();`,
	} {
		id := save2980(t, c, "acc-3760", deck3760(then))
		for _, slide := range []any{4, "4"} {
			got, refusal := capture2980(t, c, map[string]any{"asset_id": id, "slide": slide})
			if refusal != "" || len(got.pics) != 1 {
				t.Fatalf("%s: %d pictures: %s", what, len(got.pics), refusal)
			}
			said := got.pictures()[0]
			if shown := slideOf3760(got.pics[0]); shown != 4 || said["slide"] != float64(4) || strings.Contains(asJSON(said["notes"]), "was asked for") {
				t.Errorf("%s: slide %v of type %T is a picture of slide %d, called %v, with the notes %v", what, slide, slide, shown, said["slide"], said["notes"])
			}
		}
		got, refusal := capture2980(t, c, map[string]any{"asset_id": id, "slide": "all"})
		if refusal != "" || len(got.pics) != len(slides3760) {
			t.Fatalf("%s: all: %d pictures: %s", what, len(got.pics), refusal)
		}
		for i, said := range got.pictures() {
			if shown := slideOf3760(got.pics[i]); shown != i+1 || said["slide"] != float64(i+1) {
				t.Errorf("%s: picture %d of all shows slide %d and is called %v", what, i+1, shown, said["slide"])
			}
		}
	}
}

// TestIssue3760_ADeckThatGoesBackSaysWhereItIs: a deck that answers every move
// with its first slide is a picture of that slide, and the note names the one
// that was asked for.
func TestIssue3760_ADeckThatGoesBackSaysWhereItIs(t *testing.T) {
	c := connectFor(t, 5*time.Minute)
	id := save2980(t, c, "acc-3760-back", deck3760(`Reveal.on("slidechanged",function(e){if(e.indexh)Reveal.slide(0);});Reveal.initialize();`))
	got, refusal := capture2980(t, c, map[string]any{"asset_id": id, "slide": 3})
	if refusal != "" || len(got.pics) != 1 {
		t.Fatalf("%d pictures: %s", len(got.pics), refusal)
	}
	said := got.pictures()[0]
	if shown := slideOf3760(got.pics[0]); shown != 1 || said["slide"] != float64(1) || !strings.Contains(asJSON(said["notes"]), "Slide 3 was asked for and slide 1 is drawn") {
		t.Errorf("a picture of slide %d is called %v, with the notes %v", shown, said["slide"], said["notes"])
	}
}
