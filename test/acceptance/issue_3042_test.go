//go:build integration

package acceptance

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3042: the review queue carries, with each insight's
// candidate pages, the part of the page the insight would change, so the page
// is patched with no other read, and shows none of it to a caller who cannot
// read the page.
//
// Wire forms: apply_knowledge takes action and sink as strings, itemize and
// confirm as booleans, limit and offset as integers, and page as an object
// whose id is a string, base_version an integer and edits a list of objects
// whose op, section and text are strings, sent as literal tools/call params.
// GET /api/v1/admin/knowledge/insights/{id}/candidate-pages takes no body.

const reviewRoute3042 = "/api/v1/admin/knowledge/insights/%s/candidate-pages"

// refunds3042 is a page about a made-up store's refunds whose second section
// is the one an insight about the period corrects.
type refunds3042 struct {
	id, store, body, heading, section string
}

// page3042 is the body for a store and its section on the period.
func page3042(store string) refunds3042 {
	heading := "## Refund period"
	section := heading + "\n\n" + store + " refunds are accepted for 14 days from delivery, and the period never restarts.\n\n"
	return refunds3042{
		store: store, heading: heading, section: section,
		body: "# " + store + " refunds\n\nHow " + store + " refunds are handled.\n\n## Who approves a refund\n\nThe shift lead signs each one at the counter.\n\n" +
			section + "## Gift wrapping\n\nWrapping paper is not paid back.\n",
	}
}

func saveRefunds3042(t *testing.T, c *client) refunds3042 {
	t.Helper()
	p := page3042("Marrowfen" + unique1579())
	status, page := c.rest(http.MethodPost, "/api/v1/portal/knowledge-pages", jsonBody(t, map[string]any{
		"title": p.store + " refunds", "summary": "How " + p.store + " refunds are handled.", "body": p.body,
		// Every store's page reads alike, and a run that was stopped leaves its own.
		"force_new": true,
	}))
	if status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("creating the page: %d %v", status, page)
	}
	p.id = asString(page["id"])
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+p.id, http.NoBody) })
	return p
}

func corrects3042(t *testing.T, c *client, store, words string) string {
	t.Helper()
	return captureMemory1625(t, c, store+" refunds: the refund period is "+words+" from delivery, not 14.", "business_knowledge", nil)
}

// review3042 is the part of the itemized queue about one insight: its
// candidate on page, and the section the candidate names. both are nil when
// the insight does not list the page.
func review3042(t *testing.T, c *client, insight, page string) (candidate, section map[string]any, sections []any) {
	t.Helper()
	offset := 0
	for range 50 {
		out := c.call("apply_knowledge", map[string]any{"action": "bulk_review", "itemize": true, "limit": 100, "offset": offset})
		list, _ := out["insights"].([]any)
		sections, _ = out["sections"].([]any)
		for _, raw := range list {
			if in, _ := raw.(map[string]any); asString(in["id"]) == insight {
				pages, _ := in["candidate_pages"].([]any)
				candidate, section = named3042(pages, sections, page)
				return candidate, section, sections
			}
		}
		next, ok := out["next_offset"].(float64)
		if !ok {
			break
		}
		offset = int(next)
	}
	t.Fatalf("insight %s is not in the review queue", insight)
	return nil, nil, nil
}

func named3042(pages, sections []any, page string) (candidate, section map[string]any) {
	for _, raw := range pages {
		if p, _ := raw.(map[string]any); asString(p["id"]) == page {
			candidate = p
		}
	}
	for _, raw := range sections {
		s, _ := raw.(map[string]any)
		if candidate != nil && s["page_id"] == page && s["key"] == candidate["section"] {
			section = s
		}
	}
	return candidate, section
}

// awaitReview3042 waits for the page to be embedded and offered, then reads
// the queue. It waits on the one insight's route, since each read of the queue
// embeds every insight in it. c is an administrator.
func awaitReview3042(t *testing.T, c *client, insight, page string) (candidate, section map[string]any) {
	t.Helper()
	waitFor(t, "the insight's candidate page (the page is embedded in the background)", func() (bool, string) {
		status, out := c.rest(http.MethodGet, fmt.Sprintf(reviewRoute3042, insight), http.NoBody)
		pages, _ := out["candidate_pages"].([]any)
		sections, _ := out["sections"].([]any)
		_, found := named3042(pages, sections, page)
		return status == http.StatusOK && found != nil, text2892(out)
	})
	candidate, section, _ = review3042(t, c, insight, page)
	if section == nil {
		t.Fatalf("the route offers page %s for insight %s and the queue does not: %v", page, insight, candidate)
	}
	return candidate, section
}

