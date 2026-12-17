//go:build integration

package acceptance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg" // decodes a jpeg capture
	_ "image/png"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	_ "golang.org/x/image/webp" // decodes a webp capture
)

// Acceptance for #2980: an agent looks at an asset it saved, as a person
// will see it, with manage_asset action=capture.
//
// Wire forms: manage_asset capture takes asset_id as a string; size as the
// string phone or desktop, and left out; slide as the integer 3, the string
// "3" and the string "all", and left out; version as an integer. Each is sent
// as literal tools/call params.

// captured2980 is what one capture answered: its JSON and its pictures.
type captured2980 struct {
	out  map[string]any
	pics []image.Image
}

func capture2980(t *testing.T, c *client, args map[string]any) (captured2980, string) {
	t.Helper()
	args["action"] = "capture"
	return captureWith2980(t, c, "manage_asset", args)
}

// captureWith2980 is a tool's capture with every picture it returns.
func captureWith2980(t *testing.T, c *client, tool string, args map[string]any) (captured2980, string) {
	t.Helper()
	res, text, err := c.callRaw(tool, args)
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	if res.IsError {
		return captured2980{}, text
	}
	got := captured2980{}
	for _, content := range res.Content {
		pic, ok := content.(*mcp.ImageContent)
		if !ok {
			continue
		}
		// Each picture is in the format it declares: png unless the call
		// asked for jpeg or webp.
		img, format, err := image.Decode(bytes.NewReader(pic.Data))
		if err != nil || pic.MIMEType != "image/"+format {
			t.Fatalf("a picture declared %s is %q: %v", pic.MIMEType, format, err)
		}
		got.pics = append(got.pics, img)
	}
	if err := json.Unmarshal([]byte(text), &got.out); err != nil {
		t.Fatalf("capture answered no JSON: %s: %v", text, err)
	}
	return got, ""
}

// pictures is the answer's pictures as JSON objects.
func (c captured2980) pictures() []map[string]any {
	list, _ := c.out["pictures"].([]any)
	out := make([]map[string]any, 0, len(list))
	for _, p := range list {
		if m, ok := p.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func save2980(t *testing.T, c *client, name, body string) string {
	t.Helper()
	out := c.call("save_asset", map[string]any{
		"name": name + "-" + unique1579(), "content_type": "text/html", "content": body,
		"description": "Acceptance #2980: an asset an agent captures.",
	})
	id, _ := out["asset_id"].(string)
	if id == "" {
		t.Fatalf("save_asset returned no asset_id: %v", out)
	}
	deleteAfter1875(t, c, id)
	return id
}

// deck2980 is a deck of n slides on the served slide runtime.
func deck2980(n int) string {
	var slides strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&slides, "<section><h1>Slide %d</h1></section>\n", i)
	}
	return `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8">
<link rel="stylesheet" href="/portal/vendor/reveal/reveal.css">
<link rel="stylesheet" href="/portal/vendor/reveal/theme/white.css">
</head><body>
<div class="reveal"><div class="slides">
` + slides.String() + `</div></div>
<script src="/portal/vendor/reveal/reveal.js"></script>
<script>Reveal.initialize({ hash: false });</script>
</body></html>`
}

// TestIssue2980_APhoneCaptureListsWhatDidNotLoad: size=phone returns a
// picture at a phone's width with the loads that failed; a page loading an
// mcp: reference it does not declare lists that load as failed.
func TestIssue2980_APhoneCaptureListsWhatDidNotLoad(t *testing.T) {
	c := connectAs(t, keyOwner2892)
	ref := dataAsset1875(t, c, fmt.Sprintf("%d", time.Now().UnixNano()))
	id := save2980(t, c, "acc-2980-page", `<!DOCTYPE html><html><body><h1>Launch plan</h1>
<img src="`+ref+`" alt="chart"><img src="/no-such-file-2980.png" alt="gone"></body></html>`)

	for _, size := range []string{"phone", "desktop", ""} {
		args := map[string]any{"asset_id": id}
		if size != "" {
			args["size"] = size
		}
		got, refusal := capture2980(t, c, args)
		if refusal != "" {
			t.Fatalf("size %q: refused: %s", size, refusal)
		}
		want := map[string]int{"phone": 390, "desktop": 1280, "": 1280}[size]
		if len(got.pics) != 1 || got.pics[0].Bounds().Dx() != want {
			t.Fatalf("size %q: want one picture %d px wide, got %d pictures %v", size, want, len(got.pics), got.out)
		}
		pics := got.pictures()
		if len(pics) != 1 || int(pics[0]["width"].(float64)) != want {
			t.Errorf("size %q: the answer's width: %v", size, got.out)
		}
		failed := text2892(pics[0]["failed"])
		if !strings.Contains(failed, ref) || !strings.Contains(failed, "not declared") {
			t.Errorf("size %q: the undeclared reference %s is not listed as failed: %s", size, ref, failed)
		}
		if !strings.Contains(failed, "no-such-file-2980.png") {
			t.Errorf("size %q: the file that did not load is not listed: %s", size, failed)
		}
	}
	if _, refusal := capture2980(t, c, map[string]any{"asset_id": id, "size": "watch"}); !strings.Contains(refusal, "phone") || !strings.Contains(refusal, "desktop") || !strings.Contains(refusal, "tablet") {
		t.Errorf("an unknown size was not refused: %q", refusal)
	}
}

