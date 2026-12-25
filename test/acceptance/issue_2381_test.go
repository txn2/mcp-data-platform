//go:build integration

package acceptance

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/embedding"
)

// Issue #2381: the catalog search index mirrors at most
// knowledge.catalog_index.max_entries datasets. It took them in reference
// order, so API operations ("api" sorts before "trino") filled it before any
// table, and its coverage compared the mirror with itself and read healthy.
//
// The criterion starts this tree's binary twice on a fresh database of its
// own, because the cap is a start-time setting and the dev stack's catalog is
// far under the default: once to scan a catalog holding Trino tables, the
// api-test fixture's operations and the platform's own platform-admin
// operations, then again with the cap set two above the number of tables.
//
// Wire forms: search's intent is a string, sent as one; the admin routes take
// JSON bodies, sent as objects.

const issue2381Key = "acceptance-2381-key"

// issue2381Wait is how long each platform's client session lasts. The
// criterion waits up to three minutes for a scan, five for the first start's
// index queue to drain and six for the capped index to embed its entries,
// which outlasts the suite's default two-minute session; a session shorter
// than the wait ends it with "context deadline exceeded" rather than with the
// platform's answer (#1738).
const issue2381Wait = 15 * time.Minute

const issue2381Config = `
server:
  name: acceptance-2381
  transport: http
  address: "%%s"
auth:
  api_keys:
    enabled: true
    keys:
      - key: "` + issue2381Key + `"
        name: "acceptance"
        roles: ["admin"]
personas:
  admin:
    display_name: "Administrator"
    roles: ["admin"]
    tools:
      allow: ["*"]
    connections:
      allow: ["*"]
database:
  dsn: "%s"
admin:
  enabled: true
memory:
  embedding:
    provider: ollama
    ollama:
      url: "%s"
      model: "nomic-embed-text"
knowledge:
  enabled: true
  index_reconcile_interval: 2s
  catalog_index:
    max_entries: %d
workflow:
  require_search: false
  require_schema: false
scripts:
  worker:
    enabled: false
notifications:
  enabled: false
thumbnails:
  enabled: false
toolkits:
  trino:
    enabled: true
    instances:
      dev:
        host: "localhost"
        port: 9283
        user: "dev"
        catalog: "memory"
        schema: "default"
        ssl: false
`

func issue2381ConfigFor(dsn, embedder string, maxEntries int) string {
	return fmt.Sprintf(issue2381Config, dsn, embedder, maxEntries)
}

// issue2381Count runs one counting query against the criterion's database.
func issue2381Count(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var n int
	if err := db.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// issue2381Fixture registers the api-test fixture connection with its spec,
// the way the dev stack registers it.
func issue2381Fixture(t *testing.T, c *client) {
	t.Helper()
	res, err := http.Get("http://localhost:9282/openapi.yaml") //nolint:noctx // a loopback fixture
	if err != nil {
		t.Fatalf("reading the api-test fixture's spec: %v", err)
	}
	spec, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if status, out := c.rest(http.MethodPost, "/api/v1/admin/api-catalogs", jsonBody(t, map[string]any{
		"id": "api-test-fixture", "name": "api-test-fixture", "display_name": "API Test Fixture",
	})); status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("creating the fixture catalog answered %d %v", status, out)
	}
	if status, out := c.rest(http.MethodPut, "/api/v1/admin/api-catalogs/api-test-fixture/specs/default", jsonBody(t, map[string]any{
		"source_kind": "inline", "content": string(spec),
	})); status/100 != 2 {
		t.Fatalf("storing the fixture spec answered %d %v", status, out)
	}
	if status, out := c.rest(http.MethodPut, "/api/v1/admin/connection-instances/api/api-test-fixture", jsonBody(t, map[string]any{
		"config": map[string]any{
			"base_url": "http://localhost:9282", "auth_mode": "api_key", "credential": "apitest-dev-key-2024",
			"api_key_placement": "header", "api_key_header": "X-API-Key", "connection_name": "api-test-fixture",
			"trust_level": "untrusted", "catalog_id": "api-test-fixture",
		},
		"description": "Acceptance #2381: API operations for the catalog.",
	})); status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("creating the fixture connection answered %d %v", status, out)
	}
}

// issue2381Await polls until ok reports true or within passes.
func issue2381Await(t *testing.T, within time.Duration, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen within %s", what, within)
		}
		time.Sleep(time.Second)
	}
}

