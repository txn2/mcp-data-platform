//go:build integration

package acceptance

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Issue #2718: an external person finds the site environments shared with
// them. GET /api/v1/portal/shared-sites lists each environment a grant to
// their email or persona opens, with its address, and nothing else of the
// site: not its other environments and not who else it is shared with. The
// Sites area stays closed to them, and the persona editor reports that the
// external limits turned Sites off.
//
// Wire forms: GET /api/v1/portal/shared-sites takes no parameters; the site's
// access is set with PUT /api/v1/portal/sites/{site}/access and a JSON object
// {persona|email, level, environments}, environments a list of strings, the
// one form it admits; the persona is created with a JSON object whose portal
// is an object of booleans.

const other2718 = "other2718@example.com"

// TestIssue2718_AnExternalPersonFindsOnlyTheEnvironmentSharedWithThem: a
// site with dev and prod, dev shared with an external persona and prod with
// someone else. The persona's person is listed dev alone, with its address,
// and the response names neither prod, the other grantee nor who granted it.
func TestIssue2718_AnExternalPersonFindsOnlyTheEnvironmentSharedWithThem(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "sites-2718", map[string]any{"external": true, "portal": map[string]any{"sites": true}})
	person := newPerson2290(t, admin, p, "sites")
	s := newSite2604(t, keyAdmin2604, "acc2718-")
	s.share(t, keyAdmin2604, map[string]any{"persona": p.name, "level": "view", "environments": []string{"dev"}})
	s.share(t, keyAdmin2604, map[string]any{"email": other2718, "level": "view", "environments": []string{"prod"}})

	status, body := person.do(t, http.MethodGet, "/api/v1/portal/shared-sites", nil)
	if status != http.StatusOK {
		t.Fatalf("GET shared-sites as an external person answered %d %v; want 200", status, body)
	}
	envs, _ := body["environments"].([]any)
	var mine []map[string]any
	for _, e := range envs {
		m, _ := e.(map[string]any)
		if m["site"] == s.name {
			mine = append(mine, m)
		}
	}
	if len(mine) != 1 || mine[0]["environment"] != "dev" {
		t.Fatalf("the site's environments listed for the person are %v; want dev alone", mine)
	}
	if addr, _ := mine[0]["address"].(string); !strings.Contains(addr, s.name+"--dev.") {
		t.Errorf("dev's address reads %q; want its address on the pages domain", addr)
	}
	if mine[0]["online"] != true {
		t.Errorf("dev reads online %v; want true", mine[0]["online"])
	}
	raw := asJSON(body)
	for _, leak := range []string{`"prod"`, other2718, "granted_by", "admin@example.com"} {
		if strings.Contains(raw, leak) {
			t.Errorf("the shared-sites answer holds %q: %s", leak, firstRunes(raw, 600))
		}
	}

	if status, _ := person.do(t, http.MethodGet, "/api/v1/portal/sites", nil); status != http.StatusForbidden {
		t.Errorf("the Sites list answered an external person %d; want 403, the area stays closed", status)
	}

	status, view := admin.rest(http.MethodGet, "/api/v1/admin/personas/"+p.name, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading the persona: %d %v", status, view)
	}
	capped := toStrings(view["capped_by_external"])
	if !slices.Contains(capped, "sites") {
		t.Errorf("capped_by_external reads %v; want sites, which the persona stores on and External turns off", capped)
	}
}

// TestIssue2718_SomeoneWithNoGrantGetsAnEmptyList: a person whose persona
// and email no grant names gets [], never null and never another person's
// environments.
func TestIssue2718_SomeoneWithNoGrantGetsAnEmptyList(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "none-2718", map[string]any{"external": true})
	person := newPerson2290(t, admin, p, "none")
	s := newSite2604(t, keyAdmin2604, "acc2718n-")
	s.share(t, keyAdmin2604, map[string]any{"email": other2718, "level": "view", "environments": []string{"dev"}})

	status, body := person.do(t, http.MethodGet, "/api/v1/portal/shared-sites", nil)
	if status != http.StatusOK {
		t.Fatalf("GET shared-sites answered %d %v", status, body)
	}
	envs, ok := body["environments"].([]any)
	if !ok {
		t.Fatalf("environments is %v; want a list, never null", body["environments"])
	}
	for _, e := range envs {
		if m, _ := e.(map[string]any); m["site"] == s.name {
			t.Errorf("a site shared with someone else is listed for a person with no grant: %v", m)
		}
	}
}

