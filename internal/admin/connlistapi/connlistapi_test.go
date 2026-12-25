package connlistapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
)

func open(next http.Handler) http.Handler { return next }

func serve(t *testing.T, cfg Config, path string, into any) (status int, body string) {
	t.Helper()
	if cfg.SignsIn == nil {
		cfg.SignsIn = func(c connserved.Connection) (time.Duration, bool) { return 0, c.Kind == "mcp" }
	}
	if cfg.Author == nil {
		cfg.Author = func(*http.Request) string { return "dana@example.com" }
	}
	mux := http.NewServeMux()
	Register(mux, open, cfg)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/admin/connection-instances/"+path, http.NoBody))
	if into != nil {
		if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
			t.Fatalf("%s: %v", w.Body.String(), err)
		}
	}
	return w.Code, w.Body.String()
}

func holding(conns ...connserved.Connection) func(context.Context) ([]connserved.Connection, error) {
	return func(context.Context) ([]connserved.Connection, error) { return conns, nil }
}

func TestNoAnswerHoldsAConfiguration(t *testing.T) {
	saved := time.Now().Add(-time.Hour)
	cfg := Config{Changes: true, All: holding(
		connserved.Connection{Kind: "api", Name: "maps", CreatedBy: "dana@example.com", UpdatedAt: &saved, Config: map[string]any{
			"base_url": "https://user:hush-1@maps.example.com/v2?key=hush-2", "credential": "hush-3", "catalog_id": "c",
		}},
		connserved.Connection{
			Kind: "trino", Name: "warehouse", Default: true, FileDeclared: true, UpdatedAt: &saved, CreatedBy: "dana@example.com",
			Config: map[string]any{"host": "trino.example.com", "port": 8443, "password": "hush-4"},
		},
		connserved.Connection{Kind: "appdb", Name: "own", CreatedBy: connserved.BySystem, Config: map[string]any{"host": "db", "database": "app"}},
	)}
	var out Answer
	status, body := serve(t, cfg, "list?sort=name", &out)
	if status != http.StatusOK || strings.Contains(body, "hush") {
		t.Fatalf("%d %s", status, body)
	}
	maps, own, warehouse := out.Items[0], out.Items[1], out.Items[2]
	if maps.Address != "maps.example.com/v2" || maps.SetIn != SetInPortal || !maps.CanChange || maps.AddedBy != "dana@example.com" {
		t.Errorf("maps: %+v", maps)
	}
	if warehouse.Address != "trino.example.com:8443" || warehouse.SetIn != SetInFile || warehouse.CanChange || !warehouse.Default || warehouse.AddedBy != "" {
		t.Errorf("warehouse: %+v", warehouse)
	}
	if own.SetIn != SetBySystem || own.CanChange || own.Address != "db/app" {
		t.Errorf("own: %+v", own)
	}
	if _, body := serve(t, cfg, "list?q=hush", nil); !strings.Contains(body, `"items":[]`) {
		t.Errorf("a search does not find a secret: %s", body)
	}
}

func TestTheListIsNarrowedAndCounted(t *testing.T) {
	cfg := Config{Changes: true, All: holding(
		connserved.Connection{Kind: "api", Name: "maps", Config: map[string]any{}, WaitingFor: []string{"maps-key"}},
		connserved.Connection{Kind: "api", Name: "shop", Config: map[string]any{"catalog_id": "shop"}},
		connserved.Connection{Kind: "s3", Name: "files"},
		connserved.Connection{Kind: "api", Name: "platform-admin", CreatedBy: connserved.BySystem},
	)}
	var out Answer
	serve(t, cfg, "list", &out)
	if out.Items[0].Name != "maps" || out.NeedAttention != 1 || out.HasDatabase {
		t.Fatalf("what needs somebody comes first: %+v", out)
	}
	serve(t, cfg, "list?f.kind=api&f.attention=yes", &out)
	if len(out.Items) != 1 || out.Items[0].Name != "maps" || out.NeedAttention != 1 {
		t.Fatalf("got %+v", out.Items)
	}
	serve(t, cfg, "list?f.state=no_description", &out)
	if len(out.Items) != 1 {
		t.Fatalf("a state behind a worse one is found: %+v", out.Items)
	}
	serve(t, cfg, "list?q=maps-key%20waiting", &out)
	if len(out.Items) != 1 {
		t.Fatalf("a missing secret and a state are found by their words: %+v", out.Items)
	}
	if status, _ := serve(t, cfg, "list?sort=secret", nil); status != http.StatusBadRequest {
		t.Fatalf("an unknown order: %d", status)
	}
}

