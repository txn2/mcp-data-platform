//go:build integration

package headless

import (
	"context"
	"image"
	"image/color"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mapRuntime is a map runtime with the members the tracker reads. A map paints
// its element green once its tile has arrived and a frame has been drawn, and
// says idle after a frame with nothing left to load, as MapLibre does.
const mapRuntime = `(function(){
function Map(o){
  this.on={};this.tile=false;this.moving=false;this.el=document.getElementById(o.container);
  var m=this;
  fetch(o.tile).then(function(){m.tile=true;m.triggerRepaint();});
}
Map.VERSION="6";
Map.prototype={
  loaded:function(){return this.tile;},areTilesLoaded:function(){return this.tile;},isMoving:function(){return this.moving;},
  once:function(e,fn){(this.on[e]=this.on[e]||[]).push(fn);},
  fire:function(e){(this.on[e]||[]).splice(0).forEach(function(fn){fn();});},
  remove:function(){this.gone=true;this.fire("remove");},
  triggerRepaint:function(){var m=this;requestAnimationFrame(function(){
    if(m.gone||!m.tile)return;
    m.el.style.background="rgb(0,200,0)";
    m.fire("idle");
  });}
};
window.maplibregl={Map:Map};
})();`

const mapHead = `<!DOCTYPE html><html><head><style>html,body{margin:0}div{height:100px;width:200px}iframe{border:0;display:block;height:100px;width:200px}</style><script src="/maps.js"></script></head><body>`

// mapPage is a page of mapHead and body, with what its maps load: a tile that
// arrives after a while at /tile, and one that never does at /never.
func mapPage(t *testing.T, body string) Page {
	t.Helper()
	return Page{
		Document: []byte(mapHead + body + `</body></html>`), Width: 200, Height: 300, Scale: 1,
		Ready: AfterLoad(`""`), Maps: true, SettleWithin: 30 * time.Second,
		Files: func(path string, _ http.Header) (File, bool) {
			switch path {
			case "/maps.js":
				return File{Body: []byte(mapRuntime), ContentType: "text/javascript"}, true
			case "/framed.html":
				return File{Body: []byte(mapHead + `<div id="m"></div><script>new maplibregl.Map({container:"m",tile:"/tile"})</script></body></html>`), ContentType: "text/html"}, true
			case "/tile":
				time.Sleep(700 * time.Millisecond)
				return File{Body: []byte("tile"), ContentType: "text/plain", Header: map[string]string{"Access-Control-Allow-Origin": "*"}}, true
			case "/never":
				<-t.Context().Done()
				return File{}, false
			}
			return File{}, false
		},
	}
}

// drawnBands is how much of each 100 px band of a mapPage's picture is a drawn
// map.
func drawnBands(t *testing.T, got *Shot) []float64 {
	t.Helper()
	img := shotPNG(t, got.Image)
	out := []float64{}
	for y := 0; y < got.Height; y += 100 {
		out = append(out, share(img, image.Rect(0, y, 200, y+100), color.RGBA{G: 200}, 12))
	}
	return out
}

// TestRendererIntegration_APictureWaitsForEveryMap_RealDB holds #3729: a page
// is taken once every map on it is drawn, one in a frame included, and again
// after a step opens another; one whose tile never arrives is taken at the
// deadline and says so.
func TestRendererIntegration_APictureWaitsForEveryMap_RealDB(t *testing.T) {
	r := New(startRenderer(t, nil, nil), nil)
	shoot := func(t *testing.T, p Page) *Shot {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		got, err := r.Shot(ctx, p)
		require.NoError(t, err)
		return got
	}
	const first = `<div id="a"></div><script>var a=new maplibregl.Map({container:"a",tile:"/tile"});</script>`

	t.Run("in the page and in its frames", func(t *testing.T) {
		got := shoot(t, mapPage(t, first+`<iframe src="/framed.html"></iframe>`+
			`<iframe sandbox="allow-scripts" src="/framed.html"></iframe>`))
		assert.False(t, got.Unsettled)
		for i, green := range drawnBands(t, got) {
			assert.Greater(t, green, 0.95, "map %d", i+1)
		}
	})
	t.Run("one the page makes once it is asked about them", func(t *testing.T) {
		for _, page := range []string{
			`<div id="a"></div><script>addEventListener("load",function(){setTimeout(function(){new maplibregl.Map({container:"a",tile:"/tile"});},300);});</script>`,
			`<div id="a"></div><script>fetch("/tile").then(function(){new maplibregl.Map({container:"a",tile:"/tile"});});</script>`,
		} {
			got := shoot(t, mapPage(t, page))
			assert.False(t, got.Unsettled)
			assert.Greater(t, drawnBands(t, got)[0], 0.95, page)
		}
	})
	t.Run("one a step opens", func(t *testing.T) {
		p := mapPage(t, first+`<div id="b"></div><button id="open">Open</button><script>
document.getElementById("open").onclick=function(){new maplibregl.Map({container:"b",tile:"/tile"});};</script>`)
		p.Steps = []Step{{Action: StepClick, Selector: "#open"}}
		got := shoot(t, p)
		assert.False(t, got.Unsettled)
		assert.Greater(t, drawnBands(t, got)[1], 0.95, "the map the step opened")
	})
	t.Run("one that never draws, and one a step opens that never does", func(t *testing.T) {
		p := mapPage(t, `<div id="a"></div><script>new maplibregl.Map({container:"a",tile:"/never"});</script>`)
		p.SettleWithin = time.Second
		got := shoot(t, p)
		assert.True(t, got.Unsettled)
		assert.True(t, got.MapsUnfinished)
		assert.NotEmpty(t, got.Image)

		p = mapPage(t, first+`<div id="b"></div><button id="open">Open</button><script>
document.getElementById("open").onclick=function(){new maplibregl.Map({container:"b",tile:"/never"});};</script>`)
		p.SettleWithin, p.Steps = 3*time.Second, []Step{{Action: StepClick, Selector: "#open"}}
		got = shoot(t, p)
		assert.True(t, got.Unsettled)
		assert.True(t, got.MapsUnfinished)
		assert.Greater(t, drawnBands(t, got)[0], 0.95, "the map drawn before the step")
	})
	t.Run("one the page removed is not waited for", func(t *testing.T) {
		got := shoot(t, mapPage(t, first+`<script>new maplibregl.Map({container:"a",tile:"/never"}).remove();</script>`))
		assert.False(t, got.Unsettled)
		assert.Greater(t, drawnBands(t, got)[0], 0.95)
	})
	t.Run("the runtime is the page's own", func(t *testing.T) {
		p := mapPage(t, first)
		p.Ready = AfterLoad(`(function(){
class Mine extends maplibregl.Map{name(){return "mine";}}
var mine=new Mine({container:"a",tile:"/tile"});
return a instanceof maplibregl.Map&&maplibregl.Map.VERSION==="6"&&mine.name()==="mine"&&window.__mapCount()===2?"":"the runtime was changed";})()`)
		shoot(t, p)
	})
}

// TestRendererIntegration_ATransitionStartsAnother_RealDB holds #3765: an
// element takes its color from the one it is in, so the transition of its color
// starts only once the outer one has ended, and the picture shows both ended.
func TestRendererIntegration_ATransitionStartsAnother_RealDB(t *testing.T) {
	r := New(startRenderer(t, nil, nil), nil)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	got, err := r.Shot(ctx, Page{
		Document: []byte(`<!DOCTYPE html><html><head><style>body{margin:0}div,b,i{transition:color 1s;display:block}div{color:rgb(200,0,0)}div.on{color:rgb(0,200,0)}i{height:300px;background:currentColor}</style></head>` +
			`<body><div id="d"><b><i></i></b></div></body></html>`),
		Width: 200, Height: 300, Scale: 1,
		Ready: `new Promise(function(r){requestAnimationFrame(function(){document.getElementById("d").className="on";requestAnimationFrame(function(){r("");});});})`,
	})
	require.NoError(t, err)
	assert.Greater(t, drawnBands(t, got)[0], 0.95, "the color the page changed to")
}
