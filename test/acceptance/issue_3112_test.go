//go:build integration

package acceptance

import (
	"strings"
	"testing"
	"time"
)

// Acceptance for #3112: a page still busy at the capture's deadline is drawn
// as it stands, marked settled:false with a note, and never fails for being
// busy; SVG SMIL animations are paused with the CSS ones; a page that settles
// is answered settled:true as before.
//
// Wire forms: manage_site capture takes site, path and size as strings and
// full_page as a boolean, sent true and left out.

// busy3112 is a tall page whose canvas is redrawn on every animation frame,
// for ever, as a particle background is.
const busy3112 = `<!doctype html><body style="margin:0"><canvas id="c" width="800" height="600" style="display:block"></canvas>
<div style="height:9000px;background:linear-gradient(rgb(0,0,200),rgb(0,170,0))"></div><script>
var c = document.getElementById("c").getContext("2d"), n = 0;
(function frame(){ n++; c.fillStyle = "rgb(" + (n % 255) + ",0,0)"; c.fillRect(0, 0, 800, 600);
  for (var i = 0; i < 400; i++) { c.fillStyle = "rgba(255,255,255,0.5)"; c.fillRect((i * 37 + n * 3) % 800, (i * 53 + n * 2) % 600, 3, 3); }
  requestAnimationFrame(frame); })();
</script></body>`

// smil3112 is a square whose fill a SMIL animation switches from green to
// red halfway through every second; paused at its start it is green.
const smil3112 = `<!doctype html><body style="margin:0"><svg width="400" height="400"><rect width="400" height="400" fill="rgb(0,170,0)">
<animate attributeName="fill" values="rgb(0,170,0);rgb(220,0,0)" dur="1s" calcMode="discrete" repeatCount="indefinite"/></rect></svg></body>`

func site3112(t *testing.T, pages map[string]string) (*site2604, *client) {
	t.Helper()
	s := newSite2604(t, keyOwner2604, "acc3112-")
	owner := connectAtFor(t, baseURL(), keyOwner2604, 5*time.Minute)
	files := []map[string]any{}
	for path, body := range pages {
		files = append(files, map[string]any{"path": path, "content": body})
	}
	owner.call("manage_site", map[string]any{"command": "publish", "site": s.name, "note": "v1", "files": files})
	return s, owner
}

// TestIssue3112_ABusyPageIsDrawnAsItStands: the ticket's page, a canvas
// redrawn on every frame, captured whole at tablet size, answers its pictures
// within the deadline and the time taken for a last picture; a page it calls
// unsettled says so in a note.
func TestIssue3112_ABusyPageIsDrawnAsItStands(t *testing.T) {
	s, owner := site3112(t, map[string]string{"index.html": busy3112})
	start := time.Now()
	got, refusal := captureSite3066(t, owner, map[string]any{"site": s.name, "path": "/", "size": "tablet", "full_page": true})
	took := time.Since(start)
	if refusal != "" {
		t.Fatalf("a page busy on every frame failed after %s: %s", took, refusal)
	}
	// The capture's own deadline bounds the wait: a page that never settles
	// answers pictures, never the timeout refusal checked above.
	if len(got.pics) == 0 {
		t.Errorf("no pictures after %s", took)
	}
	settled, ok := got.out["settled"].(bool)
	if !ok {
		t.Fatalf("the answer says nothing of settled: %v", got.out)
	}
	notes := asJSON(got.out["notes"])
	if !settled && !strings.Contains(notes, "had not settled after 45 seconds") {
		t.Errorf("a page taken unsettled says nothing of it: %s", notes)
	}
	t.Logf("the busy page answered settled=%v after %s", settled, took)
}

// TestIssue3112_SMILIsPaused: a square switching colour every half second is
// drawn at its animation's start every time.
func TestIssue3112_SMILIsPaused(t *testing.T) {
	s, owner := site3112(t, map[string]string{"index.html": smil3112})
	for i := range 4 {
		got, refusal := capture2949(t, owner, map[string]any{"site": s.name, "path": "/"})
		if refusal != "" {
			t.Fatal(refusal)
		}
		if p := got.at(200, 200); p.G < 150 || p.R > 40 {
			t.Fatalf("capture %d drew the animation mid-way: %v", i+1, p)
		}
	}
}

// TestIssue3112_APageThatSettlesIsSettled: a still page is answered
// settled:true with no such note.
func TestIssue3112_APageThatSettlesIsSettled(t *testing.T) {
	s, owner := site3112(t, map[string]string{"index.html": `<!doctype html><body style="margin:0;background:rgb(0,170,0)"><h1>still</h1></body>`})
	for _, args := range []map[string]any{{"site": s.name}, {"site": s.name, "full_page": true}} {
		got, refusal := capture2949(t, owner, args)
		if refusal != "" {
			t.Fatal(refusal)
		}
		if got.out["settled"] != true || strings.Contains(asJSON(got.out["notes"]), "had not settled") {
			t.Errorf("%v: a still page answered %v", args, got.out)
		}
	}
}
