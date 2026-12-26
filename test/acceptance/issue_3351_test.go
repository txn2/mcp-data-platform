//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3351: Shared with me lists the files others shared with a
// person, who shared each and which are new; when a share ends the page says
// who ended it.
//
// Wire forms: GET /api/v1/portal/resources/list takes library and f.new in the
// query; POST /{id}/opened has no body; POST /api/v1/resources/{id}/shares
// takes a JSON object of strings and a boolean.

func TestIssue3351_ASharedFileIsNewUntilItIsOpenedAndGoesWithItsShare(t *testing.T) {
	p := newPair3349(t, "3351")
	id := file3349(t, p.ann.c, "Prices", "acc3351/private", "x\n1\n")
	share := change3349(t, p.ann.c, http.MethodPost, "/api/v1/resources/"+id+"/shares", map[string]any{"shared_with_email": p.bob.email, "notify": false}, http.StatusCreated)
	if share["outcome"] != "created" {
		t.Errorf("the first share answers %v", share)
	}

	got := p.bob.c.got(files3349 + "/list?library=shared&f.new=yes")
	if ids3349(t, got) != id {
		t.Fatalf("the shared file is new: %s", asJSON(got))
	}
	row := rows(t, got, "items")[0]
	if asMap(row["shared"])["by"] != p.ann.email || row["path"] != nil || row["may_change"] != false {
		t.Errorf("who shared it, and not the folder it is in: %s", asJSON(row))
	}
	change3349(t, p.bob.c, http.MethodPost, files3349+"/"+id+"/opened", nil, http.StatusNoContent)
	if left := number2588(p.bob.c.got(files3349 + "/list?library=shared&f.new=yes")["total"]); left != 0 {
		t.Errorf("%d are new after it was opened", left)
	}

	// Sharing it again with another right changes the share there is.
	again := change3349(t, p.ann.c, http.MethodPost, "/api/v1/resources/"+id+"/shares", map[string]any{"shared_with_email": p.bob.email, "permission": "editor", "notify": false}, http.StatusCreated)
	if again["outcome"] != "changed" || again["id"] != share["id"] {
		t.Errorf("sharing it again answers %v", again)
	}

	id2, _ := again["id"].(string)
	change3349(t, p.ann.c, http.MethodDelete, "/api/v1/resources/"+id+"/shares/"+id2, nil, http.StatusNoContent)
	if left := number2588(p.bob.c.got(files3349 + "/list?library=shared")["total"]); left != 0 {
		t.Errorf("%d files are shared after the share ended", left)
	}
	if end := p.bob.c.got(files3349 + "/" + id + "/ended-share"); end["ended_by"] != p.ann.email || end["name"] != "Prices" {
		t.Errorf("who ended it: %v", end)
	}
}