// TestIssue2980_ADeckIsCapturedASlideOrEverySlide: slide=all returns one
// picture per slide; slide as an integer or its digits draws that slide; a
// slide past the deck's end is refused.
func TestIssue2980_ADeckIsCapturedASlideOrEverySlide(t *testing.T) {
	c := connectAs(t, keyOwner2892)
	id := save2980(t, c, "acc-2980-deck", deck2980(4))

	all, refusal := capture2980(t, c, map[string]any{"asset_id": id, "slide": "all"})
	if refusal != "" {
		t.Fatalf("slide=all: refused: %s", refusal)
	}
	if n, _ := all.out["slides"].(float64); n != 4 || len(all.pics) != 4 || len(all.pictures()) != 4 {
		t.Fatalf("slide=all: want 4 slides and 4 pictures, got %v slides, %d pictures: %v", all.out["slides"], len(all.pics), all.out)
	}
	for i, p := range all.pictures() {
		if int(p["slide"].(float64)) != i+1 {
			t.Errorf("picture %d names slide %v", i, p["slide"])
		}
	}
	for _, slide := range []any{3, "3"} {
		one, refusal := capture2980(t, c, map[string]any{"asset_id": id, "slide": slide})
		if refusal != "" {
			t.Fatalf("slide %#v: refused: %s", slide, refusal)
		}
		if pics := one.pictures(); len(one.pics) != 1 || len(pics) != 1 || int(pics[0]["slide"].(float64)) != 3 {
			t.Errorf("slide %#v: want slide 3 alone: %v", slide, one.out)
		}
	}
	first, refusal := capture2980(t, c, map[string]any{"asset_id": id})
	if refusal != "" || len(first.pics) != 1 || int(first.pictures()[0]["slide"].(float64)) != 1 {
		t.Errorf("no slide: want the first slide: %q %v", refusal, first.out)
	}
	if _, refusal := capture2980(t, c, map[string]any{"asset_id": id, "slide": 9}); !strings.Contains(refusal, "the deck has 4 slides") {
		t.Errorf("a slide past the end was not refused: %q", refusal)
	}
}

// TestIssue2980_RefusedAsGetRefuses: a caller who cannot open the asset is
// refused as get refuses them; nothing a capture draws is stored; an older
// version is drawn by number.
func TestIssue2980_RefusedAsGetRefuses(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	id := save2980(t, owner, "acc-2980-private", "<html><body><h1>Private plan</h1></body></html>")

	_, getText, err := peer.callRaw("manage_asset", map[string]any{"action": "get", "asset_id": id})
	if err != nil {
		t.Fatal(err)
	}
	_, refusal := capture2980(t, peer, map[string]any{"asset_id": id})
	// The same refusal and code; the hint's feedback sentence follows a
	// session's earlier refusals, so it is not part of what is compared.
	if refusal == "" || refusalOf2980(refusal) != refusalOf2980(getText) {
		t.Errorf("capture's refusal %q is not get's %q", refusal, getText)
	}

	owner.call("manage_asset", map[string]any{"action": "update", "asset_id": id, "content": "<html><body><h1>Revised plan</h1></body></html>"})
	old, refusal := capture2980(t, owner, map[string]any{"asset_id": id, "version": 1})
	if refusal != "" || len(old.pics) != 1 {
		t.Errorf("version 1: %q %v", refusal, old.out)
	}
	if _, refusal := capture2980(t, owner, map[string]any{"asset_id": id, "version": 99}); !strings.Contains(refusal, "no version 99") {
		t.Errorf("a version the asset does not have: %q", refusal)
	}
	// The captures wrote nothing: the asset is at the version the update made.
	if after := owner.call("manage_asset", map[string]any{"action": "get", "asset_id": id}); text2892(after["current_version"]) != "2" {
		t.Errorf("capturing changed the asset: current_version %v", after["current_version"])
	}
}

// refusalOf2980 is a refusal's message and code, without its hint.
func refusalOf2980(text string) string {
	before, _, _ := strings.Cut(text, " Hint:")
	return before
}
