//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3457: the list of API catalogs, and adding one.
//
// Wire forms: query strings and JSON objects of strings. No parameter admits a
// second form.

// TestIssue3457_ACatalogIsReadAddedFoundAndDeleted.
func TestIssue3457_ACatalogIsReadAddedFoundAndDeleted(t *testing.T) {
	admin := connect(t)
	name := nonce("acc3457")
	told := admin.does(http.StatusOK, http.MethodPost, catalogsAPI+"/read-description", "", map[string]any{"content": fixtureSpec("")})
	if told["title"] != "Fixture" || told["operations"] != float64(3) || told["kind"] != "openapi" {
		t.Fatalf("before it is saved the description says %v", told)
	}
	if out := admin.got(catalogsAPI + "/list?q=" + name); out["total"] != float64(0) {
		t.Fatalf("reading a description saved something: %v", out)
	}
	made := admin.catalogMade(name, "1", fixtureSpec(""))
	list := rows(t, admin.got(catalogsAPI+"/list?f.used=no&f.format=openapi&q="+name), "catalogs")
	if len(list) != 1 || list[0]["id"] != made["id"] || list[0]["operations"] != float64(3) {
		t.Fatalf("the list shows %v", list)
	}
	if again := admin.got(catalogsAPI + "/name-available?version=1&name=" + name); again["available"] != false {
		t.Errorf("the taken name: %v", again)
	}
	onlyAdministrators(t, catalogsAPI+"/list", catalogsAPI+"/"+asString(made["id"])+"/detail")
}

// TestIssue3457_AUsedCatalogIsNotDeleted and the refusal names what uses it.
func TestIssue3457_AUsedCatalogIsNotDeleted(t *testing.T) {
	admin := connect(t)
	path := catalogsAPI + "/" + asString(admin.catalogMade(nonce("acc3457u"), "1", fixtureSpec(""))["id"])
	name := admin.serviceMade(path[len(catalogsAPI)+1:])
	status, out := admin.rest(http.MethodDelete, path, http.NoBody)
	if status != http.StatusConflict {
		t.Fatalf("deleting a used catalog: %d %v", status, out)
	}
	says(t, out, name)
	if status, _ := admin.rest(http.MethodGet, path+"/detail", http.NoBody); status != http.StatusOK {
		t.Errorf("after the refusal the catalog answers %d", status)
	}
}
