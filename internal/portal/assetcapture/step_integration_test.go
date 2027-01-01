//go:build integration

package assetcapture

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	_ "image/png" // decodes the pictures
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/capturegate"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/headless/headlesstest"
	"github.com/txn2/mcp-data-platform/internal/site/sitetile/tilepage"
)

// runtime has the members of the slide runtime the step uses, and tells of a
// changed slide inside the call that changes it, as the runtime does. The
// runtime itself is in the built portal, so the acceptance criteria of #3760
// drive that one.
const runtime = `window.Reveal=(function(){
var on={},all=[],at=0;
function tell(e){(on[e]||[]).forEach(function(f){f({indexh:at});});}
return {
  configure:function(){},on:function(e,f){(on[e]=on[e]||[]).push(f);},
  getSlides:function(){return all;},getCurrentSlide:function(){return all[at];},
  getIndices:function(s){return {h:all.indexOf(s),v:0};},
  slide:function(h){if(h===at)return;all[at].style.display="none";at=h;all[at].style.display="block";tell("slidechanged");},
  initialize:function(){
    all=Array.from(document.querySelectorAll("section"));all.forEach(function(s,i){s.style.display=i?"none":"block";});
    return new Promise(function(done){setTimeout(function(){tell("ready");done();},0);});
  }
};})();`

// colors are what each slide of the deck is filled with.
var colors = []color.RGBA{{R: 200, A: 255}, {G: 200, A: 255}, {B: 200, A: 255}, {R: 200, G: 200, A: 255}}

func deck(then string) []byte {
	var b bytes.Buffer
	b.WriteString(`<!DOCTYPE html><html><head><style>body{margin:0}section{height:100vh}</style></head><body>`)
	for _, c := range colors {
		_, _ = fmt.Fprintf(&b, `<section style="background:rgb(%d,%d,%d)"></section>`, c.R, c.G, c.B)
	}
	_, _ = fmt.Fprintf(&b, `<script src="/portal/refs/runtime.js"></script><script>%s</script></body></html>`, then)
	return b.Bytes()
}

// shown is the slide a picture is of, by its color.
func shown(t *testing.T, pic Picture) int {
	t.Helper()
	img, _, err := image.Decode(bytes.NewReader(pic.Image))
	require.NoError(t, err)
	mid := img.Bounds().Max
	got := color.RGBAModel.Convert(img.At(mid.X/2, mid.Y/2))
	for i, c := range colors {
		if got == c {
			return i + 1
		}
	}
	t.Fatalf("the picture is %v, no slide's color", got)
	return 0
}

// TestCapture_ADeckThatMovesItself_RealDB draws decks in the renderer (#3760).
func TestCapture_ADeckThatMovesItself_RealDB(t *testing.T) {
	s := &Service{gate: capturegate.New()}
	s.Bind(headless.New(headlesstest.Start(t), nil), func(p string, _ http.Header) (headless.File, bool) {
		return headless.File{Body: []byte(runtime), ContentType: "text/javascript"}, p == "/portal/refs/runtime.js"
	}, tilepage.CaptureRoutes{})
	capture := func(t *testing.T, doc []byte, req Request) *Result {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		req.Document, req.Who = doc, t.Name()
		got, err := s.Capture(ctx, req)
		require.NoError(t, err)
		return got
	}

	// After its data the deck shows its first slide.
	late := func(ms int) string {
		return fmt.Sprintf(`Reveal.initialize().then(function(){return new Promise(function(r){setTimeout(r,%d);});}).then(function(){Reveal.slide(0);});`, ms)
	}
	for name, then := range map[string]string{
		"stays": `Reveal.initialize();`, "data at once": `Reveal.initialize().then(function(){Reveal.slide(0);});`,
		"data after 5 ms": late(5), "data after 20 ms": late(20), "data after 300 ms": late(300),
		"twenty moves": `Reveal.initialize().then(function(){var n=0,t=setInterval(function(){Reveal.slide(0);if(++n===20)clearInterval(t);},1);});`,
	} {
		t.Run(name, func(t *testing.T) {
			got := capture(t, deck(then), Request{Slide: 4})
			require.Len(t, got.Pictures, 1)
			assert.Equal(t, 4, shown(t, got.Pictures[0]))
			assert.Equal(t, 4, got.Pictures[0].Slide)
			assert.Empty(t, got.Pictures[0].Notes)
			assert.Empty(t, got.Pictures[0].Failed)
			all := capture(t, deck(then), Request{All: true})
			require.Len(t, all.Pictures, len(colors))
			for i, pic := range all.Pictures {
				assert.Equal(t, []int{i + 1, i + 1}, []int{shown(t, pic), pic.Slide})
				assert.Empty(t, pic.Notes)
			}
		})
	}

	// A deck that answers every move with its first slide is drawn there, and the
	// answer says so.
	t.Run("never stays", func(t *testing.T) {
		got := capture(t, deck(`Reveal.on("slidechanged",function(e){if(e.indexh)Reveal.slide(0);});Reveal.initialize();`), Request{Slide: 3})
		require.Len(t, got.Pictures, 1)
		assert.Equal(t, 1, shown(t, got.Pictures[0]))
		assert.Equal(t, 1, got.Pictures[0].Slide)
		assert.Equal(t, []string{"Slide 3 was asked for and slide 1 is drawn: the deck moves itself back to it."}, got.Pictures[0].Notes)
	})
}

