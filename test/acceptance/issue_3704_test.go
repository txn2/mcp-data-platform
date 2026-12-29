//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Issue #3704: an HTML file over 2 MB was offered as a download on every page
// that shows a file. It is drawn up to 32 MB: on the page of an asset, of an
// earlier version of it and of a resource, behind a shared link, in a shared
// collection and in the administrator's assets. Its text is still edited up to
// 2 MB, and the button for it says so.
//
// The files are stored the way large ones are: assets by a script's
// platform.export, as save_asset takes 10 MB, and the resource by the portal's
// upload. What a page shows is decided in the browser, so
// ui/e2e/large-html opens each one and waits for what the document's own
// script writes. It prints how long each took.
//
// Wire forms: run_script's args is an object holding an integer and a string;
// manage_asset's sections is an array of objects and its other arguments are
// strings; the resource is a multipart form. Each is sent in its one form.

const mb3704 = 1 << 20

// html3704 is an HTML document of exactly size bytes whose script writes mark.
// The script in script3704 builds the same one.
func html3704(size int, mark string) string {
	head, tail := `<!doctype html><html><head><title>Stores</title></head><body><p id="drawn">Waiting</p><script>const data="`,
		`";document.getElementById("drawn").textContent="Drawn `+mark+`";</script></body></html>`
	return head + strings.Repeat("x", size-len(head)-len(tail)) + tail
}

const script3704 = `def main():
    """Exports a page of the size asked for."""
    head = '<!doctype html><html><head><title>Stores</title></head><body><p id="drawn">Waiting</p><script>const data="'
    tail = '";document.getElementById("drawn").textContent="Drawn ' + run.params["mark"] + '";</script></body></html>'
    platform.export(name = %q, rows = head + "x" * (run.params["size"] - len(head) - len(tail)) + tail, format = "html")
`

// asset3704 stores an HTML asset of size bytes, one version for each mark.
func asset3704(t *testing.T, c *client, size int, marks ...string) string {
	t.Helper()
	name := "acc-3704-" + unique1579()
	c.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3704: exports a large page.",
		"source": fmt.Sprintf(script3704, name),
		"params": []any{
			map[string]any{"name": "size", "type": "int", "required": true},
			map[string]any{"name": "mark", "type": "string", "required": true},
		},
	}, map[string]any{"size": 1000, "mark": "draft"})
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	id := ""
	for _, mark := range marks {
		run := c.call("run_script", map[string]any{"name": name, "args": map[string]any{"size": size, "mark": mark}, "wait_seconds": 120})
		if run["status"] != "succeeded" {
			t.Fatalf("exporting a page of %d bytes: %v", size, run)
		}
		outputs := listOf(run, "outputs")
		if len(outputs) != 1 {
			t.Fatalf("the run wrote %v, want one output", run["outputs"])
		}
		wrote := asString(outputs[0]["asset_id"])
		if wrote == "" || (id != "" && wrote != id) {
			t.Fatalf("the run wrote asset %q, want one more version of %q", wrote, id)
		}
		if id == "" {
			t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/portal/assets/"+wrote, nil) })
		}
		id = wrote
	}
	return id
}

// sharedCollection3704 puts assets in a collection anyone with the link opens,
// and returns the link's path.
func sharedCollection3704(t *testing.T, c *client, assets ...string) string {
	t.Helper()
	items := make([]any, 0, len(assets))
	for _, id := range assets {
		items = append(items, map[string]any{"asset_id": id})
	}
	id := collection1832(t, c, "acc-3704-"+unique1579(), []any{map[string]any{"title": "Pages", "items": items}})
	status, out := c.rest(http.MethodPost, "/api/v1/portal/collections/"+id+"/shares", jsonBody(t, map[string]any{"access_mode": "public", "expires_in": "1h"}))
	_, path, found := strings.Cut(asString(out["share_url"]), "/portal/")
	if status != http.StatusCreated || !found {
		t.Fatalf("sharing the collection: %d %v", status, out)
	}
	return "/portal/" + path
}

// case3704 is one page ui/e2e/large-html opens (its Case).
type case3704 struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Open  bool   `json:"open,omitempty"`
	Drawn string `json:"drawn,omitempty"`
	Says  string `json:"says,omitempty"`
	Edit  string `json:"edit,omitempty"`
}

