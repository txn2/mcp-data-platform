//go:build integration

package acceptance

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Issue #2889: deleting an API catalog retires the vendor pages it imported,
// with their versions kept, and a catalog created later under the same id
// serves none of them: fetch of a former page is found: false and the portal
// lists none, even with a trusted connection. Importing again into the new
// catalog makes its own pages, under the same slugs.
//
// Wire forms: the admin REST bodies are JSON objects: a catalog with id, name
// and display_name strings; a spec with source_kind and content strings; a
// connection with config, an object of strings, and description; the
// knowledge settings with url a string, hold a boolean and
// refresh_interval_seconds a number. fetch takes reference and purpose
// strings. No parameter touched admits a second form.

// retired2889 is how many of the catalog's vendor pages are retired and live.
func retired2889(t *testing.T, catalog string) (retired, live int) {
	t.Helper()
	if err := devDB(t).QueryRowContext(context.Background(), `SELECT count(*) FILTER (WHERE deleted_at IS NOT NULL),
		count(*) FILTER (WHERE deleted_at IS NULL) FROM portal_knowledge_pages WHERE vendor_catalog = $1`, catalog).Scan(&retired, &live); err != nil {
		t.Fatal(err)
	}
	return retired, live
}

// TestIssue2889_ADeletedCatalogsPagesAreNeverServedAgain: a catalog imports
// its vendor's pages; deleting it retires them with their versions; a new
// catalog of the same id with a trusted connection and no knowledge URL
// serves none of them; importing into it makes its own pages again.
func TestIssue2889_ADeletedCatalogsPagesAreNeverServedAgain(t *testing.T) {
	admin := connectFor(t, 5*time.Minute)
	v := knowledgeVendor2880(t, admin, "acc-2889", false)
	v.setTrust(v.trusted, true)
	v.importNow("applied")
	reader, _ := persona2880(t, admin, "acc-2889-reader", v.trusted)
	if text, refused := fetchText2880(reader, v.ref("overview")); refused {
		t.Fatalf("the imported overview page is not served: %s", firstRunes(text, 300))
	}
	row := v.pageRow("overview")
	if row == nil {
		t.Fatal("the overview page is not listed")
	}
	before := len(v.versions(asString(row["id"])))

	v.setTrust(v.trusted, false)
	for _, c := range []string{v.trusted, v.untrusted} {
		admin.rest(http.MethodDelete, "/api/v1/admin/connection-instances/api/"+c, http.NoBody)
	}
	if status, out := admin.rest(http.MethodDelete, "/api/v1/admin/api-catalogs/"+v.catalog, http.NoBody); status >= 300 {
		t.Fatalf("deleting the catalog: %d %v", status, out)
	}
	if retired, live := retired2889(t, v.catalog); retired != 2 || live != 0 {
		t.Fatalf("after the delete %d pages are retired and %d live, want 2 and 0", retired, live)
	}
	// The versions are kept, and shown to nobody: nobody can bring back a page
	// of a catalog that is gone (#3584).
	var after int
	if err := devDB(t).QueryRowContext(context.Background(), `SELECT count(*) FROM portal_knowledge_page_versions WHERE page_id = $1`, asString(row["id"])).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after < before || before == 0 {
		t.Errorf("the retired page kept %d of its %d versions", after, before)
	}
	if shown := v.versions(asString(row["id"])); len(shown) != 0 {
		t.Errorf("the versions of a retired page are still served: %v", shown)
	}

	if code := admin.restJSON(http.MethodPost, "/api/v1/admin/api-catalogs", map[string]any{
		"id": v.catalog, "name": v.catalog, "display_name": v.name,
	}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("creating the catalog again: HTTP %d", code)
	}
	if status, body := admin.rest(http.MethodPut, "/api/v1/admin/api-catalogs/"+v.catalog+"/specs/ledger",
		jsonBody(t, map[string]any{"source_kind": "inline", "content": spec2880})); status != http.StatusOK {
		t.Fatalf("saving the new catalog's spec: HTTP %d %v", status, body)
	}
	v.setTrust(v.trusted, true)
	issue1736AwaitConnection(t, admin, v.trusted)
	reader, _ = persona2880(t, admin, "acc-2889-again", v.trusted)
	for _, slug := range []string{"overview", "limits"} {
		if text, refused := fetchText2880(reader, v.ref(slug)); !refused {
			t.Errorf("the new catalog serves the deleted catalog's %s page: %s", slug, firstRunes(text, 300))
		}
	}
	if list := portalPages2880(t, admin, v.nonce); strings.Contains(list, v.pageSlug("overview")) {
		t.Error("the portal lists the deleted catalog's overview page")
	}

	v.configure(v.url, false)
	v.importNow("applied")
	if retired, live := retired2889(t, v.catalog); live != 2 || retired != 2 {
		t.Errorf("after importing into the new catalog %d pages are live and %d retired, want 2 and 2", live, retired)
	}
	if text, refused := fetchText2880(reader, v.ref("overview")); refused {
		t.Errorf("the new catalog's own import is not served: %s", firstRunes(text, 300))
	}
}

// TestIssue2889_RemovingOnlyTheKnowledgeURLKeepsThePages: the catalog stays,
// so removing only its knowledge URL leaves what it imported serving.
func TestIssue2889_RemovingOnlyTheKnowledgeURLKeepsThePages(t *testing.T) {
	admin := connectFor(t, 5*time.Minute)
	v := knowledgeVendor2880(t, admin, "acc-2889-url", false)
	v.setTrust(v.trusted, true)
	v.importNow("applied")
	if status, out := admin.rest(http.MethodDelete, v.path(""), http.NoBody); status >= 300 {
		t.Fatalf("removing the knowledge URL: %d %v", status, out)
	}
	if retired, live := retired2889(t, v.catalog); retired != 0 || live != 2 {
		t.Errorf("after removing the URL %d pages are retired and %d live, want 0 and 2", retired, live)
	}
}
