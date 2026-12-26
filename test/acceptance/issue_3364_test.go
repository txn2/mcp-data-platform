//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3364: an asset's details say what uses it and what it uses,
// with a number for what the reader cannot open.
//
// Wire forms: GET /api/v1/portal/assets/{id}/uses takes nothing.

func TestIssue3364_UsesAreNamedOnlyToWhoCanOpenThem(t *testing.T) {
	p := newPair3349(t, "3364")
	data := save2507(t, p.ann.c, "Figures")
	out := p.ann.c.call("save_asset", map[string]any{
		"name": "Dashboard", "content_type": "text/html", "content": `<script>fetch("mcp:asset:` + data + `")</script>`, "references": []any{"mcp:asset:" + data},
	})
	page, _ := out["asset_id"].(string)
	t.Cleanup(func() { p.ann.c.rest(http.MethodDelete, assets3354+"/"+page, http.NoBody) })
	collection3360(t, p.ann.c, "Monday pack", data)

	used := asMap(p.ann.c.got(assets3354 + "/" + data + "/uses")["used_by"])
	if number2588(used["total"]) != 2 || number2588(used["hidden"]) != 0 {
		t.Errorf("the dashboard and the collection use it: %s", asJSON(used))
	}
	uses := asMap(p.ann.c.got(assets3354 + "/" + page + "/uses")["uses"])
	if items := rows(t, uses, "data"); len(items) != 1 || items[0]["id"] != data {
		t.Errorf("the dashboard uses the figures: %s", asJSON(uses))
	}
	change3349(t, p.ann.c, http.MethodPost, assets3354+"/"+data+"/shares", map[string]any{"shared_with_email": p.bob.email, "notify": false}, http.StatusCreated)
	used = asMap(p.bob.c.got(assets3354 + "/" + data + "/uses")["used_by"])
	if len(rows(t, used, "data")) != 0 || number2588(used["hidden"]) != 2 {
		t.Errorf("a reader of the figures alone is told a number: %s", asJSON(used))
	}
	if status, _ := p.bob.c.rest(http.MethodGet, assets3354+"/"+page+"/uses", http.NoBody); status != http.StatusNotFound && status != http.StatusForbidden {
		t.Errorf("the uses of an asset he cannot open answer %d", status)
	}
}
