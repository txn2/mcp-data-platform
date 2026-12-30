//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3716: what a search asked the embedding server is kept for the
// same words, so selecting a type lists what its number counted when the server
// has stopped answering; a full search that had to compare words alone says so,
// and the next one finds the rest once the server answers. What the page shows
// for it is held by ui/src/pages/search/SearchPage.test.tsx, and that a kept
// embedding is bounded in number and time and tied to its model by
// pkg/knowledge/recall_test.go.
//
// Wire forms: the portal's search takes q, limit and sources in the query
// string.

// meant3716 is a page of p that "flood gate" finds by its meaning alone.
func meant3716(t *testing.T, p *platform3698) string {
	t.Helper()
	status, out := p.admin.rest(http.MethodPost, "/api/v1/portal/knowledge-pages", jsonBody(t, map[string]any{
		"slug": "storm-barrier", "title": "Storm barrier", "summary": "", "body": "Storm barrier.", "tags": []string{}, "force_new": true,
	}))
	if !succeeded(status) {
		t.Fatalf("writing the page: %d %v", status, out)
	}
	id := asString(out["id"])
	pollUntil(t, "the page embedded", 5*time.Minute, func() (bool, string) {
		var n int
		err := p.db.QueryRowContext(t.Context(), `SELECT count(*) FROM portal_knowledge_page_embedding_chunks WHERE page_id = $1`, id).Scan(&n)
		return err == nil && n > 0, fmt.Sprint(n, err)
	})
	return "knowledge_pages " + id
}

// lacks3716 is whether an answer says that results close in meaning are missing.
func lacks3716(t *testing.T, c *client, words string) bool {
	t.Helper()
	_, out := c.rest(http.MethodGet, "/api/v1/portal/search?limit=50&q="+url.QueryEscape(words), http.NoBody)
	missing, _ := out["meaning_missing"].(bool)
	return missing
}

func TestIssue3716_ATypeListsWhatItsNumberCounted(t *testing.T) {
	p := newPlatform3698(t)
	page := meant3716(t, p)
	p.exec(t, `INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES ('storm', 'ADMIN', 'admin3698@example.com', 'Storm barrier', 'text/csv', '', '')`)
	const words = "flood gate"
	pollUntil(t, "both found by their meaning", 3*time.Minute, func() (bool, string) {
		a, _ := found3698(t, p.admin, words, "")
		return slices.Contains(a.refs(), page) && slices.Contains(a.refs(), "assets storm"), strings.Join(a.refs(), ", ")
	})
	p.delay.Store(silent3698)
	only, took := found3698(t, p.admin, words, "&sources=assets")
	if only.Ranking != "hybrid" || !slices.Equal(only.refs(), []string{"assets storm"}) || took > 2*time.Second {
		t.Errorf("Assets alone, after %s, ranked %s: %v", took, only.Ranking, only.refs())
	}
	if lacks3716(t, p.admin, words) {
		t.Error("an answer with what is close in meaning says that it is missing")
	}

	// The words are shared by two people, what they find is not.
	theirs, _ := found3698(t, p.staff, words, "&sources=assets")
	if theirs.Ranking != "hybrid" || slices.Contains(theirs.refs(), "assets storm") {
		t.Errorf("another person's search, ranked %s, found %v", theirs.Ranking, theirs.refs())
	}
}

func TestIssue3716_AnAnswerWithoutMeaningSaysSoAndTheNextHasIt(t *testing.T) {
	p := newPlatform3698(t)
	page := meant3716(t, p)
	for name, state := range map[string]int64{"does not answer": silent3698, "refuses": refusing3698} {
		p.delay.Store(state)
		words := map[string]string{"does not answer": "flood gate", "refuses": "gate flood"}[name]
		a, took := found3698(t, p.admin, words, "")
		if slices.Contains(a.refs(), page) || took > 11*time.Second {
			t.Errorf("while the server %s, after %s: %v", name, took, a.refs())
		}
		if !lacks3716(t, p.admin, words) {
			t.Errorf("while the server %s the answer does not say what it lacks", name)
		}
		p.delay.Store(0)
		again, _ := found3698(t, p.admin, words, "")
		if !slices.Contains(again.refs(), page) || lacks3716(t, p.admin, words) {
			t.Errorf("once the server answers again: %v", again.refs())
		}
	}
}

// TestIssue3716_WithoutAnEmbeddingProviderNothingIsMissing starts a platform of
// its own: the stack may have a provider (DEV_EMBEDDING_PROVIDER).
func TestIssue3716_WithoutAnEmbeddingProviderNothingIsMissing(t *testing.T) {
	name := fmt.Sprintf("acceptance_3716_%d", time.Now().UnixNano())
	devPSQL(t, "mcp_platform", "CREATE DATABASE "+name)
	t.Cleanup(func() { devPSQL(t, "mcp_platform", "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	dsn := "postgres://platform:platform_secret@localhost:" + devPostgresPort() + "/" + name + "?sslmode=disable"
	config, embedding, found := strings.Cut(fmt.Sprintf(config3698, dsn, "http://127.0.0.1:9"), "\nmemory:\n")
	if !found || !strings.Contains(embedding, "provider: ollama") {
		t.Fatalf("the configuration's last section is not the embedding provider: %s", embedding)
	}
	proc := startPlatform(t, config+"\n")
	proc.serving(t, 3*time.Minute)
	c := connectAtFor(t, proc.base, keyAdmin3698, 10*time.Minute)
	_, out := c.rest(http.MethodGet, "/api/v1/portal/search?limit=50&q=zqxvplume", http.NoBody)
	if out["ranking"] != "lexical" {
		t.Fatalf("a platform with no embedding provider ranks %v", out["ranking"])
	}
	if _, said := out["meaning_missing"]; said {
		t.Errorf("the answer says that something is missing: %v", out["meaning_missing"])
	}
}
