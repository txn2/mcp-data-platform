//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3357: Trash lists what a person deleted with the days left,
// restores or removes several at once, and is emptied in one step.
//
// Wire forms: GET /api/v1/portal/trash/list takes f.kind, f.left, q, sort and
// everyone in the query; POST /bulk and /empty take a JSON object. manage_asset
// takes its ids as strings and permanent as true or false.

func TestIssue3357_TrashRestoresSeveralAndIsEmptied(t *testing.T) {
	p := newPair3349(t, "3357")
	a, b, kept := save2507(t, p.ann.c, "Alpha"), save2507(t, p.ann.c, "Beta"), save2507(t, p.ann.c, "Gamma")
	for _, id := range []string{a, b} {
		change3349(t, p.ann.c, http.MethodDelete, assets3354+"/"+id, nil, http.StatusOK)
	}
	const trash = "/api/v1/portal/trash"
	got := p.ann.c.got(trash + "/list?sort=name&f.kind=asset")
	if ids3349(t, got) != a+" "+b || number2588(got["retention_days"]) != 30 {
		t.Fatalf("two assets in Trash: %s", asJSON(got))
	}
	if it := rows(t, got, "items")[0]; it["deleted_by"] != p.ann.email || it["may_restore"] != true || number2588(it["days_left"]) < 29 {
		t.Errorf("who deleted it and how long it stays: %s", asJSON(it))
	}
	if n := number2588(p.bob.c.got(trash + "/list")["total"]); n != 0 {
		t.Errorf("somebody else sees %d items", n)
	}
	done := change3349(t, p.bob.c, http.MethodPost, trash+"/bulk", map[string]any{"action": "restore", "ids": []string{"asset:" + a}}, http.StatusOK)
	if len(done["applied"].([]any)) != 0 {
		t.Errorf("somebody else restored it: %s", asJSON(done))
	}
	done = change3349(t, p.ann.c, http.MethodPost, trash+"/bulk", map[string]any{"action": "restore", "ids": []string{"asset:" + a}}, http.StatusOK)
	if len(done["applied"].([]any)) != 1 {
		t.Fatalf("restoring it: %s", asJSON(done))
	}
	change3349(t, p.ann.c, http.MethodPost, trash+"/empty", map[string]any{}, http.StatusOK)
	if n := number2588(p.ann.c.got(trash + "/list")["total"]); n != 0 {
		t.Errorf("%d items after Trash was emptied", n)
	}
	for id, want := range map[string]int{a: http.StatusOK, b: http.StatusNotFound, kept: http.StatusOK} {
		if status, _ := p.ann.c.rest(http.MethodGet, assets3354+"/"+id, http.NoBody); status != want && (want == http.StatusOK || status != http.StatusGone) {
			t.Errorf("the asset %s answers %d, not %d", id, status, want)
		}
	}
}

// TestIssue3357_TrashKeepsAttributes: an asset's values are in no list while it
// is in Trash and are there again after it is restored.
func TestIssue3357_TrashKeepsAttributes(t *testing.T) {
	p := newPair3349(t, "3357v")
	group := group3206(t, p.admin, "Trash "+time.Now().Format("150405.000"), false, "asset")
	id := save2507(t, p.ann.c, "Alpha")
	item := "/api/v1/portal/item-attributes?kind=asset&id=" + id
	change3349(t, p.ann.c, http.MethodPatch, item, map[string]any{"add_group": group, "attributes": map[string]any{group: map[string]any{"code": "NW-204"}}}, http.StatusOK)
	list := assets3354 + "/list?attr=" + url.QueryEscape(group+".code:is:NW-204")
	if got := ids3349(t, p.ann.c.got(list)); got != id {
		t.Fatalf("the filter by the value finds %q", got)
	}
	p.ann.c.call("manage_asset", map[string]any{"action": "delete", "asset_id": id})
	if n := number2588(p.ann.c.got(list)["total"]); n != 0 {
		t.Errorf("the filter counts %d assets in Trash", n)
	}
	p.ann.c.call("manage_asset", map[string]any{"action": "restore", "asset_id": id})
	if got := ids3349(t, p.ann.c.got(list)); got != id || !strings.Contains(asJSON(p.ann.c.got(item)), "NW-204") {
		t.Errorf("after the restore the value is gone: %q", got)
	}
}

// TestIssue3357_AnAgentDeletesForGood: a plain delete says where the item is
// and how it is deleted for good, that call removes it, and the audit log has
// the call. Nobody else's is reached.
func TestIssue3357_AnAgentDeletesForGood(t *testing.T) {
	p := newPair3349(t, "3357g")
	since := time.Now().Add(-time.Minute)
	asset := save2507(t, p.ann.c, "Alpha")
	key := platformText2539(t, `SELECT s3_key FROM portal_assets WHERE id = $1`, asset)
	collection := collection3360(t, p.ann.c, "Monday pack", asset)
	for _, it := range []struct{ kind, action, field, id string }{
		{"collection", "delete_collection", "collection_id", collection}, {"asset", "delete", "asset_id", asset},
	} {
		said := p.ann.c.call("manage_asset", map[string]any{"action": it.action, it.field: it.id})
		until, err := time.Parse(time.RFC3339, fmt.Sprint(said["purge_at"]))
		if message := fmt.Sprint(said["message"]); err != nil || !strings.Contains(message, "In Trash until "+until.Format("2 January 2006")) || !strings.Contains(message, "permanent=true") {
			t.Errorf("deleting the %s answers %s", it.kind, asJSON(said))
		}
		forGood := map[string]any{"action": it.action, it.field: it.id, "permanent": true}
		if res, text, err := p.bob.c.callRaw("manage_asset", forGood); err != nil || !res.IsError {
			t.Errorf("somebody else deleting the %s for good: %v %s", it.kind, err, text)
		}
		if said := p.ann.c.call("manage_asset", forGood); said["permanent"] != true {
			t.Errorf("deleting the %s for good answers %s", it.kind, asJSON(said))
		}
		if status, _ := p.ann.c.rest(http.MethodPost, "/api/v1/portal/trash/"+it.kind+"/"+it.id+"/restore", http.NoBody); status != http.StatusNotFound {
			t.Errorf("the %s deleted for good is restored: %d", it.kind, status)
		}
		waitFor(t, "the audit row", func() (bool, string) {
			n := platformCount2539(t, `SELECT count(*) FROM audit_logs WHERE tool_name = 'manage_asset' AND success AND timestamp >= $1 AND user_email = $2
				AND parameters->>'permanent' = 'true' AND parameters->>'`+it.field+`' = $3`, since, p.ann.email, it.id)
			return n == 1, fmt.Sprintf("%d rows", n)
		})
		waitFor(t, "the row of the "+it.kind+" itself", func() (bool, string) {
			n := platformCount2539(t, `SELECT count(*) FROM audit_logs WHERE tool_name = $1 AND success AND timestamp >= $2 AND user_email = $3
				AND parameters->>'`+it.field+`' = $4 AND parameters->>'name' <> ''`, it.kind+"_purge", since, p.ann.email, it.id)
			return n == 1, fmt.Sprintf("%d rows", n)
		})
	}
	if key == "" || assetStore(t).exists(key) {
		t.Errorf("the content of the asset is still stored at %q", key)
	}
}
