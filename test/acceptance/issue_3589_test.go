//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/lib/pq"
)

// Acceptance for #3589: what is named for a search comes before what mentions
// it, whatever each is; what a person did not name (a memory, a recorded call,
// a session) comes after everything that matches as well; each result says how
// it matched; and the portal and the search tool answer in one order, with
// embeddings and without. A question in plain words ranks as it did before:
// TestIssue3188_APlainQuestionRanksAsBeforeAndNoSlower asks the search tool, whose
// order this is.
//
// Wire forms: search takes intent and purpose as JSON strings and limit as a
// number; POST /api/v1/portal/knowledge-pages takes title, summary, body and slug
// as strings, tags as an array of strings and force_new as a boolean; save_asset
// takes name, description, content and content_type as strings and tags as an
// array of strings; manage_script create takes name, description and source as
// strings; memory_capture takes type and content as strings; api_invoke_endpoint
// takes connection, method, path and purpose as strings; the portal's search
// takes q and limit in the query string.

// calls3589 is how many recorded calls mention the name.
const calls3589 = 30

// corpus3589 is records of one invented name: three named for it, pages, a memory
// and calls that mention it. word is in the text of one page and of the memory.
type corpus3589 struct {
	name, word string
	// two is a name of two words, which the page partly has.
	two, partly string
	// page, asset and automation have the name; mention is a long page with
	// the name once in its text.
	page, asset, automation, mention, memory string
	// mentions are all pages that only mention the name.
	mentions []string
}

func corpus3589of(t *testing.T, c *client) corpus3589 {
	t.Helper()
	k := corpus3589{name: name3188()}
	k.word = "zorp" + strings.ToLower(strings.TrimPrefix(name3188(), "Quill"))
	own := strings.TrimPrefix(k.word, "zorp")
	k.two = "Velm" + own + " Torsk" + own
	run := unique1579()
	write := func(slug, title, body string) string {
		status, out := c.rest(http.MethodPost, "/api/v1/portal/knowledge-pages", jsonBody(t, map[string]any{
			"slug": "acc-3589-" + run + "-" + slug, "title": title, "summary": "", "body": body, "tags": []string{}, "force_new": true,
		}))
		id := asString(out["id"])
		if !succeeded(status) || id == "" {
			t.Fatalf("writing %s: %d %v", slug, status, out)
		}
		t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+id, http.NoBody) })
		return id
	}
	for _, p := range mentions3188(k.name) {
		k.mentions = append(k.mentions, write(p.Slug, p.Title, p.Body))
	}
	k.mention = write("handbook", "Handbook", strings.Repeat("Reports load faster now. The calendar has a week view. ", 60)+"The "+k.word+" of "+k.name+" opens at eight.")
	k.mentions = append(k.mentions, k.mention)
	k.page = write("named", k.name, "Who leads it and what is promised.")
	k.partly = write("partly", k.two, "Who leads it and what is promised.")
	k.asset, _ = saveTracked2508(t, c, save2508{name: k.name, description: "Dates and owners for each office."})

	slug := strings.ToLower(k.name)
	c.saveScript(map[string]any{
		"command": "create", "name": slug, "description": "Acceptance #3589: counts the offices each night.",
		"source": "def main():\n    \"\"\"Counts the offices.\"\"\"\n    print(\"3 offices\")\n",
	}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": slug}) })
	if err := devDB(t).QueryRow(`SELECT id FROM scripts WHERE name = $1`, slug).Scan(&k.automation); err != nil {
		t.Fatalf("the automation's id: %v", err)
	}

	captured := c.call("memory_capture", map[string]any{"type": "personal_preference", "content": "Deliveries for " + k.name + " go to the " + k.word + " at the back."})
	k.memory = asString(captured["id"])
	if k.memory == "" {
		t.Fatalf("memory_capture returned no id: %v", captured)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("memory_manage", map[string]any{"command": "forget", "id": k.memory}) })

	for i := range calls3589 {
		invokeCarriesReference1624(c, fmt.Sprintf("Look up the stock of %s for week %d.", k.name, i+1))
	}
	pollUntil(t, "the calls found", embedded3188, func() (bool, string) {
		out := c.call("search", map[string]any{"intent": k.name, "sources": []string{"calls"}, "limit": 50, "purpose": purpose3589})
		_, _, matched := group3188(out, "calls")
		return matched >= calls3589, fmt.Sprintf("%v of %d", matched, calls3589)
	})
	return k
}

