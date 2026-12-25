//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"testing"
)

// Acceptance for #3352: a person who may see the files of people from outside
// has them by person, with what is new and who is responsible; anyone else is
// told nothing of them.
//
// Wire forms: GET /api/v1/portal/resources/people takes of and sort in the
// query, /list library.

func TestIssue3352_FilesFromOutsideByPerson(t *testing.T) {
	admin := connect(t)
	keeper := newKeyed2907(t, admin, newPersona2290(t, admin, "3352k", map[string]any{"portal": map[string]any{"external_files": "view"}}), "3352k")
	other := newKeyed2907(t, admin, newPersona2290(t, admin, "3352o", nil), "3352o")
	supplier := newPerson2290(t, admin, newPersona2290(t, admin, "3352s", map[string]any{"external": true, "portal": map[string]any{"uploads": true}}), "3352s")
	status, up := issue2290Upload(t, supplier, "user", supplier.userID)
	id, _ := up["id"].(string)
	if status != http.StatusCreated || id == "" {
		t.Fatalf("the supplier's upload: %d %v", status, up)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })

	people := keeper.c.got(files3349 + "/people?of=outside&q=" + url.QueryEscape(supplier.email))
	items := rows(t, people, "items")
	if len(items) != 1 || items[0]["email"] != supplier.email || number2588(items[0]["files"]) != 1 || number2588(items[0]["new"]) != 1 {
		t.Fatalf("the supplier with one new file: %s", asJSON(people))
	}
	library := url.QueryEscape(items[0]["library"].(string))
	if got := ids3349(t, keeper.c.got(files3349+"/list?library="+library)); got != id {
		t.Errorf("the files of the supplier: %s", got)
	}
	// The supplier has their own files and nothing of the company's lists.
	if status, own := supplier.do(t, http.MethodGet, files3349+"/list?library=mine", nil); status != http.StatusOK || ids3349(t, own) != id {
		t.Errorf("the supplier's own list: %d %v", status, own)
	}
	for who, read := range map[string]func(path string) int{
		"somebody without the permission": func(path string) int { status, _ := other.c.rest(http.MethodGet, path, http.NoBody); return status },
		"the supplier":                    func(path string) int { status, _ := supplier.do(t, http.MethodGet, path, nil); return status },
	} {
		for _, path := range []string{"/people?of=outside", "/people?of=colleagues"} {
			if status := read(files3349 + path); status != http.StatusNotFound && status != http.StatusForbidden {
				t.Errorf("%s reads %s: %d", who, path, status)
			}
		}
	}
	if status, _ := other.c.rest(http.MethodGet, files3349+"/list?library="+library, http.NoBody); status != http.StatusNotFound {
		t.Errorf("the supplier's files answer somebody else with %d", status)
	}
}
