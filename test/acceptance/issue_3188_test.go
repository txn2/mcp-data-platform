//go:build integration

package acceptance

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/pgvector/pgvector-go"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// Acceptance for #3188: a search finds the page named for the query above the
// pages that mention it, with or without other words beside the name, and an
// asset likewise, while a plain question finds its page as high as it did
// before and no slower.
//
// Wire forms: search takes intent and purpose as JSON strings, sources as an
// array of strings and limit as a number; POST /api/v1/portal/knowledge-pages
// takes title, summary, body and slug as strings, tags as an array of strings
// and force_new as a boolean; save_asset takes name, description, content and
// content_type as strings and tags as an array of strings; the portal's
// searches take q, sources and limit in the query string.
//
// It runs in the embeddings environment (test/acceptance/environments.txt): the
// ranking under test blends similarity with words. testdata/issue_3188_pages.json
// is the fixed set: each page with a question in plain words that shares none
// with any title, and the rank its page had on v1.190.0.

// embedded3188 is how long the pages of one criterion may take to embed behind
// whatever the index queue holds, on a CPU embedder.
const embedded3188 = 10 * time.Minute

// page3188 is a page a criterion writes.
type page3188 struct {
	Slug, Title, Summary, Body string
	Tags                       []string
	Question                   string
	Rank                       int
}

// name3188 is an invented name no other record holds: letters alone, so it is
// one word of a search.
func name3188() string {
	letters := strings.NewReplacer("0", "b", "1", "d", "2", "f", "3", "g", "4", "k", "5", "l", "6", "m", "7", "p", "8", "r", "9", "v")
	return "Quill" + letters.Replace(unique1579()) + "mark"
}

// set3188 is the fixed set of pages.
func set3188(t *testing.T) []page3188 {
	t.Helper()
	raw, err := os.ReadFile("testdata/issue_3188_pages.json")
	if err != nil {
		t.Fatal(err)
	}
	var pages []page3188
	if err := json.Unmarshal(raw, &pages); err != nil || len(pages) < 30 {
		t.Fatalf("the fixed set holds %d pages: %v", len(pages), err)
	}
	return pages
}

// write3188 writes pages as c at path and returns their ids by slug once each is
// embedded.
func write3188(t *testing.T, c *client, path string, pages []page3188) map[string]string {
	t.Helper()
	ids := map[string]string{}
	run := unique1579()
	for _, p := range pages {
		tags := p.Tags
		if tags == nil {
			tags = []string{}
		}
		status, out := c.rest(http.MethodPost, path, jsonBody(t, map[string]any{
			"slug": "acc-3188-" + run + "-" + p.Slug, "title": p.Title, "summary": p.Summary, "body": p.Body, "tags": tags, "force_new": true,
		}))
		id := asString(out["id"])
		if !succeeded(status) || id == "" {
			t.Fatalf("writing %s: %d %v", p.Slug, status, out)
		}
		t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+id, http.NoBody) })
		ids[p.Slug] = id
	}
	written := make([]string, 0, len(ids))
	for _, id := range ids {
		written = append(written, id)
	}
	db := devDB(t)
	pollUntil(t, "the pages embedded", embedded3188, func() (bool, string) {
		var n int
		err := db.QueryRow(`SELECT COUNT(DISTINCT page_id) FROM portal_knowledge_page_embedding_chunks WHERE page_id = ANY($1)`, pq.Array(written)).Scan(&n)
		return err == nil && n == len(written), fmt.Sprintf("%d of %d (%v)", n, len(written), err)
	})
	return ids
}

// mentions3188 is pages about something else that hold a name in their body, the
// longest a handbook that holds the other words of a search for it too.
func mentions3188(name string) []page3188 {
	const about = "We fixed the export of large files and the extension of the calendar. Reports load faster now. "
	pages := make([]page3188, 0, 5)
	for i := range 5 {
		pages = append(pages, page3188{
			Slug: fmt.Sprintf("notes-%d", i+1), Title: fmt.Sprintf("Release notes %d", i+1),
			Body: strings.Repeat(about, 6*(i+1)) + name + " opens faster. " + strings.Repeat(about, 8),
		})
	}
	return pages
}

