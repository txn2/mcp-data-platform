//go:build integration

package acceptance

import (
	"net/http"
	"testing"
	"time"
)

// Acceptance for #3356: Possible duplicates groups assets that are close to each
// other, says what keeping one means for the people who use the others, and
// deprecates those in favor of it, which can be taken back.
//
// Wire forms: GET /api/v1/portal/duplicates/list takes dismissed, page and
// per_page, /effect keep and id (repeated) in the query; POST
// /api/v1/portal/assets/bulk a JSON object with replaced_by.

// copies3356 is two assets of ann with one text, the older one shared with bob.
func copies3356(t *testing.T, p pair3349) (keep, old string) {
	t.Helper()
	text := "# Revenue by region\n\nThe quarterly revenue of the stores by region, with last year beside it."
	save := func(name string) string {
		out := p.ann.c.call("save_asset", map[string]any{"name": name, "content_type": "text/markdown", "content": text, "description": "Quarterly revenue of the stores by region"})
		id, _ := out["asset_id"].(string)
		if id == "" {
			t.Fatalf("saving %s: %v", name, out)
		}
		t.Cleanup(func() { p.ann.c.rest(http.MethodDelete, assets3354+"/"+id, http.NoBody) })
		return id
	}
	keep, old = save("Revenue by region"), save("Revenue by region")
	change3349(t, p.ann.c, http.MethodPost, assets3354+"/"+old+"/shares", map[string]any{"shared_with_email": p.bob.email, "notify": false}, http.StatusCreated)
	return keep, old
}

// It compares stored vectors, so it runs in the embeddings environment
// (test/acceptance/environments.txt).
func TestIssue3356_CloseAssetsAreOneGroupForWhoOwnsThem(t *testing.T) {
	p := newPair3349(t, "3356g")
	copies3356(t, p)
	deadline := time.Now().Add(embedWait2508)
	for {
		got := p.ann.c.got("/api/v1/portal/duplicates/list?per_page=5")
		groups := rows(t, got, "groups")
		if len(groups) == 1 && len(rows(t, groups[0], "members")) == 2 && number2588(got["members"]) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the two copies were not grouped within %s: %s", embedWait2508, asJSON(got))
		}
		time.Sleep(2 * time.Second)
	}
	if got := number2588(p.bob.c.got("/api/v1/portal/duplicates/list")["total"]); got != 0 {
		t.Errorf("somebody else is shown %d groups", got)
	}
}

func TestIssue3356_KeepingOneSaysWhomItReachesAndPointsTheOthersToIt(t *testing.T) {
	p := newPair3349(t, "3356")
	keep, old := copies3356(t, p)
	effect := p.ann.c.got("/api/v1/portal/duplicates/effect?keep=" + keep + "&id=" + old)
	if number2588(effect["people"]) != 1 {
		t.Errorf("one person can open the copy and not the one kept: %s", asJSON(effect))
	}
	if status, _ := p.bob.c.rest(http.MethodGet, "/api/v1/portal/duplicates/effect?keep="+keep+"&id="+old, http.NoBody); status < http.StatusBadRequest {
		t.Errorf("somebody else is told the effect: %d", status)
	}
	done := change3349(t, p.ann.c, http.MethodPost, assets3354+"/bulk", map[string]any{"action": "set_status", "asset_ids": []string{old}, "status": "deprecated", "replaced_by": keep}, http.StatusOK)
	if st := asMap(p.ann.c.got(assets3354 + "/" + old)["status"]); st["value"] != "deprecated" || st["replaced_by"] != keep {
		t.Fatalf("the copy names the one kept: %s", asJSON(st))
	}
	undo3349(t, p.ann.c, done)
	if st := asMap(p.ann.c.got(assets3354 + "/" + old)["status"]); st["value"] == "deprecated" {
		t.Errorf("after undo it is still deprecated: %s", asJSON(st))
	}
}
