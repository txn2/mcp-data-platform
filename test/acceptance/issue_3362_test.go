//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Acceptance for #3362: two people changing one collection do not write over each
// other.
//
// Wire forms: PUT /api/v1/portal/collections/{id} takes a JSON object, with the
// version it began from in If-Match and without one.

func TestIssue3362_ASaveOverSomebodyElsesIsRefused(t *testing.T) {
	p := newPair3349(t, "3362")
	id := collection3360(t, p.ann.c, "Monday pack")
	change3349(t, p.ann.c, http.MethodPost, collections3360+"/"+id+"/shares", map[string]any{"shared_with_email": p.bob.email, "permission": "editor", "notify": false}, http.StatusCreated)
	shown := fmt.Sprint(p.ann.c.got(collections3360 + "/" + id + "/page")["updated_at"])
	change3349(t, p.bob.c, http.MethodPut, collections3360+"/"+id, map[string]any{"name": "Tuesday pack"}, http.StatusOK)

	save := func(from string) (int, string) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, p.ann.c.base+collections3360+"/"+id, jsonBody(t, map[string]any{"name": "Friday pack"}))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+p.ann.key)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("If-Match", `"`+from+`"`)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		said := httptest.NewRecorder()
		_, _ = said.Body.ReadFrom(res.Body)
		return res.StatusCode, said.Body.String()
	}
	if status, said := save(shown); status != http.StatusConflict {
		t.Errorf("a save from an older state: %d %s", status, said)
	}
	page := p.ann.c.got(collections3360 + "/" + id + "/page")
	if page["name"] != "Tuesday pack" || page["updated_by"] != p.bob.email {
		t.Errorf("the other person's save stands: %s", asJSON(page))
	}
	if status, said := save(fmt.Sprint(page["updated_at"])); status != http.StatusOK {
		t.Errorf("a save from the present state: %d %s", status, said)
	}
}