// hits3188 is the refs a search answers from one source, best first, and the
// score of each. It fails unless the search ranked by similarity and words.
func hits3188(t *testing.T, c *client, source, intent string) (refs []string, scores map[string]any, matched float64) {
	t.Helper()
	out := c.call("search", map[string]any{
		"intent": intent, "sources": []string{source}, "limit": 50,
		"purpose": "Acceptance #3188: find the record a question names.",
	})
	if out["ranking"] != "hybrid" {
		t.Fatalf("search ranked %v: this criterion needs an embedder", out["ranking"])
	}
	return group3188(out, source)
}

// group3188 reads one source's hits, and its matched count, from a search's
// answer.
func group3188(out map[string]any, source string) (refs []string, scores map[string]any, matched float64) {
	scores = map[string]any{}
	groups, _ := out["groups"].([]any)
	for _, g := range groups {
		group, _ := g.(map[string]any)
		if group["source"] != source {
			continue
		}
		hits, _ := group["hits"].([]any)
		for _, h := range hits {
			hit, _ := h.(map[string]any)
			refs = append(refs, asString(hit["ref"]))
			scores[asString(hit["ref"])] = hit["score"]
		}
	}
	coverage, _ := out["coverage"].([]any)
	for _, s := range coverage {
		if row, _ := s.(map[string]any); row["source"] == source {
			matched, _ = row["matched"].(float64)
		}
	}
	return refs, scores, matched
}

// rank3188 is where id stands among the refs that are in own, 0 when it is
// absent. What else a stack holds is left out, so the rank is the corpus's.
func rank3188(refs []string, own map[string]string, id string) int {
	mine := map[string]bool{}
	for _, v := range own {
		mine[v] = true
	}
	n := 0
	for _, r := range refs {
		if mine[r] {
			n++
		}
		if r == id {
			return n
		}
	}
	return 0
}

// Criteria 1, 2 and 6: among more than thirty pages, five of which mention an
// invented name in their text, the page titled with it is first; it still is
// when the search holds a word the page does not and the others do; and the
// portal's search answers in the tool's order, its Knowledge tab with the same
// pages, that one first.
func TestIssue3188_ThePageNamedForTheQueryIsFirst(t *testing.T) {
	c := connectFor(t, 2*embedded3188)
	name := name3188()
	ids := write3188(t, c, "/api/v1/portal/knowledge-pages", append(append(set3188(t), mentions3188(name)...), page3188{
		Slug: "named", Title: name + ": overview", Summary: "What " + name + " is.",
		Body: "The product stores signatures for contracts. Teams use it to sign and file documents.",
	}))
	for _, intent := range []string{name, name + " extension", strings.ToLower(name) + " browser extension", "what is " + name + " used for"} {
		refs, _, _ := hits3188(t, c, "knowledge_pages", intent)
		if len(refs) == 0 || refs[0] != ids["named"] {
			t.Errorf("%q: the page named for it is %d of the corpus, not first", intent, rank3188(refs, ids, ids["named"]))
		}

		status, _, unified := c.restGet("/api/v1/portal/search?limit=50&sources=knowledge_pages&q="+url.QueryEscape(intent), nil)
		var answer map[string]any
		if err := json.Unmarshal([]byte(unified), &answer); err != nil || status != http.StatusOK {
			t.Fatalf("the portal's search: %d %v", status, err)
		}
		if portal, _, _ := group3188(answer, "knowledge_pages"); !slices.Equal(portal, refs) {
			t.Errorf("%q: the portal answers %v, the tool %v", intent, portal, refs)
		}
		status, _, listed := c.restGet("/api/v1/portal/knowledge-pages/search?limit=50&q="+url.QueryEscape(intent), nil)
		var scored []struct{ Page struct{ ID string } }
		if err := json.Unmarshal([]byte(listed), &scored); err != nil || status != http.StatusOK {
			t.Fatalf("the Knowledge tab's search: %d %v", status, err)
		}
		shown := make([]string, 0, len(scored))
		for _, s := range scored {
			shown = append(shown, s.Page.ID)
		}
		// Below the first, the search across sources puts a page that holds a
		// word in its title above one that only mentions it (#3589); the tab's
		// own search has the same pages in the order of their scores.
		same := slices.Equal(slices.Sorted(slices.Values(shown)), slices.Sorted(slices.Values(refs)))
		if len(shown) == 0 || shown[0] != ids["named"] || !same {
			t.Errorf("%q: the Knowledge tab answers %v, the tool %v", intent, shown, refs)
		}
	}
}

