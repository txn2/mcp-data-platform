//go:build integration

package headless

import (
	"context"
	"image"
	"image/color"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"testing"
	"time"
)

// submitter posts JSON to another origin, which the browser asks first, and
// paints green when it reads the answer.
const submitter = `<!DOCTYPE html><html><head><style>html,body{margin:0;height:100%}</style></head><body><script>
window.sent = fetch("https://platform.example.com/endpoints/join", {method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify({email: "a@example.com"})})
  .then(function(r){ return r.json(); })
  .then(function(b){ document.body.style.background = b.ok ? "rgb(0,200,0)" : "rgb(200,0,0)"; return ""; }, function(){ document.body.style.background = "rgb(0,0,200)"; return ""; });
</script></body></html>`

// TestRendererIntegration_AWriteToAnotherOriginIsRefused_RealDB: the browser's
// preflight arrives as one, and the write its answer allows is refused, so the
// failed list names the write, not the preflight; refused by Preflight, it
// names the preflight's reason.
func TestRendererIntegration_AWriteToAnotherOriginIsRefused_RealDB(t *testing.T) {
	r := New(startRenderer(t, nil, nil), nil)
	draw := func(listed bool) (*Shot, []string) {
		var mu sync.Mutex
		var got []string
		note := func(s string) { mu.Lock(); defer mu.Unlock(); got = append(got, s) }
		p := Page{Document: []byte(submitter), Ready: AfterLoad("window.sent"), Width: 200, Height: 100}
		p.Preflight = func(_ *url.URL, h http.Header) (File, bool) {
			note("asked " + h.Get("Access-Control-Request-Method"))
			if !listed {
				return File{Status: http.StatusForbidden, Reason: "not that origin"}, true
			}
			return File{Status: http.StatusNoContent, Header: map[string]string{
				"Access-Control-Allow-Origin": h.Get("Origin"), "Access-Control-Allow-Methods": "POST", "Access-Control-Allow-Headers": "Content-Type",
			}}, true
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		shot, err := r.Shot(ctx, p)
		if err != nil {
			t.Fatalf("Shot: %v", err)
		}
		return shot, got
	}
	painted := func(s *Shot, c color.RGBA) bool {
		return share(shotPNG(t, s.Image), image.Rect(0, 0, 200, 100), c, 12) > 0.95
	}

	shot, got := draw(true)
	if !slices.Equal(got, []string{"asked POST"}) || len(shot.Failed) != 1 || shot.Failed[0].Reason != WriteRefused("POST") {
		t.Errorf("writes refused: %v, failed %v", got, shot.Failed)
	}
	shot, got = draw(false)
	if !slices.Equal(got, []string{"asked POST"}) || !painted(shot, color.RGBA{B: 200}) || len(shot.Failed) != 1 || shot.Failed[0].Reason != "not that origin" {
		t.Errorf("origin not listed: %v, failed %v", got, shot.Failed)
	}
}