func TestIssue3042_AnInsightCarriesTheSectionItWouldChangeAndThePatchNeedsNoOtherRead(t *testing.T) {
	c := connect(t)
	p := saveRefunds3042(t, c)
	candidate, section := awaitReview3042(t, c, corrects3042(t, c, p.store, "30 days"), p.id)

	if candidate["version"] != float64(1) || candidate["size_bytes"] != float64(len(p.body)) {
		t.Errorf("the candidate is %v, want version 1 and %d bytes", candidate, len(p.body))
	}
	if section["heading"] != p.heading || section["text"] != p.section || section["truncated"] != false {
		t.Fatalf("the section is %v, want the whole of %q", section, p.heading)
	}

	corrected := strings.Replace(asString(section["text"]), "14 days", "30 days", 1)
	out := c.call("apply_knowledge", apply2917(map[string]any{
		"id": candidate["id"], "base_version": candidate["version"],
		"edits": []map[string]any{{"op": "replace_section", "section": section["heading"], "text": corrected}},
	}))
	if asString(out["page_id"]) != p.id {
		t.Fatalf("the patch answered %v", out)
	}
	if body := asString(fetch2917(t, c, "mcp:knowledge_page:"+p.id)["body"]); strings.TrimSpace(body) != strings.TrimSpace(strings.Replace(p.body, "14 days", "30 days", 1)) {
		t.Errorf("the page reads %q", body)
	}
}

func TestIssue3042_TwoInsightsAboutOneSectionReturnItOnce(t *testing.T) {
	c := connect(t)
	p := saveRefunds3042(t, c)
	// Two facts, not two readings of one: a restatement supersedes the insight
	// it restates and takes it out of the queue (#1987).
	first := corrects3042(t, c, p.store, "30 days")
	second := captureMemory1625(t, c, p.store+" refunds: after an exchange the refund period restarts from the new delivery, so it does restart.", "business_knowledge", nil)
	_, _ = awaitReview3042(t, c, first, p.id)
	one, _, sections := review3042(t, c, first, p.id)
	two, _, again := review3042(t, c, second, p.id)
	if one == nil || two == nil || one["section"] != two["section"] {
		t.Fatalf("the insights name %v and %v, want one section", one, two)
	}
	for _, list := range [][]any{sections, again} {
		if n := strings.Count(asJSON(list), "the period never restarts"); n != 1 {
			t.Errorf("the section's text is in the answer %d times", n)
		}
	}
}

// TestIssue3042_AProjectPageIsNeitherListedNorQuotedToACallerNotOnIt: the
// peer, on no team of the project, reads neither the page nor any word of it
// in the queue, and the portal's route refuses a caller who is no
// administrator, and one who is nobody.
func TestIssue3042_AProjectPageIsNeitherListedNorQuotedToACallerNotOnIt(t *testing.T) {
	admin, owner, peer := connect(t), connectAs(t, keyOwner2892), connectAs(t, keyPeer2892)
	project := project2892(t, owner, "Refunds", "")
	p := page3042("Thistlewick" + unique1579())
	status, created := owner.rest(http.MethodPost, "/api/v1/portal/projects/"+project+"/knowledge", jsonBody(t, map[string]any{"title": p.store + " refunds", "body": p.body}))
	if status != http.StatusCreated {
		t.Fatalf("the project page: %d %v", status, created)
	}
	p.id = asString(created["id"])
	insight := corrects3042(t, admin, p.store, "30 days")
	awaitReview3042(t, admin, insight, p.id)

	candidate, _, sections := review3042(t, peer, insight, p.id)
	if candidate != nil {
		t.Errorf("the peer is offered a page of a project they are not on: %v", candidate)
	}
	// The store's name is this page's own; the rest of its text is every
	// store's, and a page of another's may be open to the peer.
	for _, never := range []string{p.id, p.store} {
		if strings.Contains(asJSON(sections), never) {
			t.Errorf("the peer's review quotes %q of the project's page", never)
		}
	}
	for name, c := range map[string]*client{"the peer": peer, "the project's owner": owner} {
		if status, out := c.rest(http.MethodGet, fmt.Sprintf(reviewRoute3042, insight), http.NoBody); status != http.StatusForbidden && status != http.StatusUnauthorized {
			t.Errorf("the admin route answered %s %d: %v", name, status, out)
		}
	}
	res, err := http.Get(baseURL() + fmt.Sprintf(reviewRoute3042, insight)) //nolint:gosec,noctx // the stack under test
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("the admin route answered a caller with no credential %d", res.StatusCode)
	}
}

func TestIssue3042_ThePortalsRouteAnswersThePagesAndTheirSections(t *testing.T) {
	c := connect(t)
	p := saveRefunds3042(t, c)
	insight := corrects3042(t, c, p.store, "30 days")
	awaitReview3042(t, c, insight, p.id)
	status, out := c.rest(http.MethodGet, fmt.Sprintf(reviewRoute3042, insight), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the route: %d %v", status, out)
	}
	pages, _ := out["candidate_pages"].([]any)
	sections, _ := out["sections"].([]any)
	candidate, section := named3042(pages, sections, p.id)
	if candidate == nil || candidate["version"] != float64(1) || section["text"] != p.section {
		t.Errorf("the route answered %v", out)
	}
	if status, out := c.rest(http.MethodGet, fmt.Sprintf(reviewRoute3042, "no-such-insight"), http.NoBody); status != http.StatusNotFound {
		t.Errorf("an insight that does not exist: %d %v", status, out)
	}
}

