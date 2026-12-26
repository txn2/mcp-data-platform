//go:build integration

package acceptance

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Issue #3539: the tile an assistant shows for platform_info gets what it shows
// in the result's _meta, which the assistant does not read, holds only the
// caller's own connections, and loads nothing from another host.
//
// Wire forms: platform_info takes no parameter. None admits a second form.

const tileKey3539 = "mcp-data-platform/tile"

// tile3539 is what a result hands its tile.
func tile3539(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	raw, err := json.Marshal(res.Meta[tileKey3539])
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("the tile's facts: %v", err)
	}
	return out
}

// tilePage3539 reads a tile as an assistant's program does.
func tilePage3539(t *testing.T, c *client, uri string) string {
	t.Helper()
	res, err := c.session.ReadResource(c.ctx, &mcp.ReadResourceParams{URI: uri})
	if err != nil || len(res.Contents) != 1 {
		t.Fatalf("reading %s: %v", uri, err)
	}
	page := res.Contents[0].Text
	for _, never := range []string{"<script src", "<link", "@import", "cdn."} {
		if strings.Contains(page, never) {
			t.Errorf("%s holds %q", uri, never)
		}
	}
	return page
}

func TestIssue3539_TheTileShowsWhatTheCallerReaches(t *testing.T) {
	for name, c := range map[string]*client{"an administrator": connect(t), "a member": connectAs(t, devPeerAPIKey)} {
		res, text, err := c.callRaw("platform_info", nil)
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %.300s", name, err, text)
		}
		facts := tile3539(t, res)
		if facts == nil || strings.Contains(text, tileKey3539) {
			t.Fatalf("%s: the tile's facts are missing, or in what the assistant reads", name)
		}
		listed := asJSON(c.call("list_connections", nil))
		names, _ := facts["connections"].([]any)
		for _, conn := range names {
			if !strings.Contains(listed, asString(conn)) {
				t.Errorf("%s: the tile names the connection %v, which list_connections does not", name, conn)
			}
		}
		if questions, _ := facts["questions"].([]any); len(questions) > 3 {
			t.Errorf("%s: %d questions, want three at most", name, len(questions))
		}
		if !strings.Contains(tilePage3539(t, c, "ui://platform-info"), "ui/initialize") {
			t.Errorf("%s: the tile does not speak to its host", name)
		}
	}
}