// purpose3589 is the purpose of the searches. It holds none of the names, or the
// session would be found by them.
const purpose3589 = "Acceptance #3589: read the order of the results."

// hit3589 is one result as either surface sends it.
type hit3589 struct {
	Source, Ref, Text, Match string
	Rank                     int
}

// inOrder3589 is a search's results by rank, and the order of its groups.
func inOrder3589(t *testing.T, answer any) (hits []hit3589, groups []string) {
	t.Helper()
	raw, err := json.Marshal(answer)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Groups []struct {
			Source string
			Hits   []hit3589
		}
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	for _, g := range out.Groups {
		groups = append(groups, g.Source)
		hits = append(hits, g.Hits...)
	}
	slices.SortFunc(hits, func(a, b hit3589) int { return a.Rank - b.Rank })
	for i, h := range hits {
		if h.Rank != i+1 || h.Match == "" {
			t.Fatalf("result %d has rank %d and match %q: %s %s", i+1, h.Rank, h.Match, h.Source, h.Ref)
		}
	}
	return hits, groups
}

// both3589 searches with the tool and with the portal, and fails unless both
// answer the corpus's records in one order and their groups in one order.
func both3589(t *testing.T, c *client, k corpus3589, ranking, intent string) []hit3589 {
	t.Helper()
	out := c.call("search", map[string]any{"intent": intent, "limit": 50, "purpose": purpose3589})
	if out["ranking"] != ranking {
		t.Fatalf("search ranked %v: this criterion needs %s", out["ranking"], ranking)
	}
	tool, toolGroups := inOrder3589(t, out)
	status, _, body := c.restGet("/api/v1/portal/search?limit=50&q="+url.QueryEscape(intent), nil)
	var answer map[string]any
	if err := json.Unmarshal([]byte(body), &answer); err != nil || status != http.StatusOK {
		t.Fatalf("the portal's search: %d %v", status, err)
	}
	portal, portalGroups := inOrder3589(t, answer)

	mine := func(hits []hit3589) (refs []string) {
		for _, h := range hits {
			if slices.Contains(append([]string{k.page, k.asset, k.automation, k.memory}, k.mentions...), h.Ref) {
				refs = append(refs, h.Match+" "+h.Ref)
			}
		}
		return refs
	}
	if a, b := mine(tool), mine(portal); !slices.Equal(a, b) {
		t.Errorf("%q: the tool answers %v, the portal %v", intent, a, b)
	}
	// The platform's own tools are for an assistant, and the portal has none.
	toolGroups = slices.DeleteFunc(toolGroups, func(source string) bool { return source == "tools" })
	if !slices.Equal(toolGroups, portalGroups) {
		t.Errorf("%q: the tool's groups are %v, the portal's %v", intent, toolGroups, portalGroups)
	}
	return tool
}

// first3589 is the refs of the first n results.
func first3589(hits []hit3589, n int) []string {
	refs := []string{}
	for _, h := range hits[:min(n, len(hits))] {
		refs = append(refs, h.Ref)
	}
	return refs
}

// place3589 is where ref stands, or past the end when it is absent.
func place3589(hits []hit3589, ref string) int {
	if i := slices.IndexFunc(hits, func(h hit3589) bool { return h.Ref == ref }); i >= 0 {
		return i
	}
	return len(hits)
}

