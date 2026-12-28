//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3660: the widget Drafts of Home reads the person's own assets that are
// still a draft, in the order they chose, without the numbers beside the
// filters. The widget is not there while the list is empty, which the portal
// decides (ui/src/pages/home).
//
// Wire forms: GET /api/v1/portal/assets/list takes only, f.scope, f.status, sort
// and per_page in the query; save_asset takes status as a string.

const drafts3660 = "/api/v1/portal/assets/list?only=rows&f.scope=mine&f.status=draft&per_page=3&sort="

func TestIssue3660_TheFirstDraftIsListedAndEachOrderHolds(t *testing.T) {
	p := newPair3349(t, "3660")
	if out := p.ann.c.got(drafts3660 + "-updated"); len(rows(t, out, "items")) != 0 {
		t.Fatalf("a person without drafts is told of %s", asJSON(out))
	}
	draft := map[string]any{"status": "draft"}
	b := saveAsset2502(t, p.ann.c, "Beta 3660", "text/markdown", "# Beta\n", draft)
	c := saveAsset2502(t, p.ann.c, "Gamma 3660", "text/markdown", "# Gamma\n", draft)
	a := saveAsset2502(t, p.ann.c, "Alpha 3660", "text/markdown", "# Alpha\n", draft)
	saveAsset2502(t, p.ann.c, "No draft 3660", "text/markdown", "# Done\n", nil)
	for sort, want := range map[string]string{"-updated": a + " " + c + " " + b, "updated": b + " " + c + " " + a, "name": a + " " + b + " " + c} {
		out := p.ann.c.got(drafts3660 + sort)
		if got := ids3349(t, out); got != want {
			t.Errorf("in the order %s: %s, want %s", sort, got, want)
		}
		if number2588(out["total"]) != 3 || out["capped"] == true || len(asMap(out["filters"])) != 0 {
			t.Errorf("beside the rows it says %v, %v and %s", out["total"], out["capped"], asJSON(out["filters"]))
		}
	}
	saveAsset2502(t, p.ann.c, "Delta 3660", "text/markdown", "# Delta\n", draft)
	if out := p.ann.c.got(drafts3660 + "name"); len(rows(t, out, "items")) != 3 || out["capped"] != true {
		t.Errorf("three of four: %s", asJSON(out))
	}
}

func TestIssue3660_ADraftSharedWithAPersonIsNotTheirs(t *testing.T) {
	p := newPair3349(t, "3660s")
	id := saveAsset2502(t, p.ann.c, "Shared 3660", "text/markdown", "# Shared\n", map[string]any{"status": "draft"})
	share2502(t, p.ann.c, id, p.bob.email, "editor")
	if out := p.bob.c.got(drafts3660 + "-updated"); len(rows(t, out, "items")) != 0 {
		t.Errorf("somebody else's draft is among theirs: %s", asJSON(out))
	}
	if status, _ := p.bob.c.rest(http.MethodGet, "/api/v1/portal/assets/list?only=names", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("a part there is not answers %d", status)
	}
}