// mapRuntime is a map runtime with the members the renderer reads: a map paints
// its element once its tile has come, and then says it is idle.
const mapRuntime = `window.maplibregl={Map:function(o){
  var m=this,on={};m.tile=false;
  m.loaded=m.areTilesLoaded=function(){return m.tile;};m.isMoving=function(){return false;};
  m.once=function(e,f){(on[e]=on[e]||[]).push(f);};
  m.triggerRepaint=function(){requestAnimationFrame(function(){
    if(!m.tile)return;
    document.getElementById(o.container).style.background="rgb(10,90,10)";(on.idle||[]).splice(0).forEach(function(f){f();});
  });};
  fetch("/portal/refs/tile").then(function(){m.tile=true;m.triggerRepaint();});
}};`

// changing is a deck of a dark slide and two light ones. A change of slide
// fades its background for 0.8 seconds, as the runtime does unless a deck says
// otherwise, and the third slide makes its map a while after that has ended.
const changing = `<!DOCTYPE html><html><head><style>body{margin:0}
section{position:absolute;inset:0;display:block!important;opacity:0;transition:opacity .8s cubic-bezier(.26,.86,.44,.985)}
section.on{opacity:1}#map{position:absolute;left:0;top:0;width:200px;height:200px;background:rgb(200,200,200)}
#busy{position:absolute;right:0;top:0;width:50px;height:50px;animation:turn 2s linear infinite}@keyframes turn{to{transform:rotate(1turn)}}
</style></head><body style="background:rgb(20,20,60)"><section></section><section style="background:rgb(240,240,240)"></section>
<section style="background:rgb(240,240,240)"><div id="map"></div></section><div id="busy"></div>
<script src="/portal/refs/maps.js"></script><script src="/portal/refs/runtime.js"></script><script>
function show(e){var all=document.querySelectorAll("section");all.forEach(function(s,i){s.classList.toggle("on",i===e.indexh);});}
document.querySelectorAll("section")[2].addEventListener("transitionend",function(){
  if(this.classList.contains("on"))setTimeout(function(){new maplibregl.Map({container:"map"});},150);},{once:true});
Reveal.on("slidechanged",show);Reveal.initialize().then(function(){document.querySelectorAll("section")[0].classList.add("on");});
</script></body></html>`

// TestCapture_ASlideIsTakenOnceItHasChanged_RealDB holds #3765 on a renderer
// with the 2 CPUs it is deployed with: a slide captured at the same time as
// another shows its own background, faded in whole, and the map it makes after
// it opened.
func TestCapture_ASlideIsTakenOnceItHasChanged_RealDB(t *testing.T) {
	endpoint := headlesstest.StartWithCPUs(t, 2)
	// Two replicas, which do not wait for each other's turn.
	replica := func() *Service {
		s := &Service{gate: capturegate.New()}
		s.Bind(headless.New(endpoint, nil), func(p string, _ http.Header) (headless.File, bool) {
			switch p {
			case "/portal/refs/runtime.js":
				return headless.File{Body: []byte(runtime), ContentType: "text/javascript"}, true
			case "/portal/refs/maps.js":
				return headless.File{Body: []byte(mapRuntime), ContentType: "text/javascript"}, true
			case "/portal/refs/tile":
				time.Sleep(400 * time.Millisecond)
				return headless.File{Body: []byte("tile"), ContentType: "text/plain"}, true
			}
			return headless.File{}, false
		}, tilepage.CaptureRoutes{})
		return s
	}
	third, first := replica(), replica()
	at := func(pic Picture, x, y int) color.RGBA {
		img, _, err := image.Decode(bytes.NewReader(pic.Image))
		if !assert.NoError(t, err) {
			return color.RGBA{}
		}
		return color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
	}
	for range 5 {
		var wg sync.WaitGroup
		for slide, s := range map[int]*Service{3: third, 1: first} {
			wg.Go(func() {
				ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
				defer cancel()
				got, err := s.Capture(ctx, Request{Document: []byte(changing), Slide: slide, Who: t.Name()})
				if !assert.NoError(t, err) || !assert.Len(t, got.Pictures, 1) {
					return
				}
				pic := got.Pictures[0]
				assert.Empty(t, pic.Notes)
				if slide == 1 {
					assert.Equal(t, color.RGBA{R: 20, G: 20, B: 60, A: 255}, at(pic, 400, 400))
					return
				}
				assert.Equal(t, color.RGBA{R: 240, G: 240, B: 240, A: 255}, at(pic, 400, 400), "the slide's own background")
				assert.Equal(t, color.RGBA{R: 10, G: 90, B: 10, A: 255}, at(pic, 100, 100), "its map is drawn")
			})
		}
		wg.Wait()
	}
}