// Criterion 3: an asset named for the search ranks above one whose description
// mentions the name in passing, alone and beside a word neither holds. (One that
// holds every word of the search, in its name or its description, still ranks
// above one that holds some.)
func TestIssue3188_AnAssetNamedForTheQueryRanksAboveAMention(t *testing.T) {
	c := connectFor(t, 2*embedded3188)
	name := name3188()
	mention, _ := saveTracked2508(t, c, save2508{
		name: "Extension requests by month",
		description: "How many contract extensions each team asked for, month by month, with the time each took to approve. " +
			"The figures come from the signing log, which " + name + " also writes to.",
	})
	named, _ := saveTracked2508(t, c, save2508{name: name + " rollout", description: "Dates and owners for each office."})
	db := devDB(t)
	pollUntil(t, "the assets embedded", embedded3188, func() (bool, string) {
		var n int
		err := db.QueryRow(`SELECT COUNT(*) FROM portal_assets WHERE id = ANY($1) AND embedding IS NOT NULL`, pq.Array([]string{mention, named})).Scan(&n)
		return err == nil && n == 2, fmt.Sprintf("%d of 2 (%v)", n, err)
	})
	for _, intent := range []string{name, name + " handover"} {
		refs, _, _ := hits3188(t, c, "assets", intent)
		if at, other := slices.Index(refs, named), slices.Index(refs, mention); at != 0 || other < 0 {
			t.Errorf("%q: the asset named for it is at %d, the one mentioning it at %d", intent, at, other)
		}
	}
}

// assets3188 writes an asset for each page of the set, and returns whose they
// are once each is embedded.
func assets3188(t *testing.T, c *client, db *sql.DB, set []page3188) (owner string) {
	t.Helper()
	ids := make([]string, 0, len(set))
	for _, p := range set {
		id, _ := saveTracked2508(t, c, save2508{name: p.Title, description: p.Body})
		ids = append(ids, id)
	}
	pollUntil(t, "the assets embedded", embedded3188, func() (bool, string) {
		var n int
		err := db.QueryRow(`SELECT COUNT(*) FROM portal_assets WHERE id = ANY($1) AND embedding IS NOT NULL`, pq.Array(ids)).Scan(&n)
		return err == nil && n == len(ids), fmt.Sprintf("%d of %d (%v)", n, len(ids), err)
	})
	if err := db.QueryRow(`SELECT owner_id FROM portal_assets WHERE id = $1`, ids[0]).Scan(&owner); err != nil || owner == "" {
		t.Fatalf("whose the assets are: %q %v", owner, err)
	}
	return owner
}