// questions3589 asks the fixed set of questions of one stack.
func questions3589(t *testing.T, c *client, k corpus3589, ranking string) {
	t.Helper()
	unnamed := func(h hit3589) bool { return slices.Contains([]string{"memory", "calls", "sessions"}, h.Source) }

	// The name, and the name as one writes it in a sentence.
	for _, intent := range []string{k.name, strings.ToLower(k.name), "the " + k.name} {
		hits := both3589(t, c, k, ranking, intent)
		// The three are of one line of kinds, so their scores order them.
		got, want := first3589(hits, 3), []string{k.page, k.asset, k.automation}
		if !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))) {
			t.Errorf("%q finds %v first; want the page, the asset and the automation of that name, %v", intent, got, want)
		}
		for i, h := range hits {
			if named := i < 3; named != (h.Match == "name") {
				t.Errorf("%q: result %d, %s %s, matched by %q", intent, i+1, h.Source, h.Ref, h.Match)
			}
		}
		for _, id := range k.mentions {
			if at := place3589(hits, id); at < len(hits) && (at < 3 || hits[at].Match != "text") {
				t.Errorf("%q: a page that only mentions it is result %d, matched by %q", intent, at+1, hits[at].Match)
			}
		}
		// Every source with a match still shows one.
		for _, source := range []string{"memory", "calls"} {
			if !slices.ContainsFunc(hits, func(h hit3589) bool { return h.Source == source }) {
				t.Errorf("%q: %s found it and shows nothing", intent, source)
			}
		}
	}

	// The name beside a word nothing has: they are still the first.
	hits := both3589(t, c, k, ranking, k.name+" zzorvane")
	if got := first3589(hits, 3); !slices.Contains(got, k.page) || !slices.Contains(got, k.asset) {
		t.Errorf("%q finds %v first; want the page and the asset among them", k.name+" zzorvane", got)
	}

	// A name that holds two of three words comes first, by part of the name.
	partly := k.two + " zzorvane"
	hits = both3589(t, c, k, ranking, partly)
	if len(hits) == 0 || hits[0].Ref != k.partly || hits[0].Match != "name_part" {
		t.Errorf("%q finds %v first; want the page of two of the words, by part of the name", partly, hits[:min(len(hits), 2)])
	}

	// A word only texts have: the page before the memory.
	hits = both3589(t, c, k, ranking, k.word)
	if len(hits) < 2 || hits[0].Ref != k.mention || hits[1].Ref != k.memory || hits[0].Match != "text" || hits[1].Match != "text" {
		t.Errorf("%q finds %v first; want the page and then the memory that say it", k.word, first3589(hits, 3))
	}

	// Among results that match alike, what nobody named is last.
	last := map[string]bool{}
	for _, h := range hits {
		if unnamed(h) {
			last[h.Match] = true
		} else if last[h.Match] && h.Source != "feedback" {
			t.Errorf("%s %s comes after a memory, a call or a session that matches as it does", h.Source, h.Ref)
		}
	}
}

// Criteria 1, 2 and 4, ranked by words alone.
func TestIssue3589_ByWordsTheNamedComeFirst(t *testing.T) {
	c := connectFor(t, 2*embedded3188)
	questions3589(t, c, corpus3589of(t, c), "lexical")
}

// Criteria 1, 2 and 4, ranked by meaning too.
func TestIssue3589_ByMeaningTheNamedComeFirst(t *testing.T) {
	c := connectFor(t, 3*embedded3188)
	k := corpus3589of(t, c)
	db := devDB(t)
	pages := append([]string{k.page}, k.mentions...)
	pollUntil(t, "the pages and the asset embedded", embedded3188, func() (bool, string) {
		var written, asset int
		err := db.QueryRow(`SELECT (SELECT COUNT(DISTINCT page_id) FROM portal_knowledge_page_embedding_chunks WHERE page_id = ANY($1)),
			(SELECT COUNT(*) FROM portal_assets WHERE id = $2 AND embedding IS NOT NULL)`, pq.Array(pages), k.asset).Scan(&written, &asset)
		return err == nil && written == len(pages) && asset == 1, fmt.Sprintf("%d of %d pages, %d asset (%v)", written, len(pages), asset, err)
	})
	questions3589(t, c, k, "hybrid")
}
