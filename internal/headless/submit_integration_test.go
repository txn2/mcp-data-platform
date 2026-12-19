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

// TestRendererIntegration_AWriteToAnotherOriginIsAskedForFirst_RealDB: the
// browser's preflight arrives as one, Page.Preflight's answer lets the write
// through, and Page.Write receives its body and the page reads its answer.
// With no Write the failed list names the write, not the preflight; refused
// by Preflight, it names the preflight's reason and nothing is written.
func TestRendererIntegration_AWriteToAnotherOriginIsAskedForFirst_RealDB(t *testing.T) {
	r := New(startRenderer(t, nil, nil), nil)
	draw := func(listed, writes bool) (*Shot, []string) {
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
		if writes {
			p.Write = func(method string, _ *url.URL, own bool, h http.Header, body []byte) (File, bool) {
				note(method + " " + string(body))
				if own {
					t.Error("a write to another origin is said to be the page's own")
				}
				return File{Status: http.StatusCreated, ContentType: "application/json", Body: []byte(`{"ok":true}`), Header: map[string]string{"Access-Control-Allow-Origin": h.Get("Origin")}}, true
			}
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

	shot, got := draw(true, true)
	if !slices.Equal(got, []string{"asked POST", `POST {"email":"a@example.com"}`}) || !painted(shot, color.RGBA{G: 200}) || len(shot.Failed) != 0 {
		t.Errorf("written: %v, failed %v", got, shot.Failed)
	}
	shot, got = draw(true, false)
	if !slices.Equal(got, []string{"asked POST"}) || len(shot.Failed) != 1 || shot.Failed[0].Reason != WriteRefused("POST") {
		t.Errorf("writes refused: %v, failed %v", got, shot.Failed)
	}
	shot, got = draw(false, true)
	if !slices.Equal(got, []string{"asked POST"}) || !painted(shot, color.RGBA{B: 200}) || len(shot.Failed) != 1 || shot.Failed[0].Reason != "not that origin" {
		t.Errorf("origin not listed: %v, failed %v", got, shot.Failed)
	}
}
