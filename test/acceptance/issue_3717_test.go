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

// Acceptance for #3717: a search finds and counts what matches. A made-up word
// finds nothing, in the portal and through the tool; a word three pages hold is
// counted three times and not as every page there is; and a page that shares no
// word with the question is still found. The embedding server is the one of
// #3698, whose vectors follow the words. The figures of a real model, on
// questions with known answers, are in the pull request.
//
// Wire forms: the portal's search takes q and limit in the query string; search
// takes intent and purpose as strings and limit as a number.

// counted3717 is what each source of an answer says of its matches.
func counted3717(t *testing.T, c *client, words string) map[string]string {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/portal/search?limit=50&q="+url.QueryEscape(words), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("searching: %d %v", status, out)
	}
	got := map[string]string{}
	for _, raw := range asSlice3707(out["coverage"]) {
		m := asMap(raw)
		n, _ := m["matched"].(float64)
		capped, _ := m["matched_capped"].(bool)
		if n > 0 || capped {
			got[asString(m["source"])] = fmt.Sprintf("%.0f %t", n, capped)
		}
	}
	return got
}

func TestIssue3717_OnlyWhatMatchesIsCounted(t *testing.T) {
	p := newPlatform3698(t)
	page := meant3716(t, p)
	p.exec(t,
		`INSERT INTO portal_knowledge_pages (id, slug, title, body) SELECT 'k' || n, 'page-' || n, 'Store ' || n, 'Counting the stock is done each week.' FROM generate_series(1, 100) n`,
		`INSERT INTO portal_knowledge_pages (id, slug, title, body) SELECT 'q' || n, 'quay-' || n, 'Quayside ' || n, 'Moorings.' FROM generate_series(1, 3) n`)
	pollUntil(t, "every page embedded", 5*time.Minute, func() (bool, string) {
		var n int
		err := p.db.QueryRowContext(t.Context(), `SELECT count(DISTINCT page_id) FROM portal_knowledge_page_embedding_chunks`).Scan(&n)
		return err == nil && n >= 104, fmt.Sprint(n, err)
	})

	const made = "zqxvplume"
	a, _ := found3698(t, p.admin, made, "")
	if a.Ranking != "hybrid" || len(a.refs()) != 0 {
		t.Errorf("a made-up word, ranked %s, found %v", a.Ranking, a.refs())
	}
	if got := counted3717(t, p.admin, made); len(got) != 0 {
		t.Errorf("a made-up word is counted: %v", got)
	}
	out := p.admin.call("search", map[string]any{"intent": made, "limit": 20, "purpose": "Acceptance #3717: a made-up word."})
	if hits := asSlice3707(out["results"]); out["ranking"] != "hybrid" || len(hits) != 0 {
		t.Errorf("the tool, ranked %v, found %s", out["ranking"], asJSON(hits))
	}

	// The searches of one kind: each finds what holds a word, and nothing for
	// one nothing holds.
	p.exec(t, `INSERT INTO prompts (name, display_name, description, content, scope, status, enabled, source, owner_email)
		VALUES ('harbourmaster-report', 'Harbourmaster report', 'Who is in charge.', 'Name them.', 'global', 'approved', TRUE, 'operator', '')`)
	for path, holds := range map[string]string{"knowledge-pages/search": "quayside", "prompts/search": "harbourmaster", "knowledge/insights/search": "", "memory/records/search": ""} {
		if _, _, said := p.admin.restGet("/api/v1/portal/"+path+"?q="+made, nil); strings.Contains(said, `"score"`) {
			t.Errorf("%s: a made-up word finds %s", path, said)
		}
		if holds == "" {
			continue
		}
		if _, _, said := p.admin.restGet("/api/v1/portal/"+path+"?q="+holds, nil); !strings.Contains(said, `"score"`) {
			t.Errorf("%s: %q finds %s", path, holds, said)
		}
	}
	if out := p.admin.call("manage_prompt", map[string]any{"command": "list", "query": made}); number(t, out, "count") != 0 {
		t.Errorf("manage_prompt finds %s for a made-up word", asJSON(out))
	}

	three, _ := found3698(t, p.admin, "quayside", "")
	if got := counted3717(t, p.admin, "quayside")["knowledge_pages"]; got != "3 false" || len(three.refs()) != 3 {
		t.Errorf("a word three pages hold is counted %q: %v", got, three.refs())
	}
	if many := counted3717(t, p.admin, "store")["knowledge_pages"]; many != "50 true" {
		t.Errorf("a word a hundred pages hold is counted %q", many)
	}
	meant, _ := found3698(t, p.admin, "flood gate", "")
	if !slices.Contains(meant.refs(), page) {
		t.Errorf("the page that answers in other words is not found: %v", meant.refs())
	}
}