func browser3704(t *testing.T, cases ...case3704) {
	t.Helper()
	raw, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/large-html/playwright.config.ts")
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(os.Environ(), "LARGE_HTML_BASE_URL="+baseURL(), "LARGE_HTML_API_KEY="+devAPIKey(), "LARGE_HTML_CASES="+string(raw))
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("a page did not show what it holds: %v", err)
	}
}

func notEdited3704(mb int) string {
	return fmt.Sprintf("This file is %d MB. Files up to 2 MB can be edited here.", mb)
}

func TestIssue3704_APageOf3And10And31MBIsDrawnWhereItIsReadAndBehindALink(t *testing.T) {
	c := connect(t)
	var cases []case3704
	for _, mb := range []int{3, 10, 31} {
		mark := fmt.Sprintf("%d MB", mb)
		id := asset3704(t, c, mb*mb3704, mark)
		cases = append(cases,
			case3704{Name: mark + ", asset page", Path: "/portal/assets/" + id, Drawn: "Drawn " + mark, Edit: notEdited3704(mb)},
			case3704{Name: mark + ", shared link", Path: issue2501PublicShare(t, c, id), Open: true, Drawn: "Drawn " + mark})
	}
	browser3704(t, cases...)
}

func TestIssue3704_APageOf3MBIsDrawnOnEveryOtherSurface(t *testing.T) {
	c := connect(t)
	id := asset3704(t, c, 3*mb3704, "first", "second")
	resource, mime := uploadResource1568(t, c, "acc-3704-"+unique1579()+".html", "text/html", []byte(html3704(3*mb3704, "resource")))
	if mime != "text/html" {
		t.Fatalf("the resource is stored as %q", mime)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/resources/"+resource, nil) })
	browser3704(t,
		case3704{Name: "resource", Path: "/portal/resources/" + resource, Drawn: "Drawn resource", Edit: notEdited3704(3)},
		case3704{Name: "earlier version", Path: "/portal/assets/" + id + "?version=1", Drawn: "Drawn first"},
		case3704{Name: "shared collection", Path: sharedCollection3704(t, c, id) + "/items/" + id + "/view", Open: true, Drawn: "Drawn second"},
		case3704{Name: "administrator's assets", Path: "/portal/admin/assets/" + id, Drawn: "Drawn second"})
}

func TestIssue3704_APageOf33MBIsADownloadThatNamesTheLimit(t *testing.T) {
	c := connect(t)
	id := asset3704(t, c, 33*mb3704, "too much")
	const says = "This file is 33 MB. Up to 32 MB can be shown in the preview."
	browser3704(t,
		case3704{Name: "asset page", Path: "/portal/assets/" + id, Says: says, Edit: notEdited3704(33)},
		case3704{Name: "shared link", Path: issue2501PublicShare(t, c, id), Open: true, Says: says})
}

// The routes the pages read answer the whole of a 31 MB document.
func TestIssue3704_EveryRouteServesTheWholeOf31MB(t *testing.T) {
	c := connect(t)
	want := html3704(31*mb3704, "whole")
	id := asset3704(t, c, 31*mb3704, "whole")
	resource, _ := uploadResource1568(t, c, "acc-3704-"+unique1579()+".html", "text/html", []byte(want))
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/resources/"+resource, nil) })
	for _, path := range []string{
		"/api/v1/portal/assets/" + id + "/content",
		"/api/v1/portal/assets/" + id + "/versions/1/content",
		"/api/v1/admin/assets/" + id + "/content",
		"/api/v1/admin/assets/" + id + "/versions/1/content",
		"/api/v1/resources/" + resource + "/content",
		issue2501PublicShare(t, c, id) + "/content",
		sharedCollection3704(t, c, id) + "/items/" + id + "/content",
	} {
		req, err := http.NewRequestWithContext(c.ctx, http.MethodGet, c.base+path, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(path, "/api/") {
			req.Header.Set("Authorization", "Bearer "+c.apiKey)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		got, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK || string(got) != want {
			t.Errorf("%s: status %d, %d bytes, error %v; want the %d bytes stored", path, res.StatusCode, len(got), err, len(want))
		}
	}
}