// TestIssue3042_ThePassageReachesNoAuditRowAndNoLog: the review and the route
// quote the page in their answers only.
func TestIssue3042_ThePassageReachesNoAuditRowAndNoLog(t *testing.T) {
	c := connect(t)
	p := saveRefunds3042(t, c)
	insight := corrects3042(t, c, p.store, "30 days")
	start := time.Now().Add(-time.Second)
	awaitReview3042(t, c, insight, p.id)
	if status, _ := c.rest(http.MethodGet, fmt.Sprintf(reviewRoute3042, insight), http.NoBody); status != http.StatusOK {
		t.Fatalf("the route answered %d", status)
	}
	db := devDB(t)
	issue1904Await(t, "the review's audit row", func() bool {
		return issue1904Count(t, db, `SELECT count(*) FROM audit_logs WHERE tool_name = 'apply_knowledge' AND parameters->>'action' = 'bulk_review' AND timestamp >= $1`, start) > 0
	})
	// The store's name is this run's own, and only the page pairs it with
	// these words.
	passage := p.store + " refunds are accepted for 14 days"
	if n := issue1904Count(t, db, `SELECT count(*) FROM audit_logs a WHERE timestamp >= $1 AND row_to_json(a)::text LIKE '%'||$2||'%'`, start, passage); n != 0 {
		t.Errorf("%d audit rows quote the page", n)
	}
	for _, path := range stderrLogFiles(t) {
		if logQuotes3042(t, path, passage) {
			t.Errorf("%s quotes the page", path)
		}
	}
}

// logQuotes3042 reads a log a line at a time: a dev server's grows past what
// fits in memory.
func logQuotes3042(t *testing.T, path, passage string) bool {
	t.Helper()
	f, err := os.Open(path) //nolint:gosec // the dev stack's own log
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	lines := bufio.NewReader(f)
	for {
		line, err := lines.ReadString('\n')
		if strings.Contains(line, passage) {
			return true
		}
		if errors.Is(err, io.EOF) {
			return false
		}
		if err != nil {
			t.Fatalf("reading %s: %v", path, err)
		}
	}
}

// TestIssue3042_AReviewPageStaysInsideItsBudget: a section longer than a
// review carries is cut and says so, and twenty insights with their sections
// take no more of the answer than the queue's budget.
func TestIssue3042_AReviewPageStaysInsideItsBudget(t *testing.T) {
	c := connect(t)
	p := page3042("Ottershaw" + unique1579())
	long := p.heading + "\n\n" + strings.Repeat(p.store+" refunds are accepted for 14 days from delivery. ", 120) + "\n\n"
	body := strings.Replace(p.body, p.section, long, 1)
	status, page := c.rest(http.MethodPost, "/api/v1/portal/knowledge-pages", jsonBody(t, map[string]any{"title": p.store + " refunds", "body": body, "force_new": true}))
	if status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("creating the page: %d %v", status, page)
	}
	id := asString(page["id"])
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+id, http.NoBody) })
	var last string
	for n := range 20 {
		last = corrects3042(t, c, p.store, fmt.Sprintf("%d days", 20+n))
	}
	_, section := awaitReview3042(t, c, last, id)
	if text := asString(section["text"]); section["truncated"] != true || len(text) >= len(long) || section["size_bytes"] != float64(len(long)) {
		t.Errorf("a section of %d bytes is answered as %d with truncated %v and size_bytes %v", len(long), len(text), section["truncated"], section["size_bytes"])
	}

	const budget = 40000 // what the itemized queue is given of one answer
	out := c.call("apply_knowledge", map[string]any{"action": "bulk_review", "itemize": true, "limit": 100})
	if size := len(asJSON(out["insights"])) + len(asJSON(out["sections"])); size > budget {
		t.Errorf("the review page is %d bytes, over its %d", size, budget)
	}
}

func TestIssue3042_WithNoEmbedderTheListsAreEmptyNeverNull(t *testing.T) {
	c := connect(t)
	insight := captureMemory1625(t, c, "Acceptance #3042: a pending insight with no page to change "+unique1579(), "business_knowledge", nil)
	pages, ok := candidates2985(t, c, insight)
	if !ok || pages == nil || len(pages) != 0 {
		t.Errorf("candidate_pages = %v (present %v), want []", pages, ok)
	}
	status, out := c.rest(http.MethodGet, fmt.Sprintf(reviewRoute3042, insight), http.NoBody)
	if got := asJSON(out); status != http.StatusOK || got != `{"candidate_pages":[],"sections":[]}` {
		t.Errorf("the route answered %d %s", status, got)
	}
}
