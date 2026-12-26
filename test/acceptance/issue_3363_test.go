//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3363: the asset page says who can open it, whether it works as
// one file, copies it under a name, and points a deprecated asset to the one
// that replaces it.
//
// Wire forms: POST /api/v1/portal/assets/{id}/copy takes no body, and a JSON
// object with a name; PUT /{id}/status a JSON object; GET /who-can-open and
// /standalone/check nothing.

func TestIssue3363_ACopyTakesTheNameGivenOrOneOfItsOwn(t *testing.T) {
	p := newPair3349(t, "3363c")
	id := save2507(t, p.ann.c, "Forecast")
	for want, body := range map[string]any{"Forecast (copy)": nil, "Forecast 2027": map[string]any{"name": "Forecast 2027"}} {
		out := change3349(t, p.ann.c, http.MethodPost, assets3354+"/"+id+"/copy", body, http.StatusCreated)
		made, _ := out["id"].(string)
		if made == "" {
			made, _ = out["asset_id"].(string)
		}
		t.Cleanup(func() { p.ann.c.rest(http.MethodDelete, assets3354+"/"+made, http.NoBody) })
		if got := p.ann.c.got(assets3354 + "/" + made)["name"]; got != want {
			t.Errorf("the copy is named %v, not %s", got, want)
		}
	}
	change3349(t, p.ann.c, http.MethodPost, assets3354+"/"+id+"/copy", map[string]any{"name": strings.Repeat("n", 256)}, http.StatusBadRequest)
}

func TestIssue3363_ADeprecatedAssetNamesItsReplacementOnlyWhenItsOwnerCanOpenIt(t *testing.T) {
	p := newPair3349(t, "3363r")
	old, next, foreign := save2507(t, p.ann.c, "Old"), save2507(t, p.ann.c, "New"), save2507(t, p.bob.c, "Hidden")
	st := change3349(t, p.ann.c, http.MethodPut, assets3354+"/"+old+"/status", map[string]any{"status": "deprecated", "replaced_by": next}, http.StatusOK)
	if asMap(st["status"])["replaced_by"] != next {
		t.Errorf("the status names the replacement: %s", asJSON(st))
	}
	for what, id := range map[string]string{"itself": old, "one she cannot open": foreign} {
		if status, out := p.ann.c.rest(http.MethodPut, assets3354+"/"+old+"/status", jsonBody(t, map[string]any{"status": "deprecated", "replaced_by": id})); status < http.StatusBadRequest || strings.Contains(asJSON(out), "Hidden") {
			t.Errorf("replaced by %s: %d %v", what, status, out)
		}
	}
}

func TestIssue3363_WhoCanOpenAnAssetAndWhetherItWorksAsOneFile(t *testing.T) {
	p := newPair3349(t, "3363w")
	id := save2507(t, p.ann.c, "Forecast")
	change3349(t, p.ann.c, http.MethodPost, assets3354+"/"+id+"/shares", map[string]any{"shared_with_email": p.bob.email, "notify": false}, http.StatusCreated)
	if who := p.ann.c.got(assets3354 + "/" + id + "/who-can-open"); number2588(who["total"]) != 2 || !strings.Contains(asJSON(who["people"]), p.bob.email) {
		t.Errorf("for its owner: %s", asJSON(who))
	}
	if who := p.bob.c.got(assets3354 + "/" + id + "/who-can-open"); strings.Contains(asJSON(who), "@") {
		t.Errorf("for a reader: %s", asJSON(who))
	}
	if got := p.ann.c.got(assets3354 + "/" + id + "/standalone/check"); got["works"] != false || got["error"] != "not_a_page" {
		t.Errorf("a text is no page to download as one file: %s", asJSON(got))
	}
}