// toStrings is a JSON list of strings.
func toStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// TestIssue2718_AnExternalPersonIsNotToldWhoWorksHere: a file and a collection
// a colleague shared with an external person and an administrator changed. The
// person reads both, and the owner who shared them, as before. No answer names
// the administrator: not the list of files, not the collection's page, not who
// ended the share. Asking for the file again does not say whose it is.
//
// Wire forms: the file is changed with a JSON object whose description is a
// string; a collection with a JSON object of strings; a share with a JSON
// object {shared_with_persona|shared_with_email: string, permission: string,
// notify: boolean}; the request for access with a JSON object of strings.
func TestIssue2718_AnExternalPersonIsNotToldWhoWorksHere(t *testing.T) {
	const boss = "admin@example.com"
	admin, owner := connect(t), connectAs(t, keyOwner2604)
	p := newPersona2290(t, admin, "names-2718", map[string]any{"external": true})
	person := newPerson2290(t, admin, p, "names")
	ownerEmail := asString(owner.got("/api/v1/portal/me")["email"])
	ok := func(c *client, method, path string, body map[string]any) map[string]any {
		t.Helper()
		status, out := c.rest(method, path, jsonBody(t, body))
		if !succeeded(status) {
			t.Fatalf("%s %s: %d %v", method, path, status, out)
		}
		return out
	}
	reads := func(method, path string, body any, want int) (map[string]any, string) {
		t.Helper()
		status, out := person.do(t, method, path, body)
		if status != want {
			t.Fatalf("%s %s as the external person: %d %v; want %d", method, path, status, out, want)
		}
		raw := asJSON(out)
		if strings.Contains(raw, boss) {
			t.Errorf("%s %s names %s: %s", method, path, boss, firstRunes(raw, 600))
		}
		return out, raw
	}

	// A file: who changed it last.
	file := issue2257Upload(t, owner, "user", "", "names-2718")
	t.Cleanup(func() { owner.rest(http.MethodDelete, "/api/v1/resources/"+file, http.NoBody) })
	share := ok(owner, http.MethodPost, "/api/v1/resources/"+file+"/shares", map[string]any{"shared_with_email": person.email, "permission": "viewer", "notify": false})
	ok(admin, http.MethodPatch, "/api/v1/resources/"+file, map[string]any{"description": "Acceptance #2718: changed by an administrator."})
	if by := listed2718(t, owner.got(files3349+"/list?library=mine&q=names-2718"), file)["changed_by"]; by != boss {
		t.Fatalf("the owner reads that %v changed the file; want %s", by, boss)
	}
	list, _ := reads(http.MethodGet, files3349+"/list?library=shared", nil, http.StatusOK)
	row := listed2718(t, list, file)
	if asMap(row["shared"])["by"] != ownerEmail || asString(row["changed_by"]) != "" {
		t.Errorf("the shared file: %s; want who shared it, and nobody who changed it", asJSON(row))
	}

	// A collection: who changed it last.
	coll := asString(ok(owner, http.MethodPost, "/api/v1/portal/collections", map[string]any{"name": "acc2718 names", "description": "Acceptance #2718."})["id"])
	t.Cleanup(func() { owner.rest(http.MethodDelete, "/api/v1/portal/collections/"+coll, http.NoBody) })
	ok(owner, http.MethodPost, "/api/v1/portal/collections/"+coll+"/shares", map[string]any{"shared_with_email": person.email, "permission": "viewer"})
	ok(admin, http.MethodPut, "/api/v1/portal/collections/"+coll, map[string]any{"name": "acc2718 names", "description": "Acceptance #2718: changed by an administrator."})
	if by := owner.got("/api/v1/portal/collections/" + coll + "/page")["updated_by"]; by != boss {
		t.Fatalf("the owner reads that %v changed the collection; want %s", by, boss)
	}
	page, _ := reads(http.MethodGet, "/api/v1/portal/collections/"+coll+"/page", nil, http.StatusOK)
	if page["owner_email"] != ownerEmail || asString(page["updated_by"]) != "" {
		t.Errorf("the collection's page: %s; want its owner, and nobody who changed it", firstRunes(asJSON(page), 600))
	}

	// The share ends: neither who ended it nor whose file it is.
	if status, out := admin.rest(http.MethodDelete, "/api/v1/resources/"+file+"/shares/"+asString(share["id"]), http.NoBody); !succeeded(status) {
		t.Fatalf("ending the share: %d %v", status, out)
	}
	ended, _ := reads(http.MethodGet, files3349+"/"+file+"/ended-share", nil, http.StatusOK)
	if asString(ended["name"]) == "" || asString(ended["ended_at"]) == "" || asString(ended["ended_by"]) != "" {
		t.Errorf("the ended share: %v; want the file and when, and not who", ended)
	}
	for _, ask := range []struct {
		method, path string
		body         any
		want         int
	}{
		{http.MethodGet, "/access-request", nil, http.StatusOK},
		{http.MethodPost, "/access-requests", map[string]any{"message": "Acceptance #2718."}, http.StatusCreated},
		{http.MethodGet, "/access-request", nil, http.StatusOK},
	} {
		if _, raw := reads(ask.method, files3349+"/"+file+ask.path, ask.body, ask.want); strings.Contains(raw, ownerEmail) {
			t.Errorf("%s %s says whose the file is: %s", ask.method, ask.path, firstRunes(raw, 600))
		}
	}
	// They take their request back, and are told no more by that (#3306).
	page, _ = reads(http.MethodGet, files3349+"/"+file+"/access-request", nil, http.StatusOK)
	pending, _ := page["pending"].(map[string]any)
	if _, raw := reads(http.MethodDelete, "/api/v1/portal/access-requests/"+asString(pending["id"]), nil, http.StatusOK); strings.Contains(raw, ownerEmail) {
		t.Errorf("taking the request back says whose the file is: %s", firstRunes(raw, 600))
	}
}

// listed2718 is the file id in a list of files.
func listed2718(t *testing.T, list map[string]any, id string) map[string]any {
	t.Helper()
	for _, row := range rows(t, list, "items") {
		if row["id"] == id {
			return row
		}
	}
	t.Fatalf("the list does not hold the file %s: %s", id, firstRunes(asJSON(list), 600))
	return nil
}
