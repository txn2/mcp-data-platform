//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Acceptance for #3354: Assets lists everything a person can open, with filters
// that work together, counts, orders, and changes to many assets that can be
// taken back.
//
// Wire forms: GET /api/v1/portal/assets/list and /{id}/place take f.<name>
// (once or repeated), attr, q, sort and everyone in the query; POST
// /api/v1/portal/assets/bulk a JSON object.

const assets3354 = "/api/v1/portal/assets"

func TestIssue3354_FiltersWorkTogetherAndCountWhatEachWouldShow(t *testing.T) {
	p := newPair3349(t, "3354f")
	tag := "acc" + strings.ReplaceAll(p.persona, "-", "")
	a, b := save2507(t, p.ann.c, "Alpha", tag, "north"), save2507(t, p.ann.c, "Beta", tag, "south")
	save2507(t, p.bob.c, "Gamma", tag)

	all := p.ann.c.got(assets3354 + "/list?sort=name&f.tag=" + tag)
	if got := ids3349(t, all); got != a+" "+b || number2588(all["total"]) != 2 || number2588(all["size_bytes"]) == 0 {
		t.Fatalf("her two assets by name: %s", asJSON(all))
	}
	if strings.Contains(asJSON(all), p.bob.email) || strings.Contains(asJSON(all), "Gamma") {
		t.Errorf("the filters name what she cannot open: %s", asJSON(all["filters"]))
	}
	one := p.ann.c.got(assets3354 + "/list?f.tag=north&f.tag=south&f.every_tag=" + tag + "&f.every_tag=north&f.scope=mine&f.created=7d")
	if ids3349(t, one) != a {
		t.Errorf("any of two tags and both of two others: %s", asJSON(one))
	}
	place := p.ann.c.got(assets3354 + "/" + b + "/place?sort=name&f.tag=" + tag)
	if place["previous"] != a || number2588(place["position"]) != 2 || number2588(place["total"]) != 2 {
		t.Errorf("the place of the second: %v", place)
	}
	if status, _ := p.ann.c.rest(http.MethodGet, assets3354+"/list?everyone=true", http.NoBody); status != http.StatusForbidden {
		t.Errorf("everyone's assets answer a member with %d", status)
	}
	if status, _ := p.ann.c.rest(http.MethodGet, assets3354+"/list?f.nothing=x", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("a filter there is not answers %d", status)
	}
}

func TestIssue3354_AnAssetSharedWithMeSaysSoAndHidesTheOthersSharing(t *testing.T) {
	p := newPair3349(t, "3354s")
	id := save2507(t, p.ann.c, "Plan")
	change3349(t, p.ann.c, http.MethodPost, assets3354+"/"+id+"/shares", map[string]any{"shared_with_email": p.bob.email, "notify": false}, http.StatusCreated)
	hers := rows(t, p.ann.c.got(assets3354+"/list?f.access=people"), "items")
	if len(hers) != 1 || number2588(asMap(hers[0]["shared"])["people"]) != 1 {
		t.Errorf("the owner sees who it is shared with: %s", asJSON(hers))
	}
	his := rows(t, p.bob.c.got(assets3354+"/list?f.scope=shared&f.owner="+url.QueryEscape(p.ann.email)), "items")
	if len(his) != 1 || his[0]["id"] != id || his[0]["mine"] != false || his[0]["may_change"] != false || his[0]["shared"] != nil {
		t.Errorf("the reader sees it as shared: %s", asJSON(his))
	}
}

func TestIssue3354_ManyAssetsAreTaggedAndPutBack(t *testing.T) {
	p := newPair3349(t, "3354b")
	a, b := save2507(t, p.ann.c, "Alpha", "had"), save2507(t, p.ann.c, "Beta")
	foreign := save2507(t, p.bob.c, "Gamma")
	done := change3349(t, p.ann.c, http.MethodPost, assets3354+"/bulk", map[string]any{"action": "add_tags", "asset_ids": []string{a, b, foreign}, "tags": []string{"had", "new"}}, http.StatusOK)
	if len(done["applied"].([]any)) != 2 || len(done["skipped"].([]any)) != 1 {
		t.Fatalf("two tagged, one not: %s", asJSON(done))
	}
	undo3349(t, p.ann.c, done)
	if got := p.ann.c.got(assets3354 + "/list?f.tag=had"); ids3349(t, got) != a {
		t.Errorf("after undo only the asset that had the tag has it: %s", asJSON(got))
	}
	if got := number2588(p.ann.c.got(assets3354 + "/list?f.tag=new")["total"]); got != 0 {
		t.Errorf("%d assets have the new tag after undo", got)
	}
}