// embedder2381 answers Ollama's two embedding routes at once, with a vector
// made of each text's words. The criterion is about which datasets the index
// holds, and a first start embeds every platform-admin operation and built-in
// knowledge page: with the real model that took a CI runner over 25 minutes
// (#3585).
func embedder2381(t *testing.T) string {
	t.Helper()
	vector := func(text string) []float64 {
		v := make([]float64, embedding.DefaultDimension)
		v[0] = 1 // no text has the zero vector, which has no direction
		for _, word := range strings.Fields(strings.ToLower(text)) {
			v[crc32.ChecksumIEEE([]byte(word))%embedding.DefaultDimension]++
		}
		return v
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/embed", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		out := make([][]float64, 0, len(in.Input))
		for _, text := range in.Input {
			out = append(out, vector(text))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": out})
	})
	mux.HandleFunc("POST /api/embeddings", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Prompt string `json:"prompt"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		_ = json.NewEncoder(w).Encode(map[string]any{"embedding": vector(in.Prompt)})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

const (
	issue2381LiveDatasets = `SELECT COUNT(*) FROM catalog_entities WHERE kind = 'dataset' AND removed_at IS NULL`
	issue2381Tables       = issue2381LiveDatasets + ` AND connection_kind = 'trino'`
	issue2381AdminOps     = issue2381LiveDatasets + ` AND connection_kind = 'api' AND connection_name = 'platform-admin'`
	issue2381FixtureOps   = issue2381LiveDatasets + ` AND connection_kind = 'api' AND connection_name = 'api-test-fixture'`
)

// TestIssue2381_ACappedIndexKeepsTablesAndReadsShort is the ticket's three
// criteria: on a catalog larger than the cap, the index keeps every table
// (the stated rule: tables, then GraphQL operations, then API operations),
// a curated table is reachable by search, the platform's own platform-admin
// operations are never mirrored, and the Indexing coverage holds the index to
// the catalog's total (less platform-admin's) and is not healthy while
// datasets are left out.
func TestIssue2381_ACappedIndexKeepsTablesAndReadsShort(t *testing.T) {
	dev := connect(t)
	schema := schema1918(t, dev, "2381", "ledger")
	exec1918(dev, "CREATE TABLE memory."+schema+".ledger (entry_id bigint, amount decimal(12,2))")

	name := fmt.Sprintf("acceptance_2381_%d", time.Now().UnixNano())
	devPSQL(t, "mcp_platform", "CREATE DATABASE "+name)
	t.Cleanup(func() { devPSQL(t, "mcp_platform", "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	dsn := "postgres://platform:platform_secret@localhost:" + devPostgresPort() + "/" + name + "?sslmode=disable"
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// First start: the catalog is scanned, the table curated.
	embedder := embedder2381(t)
	first := startPlatform(t, issue2381ConfigFor(dsn, embedder, 5000))
	first.serving(t, 3*time.Minute)
	admin := connectAtFor(t, first.base, issue2381Key, issue2381Wait)
	issue2381Fixture(t, admin)
	ref := catalog.DatasetRef("trino", "dev", "memory", schema, "ledger").String()
	issue2381Await(t, 3*time.Minute, "the scan cataloging the table, the fixture and platform-admin", func() bool {
		admin.rest(http.MethodPost, "/api/v1/admin/catalog/scans", http.NoBody)
		return issue2381Count(t, db, issue2381LiveDatasets+` AND reference = $1`, ref) == 1 &&
			issue2381Count(t, db, issue2381FixtureOps) > 2 && issue2381Count(t, db, issue2381AdminOps) > 0
	})
	phrase := fmt.Sprintf("settlement ledger reconciled nightly marker%d", time.Now().UnixNano())
	issue1921Write(t, admin, ref, "description", phrase)
	tables := issue2381Count(t, db, issue2381Tables)
	// A fresh database starts with every source unindexed: the built-in
	// knowledge pages, the platform-admin operations, the tools. Writes are
	// claimed ahead of the reconciler, so a first start stopped with that
	// queue still pending hands it to the second start, ahead of the capped
	// catalog job this criterion times (#2429).
	issue2381Await(t, 5*time.Minute, "the first start's index queue draining", func() bool {
		return issue2381Count(t, db, `SELECT COUNT(*) FROM index_jobs WHERE status IN ('pending', 'running')`) == 0
	})
	first.stop(t)

	// Second start, with room for every table and two operations.
	capped := tables + 2
	second := startPlatform(t, issue2381ConfigFor(dsn, embedder, capped))
	second.serving(t, 3*time.Minute)
	admin = connectAtFor(t, second.base, issue2381Key, issue2381Wait)

	var cov map[string]any
	var verdict string
	issue2381Await(t, 6*time.Minute, "the capped index embedding its entries", func() bool {
		kind := summaryKinds1837(t, admin)["catalog-datasets"]
		cov, _ = kind["coverage"].(map[string]any)
		verdict, _ = kind["verdict"].(string)
		indexed, _ := cov["indexed"].(float64)
		if int(indexed) == capped && verdict != "indexing" {
			return true
		}
		t.Logf("waiting on the capped index: verdict %q, coverage %v, want %d indexed", verdict, cov, capped)
		return false
	})
	expected := issue2381Count(t, db, issue2381LiveDatasets) - issue2381Count(t, db, issue2381AdminOps)
	if got, _ := cov["expected"].(float64); int(got) != expected || expected <= capped {
		t.Errorf("coverage %v: expected %v, want the catalog's %d live datasets less platform-admin's, above the cap %d",
			cov, cov["expected"], expected, capped)
	}
	if verdict != "degraded" {
		t.Errorf("the capped index reads %q, want degraded while datasets are left out", verdict)
	}

	// Every table is mirrored, and no platform-admin operation is.
	mirroredTables := issue2381Count(t, db, `SELECT COUNT(*) FROM catalog_datasets WHERE urn LIKE 'mcp:dataset:(trino,%'`)
	mirroredAdmin := issue2381Count(t, db, `SELECT COUNT(*) FROM catalog_datasets WHERE urn LIKE 'mcp:dataset:(api,platform-admin,%'`)
	if mirroredTables != tables || mirroredAdmin != 0 {
		t.Errorf("the index mirrors %d of %d tables and %d platform-admin operations, want every table and none",
			mirroredTables, tables, mirroredAdmin)
	}

	res, text, err := admin.callRaw("search", map[string]any{
		"intent": phrase, "purpose": "Acceptance #2381: a curated table under a binding cap.",
	})
	if err != nil || res.IsError {
		t.Fatalf("search failed: %v %s", err, text)
	}
	if !strings.Contains(text, ref) {
		t.Errorf("search for the table's curated description did not return %s:\n%s", ref, firstRunes(text, 1500))
	}
}
