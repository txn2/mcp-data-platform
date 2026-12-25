package catalogapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

func TestAnOldDescriptionBecomesACatalog(t *testing.T) {
	store := apicatalog.NewMemoryStore()
	old := map[string]string{"shop_api": metadataSpec, "broken": "not a description", "bare": ""}
	mux := http.NewServeMux()
	Register(mux, Config{
		Catalogs: store, Mutable: true, Author: func(*http.Request) string { return "alex@example.com" },
		OldDescription: func(_ context.Context, name string) (string, error) { return old[name], nil },
	})
	const base = "/api/v1/admin/connection-instances/api/"
	for _, want := range []string{"shop-api-1", "shop-api-2"} {
		res := doJSON(t, mux, http.MethodPost, base+"shop_api/description-to-catalog", nil)
		var made struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &made); err != nil || res.Code != http.StatusCreated || made.ID != want {
			t.Fatalf("made %q with %d (%v), want %s: %s", made.ID, res.Code, err, want, res.Body.String())
		}
		spec, err := store.GetSpec(context.Background(), want, "default")
		if err != nil || spec.OperationCount != 1 {
			t.Fatalf("the catalog's description = %+v, %v", spec, err)
		}
	}
	for name, want := range map[string]int{"broken": http.StatusBadRequest, "bare": http.StatusNotFound, "gone": http.StatusNotFound} {
		if res := doJSON(t, mux, http.MethodPost, base+name+"/description-to-catalog", nil); res.Code != want {
			t.Errorf("%s answered %d, want %d", name, res.Code, want)
		}
	}
	if all, _ := store.ListCatalogs(context.Background()); len(all) != 2 {
		t.Errorf("%d catalogs, want 2", len(all))
	}
}
