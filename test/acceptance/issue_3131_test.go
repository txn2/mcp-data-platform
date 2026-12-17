//go:build integration

package acceptance

import (
	"bytes"
	"fmt"
	"image/png"
	"strings"
	"testing"

	"golang.org/x/image/webp"
)

// Acceptance for #3131: manage_asset capture takes the resource destination
// export takes and files the picture there, a second capture to the same
// address writing its next version; a script makes the same call through
// platform.call, as a write, so a draft refuses it unless it allows writes.
// A caller who cannot write the destination is refused before anything is
// drawn.
//
// Wire forms: manage_asset capture takes action and asset_id as strings,
// format as a string, output_width as an integer and resource as an object
// whose path, filename and scope are strings; manage_script run_draft takes
// name as a string and allow_writes as a boolean, sent true, false and left
// out; a script's platform.call passes the same arguments as a dict.

// card3131 is a green card, the shape a weekly summary card has.
const card3131 = `<!doctype html><html><body style="margin:0;background:rgb(0,170,0)"><h1 style="color:#fff;font:48px sans-serif;padding:40px">Sign-ups this week</h1></body></html>`

// filed3131 captures with resource and answers the resource filed.
func filed3131(t *testing.T, c *client, args map[string]any) map[string]any {
	t.Helper()
	got, refusal := capture2980(t, c, args)
	if refusal != "" {
		t.Fatalf("capture with resource: %s", refusal)
	}
	res := asMap(got.out["resource"])
	if asString(res["reference"]) == "" {
		t.Fatalf("capture filed nothing: %v", got.out)
	}
	ref := asString(res["reference"])
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref, "force": true})
	})
	return res
}

// TestIssue3131_ACaptureIsFiledAndAgainIsItsNextVersion: a PNG of the asset
// at the folder and filename named, the same address again its version 2.
func TestIssue3131_ACaptureIsFiledAndAgainIsItsNextVersion(t *testing.T) {
	c := connectAs(t, keyOwner2604)
	id := save2980(t, c, "acc-3131-card", card3131)
	folder := "cards3131-" + unique1579()
	dest := map[string]any{"path": folder, "filename": "weekly.png"}
	first := filed3131(t, c, map[string]any{"asset_id": id, "resource": dest})
	if first["path"] != folder || first["filename"] != "weekly.png" || first["content_type"] != "image/png" || first["version"] != float64(1) {
		t.Errorf("filed as %v", first)
	}
	img, err := png.Decode(strings.NewReader(resourceContent1775(t, c, asString(first["resource_id"]))))
	if err != nil {
		t.Fatalf("the filed picture is not a PNG: %v", err)
	}
	if r, g, _, _ := img.At(10, 300).RGBA(); g>>8 < 150 || r>>8 > 40 {
		t.Errorf("the filed picture is not the card")
	}
	second := filed3131(t, c, map[string]any{"asset_id": id, "resource": dest})
	if second["resource_id"] != first["resource_id"] || second["version"] != float64(2) {
		t.Errorf("the same address again filed %v, not version 2 of %v", second, first["resource_id"])
	}
}

// TestIssue3131_AWebPAtAWidth: format webp with output_width files a webp of
// that width, under the filename given with the extension the format takes.
func TestIssue3131_AWebPAtAWidth(t *testing.T) {
	c := connectAs(t, keyOwner2604)
	id := save2980(t, c, "acc-3131-webp", card3131)
	res := filed3131(t, c, map[string]any{"asset_id": id, "format": "webp", "output_width": 600, "resource": map[string]any{"path": "cards3131-" + unique1579(), "filename": "card.png"}})
	if res["content_type"] != "image/webp" || res["filename"] != "card.webp" {
		t.Errorf("filed as %v", res)
	}
	img, err := webp.Decode(bytes.NewReader([]byte(resourceContent1775(t, c, asString(res["resource_id"])))))
	if err != nil {
		t.Fatalf("the filed picture is not a webp: %v", err)
	}
	if w := img.Bounds().Dx(); w != 600 {
		t.Errorf("the webp is %d px wide", w)
	}
}

// TestIssue3131_AScriptFilesItAndADraftReportsIt: a script's capture is a
// write: a draft without allow_writes is refused naming the call and files
// nothing, and with it files the picture and lists the write.
func TestIssue3131_AScriptFilesItAndADraftReportsIt(t *testing.T) {
	c := connectAs(t, keyOwner2604)
	id := save2980(t, c, "acc-3131-script", card3131)
	folder := "cards3131-" + unique1579()
	name := "acceptance-3131-" + unique1579()
	created := c.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3131: a weekly card filed as a picture.",
		"source": fmt.Sprintf(`
def main():
    """Files the weekly card as a picture."""
    res = platform.call("manage_asset", {"action": "capture", "asset_id": %q, "resource": {"path": %q, "filename": "weekly.png"}})
    print("version=" + str(res["resource"]["version"]))
`, id, folder),
	}, nil)
	if status, _ := created["status"].(string); status == "invalid" {
		t.Fatalf("manage_script create refused: %v", created["findings"])
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	listed := func() int { return len(listed3089(t, c, folder)) }
	before := listed()

	for _, args := range []map[string]any{{"name": name}, {"name": name, "allow_writes": false}} {
		ran := draftRun1664(t, c, args)
		refused := asMap(ran["refused_write"])
		if ran["status"] != "failed" || refused["call"] != "manage_asset action=capture resource" {
			t.Errorf("%v: a draft's capture to a resource was not refused as a write: %v", args, ran)
		}
	}
	if n := listed(); n != before {
		t.Errorf("a refused draft filed a picture: %d files, %d before", n, before)
	}
	ran := draftRun1664(t, c, map[string]any{"name": name, "allow_writes": true})
	writes := asList(ran["writes"])
	if ran["status"] != "succeeded" || len(writes) != 1 || writes[0]["call"] != "manage_asset action=capture resource" {
		t.Errorf("a draft allowed to write: %v", ran)
	}
	if n := listed(); n != 1 {
		t.Errorf("the folder holds %d files after the script filed its picture", n)
	}
	t.Cleanup(func() {
		out := c.call("manage_resource", map[string]any{"action": "list", "path": folder, "limit": 10})
		for _, r := range asList(out["resources"]) {
			_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": asString(r["reference"]), "force": true})
		}
	})
}

// TestIssue3131_ADestinationTheCallerCannotWriteIsRefused: the global
// library, which only an administrator writes, is refused and holds nothing.
func TestIssue3131_ADestinationTheCallerCannotWriteIsRefused(t *testing.T) {
	c := connectAs(t, keyOwner2604)
	id := save2980(t, c, "acc-3131-refused", card3131)
	folder := "cards3131-" + unique1579()
	if _, refusal := capture2980(t, c, map[string]any{"asset_id": id, "resource": map[string]any{"path": folder, "filename": "x.png", "scope": "global"}}); refusal == "" {
		t.Fatal("a capture was filed in a library its caller cannot write")
	}
	if n := len(listed3089(t, connect(t), folder)); n != 0 {
		t.Errorf("the refused capture left %d files", n)
	}
}