// before3188 reads a statement a search ran before #3188.
func before3188(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// scanBefore3188 reads a row of the statement before #3188 into a page.
func scanBefore3188(rows *sql.Rows) error {
	var (
		p         knowledgepage.Page
		tags      []byte
		deletedAt sql.NullTime
		score     float64
		worded    bool
		vendor    string
	)
	if err := rows.Scan(&p.ID, &p.Slug, &p.Title, &p.Summary, &p.Body, &tags, &p.CreatedBy, &p.CreatedEmail, &p.UpdatedBy,
		&p.CurrentVersion, &p.Builtin, &p.VendorCatalog, &vendor, &p.CreatedAt, &p.UpdatedAt, &deletedAt, &p.ProjectID, &p.ParentPageID, &score, &worded); err != nil {
		return err
	}
	return json.Unmarshal(tags, &p.Tags)
}

// searchPages3188 is the two searches of the pages, now and before.
func searchPages3188(t *testing.T, db *sql.DB) (now, before search3188) {
	t.Helper()
	store, statement := knowledgepage.NewPostgresStoreSearcher(db), before3188(t, "issue_3188_before.sql")
	now = func(text string, vector []float32) error {
		_, err := store.Search(t.Context(), knowledgepage.SearchQuery{QueryText: text, Embedding: vector, Limit: 20})
		return err
	}
	before = func(text string, vector []float32) error {
		rows, err := db.QueryContext(t.Context(), statement, pgvector.NewVector(vector), text)
		if err != nil {
			return err
		}
		// The search read each row into a page, so this one does too.
		for rows.Next() {
			if err := scanBefore3188(rows); err != nil {
				return errors.Join(err, rows.Close())
			}
		}
		return rows.Close()
	}
	return now, before
}

// searchAssets3188 is the two searches of owner's assets, now and before. The
// search before ranked the ids and then read their rows as a listing does, which
// the store's listing still does.
func searchAssets3188(t *testing.T, db *sql.DB, owner string) (now, before search3188) {
	t.Helper()
	store, statement := portal.NewPostgresAssetStore(db, nil), before3188(t, "issue_3188_before_assets.sql")
	searcher, ok := store.(portal.AssetSearcher)
	if !ok {
		t.Fatal("the asset store does not search")
	}
	now = func(text string, vector []float32) error {
		_, err := searcher.SearchAssets(t.Context(), portal.AssetSearchQuery{QueryText: text, Embedding: vector, Owner: portaldomain.NewAssetOwner(owner, ""), Limit: 20})
		return err
	}
	before = func(text string, vector []float32) error {
		rows, err := db.QueryContext(t.Context(), statement, owner, text, pgvector.NewVector(vector))
		if err != nil {
			return err
		}
		ids := []string{}
		for rows.Next() {
			var (
				id    string
				score float64
				total int
			)
			if err := rows.Scan(&id, &score, &total); err != nil {
				return errors.Join(err, rows.Close())
			}
			ids = append(ids, id)
		}
		if err := rows.Close(); err != nil || len(ids) == 0 {
			return err
		}
		_, _, err = store.List(t.Context(), portal.AssetFilter{IDs: ids, Limit: len(ids)})
		return err
	}
	return now, before
}

// search3188 is one search of a text and its vector.
type search3188 func(text string, vector []float32) error

// headlineRead3188 is what reading the pages' titles, summaries and tags may add
// to a search of pages. The search before never read them apart from the text;
// doing so is a fixed step, about 0.3ms on a search of 4ms however the statement
// is written, and a larger share of the search the faster the machine. Ranking a
// page that has no chunks yet by its title (#3616) added 0.1ms to it. A search
// of assets read every candidate already, and is allowed nothing.
const headlineRead3188 = 600 * time.Microsecond

// noSlower3188 runs both searches with each question and each title of the set.
func noSlower3188(t *testing.T, what string, set []page3188, vectors [][]float32, now, before search3188, step time.Duration) {
	t.Helper()
	run, next := before, 0
	compareLatency(t, latencyCase{
		What: what, Rounds: 9, Block: 3 * len(set), Allowed: 0.05, AllowedAbsolute: step,
		Set: func(treatment bool) {
			run = before
			if treatment {
				run = now
			}
		},
		Call: func() time.Duration {
			i := next % len(set)
			next++
			// Titles are asked for as well as questions, so half the searches
			// meet a title and take the longest path there is.
			text := []string{set[i].Question, set[i].Title}[next%2]
			start := time.Now()
			if err := run(text, vectors[i]); err != nil {
				t.Fatal(err)
			}
			return time.Since(start)
		},
	})
}

// Criteria 4 and 5: each question of the fixed set, in words no title holds,
// finds its page as high as it did on v1.190.0; and a search of pages, and one of
// assets, is no slower than the one before, run on the same records, but for the
// step headlineRead3188 allows the first.
func TestIssue3188_APlainQuestionRanksAsBeforeAndNoSlower(t *testing.T) {
	c := connectFor(t, 3*embedded3188+2*latencySession)
	set := set3188(t)
	ids := write3188(t, c, "/api/v1/portal/knowledge-pages", set)
	for _, p := range set {
		refs, _, _ := hits3188(t, c, "knowledge_pages", p.Question)
		if rank := rank3188(refs, ids, ids[p.Slug]); rank == 0 || rank > p.Rank {
			t.Errorf("%q finds %q at %d; before it was %d", p.Question, p.Title, rank, p.Rank)
		}
	}

	db := devDB(t)
	vectors := make([][]float32, len(set))
	for i, p := range set {
		var v pgvector.Vector
		if err := db.QueryRow(`SELECT embedding FROM portal_knowledge_page_embedding_chunks WHERE page_id = $1 LIMIT 1`, ids[p.Slug]).Scan(&v); err != nil {
			t.Fatalf("the vector of %s: %v", p.Slug, err)
		}
		vectors[i] = v.Slice()
	}
	now, before := searchPages3188(t, db)
	noSlower3188(t, "searching knowledge pages", set, vectors, now, before, headlineRead3188)
	now, before = searchAssets3188(t, db, assets3188(t, c, db, set))
	noSlower3188(t, "searching assets", set, vectors, now, before, 0)
}

// Criterion 7: a page of a project, titled with the search, is neither returned
// to somebody who is not in it nor counted, in how many matched or in how rare
// its words are; the same holds of an asset nobody shared with them. An
// administrator finds both, so both are there to find.
func TestIssue3188_AHiddenRecordIsNeitherReturnedNorCounted(t *testing.T) {
	admin, owner, peer := connectFor(t, 2*embedded3188), connectAs(t, keyOwner2892), connectAs(t, keyPeer2892)
	name := name3188()
	open := write3188(t, admin, "/api/v1/portal/knowledge-pages", []page3188{{
		Slug: "open", Title: name + ": overview", Body: "The product stores signatures for contracts.",
	}})["open"]
	intent := name + " browser extension"
	before, scored, _ := hits3188(t, peer, "knowledge_pages", intent)
	if len(before) == 0 || before[0] != open {
		t.Fatalf("the page everyone reads is not first: %v", before)
	}

	project := project2892(t, owner, "Signing", "")
	pages := write3188(t, owner, "/api/v1/portal/projects/"+project+"/knowledge", []page3188{
		{Slug: "hidden-1", Title: name + " browser extension", Body: "What the " + name + " browser extension does."},
		{Slug: "hidden-2", Title: "Browser extension for " + name, Body: "How to install the " + name + " browser extension."},
	})
	asset, _ := saveTracked2508(t, owner, save2508{name: name + " browser extension", description: "Who has installed it."})
	db := devDB(t)
	pollUntil(t, "the asset embedded", embedded3188, func() (bool, string) {
		var done bool
		err := db.QueryRow(`SELECT embedding IS NOT NULL FROM portal_assets WHERE id = $1`, asset).Scan(&done)
		return err == nil && done, fmt.Sprint(done, err)
	})

	found, _, _ := hits3188(t, admin, "knowledge_pages", intent)
	if len(found) < 3 || !slices.Contains(found[:2], pages["hidden-1"]) || !slices.Contains(found[:2], pages["hidden-2"]) {
		t.Errorf("an administrator does not find the project's pages first: %v of %v", found, pages)
	}
	refs, scores, matched := hits3188(t, peer, "knowledge_pages", intent)
	for slug, id := range pages {
		if slices.Contains(refs, id) {
			t.Errorf("%s is returned to somebody outside its project", slug)
		}
	}
	if int(matched) != len(refs) {
		t.Errorf("%v matched, and %d are shown: something withheld was counted", matched, len(refs))
	}
	if scores[open] != scored[open] {
		t.Errorf("the open page scored %v, and %v once hidden pages hold its words", scored[open], scores[open])
	}

	if refs, _, matched := hits3188(t, owner, "assets", intent); len(refs) == 0 || refs[0] != asset || matched == 0 {
		t.Errorf("its owner does not find the asset first: %v", refs)
	}
	if refs, _, matched := hits3188(t, peer, "assets", intent); slices.Contains(refs, asset) || int(matched) != len(refs) {
		t.Errorf("an asset nobody shared with them: %v matched, %v", matched, refs)
	}
}
