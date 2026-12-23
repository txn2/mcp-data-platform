//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// #3556: Approvals listed the newest 100 requests with no word of more, and
// asking for the application ones listed every kind. Now a list has pages and
// says how many match, in the portal, on the route and from manage_approval.
//
// Wire forms: manage_approval's page and limit as JSON numbers, its kind as a
// string; GET /api/v1/portal/approvals takes no body.

// lists3556 runs one case of ui/e2e/paged-lists as the person key names.
func lists3556(t *testing.T, grep, key string, extra ...string) {
	t.Helper()
	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/paged-lists/playwright.config.ts", "--grep", grep)
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(append(os.Environ(), "LISTS_BASE_URL="+baseURL(), "LISTS_API_KEY="+key), extra...)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser case %q failed: %v", grep, err)
	}
}

// requests3556 keeps 130 decided renames and 5 decided calls asked for by
// email, as rows: what is tested is reading that many, and filing them would
// take 135 scripts. It answers the prefix of their ids, 000 the newest.
func requests3556(t *testing.T, c *client, email string) string {
	t.Helper()
	db := devDB(t)
	name := fmt.Sprintf("acc-3556-%d", time.Now().UnixNano())
	c.saveScript(map[string]any{
		"command": "create", "name": name,
		"description": "Acceptance #3556.", "source": "def main():\n    \"\"\"Answers one.\"\"\"\n    return 1\n",
	}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	prefix := fmt.Sprintf("apr_3556_%d_", time.Now().UnixNano())
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM approval_requests WHERE id LIKE $1`, prefix+"%") })
	if _, err := db.ExecContext(t.Context(), `
		INSERT INTO approval_requests (id, subject_kind, purpose, script_id, target, version, source_sha256, requester_email, status, decided_by, decided_at, created_at)
		SELECT $1 || lpad(n::text, 3, '0'), 'script', 'script_rename', s.id, 'renamed-' || n, 0, '', $2, 'denied', 'admin@example.com', now(), now() - n * interval '1 minute'
		FROM generate_series(0, 129) n, scripts s WHERE s.name = $3`, prefix, email, name); err != nil {
		t.Fatalf("keeping the renames: %v", err)
	}
	if _, err := db.ExecContext(t.Context(), `
		INSERT INTO approval_requests (id, subject_kind, purpose, version, source_sha256, requester_email, status, decided_by, decided_at, created_at, call_tool, call_connection, call_operation, calls_asked)
		SELECT $1 || lpad(n::text, 3, '0'), 'call', 'call_allowance', 0, '', $2, 'denied', 'admin@example.com', now(), now() - n * interval '1 minute', 'trino_query', 'acc-3556', 'query', 1
		FROM generate_series(130, 134) n`, prefix, email); err != nil {
		t.Fatalf("keeping the calls: %v", err)
	}
	return prefix
}

func TestIssue3556_EveryRequestIsReachedAndCounted(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "3556", nil)
	mine, other := newKeyed2907(t, admin, p, "asks"), newKeyed2907(t, admin, p, "other")
	prefix := requests3556(t, mine.c, mine.email)

	read := func(c *client, query string) (ids []string, total, page, per float64) {
		t.Helper()
		status, out := c.rest(http.MethodGet, "/api/v1/portal/approvals"+query, http.NoBody)
		if status != http.StatusOK {
			t.Fatalf("reading %s: %d %v", query, status, out)
		}
		for _, r := range asList(out["requests"]) {
			ids = append(ids, fmt.Sprint(r["id"]))
		}
		total, _ = out["total"].(float64)
		page, _ = out["page"].(float64)
		per, _ = out["per_page"].(float64)
		return ids, total, page, per
	}

	// Every one is reached, once, newest first, with the total on each page.
	seen := []string{}
	for n := 1; n <= 6; n++ {
		ids, total, page, per := read(mine.c, fmt.Sprintf("?page=%d&per_page=25", n))
		if total != 135 || page != float64(n) || per != 25 {
			t.Fatalf("page %d says total %v, page %v, per_page %v", n, total, page, per)
		}
		seen = append(seen, ids...)
	}
	if len(seen) != 135 {
		t.Fatalf("six pages held %d requests, want 135", len(seen))
	}
	for i, id := range seen {
		if want := fmt.Sprintf("%s%03d", prefix, i); id != want {
			t.Fatalf("request %d is %s, want %s", i, id, want)
		}
	}
	if ids, total, _, per := read(mine.c, ""); len(ids) != 100 || total != 135 || per != 100 {
		t.Errorf("with no page asked: %d requests of %v, per_page %v", len(ids), total, per)
	}
	if ids, _, _, per := read(mine.c, "?per_page=9999"); len(ids) != 135 || per != 500 {
		t.Errorf("asking for more than one page holds: %d requests, per_page %v", len(ids), per)
	}

	// A kind lists that kind alone.
	for kind, want := range map[string]float64{"application": 130, "call": 5, "site": 0, "form": 0, "plan": 0, "file": 0, "handler_version": 0} {
		if ids, total, _, _ := read(mine.c, "?per_page=500&kind="+kind); total != want || len(ids) != int(want) {
			t.Errorf("kind=%s answers %d of %v, want %v", kind, len(ids), total, want)
		}
		out := mine.c.call("manage_approval", map[string]any{"command": "list", "kind": kind, "limit": 500})
		if out["total"] != want {
			t.Errorf("manage_approval kind=%s says %v, want %v", kind, out["total"], want)
		}
	}
	out := mine.c.call("manage_approval", map[string]any{"command": "list", "limit": 100, "page": 2})
	if got := asList(out["requests"]); len(got) != 35 || out["total"] != float64(135) || got[34]["id"] != prefix+"134" {
		t.Errorf("manage_approval's second page holds %d of %v", len(got), out["total"])
	}

	// The count is of what the reader may read, no more.
	if ids, total, _, _ := read(other.c, ""); total != 0 || len(ids) != 0 {
		t.Errorf("someone else is told of %v requests", total)
	}
	if out := other.c.call("manage_approval", map[string]any{"command": "list"}); out["total"] != float64(0) {
		t.Errorf("manage_approval tells someone else of %v requests", out["total"])
	}

	lists3556(t, "approvals says", mine.key, "LISTS_OLDEST="+prefix+"134")
}
