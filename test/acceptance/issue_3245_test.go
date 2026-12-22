//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Issue #3245: manage_site capture draws several pages in one call. paths
// takes at most 10; path and paths together are refused; with accessibility
// and pictures false each path and size has its totals and its own problems,
// and a problem on several pages is listed once with its paths; pictures are
// labeled with their path and size; a 404 is its own entry.
//
// Wire forms: paths is sent as a JSON array of strings and as a string
// holding a JSON array, with the same answer; sizes as an array of strings;
// accessibility and pictures as booleans; path as a string beside paths.

// template3245 is a page of the site's one template: a picture with no text
// on every page, and a button with no name on the one that names it.
func template3245(title string, button bool) string {
	extra := ""
	if button {
		extra = `<button id="b"></button>`
	}
	return fmt.Sprintf(`<!doctype html><html lang="en"><head><title>%s</title></head><body><main><h1>%s</h1>
<img id="logo" src="/blue.png">%s</main></body></html>`, title, title, extra)
}

func site3245(t *testing.T) *site2604 {
	t.Helper()
	return site3075(t, "acc3245-",
		map[string]any{"path": "index.html", "content": template3245("Home", false)},
		map[string]any{"path": "guides/index.html", "content": template3245("Guides", true)},
		map[string]any{"path": "search/index.html", "content": template3245("Search", false)},
		map[string]any{"path": "blue.png", "content": solid2949(t), "encoding": "base64"})
}

// many3245 is one capture of several pages: what was found and each content
// block's text, an image as "<image>".
type many3245 struct {
	out    map[string]any
	blocks []string
}

func captureMany3245(t *testing.T, c *client, args map[string]any) (many3245, string) {
	t.Helper()
	args["command"] = "capture"
	res, text, err := c.callRaw("manage_site", args)
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	if res.IsError {
		return many3245{}, text
	}
	got := many3245{}
	for _, content := range res.Content {
		switch b := content.(type) {
		case *mcp.TextContent:
			got.blocks = append(got.blocks, b.Text)
		case *mcp.ImageContent:
			got.blocks = append(got.blocks, "<image>")
		}
	}
	if err := json.Unmarshal([]byte(text), &got.out); err != nil {
		t.Fatalf("capture answered no JSON: %s: %v", text, err)
	}
	return got, ""
}

func pages3245(t *testing.T, out map[string]any) []map[string]any {
	t.Helper()
	list, _ := out["pages"].([]any)
	pages := make([]map[string]any, 0, len(list))
	for _, p := range list {
		m, _ := p.(map[string]any)
		pages = append(pages, m)
	}
	return pages
}

func TestIssue3245_EachPathAndSizeWithAProblemOnEveryPageListedOnce(t *testing.T) {
	s := site3245(t)
	owner := connectAs(t, keyOwner2604)
	paths := []any{"/", "/guides/", "/search/"}
	raw, _ := json.Marshal(paths)
	for form, sent := range map[string]any{"array": paths, "string of JSON": string(raw)} {
		got, refusal := captureMany3245(t, owner, map[string]any{
			"site": s.name, "paths": sent, "sizes": []any{"phone", "desktop"}, "accessibility": true, "pictures": false,
		})
		if refusal != "" {
			t.Fatalf("%s: %s", form, refusal)
		}
		pages := pages3245(t, got.out)
		if len(pages) != 6 {
			t.Fatalf("%s: %d entries, want one for each of 3 paths at 2 sizes: %v", form, len(pages), got.out)
		}
		for _, b := range got.blocks {
			if b == "<image>" {
				t.Errorf("%s: pictures false answered a picture", form)
			}
		}
		for _, p := range pages {
			a, _ := p["accessibility"].(map[string]any)
			if _, ok := a["by_impact"].(map[string]any); !ok {
				t.Errorf("%s: %v at %v has no totals by impact", form, p["path"], p["size"])
			}
			if strings.Contains(asJSON(a["problems"]), "image-alt") {
				t.Errorf("%s: the shared problem is listed again on %v", form, p["path"])
			}
		}
		repeated := asJSON(got.out["repeated_problems"])
		if !strings.Contains(repeated, `"rule":"image-alt"`) || !strings.Contains(repeated, `["/","/guides/","/search/"]`) {
			t.Errorf("%s: the picture with no text is not listed once with its three paths: %s", form, repeated)
		}
		if strings.Count(repeated, `"rule":"button-name"`) != 0 {
			t.Errorf("%s: a problem on one page is listed as repeated: %s", form, repeated)
		}
	}
}

func TestIssue3245_PicturesAreLabeledAndA404IsItsOwnEntry(t *testing.T) {
	s := site3245(t)
	got, refusal := captureMany3245(t, connectAs(t, keyOwner2604), map[string]any{
		"site": s.name, "paths": []any{"/", "/nope/"}, "sizes": []any{"phone", "desktop"},
	})
	if refusal != "" {
		t.Fatal(refusal)
	}
	pages := pages3245(t, got.out)
	if len(pages) != 4 {
		t.Fatalf("%d entries, want 4: %v", len(pages), got.out)
	}
	for _, p := range pages {
		want := float64(http.StatusOK)
		if p["path"] == "/nope/" {
			want = http.StatusNotFound
		}
		if p["status"] != want {
			t.Errorf("%v at %v answered %v, want %v", p["path"], p["size"], p["status"], want)
		}
	}
	labels := []string{}
	for i, b := range got.blocks {
		if b == "<image>" && i > 0 {
			labels = append(labels, got.blocks[i-1])
		}
	}
	want := []string{"Picture 1: / at phone", "Picture 2: / at desktop", "Picture 3: /nope/ at phone", "Picture 4: /nope/ at desktop"}
	if strings.Join(labels, "|") != strings.Join(want, "|") {
		t.Errorf("the pictures are labeled %v, want %v", labels, want)
	}
}

func TestIssue3245_PathWithPathsAndMoreThanTenAreRefused(t *testing.T) {
	s := site3245(t)
	owner := connectAs(t, keyOwner2604)
	if _, refusal := captureMany3245(t, owner, map[string]any{"site": s.name, "path": "/", "paths": []any{"/guides/"}}); !strings.Contains(refusal, "path and paths together") {
		t.Errorf("path with paths answered %q", refusal)
	}
	eleven := make([]any, 11)
	for i := range eleven {
		eleven[i] = fmt.Sprintf("/p%d/", i)
	}
	if _, refusal := captureMany3245(t, owner, map[string]any{"site": s.name, "paths": eleven}); !strings.Contains(refusal, "10") {
		t.Errorf("eleven paths answered %q, not naming the bound", refusal)
	}
	if _, refusal := captureMany3245(t, owner, map[string]any{"site": s.name, "paths": "/guides/"}); !strings.Contains(refusal, "send it as a list") {
		t.Errorf("a path sent as a plain string answered %q", refusal)
	}
}
