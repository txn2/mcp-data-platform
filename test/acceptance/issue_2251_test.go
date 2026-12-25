//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2251: on a dev database carried across many runs, the
// admin endpoint list reaches every endpoint a page at a time and says how
// many there are, and a call just recorded is found by a word only it holds
// before it is embedded.
//
// Wire forms: the list takes page, per_page, access and status as query
// strings; manage_script handler_list takes limit as a JSON number (its
// schema types it integer); search takes sources as an array of strings.

// TestIssue2251_TheEndpointListReachesEveryEndpointAndCountsThem: read one
// endpoint a page, the pages hold every endpoint the total names, each once,
// the three bound here among them; a filter narrows the total; and
// handler_list cut at one says how many there are.
func TestIssue2251_TheEndpointListReachesEveryEndpointAndCountsThem(t *testing.T) {
	admin := connectFor(t, 15*time.Minute) // hundreds of pages, walked more than once
	names := []string{endpointName("acc-2251-a"), endpointName("acc-2251-b"), endpointName("acc-2251-c")}
	for _, name := range names {
		saveEndpointScript(t, admin, name, issue2171EchoHandler, `{"params": {}, "caller": None}`)
		bindEndpoint(t, admin, name, "", map[string]any{"endpoint": name, "auth_mode": "authenticated", "callers": []string{"*"}})
	}

	status, first := admin.rest(http.MethodGet, "/api/v1/admin/endpoints?range=day", nil)
	if status != http.StatusOK {
		t.Fatalf("the list: %d %v", status, first)
	}
	total := int(number(t, first, "total"))
	if total < len(names) || number(t, first, "page") != 1 || number(t, first, "per_page") != 50 {
		t.Fatalf("the first page: total %v, page %v, per_page %v", first["total"], first["page"], first["per_page"])
	}

	// Another test that binds an endpoint meanwhile moves the pages: then the
	// count and the walk are of different lists, and both are made again.
	undisturbed := false
	for try := 0; try < 5 && !undisturbed; try++ {
		_, total = issue2208AllPages(t, admin, "range=day", 200)
		found := endpointsFound2251(t, admin, total, names)
		_, after := issue2208AllPages(t, admin, "range=day", 200)
		if undisturbed = after == total; undisturbed {
			for _, problem := range found {
				t.Error(problem)
			}
		}
	}
	if !undisturbed {
		t.Fatal("endpoints were added or removed during each of five walks of the list")
	}
	if status, _ := admin.rest(http.MethodGet, "/api/v1/admin/endpoints?access=everyone", nil); status != http.StatusBadRequest {
		t.Errorf("an unknown access: %d, want 400", status)
	}
}

// endpointsFound2251 walks the list one endpoint a page and reads it by kind of
// access, and answers what does not fit total.
func endpointsFound2251(t *testing.T, admin *client, total int, names []string) (problems []string) {
	t.Helper()
	say := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	// One a page, to the end: every endpoint, each once.
	seen := map[string]int{}
	for page := 1; page <= total+1; page++ {
		status, list := admin.rest(http.MethodGet, fmt.Sprintf("/api/v1/admin/endpoints?range=day&per_page=1&page=%d", page), nil)
		if status != http.StatusOK {
			t.Fatalf("page %d: %d %v", page, status, list)
		}
		rows, _ := list["endpoints"].([]any)
		if page > total {
			if len(rows) != 0 || int(number(t, list, "total")) != total {
				say("past the last page: %d endpoints, total %v", len(rows), list["total"])
			}
			break
		}
		if len(rows) != 1 {
			say("page %d of %d holds %d endpoints", page, total, len(rows))
			return problems
		}
		e, _ := rows[0].(map[string]any)
		seen[fmt.Sprint(e["name"])]++
	}
	if len(seen) != total {
		say("%d pages named %d distinct endpoints", total, len(seen))
	}
	for _, name := range names {
		if seen[name] != 1 {
			say("%s was listed %d times across the pages", name, seen[name])
		}
	}

	// A filter narrows the count, not only the page. The kinds of access hold
	// every endpoint between them, those of an application's own people (#2878)
	// too.
	sum := 0
	counts := map[string]int{}
	for _, access := range []string{"authenticated", "public", "bot_check", "application"} {
		_, counts[access] = issue2208AllPages(t, admin, "range=day&access="+access, 200)
		sum += counts[access]
	}
	if counts["authenticated"] < len(names) || sum != total {
		say("by access %v, of %d endpoints", counts, total)
	}
	// The MCP listing says what it left out.
	out := admin.call("manage_script", map[string]any{"command": "handler_list", "kind": "endpoint", "limit": 1})
	if number(t, out, "count") != 1 || int(number(t, out, "total")) != total {
		say("handler_list kind=endpoint limit=1: count %v, total %v (want 1 of %d)", out["count"], out["total"], total)
	}
	return problems
}

// TestIssue2251_AFreshCallIsFoundByAWordOnlyItHolds: once the call is
// recorded, one search for a word only it holds finds it, without waiting for
// the embedding service: the exact word ranks it above every recorded call
// that matches none of the query, however near in meaning.
func TestIssue2251_AFreshCallIsFoundByAWordOnlyItHolds(t *testing.T) {
	c := connect(t)
	admin := connect(t)
	marker := fmt.Sprintf("acceptance2251nonce%d", time.Now().UnixNano())
	invokeCarriesReference1624(c, "Acceptance #2251: a call found by the one word it holds, "+marker)
	awaitRecord(admin, c.sessionID)

	hits := callHits(c.call("search", map[string]any{
		"intent":  marker,
		"sources": []any{"calls"},
		"limit":   25,
		"purpose": "Acceptance #2251: find a call recorded a moment ago by its word.",
	}))
	if len(hits) == 0 {
		t.Fatal("the calls source returned nothing for the word")
	}
	if text, _ := hits[0]["text"].(string); !strings.Contains(text, marker) {
		t.Errorf("the first call hit is not the one holding the word: %.200s (of %d hits)", text, len(hits))
	}
}