func TestAConnectionThatIsNotThere(t *testing.T) {
	cfg := Config{All: holding(connserved.Connection{Kind: "api", Name: "maps"})}
	for _, path := range []string{"trino/maps/state", "api/other/state", "api/other/uses"} {
		if status, _ := serve(t, cfg, path, nil); status != http.StatusNotFound {
			t.Errorf("%s: %d", path, status)
		}
	}
	cfg.All = func(context.Context) ([]connserved.Connection, error) {
		return nil, errors.New("host=db password=hush")
	}
	for _, path := range []string{"list", "api/maps/state"} {
		if status, body := serve(t, cfg, path, nil); status != http.StatusInternalServerError || strings.Contains(body, "hush") {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
}

// TestAPageStandsInTheListItWasOpenedFrom: the neighbors are those of the
// list with the same search and order, and a search puts the best match of
// the name first.
func TestAPageStandsInTheListItWasOpenedFrom(t *testing.T) {
	cfg := Config{Changes: true, All: holding(
		connserved.Connection{Kind: "s3", Name: "archive", Description: "Old orders"},
		connserved.Connection{Kind: "api", Name: "orders", Config: map[string]any{}},
		connserved.Connection{Kind: "trino", Name: "new-orders"},
		connserved.Connection{Kind: "s3", Name: "files"},
	)}
	var out Answer
	serve(t, cfg, "list?q=orders", &out)
	got := make([]string, 0, len(out.Items))
	for _, i := range out.Items {
		got = append(got, i.Name)
	}
	if strings.Join(got, " ") != "orders new-orders archive" {
		t.Fatalf("the best match is not first: %v", got)
	}
	var one One
	if status, body := serve(t, cfg, "trino/new-orders/state?q=orders", &one); status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	if one.Place.Previous != "api/orders" || one.Place.Next != "s3/archive" || one.Place.Position != 2 || one.Place.Total != 3 {
		t.Errorf("place: %+v", one.Place)
	}
	if one.Version == "" {
		t.Error("a page has no version to save from")
	}
	serve(t, cfg, "s3/files/state?q=orders", &one)
	if one.Place.Position != 0 || one.Place.Total != 3 {
		t.Errorf("a connection the search does not find has no place: %+v", one.Place)
	}
}

// A stored value over its limit is told with the limit, so the page can say it.
func TestASettingOverItsLimitIsTold(t *testing.T) {
	cfg := Config{All: holding(
		connserved.Connection{Kind: "graphql", Name: "deep", Config: map[string]any{"endpoint_url": "https://api.example.com/graphql", "max_query_depth": float64(5000)}},
		connserved.Connection{Kind: "graphql", Name: "usual", Config: map[string]any{"endpoint_url": "https://api.example.com/graphql"}},
	)}
	for name, want := range map[string]string{
		"deep":  `"over_limit":[{"key":"max_query_depth","label":"Most levels in a query","most":"1,000"}]`,
		"usual": `"over_limit":[]`,
	} {
		if status, body := serve(t, cfg, "graphql/"+name+"/state", nil); status != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
}

func TestWhereAConnectionGoes(t *testing.T) {
	for want, c := range map[string]connserved.Connection{
		"trino.example.com:8443":              {Kind: "trino", Config: map[string]any{"host": " trino.example.com ", "port": 8443}},
		"trino.example.com":                   {Kind: "trino", Config: map[string]any{"host": "trino.example.com", "port": 0}},
		"db.example.com:5432/shop":            {Kind: "appdb", Config: map[string]any{"host": "db.example.com", "port": "5432", "database": "shop"}},
		"files.example.com":                   {Kind: "s3", Config: map[string]any{"endpoint": "https://key:hush@files.example.com/", "region": "eu-1"}},
		"Amazon S3, us-west-2":                {Kind: "s3", Config: map[string]any{"region": "us-west-2"}},
		"shop.example.com/graphql":            {Kind: "graphql", Config: map[string]any{"endpoint_url": "https://shop.example.com/graphql?token=hush"}},
		"tools.example.com/mcp":               {Kind: "mcp", Config: map[string]any{"endpoint": "https://tools.example.com/mcp"}},
		"api.example.com/v1":                  {Kind: "api", Config: map[string]any{"base_url": "https://api.example.com/v1/#hush"}},
		"":                                    {Kind: "s3", Config: map[string]any{}},
		"[a database without a server]":       {Kind: "appdb", Config: map[string]any{"database": "shop", "port": 5432}},
		"[an address that cannot be read]":    {Kind: "api", Config: map[string]any{"base_url": "https://hush:%zz@api"}},
		"[a setting that is not text at all]": {Kind: "mcp", Config: map[string]any{"endpoint": 7}},
	} {
		if strings.HasPrefix(want, "[a") {
			want = ""
		}
		if got := Address(c.Kind, c.Config); got != want {
			t.Errorf("%s %v: %q, not %q", c.Kind, c.Config, got, want)
		}
	}
}

func listed(t *testing.T, cfg Config, query string) string {
	t.Helper()
	var out Answer
	if status, body := serve(t, cfg, "list?"+query, &out); status != http.StatusOK {
		t.Fatalf("%s: %d %s", query, status, body)
	}
	names := make([]string, 0, len(out.Items))
	for _, i := range out.Items {
		names = append(names, i.Name)
	}
	return strings.Join(names, " ")
}

func TestTheListIsOrderedAndFiltered(t *testing.T) {
	old, late := time.Now().Add(-48*time.Hour), time.Now().Add(-time.Hour)
	cfg := Config{Changes: true, All: holding(
		connserved.Connection{Kind: "trino", Name: "lake", UpdatedAt: &old, CreatedBy: "dana@example.com", Tools: make([]string, 9)},
		connserved.Connection{Kind: "api", Name: "maps", UpdatedAt: &late, CreatedBy: "sam@example.com", Tools: make([]string, 2), Config: map[string]any{"catalog_id": "maps"}},
		connserved.Connection{Kind: "s3", Name: "files", FileDeclared: true, Tools: make([]string, 4)},
	)}
	for query, want := range map[string]string{
		"sort=tools": "maps files lake", "sort=-tools": "lake files maps", "sort=changed": "files lake maps", "sort=kind": "maps files lake",
		"sort=-name": "maps lake files", "f.set_in=file": "files", "f.added_by=sam@example.com": "maps", "f.attention=yes": "", "q=nowhere": "",
		"sort=name&page=2&per_page=2": "maps",
	} {
		if got := listed(t, cfg, query); got != want {
			t.Errorf("%s: %q, not %q", query, got, want)
		}
	}
	var out Answer
	serve(t, cfg, "list?per_page=1", &out)
	if len(out.Items) != 1 || out.Total != 3 || len(out.Filters["added_by"]) != 2 || out.Filters["kind"][0].Label == "" {
		t.Errorf("what a page counts: %+v", out)
	}
}

// An attribute is set on a connection by its kind and name, or by its name
// alone (#2999).
func TestTheListIsNarrowedByAnAttribute(t *testing.T) {
	t.Cleanup(func() { linkfilter.InstallAttributes(nil) })
	cfg := Config{All: holding(
		connserved.Connection{Kind: "trino", Name: "lake"}, connserved.Connection{Kind: "s3", Name: "files"}, connserved.Connection{Kind: "api", Name: "maps"},
	)}
	if status, _ := serve(t, cfg, "list?attr=area.region%3DNorth", nil); status != http.StatusBadRequest {
		t.Errorf("a deployment without attributes: %d", status)
	}
	held, fails := []string{"trino/lake", "maps"}, error(nil)
	linkfilter.InstallAttributes(func(context.Context, string, json.RawMessage) ([]string, error) { return held, fails })
	if got := listed(t, cfg, "sort=name&attr=area.region%3DNorth"); got != "lake maps" {
		t.Errorf("got %q", got)
	}
	var one One
	serve(t, cfg, "s3/files/state?attr=area.region%3DNorth", &one)
	if one.Name != "files" || one.Place.Position != 0 || one.Place.Total != 2 {
		t.Errorf("a page outside the narrowed list still opens: %+v", one.Place)
	}
	fails = errors.New("host=db password=hush")
	if status, body := serve(t, cfg, "list?attr=x", nil); status != http.StatusInternalServerError || strings.Contains(body, "hush") {
		t.Errorf("%d %s", status, body)
	}
}

func TestProjectsThatCannotBeRead(t *testing.T) {
	t.Cleanup(func() { linkfilter.InstallTrees(nil) })
	linkfilter.InstallTrees(func(context.Context) ([][]project.Ref, error) { return nil, errors.New("host=db password=hush") })
	for _, path := range []string{"list", "api/maps/state"} {
		status, body := serve(t, Config{All: holding(connserved.Connection{Kind: "api", Name: "maps"})}, path, nil)
		if status != http.StatusInternalServerError || strings.Contains(body, "hush") {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
}
