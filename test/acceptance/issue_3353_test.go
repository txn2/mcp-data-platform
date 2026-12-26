//go:build integration

package acceptance

import (
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Acceptance for #3353: the page of a file says who can open it and what uses
// it, keeps a note with each version, and does not write over what somebody
// else saved.
//
// Wire forms: PATCH /api/v1/resources/{id} takes a JSON object and the version
// it began from in If-Match; POST /{id}/content a multipart form with
// change_summary before the file; GET /api/v1/portal/resources/{id}/uses and
// /who-can-open nothing; POST /api/v1/resources/{id}/tables a JSON object, and
// the preview of a table nothing.

func TestIssue3353_WhoCanOpenAFileAndWhatUsesIt(t *testing.T) {
	p := newPair3349(t, "3353u")
	id := file3349(t, p.ann.c, "Logo colours", "acc3353", "x\n1\n")
	uri, _ := p.ann.c.got("/api/v1/resources/" + id)["uri"].(string)
	out := p.ann.c.call("save_asset", map[string]any{
		"name": "Poster", "content_type": "text/html", "content": `<script>fetch("` + uri + `")</script>`, "references": []any{uri},
	})
	asset, _ := out["asset_id"].(string)
	t.Cleanup(func() { p.ann.c.rest(http.MethodDelete, "/api/v1/portal/assets/"+asset, http.NoBody) })
	change3349(t, p.ann.c, http.MethodPost, "/api/v1/resources/"+id+"/shares", map[string]any{"shared_with_email": p.bob.email, "notify": false}, http.StatusCreated)

	used := asMap(p.ann.c.got(files3349 + "/" + id + "/uses")["used_by"])
	if data := rows(t, used, "data"); len(data) != 1 || data[0]["id"] != asset || data[0]["name"] != "Poster" || number2588(used["hidden"]) != 0 {
		t.Errorf("what uses it, for its owner: %s", asJSON(used))
	}
	// Bob can open the file and not the asset: a number, no name.
	used = asMap(p.bob.c.got(files3349 + "/" + id + "/uses")["used_by"])
	if len(rows(t, used, "data")) != 0 || number2588(used["hidden"]) != 1 {
		t.Errorf("what uses it, for somebody who cannot open that: %s", asJSON(used))
	}
	if who := p.ann.c.got(files3349 + "/" + id + "/who-can-open"); number2588(who["total"]) != 2 || !strings.Contains(asJSON(who["people"]), p.bob.email) {
		t.Errorf("who can open it: %s", asJSON(who))
	}
	if who := p.bob.c.got(files3349 + "/" + id + "/who-can-open"); strings.Contains(asJSON(who), p.ann.email) {
		t.Errorf("a reader is told no names: %s", asJSON(who))
	}
}

func TestIssue3353_ASaveOverSomebodyElsesIsRefused(t *testing.T) {
	p := newPair3349(t, "3353s")
	id := file3349(t, p.ann.c, "Rota", "acc3353", "x\n1\n")
	change3349(t, p.ann.c, http.MethodPost, "/api/v1/resources/"+id+"/shares", map[string]any{"shared_with_email": p.bob.email, "permission": "editor", "notify": false}, http.StatusCreated)
	shown, _ := p.ann.c.got("/api/v1/resources/" + id)["updated_at"].(string)
	change3349(t, p.bob.c, http.MethodPatch, "/api/v1/resources/"+id, map[string]any{"description": "Bob was here"}, http.StatusOK)

	patch := func(from string) (int, string) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPatch, p.ann.c.base+"/api/v1/resources/"+id, jsonBody(t, map[string]any{"description": "Ann too"}))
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
	if status, said := patch(shown); status != http.StatusConflict || !strings.Contains(said, p.bob.email) {
		t.Errorf("a save from an older state: %d %s", status, said)
	}
	now, _ := p.ann.c.got("/api/v1/resources/" + id)["updated_at"].(string)
	if status, said := patch(now); status != http.StatusOK {
		t.Errorf("a save from the present state: %d %s", status, said)
	}
}

func TestIssue3353_AVersionKeepsANoteOf300Characters(t *testing.T) {
	p := newPair3349(t, "3353n")
	id := file3349(t, p.ann.c, "Targets", "acc3353", "x\n1\n")
	for letters, want := range map[int]int{300: http.StatusOK, 301: http.StatusBadRequest} {
		var body strings.Builder
		form := multipart.NewWriter(&body)
		_ = form.WriteField("change_summary", strings.Repeat("ö", letters))
		part, err := form.CreateFormFile("file", "targets.csv")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write([]byte("x\n2\n"))
		_ = form.Close()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, p.ann.c.base+"/api/v1/resources/"+id+"/content", strings.NewReader(body.String()))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+p.ann.key)
		req.Header.Set("Content-Type", form.FormDataContentType())
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("a note of %d characters answers %d, not %d", letters, res.StatusCode, want)
		}
	}
}

// A table shows a file's content to everyone who has the connection, so who may
// change the file makes it, an editor by share as its owner does (#2258), and a
// person who only reads the file is told nothing of it.
func TestIssue3353_WhoChangesAFileMakesItsTables(t *testing.T) {
	p := newPair3349(t, "3353t")
	id := file3349(t, p.ann.c, "Stores", "acc3353", "store_id,units\n1,10\n2,20\n")
	share := func(permission string, status int) {
		change3349(t, p.ann.c, http.MethodPost, "/api/v1/resources/"+id+"/shares", map[string]any{"shared_with_email": p.bob.email, "permission": permission, "notify": false}, status)
	}
	share("viewer", http.StatusCreated)

	preview := tablesAPI + "/files/resource/" + id + "/preview"
	if records, _ := p.ann.c.got(preview)["records"].([]any); len(records) != 3 {
		t.Errorf("the first rows, for the owner: %v", records)
	}
	tables := "/api/v1/resources/" + id + "/tables"
	if made := rows(t, p.ann.c.got(tables), "table_registrations"); len(made) != 0 {
		t.Errorf("a new file has no table: %v", made)
	}
	for _, path := range []string{preview, tables} {
		if status, _ := p.bob.c.rest(http.MethodGet, path, http.NoBody); status != http.StatusNotFound {
			t.Errorf("GET %s answers a reader %d", path, status)
		}
	}
	if status, _ := p.bob.c.rest(http.MethodPost, tables, jsonBody(t, map[string]any{"connection": scratchResourceConnection})); status != http.StatusNotFound {
		t.Errorf("a reader makes a table: %d", status)
	}
	share("editor", http.StatusCreated)
	if records, _ := p.bob.c.got(preview)["records"].([]any); len(records) != 3 {
		t.Errorf("the first rows, for an editor: %v", records)
	}
	change3349(t, p.bob.c, http.MethodPost, tables, map[string]any{"connection": scratchResourceConnection}, http.StatusCreated)
	if made := rows(t, p.ann.c.got(tables), "table_registrations"); len(made) != 1 {
		t.Errorf("the owner is shown the editor's table: %v", made)
	}
}
