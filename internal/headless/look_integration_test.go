//go:build integration

package headless

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"testing"
	"time"

	"golang.org/x/image/webp"
)

// secureProbe paints the page green when it runs in a secure context with Web
// Crypto, and red when it does not (#3028).
const secureProbe = `<!DOCTYPE html><html><head><style>html,body{margin:0;height:100%}</style></head><body><script>
document.body.style.background = (window.isSecureContext && typeof crypto.subtle === "object") ? "rgb(0,200,0)" : "rgb(200,0,0)";
</script></body></html>`

func shotPNG(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("the picture is not a PNG: %v", err)
	}
	return img
}

func TestRendererIntegration_APageIsDrawnInASecureContext_RealDB(t *testing.T) {
	r := New(startRenderer(t, nil, nil), nil)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	got, err := r.Shot(ctx, Page{Document: []byte(secureProbe), Ready: settled, Width: 200, Height: 100})
	if err != nil {
		t.Fatalf("Shot: %v", err)
	}
	if share := share(shotPNG(t, got.Image), image.Rect(0, 0, 200, 100), color.RGBA{G: 200}, 12); share < 0.95 {
		t.Fatalf("the page drew its insecure fallback: %.1f%% green", 100*share)
	}
}

// leaver registers a service worker and writes storage; finder paints red when
// either is there.
const (
	leaver = `<!DOCTYPE html><html><body><script>
localStorage.setItem("mark", "left");
window.registered = navigator.serviceWorker ? navigator.serviceWorker.register("/sw.js").then(function(){return ""}, function(){return ""}) : Promise.resolve("");
</script></body></html>`
	finder = `<!DOCTYPE html><html><head><style>html,body{margin:0;height:100%}</style></head><body><script>
var left = localStorage.getItem("mark") || (navigator.serviceWorker && navigator.serviceWorker.controller);
document.body.style.background = left ? "rgb(200,0,0)" : "rgb(0,200,0)";
</script></body></html>`
	worker = `self.addEventListener("fetch", function(e){ e.respondWith(new Response("<body style='background:rgb(200,0,0)'>", {headers:{"Content-Type":"text/html"}})); });`
)

func TestRendererIntegration_NothingAPageLeavesReachesTheNextCapture_RealDB(t *testing.T) {
	r := New(startRenderer(t, nil, nil), nil)
	files := func(path string, _ http.Header) (File, bool) {
		if path == "/sw.js" {
			return File{Body: []byte(worker), ContentType: "text/javascript"}, true
		}
		return File{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if _, err := r.Shot(ctx, Page{Document: []byte(leaver), Files: files, Ready: `window.registered.then(function(){return new Promise(function(r){setTimeout(function(){r("")},1000)})})`, Width: 100, Height: 100}); err != nil {
		t.Fatalf("the first capture: %v", err)
	}
	got, err := r.Shot(ctx, Page{Document: []byte(finder), Files: files, Ready: settled, Width: 100, Height: 100})
	if err != nil {
		t.Fatalf("the second capture: %v", err)
	}
	if share := share(shotPNG(t, got.Image), image.Rect(0, 0, 100, 100), color.RGBA{G: 200}, 12); share < 0.95 {
		t.Fatalf("the second capture saw what the first left: %.1f%% green", 100*share)
	}
}

// menuPage is dark under a dark color scheme, and shows a blue menu once its
// button is clicked. The menu is in the document from the start, hidden, as
// most pages hold one: wait_for waits for it to be shown, not to exist.
const menuPage = `<!DOCTYPE html><html><head><style>
html,body{margin:0;height:100%;background:#fff}
@media (prefers-color-scheme: dark){html,body{background:#000}}
#open-menu{position:absolute;left:0;top:0;width:50px;height:20px}
.menu{display:none;position:absolute;left:100px;top:300px;width:200px;height:100px;background:rgb(0,0,220)}
</style></head><body><button id="open-menu" onclick="setTimeout(function(){document.querySelector('.menu').style.display='block'},200)">Menu</button>
<div class="menu"></div><input id="q"></body></html>`

func TestRendererIntegration_DarkMode_StepsAndAClipInTheFormatAsked_RealDB(t *testing.T) {
	r := New(startRenderer(t, nil, nil), nil)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	page := Page{Document: []byte(menuPage), Ready: settled, Width: 400, Height: 500, Dark: true, Clip: &Rect{X: 0, Y: 450, Width: 100, Height: 50}}
	dark, err := r.Shot(ctx, page)
	if err != nil {
		t.Fatalf("dark: %v", err)
	}
	if share := share(shotPNG(t, dark.Image), image.Rect(0, 0, 100, 50), color.RGBA{}, 12); share < 0.95 {
		t.Fatalf("color_scheme dark drew %.1f%% black", 100*share)
	}
	page.Dark = false
	light, err := r.Shot(ctx, page)
	if err != nil {
		t.Fatalf("light: %v", err)
	}
	if share := share(shotPNG(t, light.Image), image.Rect(0, 0, 100, 50), color.RGBA{R: 255, G: 255, B: 255}, 12); share < 0.95 {
		t.Fatalf("the default drew %.1f%% white", 100*share)
	}

	page = Page{
		Document: []byte(menuPage), Ready: settled, Width: 400, Height: 500,
		Steps:        []Step{{Action: StepFill, Selector: "#q", Value: "orders"}, {Action: StepClick, Selector: "#open-menu"}, {Action: StepWaitFor, Selector: ".menu"}},
		ClipSelector: ".menu", OutputWidth: 100, Format: FormatWebP,
	}
	menu, err := r.Shot(ctx, page)
	if err != nil {
		t.Fatalf("menu: %v", err)
	}
	if menu.ContentType != "image/webp" || menu.Width != 100 || menu.Height != 50 {
		t.Fatalf("got %s %dx%d, want image/webp 100x50", menu.ContentType, menu.Width, menu.Height)
	}
	img, err := webp.Decode(bytes.NewReader(menu.Image))
	if err != nil {
		t.Fatalf("the picture is not a WebP: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 100 || b.Dy() != 50 {
		t.Fatalf("the WebP is %dx%d, want 100x50", b.Dx(), b.Dy())
	}
	if share := share(img, img.Bounds(), color.RGBA{B: 220}, 24); share < 0.9 {
		t.Fatalf("the clip shows %.1f%% of the open menu", 100*share)
	}

	page.Steps = []Step{{Action: StepWaitFor, Selector: ".never"}}
	_, err = r.Shot(ctx, page)
	var pe *PageError
	if !errors.As(err, &pe) || pe.Msg != `step 1 (wait_for ".never") did not appear within 10 seconds` {
		t.Fatalf("a step that never appears: %v", err)
	}
}
