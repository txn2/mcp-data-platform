//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"hash/crc32"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/embedding"
)

// Acceptance for #3684: a search of API endpoints embeds its query once however
// many connections there are, answers inside its limit, and gives equal searches
// the same endpoints in the same order; a connection the caller cannot reach is
// not in the result. The criterion runs this tree's binary on a database of its
// own, with an embedder that takes 200 ms for a text and counts them. A search
// box in the portal sends the same search and looks as it did.
//
// Wire forms: search takes intent as a string, sources as a list of strings and
// limit as a number.

const connections3684 = 50

// embedder3684 is an Ollama that takes 200 ms for every request, and counts the
// requests that carry the marker.
func embedder3684(t *testing.T, marker string) (url string, asked *atomic.Int64) {
	t.Helper()
	asked = new(atomic.Int64)
	answer := func(texts []string) [][]float64 {
		out := make([][]float64, len(texts))
		for i, text := range texts {
			if strings.Contains(text, marker) {
				asked.Add(1)
			}
			v := make([]float64, embedding.DefaultDimension)
			v[0] = 1
			for word := range strings.FieldsSeq(strings.ToLower(text)) {
				v[crc32.ChecksumIEEE([]byte(word))%embedding.DefaultDimension]++
			}
			out[i] = v
		}
		time.Sleep(200 * time.Millisecond)
		return out
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/embed", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": answer(in.Input)})
	})
	mux.HandleFunc("POST /api/embeddings", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Prompt string `json:"prompt"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		_ = json.NewEncoder(w).Encode(map[string]any{"embedding": answer([]string{in.Prompt})[0]})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL, asked
}

func TestIssue3684_OneEmbeddingWhateverTheConnections(t *testing.T) {
	requireGraphQLUpstream(t)
	name := fmt.Sprintf("acceptance_3684_%d", time.Now().UnixNano())
	devPSQL(t, "mcp_platform", "CREATE DATABASE "+name)
	t.Cleanup(func() { devPSQL(t, "mcp_platform", "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	dsn := "postgres://platform:platform_secret@localhost:" + devPostgresPort() + "/" + name + "?sslmode=disable"
	marker := fmt.Sprintf("marker%d", time.Now().UnixNano())
	embedder, asked := embedder3684(t, marker)
	p := startPlatform(t, issue2381ConfigFor(dsn, embedder, 5000))
	p.serving(t, 3*time.Minute)
	c := connectAtFor(t, p.base, issue2381Key, 10*time.Minute)
	issue2381Fixture(t, c)
	put := func(kind, conn string, config map[string]any) {
		if status := c.restJSON(http.MethodPut, "/api/v1/admin/connection-instances/"+kind+"/"+conn, map[string]any{
			"config": config, "description": "Acceptance #3684.",
		}); status/100 != 2 {
			t.Fatalf("registering %s answered %d", conn, status)
		}
	}
	for i := range connections3684 {
		put("api", fmt.Sprintf("acc-3684-%02d", i), fixtureConnectionConfig(fmt.Sprintf("acc-3684-%02d", i), "api-test-fixture"))
	}
	for i := range 5 {
		put("graphql", fmt.Sprintf("acc-3684-graphql-%d", i), map[string]any{
			"endpoint_url": issue1277Endpoint(), "connection_name": fmt.Sprintf("acc-3684-graphql-%d", i), "call_timeout": "30s",
		})
	}
	find := func(intent string) (hits []any, took time.Duration) {
		start := time.Now()
		out := c.call("search", map[string]any{
			"intent": intent, "sources": []any{"endpoints"}, "limit": 50, "purpose": "Acceptance #3684: one embedding for one search.",
		})
		took = time.Since(start)
		for _, g := range listOf(out, "groups") {
			group, _ := g["hits"].([]any)
			hits = append(hits, group...)
		}
		return hits, took
	}
	// No operation has the word, so only its vector finds one: the operations
	// are indexed once the search answers a full list.
	waitFor(t, "the connections' operations are found by meaning", func() (bool, string) {
		hits, _ := find("pagination link unindexedword")
		return len(hits) == 50, fmt.Sprintf("%d hits", len(hits))
	})
	first, took := find("pagination link " + marker)
	if n := asked.Load(); n != 1 {
		t.Errorf("a search over %d connections embedded its query %d times", connections3684, n)
	}
	if len(first) != 50 {
		t.Errorf("the search found %d endpoints, want a full list of 50", len(first))
	}
	// An embedding for each connection takes 10 seconds.
	if took > 3*time.Second {
		t.Errorf("the search took %s", took)
	}
	for range 3 {
		if again, _ := find("pagination link " + marker); !reflect.DeepEqual(ids3684(first), ids3684(again)) {
			t.Fatalf("two equal searches answered %v and %v", ids3684(first), ids3684(again))
		}
	}
	t.Logf("%d connections: %d endpoints in %s", connections3684, len(first), took)
}

// ids3684 is what names each hit, in the order given.
func ids3684(hits []any) []string {
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		hit, _ := h.(map[string]any)
		out = append(out, fmt.Sprint(hit["reference"], hit["ref"], hit["id"], hit["title"]))
	}
	return out
}
