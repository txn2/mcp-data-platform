package catalogapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

// TestDelete_ACatalogOfTheConfigurationFile (#3457): a catalog that only a
// connection of the configuration file uses is kept, and the refusal names it.
func TestDelete_ACatalogOfTheConfigurationFile(t *testing.T) {
	t.Parallel()
	ctx, store := context.Background(), apicatalog.NewMemoryStore()
	if err := store.CreateCatalog(ctx, apicatalog.Catalog{ID: "shop-3", Name: "shop", DisplayName: "Shop", Version: "3"}); err != nil {
		t.Fatal(err)
	}
	webStore := apicatalog.UsingConnection{Kind: "api", Name: "web-store", File: true}
	users := []apicatalog.UsingConnection{webStore}
	var broken error
	mux := testMux(Config{Catalogs: store, Mutable: true, Connections: func(context.Context) (map[string][]apicatalog.UsingConnection, error) {
		return map[string][]apicatalog.UsingConnection{"shop-3": users}, broken
	}})
	refused := func(want string) {
		t.Helper()
		res := doJSON(t, mux, http.MethodDelete, "/api/v1/admin/api-catalogs/shop-3", nil)
		if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), want) {
			t.Fatalf("%d %s, want %q", res.Code, res.Body.String(), want)
		}
	}
	refused("web-store uses “Shop, version 3”. To delete this version, move it to another version first. web-store is set in the configuration file of the server, so it is changed there.")
	users = []apicatalog.UsingConnection{webStore, {Kind: "graphql", Name: "crm", File: true}, {Kind: "api", Name: "till"}}
	refused("web-store, crm and till use “Shop, version 3”. To delete this version, move them to another version first. web-store and crm are set in the configuration file of the server, so they are changed there.")

	broken = errors.New("no database")
	if res := doJSON(t, mux, http.MethodDelete, "/api/v1/admin/api-catalogs/shop-3", nil); res.Code != http.StatusInternalServerError {
		t.Fatalf("a catalog is not deleted when it is not known who uses it: %d", res.Code)
	}
	users, broken = nil, nil
	if res := doJSON(t, mux, http.MethodDelete, "/api/v1/admin/api-catalogs/shop-3", nil); res.Code != http.StatusOK {
		t.Fatalf("nothing uses it: %d %s", res.Code, res.Body.String())
	}
}

// TestBuiltInCatalogsAreNotChanged: the portal renews its own catalogs at every
// start, so a change of one would be lost.
func TestBuiltInCatalogsAreNotChanged(t *testing.T) {
	t.Parallel()
	mux, store := newCatalogTestHandler(t)
	at := "/api/v1/admin/api-catalogs/" + apicatalog.AdminCatalogID
	if err := store.CreateCatalog(context.Background(), apicatalog.Catalog{ID: apicatalog.AdminCatalogID, Name: "Platform"}); err != nil {
		t.Fatal(err)
	}
	for _, one := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPut, at, map[string]string{"name": "x", "display_name": "x"}},
		{http.MethodDelete, at, nil},
		{http.MethodPut, at + "/specs/default", map[string]string{"source_kind": "inline", "content": "{}"}},
		{http.MethodDelete, at + "/specs/default", nil},
	} {
		res := doJSON(t, mux, one.method, one.path, one.body)
		if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "This is the catalog of the portal itself.") {
			t.Errorf("%s %s: %d %s", one.method, one.path, res.Code, res.Body.String())
		}
	}
	if copiedKind(apicatalog.SourceEmbedded) != apicatalog.SourceInline || copiedKind(apicatalog.SourceURL) != apicatalog.SourceURL {
		t.Error("a copy of the portal's own description is a text nobody renews")
	}
}
